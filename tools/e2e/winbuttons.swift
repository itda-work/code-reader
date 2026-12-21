// winbuttons: where macOS puts the window buttons of a window shaped like the
// one Wails makes for mac.TitleBarHidden() (titled, full-size content, hidden
// title, transparent title bar). The window is never shown and the process
// never activates. Prints JSON in points, y measured down from the window top.
import AppKit

let app = NSApplication.shared
app.setActivationPolicy(.prohibited)
let w = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 1280, height: 860),
                 styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView],
                 backing: .buffered, defer: true)
w.titlebarAppearsTransparent = true
w.titleVisibility = .hidden
w.layoutIfNeeded()
let h = w.frame.height
var buttons: [[String: Any]] = []
for (name, kind) in [("close", NSWindow.ButtonType.closeButton), ("minimise", .miniaturizeButton), ("zoom", .zoomButton)] {
    guard let b = w.standardWindowButton(kind) else { continue }
    let f = b.convert(b.bounds, to: nil)
    buttons.append(["name": name, "left": f.minX, "right": f.maxX, "top": h - f.maxY, "bottom": h - f.minY, "centreY": h - f.midY])
}
let v = ProcessInfo.processInfo.operatingSystemVersion
let out: [String: Any] = ["titlebarHeight": h - w.contentLayoutRect.maxY, "buttons": buttons,
                          "macOS": "\(v.majorVersion).\(v.minorVersion).\(v.patchVersion)"]
FileHandle.standardOutput.write(try! JSONSerialization.data(withJSONObject: out, options: [.sortedKeys]))
FileHandle.standardOutput.write("\n".data(using: .utf8)!)
