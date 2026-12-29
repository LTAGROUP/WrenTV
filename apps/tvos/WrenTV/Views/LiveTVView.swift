import SwiftUI

/// Live TV: an overview of games, the viewer's channels and shows, and what's
/// on by kind; and a guide of channels down the side with their programmes
/// across a two-hour window. What the remote is on fills the top of the page,
/// its channel playing muted. Holding OK on anything opens its options.
struct LiveTVView: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    @Environment(Chrome.self) private var chrome: Chrome?
    /// "overview" or "guide".
    @AppStorage("liveView") private var view = "overview"
    /// "all", "favorites", "recent", "genre:<kind>" or "group:<name>".
    @AppStorage("liveFilter") private var filter = "all"
    /// With more than one provider, the one the guide shows ("" for all).
    @AppStorage("liveProvider") private var provider = ""
    @State private var providers: [LiveProvider] = []
    @State private var guide: [String: [LiveProgram]] = [:]
    @State private var shelves: [LiveShelf]?
    @State private var overviewError: String?
    @State private var loaded = false
    @State private var error: String?
    @State private var now = Date()
    @State private var stage: Stage?
    @State private var preview = LivePreview()
    /// The shelf with the remote.
    @State private var row: String?
    /// The guide's window, once it's been moved.
    @State private var paged = Date.distantPast
    @State private var scrolled = false

    static let span: TimeInterval = 2 * 3600
    static let step: TimeInterval = 1800
    /// How far ahead the guide is loaded.
    static let hours = 6

    private var channels: [LiveChannel] { state.liveChannels }

    var body: some View {
        let top: CGFloat = chrome?.atTop == false ? 48 : 168
        let onGuide = view == "guide"
        ZStack(alignment: .topTrailing) {
            WrenBackground()
            if let s = current { StagePicture(stage: s, preview: preview).frame(width: 1190, height: top + (onGuide ? 380 : 472)) }
            VStack(alignment: .leading, spacing: 0) {
                bar.padding(.top, top)
                if !channels.isEmpty {
                    if onGuide { guidePage } else { overviewPage }
                } else if let error {
                    EmptyState(title: "Couldn’t load channels", message: error, symbol: "wifi.exclamationmark").padding(.top, 100)
                } else if loaded {
                    EmptyState(title: "No channels", message: state.isAdmin ? "Add a channel list in the server’s web console." : "The server owner hasn’t added any channels yet.", symbol: "tv").padding(.top, 100)
                } else {
                    Loading()
                }
            }
            .frame(width: 1920, height: 1080, alignment: .topLeading)
        }
        .frame(width: 1920, height: 1080)
        .animation(.wren(0.3), value: top)
        .ignoresSafeArea()
        .onChange(of: scrolled, initial: true) { _, s in chrome?.atTop = !s }
        .onChange(of: chrome?.toTop) { row = nil; scrolled = false }
        .task {
            await load()
            var ticks = 0
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(30))
                now = Date()
                ticks += 1
                if ticks % 10 == 0 { await load() }
            }
        }
        // Following a show or starring a channel changes the shelves.
        .task(id: "\(view)|\(state.liveShows.count)|\(state.liveFavorites.count)|\(state.liveRecents.first ?? "")") {
            guard view != "guide" else { return }
            while !Task.isCancelled {
                await loadOverview()
                try? await Task.sleep(for: .seconds(120))
            }
        }
        .onChange(of: view) { stage = nil; row = nil; scrolled = false; paged = .distantPast }
        .onChange(of: playingId, initial: true) { _, _ in showPreview() }
        .onChange(of: state.playingLive == nil) { _, closed in if closed { showPreview(after: .milliseconds(600)) } }
        .onDisappear { preview.stop() }
    }

    // MARK: What the page is about

    /// What the remote is on, or what it would start at.
    private var current: Stage? {
        if let stage { return stage }
        if view != "guide" {
            guard let t = shelves?.first?.tiles.first(where: { channel($0.channelId) != nil }), let ch = channel(t.channelId) else { return nil }
            return Stage(channel: ch, tile: t, program: t.program)
        }
        let list = shown
        guard let ch = state.liveRecents.first.flatMap({ id in list.first { $0.id == id } }) ?? list.first else { return nil }
        return Stage(channel: ch, tile: nil, program: airing(ch))
    }

    /// The channel to play muted: what's still to come shows its art.
    private var playingId: String? {
        guard let s = current, view == "guide" || (s.program?.startDate ?? .distantPast) <= now else { return nil }
        return s.channel.id
    }

    private func showPreview(after: Duration = .milliseconds(900)) {
        guard state.playingLive == nil else { return preview.stop() }
        preview.show(playingId.flatMap(channel), api: state.api, after: after)
    }

    private func channel(_ id: String) -> LiveChannel? { channels.first { $0.id == id } }
    private func programs(_ ch: LiveChannel) -> [LiveProgram] {
        if let p = guide[ch.id], !p.isEmpty { return p }
        return [ch.now, ch.next].compactMap { $0 }
    }
    private func airing(_ ch: LiveChannel) -> LiveProgram? { programs(ch).first { $0.airing(now) } }

    // MARK: The row of controls

    private var bar: some View {
        HStack(spacing: 24) {
            ViewSwitch(view: $view)
            // Filters belong to the guide.
            if view == "guide", !channels.isEmpty { filters } else { Spacer() }
            // Coming down from the menu lands on Overview or Guide, not out here.
            if !channels.isEmpty { Chip("Search", symbol: "magnifyingglass", action: search).disabled(chrome?.inMenu == true) }
        }
        .padding(.horizontal, TV.gutter)
        .frame(height: 86)
        .focusSection()
        .onFocusChange { if $0 { row = nil; scrolled = false } }
    }

    private var chosenProvider: LiveProvider? { providers.count > 1 ? providers.first { $0.id == provider } : nil }
    private var mine: [LiveChannel] { chosenProvider.map { p in channels.filter { $0.source == p.id } } ?? channels }

    private var filters: some View {
        let mine = mine
        let have = Set(mine.compactMap(\.genre))
        let groups = mine.map(\.groupName).uniqueInOrder
        return ScrollView(.horizontal) {
            HStack(spacing: 16) {
                if providers.count > 1 {
                    PickChip(options: [("", "All providers")] + providers.map { ($0.id, $0.name) }, selection: Binding(get: { chosenProvider?.id ?? "" }, set: {
                        provider = $0
                        // A group belongs to one provider's playlist.
                        if filter.hasPrefix("group:") { filter = "all" }
                    }), symbol: "server.rack", on: chosenProvider != nil)
                }
                Chip("All channels", on: filter == "all") { filter = "all" }
                Chip("Favorites", symbol: "star.fill", on: filter == "favorites") { filter = "favorites" }
                if !state.liveRecents.isEmpty { Chip("Recent", symbol: "clock.arrow.circlepath", on: filter == "recent") { filter = "recent" } }
                ForEach(LiveGenre.allCases.filter { have.contains($0.rawValue) }) { g in Chip(g.name, on: filter == "genre:\(g.rawValue)") { filter = "genre:\(g.rawValue)" } }
                // Providers have hundreds of groups: they're picked from a list, not a chip each.
                if groups.count > 1 {
                    PickChip(options: [("all", "Groups")] + groups.map { ("group:\($0)", $0) }, selection: Binding(get: { filter.hasPrefix("group:") ? filter : "all" }, set: { filter = $0 }),
                             symbol: "line.3.horizontal.decrease", on: filter.hasPrefix("group:"))
                }
            }
            .padding(.horizontal, 8).padding(.vertical, 8)
        }
        .scrollIndicators(.hidden)
        .focusSection()
    }

    private var shown: [LiveChannel] {
        let mine = mine
        func onAirFirst(_ l: [LiveChannel]) -> [LiveChannel] { l.filter { $0.onAir(now) } + l.filter { !$0.onAir(now) } }
        switch filter {
        case "favorites": return mine.filter { state.liveFavorites.contains($0.id) }
        case "recent": return state.liveRecents.compactMap { id in mine.first { $0.id == id } }
        case let f where f.hasPrefix("genre:"): return onAirFirst(mine.filter { $0.genre == String(f.dropFirst(6)) })
        case let f where f.hasPrefix("group:"): return onAirFirst(mine.filter { $0.groupName == String(f.dropFirst(6)) })
        default: return onAirFirst(mine)
        }
    }

    // MARK: Overview

    @ViewBuilder private var overviewPage: some View {
        if let shelves {
            if shelves.isEmpty {
                EmptyState(title: "Nothing on right now", message: "Your provider’s guide has no programmes for now. Try the guide.", symbol: "tv").padding(.top, 100)
            } else {
                StageWords(stage: current, now: now).frame(height: 340, alignment: .bottomLeading).padding(.horizontal, TV.gutter).padding(.bottom, 18)
                ScrollViewReader { proxy in
                    ScrollView {
                        LazyVStack(alignment: .leading, spacing: 8) {
                            ForEach(shelves) { sh in
                                let tiles = sh.tiles.filter { channel($0.channelId) != nil }
                                Shelf(title: sh.title) {
                                    ForEach(tiles) { t in
                                        if let ch = channel(t.channelId) {
                                            TileCard(tile: t, channel: ch, now: now, focused: { stage = Stage(channel: ch, tile: t, program: t.program); row = sh.id; scrolled = sh.id != shelves.first?.id },
                                                     hold: { options(ch, t.program, tiles.map(\.channelId), follow: t.matchup == nil, at: $0) }) { at in
                                                // One that hasn't started offers its options.
                                                if let p = t.program, p.startDate > now { options(ch, p, tiles.map(\.channelId), follow: t.matchup == nil, at: at) } else { watch(ch, tiles.map(\.channelId)) }
                                            }
                                        }
                                    }
                                }
                                .id(sh.id)
                            }
                        }
                        .padding(.top, 6).padding(.bottom, 520)
                    }
                    .scrollIndicators(.hidden)
                    // The shelf with the remote sits right under the words.
                    .onChange(of: row) { _, r in if let to = r ?? shelves.first?.id { withAnimation(.wren(0.35)) { proxy.scrollTo(to, anchor: .top) } } }
                }
            }
        } else if let overviewError {
            EmptyState(title: "Couldn’t load the overview", message: overviewError + " The guide still works.", symbol: "tv").padding(.top, 100)
        } else {
            Loading()
        }
    }

    // MARK: Guide

    /// The guide starts at the half hour before now.
    private var base: Date {
        let t = now.timeIntervalSince1970
        return Date(timeIntervalSince1970: t - t.truncatingRemainder(dividingBy: Self.step))
    }

    @ViewBuilder private var guidePage: some View {
        let list = shown, base = base
        // Once time passes the window's start, the window follows.
        let start = max(paged, base)
        if list.isEmpty {
            EmptyState(title: filter == "favorites" ? "No favorites yet" : "No channels here", message: filter == "favorites" ? "Hold OK on a channel and choose Add channel to favorites." : nil,
                       symbol: filter == "favorites" ? "star" : "tv").padding(.top, 100)
        } else {
            StageWords(stage: current, now: now).frame(height: 266, alignment: .bottomLeading).padding(.horizontal, TV.gutter).padding(.bottom, 14)
            Ruler(start: start, now: now).padding(.horizontal, TV.gutter)
            ScrollView {
                LazyVStack(spacing: 8) {
                    ForEach(Array(list.enumerated()), id: \.element.id) { i, ch in
                        GuideRow(channel: ch, programs: programs(ch), now: now, start: start, moved: start > base, favorite: state.liveFavorites.contains(ch.id), focused: { p in
                            stage = Stage(channel: ch, tile: nil, program: p)
                            scrolled = i > 0
                        }, page: { dir in
                            let last = base.addingTimeInterval(Double(Self.hours) * 3600 - Self.span)
                            let next = min(max(start.addingTimeInterval(dir * Self.step), base), last)
                            if next != start { paged = next }
                        }, hold: { p, at in options(ch, p, list.map(\.id), follow: true, at: at) }) { watch(ch, list.map(\.id)) }
                    }
                }
                .padding(.horizontal, TV.gutter).padding(.top, 8).padding(.bottom, 96)
            }
            .scrollIndicators(.hidden)
            .focusSection()
        }
    }

    // MARK: Doing things

    private func watch(_ ch: LiveChannel, _ ids: [String]?) {
        preview.stop()
        state.liveRecents = [ch.id] + state.liveRecents.filter { $0 != ch.id }
        let ids = ids?.uniqueInOrder
        state.playingLive = LiveTarget(channelId: ch.id, group: nil, channelIds: ids?.contains(ch.id) == true ? ids : nil)
    }

    private func options(_ ch: LiveChannel, _ p: LiveProgram?, _ ids: [String]?, follow: Bool, at: CGRect) {
        let p = p?.title.trimmingCharacters(in: .whitespaces).isEmpty == false ? p : nil
        menus.show(at, .beside, width: 640) {
            MenuTitle(title: p?.title ?? ch.name, detail: [ch.name, p.map { $0.timing(now) }].compactMap { $0 }.joined(separator: " · "))
            MenuRow(p.map { $0.startDate > now } == true ? "Watch \(ch.name) now" : "Watch", symbol: "play.fill", first: true) { watch(ch, ids) }
            let favorite = state.liveFavorites.contains(ch.id)
            MenuRow(favorite ? "Remove channel from favorites" : "Add channel to favorites", symbol: favorite ? "star.fill" : "star") { state.toggleLiveFavorite(ch.id) }
            if let p, follow {
                let following = state.followsShow(p.title)
                MenuRow(following ? "Stop following “\(p.title)”" : "Follow “\(p.title)”", symbol: following ? "bell.slash" : "bell") { state.toggleLiveShow(p.title) }
            }
        }
    }

    private func search() {
        menus.panel(width: 1500) { LiveSearch(now: now) { ch in menus.close(); watch(ch, nil) } }
    }

    // MARK: Loading

    private func loadOverview() async {
        guard let api = state.api else { return }
        do {
            let s = try await api.liveOverview()
            shelves = s.map { sh in var sh = sh; sh.tiles = sh.tiles.uniqued(); return sh }.filter { !$0.tiles.isEmpty }
            overviewError = nil
        } catch is CancellationError {
        } catch {
            // An older server has no overview.
            if shelves == nil { overviewError = (error as? WrenTVError)?.status == 404 ? "Your Wren TV server needs an update for it." : error.localizedDescription }
        }
    }

    private func load() async {
        guard let api = state.api else { return }
        do {
            async let lineup = api.liveLineup()
            async let g = api.liveGuide(from: nil, hours: Self.hours)
            let l = try await lineup
            state.liveChannels = l.channels
            providers = l.providers ?? []
            state.liveFavorites = Set(l.favorites ?? [])
            state.liveShows = Set((l.shows ?? []).map(liveShowKey))
            state.liveRecents = l.recents ?? []
            if let g = try? await g { guide = Dictionary(g.map { ($0.id, $0.programs) }, uniquingKeysWith: { a, _ in a }) }
            error = nil
        } catch is CancellationError {
        } catch {
            if state.liveChannels.isEmpty { self.error = error.localizedDescription }
        }
        now = Date()
        loaded = true
    }
}

/// What the top of the page is about.
private struct Stage: Equatable {
    var channel: LiveChannel
    var tile: LiveTile?
    var program: LiveProgram?
}

extension Array where Element: Hashable {
    var uniqueInOrder: [Element] { var seen = Set<Element>(); return filter { seen.insert($0).inserted } }
}

extension LiveChannel {
    var groupName: String { group.flatMap { $0.trimmingCharacters(in: .whitespaces).isEmpty ? nil : $0 } ?? "Channels" }
    /// The guide has a programme airing on it now.
    func onAir(_ at: Date) -> Bool { self.now?.airing(at) == true }
}

extension LiveProgram {
    func airing(_ at: Date) -> Bool { startDate <= at && at < endDate }

    /// "7:00 PM", "Tomorrow 7:00 PM" or "Sat 7:00 PM".
    var startsAt: String {
        let t = startDate.formatted(date: .omitted, time: .shortened)
        if Calendar.current.isDateInToday(startDate) { return t }
        if Calendar.current.isDateInTomorrow(startDate) { return "Tomorrow \(t)" }
        return "\(startDate.formatted(.dateTime.weekday(.abbreviated))) \(t)"
    }

    func left(_ at: Date) -> String {
        let m = max(0, Int(endDate.timeIntervalSince(at) / 60))
        return m >= 60 ? "\(m / 60) hr \(m % 60) min left" : "\(m) min left"
    }

    /// When it's on, said for where it is in time.
    func timing(_ at: Date) -> String {
        if airing(at) { return "\(timeRange) · \(left(at))" }
        return startDate > at ? "Starts \(startsAt) · \((end - start) / 60) min" : timeRange
    }
}

// MARK: The top of the page

/// The channel, live and muted, on the right and fading into the page.
private struct StagePicture: View {
    @Environment(AppState.self) private var state
    let stage: Stage
    let preview: LivePreview

    var body: some View {
        ZStack {
            if let t = stage.tile { TileArt(tile: t, channel: stage.channel, big: true) } else {
                ChannelArt(channel: stage.channel, art: state.api?.liveLogoURL(stage.program?.icon), logoWidth: 400)
            }
            if preview.channelId == stage.channel.id {
                LivePreviewSurface(player: preview.player).opacity(preview.showing ? 1 : 0).animation(.easeOut(duration: 0.4), value: preview.showing)
            }
            // The words sit on the left and the shelves below, so it fades into the page on both sides.
            LinearGradient(stops: [.init(color: .wrenBackground, location: 0), .init(color: .wrenBackground.opacity(0.6), location: 0.22), .init(color: .clear, location: 0.55)], startPoint: .leading, endPoint: .trailing)
            LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.7), location: 0), .init(color: .wrenBackground.opacity(0.7), location: 0.38), .init(color: .clear, location: 0.55), .init(color: .wrenBackground, location: 1)], startPoint: .top, endPoint: .bottom)
        }
        .clipped()
        .accessibilityHidden(true)
    }
}

/// What the remote is on: its channel, name and times.
private struct StageWords: View {
    @Environment(AppState.self) private var state
    let stage: Stage?
    let now: Date

    var body: some View {
        if let s = stage {
            let p = s.program
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 18) {
                    ChannelLogo(channel: s.channel, width: 88, height: 52)
                    Text([s.channel.name, s.channel.number.flatMap { $0.isEmpty ? nil : "Channel \($0)" }].compactMap { $0 }.joined(separator: " · ")).font(.ui(28, .medium)).foregroundStyle(Color.wrenCream.opacity(0.8))
                    if state.liveFavorites.contains(s.channel.id) { Image(systemName: "star.fill").font(.ui(24)).foregroundStyle(Color.wrenStar) }
                    if let p, p.startDate > now { LiveBadge(text: p.startsAt, color: .black.opacity(0.75)) } else { LiveBadge() }
                    if p?.isNew == true { LiveBadge(text: "NEW", color: .white.opacity(0.22)) }
                    if let l = s.tile?.matchup?.league, !l.isEmpty { LiveBadge(text: l.uppercased(), color: .white.opacity(0.22)) }
                }
                Text(s.tile?.matchup?.title() ?? p?.title ?? s.channel.name).font(.heading(size: 60)).minimumScaleFactor(0.7).padding(.top, 8)
                if let p {
                    Text([p.timing(now), p.episode].compactMap { $0?.isEmpty == false ? $0 : nil }.joined(separator: " · ")).font(.ui(29)).foregroundStyle(Color.wrenCream.opacity(0.75)).padding(.top, 4)
                    if p.airing(now) { ProgressStrip(fraction: p.progress(at: now)).frame(width: 560).clipShape(Capsule()).padding(.top, 14) }
                    if let d = p.description, !d.isEmpty { Text(d).font(.ui(28)).foregroundStyle(Color.wrenCream.opacity(0.85)).lineLimit(2).padding(.top, 10) }
                } else {
                    Text("No guide information").font(.ui(29)).foregroundStyle(Color.wrenMuted).padding(.top, 4)
                }
            }
            .foregroundStyle(Color.wrenCream).lineLimit(1)
            .frame(width: 1040, alignment: .leading)
        }
    }
}

/// Overview or Guide, first below the menu.
private struct ViewSwitch: View {
    @Binding var view: String

    var body: some View {
        HStack(spacing: 4) {
            ForEach([("overview", "Overview", "square.grid.2x2.fill"), ("guide", "Guide", "list.bullet")], id: \.0) { key, name, symbol in
                let on = view == key
                Press(grow: 1, name: name, action: { view = key }) { focused in
                    HStack(spacing: 14) {
                        Image(systemName: symbol).font(.ui(26, .semibold))
                        Text(name).font(.ui(29, .semibold))
                    }
                    .foregroundStyle(focused ? Color.wrenInk : on ? .wrenCream : .wrenMuted)
                    .padding(.horizontal, 30).frame(height: 68)
                    .background(focused ? Color.wrenCream : .wrenCream.opacity(on ? 0.16 : 0), in: Capsule())
                }
                .accessibilityAddTraits(on ? .isSelected : [])
            }
        }
        .fixedSize()
        .padding(6).background(Color.wrenCream.opacity(0.09), in: Capsule())
    }
}

// MARK: Cards

/// A programme on a shelf: the game, its art or its channel, with what's live or when it starts.
private struct TileCard: View {
    let tile: LiveTile
    let channel: LiveChannel
    let now: Date
    let focused: () -> Void
    let hold: (CGRect) -> Void
    let action: (CGRect) -> Void
    @State private var on = false
    @State private var at = CGRect.zero

    var body: some View {
        let p = tile.program, w: CGFloat = 480
        let title = tile.matchup?.title(short: true) ?? p?.title ?? channel.name
        VStack(alignment: .leading, spacing: 18) {
            ArtCard(name: "\(title), \(channel.name)", width: w, height: w * 9 / 16, hold: hold, onFocus: { on = $0; if $0 { focused() } }, action: { action(at) }) {
                TileArt(tile: tile, channel: channel, big: false)
                    .overlay(alignment: .topLeading) {
                        HStack(spacing: 10) {
                            if let p, p.startDate > now { LiveBadge(text: p.startsAt, color: .black.opacity(0.7)) } else if p?.isLive == true { LiveBadge() }
                            if p?.isNew == true { LiveBadge(text: "NEW", color: .wrenEmber) }
                        }
                        .padding(16)
                    }
                    .overlay(alignment: .bottom) { if let p, p.airing(now) { ProgressStrip(fraction: p.progress(at: now)) } }
            }
            .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { at = $0 }
            Caption(title: title, detail: p.map { $0.startDate > now ? channel.name : "\(channel.name) · \($0.left(now))" } ?? channel.groupName, focused: on, width: w)
        }
    }
}

/// A tile's picture: the matchup, the programme's art over its channel's logo, or the logo alone.
private struct TileArt: View {
    @Environment(AppState.self) private var state
    let tile: LiveTile
    let channel: LiveChannel
    let big: Bool

    var body: some View {
        let path = tile.art ?? tile.program?.icon
        ZStack {
            if let m = tile.matchup { MatchupArt(matchup: m, size: big ? 152 : 108) }
            else { ChannelArt(channel: channel, art: state.api?.liveLogoURL(path), logoWidth: big ? 400 : 260) }
        }
        .overlay(alignment: .bottomTrailing) {
            // Which channel it's on, like a network's bug.
            if !big, tile.matchup != nil || path?.isEmpty == false {
                ChannelLogo(channel: channel, width: 100, height: 52).background(.black.opacity(0.6), in: RoundedRectangle(cornerRadius: 12)).padding(16)
            }
        }
    }
}

/// The programme's picture, over the channel's logo so one that doesn't load leaves the channel.
private struct ChannelArt: View {
    let channel: LiveChannel
    let art: URL?
    let logoWidth: CGFloat

    var body: some View {
        ZStack {
            LinearGradient(colors: [.wrenRaisedHigh, .wrenRaised], startPoint: .topLeading, endPoint: .bottomTrailing)
            // Behind the page a channel without a logo is only its colours: four letters would float there.
            if logoWidth < 400 || channel.logo?.isEmpty == false { ChannelLogo(channel: channel, width: logoWidth, height: logoWidth * 0.55) }
            if let art { RemoteImage(url: art, quiet: true) }
        }
    }
}

/// Two teams over their colours, like a scoreboard.
private struct MatchupArt: View {
    let matchup: LiveMatchup
    let size: CGFloat

    var body: some View {
        ZStack {
            LinearGradient(colors: [Color(hex: matchup.away.color) ?? Color(red: 0.17, green: 0.16, blue: 0.2), Color(hex: matchup.home.color) ?? Color(red: 0.23, green: 0.21, blue: 0.26)],
                           startPoint: .topLeading, endPoint: .bottomTrailing)
            // Darkened, so white logos and names read on any team's colour.
            Color.black.opacity(0.32)
            HStack(spacing: size * 0.25) {
                team(matchup.away)
                Text("@").font(.ui(size * 0.34, .medium)).foregroundStyle(.white.opacity(0.8))
                team(matchup.home)
            }
        }
    }

    private func team(_ t: LiveTeam) -> some View {
        VStack(spacing: 8) {
            if let logo = t.logo, let url = URL(string: logo) { RemoteImage(url: url, contentMode: .fit, quiet: true).frame(width: size, height: size) } else {
                Text(t.name.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined().uppercased()).font(.heading(size: size * 0.36)).foregroundStyle(.white)
                    .frame(width: size, height: size).background(.white.opacity(0.16), in: Circle())
            }
            Text(t.short ?? t.name).font(.ui(24, .semibold)).foregroundStyle(.white).lineLimit(1)
        }
        .frame(width: size * 1.5)
    }
}

/// A channel's logo, or the start of its name when it has none.
struct ChannelLogo: View {
    @Environment(AppState.self) private var state
    let channel: LiveChannel
    let width: CGFloat
    let height: CGFloat

    var body: some View {
        Group {
            // No box behind it: logos are drawn for dark backgrounds.
            if let logo = channel.logo, !logo.isEmpty { RemoteImage(url: state.api?.liveLogoURL(logo), contentMode: .fit, quiet: true).padding(6) }
            else { Text(channel.name.prefix(4).uppercased()).font(.ui(min(26, height * 0.45), .bold)).lineLimit(1).minimumScaleFactor(0.5).opacity(0.7) }
        }
        .frame(width: width, height: height)
        .accessibilityHidden(true)
    }
}

struct LiveBadge: View {
    var text = "LIVE"
    var color = Color(red: 0.86, green: 0.16, blue: 0.16)
    var body: some View { Text(text).font(.ui(21, .bold)).foregroundStyle(.white).lineLimit(1).padding(.horizontal, 12).padding(.vertical, 4).background(color, in: RoundedRectangle(cornerRadius: 8)) }
}

// MARK: The guide's parts

private enum GuideSize {
    static let channel: CGFloat = 464
    static let gap: CGFloat = 16
    static let row: CGFloat = 116
    static let timeline: CGFloat = 1920 - TV.gutter * 2 - channel - gap
    static func x(_ d: Date, _ start: Date) -> CGFloat { timeline * CGFloat(d.timeIntervalSince(start) / LiveTVView.span) }
}

/// Half-hour marks over the timeline, and where now is.
private struct Ruler: View {
    let start: Date
    let now: Date

    var body: some View {
        HStack(spacing: GuideSize.gap) {
            Text(start <= now ? "Today" : start.formatted(date: .omitted, time: .shortened)).padding(.leading, 8).frame(width: GuideSize.channel, alignment: .leading)
            ZStack(alignment: .leading) {
                ForEach(0..<Int(LiveTVView.span / LiveTVView.step), id: \.self) { i in
                    let t = start.addingTimeInterval(Double(i) * LiveTVView.step)
                    Text(t.formatted(date: .omitted, time: .shortened)).padding(.leading, 12).offset(x: GuideSize.x(t, start))
                }
                if now >= start {
                    Circle().fill(Color.wrenEmber).frame(width: 16, height: 16).offset(x: GuideSize.x(now, start) - 8, y: 20)
                }
            }
            .frame(width: GuideSize.timeline, alignment: .leading)
        }
        .font(.ui(25, .medium)).foregroundStyle(Color.wrenMuted).frame(height: 54)
    }
}

private struct GuideRow: View {
    let channel: LiveChannel
    let programs: [LiveProgram]
    let now: Date
    let start: Date
    /// The window has been moved on from now.
    let moved: Bool
    let favorite: Bool
    let focused: (LiveProgram?) -> Void
    /// Moves the window back (-1) or on (1).
    let page: (Double) -> Void
    let hold: (LiveProgram?, CGRect) -> Void
    let action: () -> Void

    var body: some View {
        let end = start.addingTimeInterval(LiveTVView.span)
        let current = programs.first { $0.airing(now) } ?? channel.now
        HStack(spacing: GuideSize.gap) {
            cell(channel.name, width: GuideSize.channel, airing: false, program: current) { on in
                HStack(spacing: 22) {
                    VStack(spacing: 2) {
                        ChannelLogo(channel: channel, width: 120, height: 66)
                        HStack(spacing: 8) {
                            if favorite { Image(systemName: "star.fill").font(.ui(19)).foregroundStyle(Color.wrenStar) }
                            if let n = channel.number, !n.isEmpty { Text(n).font(.ui(21)).opacity(0.6) }
                        }
                    }
                    // Two lines: provider names are long, and the end is what tells them apart.
                    Text(channel.name).font(.ui(27, .semibold)).lineLimit(2).frame(maxWidth: .infinity, alignment: .leading)
                }
                .padding(.horizontal, 22)
            }
            // While the window is moved, left goes back along the schedule rather than out to the channel.
            .disabled(moved)
            let visible = programs.filter { $0.endDate > start && $0.startDate < end }
            ZStack(alignment: .leading) {
                if visible.isEmpty {
                    cell("\(channel.name), no guide information", width: GuideSize.timeline, airing: false, program: nil, edges: true) { _ in Text("No guide information").font(.ui(27)).opacity(0.6).padding(.horizontal, 28) }
                }
                ForEach(visible, id: \.start) { p in
                    let from = max(p.startDate, start), to = min(p.endDate, end)
                    let w = GuideSize.x(to, start) - GuideSize.x(from, start) - 8
                    cell("\(p.title), \(p.timeRange)", width: max(w, 8), airing: p.airing(now), program: p, before: p.startDate <= start, after: p.endDate >= end) { _ in
                        if w > 60 {
                            VStack(alignment: .leading, spacing: 2) {
                                HStack(spacing: 10) {
                                    if p.isLive { LiveBadge() }
                                    if p.isNew { LiveBadge(text: "NEW", color: .wrenEmber) }
                                    Text(p.title).font(.ui(28, .semibold))
                                }
                                Text(p.airing(now) ? p.timeRange : p.startDate.formatted(date: .omitted, time: .shortened)).font(.ui(24)).opacity(0.6)
                            }
                            .lineLimit(1).padding(.horizontal, w < 150 ? 14 : 28)
                        }
                    }
                    .offset(x: GuideSize.x(from, start))
                }
            }
            .frame(width: GuideSize.timeline, height: GuideSize.row, alignment: .leading)
        }
        .frame(height: GuideSize.row)
    }

    private func cell(_ name: String, width: CGFloat, airing: Bool, program: LiveProgram?, edges: Bool = false, before: Bool = false, after: Bool = false, @ViewBuilder _ content: @escaping (Bool) -> some View) -> some View {
        let shape = RoundedRectangle(cornerRadius: 20, style: .continuous)
        return Press(grow: 1, name: name, hold: { hold(program, $0) }, onFocus: { if $0 { focused(program) } }, action: action) { on in
            content(on).foregroundStyle(on ? Color.wrenInk : .wrenCream)
                .frame(width: width, height: GuideSize.row, alignment: .leading)
                .background(on ? Color.wrenCream : .wrenCream.opacity(airing ? 0.11 : 0.05))
                .overlay(alignment: .bottomLeading) { if airing, let program { Rectangle().fill(Color.wrenEmber).frame(width: width * program.progress(at: now), height: 6) } }
                .clipShape(shape)
        }
        .onMoveCommand { d in
            if d == .right, after || edges { page(1) } else if d == .left, before || edges { page(-1) }
        }
    }
}

// MARK: Search

/// Channels and programmes by name, across the whole guide.
private struct LiveSearch: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    let now: Date
    let watch: (LiveChannel) -> Void
    @State private var query = ""
    @State private var result: LiveSearchResult?
    @FocusState private var typing: Bool

    var body: some View {
        let q = query.trimmingCharacters(in: .whitespaces)
        VStack(alignment: .leading, spacing: 22) {
            Text("Search Live TV").font(.heading(size: 46))
            TextField("Channels, shows and games", text: $query).focused($typing).onAppear { typing = true }
            if q.count < 2 {
                Text("Press OK to type.").font(.ui(28)).foregroundStyle(Color.wrenMuted)
            } else if let r = result {
                let byId = Dictionary(state.liveChannels.map { ($0.id, $0) }) { a, _ in a }
                let airings = r.airings.filter { byId[$0.channelId] != nil }
                if r.channels.isEmpty, airings.isEmpty { Text("Nothing matches “\(q)”.").font(.ui(28)).foregroundStyle(Color.wrenMuted) }
                VStack(spacing: 4) {
                    ForEach(r.channels.prefix(20)) { c in
                        let ch = byId[c.id] ?? c
                        ListRow(title: ch.name, detail: ch.now.map { "On now: \($0.title)" } ?? ch.groupName, leading: { ChannelLogo(channel: ch, width: 128, height: 72) }, trailing: { _ in EmptyView() }) { watch(ch) }
                    }
                    ForEach(airings.prefix(40), id: \.self) { a in
                        if let ch = byId[a.channelId] {
                            let p = a.program, soon = p.startDate > now
                            let following = state.followsShow(p.title)
                            // What's still to come can be followed.
                            ListRow(title: p.title, detail: "\(ch.name) · \(p.timing(now))", value: soon ? (following ? "Following" : "Follow") : nil,
                                    leading: { ChannelLogo(channel: ch, width: 128, height: 72) }, trailing: { _ in EmptyView() }) { if soon { state.toggleLiveShow(p.title) } else { watch(ch) } }
                        }
                    }
                }
            } else {
                Loading(top: 20)
            }
        }
        .task(id: q) {
            guard q.count >= 2 else { result = nil; return }
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled, let r = try? await state.api?.liveSearch(q), !Task.isCancelled else { return }
            result = r
        }
    }
}
