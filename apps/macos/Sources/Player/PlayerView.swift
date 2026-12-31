import AVKit
import SwiftUI

/// The player. It fills the window it was started from; Back (or Esc)
/// returns to the page underneath, just as it was left.
struct PlayerView: View {
    @Environment(AppState.self) private var state
    let target: PlayTarget
    let close: () -> Void

    @State private var model: PlayerModel?
    @State private var menus = MenuHost()
    @State private var up = true
    @State private var scrubbing = false
    @State private var hide: Task<Void, Never>?

    var body: some View {
        ZStack {
            Color.black
            if let model {
                PlayerContent(model: model, up: up, scrubbing: $scrubbing, close: close)
            }
            KeyCatcher(handle: key).frame(width: 0, height: 0)
        }
        .menuHost(menus)
        .ignoresSafeArea()
        .preferredColorScheme(.dark)
        .onAppear {
            guard model == nil else { return }
            // Downloads play without a connection; progress still syncs when there is one.
            guard let api = state.api ?? (target.localFile != nil ? WrenTVAPI(baseURL: state.serverURL ?? URL(string: "http://localhost:32500")!) : nil) else { return close() }
            let m = PlayerModel(target: target, api: api)
            let downloads = state.downloads
            let who = downloads.viewer
            m.onLocalProgress = { id, pos, dur in downloads.savePosition(id, position: pos, duration: dur, for: who) }
            model = m
            m.start()
            poke()
        }
        .onDisappear {
            hide?.cancel()
            NSCursor.setHiddenUntilMouseMoves(false)
            model?.stop()
            // Let the server hear where it stopped before the pages ask.
            Task {
                try? await Task.sleep(for: .milliseconds(600))
                state.refreshTick += 1
            }
        }
        .onContinuousHover { if case .active = $0 { poke() } }
        .onChange(of: model?.closeRequested) { _, v in if v == true { close() } }
        .onChange(of: holding) { poke() }
    }

    /// Something that keeps the controls up for as long as it lasts.
    private var holding: Bool {
        guard let m = model else { return false }
        return menus.open != nil || m.paused || m.shelfOpen || scrubbing || m.phase != .playing
    }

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

    private func key(_ e: NSEvent) -> Bool {
        guard let m = model else { return false }
        defer { poke() }
        switch e.keyCode {
        case Key.escape:
            if menus.open != nil { menus.close() }
            else if m.statsOpen { m.statsOpen = false }
            else if m.shelfOpen { m.shelfOpen = false }
            else { close() }
            return true
        case Key.space: m.togglePause(); return true
        case Key.left: m.seek(by: -10); return true
        case Key.right: m.seek(by: 10); return true
        case Key.up: m.setVolume(m.volume + 0.1); return true
        case Key.down: m.setVolume(m.volume - 0.1); return true
        default: break
        }
        switch e.charactersIgnoringModifiers?.lowercased() {
        case "m": m.toggleMute()
        case "i": m.statsOpen.toggle()
        case "f": NSApp.keyWindow?.toggleFullScreen(nil)
        case "e":
            guard m.episode != nil else { return false }
            m.shelfOpen.toggle()
        case "s":
            guard m.skip != nil else { return false }
            m.skipNow()
        default: return false
        }
        return true
    }
}

extension PlayerModel {
    func skipNow() {
        switch skip {
        case .recap: skipRecap()
        case .intro: skipIntro()
        case .credits: skipCredits()
        case nil: break
        }
    }
}

private struct PlayerContent: View {
    @Environment(AppState.self) private var state
    @Bindable var model: PlayerModel
    let up: Bool
    @Binding var scrubbing: Bool
    let close: () -> Void
    private let look = SubtitleLook.shared
    @State private var height: CGFloat = 800

    var body: some View {
        ZStack {
            switch model.phase {
            case .loading: Waiting(text: "Preparing…")
            case .pending(let why): Waiting(text: why)
            case .error(let why): failed(why)
            case .playing, .ended: playing
            }
            if up || !isPlaying {
                VStack(spacing: 0) {
                    PlayerTopBar(title: model.title, subtitle: model.subtitle, close: close)
                    Spacer(minLength: 0)
                }
                .transition(.opacity)
            }
            if isPlaying, model.statsOpen {
                StatsPanel(model: model)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
                    .padding(.top, 88).padding(.trailing, 28)
                    .transition(.opacity)
            }
        }
        .animation(.wren(0.25), value: model.statsOpen)
        .foregroundStyle(Color.wrenCream)
    }

    private var isPlaying: Bool { model.phase == .playing || model.phase == .ended }

    /// The line to draw; mpv draws its own.
    private var shownCue: AttributedString? {
        if let c = model.cue { return c }
        let mpvHas = model.mpvTracks.contains { $0.type == "sub" && $0.selected }
        return model.stylingSubtitles && !mpvHas ? "This is how subtitles will look" : nil
    }

    private var playing: some View {
        ZStack {
            video
            // Both players share these controls, so clicks go to us, not the video view.
            Color.clear
                .contentShape(Rectangle())
                .pointerStyle(.default)
                .onTapGesture(count: 2) { NSApp.keyWindow?.toggleFullScreen(nil) }
                .onTapGesture { model.shelfOpen ? (model.shelfOpen = false) : model.togglePause() }
            if up { PlayerScrims().transition(.opacity) }
            if model.buffering || model.seekTarget != nil && !model.paused { WrenSpinner() }
            if let cue = shownCue {
                CueText(cue, style: look.style, height: height)
                    .padding(.bottom, look.style.bottom(56, clear: cueRoom == 56 ? 0 : cueRoom, height: height))
                    .frame(maxHeight: .infinity, alignment: .bottom)
                    .allowsHitTesting(false)
            }
            note
            if up {
                PlayerBar(model: model, scrubbing: $scrubbing)
                    .frame(maxHeight: .infinity, alignment: .bottom)
                    .transition(.opacity)
            }
            offers
        }
        .onGeometryChange(for: CGFloat.self, of: \.size.height) { height = $0 }
        .onChange(of: look.style) { model.applySubtitleStyle() }
        .onChange(of: cueRoom == 56 ? 0 : cueRoom / max(height, 1), initial: true) { model.covered = $1 }
        .animation(.wren(0.32), value: model.shelfOpen)
        .animation(.wren(0.3), value: model.skip)
    }

    @ViewBuilder
    private var video: some View {
        if model.engine == "mpv", let c = model.mpv {
            MPVVideoView(controller: c) { model.attach($0) }
        } else if let p = model.avPlayer {
            AVPlayerViewRep(player: p)
        }
    }

    /// How far up a line of subtitles sits, clear of what's under it.
    private var cueRoom: CGFloat {
        if model.shelfOpen { return 372 }
        if nextCard { return 296 }
        return up ? 138 : 56
    }

    private var nextCard: Bool {
        model.phase == .ended ? model.upNext != nil : model.skip == .credits && model.nextEpisode != nil
    }

    @ViewBuilder
    private var note: some View {
        let sub = model.subtitleNote
        if sub != nil || model.notice != nil {
            HStack(spacing: 9) {
                if sub?.done == true {
                    Image(systemName: "checkmark").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenGood)
                } else if sub?.busy ?? model.looking {
                    ProgressView().controlSize(.small)
                }
                Text(sub?.text ?? model.notice ?? "").font(.system(size: 13.5, weight: .medium))
            }
            .padding(.horizontal, 16).frame(minHeight: 38)
            .background(Color.wrenRaised.opacity(0.94), in: Capsule())
            .overlay(Capsule().strokeBorder(.white.opacity(0.1)))
            .frame(maxHeight: .infinity, alignment: .bottom)
            .padding(.bottom, model.cue == nil ? (model.shelfOpen ? 372 : up ? 138 : 56) : cueRoom + 74)
            .allowsHitTesting(false)
            .transition(.opacity)
            .accessibilityAddTraits(.updatesFrequently)
        }
    }

    /// Skip, and the next episode.
    @ViewBuilder
    private var offers: some View {
        Group {
            if model.phase == .ended, let next = model.upNext {
                NextCard(next: next, counts: true, play: model.playNext, stay: close)
            } else if model.phase == .playing, !model.shelfOpen, model.skip == .credits, let next = model.nextEpisode {
                // It waits here for the viewer, however long the credits are.
                NextCard(next: next, counts: false, play: model.skipCredits, stay: model.dismissCredits)
            } else if model.phase == .playing, !model.shelfOpen, let k = model.skip {
                Button { model.skipNow() } label: {
                    Text(k == .recap ? "Skip recap" : k == .intro ? "Skip intro" : "Skip credits")
                }
                .buttonStyle(.primaryCapsule)
                .help("S")
            }
        }
        .padding(.trailing, 28)
        .padding(.bottom, up ? 136 : 44)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
        .transition(.opacity.combined(with: .offset(y: 10)))
    }

    private func failed(_ why: String) -> some View {
        ZStack {
            RemoteImage(url: state.api?.imageURL(model.episode?.backdropPath ?? model.episode?.stillPath, size: "w1280"))
                .blur(radius: 30).opacity(0.25).clipped()
            VStack(spacing: 14) {
                Text("Can’t play this right now").font(.heading(size: 26))
                Text(why).font(.system(size: 15)).foregroundStyle(Color.wrenMuted)
                    .multilineTextAlignment(.center).frame(maxWidth: 480)
                HStack(spacing: 10) {
                    Button { model.retry() } label: { Label("Try again", systemImage: "arrow.clockwise") }.buttonStyle(.primaryCapsule)
                    if !model.isOffline {
                        Button("Try another version") { model.tryAnotherVersion() }.buttonStyle(.glassCapsule)
                        Button { model.lookForVersions() } label: {
                            HStack(spacing: 8) {
                                if model.looking { ProgressView().controlSize(.small) }
                                Text(model.looking ? "Looking…" : "Look for new versions")
                            }
                        }
                        .buttonStyle(.glassCapsule)
                        .disabled(model.looking)
                    }
                }
                .padding(.top, 8)
                Text(model.notice ?? " ").font(.system(size: 13)).foregroundStyle(Color.wrenMuted)
            }
            .padding(40)
        }
    }
}

/// A turning ember ring: the player's one spinner.
struct WrenSpinner: View {
    var size: CGFloat = 46
    @State private var turning = false

    var body: some View {
        Circle().trim(from: 0, to: 0.28)
            .stroke(Color.wrenCream, style: StrokeStyle(lineWidth: size / 13, lineCap: .round))
            .background(Circle().stroke(Color.wrenCream.opacity(0.18), lineWidth: size / 13))
            .frame(width: size, height: size)
            .rotationEffect(.degrees(turning ? 360 : 0))
            .shadow(color: .black.opacity(0.4), radius: 8)
            .onAppear { withAnimation(.linear(duration: 0.9).repeatForever(autoreverses: false)) { turning = true } }
            .allowsHitTesting(false)
            .accessibilityLabel("Loading")
    }
}

private struct Waiting: View {
    let text: String
    var body: some View {
        VStack(spacing: 18) {
            WrenSpinner()
            Text(text).font(.system(size: 15)).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).frame(maxWidth: 480)
        }
    }
}

/// Darkens the picture behind the controls. Pure black: the app's own ground would light up the bars around the picture.
struct PlayerScrims: View {
    var body: some View {
        LinearGradient(stops: [.init(color: .black.opacity(0.85), location: 0), .init(color: .black.opacity(0), location: 0.22),
                               .init(color: .black.opacity(0), location: 0.6), .init(color: .black.opacity(0.9), location: 1)],
                       startPoint: .top, endPoint: .bottom)
            .allowsHitTesting(false)
    }
}

/// The way back, and what's on.
struct PlayerTopBar<Extra: View>: View {
    let title: String
    let subtitle: String?
    let close: () -> Void
    @ViewBuilder var extra: Extra

    init(title: String, subtitle: String?, close: @escaping () -> Void, @ViewBuilder extra: () -> Extra = { EmptyView() }) {
        self.title = title
        self.subtitle = subtitle
        self.close = close
        self.extra = extra()
    }

    var body: some View {
        HStack(spacing: 16) {
            Button(action: close) { Image(systemName: "chevron.left") }
                .buttonStyle(RoundStyle())
                .accessibilityLabel("Back")
                .help("Back (Esc)")
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.heading(size: 20)).lineLimit(1)
                if let subtitle, !subtitle.isEmpty {
                    Text(subtitle).font(.system(size: 13.5)).foregroundStyle(Color.wrenCream.opacity(0.75)).lineLimit(1)
                }
            }
            extra
            Spacer(minLength: 0)
        }
        .shadow(color: .black.opacity(0.4), radius: 6)
        .padding(.horizontal, 28).padding(.top, 24)
    }
}

// MARK: The bar

private struct PlayerBar: View {
    @Bindable var model: PlayerModel
    @Binding var scrubbing: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Timeline(model: model, scrubbing: $scrubbing)
            PlayerControls {
                HStack(spacing: 6) {
                    Text(formatClock(model.shown))
                    Text("−" + formatClock(max(0, model.duration - model.shown))).opacity(0.6)
                }
                .font(.system(size: 13.5, weight: .medium).monospacedDigit())
                .fixedSize()
                VolumeControl(volume: Double(model.volume), muted: model.muted, set: { model.setVolume(Float($0)) }, mute: model.toggleMute)
            } center: {
                RoundButton("gobackward.10", "Back 10 seconds", filled: false) { model.seek(by: -10) }
                PlayPauseButton(paused: model.paused) { model.togglePause() }
                RoundButton("goforward.10", "Forward 10 seconds", filled: false) { model.seek(by: 10) }
            } trailing: {
                if model.episode != nil {
                    RoundButton("rectangle.on.rectangle", "Episodes", on: model.shelfOpen, filled: false) { model.shelfOpen.toggle() }
                }
                if !model.chapters.isEmpty { ChaptersButton(model: model) }
                if hasAudio { AudioButton(model: model) }
                if hasSubtitles { SubtitlesButton(model: model) }
                if !model.isOffline { VersionsButton(model: model) }
                RoundButton("info.circle", "Stats", on: model.statsOpen, filled: false) { model.statsOpen.toggle() }
            }
            .padding(.top, 6)
            if model.shelfOpen {
                PlayerShelf(model: model)
                    .padding(.top, 14)
                    .transition(.opacity.combined(with: .offset(y: 40)))
            }
        }
        .padding(.horizontal, 28).padding(.bottom, 22)
    }

    private var hasAudio: Bool {
        model.engine == "mpv" ? model.mpvTracks.contains { $0.type == "audio" } : !model.audioStreams.isEmpty
    }

    private var hasSubtitles: Bool {
        model.engine == "mpv" || !model.avSubtitles.isEmpty || model.onlineSubtitles || !model.sideTracks.isEmpty
    }
}

/// The row under the timeline: play stays in the middle of the picture,
/// whatever is on either side of it.
struct PlayerControls<Leading: View, Center: View, Trailing: View>: View {
    @ViewBuilder let leading: Leading
    @ViewBuilder let center: Center
    @ViewBuilder let trailing: Trailing

    var body: some View {
        HStack(spacing: 14) {
            HStack(spacing: 10) { leading }.frame(maxWidth: .infinity, alignment: .leading)
            HStack(spacing: 14) { center }.fixedSize()
            HStack(spacing: 10) { trailing }.frame(maxWidth: .infinity, alignment: .trailing)
        }
    }
}

struct PlayPauseButton: View {
    let paused: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: paused ? "play.fill" : "pause.fill")
                .font(.system(size: 21)).contentTransition(.symbolEffect(.replace))
        }
        .buttonStyle(PlayButtonStyle())
        .tip(paused ? "Play" : "Pause")
    }
}

private struct PlayButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .foregroundStyle(Color.wrenInk)
            .frame(width: 54, height: 54)
            .background(Color.wrenCream, in: Circle())
            .contentShape(Circle())
            .scaleEffect(configuration.isPressed ? 0.94 : 1)
            .animation(.wren(0.15), value: configuration.isPressed)
            .handPointer()
    }
}

/// Mute, with a slider that opens beside it under the pointer.
struct VolumeControl: View {
    let volume: Double
    let muted: Bool
    let set: (Double) -> Void
    let mute: () -> Void
    @State private var open = false
    @State private var dragging = false

    var body: some View {
        let level = muted ? 0 : volume
        HStack(spacing: 2) {
            RoundButton(level == 0 ? "speaker.slash.fill" : level < 0.34 ? "speaker.wave.1.fill" : level < 0.67 ? "speaker.wave.2.fill" : "speaker.wave.3.fill",
                        muted ? "Unmute" : "Mute", filled: false, action: mute)
            GeometryReader { g in
                ZStack(alignment: .leading) {
                    Capsule().fill(Color.wrenCream.opacity(0.25)).frame(height: 4)
                    Capsule().fill(Color.wrenCream).frame(width: g.size.width * level, height: 4)
                    Circle().fill(Color.wrenCream).frame(width: 12, height: 12).offset(x: (g.size.width - 12) * level)
                }
                .frame(maxHeight: .infinity)
                .contentShape(Rectangle())
                .handPointer()
                .gesture(DragGesture(minimumDistance: 0)
                    .onChanged { dragging = true; set(min(max($0.location.x / g.size.width, 0), 1)) }
                    .onEnded { _ in dragging = false })
            }
            .frame(width: 92, height: 44)
            .opacity(open || dragging ? 1 : 0)
            .frame(width: open || dragging ? 98 : 0, alignment: .leading)
            .clipped()
            .accessibilityRepresentation { Slider(value: Binding(get: { level }, set: set), in: 0...1) { Text("Volume") } }
        }
        .onHover { open = $0 }
        .animation(.wren(0.25), value: open)
    }
}

/// The film's length: where it is, its chapters, and somewhere to drag.
private struct Timeline: View {
    @Bindable var model: PlayerModel
    @Binding var scrubbing: Bool
    @State private var hover: Double?
    @State private var drag: Double?

    var body: some View {
        GeometryReader { g in
            let length = max(model.duration, 1)
            let w = max(g.size.width, 1)
            let x = { (t: Double) in w * CGFloat(min(max(t / length, 0), 1)) }
            let at = drag ?? model.shown
            let live = hover != nil || drag != nil
            ZStack(alignment: .leading) {
                ZStack(alignment: .leading) {
                    Rectangle().fill(Color.wrenCream.opacity(0.25))
                    Rectangle().fill(Color.wrenCream.opacity(0.3)).frame(width: x(model.ready)).opacity(model.ready > model.position ? 1 : 0)
                    ForEach([model.markers.recap, model.markers.intro, model.markers.credits].compactMap { $0 }, id: \.start) { r in
                        Rectangle().fill(Color.wrenEmber.opacity(0.4)).frame(width: max(2, x(r.end) - x(r.start))).offset(x: x(r.start))
                    }
                    Rectangle().fill(Color.wrenEmber).frame(width: x(at))
                    ForEach(model.chapters.filter { $0.start > 0.5 }, id: \.start) { c in
                        Rectangle().fill(Color.wrenBackground.opacity(0.7)).frame(width: 2).offset(x: x(c.start) - 1)
                    }
                }
                .frame(height: live ? 6 : 4)
                .clipShape(Capsule())
                Circle().fill(Color.wrenCream)
                    .frame(width: 14, height: 14)
                    .shadow(color: .black.opacity(0.4), radius: 3)
                    .scaleEffect(live ? 1 : 0.01)
                    .offset(x: x(at) - 7)
            }
            .frame(maxHeight: .infinity)
            .overlay(alignment: .topLeading) {
                if let t = drag ?? hover { bubble(t, x: x(t), width: w) }
            }
            .contentShape(Rectangle())
            .handPointer()
            .onContinuousHover { p in
                if case .active(let at) = p { hover = min(max(at.x / w, 0), 1) * length } else { hover = nil }
            }
            .gesture(DragGesture(minimumDistance: 0)
                .onChanged { v in
                    scrubbing = true
                    drag = min(max(v.location.x / w, 0), 1) * length
                }
                .onEnded { _ in
                    // The model holds the spot until the picture gets there.
                    if let drag { model.seek(to: drag) }
                    drag = nil
                    scrubbing = false
                })
            .animation(.wren(0.18), value: live)
        }
        .frame(height: 22)
        .accessibilityRepresentation {
            Slider(value: Binding(get: { model.shown }, set: { model.seek(to: $0) }), in: 0...max(model.duration, 1)) { Text("Position") }
        }
    }

    private func bubble(_ t: Double, x: CGFloat, width: CGFloat) -> some View {
        let name = model.chapters.last { $0.start <= t + 0.01 }.map(\.title) ?? ""
        return VStack(spacing: 1) {
            Text(formatClock(t)).font(.system(size: 13, weight: .semibold).monospacedDigit())
            if !name.isEmpty { Text(name).font(.system(size: 11)).foregroundStyle(Color.wrenMuted).lineLimit(1) }
        }
        .padding(.horizontal, 10).padding(.vertical, 5)
        .background(Color.wrenRaised.opacity(0.96), in: RoundedRectangle(cornerRadius: 8))
        .fixedSize()
        .frame(width: 0)
        .offset(x: min(max(x, 34), width - 34), y: name.isEmpty ? -32 : -45)
        .allowsHitTesting(false)
    }
}

// MARK: Its menus

private func barButton(_ open: Bool) -> RoundStyle { RoundStyle(on: open, filled: false) }

private struct ChaptersButton: View {
    let model: PlayerModel

    var body: some View {
        MenuButton(id: "chapters", above: true, minWidth: 264, style: barButton) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(model.chapters.enumerated()), id: \.offset) { i, c in
                    MenuRow(c.title.isEmpty ? "Chapter \(i + 1)" : c.title, selected: model.currentChapter == c, trailing: formatClock(c.start)) {
                        model.seek(toChapter: c)
                    }
                }
            }
        } label: { Image(systemName: "list.bullet") }
            .tip("Chapters")
    }
}

private struct VersionsButton: View {
    let model: PlayerModel

    var body: some View {
        MenuButton(id: "versions", above: true, minWidth: 264, style: barButton) { VersionsMenu(model: model) } label: {
            Image(systemName: "square.stack.3d.up")
        }
        .tip("Version")
    }
}

private struct VersionsMenu: View {
    let model: PlayerModel

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            MenuHeading("Version")
            ForEach(model.versions) { v in
                MenuRow(v.label, selected: model.fileId == v.id) { model.selectVersion(v.id) }
            }
            if model.versions.isEmpty { MenuRow("The best one for this Mac", selected: true) {} }
            MenuDivider()
            MenuHeading("Trouble playing?")
            MenuRow("Try another version", detail: "Keeps your place", symbol: "square.stack") { model.tryAnotherVersion() }
            MenuRow(model.looking ? "Looking for new versions…" : "Look for new versions", detail: "Searches while this keeps playing",
                    symbol: "arrow.clockwise", spinning: model.looking) { model.lookForVersions() }
        }
    }
}

private struct AudioButton: View {
    let model: PlayerModel

    var body: some View {
        MenuButton(id: "audio", above: true, minWidth: 230, style: barButton) { AudioMenu(model: model) } label: {
            Image(systemName: "waveform")
        }
        .tip("Audio")
    }
}

private struct AudioMenu: View {
    let model: PlayerModel

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            MenuHeading("Audio")
            if model.engine == "mpv" {
                ForEach(model.mpvTracks.filter { $0.type == "audio" }) { t in
                    MenuRow(plainName(t.title), detail: t.codec?.uppercased(), selected: t.selected) { model.selectMPVTrack(t) }
                }
            } else {
                ForEach(model.audioStreams, id: \.typeIndex) { a in
                    MenuRow(plainName(a.label), selected: model.audioStreams.count == 1 || model.audioIndex == a.typeIndex) { model.selectAudio(a.typeIndex) }
                }
            }
        }
    }
}

private struct SubtitlesButton: View {
    let model: PlayerModel

    var body: some View {
        MenuButton(id: "subtitles", above: true, minWidth: 264, style: barButton) { SubtitlesMenu(model: model) } label: {
            Image(systemName: "captions.bubble")
        }
        .tip("Subtitles")
    }
}

/// A track's name without what it says twice: files often name a track for its
/// language, which gives "English · English (SDH)".
private func plainName(_ name: String) -> String {
    let parts = name.components(separatedBy: " · ")
    return parts.enumerated().filter { i, p in
        !parts[(i + 1)...].contains { $0.caseInsensitiveCompare(p) == .orderedSame || $0.lowercased().hasPrefix(p.lowercased() + " ") }
    }.map(\.element).joined(separator: " · ")
}

/// Subtitles in the viewer's language first, then the rest.
private struct SubtitlesMenu: View {
    let model: PlayerModel
    @State private var page = Page.list

    private enum Page { case list, style, timing, languages }

    private struct Sub: Identifiable {
        var id: String
        var title: String
        var detail: String
        var lang: String?
        var on: Bool
        /// Found online, rather than in the file.
        var online = false
        /// Only the lines in another language.
        var forced = false
        var pick: () -> Void
    }

    var body: some View {
        switch page {
        case .list: list
        case .style:
            VStack(alignment: .leading, spacing: 0) {
                MenuRow("Subtitle style", symbol: "chevron.left", keepsOpen: true) { page = .list }
                MenuDivider()
                VStack(alignment: .leading, spacing: 6) {
                    if model.picturesOn {
                        Text("The subtitles on now are pictures, so only size and height change them.")
                            .font(.system(size: 12)).foregroundStyle(Color.wrenMuted).fixedSize(horizontal: false, vertical: true)
                    }
                    SubtitleStyleRows(compact: true)
                }
                .padding(.horizontal, 10).padding(.vertical, 4)
            }
            .frame(width: 380)
            .onAppear { model.stylingSubtitles = true }
            .onDisappear { model.stylingSubtitles = false }
        case .timing:
            VStack(alignment: .leading, spacing: 0) {
                MenuRow("Subtitle timing", symbol: "chevron.left", keepsOpen: true) { page = .list }
                MenuDivider()
                SubtitleShiftRow(shift: model.subtitleShift) { model.moveSubtitles(by: $0) }
            }
            .frame(width: 330)
        case .languages:
            VStack(alignment: .leading, spacing: 0) {
                MenuRow("More languages", symbol: "chevron.left", keepsOpen: true) { page = .list }
                MenuDivider()
                ForEach(others) { row($0) }
            }
        }
    }

    private var others: [Sub] {
        let mine = viewerLanguage
        return listed.filter { !sameLanguage($0.lang, mine) }
    }

    /// The file's own come first and switch to one from online by themselves
    /// when they don't work, so those are only listed for a language the file
    /// doesn't have in full, or while one is on.
    private var listed: [Sub] {
        let all = subs
        let own = all.filter { !$0.online && !$0.forced }
        return all.filter { s in !s.online || s.on || !own.contains { sameLanguage($0.lang, s.lang) } }
    }

    @ViewBuilder
    private var list: some View {
        let mine = viewerLanguage
        let all = listed
        let first = all.filter { sameLanguage($0.lang, mine) }
        let rest = others
        let finding = model.autoLanguage != nil && model.subtitleNote?.busy == true
        VStack(alignment: .leading, spacing: 0) {
            // Why these come first.
            MenuHeading("Subtitles", note: "Default: \(languageName(mine))")
            ForEach(first) { row($0) }
            if first.allSatisfy(\.forced), model.onlineSubtitles {
                MenuRow(languageName(mine), detail: finding ? "Finding the best match…" : "Finds the best match online", selected: false, spinning: finding) {
                    model.findSubtitles(mine)
                }
            }
            // One in another language is here too while it's on.
            ForEach(rest.filter(\.on)) { row($0) }
            MenuRow("Off", selected: !all.contains(where: \.on)) {
                model.engine == "mpv" ? model.chooseMPVSubtitle(nil) : model.selectAVSubtitle(nil)
            }
            MenuDivider()
            if model.canSwapSubtitles {
                MenuRow("Wrong subtitles? Try another", symbol: "arrow.triangle.2.circlepath") { model.wrongSubtitles() }
            }
            if model.canMoveSubtitles {
                MenuRow("Subtitle timing", symbol: "timer", trailing: model.subtitleShift == 0 ? "›" : "Moved  ›", keepsOpen: true) { page = .timing }
            }
            MenuRow("Subtitle style", symbol: "textformat.size", trailing: "›", keepsOpen: true) { page = .style }
            if !rest.isEmpty {
                MenuRow("More languages", symbol: "globe", trailing: "\(rest.count)  ›", keepsOpen: true) { page = .languages }
            }
        }
    }

    private func isForced(_ t: SubtitleTrack?, _ name: String) -> Bool {
        t?.forced == true || name.localizedCaseInsensitiveContains("forced")
    }

    private func row(_ s: Sub) -> some View { MenuRow(plainName(s.title), detail: s.detail, selected: s.on, action: s.pick) }

    private var viewerLanguage: String {
        if let l = model.prefs?.subtitleLanguage, !l.isEmpty { return l }
        return model.autoLanguage ?? Locale.current.language.languageCode?.identifier(.alpha2) ?? "en"
    }

    private var subs: [Sub] {
        var out: [Sub] = []
        if model.engine == "mpv" {
            for t in model.mpvTracks where t.type == "sub" {
                out.append(Sub(id: "m\(t.id)", title: t.title, detail: t.external ? "Found online" : PlayerModel.isPicture(t.codec) ? "In this file, as pictures" : "In this file", lang: t.lang, on: t.selected, online: t.external, forced: isForced(nil, t.title)) {
                    model.chooseMPVSubtitle(t)
                })
            }
            // Only one download is loaded at a time; the others wait here.
            for t in model.sideTracks where t.index != model.sideOn && !model.mpvTracks.contains(where: { $0.external && $0.title.contains(t.title ?? "—") }) {
                out.append(side(t, on: false))
            }
        } else {
            for o in model.avSubtitles {
                let t = model.subtitles.first { $0.index < 10000 && (o.displayName.hasSuffix("(\($0.index + 1))") || o.displayName.contains("(\($0.index + 1)) - ")) }
                let lang = t?.language ?? o.locale?.language.languageCode?.identifier(.alpha2)
                let on = model.sideSubtitle == nil && model.avSubtitle == o
                out.append(Sub(id: "a\(o.displayName)", title: t?.label ?? o.displayName, detail: "In this file",
                               lang: lang, on: on, forced: isForced(t, o.displayName)) { model.selectAVSubtitle(o) })
            }
            for t in model.sideTracks { out.append(side(t, on: model.sideOn == t.index)) }
        }
        return out
    }

    private func side(_ t: SubtitleTrack, on: Bool) -> Sub {
        let name = t.language.map(languageName) ?? "Subtitles"
        return Sub(id: "s\(t.index)", title: name, detail: ["Found online", t.title?.replacingOccurrences(of: " (online)", with: "")].compactMap { $0 }.joined(separator: " · "),
                   lang: t.language, on: on, online: true) { Task { try? await model.showSideSubtitle(t) } }
    }
}

// MARK: Episodes

/// The show's episodes, under the controls.
private struct PlayerShelf: View {
    let model: PlayerModel
    @State private var seasons: [Item] = []
    @State private var seasonId: String?
    @State private var episodes: [Item]?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            SeasonBar(seasons: seasons, seasonId: $seasonId, count: episodes?.count, above: true)
            EpisodeStrip(episodes: episodes, current: model.itemId, label: "Playing", width: 212, compact: true, inset: 0) { e in
                guard e.id != model.itemId else { return }
                model.shelfOpen = false
                model.playEpisode(e)
            }
        }
        .task {
            guard let ep = model.episode else { return }
            if seasonId == nil { seasonId = ep.parentId }
            if let show = ep.showId { seasons = await model.children(show).sorted { $0.seasonNumber < $1.seasonNumber } }
        }
        .task(id: seasonId) {
            guard let seasonId else { return }
            episodes = nil
            let got = await model.children(seasonId).sorted { $0.episodeNumber < $1.episodeNumber }
            if !Task.isCancelled { episodes = got }
        }
    }
}

/// Up next: during the credits it waits; once the episode is over it counts
/// down and plays.
private struct NextCard: View {
    @Environment(AppState.self) private var state
    let next: Item
    let counts: Bool
    let play: () -> Void
    let stay: () -> Void
    @State private var left = 10

    var body: some View {
        HStack(spacing: 16) {
            RemoteImage(url: state.api?.imageURL(next.stillPath ?? next.backdropPath, size: "w500"))
                .frame(width: 196, height: 110)
                .clipShape(RoundedRectangle(cornerRadius: 11))
            VStack(alignment: .leading, spacing: 5) {
                Text("Up next").font(.system(size: 12.5, weight: .semibold)).foregroundStyle(Color.wrenEmberText)
                Text(next.title).font(.heading(size: 17)).lineLimit(2)
                Text(next.episodeLabel).font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted)
                HStack(spacing: 8) {
                    Button(action: play) { Label(counts ? "Play in \(left)" : "Play", systemImage: "play.fill").monospacedDigit() }
                        .buttonStyle(PrimaryCapsuleStyle(height: 36))
                    Button(counts ? "Not now" : "Watch credits", action: stay).buttonStyle(.softCapsule)
                }
                .padding(.top, 6)
            }
            Spacer(minLength: 0)
        }
        .padding(16)
        .frame(width: 520)
        .background(Color(red: 0.106, green: 0.094, blue: 0.125).opacity(0.96), in: RoundedRectangle(cornerRadius: 18, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 18, style: .continuous).strokeBorder(.white.opacity(0.09)))
        .shadow(color: .black.opacity(0.5), radius: 24, y: 10)
        .task(id: next.id) {
            guard counts else { return }
            left = 10
            while left > 0 {
                try? await Task.sleep(for: .seconds(1))
                if Task.isCancelled { return }
                left -= 1
            }
            play()
        }
    }
}

// MARK: Panels

/// How the title is playing, refreshed every second.
private struct StatsPanel: View {
    let model: PlayerModel
    @State private var rows: [(String, String)] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Stats").font(.heading(size: 15))
                Spacer()
                Button { model.statsOpen = false } label: { Image(systemName: "xmark") }
                    .buttonStyle(RoundStyle(size: 28, filled: false))
                    .accessibilityLabel("Close")
            }
            Grid(alignment: .topLeading, horizontalSpacing: 14, verticalSpacing: 6) {
                ForEach(Array(rows.enumerated()), id: \.offset) { _, r in
                    GridRow {
                        Text(r.0).foregroundStyle(Color.wrenMuted)
                        Text(r.1).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            .font(.system(size: 12.5).monospacedDigit())
        }
        .padding(16)
        .frame(width: 360, alignment: .leading)
        .background(Color(red: 0.106, green: 0.094, blue: 0.125).opacity(0.95), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(.white.opacity(0.09)))
        .task {
            while !Task.isCancelled {
                rows = model.stats()
                try? await Task.sleep(for: .seconds(1))
            }
        }
    }
}

/// The picture alone. AVPlayerView puts a loading circle of its own over it
/// when it waits, under ours, even with its controls off.
struct AVPlayerViewRep: NSViewRepresentable {
    let player: AVPlayer

    func makeNSView(context: Context) -> Picture { Picture(player) }

    func updateNSView(_ v: Picture, context: Context) {
        if v.playerLayer.player !== player { v.playerLayer.player = player }
    }

    final class Picture: NSView {
        let playerLayer = AVPlayerLayer()

        init(_ player: AVPlayer) {
            super.init(frame: .zero)
            playerLayer.player = player
            playerLayer.videoGravity = .resizeAspect
            layer = playerLayer
            wantsLayer = true
        }

        required init?(coder: NSCoder) { fatalError("not used") }
    }
}
