// drive: load a page in a WKWebView that is never shown on screen and run a
// list of steps against it. Used by the typography regression (make typo) and
// the end-to-end test. It needs no screen-recording permission (it draws only
// its own web view) and does not take focus (the process never activates).
//
//   drive <url> <steps.json> [-scale 1|2] [-size 1180x1980] [-out <dir>]
//         [-scheme wails] [-host <name>] [-allow-violations] [-menu <keys>]
//
// -scheme wails (or DRIVE_SCHEME=wails) loads the page the way the app does:
// at wails://wails/ through a scheme handler, which passes every request on to
// the server of <url>. With -host the page is at wails://<host>:<port of url>/,
// as under `wails dev`. If the server put Wails' own scripts in the page
// (harness -wails), their messages go to its /__bridge, answers come back with
// evaluateJavaScript, and events are read from /api/events, as in the app.
//
// Breaches of the page's content security policy are listed in the result
// ("violations"), and the run fails if there is one, unless
// -allow-violations says the test makes them itself.
//
// -menu we,= gives the process a menu with an item for ⌘ and each of these
// characters, as the app has one: a key that the page does not take
// (preventDefault) goes on to it. "menu" in the result counts what was heard.
//
// steps.json is an array; each step is one of
//   {"eval": "<async function body>", "save": "name"}   run JS (may await); "return x" saves x
//   {"wait": "<JS expression>", "timeout": 5000, "save": "name"}  poll until truthy; saves ms waited
//                                                    ("optional": true records a timeout instead of failing)
//   {"sh": "<shell command>"}                            run /bin/sh -c (to change files on disk)
//   {"key": "cmd+shift+Enter", "until": "<JS expression>", "max": 60}
//                                                    press a key as the keyboard does (the page gets trusted
//                                                    events); with "until", again and again until it holds
//   {"mouse": [["down", x, y], ["drag", x, y], ["up", x, y]]}
//                                                    press, drag and let go as the mouse does (trusted events);
//                                                    x and y in page px, numbers or JS expressions. The events tell
//                                                    of no button held (MouseEvent.buttons is 0): the page's test sets it
//   {"sleep": 200}
//   {"snapshot": "name.png"}                             write the web view as PNG into -out
//   {"log": "text"}
// Every step may have "label". Results are printed as JSON on stdout.
import AppKit
import ObjectiveC
import WebKit

func fail(_ msg: String) -> Never {
    FileHandle.standardError.write((msg + "\n").data(using: .utf8)!)
    exit(1)
}

var argv = Array(CommandLine.arguments.dropFirst())
var scale: CGFloat = 2
var size = NSSize(width: 1180, height: 1980)
var outDir = URL(fileURLWithPath: FileManager.default.currentDirectoryPath)
var positional: [String] = []
var scheme = ProcessInfo.processInfo.environment["DRIVE_SCHEME"] ?? "http"
var pageHost: String?
var allowViolations = false
var menuKeys = ""
while !argv.isEmpty {
    let a = argv.removeFirst()
    switch a {
    case "-scale": scale = CGFloat(Double(argv.removeFirst()) ?? 2)
    case "-size":
        let p = argv.removeFirst().split(separator: "x").compactMap { Double($0) }
        size = NSSize(width: p[0], height: p[1])
    case "-out": outDir = URL(fileURLWithPath: argv.removeFirst(), isDirectory: true)
    case "-scheme": scheme = argv.removeFirst()
    case "-host": pageHost = argv.removeFirst()
    case "-allow-violations": allowViolations = true
    case "-menu": menuKeys = argv.removeFirst()
    default: positional.append(a)
    }
}
if positional.count != 2 { fail("usage: drive <url> <steps.json> [-scale N] [-size WxH] [-out dir] [-scheme wails] [-host name] [-allow-violations]") }
if scheme != "http" && scheme != "wails" { fail("unknown scheme \(scheme)") }
/// The server, always over http; the page's own address may differ (-scheme).
let server: URLComponents = URLComponents(string: positional[0]) ?? { fail("bad url") }()
let url: URL = {
    var u = server
    if scheme == "wails" {
        u.scheme = "wails"
        u.host = pageHost ?? "wails"
        if pageHost == nil { u.port = nil }
    }
    return u.url ?? { fail("bad url") }()
}()
func serverURL(_ path: String, _ query: String? = nil) -> URL {
    var u = server
    u.percentEncodedPath = path
    u.percentEncodedQuery = query
    u.fragment = nil
    return u.url!
}
let steps: [[String: Any]] = {
    guard let data = FileManager.default.contents(atPath: positional[1]),
          let v = try? JSONSerialization.jsonObject(with: data) as? [[String: Any]] else {
        fail("cannot read steps from \(positional[1])")
    }
    return v
}()

let app = NSApplication.shared
app.setActivationPolicy(.prohibited) // never becomes the active app, never takes focus

final class MenuCount: NSObject {
    var heard: [String: Int] = [:]
    @objc func hit(_ i: NSMenuItem) { heard[i.keyEquivalent, default: 0] += 1 }
}
let menuCount = MenuCount()
if !menuKeys.isEmpty {
    let bar = NSMenu(), top = NSMenuItem(), sub = NSMenu(title: "app")
    bar.addItem(top)
    top.submenu = sub
    for c in menuKeys {
        let i = NSMenuItem(title: "cmd+\(c)", action: #selector(MenuCount.hit(_:)), keyEquivalent: String(c))
        i.target = menuCount
        sub.addItem(i)
    }
    app.mainMenu = bar
}

// SPI calls, test use only (same approach as the step 0 a spike).
func callBool(_ obj: AnyObject, _ name: String, _ v: Bool) {
    let sel = NSSelectorFromString(name)
    guard let m = class_getInstanceMethod(type(of: obj), sel) else {
        FileHandle.standardError.write("note: \(name) unavailable\n".data(using: .utf8)!)
        return
    }
    typealias Fn = @convention(c) (AnyObject, Selector, Bool) -> Void
    unsafeBitCast(method_getImplementation(m), to: Fn.self)(obj, sel, v)
}
func callScale(_ web: WKWebView, _ s: CGFloat) {
    let sel = NSSelectorFromString("_setOverrideDeviceScaleFactor:")
    guard let m = class_getInstanceMethod(WKWebView.self, sel) else { fail("scale override unavailable") }
    typealias Fn = @convention(c) (AnyObject, Selector, CGFloat) -> Void
    unsafeBitCast(method_getImplementation(m), to: Fn.self)(web, sel, s)
}

/// Answers wails:// requests from the http server, piece by piece (so that a
/// stream of events arrives as it is sent).
final class SchemeProxy: NSObject, WKURLSchemeHandler, URLSessionDataDelegate {
    private var tasks: [Int: WKURLSchemeTask] = [:]
    private lazy var session: URLSession = {
        let c = URLSessionConfiguration.ephemeral
        c.urlCache = nil
        c.timeoutIntervalForRequest = 3600
        c.httpMaximumConnectionsPerHost = 32
        return URLSession(configuration: c, delegate: self, delegateQueue: .main)
    }()

    func webView(_ webView: WKWebView, start task: WKURLSchemeTask) {
        let from = URLComponents(url: task.request.url!, resolvingAgainstBaseURL: false)!
        var req = URLRequest(url: serverURL(from.percentEncodedPath, from.percentEncodedQuery))
        req.httpMethod = task.request.httpMethod
        for (k, v) in task.request.allHTTPHeaderFields ?? [:] { req.setValue(v, forHTTPHeaderField: k) }
        req.httpBody = task.request.httpBody
        if req.httpBody == nil, let s = task.request.httpBodyStream { req.httpBodyStream = s }
        let t = session.dataTask(with: req)
        tasks[t.taskIdentifier] = task
        t.resume()
    }

    func webView(_ webView: WKWebView, stop task: WKURLSchemeTask) {
        for (id, t) in tasks where t === task {
            tasks[id] = nil
            session.getAllTasks { all in all.first { $0.taskIdentifier == id }?.cancel() }
        }
    }

    func urlSession(_ s: URLSession, dataTask: URLSessionDataTask, didReceive response: URLResponse,
                    completionHandler: @escaping (URLSession.ResponseDisposition) -> Void) {
        if let t = tasks[dataTask.taskIdentifier], let r = response as? HTTPURLResponse {
            var h: [String: String] = [:]
            for (k, v) in r.allHeaderFields { h["\(k)"] = "\(v)" }
            t.didReceive(HTTPURLResponse(url: t.request.url!, statusCode: r.statusCode, httpVersion: "HTTP/1.1", headerFields: h)!)
        }
        completionHandler(.allow)
    }

    func urlSession(_ s: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        tasks[dataTask.taskIdentifier]?.didReceive(data)
    }

    func urlSession(_ s: URLSession, task: URLSessionTask, didCompleteWithError error: Error?) {
        guard let t = tasks.removeValue(forKey: task.taskIdentifier) else { return }
        if let e = error { t.didFailWithError(e) } else { t.didFinish() }
    }
}

/// What Wails does on the app's side of its scripts, as in the
/// darwin/WailsContext.m and frontend.go of its source.
final class WailsBridge: NSObject, WKScriptMessageHandler, URLSessionDataDelegate {
    weak var web: WKWebView?
    private var buffer = Data()
    private lazy var events = URLSession(configuration: .ephemeral, delegate: self, delegateQueue: .main)

    /// A Go string as a JavaScript string literal.
    private func literal(_ s: String) -> String {
        let a = String(data: try! JSONSerialization.data(withJSONObject: [s]), encoding: .utf8)!
        return String(a.dropFirst().dropLast())
    }

    func userContentController(_ c: WKUserContentController, didReceive message: WKScriptMessage) {
        // Wails refuses other frames and pages that are not its own
        guard message.frameInfo.isMainFrame, let from = message.frameInfo.request.url,
              from.scheme == url.scheme, from.host == url.host, from.port == url.port,
              let body = message.body as? String else { return }
        var req = URLRequest(url: serverURL("/__bridge"), timeoutInterval: 3600)
        req.httpMethod = "POST"
        req.httpBody = Data(body.utf8)
        URLSession.shared.dataTask(with: req) { data, _, _ in
            guard let d = data, !d.isEmpty, let s = String(data: d, encoding: .utf8) else { return }
            DispatchQueue.main.async { self.web?.evaluateJavaScript("window.wails.Callback(\(self.literal(s)));", completionHandler: nil) }
        }.resume()
    }

    func listen() {
        var req = URLRequest(url: serverURL("/api/events"), timeoutInterval: 3600)
        req.setValue("text/event-stream", forHTTPHeaderField: "Accept")
        events.dataTask(with: req).resume()
    }

    func urlSession(_ s: URLSession, dataTask: URLSessionDataTask, didReceive data: Data) {
        buffer.append(data)
        while let end = buffer.range(of: Data("\n\n".utf8)) {
            let part = String(data: buffer.subdata(in: buffer.startIndex..<end.lowerBound), encoding: .utf8) ?? ""
            buffer.removeSubrange(buffer.startIndex..<end.upperBound)
            guard part.hasPrefix("data: "),
                  let e = try? JSONSerialization.jsonObject(with: Data(part.dropFirst(6).utf8)) as? [String: Any],
                  let out = try? JSONSerialization.data(withJSONObject: ["name": e["name"]!, "data": [e["data"]!]]) else { continue }
            web?.evaluateJavaScript("window.wails && window.wails.EventsNotify(\(literal(String(data: out, encoding: .utf8)!)));", completionHandler: nil)
        }
    }
}

/// Collects breaches of the content security policy, from a world of its own:
/// the page sees neither the listener nor the message handler.
final class Violations: NSObject, WKScriptMessageHandler {
    static let world = WKContentWorld.world(name: "drive")
    static let script = """
    document.addEventListener('securitypolicyviolation', (e) => window.webkit.messageHandlers.violation.postMessage({
      directive: e.effectiveDirective, blocked: e.blockedURI, source: e.sourceFile, line: e.lineNumber, sample: e.sample }), true);
    """
    var list: [[String: Any]] = []
    func userContentController(_ c: WKUserContentController, didReceive message: WKScriptMessage) {
        if let v = message.body as? [String: Any] { list.append(v) }
    }
}

/// Keys by the name KeyboardEvent.key gives them: key code and character.
let keys: [String: (UInt16, String)] = [
    "Enter": (36, "\r"), "Escape": (53, "\u{1b}"), " ": (49, " "), "Tab": (48, "\t"), "0": (29, "0"), "1": (18, "1"),
    "b": (11, "b"), "f": (3, "f"), "F7": (98, "\u{F70A}"), "ArrowUp": (126, "\u{F700}"), "ArrowDown": (125, "\u{F701}"),
    "Home": (115, "\u{F729}"), "End": (119, "\u{F72B}"), "ArrowLeft": (123, "\u{F702}"), "ArrowRight": (124, "\u{F703}"),
    "F1": (122, "\u{F704}"), "F2": (120, "\u{F705}"), "F12": (111, "\u{F70F}"), "2": (19, "2"), "5": (23, "5"), "6": (22, "6"), "9": (25, "9"),
    "a": (0, "a"), "c": (8, "c"), "e": (14, "e"), "g": (5, "g"), "h": (4, "h"), "j": (38, "j"), "l": (37, "l"), "m": (46, "m"), "o": (31, "o"),
    "p": (35, "p"), "w": (13, "w"), "y": (16, "y"), ":": (41, ":"), ",": (43, ","), ".": (47, "."), "=": (24, "="), "-": (27, "-"), "[": (33, "["), "]": (30, "]"), "\\": (42, "\\"),
]

final class Driver: NSObject, WKNavigationDelegate {
    let violations = Violations()
    let proxy = SchemeProxy()
    let bridge = WailsBridge()
    let web: WKWebView
    let window: NSWindow
    var index = 0
    var results: [[String: Any]] = []
    var saved: [String: Any] = [:]
    let started = Date()

    override init() {
        let conf = WKWebViewConfiguration()
        let prefs = conf.preferences
        // keep timers and animation frames running although the page is never visible
        callBool(prefs, "_setHiddenPageDOMTimerThrottlingEnabled:", false)
        callBool(prefs, "_setHiddenPageDOMTimerThrottlingAutoIncreases:", false)
        callBool(prefs, "_setPageVisibilityBasedProcessSuppressionEnabled:", false)
        conf.userContentController.addUserScript(WKUserScript(source: Violations.script, injectionTime: .atDocumentStart,
                                                              forMainFrameOnly: false, in: Violations.world))
        conf.userContentController.add(violations, contentWorld: Violations.world, name: "violation")
        if scheme == "wails" {
            conf.setURLSchemeHandler(proxy, forURLScheme: "wails")
            conf.userContentController.add(bridge, name: "external")
        }
        web = WKWebView(frame: NSRect(origin: .zero, size: size), configuration: conf)
        window = NSWindow(contentRect: NSRect(origin: NSPoint(x: -30000, y: -30000), size: size),
                          styleMask: [.borderless], backing: .buffered, defer: false)
        super.init()
        callBool(web, "_setWindowOcclusionDetectionEnabled:", false) // treat the window as visible
        window.contentView = web
        // Put the window in the window list far outside every screen, without
        // making it key or activating the app: WebKit then treats the page as
        // visible and runs animation frames (CodeMirror needs them). Nothing
        // appears on any screen.
        window.isReleasedWhenClosed = false
        window.ignoresMouseEvents = true
        window.hasShadow = false
        window.collectionBehavior = [.transient, .ignoresCycle, .stationary]
        window.orderFrontRegardless()
        window.setFrameOrigin(NSPoint(x: -30000, y: -30000))
        web.navigationDelegate = self
        callScale(web, scale)
    }

    func start() {
        if scheme == "wails" {
            bridge.web = web
            bridge.listen()
        }
        web.load(URLRequest(url: url))
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        if !loaded { loaded = true; run() }
    }

    // Only the first load has to succeed. A later one that fails (a test that
    // tries to leave the page) leaves the page as it was.
    var loaded = false

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        if !loaded { fail("load failed: \(error)") }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        if !loaded { fail("load failed: \(error)") }
    }

    func finish(ok passed: Bool, error: String? = nil) {
        var ok = passed, error = error
        if ok && !allowViolations && !violations.list.isEmpty {
            ok = false
            error = "\(violations.list.count) breach(es) of the content security policy, first: \(violations.list[0])"
        }
        var out: [String: Any] = ["ok": ok, "steps": results, "saved": saved, "violations": violations.list, "menu": menuCount.heard, "url": url.absoluteString,
                                  "elapsedMs": Int(Date().timeIntervalSince(started) * 1000)]
        if let e = error { out["error"] = e }
        let data = try! JSONSerialization.data(withJSONObject: out, options: [.prettyPrinted, .sortedKeys])
        FileHandle.standardOutput.write(data)
        FileHandle.standardOutput.write("\n".data(using: .utf8)!)
        exit(ok ? 0 : 1)
    }

    func record(_ step: [String: Any], _ extra: [String: Any]) {
        var r: [String: Any] = ["step": index]
        if let l = step["label"] { r["label"] = l }
        for (k, v) in extra { r[k] = v }
        results.append(r)
        if let name = step["save"] as? String { saved[name] = extra["value"] ?? NSNull() }
        index += 1
        DispatchQueue.main.async { self.run() }
    }

    func json(_ v: Any?) -> Any {
        guard let v = v else { return NSNull() }
        if JSONSerialization.isValidJSONObject([v]) { return v }
        return String(describing: v)
    }

    /// One press, handed to the web view the way NSApplication does: first as
    /// a key equivalent, then as a key. The app does not become active for it.
    func press(_ spec: String) -> Bool {
        var parts = spec.components(separatedBy: "+")
        guard let k = keys[parts.removeLast()] else { return false }
        var flags: NSEvent.ModifierFlags = []
        for m in parts {
            guard let f = ["cmd": .command, "shift": .shift, "alt": .option, "ctrl": .control][m] as NSEvent.ModifierFlags? else { return false }
            flags.insert(f)
        }
        if k.1.unicodeScalars.first!.value >= 0xF700 { flags.insert(.function) }
        window.makeFirstResponder(web)
        for type in [NSEvent.EventType.keyDown, .keyUp] {
            guard let e = NSEvent.keyEvent(with: type, location: .zero, modifierFlags: flags, timestamp: ProcessInfo.processInfo.systemUptime,
                                           windowNumber: window.windowNumber, context: nil, characters: k.1, charactersIgnoringModifiers: k.1,
                                           isARepeat: false, keyCode: k.0) else { return false }
            if type == .keyUp { web.keyUp(with: e) } else if !(flags.contains(.command) && web.performKeyEquivalent(with: e)) { web.keyDown(with: e) }
        }
        return true
    }

    func run() {
        guard index < steps.count else { return finish(ok: true) }
        let step = steps[index]
        let label = step["label"] as? String ?? "step \(index)"
        if let body = step["eval"] as? String {
            let t0 = Date()
            web.callAsyncJavaScript(body, arguments: [:], in: nil, in: .page) { res in
                switch res {
                case .success(let v):
                    self.record(step, ["value": self.json(v), "ms": Date().timeIntervalSince(t0) * 1000])
                case .failure(let e):
                    self.finish(ok: false, error: "\(label): \(e)")
                }
            }
        } else if let expr = step["wait"] as? String {
            let timeout = (step["timeout"] as? Double ?? 5000) / 1000
            let t0 = Date()
            func poll() {
                web.callAsyncJavaScript("return !!(\(expr))", arguments: [:], in: nil, in: .page) { res in
                    if case .success(let v) = res, (v as? Bool) == true {
                        let ms = Date().timeIntervalSince(t0) * 1000
                        return self.record(step, ["value": ms, "ms": ms])
                    }
                    if Date().timeIntervalSince(t0) > timeout {
                        if step["optional"] as? Bool == true {
                            return self.record(step, ["value": NSNull(), "timedOut": true])
                        }
                        return self.finish(ok: false, error: "\(label): timed out waiting for \(expr)")
                    }
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.02) { poll() }
                }
            }
            poll()
        } else if let cmd = step["sh"] as? String {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: "/bin/sh")
            p.arguments = ["-c", cmd]
            do { try p.run() } catch { finish(ok: false, error: "\(label): \(error)") }
            p.waitUntilExit()
            if p.terminationStatus != 0 { finish(ok: false, error: "\(label): sh exited \(p.terminationStatus)") }
            record(step, [:])
        } else if let spec = step["key"] as? String {
            let expr = step["until"] as? String, most = step["max"] as? Int ?? 60
            func again(_ n: Int) {
                if !press(spec) { return finish(ok: false, error: "\(label): unknown key \(spec)") }
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.06) {
                    guard let expr = expr else { return self.record(step, [:]) }
                    self.web.callAsyncJavaScript("return !!(\(expr))", arguments: [:], in: nil, in: .page) { res in
                        if case .success(let v) = res, (v as? Bool) == true { return self.record(step, ["value": n]) }
                        if n >= most { return self.finish(ok: false, error: "\(label): \(n) presses of \(spec) without \(expr)") }
                        again(n + 1)
                    }
                }
            }
            again(1)
        } else if let moves = step["mouse"] as? [[Any]] {
            let kinds: [String: NSEvent.EventType] = ["down": .leftMouseDown, "drag": .leftMouseDragged, "up": .leftMouseUp]
            func one(_ i: Int) {
                guard i < moves.count else { return self.record(step, [:]) }
                let m = moves[i]
                guard m.count == 3, let kind = m[0] as? String, let type = kinds[kind] else { return self.finish(ok: false, error: "\(label): unknown mouse step \(m)") }
                self.web.callAsyncJavaScript("return [\(m[1]), \(m[2])]", arguments: [:], in: nil, in: .page) { res in
                    guard case .success(let v) = res, let p = v as? [Double] else { return self.finish(ok: false, error: "\(label): mouse \(res)") }
                    let e = NSEvent.mouseEvent(with: type, location: NSPoint(x: p[0], y: Double(size.height) - p[1]), modifierFlags: [], timestamp: ProcessInfo.processInfo.systemUptime,
                                               windowNumber: self.window.windowNumber, context: nil, eventNumber: i, clickCount: 1, pressure: kind == "up" ? 0 : 1)!
                    switch type {
                    case .leftMouseDown:
                        self.window.makeFirstResponder(self.web)
                        self.web.mouseDown(with: e)
                    case .leftMouseDragged: self.web.mouseDragged(with: e)
                    default: self.web.mouseUp(with: e)
                    }
                    DispatchQueue.main.asyncAfter(deadline: .now() + 0.04) { one(i + 1) }
                }
            }
            one(0)
        } else if let ms = step["sleep"] as? Double {
            DispatchQueue.main.asyncAfter(deadline: .now() + ms / 1000) { self.record(step, [:]) }
        } else if let name = step["snapshot"] as? String {
            let conf = WKSnapshotConfiguration()
            conf.rect = NSRect(origin: .zero, size: size)
            conf.snapshotWidth = NSNumber(value: Double(size.width))
            web.takeSnapshot(with: conf) { image, error in
                guard let image = image else { return self.finish(ok: false, error: "\(label): snapshot \(String(describing: error))") }
                var best: CGImage?
                for rep in image.representations {
                    if let cg = (rep as? NSBitmapImageRep)?.cgImage ?? rep.cgImage(forProposedRect: nil, context: nil, hints: nil),
                       cg.width > (best?.width ?? 0) { best = cg }
                }
                if best == nil { best = image.cgImage(forProposedRect: nil, context: nil, hints: nil) }
                let rep = NSBitmapImageRep(cgImage: best!)
                let dest = outDir.appendingPathComponent(name)
                do { try rep.representation(using: .png, properties: [:])!.write(to: dest) } catch {
                    return self.finish(ok: false, error: "\(label): \(error)")
                }
                self.record(step, ["file": dest.path, "width": best!.width, "height": best!.height])
            }
        } else if let text = step["log"] as? String {
            FileHandle.standardError.write("\(text)\n".data(using: .utf8)!)
            record(step, [:])
        } else {
            finish(ok: false, error: "\(label): unknown step")
        }
    }
}

let driver = Driver()
driver.start()
app.run()
