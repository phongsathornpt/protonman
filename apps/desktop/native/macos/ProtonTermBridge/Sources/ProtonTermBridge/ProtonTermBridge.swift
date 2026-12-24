import AppKit
import Foundation
import SwiftTerm

public struct PTTheme: @unchecked Sendable {
    var bg: UInt32
    var fg: UInt32
    var cursor: UInt32
    var selection: UInt32
    var ansi: [UInt32]
}

// Raw C theme struct layout matching include/proton_term_bridge.h.
public struct pt_theme_c {
    public var bg: UInt32
    public var fg: UInt32
    public var cursor: UInt32
    public var selection: UInt32
    public var ansi: (
        UInt32, UInt32, UInt32, UInt32,
        UInt32, UInt32, UInt32, UInt32,
        UInt32, UInt32, UInt32, UInt32,
        UInt32, UInt32, UInt32, UInt32
    )
}

public typealias PTInputCB = @convention(c) (UInt, UnsafePointer<CChar>?, UnsafePointer<UInt8>?, Int) -> Void
public typealias PTResizeCB = @convention(c) (UInt, UnsafePointer<CChar>?, Int32, Int32) -> Void
public typealias PTShortcutCB = @convention(c) (UInt, Int32) -> Void

private func rgbColor(_ hex: UInt32) -> NSColor {
    let r = CGFloat((hex >> 16) & 0xFF) / 255.0
    let g = CGFloat((hex >> 8) & 0xFF) / 255.0
    let b = CGFloat(hex & 0xFF) / 255.0
    return NSColor(srgbRed: r, green: g, blue: b, alpha: 1.0)
}

private func stColor(_ hex: UInt32) -> SwiftTerm.Color {
    let r = UInt16((hex >> 16) & 0xFF) * 257
    let g = UInt16((hex >> 8) & 0xFF) * 257
    let b = UInt16(hex & 0xFF) * 257
    return SwiftTerm.Color(red: r, green: g, blue: b)
}

private final class ProtonTermHostView: NSView {
    var onShortcut: ((Int32) -> Void)?

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if event.modifierFlags.contains(.command),
           !event.modifierFlags.contains(.control),
           !event.modifierFlags.contains(.option),
           event.charactersIgnoringModifiers?.lowercased() == "k" {
            onShortcut?(1)
            return true
        }
        return super.performKeyEquivalent(with: event)
    }
}

private final class ProtonTerminalView: TerminalView {}

@MainActor
private final class TerminalSessionDelegate: NSObject, TerminalViewDelegate {
    let termID: String
    weak var controller: ProtonTermController?

    init(termID: String, controller: ProtonTermController) {
        self.termID = termID
        self.controller = controller
    }

    func send(source: TerminalView, data: ArraySlice<UInt8>) {
        guard let ctrl = controller else { return }
        let bytes = Array(data)
        ctrl.emitInput(termID: termID, bytes: bytes)
    }

    func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
        guard let ctrl = controller else { return }
        ctrl.emitResize(termID: termID, cols: Int32(newCols), rows: Int32(newRows))
    }

    func setTerminalTitle(source: TerminalView, title: String) {}
    func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
    func scrolled(source: TerminalView, position: Double) {}
    func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}

    func clipboardCopy(source: TerminalView, content: Data) {
        guard let str = String(data: content, encoding: .utf8) else { return }
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(str, forType: .string)
    }

    func clipboardRead(source: TerminalView) -> Data? {
        nil
    }
}

private struct RetainedWindowBox: @unchecked Sendable {
    private let retained: Unmanaged<NSWindow>

    init(_ ptr: UnsafeMutableRawPointer) {
        self.retained = Unmanaged<NSWindow>.fromOpaque(ptr).retain()
    }

    @MainActor
    func take() -> NSWindow {
        retained.takeRetainedValue()
    }
}

private final class ProtonTermBox: @unchecked Sendable {
    var controller: ProtonTermController?
    let ctxID: UInt
    let onInput: PTInputCB?
    let onResize: PTResizeCB?
    let onShortcut: PTShortcutCB?
    private let lock = NSLock()
    private var knownSessions = Set<String>()

    init(ctxID: UInt, onInput: PTInputCB?, onResize: PTResizeCB?, onShortcut: PTShortcutCB?) {
        self.ctxID = ctxID
        self.onInput = onInput
        self.onResize = onResize
        self.onShortcut = onShortcut
    }

    func markSession(_ id: String, exists: Bool) {
        lock.lock()
        if exists {
            knownSessions.insert(id)
        } else {
            knownSessions.remove(id)
        }
        lock.unlock()
    }

    func hasSession(_ id: String) -> Bool {
        lock.lock()
        let ok = knownSessions.contains(id)
        lock.unlock()
        return ok
    }
}

@MainActor
private final class ProtonTermController {
    weak var window: NSWindow?
    let hostView: ProtonTermHostView
    let ctxID: UInt
    let onInput: PTInputCB?
    let onResize: PTResizeCB?
    let onShortcut: PTShortcutCB?

    private var views: [String: ProtonTerminalView] = [:]
    private var delegates: [String: TerminalSessionDelegate] = [:]
    private var activeID: String = ""
    private var currentTheme: PTTheme?
    private var desiredRect: NSRect = .zero
    private var visible: Bool = false

    init(window: NSWindow, ctxID: UInt, onInput: PTInputCB?, onResize: PTResizeCB?, onShortcut: PTShortcutCB?) {
        self.window = window
        self.ctxID = ctxID
        self.onInput = onInput
        self.onResize = onResize
        self.onShortcut = onShortcut
        let host = ProtonTermHostView(frame: .zero)
        host.wantsLayer = true
        host.isHidden = true
        host.onShortcut = { shortcutID in
            onShortcut?(ctxID, shortcutID)
        }
        self.hostView = host
        if let contentView = window.contentView {
            contentView.addSubview(host, positioned: .above, relativeTo: nil)
        }
    }

    func destroy() {
        for (_, v) in views {
            v.removeFromSuperview()
        }
        views.removeAll()
        delegates.removeAll()
        hostView.removeFromSuperview()
    }

    func setVisible(_ flag: Bool) {
        visible = flag
        hostView.isHidden = !flag || activeID.isEmpty || desiredRect.width < 2 || desiredRect.height < 2
        if !hostView.isHidden {
            applyFrame()
        }
    }

    func setFrame(x: Double, y: Double, width: Double, height: Double) {
        desiredRect = NSRect(x: x, y: y, width: width, height: height)
        applyFrame()
        hostView.isHidden = !visible || activeID.isEmpty || width < 2 || height < 2
    }

    private func applyFrame() {
        guard let contentView = window?.contentView else { return }
        let nsY = contentView.bounds.height - desiredRect.origin.y - desiredRect.height
        let next = NSRect(x: desiredRect.origin.x, y: nsY, width: max(0, desiredRect.width), height: max(0, desiredRect.height))
        if hostView.frame != next {
            hostView.frame = next
        }
        for (_, v) in views {
            if v.frame != hostView.bounds {
                v.frame = hostView.bounds
            }
        }
    }

    private func ensureView(for termID: String) -> ProtonTerminalView {
        if let existing = views[termID] {
            return existing
        }
        let tv = ProtonTerminalView(frame: hostView.bounds)
        tv.autoresizingMask = [.width, .height]
        tv.font = NSFont.monospacedSystemFont(ofSize: 11.5, weight: .regular)
        let del = TerminalSessionDelegate(termID: termID, controller: self)
        tv.terminalDelegate = del
        if let theme = currentTheme {
            applyTheme(theme, to: tv)
        }
        tv.isHidden = (termID != activeID)
        hostView.addSubview(tv)
        views[termID] = tv
        delegates[termID] = del
        return tv
    }

    func selectSession(_ termID: String) {
        activeID = termID
        if termID.isEmpty {
            for (_, v) in views { v.isHidden = true }
            hostView.isHidden = true
            return
        }
        let activeView = ensureView(for: termID)
        for (id, v) in views {
            v.isHidden = (id != termID)
        }
        activeView.frame = hostView.bounds
        hostView.isHidden = !visible || desiredRect.width < 2 || desiredRect.height < 2
    }

    func closeSession(_ termID: String) {
        if let v = views.removeValue(forKey: termID) {
            v.removeFromSuperview()
        }
        delegates.removeValue(forKey: termID)
        if activeID == termID {
            activeID = ""
            hostView.isHidden = true
        }
    }

    func feed(termID: String, bytes: [UInt8]) {
        guard !bytes.isEmpty else { return }
        let tv = ensureView(for: termID)
        tv.feed(byteArray: bytes[...])
    }

    func clear(termID: String) {
        guard let tv = views[termID] else { return }
        let esc: [UInt8] = Array("\u{1b}[2J\u{1b}[3J\u{1b}[H".utf8)
        tv.feed(byteArray: esc[...])
    }

    func focus(termID: String) {
        guard let tv = views[termID], let window else { return }
        window.makeFirstResponder(tv)
    }

    func setTheme(_ theme: PTTheme) {
        currentTheme = theme
        hostView.layer?.backgroundColor = rgbColor(theme.bg).cgColor
        for (_, v) in views {
            applyTheme(theme, to: v)
        }
    }

    private func applyTheme(_ theme: PTTheme, to tv: ProtonTerminalView) {
        tv.nativeBackgroundColor = rgbColor(theme.bg)
        tv.nativeForegroundColor = rgbColor(theme.fg)
        tv.caretColor = rgbColor(theme.cursor)
        tv.selectedTextBackgroundColor = rgbColor(theme.selection)
        let palette = theme.ansi.map { stColor($0) }
        if palette.count == 16 {
            tv.installColors(palette)
        }
    }

    func emitInput(termID: String, bytes: [UInt8]) {
        guard let cb = onInput else { return }
        termID.withCString { cID in
            bytes.withUnsafeBufferPointer { buf in
                cb(ctxID, cID, buf.baseAddress, buf.count)
            }
        }
    }

    func emitResize(termID: String, cols: Int32, rows: Int32) {
        guard let cb = onResize else { return }
        termID.withCString { cID in
            cb(ctxID, cID, cols, rows)
        }
    }
}

private func runOnMain(_ block: @escaping @MainActor () -> Void) {
    if Thread.isMainThread {
        MainActor.assumeIsolated {
            block()
        }
    } else {
        DispatchQueue.main.async {
            MainActor.assumeIsolated {
                block()
            }
        }
    }
}

@_cdecl("pt_create")
public func pt_create(
    _ nsWindowPtr: UnsafeMutableRawPointer?,
    _ ctxID: UInt,
    _ onInput: PTInputCB?,
    _ onResize: PTResizeCB?,
    _ onShortcut: PTShortcutCB?
) -> UnsafeMutableRawPointer? {
    guard let nsWindowPtr else { return nil }
    let windowBox = RetainedWindowBox(nsWindowPtr)
    let box = ProtonTermBox(
        ctxID: ctxID,
        onInput: onInput,
        onResize: onResize,
        onShortcut: onShortcut
    )
    runOnMain {
        let window = windowBox.take()
        box.controller = ProtonTermController(
            window: window,
            ctxID: ctxID,
            onInput: onInput,
            onResize: onResize,
            onShortcut: onShortcut
        )
    }
    return Unmanaged.passRetained(box).toOpaque()
}

@_cdecl("pt_destroy")
public func pt_destroy(_ handle: UnsafeMutableRawPointer?) {
    guard let handle else { return }
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeRetainedValue()
    runOnMain {
        box.controller?.destroy()
        box.controller = nil
    }
}

@_cdecl("pt_set_visible")
public func pt_set_visible(_ handle: UnsafeMutableRawPointer?, _ visible: Bool) {
    guard let handle else { return }
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    runOnMain {
        box.controller?.setVisible(visible)
    }
}

@_cdecl("pt_set_frame")
public func pt_set_frame(_ handle: UnsafeMutableRawPointer?, _ x: Double, _ y: Double, _ width: Double, _ height: Double) {
    guard let handle else { return }
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    runOnMain {
        box.controller?.setFrame(x: x, y: y, width: width, height: height)
    }
}

@_cdecl("pt_select_session")
public func pt_select_session(_ handle: UnsafeMutableRawPointer?, _ termIDPtr: UnsafePointer<CChar>?) {
    guard let handle else { return }
    let termID = termIDPtr.map { String(cString: $0) } ?? ""
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    if !termID.isEmpty {
        box.markSession(termID, exists: true)
    }
    runOnMain {
        box.controller?.selectSession(termID)
    }
}

@_cdecl("pt_close_session")
public func pt_close_session(_ handle: UnsafeMutableRawPointer?, _ termIDPtr: UnsafePointer<CChar>?) {
    guard let handle, let termIDPtr else { return }
    let termID = String(cString: termIDPtr)
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    box.markSession(termID, exists: false)
    runOnMain {
        box.controller?.closeSession(termID)
    }
}

@_cdecl("pt_feed_bytes")
public func pt_feed_bytes(_ handle: UnsafeMutableRawPointer?, _ termIDPtr: UnsafePointer<CChar>?, _ data: UnsafePointer<UInt8>?, _ len: Int) {
    guard let handle, let termIDPtr, let data, len > 0 else { return }
    let termID = String(cString: termIDPtr)
    let bytes = Array(UnsafeBufferPointer(start: data, count: len))
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    box.markSession(termID, exists: true)
    runOnMain {
        box.controller?.feed(termID: termID, bytes: bytes)
    }
}

@_cdecl("pt_clear")
public func pt_clear(_ handle: UnsafeMutableRawPointer?, _ termIDPtr: UnsafePointer<CChar>?) {
    guard let handle, let termIDPtr else { return }
    let termID = String(cString: termIDPtr)
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    runOnMain {
        box.controller?.clear(termID: termID)
    }
}

@_cdecl("pt_set_theme")
public func pt_set_theme(_ handle: UnsafeMutableRawPointer?, _ colors: UnsafePointer<UInt32>?, _ count: Int) {
    guard let handle, let colors, count >= 20 else { return }
    let buf = UnsafeBufferPointer(start: colors, count: 20)
    let theme = PTTheme(
        bg: buf[0],
        fg: buf[1],
        cursor: buf[2],
        selection: buf[3],
        ansi: Array(buf[4..<20])
    )
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    runOnMain {
        box.controller?.setTheme(theme)
    }
}

@_cdecl("pt_focus")
public func pt_focus(_ handle: UnsafeMutableRawPointer?, _ termIDPtr: UnsafePointer<CChar>?) {
    guard let handle, let termIDPtr else { return }
    let termID = String(cString: termIDPtr)
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    runOnMain {
        box.controller?.focus(termID: termID)
    }
}

@_cdecl("pt_has_session")
public func pt_has_session(_ handle: UnsafeMutableRawPointer?, _ termIDPtr: UnsafePointer<CChar>?) -> Bool {
    guard let handle, let termIDPtr else { return false }
    let termID = String(cString: termIDPtr)
    let box = Unmanaged<ProtonTermBox>.fromOpaque(handle).takeUnretainedValue()
    return box.hasSession(termID)
}
