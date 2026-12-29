import SwiftUI

/// Live TV, full screen. Up and down flip channels, OK shows the buttons with
/// the channels one more down, and Back puts away whatever is showing, then
/// leaves.
struct LivePlayerScreen: View {
    @Environment(AppState.self) private var state
    let target: LiveTarget
    let input: RemoteInput
    @State private var desk: LiveDesk?
    @State private var missing: String?

    var body: some View {
        ZStack {
            Color.black
            if let desk { LiveBody(desk: desk, model: desk.model) }
            else if let missing { LiveFailed(name: nil, why: missing, retry: nil, next: nil) { state.playingLive = nil } }
            else { WrenSpinner() }
        }
        .ignoresSafeArea()
        .foregroundStyle(Color.wrenCream)
        .task {
            guard desk == nil, let api = state.api else { return }
            // Opened without the list (from Home, say): it's fetched first.
            if !state.liveChannels.contains(where: { $0.id == target.channelId }) {
                do {
                    let l = try await api.liveLineup()
                    state.liveChannels = l.channels
                    state.liveFavorites = Set(l.favorites ?? [])
                } catch {
                    if !Task.isCancelled { missing = error.localizedDescription }
                    return
                }
            }
            guard let ch = state.liveChannels.first(where: { $0.id == target.channelId }) else {
                missing = "That channel isn’t available any more."
                return
            }
            let m = LivePlayerModel(api: api, channel: ch, channels: listed())
            let state = self.state
            let d = LiveDesk(model: m) { state.playingLive = nil }
            input.back = { d.back() }
            input.press = { d.press($0, $1) }
            input.swipe = { d.swipe($0) }
            desk = d
            m.tune(ch)
            d.banner()
            // Keeps what's on now and next current.
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(60))
                guard !Task.isCancelled, let l = try? await api.liveLineup() else { continue }
                state.liveChannels = l.channels
                m.channels = listed()
                if let now = m.channels.first(where: { $0.id == m.channel.id }) { m.channel = now }
            }
        }
        .onDisappear {
            desk?.stop()
            desk?.model.stop()
            input.clear()
        }
    }

    /// The channels up and down step through: those it was opened from.
    private func listed() -> [LiveChannel] {
        guard let ids = target.channelIds else { return target.group.map { g in state.liveChannels.filter { $0.group == g } } ?? state.liveChannels }
        // By id, not a search per channel: a big provider's guide has thousands.
        let byId = Dictionary(state.liveChannels.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        return ids.compactMap { byId[$0] }
    }
}

/// What the remote does in the live player.
@MainActor
@Observable
final class LiveDesk {
    let model: LivePlayerModel
    @ObservationIgnored let close: () -> Void
    /// What's on, shown a moment after changing channel, without taking the remote.
    private(set) var shown = false
    /// The buttons, which have the remote, and the channels under them.
    private(set) var up = false
    private(set) var shelf = false
    private(set) var opened = 0
    private(set) var pullPicture = 0
    private(set) var pullList = 0
    @ObservationIgnored private var button: String?
    @ObservationIgnored private var landed = Date.distantPast
    @ObservationIgnored private var entered = false
    @ObservationIgnored private var hiding: Task<Void, Never>?
    @ObservationIgnored private var used = false

    init(model: LivePlayerModel, close: @escaping () -> Void) {
        self.model = model
        self.close = close
    }

    var flips: Bool { model.channels.count > 1 }
    var failed: Bool { if case .error = model.phase { true } else { false } }

    func banner() { shown = true; touch() }

    func show() {
        guard !failed else { return }
        if !up { opened += 1; up = true }
        shown = true
        touch()
    }

    func hide() {
        hiding?.cancel()
        shown = false
        shelf = false
        button = nil
        if up { up = false; pullPicture += 1 }
    }

    func touch() {
        hiding?.cancel()
        guard shown, !shelf, !model.paused || model.phase != .playing else { return }
        hiding = Task {
            // While a channel is still coming, what it is stays up.
            repeat { try? await Task.sleep(for: .seconds(5)) } while !Task.isCancelled && model.phase == .loading
            if !Task.isCancelled { hide() }
        }
    }

    func phaseChanged() {
        if failed { hide(); pullPicture += 1 } else { touch() }
    }

    func openShelf(_ open: Bool) {
        guard open != shelf, !open || flips else { return }
        shelf = open
        entered = false
        if !open { pullList += 1 }
        touch()
    }

    func on(_ name: String, _ focused: Bool) {
        if focused {
            button = name
            landed = Date()
            if shelf, entered { openShelf(false) }
        } else if button == name {
            button = nil
            if shelf {
                Task {
                    try? await Task.sleep(for: .milliseconds(80))
                    if shelf, button == nil { entered = true }
                }
            }
        }
        touch()
    }

    func flip(_ d: Int) {
        guard flips else { return }
        model.step(d, after: .milliseconds(500))
        shown = true
        touch()
    }

    func press(_ key: RemoteInput.Key, _ down: Bool) {
        guard down else { return }
        touch()
        if key == .play {
            model.remoteToggle()
            if !up { banner() }
            return
        }
        guard !failed else { return }
        guard up else {
            switch key {
            case .up: flip(1)
            case .down: flip(-1)
            default: banner()
            }
            return
        }
        if key == .down, button != nil, !shelf, Date().timeIntervalSince(landed) > 0.25 { openShelf(true) }
    }

    /// A swipe shows what's on. Only a press changes the channel: a brush of the remote shouldn't.
    func swipe(_ s: RemoteInput.Swipe) {
        if s.began { used = false }
        guard !used, !failed else { return }
        if !up {
            if max(abs(s.x), abs(s.y)) > 160 { used = true; banner() }
        } else {
            touch()
            if s.ended, button != nil, !shelf, s.y > 260, s.y > abs(s.x) * 2, Date().timeIntervalSince(landed) > 0.4 { openShelf(true) }
        }
    }

    func back() {
        if shelf { openShelf(false) } else if up || (shown && !failed) { hide() } else { close() }
    }

    func stop() { hiding?.cancel() }
}

private struct LiveBody: View {
    @Environment(AppState.self) private var state
    let desk: LiveDesk
    let model: LivePlayerModel

    var body: some View {
        let shown = desk.shown && !desk.failed
        ZStack {
            PlayerPicture(player: model.player)
            PlayerSurface(on: !desk.up && !desk.failed, pull: desk.pullPicture) { desk.show() }
            if shown { PlayerScrims(more: desk.shelf).transition(.opacity) }
            switch model.phase {
            case .loading: PlayerWaiting(text: "Tuning to \(model.channel.name)…")
            case .error(let why):
                LiveFailed(name: model.channel.name, why: why, retry: { model.retry() }, next: desk.flips ? { desk.flip(1) } : nil, close: desk.close)
            case .playing: if model.buffering { WrenSpinner() }
            }
            if shown { TimelineView(.periodic(from: .now, by: 15)) { t in bars(t.date) }.transition(.opacity) }
        }
        .frame(width: 1920, height: 1080)
        .animation(.easeOut(duration: 0.25), value: shown)
        .animation(.wren(0.32), value: desk.shelf)
        .onChange(of: model.phase) { desk.phaseChanged() }
        .onChange(of: model.paused) { desk.touch() }
    }

    /// What's on over the top; how far into it, what's next and the buttons underneath.
    private func bars(_ now: Date) -> some View {
        let ch = model.channel
        let on = [ch.now, ch.next].compactMap { $0 }.first { $0.airing(now) }
        let next = ch.next.flatMap { $0.startDate > now ? "Next: \($0.title) at \($0.startsAt)" : nil } ?? ""
        return ZStack {
            HStack(spacing: 32) {
                if ch.logo?.isEmpty == false { ChannelLogo(channel: ch, width: 152, height: 92) }
                PlayerTitle(title: on?.title ?? ch.name, subtitle: [ch.number.flatMap { $0.isEmpty ? nil : "Channel \($0)" }, ch.name].compactMap { $0 }.joined(separator: " · "), live: true, paused: model.paused && model.phase == .playing)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading).padding(.horizontal, TV.gutter).padding(.top, 60)
            VStack(alignment: .leading, spacing: 0) {
                if let on {
                    HStack(spacing: 28) {
                        Text(on.startDate.formatted(date: .omitted, time: .shortened))
                        Capsule().fill(Color.wrenCream.opacity(0.25)).frame(height: 8)
                            .overlay { GeometryReader { g in Capsule().fill(Color.wrenEmber).frame(width: max(8, g.size.width * on.progress(at: now))) } }
                        Text(on.endDate.formatted(date: .omitted, time: .shortened))
                    }
                    .font(.ui(28)).foregroundStyle(Color.wrenCream.opacity(0.75)).padding(.vertical, 14)
                }
                if desk.up { buttons(next).id(desk.opened) }
                // Changing channel shows what's on without taking the remote, so up and down keep flipping.
                else if !next.isEmpty { Text(next).font(.ui(29)).foregroundStyle(Color.wrenCream.opacity(0.7)).lineLimit(1) }
                if desk.shelf { ChannelShelf(desk: desk, model: model).padding(.horizontal, -TV.gutter).transition(.opacity.combined(with: .offset(y: 60))) }
            }
            .padding(.horizontal, TV.gutter).padding(.bottom, 52)
            .frame(maxHeight: .infinity, alignment: .bottom)
        }
    }

    private func buttons(_ next: String) -> some View {
        let favorite = state.liveFavorites.contains(model.channel.id)
        return HStack(spacing: 28) {
            Text(next).font(.ui(29)).foregroundStyle(Color.wrenCream.opacity(0.7)).lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
            if desk.flips { button("chevron.up", "Channel up") { desk.flip(1) } }
            PlayerButton(symbol: model.paused ? "play.fill" : "pause.fill", name: model.paused ? "Play" : "Pause", big: true, first: true, focus: { desk.on("play", $0) }) { _ in
                desk.touch()
                model.togglePause()
            }
            if desk.flips { button("chevron.down", "Channel down") { desk.flip(-1) } }
            HStack(spacing: 4) {
                PlayerButton(symbol: favorite ? "star.fill" : "star", name: favorite ? "Remove from favorites" : "Add to favorites", on: favorite, focus: { desk.on("favorite", $0) }) { _ in
                    desk.touch()
                    state.toggleLiveFavorite(model.channel.id)
                }
                if desk.flips {
                    PlayerButton(symbol: "rectangle.on.rectangle", name: "Channels", on: desk.shelf, pull: desk.pullList, focus: { desk.on("Channels", $0) }) { _ in desk.openShelf(!desk.shelf) }
                }
            }
            .frame(maxWidth: .infinity, alignment: .trailing)
        }
        .focusSection()
    }

    private func button(_ symbol: String, _ name: String, _ action: @escaping () -> Void) -> some View {
        PlayerButton(symbol: symbol, name: name, focus: { desk.on(name, $0) }) { _ in action() }
    }
}

/// The channels in a row under the buttons.
private struct ChannelShelf: View {
    let desk: LiveDesk
    let model: LivePlayerModel
    @State private var start: String?

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 24, style: .continuous)
        ScrollViewReader { proxy in
            ScrollView(.horizontal) {
                LazyHStack(spacing: 24) {
                    ForEach(model.channels) { ch in
                        let on = ch.id == model.channel.id
                        Press(name: [ch.name, ch.now?.title].compactMap { $0 }.joined(separator: ", "), first: ch.id == start, action: { if !on { model.tune(ch) } }) { f in
                            VStack(alignment: .leading, spacing: 4) {
                                ChannelLogo(channel: ch, width: 156, height: 88)
                                Spacer(minLength: 0)
                                Text([ch.number, ch.name].compactMap { $0?.isEmpty == false ? $0 : nil }.joined(separator: "  ")).font(.ui(28, .semibold)).lineLimit(1)
                                Text(ch.now?.title ?? " ").font(.ui(25)).foregroundStyle(Color.wrenMuted).lineLimit(1)
                            }
                            .padding(24).frame(width: 380, height: 248, alignment: .leading)
                            .background(Color.wrenRaisedHigh.opacity(0.85), in: shape)
                            .overlay(shape.strokeBorder(f ? Color.wrenCream : on ? .wrenEmber : .white.opacity(0.09), lineWidth: f ? 6 : on ? 4 : 2))
                        }
                        .id(ch.id)
                    }
                }
                .padding(.vertical, 20)
            }
            .contentMargins(.horizontal, TV.gutter, for: .scrollContent)
            .scrollIndicators(.hidden).scrollClipDisabled()
            .frame(height: 288)
            .onAppear {
                proxy.scrollTo(model.channel.id, anchor: .leading)
                start = model.channel.id
            }
        }
        .padding(.top, 16)
        .focusSection()
    }
}

private struct LiveFailed: View {
    let name: String?
    let why: String
    let retry: (() -> Void)?
    let next: (() -> Void)?
    let close: () -> Void

    var body: some View {
        VStack(spacing: 20) {
            Text(name.map { "\($0) isn’t playing" } ?? "Can’t play this channel").font(.heading(size: 56)).multilineTextAlignment(.center)
            Text(why).font(.ui(32)).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).frame(maxWidth: 1120)
            HStack(spacing: 24) {
                if let retry { PillButton("Try again", symbol: "arrow.clockwise", primary: true, first: true, action: retry) }
                if let next { PillButton("Next channel", action: next) }
                PillButton("Close", first: retry == nil, action: close)
            }
            .padding(.top, 28)
        }
        .frame(width: 1920, height: 1080)
        // The last picture can still be up behind it.
        .background(Color.black.opacity(0.82))
    }
}
