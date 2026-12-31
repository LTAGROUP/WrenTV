import AVKit
import SwiftUI

/// The full-screen player, presented over the app.
struct PlayerView: View {
    @Environment(AppState.self) private var state
    @Environment(\.dismiss) private var dismiss
    let target: PlayTarget

    @State private var model: PlayerModel?
    @State private var up = true
    @State private var hide: Task<Void, Never>?
    @State private var menu: PlayerMenu?
    @State private var shelf = false
    @State private var stats = false
    @State private var scrubbing = false

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()
            if let model {
                PlayerContent(model: model, up: up, menu: $menu, shelf: $shelf, stats: $stats, scrubbing: $scrubbing,
                              close: { dismiss() }, poke: poke, tap: tap)
            }
        }
        .foregroundStyle(Color.wrenCream)
        .statusBarHidden(!up)
        .persistentSystemOverlays(.hidden)
        .background { if let model { PlayerKeys(model: model, poke: poke, back: back) } }
        .onAppear {
            guard model == nil else { return }
            // Downloads play without a connection; progress still syncs when there is one.
            guard let api = state.api ?? (target.localFile != nil ? WrenTVAPI(baseURL: state.serverURL ?? URL(string: "http://localhost:32500")!) : nil) else { return dismiss() }
            let m = PlayerModel(target: target, api: api, online: state.api != nil)
            let downloads = state.downloads
            let who = downloads.viewer
            m.onLocalProgress = { id, pos, dur in downloads.savePosition(id, position: pos, duration: dur, for: who) }
            model = m
            m.start()
            poke()
        }
        .onDisappear {
            hide?.cancel()
            model?.stop()
            // Let the server hear where it stopped before the pages ask.
            Task {
                try? await Task.sleep(for: .milliseconds(600))
                state.refreshTick += 1
            }
        }
        .onChange(of: model?.closeRequested) { _, v in if v == true { dismiss() } }
        .onChange(of: holding) { poke() }
        // Another episode starts with the picture clear.
        .onChange(of: model?.itemId) { menu = nil; shelf = false }
    }

    /// Something that keeps the controls up for as long as it lasts.
    private var holding: Bool {
        guard let m = model else { return false }
        return menu != nil || shelf || scrubbing || m.paused || m.phase != .playing
    }

    /// Shows the controls, then hides them after a few seconds of playback.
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

    /// A tap on the picture closes what's open over it, or shows or hides
    /// the controls.
    private func tap() {
        if menu != nil { menu = nil } else if shelf { shelf = false } else if up {
            hide?.cancel()
            withAnimation(.easeOut(duration: 0.2)) { up = false }
        } else {
            poke()
        }
    }

    private func back() {
        if menu != nil { menu = nil } else if stats { stats = false } else if shelf { shelf = false } else { dismiss() }
    }
}

enum PlayerMenu { case chapters, audio, subtitles, versions }

/// A keyboard's keys, on an iPad with one.
private struct PlayerKeys: View {
    let model: PlayerModel
    let poke: () -> Void
    let back: () -> Void

    var body: some View {
        Group {
            Button("Play or pause") { model.togglePause(); poke() }.keyboardShortcut(.space, modifiers: [])
            Button("Back 10 seconds") { model.seek(by: -10); poke() }.keyboardShortcut(.leftArrow, modifiers: [])
            Button("Forward 10 seconds") { model.seek(by: 10); poke() }.keyboardShortcut(.rightArrow, modifiers: [])
            Button("Back", action: back).keyboardShortcut(.escape, modifiers: [])
        }
        .opacity(0)
        .accessibilityHidden(true)
    }
}

private struct PlayerContent: View {
    @Environment(AppState.self) private var state
    @Bindable var model: PlayerModel
    let up: Bool
    @Binding var menu: PlayerMenu?
    @Binding var shelf: Bool
    @Binding var stats: Bool
    @Binding var scrubbing: Bool
    let close: () -> Void
    let poke: () -> Void
    let tap: () -> Void

    private let look = SubtitleLook.shared
    @State private var fill = false
    @State private var pip: AVPictureInPictureController?
    @State private var deck: CGFloat = 0

    private var isPlaying: Bool { model.phase == .playing || model.phase == .ended }

    var body: some View {
        GeometryReader { g in
            let i = g.safeAreaInsets
            let full = CGSize(width: g.size.width + i.leading + i.trailing, height: g.size.height + i.top + i.bottom)
            let shape = PlayerShape(full)
            ZStack {
                switch model.phase {
                case .loading: waiting("Preparing…")
                case .pending(let why): waiting(why)
                case .error(let why): failed(why)
                case .playing, .ended: playing(shape, full: full, room: g.size, below: i.bottom)
                }
                if up || !isPlaying {
                    PlayerTopBar(title: model.title, subtitle: model.subtitle, shape: shape, picture: isPlaying, fill: $fill, pip: pip, close: close)
                        .frame(maxHeight: .infinity, alignment: .top)
                        .transition(.opacity)
                }
                if isPlaying, stats {
                    StatsPanel(model: model, room: g.size.height - (shape == .wide ? 90 : 64)) { stats = false }
                        .padding(.horizontal, shape.margin)
                        .padding(.top, shape == .wide ? 76 : 58)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                        .transition(.opacity)
                }
                if isPlaying, let menu {
                    PlayerSheet(shape: shape, room: g.size, close: { self.menu = nil }) {
                        switch menu {
                        case .chapters: ChaptersMenu(model: model)
                        case .audio: AudioMenu(model: model)
                        case .subtitles: SubtitlesMenu(model: model)
                        case .versions: VersionsMenu(model: model)
                        }
                    }
                    .id(menu)
                }
            }
            .frame(width: g.size.width, height: g.size.height)
        }
        .animation(.wren(0.25), value: menu)
        .animation(.wren(0.25), value: stats)
        .animation(.wren(0.32), value: shelf)
        .animation(.wren(0.3), value: model.skip)
    }

    // MARK: The picture

    /// The line to draw.
    private var shownCue: AttributedString? {
        model.cue ?? (model.stylingSubtitles ? "This is how subtitles will look" : nil)
    }

    @ViewBuilder
    private func playing(_ shape: PlayerShape, full: CGSize, room: CGSize, below: CGFloat) -> some View {
        // Films are wider than this and shows about this; the words only
        // need to land near the bottom of either.
        let picture = fill ? full.height : min(full.height, full.width * 9 / 16)
        let gap = (full.height - picture) / 2
        let rest: CGFloat = shape == .wide ? 44 : 20
        let clear = up ? deck + below + 6 : rest
        ZStack {
            if let p = model.avPlayer {
                VideoLayerView(player: p, fill: fill, pip: $pip) { model.floating = $0 }
                    .contentShape(Rectangle())
                    .onTapGesture(count: 2) { withAnimation(.wren()) { fill.toggle() } }
                    .onTapGesture(perform: tap)
                    .accessibilityElement()
                    .accessibilityLabel("Video")
                    .accessibilityAction { model.togglePause() }
            }
            if up { PlayerScrims(shape: shape).transition(.opacity) }
            if let cue = shownCue {
                CueText(cue, style: look.style, height: picture)
                    .padding(.bottom, look.style.bottom(max(gap + 10, rest), clear: up ? clear : 0, height: picture))
                    // Beside an open menu rather than under it.
                    .padding(.trailing, menu != nil && shape == .sideways ? 330 + (full.width - room.width) / 2 : 0)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottom)
                    .allowsHitTesting(false)
                    .animation(.wren(0.25), value: clear)
            }
        }
        .ignoresSafeArea()
        .animation(.wren(0.25), value: menu)

        if model.phase == .playing, model.buffering || model.seekTarget != nil && !model.paused {
            // Around the play button where that's in the same place.
            WrenSpinner(size: up && shape == .sideways && !shelf ? 88 : 46)
        }
        note(shape, full: full, gap: gap)
        if up {
            if shape == .sideways, !shelf, model.phase == .playing { transport(big: true).transition(.opacity) }
            VStack(spacing: 0) {
                PlayerDeck(shape: shape) {
                    Timeline(model: model, scrubbing: $scrubbing)
                } times: {
                    PlayerTimes(model: model, spread: shape == .upright)
                } play: {
                    transport(big: shape == .upright)
                } buttons: {
                    buttons
                }
                if shelf {
                    PlayerShelf(model: model, inset: shape.margin, width: shape == .wide ? 220 : 158) { shelf = false }
                        .padding(.top, shape == .sideways ? 4 : 10)
                        .padding(.bottom, shape == .sideways ? 0 : 10)
                        .transition(.opacity.combined(with: .offset(y: 40)))
                }
            }
            .onGeometryChange(for: CGFloat.self, of: \.size.height) { deck = $0 }
            .frame(maxHeight: .infinity, alignment: .bottom)
            .transition(.opacity)
        }
        if !shelf || model.phase == .ended { offers(shape) }
    }

    private func transport(big: Bool) -> some View {
        Transport(paused: model.paused, big: big,
                  back: ("gobackward.10", "Back 10 seconds", { model.seek(by: -10); poke() }),
                  ahead: ("goforward.10", "Forward 10 seconds", { model.seek(by: 10); poke() })) { model.togglePause(); poke() }
    }

    @ViewBuilder
    private var buttons: some View {
        if model.episode != nil {
            RoundButton("rectangle.on.rectangle", "Episodes", size: 42, on: shelf, filled: false) { menu = nil; shelf.toggle() }
        }
        if !model.chapters.isEmpty { button(.chapters, "list.bullet", "Chapters") }
        if !model.audioStreams.isEmpty { button(.audio, "waveform", "Audio") }
        if !model.legibleOptions.isEmpty || model.onlineSubtitles || !model.sideTracks.isEmpty { button(.subtitles, "captions.bubble", "Subtitles") }
        if !model.isOffline { button(.versions, "square.stack.3d.up", "Version") }
        RoundButton("info.circle", "Stats", size: 42, on: stats, filled: false) { menu = nil; stats.toggle() }
    }

    private func button(_ m: PlayerMenu, _ symbol: String, _ name: String) -> some View {
        RoundButton(symbol, name, size: 42, on: menu == m, filled: false) {
            menu = menu == m ? nil : m
            if menu == .versions { model.refreshVersions() }
        }
    }

    @ViewBuilder
    private func note(_ shape: PlayerShape, full: CGSize, gap: CGFloat) -> some View {
        let sub = model.subtitleNote
        if let text = sub?.text ?? model.notice {
            PlayerNote(text: text, done: sub?.done == true, busy: sub?.busy ?? model.looking)
                .padding(.trailing, menu != nil && shape == .sideways ? 330 : 0)
                .padding(.top, shape == .upright && gap > 100 ? gap - 46 : up ? (shape == .wide ? 78 : 60) : 14)
                .frame(maxHeight: .infinity, alignment: .top)
                .transition(.opacity)
        }
    }

    /// Skip, and the next episode.
    @ViewBuilder
    private func offers(_ shape: PlayerShape) -> some View {
        Group {
            if model.phase == .ended, let next = model.upNext {
                NextCard(next: next, counts: true, small: shape != .wide, play: model.playNext, stay: close)
            } else if model.phase == .playing, menu == nil, model.skip == .credits, let next = model.nextEpisode {
                // It waits here for the viewer, however long the credits are.
                NextCard(next: next, counts: false, small: shape != .wide, play: model.skipCredits, stay: model.dismissCredits)
            } else if model.phase == .playing, menu == nil, let k = model.skip {
                Button {
                    switch k {
                    case .recap: model.skipRecap()
                    case .intro: model.skipIntro()
                    case .credits: model.skipCredits()
                    }
                } label: { Text(k == .recap ? "Skip recap" : k == .intro ? "Skip intro" : "Skip credits") }
                    .buttonStyle(PrimaryCapsuleStyle(height: 44))
            }
        }
        .padding(.horizontal, shape.margin)
        .padding(.bottom, up ? deck + 8 : 24)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
        .transition(.opacity.combined(with: .offset(y: 10)))
    }

    // MARK: No picture

    private func waiting(_ text: String) -> some View {
        VStack(spacing: 18) {
            WrenSpinner()
            Text(text).font(.callout).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).frame(maxWidth: 420)
        }
        .padding(24)
    }

    private func failed(_ why: String) -> some View {
        ScrollView {
            VStack(spacing: 12) {
                Image(systemName: "exclamationmark.triangle").font(.system(size: 34)).foregroundStyle(Color.wrenEmberText)
                Text("Can’t play this right now").font(.heading(.title2)).multilineTextAlignment(.center)
                Text(why).font(.callout).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).frame(maxWidth: 460)
                Group {
                    if model.isOffline {
                        Button { model.retry() } label: { Label("Try again", systemImage: "arrow.clockwise") }.buttonStyle(.primaryCapsule)
                    } else {
                        ViewThatFits(in: .horizontal) {
                            HStack(spacing: 10) { fixes(wide: false) }
                            VStack(spacing: 10) { fixes(wide: true) }.frame(maxWidth: 340)
                        }
                        Button("Try the same one again") { model.retry() }
                            .font(.callout.weight(.medium)).foregroundStyle(Color.wrenMuted).buttonStyle(PlainPress()).padding(10)
                    }
                }
                .padding(.top, 6)
                if let n = model.notice { Text(n).font(.footnote).foregroundStyle(Color.wrenMuted) }
            }
            .padding(24)
            .frame(maxWidth: .infinity)
        }
        .scrollBounceBehavior(.basedOnSize)
        .defaultScrollAnchor(.center)
        .padding(.top, 56)
    }

    @ViewBuilder
    private func fixes(wide: Bool) -> some View {
        Button { model.tryAnotherVersion() } label: { Label("Try another version", systemImage: "square.stack") }
            .buttonStyle(PrimaryCapsuleStyle(wide: wide))
        Button { model.lookForVersions() } label: {
            HStack(spacing: 8) {
                if model.looking { ProgressView().controlSize(.small) } else { Image(systemName: "arrow.clockwise") }
                Text(model.looking ? "Looking…" : "Look for new versions")
            }
        }
        .buttonStyle(GlassCapsuleStyle(wide: wide))
        .disabled(model.looking)
    }
}

// MARK: The timeline

private struct PlayerTimes: View {
    let model: PlayerModel
    let spread: Bool

    var body: some View {
        HStack(spacing: 7) {
            Text(formatClock(model.shown))
            if spread { Spacer() }
            Text("−" + formatClock(max(0, model.duration - model.shown))).opacity(0.6)
        }
        .font(.system(size: 13.5, weight: .medium).monospacedDigit())
        .fixedSize(horizontal: !spread, vertical: true)
        .accessibilityElement(children: .combine)
    }
}

/// The film's length: where it is, its chapters, and somewhere to drag.
private struct Timeline: View {
    let model: PlayerModel
    @Binding var scrubbing: Bool
    @State private var drag: Double?

    var body: some View {
        GeometryReader { g in
            let length = max(model.duration, 1)
            let w = max(g.size.width, 1)
            let x = { (t: Double) in w * CGFloat(min(max(t / length, 0), 1)) }
            let at = drag ?? model.shown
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
                .frame(height: drag != nil ? 7 : 5)
                .clipShape(Capsule())
                Circle().fill(Color.wrenCream)
                    .frame(width: 15, height: 15)
                    .shadow(color: .black.opacity(0.4), radius: 3)
                    .scaleEffect(drag != nil ? 1.35 : 1)
                    .offset(x: x(at) - 7.5)
            }
            .frame(maxHeight: .infinity)
            .overlay(alignment: .topLeading) { if let drag { bubble(drag, x: x(drag), width: w) } }
            .contentShape(Rectangle())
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
            .animation(.wren(0.18), value: drag != nil)
        }
        .frame(height: 36)
        .accessibilityRepresentation {
            Slider(value: Binding(get: { model.shown }, set: { model.seek(to: $0) }), in: 0...max(model.duration, 10), step: 10) { Text("Position") }
        }
    }

    private func bubble(_ t: Double, x: CGFloat, width: CGFloat) -> some View {
        let name = model.chapters.last { $0.start <= t + 0.01 }.map(\.title) ?? ""
        return VStack(spacing: 1) {
            Text(formatClock(t)).font(.system(size: 15, weight: .semibold).monospacedDigit())
            if !name.isEmpty { Text(name).font(.system(size: 12)).foregroundStyle(Color.wrenMuted).lineLimit(1) }
        }
        .padding(.horizontal, 11).padding(.vertical, 6)
        .background(Color.wrenRaised.opacity(0.96), in: RoundedRectangle(cornerRadius: 9))
        .fixedSize()
        .frame(width: 0)
        .offset(x: min(max(x, 40), width - 40), y: name.isEmpty ? -30 : -45)
        .allowsHitTesting(false)
    }
}

// MARK: Its menus

private struct ChaptersMenu: View {
    let model: PlayerModel

    var body: some View {
        MenuHeading("Chapters")
        ForEach(Array(model.chapters.enumerated()), id: \.offset) { i, c in
            MenuRow(c.title.isEmpty ? "Chapter \(i + 1)" : c.title, selected: model.currentChapter == c, trailing: formatClock(c.start)) {
                model.seek(toChapter: c)
            }
        }
    }
}

private struct VersionsMenu: View {
    let model: PlayerModel

    var body: some View {
        MenuHeading("Version")
        ForEach(model.versions) { v in
            let parts = v.label.components(separatedBy: " · ")
            MenuRow(parts.prefix(2).joined(separator: " · "), detail: parts.dropFirst(2).joined(separator: " · "), selected: model.fileId == v.id) { model.selectVersion(v.id) }
        }
        if model.versions.isEmpty { MenuRow("The best one for this \(UIDevice.current.model)", selected: true) {} }
        MenuDivider()
        MenuHeading("Trouble playing?")
        MenuRow("Try another version", detail: "Keeps your place", symbol: "square.stack") { model.tryAnotherVersion() }
        MenuRow(model.looking ? "Looking for new versions…" : "Look for new versions", detail: "Searches while this keeps playing",
                symbol: "arrow.clockwise", spinning: model.looking) { model.lookForVersions() }
    }
}

private struct AudioMenu: View {
    let model: PlayerModel

    var body: some View {
        MenuHeading("Audio")
        ForEach(model.audioStreams, id: \.typeIndex) { a in
            MenuRow(plainName(a.label), selected: model.audioStreams.count == 1 || model.audioIndex == a.typeIndex) { model.selectAudio(a.typeIndex) }
        }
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
            MenuRow("Subtitle style", symbol: "chevron.left", keepsOpen: true) { page = .list }
            MenuDivider()
            VStack(alignment: .leading, spacing: 2) { SubtitleStyleRows() }
                .padding(.horizontal, 10).padding(.bottom, 4)
                .onAppear { model.stylingSubtitles = true }
                .onDisappear { model.stylingSubtitles = false }
        case .timing:
            MenuRow("Subtitle timing", symbol: "chevron.left", keepsOpen: true) { page = .list }
            MenuDivider()
            SubtitleShiftRow(shift: model.subtitleShift) { model.moveSubtitles(by: $0) }
        case .languages:
            MenuRow("More languages", symbol: "chevron.left", keepsOpen: true) { page = .list }
            MenuDivider()
            ForEach(others) { row($0) }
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
        MenuRow("Off", selected: !all.contains(where: \.on)) { model.selectSubtitle(nil) }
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
        for o in model.legibleOptions {
            let t = model.track(of: o)
            let on = model.sideSubtitle == nil && model.selectedLegible == o
            out.append(Sub(id: "a\(o.displayName)", title: t?.label ?? o.displayName, detail: "In this file",
                           lang: t?.language ?? o.locale?.language.languageCode?.identifier(.alpha2), on: on, forced: isForced(t, o.displayName)) { model.selectSubtitle(o) })
        }
        for t in model.sideTracks {
            out.append(Sub(id: "s\(t.index)", title: t.language.map(languageName) ?? "Subtitles",
                           detail: ["Found online", t.title?.replacingOccurrences(of: " (online)", with: "")].compactMap { $0 }.joined(separator: " · "),
                           lang: t.language, on: model.sideOn == t.index, online: true) { Task { try? await model.showSideSubtitle(t) } })
        }
        return out
    }
}

// MARK: Episodes

/// The show's episodes, under the controls.
private struct PlayerShelf: View {
    let model: PlayerModel
    let inset: CGFloat
    let width: CGFloat
    let close: () -> Void
    @State private var seasons: [Item] = []
    @State private var seasonId: String?
    @State private var episodes: [Item]?

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            SeasonBar(seasons: seasons, seasonId: $seasonId, count: episodes?.count).padding(.horizontal, inset)
            EpisodeStrip(episodes: episodes, current: model.itemId, label: "Playing", width: width, compact: true, inset: inset) { e in
                close()
                if e.id != model.itemId { model.playEpisode(e) }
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
    let small: Bool
    let play: () -> Void
    let stay: () -> Void
    @State private var left = 10

    var body: some View {
        HStack(spacing: 14) {
            RemoteImage(url: state.api?.imageURL(next.stillPath ?? next.backdropPath, size: "w500"))
                .frame(width: small ? 112 : 196, height: small ? 63 : 110)
                .clipShape(RoundedRectangle(cornerRadius: small ? 8 : 11))
            VStack(alignment: .leading, spacing: 3) {
                Text("Up next · \(next.episodeLabel)").font(.system(size: 12.5, weight: .semibold)).foregroundStyle(Color.wrenEmberText)
                Text(next.title).font(.heading(size: small ? 15 : 17)).lineLimit(small ? 1 : 2)
                HStack(spacing: 8) {
                    Button(action: play) { Label(counts ? "Play in \(left)" : "Play", systemImage: "play.fill").monospacedDigit() }
                        .buttonStyle(PrimaryCapsuleStyle(height: 36))
                    Button(counts ? "Not now" : "Watch credits", action: stay).buttonStyle(.softCapsule)
                }
                .fixedSize()
                .padding(.top, 5)
            }
            Spacer(minLength: 0)
        }
        .padding(small ? 12 : 16)
        .frame(maxWidth: small ? 390 : 500)
        .background(menuGround.opacity(0.97), in: RoundedRectangle(cornerRadius: 18, style: .continuous))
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

// MARK: Stats

/// How the title is playing, refreshed every second.
private struct StatsPanel: View {
    let model: PlayerModel
    let room: CGFloat
    let close: () -> Void
    @State private var rows: [(String, String)] = []
    @State private var height: CGFloat = 200

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text("Stats").font(.heading(size: 15))
                Spacer()
                RoundButton("xmark", "Close", size: 32, filled: false, action: close)
            }
            ScrollView {
                Grid(alignment: .topLeading, horizontalSpacing: 14, verticalSpacing: 5) {
                    ForEach(Array(rows.enumerated()), id: \.offset) { _, r in
                        GridRow {
                            Text(r.0).foregroundStyle(Color.wrenMuted)
                            Text(r.1).fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }
                .font(.system(size: 12.5).monospacedDigit())
                .frame(maxWidth: .infinity, alignment: .leading)
                .onGeometryChange(for: CGFloat.self, of: \.size.height) { height = $0 }
            }
            .scrollBounceBehavior(.basedOnSize)
            .frame(height: min(height, max(80, room - 70)))
        }
        .padding(14)
        .frame(maxWidth: 340, alignment: .leading)
        .background(menuGround.opacity(0.94), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(.white.opacity(0.09)))
        .task {
            while !Task.isCancelled {
                rows = model.stats()
                try? await Task.sleep(for: .seconds(1))
            }
        }
    }
}
