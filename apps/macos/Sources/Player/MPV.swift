import AppKit
import OpenGL.GL3
import SwiftUI
import Synchronization

struct MPVTrack: Identifiable, Hashable {
    var id: Int
    var type: String // video, audio, sub
    var title: String
    var selected: Bool
    var lang: String?
    var codec: String?
    /// Added from a subtitle site, not part of the file.
    var external = false
}

/// Whether two codes name one language ("en" and "eng").
func sameLanguage(_ a: String?, _ b: String?) -> Bool {
    guard let a, let b, !a.isEmpty, !b.isEmpty else { return false }
    return a == b || languageName(a) == languageName(b)
}

func languageName(_ code: String) -> String { Locale.current.localizedString(forLanguageCode: code) ?? code }

/// Owns an mpv handle. Events are drained on a private queue and published on the main actor.
final class MPVController {
    private(set) var handle: OpaquePointer?
    private let queue = DispatchQueue(label: "wrentv.mpv.events")

    var onTime: ((Double, Double) -> Void)?
    var onPause: ((Bool) -> Void)?
    var onEnd: (() -> Void)?
    var onTracks: (([MPVTrack]) -> Void)?
    var onBuffering: ((Bool) -> Void)?
    /// How far the video is ready to play.
    var onReady: ((Double) -> Void)?
    var onError: ((String) -> Void)?
    /// The picture started, or started again after a seek.
    var onStarted: (() -> Void)?
    var onSeek: (() -> Void)?

    private var position = 0.0
    private var duration = 0.0
    /// Last position sent to the UI; time-pos fires every frame, which is far more than the controls need.
    private var publishedPosition = -1.0
    private var publishedReady = -1.0
    /// Why the current file wouldn't open, from mpv's log. Only used on `queue`.
    private var reason: String?

    init() {
        handle = mpv_create()
        guard let handle else { return }
        let opts: [(String, String)] = [
            ("vo", "libmpv"),
            ("hwdec", "videotoolbox"),
            ("keep-open", "yes"),
            ("idle", "yes"),
            ("input-default-bindings", "no"),
            ("input-vo-keyboard", "no"),
            ("osc", "no"),
            ("terminal", "no"),
            ("msg-level", "all=warn"),
            ("cache", "yes"),
            ("demuxer-max-bytes", "400MiB"),
            ("demuxer-readahead-secs", "60"),
            ("user-agent", "WrenTV/0.1"),
            ("sub-font-size", "39"),
            ("sub-bold", "yes"),
            ("audio-channels", "auto"),
            ("alang", "eng,en"),
            ("slang", "eng,en"),
        ]
        for (k, v) in opts { mpv_set_option_string(handle, k, v) }
        // mpv checks certificates but its own list isn't on this Mac: without
        // one it refuses every HTTPS address. Local builds use macOS's list.
        let bundled = Bundle.main.path(forResource: "cacert", ofType: "pem")
        mpv_set_option_string(handle, "tls-ca-file", bundled ?? "/etc/ssl/cert.pem")
        mpv_initialize(handle)
        mpv_request_log_messages(handle, "error")
        mpv_observe_property(handle, 0, "time-pos", MPV_FORMAT_DOUBLE)
        mpv_observe_property(handle, 0, "duration", MPV_FORMAT_DOUBLE)
        mpv_observe_property(handle, 0, "pause", MPV_FORMAT_FLAG)
        mpv_observe_property(handle, 0, "eof-reached", MPV_FORMAT_FLAG)
        mpv_observe_property(handle, 0, "paused-for-cache", MPV_FORMAT_FLAG)
        mpv_observe_property(handle, 0, "demuxer-cache-time", MPV_FORMAT_DOUBLE)
        mpv_observe_property(handle, 0, "track-list/count", MPV_FORMAT_INT64)
        mpv_set_wakeup_callback(handle, { ctx in
            let c = Unmanaged<MPVController>.fromOpaque(ctx!).takeUnretainedValue()
            c.queue.async { c.drain() }
        }, Unmanaged.passUnretained(self).toOpaque())
    }

    func load(_ url: URL, start: Double) {
        if start > 1 { set("start", "+\(start)") }
        command("loadfile", url.absoluteString)
    }

    func command(_ args: String...) {
        guard let handle else { return }
        var cargs: [UnsafePointer<CChar>?] = args.map { UnsafePointer(strdup($0)) }
        cargs.append(nil)
        mpv_command(handle, &cargs)
        for p in cargs { free(UnsafeMutablePointer(mutating: p)) }
    }

    func set(_ name: String, _ value: String) {
        guard let handle else { return }
        mpv_set_property_string(handle, name, value)
    }

    func string(_ name: String) -> String? {
        guard let handle, let c = mpv_get_property_string(handle, name) else { return nil }
        defer { mpv_free(c) }
        return String(cString: c)
    }

    var currentTime: Double { position }
    var currentDuration: Double { duration }

    func togglePause() { command("cycle", "pause") }
    func seek(to t: Double) { command("seek", String(t), "absolute+exact") }
    func seek(by d: Double) { command("seek", String(d), "relative") }
    func selectTrack(_ t: MPVTrack) { set(t.type == "audio" ? "aid" : "sid", String(t.id)) }
    func disableSubtitles() { set("sid", "no") }

    /// Must be called after the render layer has been released.
    func destroy() {
        queue.sync {
            guard let h = handle else { return }
            mpv_set_wakeup_callback(h, nil, nil)
            handle = nil
            mpv_terminate_destroy(h)
        }
    }

    private func drain() {
        while let handle {
            guard let ev = mpv_wait_event(handle, 0) else { return }
            let e = ev.pointee
            switch e.event_id {
            case MPV_EVENT_NONE:
                return
            case MPV_EVENT_PROPERTY_CHANGE:
                guard let prop = e.data?.assumingMemoryBound(to: mpv_event_property.self).pointee else { continue }
                handleProperty(prop)
            case MPV_EVENT_SEEK:
                DispatchQueue.main.async { self.onSeek?() }
            case MPV_EVENT_PLAYBACK_RESTART:
                DispatchQueue.main.async { self.onStarted?() }
            case MPV_EVENT_START_FILE:
                reason = nil
            case MPV_EVENT_LOG_MESSAGE:
                if let m = e.data?.assumingMemoryBound(to: mpv_event_log_message.self).pointee {
                    reason = reason ?? Self.reason(String(cString: m.text))
                }
            case MPV_EVENT_FILE_LOADED:
                publishTracks()
            case MPV_EVENT_END_FILE:
                if let d = e.data?.assumingMemoryBound(to: mpv_event_end_file.self).pointee, d.reason == MPV_END_FILE_REASON_ERROR {
                    let msg = reason ?? "The video couldn't be opened (\(String(cString: mpv_error_string(d.error))))."
                    DispatchQueue.main.async { self.onError?(msg) }
                }
            case MPV_EVENT_SHUTDOWN:
                return
            default:
                continue
            }
        }
    }

    /// What a line of mpv's log means to a viewer. The line itself isn't
    /// shown: it can hold the stream's private address.
    private static func reason(_ line: String) -> String? {
        let l = line.lowercased()
        if l.contains("certificate verify failed") { return "The server's security certificate couldn't be verified." }
        if let r = l.range(of: #"http error (\d{3})"#, options: .regularExpression) {
            return "The server answered with error \(l[r].suffix(3))."
        }
        if l.contains("connection refused") { return "The server refused the connection." }
        if l.contains("timed out") { return "The server took too long to answer." }
        if l.contains("failed to resolve") { return "The server's address couldn't be found." }
        return nil
    }

    private func handleProperty(_ p: mpv_event_property) {
        let name = String(cString: p.name)
        switch (name, p.format) {
        case ("time-pos", MPV_FORMAT_DOUBLE):
            position = p.data.assumingMemoryBound(to: Double.self).pointee
            guard abs(position - publishedPosition) >= 0.25 else { return }
            publishedPosition = position
            let (t, d) = (position, duration)
            DispatchQueue.main.async { self.onTime?(t, d) }
        case ("duration", MPV_FORMAT_DOUBLE):
            duration = p.data.assumingMemoryBound(to: Double.self).pointee
        case ("demuxer-cache-time", MPV_FORMAT_DOUBLE):
            let to = p.data.assumingMemoryBound(to: Double.self).pointee.rounded(.down)
            guard to != publishedReady else { return }
            publishedReady = to
            DispatchQueue.main.async { self.onReady?(to) }
        case ("pause", MPV_FORMAT_FLAG):
            let v = p.data.assumingMemoryBound(to: Int32.self).pointee != 0
            DispatchQueue.main.async { self.onPause?(v) }
        case ("paused-for-cache", MPV_FORMAT_FLAG):
            let v = p.data.assumingMemoryBound(to: Int32.self).pointee != 0
            DispatchQueue.main.async { self.onBuffering?(v) }
        case ("eof-reached", MPV_FORMAT_FLAG):
            if p.data.assumingMemoryBound(to: Int32.self).pointee != 0 {
                DispatchQueue.main.async { self.onEnd?() }
            }
        case ("track-list/count", _):
            publishTracks()
        default:
            break
        }
    }

    private func publishTracks() {
        let n = Int(string("track-list/count") ?? "0") ?? 0
        var tracks: [MPVTrack] = []
        for i in 0..<n {
            let p = "track-list/\(i)/"
            guard let type = string(p + "type"), type != "video", let id = Int(string(p + "id") ?? "") else { continue }
            var parts: [String] = []
            if let lang = string(p + "lang"), !lang.isEmpty {
                parts.append(Locale.current.localizedString(forLanguageCode: lang) ?? lang)
            }
            if let t = string(p + "title"), !t.isEmpty { parts.append(t) }
            if string(p + "forced") == "yes" { parts.append("Forced") }
            tracks.append(MPVTrack(id: id, type: type, title: parts.isEmpty ? "Track \(id)" : parts.joined(separator: " · "), selected: string(p + "selected") == "yes",
                                   lang: string(p + "lang"), codec: string(p + "codec"), external: string(p + "external") == "yes"))
        }
        DispatchQueue.main.async { self.onTracks?(tracks) }
    }
}

// MARK: - Rendering

private func mpvGetProcAddress(_ ctx: UnsafeMutableRawPointer?, _ name: UnsafePointer<CChar>?) -> UnsafeMutableRawPointer? {
    guard let name else { return nil }
    let symbol = CFStringCreateWithCString(kCFAllocatorDefault, name, CFStringBuiltInEncodings.ASCII.rawValue)
    let bundle = CFBundleGetBundleWithIdentifier("com.apple.opengl" as CFString)
    return CFBundleGetFunctionPointerForName(bundle, symbol)
}

/// OpenGL layer driven by mpv's render API. It runs asynchronously, so Core Animation asks
/// about a new frame on every display refresh (up to 120 Hz on ProMotion) from its own thread,
/// rather than waiting for the main thread to mark the layer dirty.
final class MPVLayer: CAOpenGLLayer {
    private weak var controller: MPVController?
    private var renderCtx: OpaquePointer?
    private var glCtx: CGLContextObj?
    /// Set by mpv's update callback; consumed on the next display refresh.
    private let updatePending = Atomic<Bool>(false)
    /// Forces a redraw of the current frame, e.g. after a resize.
    private let forceDraw = Atomic<Bool>(true)
    /// Called once the render context exists (vo=libmpv needs it before loading a file).
    var onReady: (() -> Void)?

    init(controller: MPVController) {
        self.controller = controller
        super.init()
        isAsynchronous = true
        needsDisplayOnBoundsChange = true
        autoresizingMask = [.layerWidthSizable, .layerHeightSizable]
        backgroundColor = NSColor.black.cgColor
    }

    override init(layer: Any) {
        let l = layer as! MPVLayer
        controller = l.controller
        super.init(layer: layer)
    }

    required init?(coder: NSCoder) { fatalError() }

    override var bounds: CGRect {
        didSet { forceDraw.store(true, ordering: .relaxed) }
    }

    override func copyCGLPixelFormat(forDisplayMask mask: UInt32) -> CGLPixelFormatObj {
        let attrs: [CGLPixelFormatAttribute] = [
            kCGLPFAOpenGLProfile, CGLPixelFormatAttribute(UInt32(kCGLOGLPVersion_3_2_Core.rawValue)),
            kCGLPFADoubleBuffer, kCGLPFAAccelerated, kCGLPFAAllowOfflineRenderers,
            kCGLPFASupportsAutomaticGraphicsSwitching,
            CGLPixelFormatAttribute(0),
        ]
        var pix: CGLPixelFormatObj?
        var n: GLint = 0
        CGLChoosePixelFormat(attrs, &pix, &n)
        return pix!
    }

    override func copyCGLContext(forPixelFormat pf: CGLPixelFormatObj) -> CGLContextObj {
        let ctx = super.copyCGLContext(forPixelFormat: pf)
        var swap: GLint = 1
        CGLSetParameter(ctx, kCGLCPSwapInterval, &swap)
        CGLSetCurrentContext(ctx)
        glCtx = ctx
        createRenderContext()
        return ctx
    }

    private func createRenderContext() {
        guard renderCtx == nil, let handle = controller?.handle else { return }
        var initParams = mpv_opengl_init_params(get_proc_address: mpvGetProcAddress, get_proc_address_ctx: nil)
        let api = strdup(MPV_RENDER_API_TYPE_OPENGL)
        defer { free(api) }
        withUnsafeMutablePointer(to: &initParams) { ip in
            var params = [
                mpv_render_param(type: MPV_RENDER_PARAM_API_TYPE, data: api),
                mpv_render_param(type: MPV_RENDER_PARAM_OPENGL_INIT_PARAMS, data: ip),
                mpv_render_param(),
            ]
            mpv_render_context_create(&renderCtx, handle, &params)
        }
        mpv_render_context_set_update_callback(renderCtx, { ctx in
            let layer = Unmanaged<MPVLayer>.fromOpaque(ctx!).takeUnretainedValue()
            layer.updatePending.store(true, ordering: .releasing)
        }, Unmanaged.passUnretained(self).toOpaque())
        if let onReady {
            self.onReady = nil
            DispatchQueue.main.async(execute: onReady)
        }
    }

    override func canDraw(inCGLContext ctx: CGLContextObj, pixelFormat pf: CGLPixelFormatObj, forLayerTime t: CFTimeInterval, displayTime ts: UnsafePointer<CVTimeStamp>?) -> Bool {
        guard let renderCtx else { return forceDraw.exchange(false, ordering: .relaxed) }
        var draw = forceDraw.exchange(false, ordering: .relaxed)
        if updatePending.exchange(false, ordering: .acquiring) {
            let flags = mpv_render_context_update(renderCtx)
            if flags & UInt64(MPV_RENDER_UPDATE_FRAME.rawValue) != 0 { draw = true }
        }
        return draw
    }

    override func draw(inCGLContext ctx: CGLContextObj, pixelFormat pf: CGLPixelFormatObj, forLayerTime t: CFTimeInterval, displayTime ts: UnsafePointer<CVTimeStamp>?) {
        guard let renderCtx else {
            glClearColor(0, 0, 0, 1)
            glClear(GLbitfield(GL_COLOR_BUFFER_BIT))
            return
        }
        var fbo: GLint = 0
        glGetIntegerv(GLenum(GL_DRAW_FRAMEBUFFER_BINDING), &fbo)
        var vp = [GLint](repeating: 0, count: 4)
        glGetIntegerv(GLenum(GL_VIEWPORT), &vp)
        var target = mpv_opengl_fbo(fbo: Int32(fbo), w: vp[2], h: vp[3], internal_format: 0)
        var flip: CInt = 1
        withUnsafeMutablePointer(to: &target) { tp in
            withUnsafeMutablePointer(to: &flip) { fp in
                var params = [
                    mpv_render_param(type: MPV_RENDER_PARAM_OPENGL_FBO, data: tp),
                    mpv_render_param(type: MPV_RENDER_PARAM_FLIP_Y, data: fp),
                    mpv_render_param(),
                ]
                mpv_render_context_render(renderCtx, &params)
            }
        }
        glFlush()
        mpv_render_context_report_swap(renderCtx)
    }

    /// Frees the render context; must happen before the mpv handle is destroyed.
    func teardown() {
        guard let rc = renderCtx else { return }
        mpv_render_context_set_update_callback(rc, nil, nil)
        // Core Animation may be drawing on its own thread; hold the context lock while freeing.
        if let glCtx { CGLLockContext(glCtx); CGLSetCurrentContext(glCtx) }
        renderCtx = nil
        mpv_render_context_free(rc)
        if let glCtx { CGLUnlockContext(glCtx) }
    }
}

final class MPVNSView: NSView {
    let mpvLayer: MPVLayer

    init(controller: MPVController) {
        mpvLayer = MPVLayer(controller: controller)
        super.init(frame: .zero)
        wantsLayer = true
    }

    required init?(coder: NSCoder) { fatalError() }

    override func makeBackingLayer() -> CALayer { mpvLayer }

    override func viewDidChangeBackingProperties() {
        super.viewDidChangeBackingProperties()
        mpvLayer.contentsScale = window?.backingScaleFactor ?? 2
    }
}

struct MPVVideoView: NSViewRepresentable {
    let controller: MPVController
    let onCreate: (MPVLayer) -> Void

    func makeNSView(context: Context) -> MPVNSView {
        let v = MPVNSView(controller: controller)
        onCreate(v.mpvLayer)
        return v
    }

    func updateNSView(_ nsView: MPVNSView, context: Context) {}
}
