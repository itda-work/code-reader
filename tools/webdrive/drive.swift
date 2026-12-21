// drive: load a page in a WKWebView that is never shown on screen and run a
// list of steps against it. Used by the typography regression (make typo) and
// the end-to-end test. It needs no screen-recording permission (it draws only
// its own web view) and does not take focus (the process never activates).
//
//   drive <url> <steps.json> [-scale 1|2] [-size 1180x1980] [-out <dir>]
//
// steps.json is an array; each step is one of
//   {"eval": "<async function body>", "save": "name"}   run JS (may await); "return x" saves x
//   {"wait": "<JS expression>", "timeout": 5000, "save": "name"}  poll until truthy; saves ms waited
//                                                    ("optional": true records a timeout instead of failing)
//   {"sh": "<shell command>"}                            run /bin/sh -c (to change files on disk)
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
while !argv.isEmpty {
    let a = argv.removeFirst()
    switch a {
    case "-scale": scale = CGFloat(Double(argv.removeFirst()) ?? 2)
    case "-size":
        let p = argv.removeFirst().split(separator: "x").compactMap { Double($0) }
        size = NSSize(width: p[0], height: p[1])
    case "-out": outDir = URL(fileURLWithPath: argv.removeFirst(), isDirectory: true)
    default: positional.append(a)
    }
}
if positional.count != 2 { fail("usage: drive <url> <steps.json> [-scale N] [-size WxH] [-out dir]") }
let url: URL = URL(string: positional[0]) ?? { fail("bad url") }()
let steps: [[String: Any]] = {
    guard let data = FileManager.default.contents(atPath: positional[1]),
          let v = try? JSONSerialization.jsonObject(with: data) as? [[String: Any]] else {
        fail("cannot read steps from \(positional[1])")
    }
    return v
}()

let app = NSApplication.shared
app.setActivationPolicy(.prohibited) // never becomes the active app, never takes focus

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

final class Driver: NSObject, WKNavigationDelegate {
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
        web.load(URLRequest(url: url))
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        if index == 0 && results.isEmpty { run() }
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        fail("load failed: \(error)")
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: Error) {
        fail("load failed: \(error)")
    }

    func finish(ok: Bool, error: String? = nil) {
        var out: [String: Any] = ["ok": ok, "steps": results, "saved": saved,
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
