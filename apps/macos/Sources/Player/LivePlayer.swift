import AVFoundation
import AppKit
import Combine
import Observation
import SwiftUI

/// Plays a live channel through libmpv, which reads both the HLS and the
/// plain MPEG-TS streams IPTV providers send. One mpv instance lives as long
/// as the player is open; changing channel loads the new stream into it.
@MainActor
@Observable
final class LivePlayerModel {
    enum Phase: Equatable { case loading, playing, error(String) }

    let api: WrenTVAPI
    /// The channels up and down step through.
    var channels: [LiveChannel]
    var channel: LiveChannel
    var phase: Phase = .loading
    var buffering = false
    var paused = false
    var muted = false
    private(set) var volume = 1.0
    let mpv = MPVController()

    @ObservationIgnored private var layer: MPVLayer?
    @ObservationIgnored private var layerReady = false
    @ObservationIgnored private var pendingURL: URL?
    @ObservationIgnored private var streamURL: URL?
    @ObservationIgnored private var sessionId: String?
    @ObservationIgnored private var tuneTask: Task<Void, Never>?
    @ObservationIgnored private var stopped = false

    init(api: WrenTVAPI, channel: LiveChannel, channels: [LiveChannel]) {
        self.api = api
        self.channel = channel
        self.channels = channels.isEmpty ? [channel] : channels
        mpv.set("cache-secs", "20")
        // mpv calls these on the main queue.
        mpv.onPause = { [weak self] in self?.paused = $0 }
        mpv.onBuffering = { [weak self] in self?.buffering = $0 }
        mpv.onEnd = { [weak self] in self?.ended(self?.streamURL, fallback: "The channel stopped sending video.") }
        mpv.onError = { [weak self] in self?.ended(self?.streamURL, fallback: $0) }
    }

    func attach(_ layer: MPVLayer) {
        self.layer = layer
        layer.onReady = { [weak self] in
            guard let self else { return }
            self.layerReady = true
            if let url = self.pendingURL {
                self.pendingURL = nil
                self.mpv.load(url, start: 0)
            }
        }
    }

    func tune(_ ch: LiveChannel) {
        channel = ch
        tuneTask?.cancel()
        tuneTask = Task { await run(ch) }
    }

    func retry() { tune(channel) }

    /// Steps through the list: +1 is channel up.
    func step(_ d: Int) {
        guard let i = channels.firstIndex(where: { $0.id == channel.id }), channels.count > 1 else { return }
        tune(channels[(i + d + channels.count) % channels.count])
    }

    private func run(_ ch: LiveChannel) async {
        phase = .loading
        mpv.command("stop")
        if let old = sessionId {
            sessionId = nil
            Task.detached { [api] in await api.stopSession(old) }
        }
        do {
            let r = try await api.playChannel(ch.id, hls: false)
            if Task.isCancelled || stopped {
                await api.stopSession(r.sessionId)
                return
            }
            sessionId = r.sessionId
            let url = api.absolute(r.url)
            streamURL = url
            if layerReady { mpv.load(url, start: 0) } else { pendingURL = url }
            phase = .playing
            UserDefaults.standard.set(ch.id, forKey: "lastLiveChannel")
        } catch {
            if !Task.isCancelled { phase = .error(error.localizedDescription) }
        }
    }

    /// Shows why the channel ended: when the server owner stopped it, the
    /// stream's URL now answers 410 with their message.
    private func ended(_ url: URL?, fallback: String) {
        phase = .error(fallback)
        guard let url else { return }
        Task {
            guard let (data, resp) = try? await URLSession.shared.data(from: url),
                  (resp as? HTTPURLResponse)?.statusCode == 410,
                  let why = String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines),
                  why.hasPrefix("The server owner") else { return }
            phase = .error(why)
        }
    }

    func togglePause() { mpv.togglePause() }

    func toggleMute() {
        muted.toggle()
        mpv.set("mute", muted ? "yes" : "no")
    }

    func setVolume(_ v: Double) {
        volume = min(max(v, 0), 1)
        mpv.set("volume", String(Int(volume * 100)))
        if muted, v > 0 { toggleMute() }
    }

    func stop() {
        guard !stopped else { return }
        stopped = true
        tuneTask?.cancel()
        if let sid = sessionId { Task.detached { [api] in await api.stopSession(sid) } }
        layer?.teardown()
        layer = nil
        mpv.destroy()
    }
}

/// A live channel, filling the window like the player does.
struct LivePlayerView: View {
    @Environment(AppState.self) private var state
    let target: LiveTarget
    let close: () -> Void

    @State private var model: LivePlayerModel?
    @State private var up = true
    @State private var list = false
    @State private var hide: Task<Void, Never>?
    @State private var now = Date()

    var body: some View {
        ZStack {
            Color.black
            if let model { content(model) } else { WrenSpinner() }
            KeyCatcher(handle: key).frame(width: 0, height: 0)
        }
        .foregroundStyle(Color.wrenCream)
        .ignoresSafeArea()
        .preferredColorScheme(.dark)
        .task {
            guard model == nil, let api = state.api else { return }
            var channels = state.liveChannels
            if channels.isEmpty { channels = (try? await api.liveChannels()) ?? [] }
            state.liveChannels = channels
            guard let ch = channels.first(where: { $0.id == target.channelId }) else { return close() }
            // Up and down follow the guide as it was filtered.
            let picked = target.channelIds.map { ids in
                // By id, not a search per channel: a big provider's guide has thousands.
                let byId = Dictionary(channels.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
                return ids.compactMap { byId[$0] }
            }
                ?? target.group.map { g in channels.filter { $0.group == g } } ?? channels
            let m = LivePlayerModel(api: api, channel: ch, channels: picked)
            model = m
            m.tune(ch)
            poke()
        }
        .task {
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(30))
                now = Date()
            }
        }
        .onDisappear {
            hide?.cancel()
            NSCursor.setHiddenUntilMouseMoves(false)
            model?.stop()
        }
        .onContinuousHover { if case .active = $0 { poke() } }
        .onChange(of: holding) { poke() }
    }

    private var holding: Bool { list || model?.paused == true || model?.phase != .playing }

    private func poke() {
        if !up { withAnimation(.easeOut(duration: 0.2)) { up = true } }
        hide?.cancel()
        guard !holding else { return }
        hide = Task {
            try? await Task.sleep(for: .seconds(3))
            guard !Task.isCancelled, !holding else { return }
            withAnimation(.easeOut(duration: 0.3)) { up = false }
            // The pointer goes with the controls; moving it brings both back.
            if NSApp.isActive { NSCursor.setHiddenUntilMouseMoves(true) }
        }
    }

    private func toggleList() { withAnimation(.wren(0.3)) { list.toggle() } }

    private func key(_ e: NSEvent) -> Bool {
        guard let m = model else {
            guard e.keyCode == Key.escape else { return false }
            close()
            return true
        }
        defer { poke() }
        switch e.keyCode {
        case Key.escape: list ? toggleList() : close(); return true
        case Key.space: m.togglePause(); return true
        case Key.up: m.step(-1); return true
        case Key.down: m.step(1); return true
        default: break
        }
        switch e.charactersIgnoringModifiers?.lowercased() {
        case "m": m.toggleMute()
        case "f": NSApp.keyWindow?.toggleFullScreen(nil)
        case "l": toggleList()
        default: return false
        }
        return true
    }

    private func content(_ model: LivePlayerModel) -> some View {
        ZStack {
            MPVVideoView(controller: model.mpv) { model.attach($0) }
            Color.clear
                .contentShape(Rectangle())
                .pointerStyle(.default)
                .onTapGesture(count: 2) { NSApp.keyWindow?.toggleFullScreen(nil) }
                .onTapGesture { list ? toggleList() : model.togglePause() }
            if up { PlayerScrims().transition(.opacity) }
            switch model.phase {
            case .loading:
                VStack(spacing: 18) {
                    WrenSpinner()
                    Text("Tuning to \(model.channel.name)…").font(.system(size: 15)).foregroundStyle(Color.wrenMuted)
                }
            case .error(let why):
                VStack(spacing: 14) {
                    Text("Can’t play \(model.channel.name)").font(.heading(size: 26))
                    Text(why).font(.system(size: 15)).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).frame(maxWidth: 480)
                    HStack(spacing: 10) {
                        Button { model.retry() } label: { Label("Try again", systemImage: "arrow.clockwise") }.buttonStyle(.primaryCapsule)
                        if model.channels.count > 1 { Button("Next channel") { model.step(1) }.buttonStyle(.glassCapsule) }
                    }
                    .padding(.top, 8)
                }
                .padding(30)
            case .playing:
                if model.buffering { WrenSpinner() }
            }
            if up {
                VStack(spacing: 0) {
                    PlayerTopBar(title: airing(model.channel)?.title ?? model.channel.name,
                                 subtitle: [model.channel.number.map { "Channel \($0)" }, model.channel.name].compactMap { $0 }.joined(separator: " · "), close: close) {
                        Text("LIVE").font(.system(size: 10.5, weight: .bold)).foregroundStyle(.white)
                            .padding(.horizontal, 7).padding(.vertical, 3)
                            .background(Color.wrenLive, in: RoundedRectangle(cornerRadius: 5))
                    }
                    Spacer(minLength: 0)
                    bar(model)
                }
                .transition(.opacity)
            }
        }
    }

    private func bar(_ model: LivePlayerModel) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            if let p = airing(model.channel) {
                HStack(spacing: 12) {
                    Text(p.startDate.formatted(date: .omitted, time: .shortened))
                    GeometryReader { g in
                        ZStack(alignment: .leading) {
                            Capsule().fill(Color.wrenCream.opacity(0.25))
                            Capsule().fill(Color.wrenEmber).frame(width: g.size.width * p.progress(at: now))
                        }
                    }
                    .frame(height: 4)
                    Text(p.endDate.formatted(date: .omitted, time: .shortened))
                }
                .font(.system(size: 12.5, weight: .medium).monospacedDigit())
                .foregroundStyle(Color.wrenCream.opacity(0.75))
                .frame(height: 22)
            }
            HStack(spacing: 10) {
                Button { model.togglePause() } label: {
                    Image(systemName: model.paused ? "play.fill" : "pause.fill").font(.system(size: 21)).contentTransition(.symbolEffect(.replace))
                }
                .buttonStyle(PlayButtonStyle())
                .tip(model.paused ? "Play" : "Pause")
                if model.channels.count > 1 {
                    RoundButton("chevron.up", "Previous channel", filled: false) { model.step(-1) }
                    RoundButton("chevron.down", "Next channel", filled: false) { model.step(1) }
                }
                VolumeControl(volume: model.volume, muted: model.muted, set: model.setVolume, mute: model.toggleMute)
                if let n = model.channel.next {
                    Text("Next: \(n.title) at \(n.startDate.formatted(date: .omitted, time: .shortened))")
                        .font(.system(size: 13.5)).foregroundStyle(Color.wrenCream.opacity(0.7)).lineLimit(1).padding(.leading, 6)
                }
                Spacer(minLength: 0)
                RoundButton("rectangle.stack", "Channels", on: list, filled: false, action: toggleList)
            }
            .padding(.top, 6)
            if list {
                ChannelShelf(model: model, now: now)
                    .padding(.top, 14)
                    .transition(.opacity.combined(with: .offset(y: 40)))
            }
        }
        .padding(.horizontal, 28).padding(.bottom, 22)
    }

    private func airing(_ ch: LiveChannel) -> LiveProgram? {
        [ch.now, ch.next].compactMap { $0 }.first { $0.startDate <= now && now < $0.endDate }
    }
}

/// The channels under the controls, for flipping without leaving the picture.
private struct ChannelShelf: View {
    @Environment(AppState.self) private var state
    let model: LivePlayerModel
    let now: Date

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: 12) {
                    ForEach(model.channels) { ch in card(ch).id(ch.id) }
                }
                .padding(.vertical, 6)
            }
            .frame(height: 142)
            .task { proxy.scrollTo(model.channel.id, anchor: .center) }
        }
    }

    private func card(_ ch: LiveChannel) -> some View {
        let on = ch.id == model.channel.id
        let shape = RoundedRectangle(cornerRadius: 12, style: .continuous)
        return Button { if !on { model.tune(ch) } } label: {
            VStack(alignment: .leading, spacing: 0) {
                ChannelLogo(url: state.api?.liveLogoURL(ch.logo), name: ch.name)
                    .frame(width: 78, height: 44, alignment: .leading)
                Spacer(minLength: 6)
                Text([ch.number, ch.name].compactMap { $0 }.joined(separator: "  ")).font(.system(size: 13, weight: .semibold)).lineLimit(1)
                Text(ch.now.flatMap { $0.endDate > now ? $0.title : nil } ?? " ").font(.system(size: 12)).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
            .padding(12)
            .frame(width: 190, height: 126, alignment: .leading)
            .background(Color.wrenRaised.opacity(0.85), in: shape)
            .overlay(shape.strokeBorder(on ? Color.wrenEmber : .white.opacity(0.09), lineWidth: on ? 2 : 1))
            .contentShape(shape)
        }
        .buttonStyle(PlainPress())
    }
}

/// The guide's muted picture of the picked channel. It starts a moment after
/// the pick settles, so clicking down the guide doesn't open a stream per
/// channel, and stops the last one before the next. AVPlayer reads the HLS
/// the server repackages channels into.
@MainActor
@Observable
final class LivePreview {
    let player = AVPlayer()
    /// The picture is moving (until then the guide shows the programme's art).
    private(set) var showing = false
    private(set) var channelId: String?

    @ObservationIgnored private var api: WrenTVAPI?
    @ObservationIgnored private var sessionId: String?
    @ObservationIgnored private var task: Task<Void, Never>?
    @ObservationIgnored private var subs: Set<AnyCancellable> = []

    init() {
        player.isMuted = true
        player.publisher(for: \.timeControlStatus).receive(on: DispatchQueue.main).sink { [weak self] s in
            guard let self, self.player.currentItem != nil else { return }
            if s == .playing { self.showing = true }
        }.store(in: &subs)
    }

    func show(_ ch: LiveChannel?, api: WrenTVAPI?, after delay: Duration = .milliseconds(900)) {
        guard ch?.id != channelId else { return }
        stop()
        channelId = ch?.id
        guard let ch, let api else { return }
        self.api = api
        task = Task { [weak self] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            guard let r = try? await api.playChannel(ch.id, hls: true, preview: true) else { return }
            guard let self, !Task.isCancelled, self.channelId == ch.id, r.type == "hls" else {
                await api.stopSession(r.sessionId)
                return
            }
            self.sessionId = r.sessionId
            self.player.replaceCurrentItem(with: AVPlayerItem(url: api.absolute(r.url)))
            self.player.play()
        }
    }

    func stop() {
        task?.cancel()
        task = nil
        channelId = nil
        showing = false
        player.replaceCurrentItem(with: nil)
        if let sid = sessionId, let api {
            Task.detached { await api.stopSession(sid) }
        }
        sessionId = nil
    }
}

/// A player's picture with no controls, filling its frame.
struct LivePreviewSurface: NSViewRepresentable {
    let player: AVPlayer

    func makeNSView(context: Context) -> NSView {
        let v = NSView()
        v.wantsLayer = true
        let layer = AVPlayerLayer(player: player)
        layer.videoGravity = .resizeAspectFill
        v.layer = layer
        return v
    }

    func updateNSView(_ v: NSView, context: Context) {
        if let layer = v.layer as? AVPlayerLayer, layer.player !== player { layer.player = player }
    }
}
