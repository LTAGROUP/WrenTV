import AVKit
import SwiftUI

/// The full-screen live player, with the film player's controls: channel up
/// and down take the place of the 10 second steps.
struct LivePlayerView: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    let target: LiveTarget

    @State private var model: LivePlayerModel?
    @State private var up = true
    @State private var hide: Task<Void, Never>?
    @State private var pip: AVPictureInPictureController?
    @State private var fill = false
    @State private var list = false
    @State private var now = Date()

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if let model { content(model) } else { WrenSpinner() }
        }
        .foregroundStyle(Color.wrenCream)
        .statusBarHidden(!up)
        .persistentSystemOverlays(.hidden)
        .background { keys }
        .task {
            guard model == nil, let api = state.api else { return }
            var channels = state.liveChannels
            if channels.isEmpty { channels = (try? await api.liveChannels()) ?? [] }
            state.liveChannels = channels
            guard let ch = channels.first(where: { $0.id == target.channelId }) else { dismiss(); return }
            let list = target.channelIds.map { ids in
                // By id, not a search per channel: a big provider's guide has thousands.
                let byId = Dictionary(channels.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
                return ids.compactMap { byId[$0] }
            }
                ?? target.group.map { g in channels.filter { $0.group == g } } ?? channels
            let m = LivePlayerModel(api: api, channel: ch, channels: list)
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
            model?.stop()
        }
        .onChange(of: holding) { poke() }
    }

    @ViewBuilder
    private func content(_ model: LivePlayerModel) -> some View {
        let playing = model.phase == .playing
        let program = airing(model.channel)
        GeometryReader { g in
            let i = g.safeAreaInsets
            let shape = PlayerShape(CGSize(width: g.size.width + i.leading + i.trailing, height: g.size.height + i.top + i.bottom))
            ZStack {
                VideoLayerView(player: model.player, fill: fill, pip: $pip)
                    .contentShape(Rectangle())
                    .onTapGesture(count: 2) { withAnimation(.wren()) { fill.toggle() } }
                    .onTapGesture(perform: tap)
                    .gesture(DragGesture(minimumDistance: 40).onEnded { v in
                        // Swipe up for the next channel, down for the one before.
                        guard abs(v.translation.height) > abs(v.translation.width) else { return }
                        step(v.translation.height < 0 ? 1 : -1)
                    })
                    .ignoresSafeArea()
                    .accessibilityElement()
                    .accessibilityLabel("Video")
                    .accessibilityAction { model.togglePause() }
                if up || !playing { PlayerScrims(shape: shape).transition(.opacity) }
                switch model.phase {
                case .loading:
                    VStack(spacing: 18) {
                        WrenSpinner()
                        Text("Tuning to \(model.channel.name)…").font(.callout).foregroundStyle(Color.wrenMuted)
                    }
                case .error(let why): failed(model, why)
                case .playing:
                    if model.buffering { WrenSpinner(size: up && shape == .sideways ? 88 : 46) }
                }
                if up || !playing {
                    PlayerTopBar(title: program?.title ?? model.channel.name,
                                 subtitle: program == nil ? model.channel.number.map { "Channel \($0)" } : [model.channel.number, model.channel.name].compactMap { $0 }.joined(separator: " · "),
                                 live: true, shape: shape, picture: playing, fill: $fill, pip: pip) { dismiss() }
                        .frame(maxHeight: .infinity, alignment: .top)
                        .transition(.opacity)
                    if shape == .sideways, playing { transport(model, big: true).transition(.opacity) }
                    if !failing(model) {
                        PlayerDeck(shape: shape) {
                            line(program)
                        } times: {
                            times(program, spread: shape == .upright)
                        } play: {
                            transport(model, big: shape == .upright)
                        } buttons: {
                            if model.channels.count > 1 {
                                RoundButton("list.bullet", "Channels", size: 42, on: list, filled: false) { list.toggle() }
                            }
                        }
                        .frame(maxHeight: .infinity, alignment: .bottom)
                        .transition(.opacity)
                    }
                }
                if list {
                    PlayerSheet(shape: shape, room: g.size, close: { list = false }) { ChannelMenu(model: model, now: now) }
                }
            }
            .frame(width: g.size.width, height: g.size.height)
        }
        .animation(.wren(0.25), value: list)
    }

    private func failing(_ m: LivePlayerModel) -> Bool { if case .error = m.phase { true } else { false } }

    private func failed(_ model: LivePlayerModel, _ why: String) -> some View {
        VStack(spacing: 12) {
            Image(systemName: "exclamationmark.triangle").font(.system(size: 34)).foregroundStyle(Color.wrenEmberText)
            Text("Can’t play \(model.channel.name)").font(.heading(.title2)).multilineTextAlignment(.center)
            Text(why).font(.callout).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).frame(maxWidth: 460)
            HStack(spacing: 10) {
                Button("Try again") { model.retry() }.buttonStyle(.primaryCapsule)
                if model.channels.count > 1 { Button("Next channel") { step(1) }.buttonStyle(.glassCapsule) }
            }
            .padding(.top, 8)
        }
        .padding(24)
    }

    private func transport(_ model: LivePlayerModel, big: Bool) -> some View {
        Transport(paused: model.paused, big: big,
                  back: ("chevron.up", "Previous channel", { step(-1) }),
                  ahead: ("chevron.down", "Next channel", { step(1) }),
                  canStep: model.channels.count > 1) { model.togglePause(); poke() }
    }

    private func line(_ p: LiveProgram?) -> some View {
        Capsule().fill(Color.wrenCream.opacity(0.22)).frame(height: 4)
            .overlay(alignment: .leading) {
                GeometryReader { g in Capsule().fill(Color.wrenEmber).frame(width: g.size.width * (p?.progress(at: now) ?? 1)) }
            }
            .padding(.vertical, 8)
            .accessibilityHidden(true)
    }

    @ViewBuilder
    private func times(_ p: LiveProgram?, spread: Bool) -> some View {
        HStack(spacing: 8) {
            if let p {
                Text(p.timeRange)
                if spread { Spacer() } else { Text("·") }
                Text("\(max(0, Int(p.endDate.timeIntervalSince(now) / 60))) min left")
            }
        }
        .font(.footnote.monospacedDigit()).foregroundStyle(Color.wrenCream.opacity(0.8)).lineLimit(1)
    }

    /// A keyboard's keys, on an iPad with one.
    private var keys: some View {
        Group {
            Button("Play or pause") { model?.togglePause(); poke() }.keyboardShortcut(.space, modifiers: [])
            Button("Previous channel") { step(-1) }.keyboardShortcut(.upArrow, modifiers: [])
            Button("Next channel") { step(1) }.keyboardShortcut(.downArrow, modifiers: [])
            Button("Back") { if list { list = false } else { dismiss() } }.keyboardShortcut(.escape, modifiers: [])
        }
        .opacity(0)
        .accessibilityHidden(true)
    }

    private func airing(_ ch: LiveChannel) -> LiveProgram? {
        [ch.now, ch.next].compactMap { $0 }.first { $0.startDate <= now && now < $0.endDate }
    }

    private func step(_ n: Int) {
        model?.step(n)
        poke()
    }

    /// Something that keeps the controls up for as long as it lasts.
    private var holding: Bool { list || model?.paused == true || model?.phase != .playing }

    private func poke() {
        hide?.cancel()
        if !up { withAnimation(.easeOut(duration: 0.2)) { up = true } }
        guard !holding, !UIAccessibility.isVoiceOverRunning else { return }
        hide = Task {
            try? await Task.sleep(for: .seconds(4))
            guard !Task.isCancelled, !holding else { return }
            withAnimation(.easeOut(duration: 0.3)) { up = false }
        }
    }

    private func tap() {
        if list { list = false } else if up {
            hide?.cancel()
            withAnimation(.easeOut(duration: 0.2)) { up = false }
        } else {
            poke()
        }
    }
}

/// The channels over the picture, for flipping without leaving it: those
/// around the one that's on, since a provider can have thousands.
private struct ChannelMenu: View {
    let model: LivePlayerModel
    let now: Date

    var body: some View {
        let all = model.channels
        let at = all.firstIndex { $0.id == model.channel.id } ?? 0
        let near = all[max(0, at - 60)..<min(all.count, at + 140)]
        MenuHeading("Channels", note: all.count > near.count ? "Nearest of \(all.count)" : nil)
        LazyVStack(spacing: 0) {
            ForEach(near) { ch in
                MenuRow([ch.number, ch.name].compactMap { $0 }.joined(separator: "  "),
                        detail: ch.now.flatMap { $0.endDate > now ? $0.title : nil }, selected: ch.id == model.channel.id) { model.tune(ch) }
            }
        }
    }
}
