import AVFoundation
import SwiftUI

/// The full-screen player.
struct PlayerScreen: View {
    @Environment(AppState.self) private var state
    let target: PlayTarget
    let input: RemoteInput
    @State private var desk: PlayerDesk?

    var body: some View {
        ZStack {
            Color.black
            if let desk { PlayerBody(desk: desk, model: desk.model).menuHost() }
        }
        .ignoresSafeArea()
        .foregroundStyle(Color.wrenCream)
        .onAppear {
            guard desk == nil, let api = state.api else { return }
            let m = PlayerModel(target: target, api: api, online: true)
            let state = self.state
            let d = PlayerDesk(model: m) { state.playing = nil }
            desk = d
            input.back = { d.back() }
            input.press = { d.press($0, $1) }
            input.swipe = { d.swipe($0) }
            m.start()
        }
        .onDisappear {
            desk?.stop()
            desk?.model.stop()
            input.clear()
            // Let the server hear where it stopped before the pages ask.
            Task {
                try? await Task.sleep(for: .milliseconds(600))
                state.refreshTick += 1
            }
        }
    }
}

private struct PlayerBody: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    let desk: PlayerDesk
    let model: PlayerModel
    private let look = SubtitleLook.shared

    var body: some View {
        let playing = desk.playing, up = desk.up && playing
        ZStack {
            if playing, let p = model.avPlayer { PlayerPicture(player: p) }
            PlayerSurface(on: !up && !failed && !desk.credits && model.phase != .ended, pull: desk.pullPicture) { desk.ok() }
            if up { PlayerScrims(more: desk.shelf).transition(.opacity) }
            words
            middle
            if playing, !desk.shelf { offers(up) }
            if up {
                controls.id(desk.opened).transition(.opacity)
            }
            if playing, desk.stats {
                StatsPanel(model: model).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
                    .padding(.top, 168).padding(.trailing, TV.gutter).transition(.opacity)
            }
            if model.phase == .ended {
                if let next = model.upNext {
                    PlayerScrims()
                    // The episode is over: the next one starts by itself after a countdown.
                    NextCard(next: next, counts: true, takes: true, play: { model.playNext() }, stay: desk.close)
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing).padding(TV.gutter)
                } else {
                    WrenSpinner()
                }
            }
        }
        .frame(width: 1920, height: 1080)
        .animation(.easeOut(duration: 0.25), value: up)
        .animation(.wren(0.32), value: desk.shelf)
        .animation(.wren(0.25), value: desk.stats)
        .animation(.wren(0.3), value: model.skip)
        .onChange(of: menus.open != nil) { _, open in desk.menuOpen = open }
        .onChange(of: model.paused) { desk.pausedChanged() }
        .onChange(of: model.phase) { desk.phaseChanged() }
        .onChange(of: model.itemId) { menus.open = nil }
        .onChange(of: model.closeRequested) { _, done in if done { desk.close() } }
        // A movie, or a show's last episode: nothing follows.
        .task(id: model.phase) {
            guard model.phase == .ended, model.upNext == nil else { return }
            try? await Task.sleep(for: .seconds(model.episode == nil ? 0.3 : 4))
            if !Task.isCancelled, model.phase == .ended, model.upNext == nil { desk.close() }
        }
    }

    private var failed: Bool { if case .error = model.phase { true } else { false } }

    // MARK: Over the picture

    /// The subtitles, and what's happening with them, clear of what's under them.
    @ViewBuilder
    private var words: some View {
        if desk.playing {
            let room: CGFloat = !desk.up ? (desk.credits ? 472 : 80) : desk.shelf ? 704 : 290
            let cue: AttributedString? = model.cue ?? (model.stylingSubtitles ? "This is how subtitles will look" : nil)
            let sub = model.subtitleNote
            Group {
                if let cue { CueText(cue, style: look.style, height: 1080).padding(.bottom, look.style.bottom(80, clear: room == 80 ? 0 : room, height: 1080)) }
                if let text = sub?.text ?? model.notice {
                    PlayerNote(text: text, done: sub?.done == true, busy: sub?.busy ?? model.looking)
                        .padding(.bottom, room + (cue == nil ? 0 : 124)).transition(.opacity)
                }
            }
            // Beside the menu rather than under it while its look is being chosen.
            .padding(.trailing, model.stylingSubtitles ? 660 : 0)
            .frame(maxHeight: .infinity, alignment: .bottom)
            .animation(.wren(0.25), value: room)
            .allowsHitTesting(false)
        }
    }

    @ViewBuilder
    private var middle: some View {
        switch model.phase {
        case .loading: waiting("Preparing…")
        case .pending(let why): waiting(why)
        case .error(let why): Failed(model: model, why: why)
        case .playing: if model.buffering || model.seekTarget != nil && !model.paused { WrenSpinner() }
        case .ended: EmptyView()
        }
    }

    private func waiting(_ text: String) -> some View {
        ZStack {
            PlayerWaiting(text: text)
            PlayerTitle(title: model.title, subtitle: model.subtitle)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading).padding(.horizontal, TV.gutter).padding(.top, 60)
        }
    }

    /// Skip, and the next episode. OK takes the first while the controls are away.
    @ViewBuilder
    private func offers(_ up: Bool) -> some View {
        Group {
            if desk.credits, let next = model.nextEpisode {
                NextCard(next: next, counts: false, takes: !up, play: { model.skipCredits() }, stay: { model.dismissCredits() })
            } else if !up, let k = model.skip {
                HStack(spacing: 0) {
                    Text(skipName(k)).font(.ui(32, .semibold))
                    Text("  ·  OK").font(.ui(28)).opacity(0.55)
                }
                .foregroundStyle(Color.wrenInk).padding(.horizontal, 48).frame(height: 84).background(Color.wrenCream, in: Capsule())
            }
        }
        .padding(.trailing, TV.gutter).padding(.bottom, up ? 290 : 80)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .bottomTrailing)
        .transition(.opacity)
    }

    private func skipName(_ k: PlayerModel.Skip) -> String { k == .recap ? "Skip recap" : k == .intro ? "Skip intro" : "Skip credits" }

    // MARK: The controls

    private var controls: some View {
        ZStack {
            PlayerTitle(title: model.title, subtitle: model.subtitle)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading).padding(.horizontal, TV.gutter).padding(.top, 60)
            VStack(spacing: 0) {
                if let k = model.skip, !desk.credits {
                    PillButton(skipName(k), primary: true, height: 80) { desk.ok() }
                        .frame(maxWidth: .infinity, alignment: .trailing).padding(.horizontal, TV.gutter).padding(.bottom, 12).focusSection()
                }
                Timeline(desk: desk, model: model).padding(.horizontal, TV.gutter)
                HStack(spacing: 28) {
                    HStack(spacing: 14) {
                        Text(formatClock(desk.at))
                        if model.duration > 0 { Text("−" + formatClock(max(0, model.duration - desk.at))).opacity(0.6) }
                    }
                    .font(.ui(30, .semibold).monospacedDigit())
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .accessibilityElement(children: .combine)
                    // Play stays in the middle of the picture, whatever is on either side of it.
                    button("gobackward.10", "Back 10 seconds") { _ in model.seek(by: -10) }
                    PlayerButton(symbol: model.paused ? "play.fill" : "pause.fill", name: model.paused ? "Play" : "Pause", big: true, first: !desk.toLine,
                                 focus: { desk.on("play", $0) }) { _ in desk.touch(); model.togglePause() }
                    button("goforward.10", "Forward 10 seconds") { _ in model.seek(by: 10) }
                    HStack(spacing: 4) { right }.frame(maxWidth: .infinity, alignment: .trailing)
                }
                .padding(.horizontal, TV.gutter).padding(.top, 8)
                .focusSection()
                if desk.shelf { EpisodeShelf(model: model) { desk.openShelf(false) }.transition(.opacity.combined(with: .offset(y: 60))) }
            }
            .padding(.bottom, 52)
            .frame(maxHeight: .infinity, alignment: .bottom)
        }
    }

    @ViewBuilder
    private var right: some View {
        if model.episode != nil {
            PlayerButton(symbol: "rectangle.on.rectangle", name: "Episodes", on: desk.shelf, pull: desk.pullEpisodes, focus: { desk.on("Episodes", $0) }) { _ in desk.openShelf(!desk.shelf) }
        }
        if model.chapters.count > 1 { button("list.bullet", "Chapters") { menus.show($0, .above, width: 640) { ChaptersMenu(model: model) } } }
        if !model.audioStreams.isEmpty { button("waveform", "Audio") { menus.show($0, .above, width: 600) { AudioMenu(model: model) } } }
        if !model.legibleOptions.isEmpty || model.onlineSubtitles || !model.sideTracks.isEmpty {
            button("captions.bubble", "Subtitles") { menus.show($0, .above, width: 660) { SubtitlesMenu(model: model) } }
        }
        button("square.stack.3d.up", "Version") { at in
            model.refreshVersions()
            menus.show(at, .above, width: 660) { VersionsMenu(model: model) }
        }
        PlayerButton(symbol: "info.circle", name: "Stats", on: desk.stats, focus: { desk.on("Stats", $0) }) { _ in desk.touch(); desk.stats.toggle() }
    }

    private func button(_ symbol: String, _ name: String, _ action: @escaping (CGRect) -> Void) -> some View {
        PlayerButton(symbol: symbol, name: name, focus: { desk.on(name, $0) }) { desk.touch(); action($0) }
    }
}

// MARK: The timeline

/// The film's length: where it is, its chapters and what can be skipped.
/// With the remote on it, left and right look for another spot.
private struct Timeline: View {
    let desk: PlayerDesk
    let model: PlayerModel

    var body: some View {
        let length = max(model.duration, 1)
        Press(grow: 1, name: "Timeline, \(formatClock(desk.at)) of \(formatClock(model.duration))", first: desk.toLine, onFocus: { desk.onLine($0) }, action: { desk.okOnLine() }) { on in
            GeometryReader { g in
                let w = max(g.size.width, 1)
                let x = { (t: Double) in w * CGFloat(min(max(t / length, 0), 1)) }
                let spot = x(desk.at)
                ZStack(alignment: .leading) {
                    ZStack(alignment: .leading) {
                        Rectangle().fill(Color.wrenCream.opacity(0.25))
                        Rectangle().fill(Color.wrenCream.opacity(0.3)).frame(width: x(model.ready)).opacity(model.ready > model.position ? 1 : 0)
                        ForEach([model.markers.recap, model.markers.intro, model.markers.credits].compactMap { $0 }, id: \.start) { r in
                            Rectangle().fill(Color.wrenEmber.opacity(0.4)).frame(width: max(4, x(r.end) - x(r.start))).offset(x: x(r.start))
                        }
                        Rectangle().fill(Color.wrenEmber).frame(width: spot)
                        ForEach(model.chapters.filter { $0.start > 0.5 }, id: \.start) { c in
                            Rectangle().fill(Color.wrenBackground.opacity(0.7)).frame(width: 4).offset(x: x(c.start) - 2)
                        }
                    }
                    .frame(height: on ? 14 : 8)
                    .clipShape(Capsule())
                    Circle().fill(Color.wrenCream).frame(width: 32, height: 32).shadow(color: .black.opacity(0.4), radius: 6)
                        .scaleEffect(on ? 1 : 0.01).opacity(on ? 1 : 0)
                        .offset(x: min(max(spot, 16), w - 16) - 16)
                }
                .frame(maxHeight: .infinity)
                .overlay(alignment: .bottomLeading) {
                    if let at = desk.scrub {
                        ScrubPreview(url: model.thumbURL(at), seconds: at, chapter: model.chapters.last { $0.start <= at + 0.01 }?.title ?? "", waits: desk.waitsForOK)
                            .offset(x: min(max(spot - ScrubPreview.width / 2, 0), w - ScrubPreview.width), y: -56)
                    }
                }
            }
            .frame(height: 48)
        }
    }
}

/// The frame where the film would go on from. The last one stays up until the
/// next arrives, so holding a direction doesn't flicker.
private struct ScrubPreview: View {
    static let width: CGFloat = 512
    let url: URL?
    let seconds: Double
    let chapter: String
    let waits: Bool
    @State private var frame: UIImage?

    var body: some View {
        VStack(spacing: 14) {
            if url != nil {
                ZStack {
                    Color.black
                    if let frame { Image(uiImage: frame).resizable().scaledToFit() }
                }
                .frame(width: Self.width, height: 288)
                .clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
                .overlay(RoundedRectangle(cornerRadius: 20, style: .continuous).strokeBorder(Color.wrenCream, lineWidth: 4))
            }
            VStack(spacing: 2) {
                Text(formatClock(seconds)).font(.ui(32, .semibold).monospacedDigit())
                if !chapter.isEmpty { Text(chapter).font(.ui(25)).foregroundStyle(Color.wrenMuted).lineLimit(1) }
                if waits { Text("Press OK to go here").font(.ui(25, .medium)).foregroundStyle(Color.wrenEmberText) }
            }
            .padding(.horizontal, 24).padding(.vertical, 10)
            .background(Color.wrenRaisedHigh.opacity(0.96), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        }
        .frame(width: Self.width)
        .fixedSize()
        .task(id: url) {
            guard let url, let (data, _) = try? await URLSession.shared.data(from: url), !Task.isCancelled, let got = UIImage(data: data) else { return }
            frame = got
        }
    }
}

// MARK: Its menus

private struct ChaptersMenu: View {
    let model: PlayerModel

    var body: some View {
        MenuHeading("Chapters")
        ForEach(Array(model.chapters.enumerated()), id: \.offset) { i, c in
            MenuRow(c.title.isEmpty ? "Chapter \(i + 1)" : c.title, selected: model.currentChapter == c, trailing: formatClock(c.start)) { model.seek(toChapter: c) }
        }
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

private struct VersionsMenu: View {
    let model: PlayerModel

    var body: some View {
        MenuHeading("Version")
        ForEach(model.versions) { v in
            let parts = v.label.components(separatedBy: " · ")
            MenuRow(parts.prefix(2).joined(separator: " · "), detail: parts.dropFirst(2).joined(separator: " · "), selected: model.fileId == v.id) { model.selectVersion(v.id) }
        }
        if model.versions.isEmpty { MenuRow("The best one for this TV", selected: true) {} }
        MenuDivider()
        MenuHeading("Trouble playing?")
        MenuRow("Try another version", detail: "Keeps your place", symbol: "square.stack") { model.tryAnotherVersion() }
        MenuRow(model.looking ? "Looking for new versions…" : "Look for new versions", detail: "Searches while this keeps playing",
                symbol: "arrow.clockwise", spinning: model.looking) { model.lookForVersions() }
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

private func languageName(_ code: String) -> String { Locale.current.localizedString(forLanguageCode: code) ?? code }

/// "eng" and "en-US" are both English.
private func sameLanguage(_ a: String?, _ b: String?) -> Bool {
    guard let a, let b, !a.isEmpty, !b.isEmpty else { return false }
    let short = { (s: String) in Locale.Language(identifier: s).languageCode?.identifier(.alpha2) ?? s.lowercased() }
    return short(a) == short(b)
}

/// Subtitles in the viewer's language first, then the rest. Back goes to the
/// list before it closes.
private struct SubtitlesMenu: View {
    @Environment(Menus.self) private var menus
    let model: PlayerModel
    @State private var page = Page.list
    /// The list just left, for the remote to go back to its line.
    @State private var from: Page?

    private enum Page: Hashable { case list, languages, timing, style, look(SubtitleLookPart) }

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
        VStack(alignment: .leading, spacing: 0) {
            switch page {
            case .list: list
            case .languages:
                top("More languages", to: .list)
                ForEach(others) { row($0) }
            case .timing:
                top("Subtitle timing", to: .list)
                MenuHeading("Move them", note: SubtitleShift.name(model.subtitleShift))
                ForEach([-1, -0.1, 0.1, 1], id: \.self) { d in
                    MenuRow("\(abs(d).formatted()) second\(abs(d) == 1 ? "" : "s") \(d < 0 ? "earlier" : "later")", symbol: d < 0 ? "minus" : "plus", stays: true) { model.moveSubtitles(by: d) }
                }
                if model.subtitleShift != 0 { MenuRow("Reset", stays: true) { model.moveSubtitles(by: -model.subtitleShift) } }
            case .style:
                top("Subtitle style", to: .list)
                ForEach(SubtitleLookPart.allCases, id: \.self) { p in
                    MenuRow(p.name, trailing: "\(p.now)  ›", stays: true, first: from == .look(p)) { go(.look(p), back: .style) }
                }
                if SubtitleLook.shared.style != SubtitleStyle() { MenuRow("Reset", stays: true) { SubtitleLook.shared.style = SubtitleStyle() } }
            case .look(let p):
                top(p.name, to: .style)
                if p == .custom { HexEntry() }
                ForEach(p.choices, id: \.name) { c in MenuRow(c.name, selected: c.name == p.now, stays: true) { c.set() } }
            }
        }
        .id(page)
        .onChange(of: page) { _, p in model.stylingSubtitles = p != .list && p != .languages && p != .timing }
        .onDisappear { model.stylingSubtitles = false }
    }

    private func go(_ to: Page, back: Page) {
        from = page
        page = to
        menus.back = { returns(to: back) }
    }

    private func returns(to: Page) {
        from = page
        page = to
        menus.back = to == .style ? { returns(to: .list) } : nil
    }

    @ViewBuilder
    private func top(_ title: String, to: Page) -> some View {
        MenuRow(title, symbol: "chevron.left", stays: true, first: from == .list) { returns(to: to) }
        MenuDivider()
    }

    private var viewerLanguage: String {
        if let l = model.prefs?.subtitleLanguage, !l.isEmpty { return l }
        return model.autoLanguage ?? Locale.current.language.languageCode?.identifier(.alpha2) ?? "en"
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
        let returned = from != nil
        // Why these come first.
        MenuHeading("Subtitles", note: "Default: \(languageName(mine))")
        ForEach(first) { row($0, lands: !returned) }
        if first.allSatisfy(\.forced), model.onlineSubtitles {
            MenuRow(languageName(mine), detail: finding ? "Finding the best match…" : "Finds the best match online", spinning: finding) { model.findSubtitles(mine) }
        }
        // One in another language is here too while it's on.
        ForEach(rest.filter(\.on)) { row($0, lands: !returned) }
        MenuRow("Off", selected: !all.contains(where: \.on), lands: !returned) { model.selectSubtitle(nil) }
        MenuDivider()
        if model.canSwapSubtitles { MenuRow("Wrong subtitles? Try another", symbol: "arrow.triangle.2.circlepath") { model.wrongSubtitles() } }
        if model.canMoveSubtitles {
            MenuRow("Subtitle timing", symbol: "timer", trailing: model.subtitleShift == 0 ? "›" : "Moved  ›", stays: true, first: from == .timing) { go(.timing, back: .list) }
        }
        MenuRow("Subtitle style", symbol: "textformat.size", trailing: "›", stays: true, first: from == .style) { go(.style, back: .list) }
        if !rest.isEmpty { MenuRow("More languages", symbol: "globe", trailing: "\(rest.count)  ›", stays: true, first: from == .languages) { go(.languages, back: .list) } }
    }

    private func row(_ s: Sub, lands: Bool = true) -> some View { MenuRow(plainName(s.title), detail: s.detail, selected: s.on, lands: lands, action: s.pick) }

    private func isForced(_ t: SubtitleTrack?, _ name: String) -> Bool { t?.forced == true || name.localizedCaseInsensitiveContains("forced") }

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

/// The season's episodes under the buttons.
private struct EpisodeShelf: View {
    let model: PlayerModel
    let close: () -> Void
    @State private var seasons: [Item] = []
    @State private var seasonId: String?
    @State private var episodes: [Item]?
    @State private var opening = true

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 14) {
                if let s = seasons.first(where: { $0.id == seasonId }) { SeasonPicker(seasons: seasons, season: s, place: .above) { seasonId = $0.id } }
                else { Text("Episodes").font(.heading(size: 42)).padding(.horizontal, 18).padding(.vertical, 6) }
                if let n = episodes?.count { Text("\(n) episode\(n == 1 ? "" : "s")").font(.ui(27)).foregroundStyle(Color.wrenMuted) }
            }
            .padding(.horizontal, TV.gutter - 18).frame(maxWidth: .infinity, alignment: .leading).focusSection()
            if let eps = episodes {
                let start = eps.first { $0.id == model.itemId }?.id ?? eps.first?.id
                ScrollViewReader { proxy in
                    ScrollView(.horizontal) {
                        LazyHStack(alignment: .top, spacing: 32) {
                            ForEach(eps) { e in
                                EpisodeCard(episode: e, width: 400, tag: e.id == model.itemId ? "Playing" : nil, compact: true, first: opening && e.id == start) {
                                    close()
                                    if e.id != model.itemId { model.playEpisode(e) }
                                }
                                .id(e.id)
                            }
                        }
                        .padding(.vertical, 20)
                    }
                    .contentMargins(.horizontal, TV.gutter, for: .scrollContent)
                    .scrollIndicators(.hidden).scrollClipDisabled()
                    .frame(height: 356)
                    .onAppear {
                        if let start { proxy.scrollTo(start, anchor: .leading) }
                        // Changing season leaves the remote on its name.
                        Task { try? await Task.sleep(for: .milliseconds(400)); opening = false }
                    }
                }
                .id(seasonId)
                .focusSection()
            } else {
                WrenSpinner().frame(maxWidth: .infinity).frame(height: 356)
            }
        }
        .padding(.top, 24)
        .task {
            guard let ep = model.episode else { return }
            if seasonId == nil { seasonId = ep.parentId }
            if let show = ep.showId { seasons = await model.children(show).sorted { $0.seasonNumber < $1.seasonNumber } }
        }
        .task(id: seasonId) {
            guard let seasonId else { return }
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
    /// Has the remote.
    let takes: Bool
    let play: () -> Void
    let stay: () -> Void
    @State private var left = 10

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 36, style: .continuous)
        HStack(spacing: 32) {
            RemoteImage(url: state.api?.imageURL(next.stillPath ?? next.backdropPath, size: "w500"))
                .frame(width: 392, height: 220).clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
            VStack(alignment: .leading, spacing: 4) {
                Text("Up next · \(next.episodeLabel)").font(.ui(26, .semibold)).foregroundStyle(Color.wrenEmberText)
                Text(next.title).font(.heading(size: 36)).lineLimit(2)
                HStack(spacing: 24) {
                    PillButton(counts ? "Play in \(left)" : "Play", symbol: "play.fill", primary: true, first: takes, height: 76, action: play)
                    PillButton(counts ? "Not now" : "Watch credits", height: 76, action: stay)
                }
                .monospacedDigit().fixedSize().padding(.top, 16)
            }
            Spacer(minLength: 0)
        }
        .padding(32).frame(width: 1180)
        .background(Color(red: 0x1B / 255, green: 0x18 / 255, blue: 0x20 / 255).opacity(0.96), in: shape)
        .overlay(shape.strokeBorder(.white.opacity(0.09), lineWidth: 2))
        .focusSection()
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

// MARK: Stats, and no picture

/// How the title is playing, refreshed every second.
private struct StatsPanel: View {
    let model: PlayerModel
    @State private var rows: [(String, String)] = []

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: 32, style: .continuous)
        VStack(alignment: .leading, spacing: 16) {
            Text("Stats").font(.heading(size: 32))
            Grid(alignment: .topLeading, horizontalSpacing: 28, verticalSpacing: 10) {
                ForEach(Array(rows.enumerated()), id: \.offset) { _, r in
                    GridRow {
                        Text(r.0).foregroundStyle(Color.wrenMuted)
                        Text(r.1).fixedSize(horizontal: false, vertical: true).frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
            }
            .font(.ui(25).monospacedDigit())
        }
        .padding(36).frame(width: 800, alignment: .leading)
        .background(Color(red: 0x1B / 255, green: 0x18 / 255, blue: 0x20 / 255).opacity(0.95), in: shape)
        .overlay(shape.strokeBorder(.white.opacity(0.09), lineWidth: 2))
        .allowsHitTesting(false)
        .task {
            while !Task.isCancelled {
                rows = model.stats()
                try? await Task.sleep(for: .seconds(1))
            }
        }
    }
}

private struct Failed: View {
    @Environment(AppState.self) private var state
    let model: PlayerModel
    let why: String

    var body: some View {
        ZStack {
            if let art = model.episode?.backdropPath ?? model.episode?.stillPath {
                RemoteImage(url: state.api?.imageURL(art, size: "w1280"), quiet: true).blur(radius: 48).opacity(0.25)
            }
            VStack(spacing: 20) {
                Text("Can’t play this right now").font(.heading(size: 56))
                Text(why).font(.ui(32)).foregroundStyle(Color.wrenMuted).multilineTextAlignment(.center).frame(maxWidth: 1120)
                HStack(spacing: 24) {
                    PillButton("Try again", symbol: "arrow.clockwise", primary: true, first: true) { model.retry() }
                    PillButton("Try another version") { model.tryAnotherVersion() }
                    PillButton(model.looking ? "Looking…" : "Look for new versions", busy: model.looking) { model.lookForVersions() }
                }
                .padding(.top, 28)
                Text(model.notice ?? " ").font(.ui(28)).foregroundStyle(Color.wrenMuted)
            }
        }
    }
}
