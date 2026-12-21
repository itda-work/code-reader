// WKWebView로 index.html을 그려 PNG로 떨어뜨린다. 화면 캡처 권한이 필요 없다(자기 웹뷰만 그린다).
//
// 사용: swift snapshot.swift <index.html> <out-dir> <scale> <query> [<query> ...]
//   query 예: "snap=off&smooth=auto&lh=1.2&ko=system"
//   출력 파일 이름: <out-dir>/<scale>x__<query에서 &와 =를 바꾼 것>.png
import AppKit
import ObjectiveC
import WebKit

let args = CommandLine.arguments
guard args.count >= 5 else {
    FileHandle.standardError.write("usage: snapshot.swift <index.html> <out-dir> <scale> <query>...\n".data(using: .utf8)!)
    exit(2)
}
let page = URL(fileURLWithPath: args[1]).standardizedFileURL
let outDir = URL(fileURLWithPath: args[2], isDirectory: true)
let scale = CGFloat(Double(args[3]) ?? 2)
let queries = Array(args[4...])
// 글꼴 파일은 저장소 루트의 .scratch/에 있다. 읽기 범위는 저장소 루트로 연다.
let readRoot = page.deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()

let app = NSApplication.shared
app.setActivationPolicy(.prohibited)

let size = NSSize(width: 1180, height: 1980)

// 화면 배율을 기기 설정과 무관하게 고정한다(WebKit SPI, 테스트 용도).
func overrideScale(_ web: WKWebView, _ s: CGFloat) -> Bool {
    let sel = NSSelectorFromString("_setOverrideDeviceScaleFactor:")
    guard let m = class_getInstanceMethod(WKWebView.self, sel) else { return false }
    typealias Fn = @convention(c) (AnyObject, Selector, CGFloat) -> Void
    let f = unsafeBitCast(method_getImplementation(m), to: Fn.self)
    f(web, sel, s)
    return true
}

final class Runner: NSObject, WKNavigationDelegate {
    var index = 0
    let web: WKWebView
    let window: NSWindow

    override init() {
        let conf = WKWebViewConfiguration()
        web = WKWebView(frame: NSRect(origin: .zero, size: size), configuration: conf)
        // 화면에 보이지 않는 창. orderFront 하지 않는다.
        window = NSWindow(contentRect: NSRect(origin: NSPoint(x: -20000, y: -20000), size: size),
                          styleMask: [.borderless], backing: .buffered, defer: false)
        super.init()
        window.contentView = web
        web.navigationDelegate = self
        if !overrideScale(web, scale) {
            FileHandle.standardError.write("warning: scale override unavailable\n".data(using: .utf8)!)
        }
    }

    func next() {
        guard index < queries.count else { exit(0) }
        var comps = URLComponents(url: page, resolvingAgainstBaseURL: false)!
        comps.query = queries[index] + "&shot=1"
        web.loadFileURL(comps.url!, allowingReadAccessTo: readRoot)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        waitReady(tries: 0)
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: Error) {
        FileHandle.standardError.write("load failed: \(error)\n".data(using: .utf8)!)
        exit(1)
    }

    func waitReady(tries: Int) {
        web.evaluateJavaScript("document.body.dataset.ready || ''") { value, _ in
            let state = value as? String ?? ""
            if state.isEmpty && tries < 100 {
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { self.waitReady(tries: tries + 1) }
                return
            }
            if state != "font" {
                FileHandle.standardError.write("font did not load (\(state)) for \(queries[self.index])\n".data(using: .utf8)!)
                exit(1)
            }
            // 레이아웃과 그리기가 한 번 더 돌 틈을 준다.
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.2) { self.shoot() }
        }
    }

    func shoot() {
        let conf = WKSnapshotConfiguration()
        conf.rect = NSRect(origin: .zero, size: size)
        conf.snapshotWidth = NSNumber(value: Double(size.width))
        web.takeSnapshot(with: conf) { image, error in
            guard let image = image else {
                FileHandle.standardError.write("snapshot failed: \(String(describing: error))\n".data(using: .utf8)!)
                exit(1)
            }
            // 가장 큰 비트맵 표현을 그대로 PNG로 쓴다(다시 표본화하지 않는다).
            var best: CGImage?
            for rep in image.representations {
                if let cg = (rep as? NSBitmapImageRep)?.cgImage ?? rep.cgImage(forProposedRect: nil, context: nil, hints: nil),
                   cg.width > (best?.width ?? 0) {
                    best = cg
                }
            }
            if best == nil { best = image.cgImage(forProposedRect: nil, context: nil, hints: nil) }
            let rep = NSBitmapImageRep(cgImage: best!)
            let name = "\(Int(scale))x__" + queries[self.index]
                .replacingOccurrences(of: "&", with: "__").replacingOccurrences(of: "=", with: "-") + ".png"
            let url = outDir.appendingPathComponent(name)
            try! rep.representation(using: .png, properties: [:])!.write(to: url)
            print("\(url.lastPathComponent) \(best!.width)x\(best!.height)")
            self.index += 1
            self.next()
        }
    }
}

let runner = Runner()
runner.next()
app.run()
