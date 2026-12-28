import SwiftUI

/// Live TV: a game or show on now at the top, playing muted, over an
/// overview or a guide. The overview is shelves: live and upcoming games with
/// the teams' logos, the viewer's followed shows and channels, and what's on
/// by kind. The guide is a grid of channels and times, with filters
/// (favorites, recent, kinds of channel, the provider's groups) and a search
/// of channels and upcoming shows. Tapping what's on watches it; tapping
/// what's coming up, or holding anything, opens what can be done with it, and
/// a channel's logo its schedule.
struct LiveTVView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    @State private var guide: [String: [LiveProgram]] = [:]
    @State private var loaded = false
    @State private var error: String?
    @State private var query = ""
    @AppStorage("liveFilter") private var filter = "all"
    @State private var now = Date()
    @State private var schedule: LiveChannel?
    @State private var options: LiveTile?
    @State private var results: LiveSearchResult?
    @State private var preview = LivePreview()
    /// "overview" or "guide".
    @AppStorage("liveView") private var view = "overview"
    @State private var shelves: [LiveShelf]?
    @State private var overviewError: String?
    @State private var finding = false
    @FocusState private var typing: Bool
    /// The left edge of the guide; paged half an hour at a time.
    @State private var from = LiveTVView.halfHour(Date())
    @State private var guideUntil = Date()

    private static func halfHour(_ d: Date) -> Date {
        Date(timeIntervalSince1970: (d.timeIntervalSince1970 / 1800).rounded(.down) * 1800)
    }

    private var channels: [LiveChannel] { state.liveChannels }

    @AppStorage("liveProvider") private var provider = ""
    @State private var providers: [LiveProvider] = []
    /// With more than one provider, the one the guide shows; nil for all of them.
    private var chosenProvider: LiveProvider? { providers.count > 1 ? providers.first { $0.id == provider } : nil }
    /// The chosen provider's channels, or every channel.
    private var mine: [LiveChannel] {
        guard let p = chosenProvider else { return channels }
        return channels.filter { $0.source == p.id }
    }

    /// Shows one provider's channels ("" for all). A group belongs to one provider's playlist.
    private func pickProvider(_ id: String) {
        provider = id
        if filter.hasPrefix("group:") { filter = "all" }
    }

    private var groups: [String] {
        var seen = Set<String>(), out: [String] = []
        for c in mine { if let g = c.group, !g.isEmpty, seen.insert(g).inserted { out.append(g) } }
        return out
    }

    private var genres: [LiveGenre] {
        let have = Set(mine.compactMap(\.genre))
        return LiveGenre.allCases.filter { have.contains($0.rawValue) }
    }

    private var searching: Bool { !query.trimmingCharacters(in: .whitespaces).isEmpty }

    private var shown: [LiveChannel] {
        switch filter {
        case "favorites": return mine.filter { state.liveFavorites.contains($0.id) }
        case "recent":
            let byId = Dictionary(mine.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
            return state.liveRecents.compactMap { byId[$0] }
        case let f where f.hasPrefix("genre:"): return mine.filter { $0.genre == f.dropFirst(6).description }
        case let f where f.hasPrefix("group:"): return mine.filter { $0.group == f.dropFirst(6).description }
        default: return mine
        }
    }

    /// The channel the top of the page shows.
    private var spotlight: LiveChannel? {
        state.liveRecents.lazy.compactMap { id in channels.first { $0.id == id } }.first ?? channels.first
    }

    private var overview: Bool { view == "overview" }

    private func channel(_ t: LiveTile) -> LiveChannel? { channels.first { $0.id == t.channelId } }

    /// What the page leads with: the overview's first card that's on now, or
    /// the channel last watched.
    private var lead: LiveTile? {
        shelves?.lazy.flatMap(\.tiles).first { t in channel(t) != nil && (t.program.map { $0.startDate <= now } ?? true) }
            ?? (shelves != nil || overviewError != nil ? spotlight.map { LiveTile(channelId: $0.id, program: onNow($0)) } : nil)
    }

    /// The channel playing muted: the open sheet's, else the top of the page's.
    private var previewing: LiveChannel? {
        if state.playingLive != nil || state.playing != nil { return nil }
        if let schedule { return schedule }
        if let t = options { return (t.program?.startDate ?? .distantPast) <= now ? channel(t) : nil }
        return finding ? nil : lead.flatMap(channel)
    }

    var body: some View {
        Group {
            if !loaded {
                WrenSpinner().frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let error, channels.isEmpty {
                ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
            } else if channels.isEmpty {
                ContentUnavailableView("No channels", systemImage: "antenna.radiowaves.left.and.right",
                                       description: Text(state.isAdmin ? "Add channels in the server’s web console."
                                                         : "The server owner hasn’t added any channels yet."))
            } else {
                page
            }
        }
        .navigationTitle("Live TV")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar(.hidden, for: .navigationBar)
        .refreshable { await load() }
        .task(id: state.refreshTick) { await load() }
        .task(id: query) { await search() }
        .task {
            var ticks = 0
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(30))
                now = Date()
                if from < Self.halfHour(now) { from = Self.halfHour(now) }
                ticks += 1
                if ticks % 10 == 0 { await load() }
            }
        }
        .task(id: "\(state.refreshTick)|\(state.liveShows.count)|\(state.liveFavorites.count)|\(state.liveRecents.first ?? "")") {
            while !Task.isCancelled {
                await loadOverview()
                try? await Task.sleep(for: .seconds(120))
            }
        }
        // A sheet borrows the preview; the top of the page takes it back.
        .onChange(of: previewing?.id) { _, _ in
            preview.show(previewing, api: state.api, after: .milliseconds(schedule != nil || options != nil ? 300 : 700))
        }
        .onAppear { preview.show(previewing, api: state.api) }
        .onDisappear { preview.stop() }
        .sheet(item: $schedule) { ch in
            ScheduleSheet(channel: ch, programs: programs(ch), now: now, preview: preview,
                          favorite: state.liveFavorites.contains(ch.id), toggleFavorite: { toggleFavorite(ch) }) {
                schedule = nil
                play(ch)
            }
            .presentationDetents([.medium, .large])
        }
        .sheet(item: $options) { t in
            if let ch = channel(t) {
                TileOptionsSheet(tile: t, channel: ch, now: now, preview: preview,
                                 favorite: state.liveFavorites.contains(ch.id), toggleFavorite: { toggleFavorite(ch) }) {
                    options = nil
                    play(ch)
                } seeSchedule: {
                    options = nil
                    // One sheet leaves before the next comes.
                    Task { try? await Task.sleep(for: .milliseconds(400)); schedule = ch }
                }
                .presentationDetents([.medium, .large])
            }
        }
    }

    // MARK: The page

    private var page: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                // Out of the way while searching: the keyboard takes half the screen.
                if !finding, let t = lead, let ch = channel(t) { hero(t, ch) } else { Color.clear.frame(height: m.compact ? 90 : 120) }
                choices.padding(.top, 10)
                if finding, !overview { findField.padding(.top, 12) }
                Group {
                    if overview { overviewShelves } else if searching { searchList } else { grid }
                }
                .padding(.top, 20)
            }
            .padding(.bottom, 32)
        }
        .scrollDismissesKeyboard(.immediately)
        .ignoresSafeArea(edges: .top)
        .artworkPage()
    }

    private func hero(_ t: LiveTile, _ ch: LiveChannel) -> some View {
        let fav = state.liveFavorites.contains(ch.id)
        return HeroBox(art: AnyView(LiveHeroArt(tile: t, channel: ch, preview: preview)), small: !m.compact) {
            HStack(spacing: 7) {
                TileBadges(tile: t, now: now)
                Text([ch.number, ch.name].compactMap { $0 }.joined(separator: " · ")).font(.footnote.weight(.medium)).lineLimit(1)
            }
            Text(t.matchup?.title(short: true) ?? t.program?.title ?? ch.name).font(.heading(size: m.heroTitle)).lineLimit(2).padding(.top, 10)
            if let p = t.program {
                Text(liveTiming(p, now: now)).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.8)).lineLimit(1).padding(.top, 8)
            }
            HStack(spacing: 10) {
                Button { play(ch) } label: { Label("Watch live", systemImage: "play.fill") }.buttonStyle(.primaryCapsule)
                RoundButton(fav ? "star.fill" : "star", fav ? "Remove channel from favorites" : "Add channel to favorites", size: 46, on: fav) { toggleFavorite(ch) }
                RoundButton("info.circle", "Details", size: 46) { options = t }
            }
            .padding(.top, 16)
        }
    }

    private var choices: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                Chip("Overview", selected: overview) { view = "overview"; finding = false; query = "" }
                Chip("Guide", selected: !overview) { view = "guide" }
                if !overview {
                    Rectangle().fill(Color.wrenLineStrong).frame(width: 1, height: 20).padding(.horizontal, 3)
                    Button {
                        withAnimation(.wren(0.3)) { finding.toggle() }
                        query = ""
                        typing = finding
                    } label: { ChipLabel("Search", symbol: "magnifyingglass") }.buttonStyle(.plain)
                    if providers.count > 1 {
                        ChipMenu(symbol: "antenna.radiowaves.left.and.right", options: [("", "All providers")] + providers.map { ($0.id, $0.name) },
                                 selection: Binding(get: { chosenProvider?.id ?? "" }, set: { pickProvider($0) }))
                    }
                    ChipMenu(symbol: "slider.horizontal.3", options: kinds,
                             selection: Binding(get: { filter == "favorites" || filter.hasPrefix("group:") ? "all" : filter }, set: { filter = $0 }))
                    Chip("Favorites", selected: filter == "favorites") { filter = filter == "favorites" ? "all" : "favorites" }
                    if groups.count > 1 {
                        ChipMenu(symbol: "folder", options: [("", "Groups")] + groups.map { ("group:" + $0, $0) },
                                 selection: Binding(get: { filter.hasPrefix("group:") ? filter : "" }, set: { filter = $0.isEmpty ? "all" : $0 }))
                    }
                }
            }
            .padding(.horizontal, m.gutter)
        }
    }

    private var kinds: [(String, String)] {
        [("all", "All channels")] + (state.liveRecents.isEmpty ? [] : [("recent", "Recent")]) + genres.map { ("genre:\($0.rawValue)", $0.name) }
    }

    private var findField: some View {
        FindField("Search channels and shows", text: $query).focused($typing)
            .frame(maxWidth: 520)
            .padding(.horizontal, m.gutter)
    }

    // MARK: Overview

    @ViewBuilder
    private var overviewShelves: some View {
        if let shelves {
            LazyVStack(alignment: .leading, spacing: 26) {
                ForEach(shelves) { sh in
                    Shelf(title: sh.title) {
                        ForEach(sh.tiles) { t in
                            if let ch = channel(t) {
                                Button { open(t, in: sh.tiles) } label: { TileCard(tile: t, channel: ch, now: now).frame(width: m.compact ? 220 : 256) }
                                    .buttonStyle(PlainPress())
                                    .contextMenu { tileMenu(t, ch) }
                            }
                        }
                    }
                }
            }
            if shelves.isEmpty {
                ContentUnavailableView("Nothing to show yet", systemImage: "sportscourt",
                                       description: Text("Once the guide has loaded, games, your shows and what’s on gather here."))
            }
        } else if let overviewError {
            ContentUnavailableView("No overview", systemImage: "exclamationmark.triangle", description: Text(overviewError))
        } else {
            WrenSpinner().frame(maxWidth: .infinity).padding(.top, 60)
        }
    }

    @ViewBuilder private func tileMenu(_ t: LiveTile, _ ch: LiveChannel) -> some View {
        let fav = state.liveFavorites.contains(ch.id)
        Button("Watch \(ch.name)", systemImage: "play.fill") { play(ch) }
        Button(fav ? "Remove Channel from Favorites" : "Add Channel to Favorites", systemImage: fav ? "star.slash" : "star") { toggleFavorite(ch) }
        if let p = t.program, t.matchup == nil {
            let following = state.followsShow(p.title)
            Button(following ? "Stop Following “\(p.title)”" : "Follow “\(p.title)”", systemImage: following ? "checkmark" : "plus") {
                state.toggleLiveShow(p.title)
            }
        }
        Button("Details", systemImage: "info.circle") { options = t }
    }

    /// A card plays when it's on now; one coming up shows its options.
    private func open(_ t: LiveTile, in shelf: [LiveTile]) {
        guard let ch = channel(t) else { return }
        if let p = t.program, p.startDate > now { options = t; return }
        var ids: [String] = []
        for x in shelf where !ids.contains(x.channelId) { ids.append(x.channelId) }
        play(ch, channelIds: ids)
    }

    private func loadOverview() async {
        guard let api = state.api else { return }
        do {
            shelves = try await api.liveOverview()
            overviewError = nil
        } catch is CancellationError {
        } catch {
            if shelves == nil {
                overviewError = (error as? WrenTVError)?.status == 404 ? "Your WrenTV server needs an update for the Live TV overview." : error.localizedDescription
            }
        }
    }

    // MARK: Guide

    private static let row: CGFloat = 58
    private var logos: CGFloat { m.compact ? 62 : 92 }
    /// How much of the day is across the guide.
    private var span: TimeInterval { m.compact ? 75 * 60 : 150 * 60 }

    private var grid: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(Calendar.current.isDateInToday(from) ? "Today" : from.formatted(.dateTime.weekday(.wide))).font(.heading(size: 17))
                Spacer()
                if from > Self.halfHour(now) { Button("Now") { withAnimation(.wren()) { from = Self.halfHour(now) } }.buttonStyle(.softCapsule) }
                RoundButton("chevron.left", "Earlier", size: 36) { turn(-1) }.disabled(from <= Self.halfHour(now))
                RoundButton("chevron.right", "Later", size: 36) { turn(1) }
            }
            .padding(.horizontal, m.gutter)
            if shown.isEmpty {
                ContentUnavailableView(filter == "favorites" ? "No favorites yet" : "No channels here", systemImage: filter == "favorites" ? "star" : "tv",
                                       description: Text(filter == "favorites" ? "Hold a channel in the guide to add it." : ""))
            } else {
                ruler
                LazyVStack(spacing: 4) { ForEach(shown) { guideRow($0) } }
                    .overlay { nowLine }
                    .contentShape(Rectangle())
                    .simultaneousGesture(DragGesture(minimumDistance: 24).onEnded { g in
                        guard abs(g.translation.width) > 50, abs(g.translation.width) > abs(g.translation.height) * 1.5 else { return }
                        turn(g.translation.width < 0 ? 1 : -1)
                    })
            }
        }
    }

    private func turn(_ n: Int) {
        let to = max(Self.halfHour(now), from.addingTimeInterval(Double(n) * (m.compact ? 1800 : 3600)))
        withAnimation(.wren()) { from = to }
        if to.addingTimeInterval(span) > guideUntil { Task { await loadMore() } }
    }

    private func x(_ d: Date, _ width: CGFloat) -> CGFloat { CGFloat(d.timeIntervalSince(from) / span) * width }

    private var ruler: some View {
        GeometryReader { g in
            ForEach(0..<Int(span / 1800) + 1, id: \.self) { i in
                let t = from.addingTimeInterval(Double(i) * 1800)
                if x(t, g.size.width) < g.size.width - 30 {
                    Text(t.formatted(date: .omitted, time: .shortened)).fixedSize().offset(x: x(t, g.size.width) + 2)
                }
            }
        }
        .font(.caption).foregroundStyle(Color.wrenMuted)
        .frame(height: 16)
        .padding(.leading, m.gutter + logos)
        .accessibilityHidden(true)
    }

    private var nowLine: some View {
        GeometryReader { g in
            let px = x(now, g.size.width)
            if px >= 0, px <= g.size.width {
                Rectangle().fill(Color.wrenEmber).frame(width: 1.5).offset(x: px)
            }
        }
        .padding(.leading, m.gutter + logos)
        .allowsHitTesting(false)
    }

    private func guideRow(_ ch: LiveChannel) -> some View {
        HStack(spacing: 0) {
            Button { schedule = ch } label: {
                VStack(spacing: 2) {
                    ChannelLogo(url: state.api?.liveLogoURL(ch.logo), name: ch.name).frame(width: m.compact ? 42 : 56, height: 28)
                    HStack(spacing: 3) {
                        if state.liveFavorites.contains(ch.id) { Image(systemName: "star.fill").font(.system(size: 8)).foregroundStyle(Color.wrenStar) }
                        if let n = ch.number { Text(n).font(.caption2.monospacedDigit()).foregroundStyle(Color.wrenMuted) }
                    }
                }
                .frame(width: logos - 10, height: Self.row)
                .contentShape(Rectangle())
            }
            .buttonStyle(PlainPress())
            .accessibilityLabel("\(ch.name), schedule")
            Spacer(minLength: 0)
            GeometryReader { g in
                let end = from.addingTimeInterval(span)
                let on = programs(ch).filter { $0.endDate > from && $0.startDate < end }
                if on.isEmpty {
                    block(ch, nil, width: g.size.width)
                } else {
                    ForEach(on, id: \.start) { p in
                        let left = max(0, x(p.startDate, g.size.width)), right = min(g.size.width, x(p.endDate, g.size.width))
                        block(ch, p, width: right - left).offset(x: left)
                    }
                }
            }
            .frame(height: Self.row)
            .clipped()
        }
        .padding(.leading, m.gutter)
    }

    private func block(_ ch: LiveChannel, _ p: LiveProgram?, width: CGFloat) -> some View {
        let airing = p.map { $0.startDate <= now && now < $0.endDate } ?? true
        let tile = LiveTile(channelId: ch.id, program: p)
        return Button { if airing { play(ch) } else { options = tile } } label: {
            VStack(alignment: .leading, spacing: 2) {
                Text(p?.title ?? ch.name).font(.footnote.weight(airing ? .semibold : .medium)).lineLimit(1)
                Text(p.map { airing ? "\(max(0, Int($0.endDate.timeIntervalSince(now) / 60))) min left" : $0.startDate.formatted(date: .omitted, time: .shortened) } ?? "No guide")
                    .font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
            // A sliver has no room for words.
            .opacity(width > 40 ? 1 : 0)
            .padding(.horizontal, 9)
            .frame(width: max(width - 3, 0), height: Self.row, alignment: .leading)
            .background(Color.wrenCream.opacity(airing ? 0.13 : 0.05), in: RoundedRectangle(cornerRadius: 8))
            .contentShape(Rectangle())
        }
        .buttonStyle(PlainPress())
        .contextMenu { tileMenu(tile, ch) }
        .accessibilityLabel("\(p?.title ?? ch.name), \(ch.name), \(p.map { liveTiming($0, now: now) } ?? "")")
    }

    // MARK: Search

    @ViewBuilder
    private var searchList: some View {
        if let r = results {
            LazyVStack(alignment: .leading, spacing: 4) {
                let found = r.channels.compactMap { c in channels.first { $0.id == c.id } }
                if !found.isEmpty {
                    Text("Channels").font(.heading(size: 17)).padding(.horizontal, m.gutter)
                    ForEach(found) { guideRow($0) }
                }
                if !r.airings.isEmpty {
                    Text("Shows").font(.heading(size: 17)).padding(.horizontal, m.gutter).padding(.top, 16)
                    ForEach(r.airings, id: \.self) { a in
                        if let ch = channels.first(where: { $0.id == a.channelId }) { airingRow(a.program, ch).padding(.horizontal, m.gutter).padding(.vertical, 5) }
                    }
                }
            }
            if r.channels.isEmpty && r.airings.isEmpty { ContentUnavailableView.search(text: query) }
        } else {
            WrenSpinner().frame(maxWidth: .infinity).padding(.top, 40)
        }
    }

    private func airingRow(_ p: LiveProgram, _ ch: LiveChannel) -> some View {
        let airing = p.startDate <= now && now < p.endDate
        return Button { airing ? play(ch) : (options = LiveTile(channelId: ch.id, program: p)) } label: {
            HStack(spacing: 12) {
                LiveArt(program: p, channel: ch, logo: state.api?.liveLogoURL(ch.logo))
                    .frame(width: 96, height: 54)
                    .clipShape(RoundedRectangle(cornerRadius: 6))
                VStack(alignment: .leading, spacing: 3) {
                    Text(p.title).font(.subheadline.weight(.semibold)).lineLimit(1)
                    HStack(spacing: 5) {
                        if airing { LiveBadge(text: "ON NOW", color: .wrenEmber) }
                        if p.isNew { LiveBadge(text: "NEW", color: .white.opacity(0.22)) }
                        Text([p.episode, ch.name, airing ? nil : when(p)].compactMap { $0 }.joined(separator: " · "))
                            .font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
                    }
                }
                Spacer(minLength: 0)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
    }

    private func when(_ p: LiveProgram) -> String {
        Calendar.current.isDateInToday(p.startDate) ? p.startDate.formatted(date: .omitted, time: .shortened)
            : p.startDate.formatted(.dateTime.weekday(.abbreviated).hour().minute())
    }

    // MARK: Data

    private func programs(_ ch: LiveChannel) -> [LiveProgram] {
        guide[ch.id] ?? [ch.now, ch.next].compactMap { $0 }
    }

    private func onNow(_ ch: LiveChannel) -> LiveProgram? {
        programs(ch).first { $0.startDate <= now && now < $0.endDate }
    }

    private func next(_ ch: LiveChannel) -> LiveProgram? {
        programs(ch).first { $0.startDate > now }
    }

    private func load() async {
        guard let api = state.api else { return }
        do {
            async let lineup = api.liveLineup()
            async let g = api.liveGuide(from: nil, hours: 12)
            let l = try await lineup
            state.liveChannels = l.channels
            providers = l.providers ?? []
            state.liveFavorites = Set(l.favorites ?? [])
            state.liveShows = Set((l.shows ?? []).map(liveShowKey))
            state.liveRecents = l.recents ?? []
            if let g = try? await g {
                guide = Dictionary(g.map { ($0.id, $0.programs) }, uniquingKeysWith: { a, _ in a })
                guideUntil = Date().addingTimeInterval(12 * 3600)
            }
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
        now = Date()
        loaded = true
    }

    /// The next few hours, when the guide is turned past what's loaded.
    private func loadMore() async {
        guard let api = state.api, let g = try? await api.liveGuide(from: guideUntil, hours: 6) else { return }
        for c in g {
            let have = guide[c.id] ?? []
            let starts = Set(have.map(\.start))
            guide[c.id] = (have + c.programs.filter { !starts.contains($0.start) }).sorted { $0.start < $1.start }
        }
        guideUntil = guideUntil.addingTimeInterval(6 * 3600)
    }

    private func search() async {
        let q = query.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty, let api = state.api else { results = nil; return }
        try? await Task.sleep(for: .milliseconds(250))
        guard !Task.isCancelled, let r = try? await api.liveSearch(q), !Task.isCancelled else { return }
        results = r
    }

    private func toggleFavorite(_ ch: LiveChannel) { state.toggleLiveFavorite(ch.id) }

    private func play(_ ch: LiveChannel, channelIds: [String]? = nil) {
        preview.stop()
        schedule = nil
        options = nil
        state.liveRecents = [ch.id] + state.liveRecents.filter { $0 != ch.id }
        state.playingLive = LiveTarget(channelId: ch.id, group: nil, channelIds: channelIds ?? (searching ? nil : shown.map(\.id)))
    }
}

/// The art behind the top of the page, with its channel playing muted over
/// it once there's a picture.
private struct LiveHeroArt: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let tile: LiveTile
    let channel: LiveChannel
    let preview: LivePreview

    var body: some View {
        GeometryReader { g in
            let picture = m.compact ? max(g.size.height * 0.68, g.size.width * 9 / 16) : g.size.height
            ZStack {
                if let match = tile.matchup {
                    MatchupArt(matchup: match, mark: m.compact ? 104 : 150, lift: g.size.height * (m.compact ? 0.36 : 0.12), push: m.compact ? 0 : g.size.width * 0.4)
                } else {
                    LiveTileArt(tile: tile, channel: channel, big: true, bug: false)
                        .frame(width: g.size.width, height: picture).clipped()
                        .frame(maxHeight: .infinity, alignment: .top)
                }
                if preview.channelId == channel.id {
                    LivePreviewSurface(player: preview.player)
                        .frame(width: g.size.width, height: picture).clipped()
                        .frame(maxHeight: .infinity, alignment: .top)
                        .opacity(preview.showing ? 1 : 0)
                        .animation(.easeOut(duration: 0.4), value: preview.showing)
                }
            }
        }
    }
}

/// A channel's muted live picture over the programme's art until it starts.
private struct LivePicture: View {
    @Environment(AppState.self) private var state
    let channel: LiveChannel
    let program: LiveProgram?
    let preview: LivePreview
    var tile: LiveTile? = nil

    var body: some View {
        ZStack {
            if let tile {
                LiveTileArt(tile: tile, channel: channel, big: true)
            } else {
                LiveArt(program: program, channel: channel, logo: state.api?.liveLogoURL(channel.logo))
            }
            if preview.channelId == channel.id {
                LivePreviewSurface(player: preview.player)
                    .opacity(preview.showing ? 1 : 0)
                    .animation(.easeOut(duration: 0.4), value: preview.showing)
            }
        }
    }
}

/// What a channel is showing over the next hours.
private struct ScheduleSheet: View {
    @Environment(AppState.self) private var state
    let channel: LiveChannel
    let programs: [LiveProgram]
    let now: Date
    let preview: LivePreview
    let favorite: Bool
    let toggleFavorite: () -> Void
    let watch: () -> Void

    var body: some View {
        NavigationStack {
            List {
                Button(action: watch) {
                    ZStack(alignment: .bottomLeading) {
                        LivePicture(channel: channel, program: programs.first { $0.startDate <= now && now < $0.endDate }, preview: preview)
                        HStack {
                            LiveBadge(text: "LIVE", color: .wrenLive)
                            Spacer()
                            Image(systemName: "play.fill").font(.title3).foregroundStyle(.white)
                                .padding(10).background(.black.opacity(0.5), in: Circle())
                        }
                        .padding(10)
                    }
                    .aspectRatio(16 / 9, contentMode: .fit)
                    .clipShape(RoundedRectangle(cornerRadius: 12))
                }
                .buttonStyle(.plain)
                .listRowSeparator(.hidden)
                .listRowBackground(Color.clear)
                if programs.isEmpty {
                    Text("This channel has no guide.").foregroundStyle(Color.wrenMuted)
                }
                ForEach(programs.filter { $0.endDate > now }, id: \.start) { p in
                    let airing = p.startDate <= now
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 6) {
                            Text(p.startDate.formatted(date: .omitted, time: .shortened))
                                .font(.caption.monospacedDigit()).foregroundStyle(Color.wrenMuted)
                            if airing { LiveBadge(text: "ON NOW", color: .wrenEmber) }
                            if p.isLive { LiveBadge(text: "LIVE", color: .wrenLive) }
                            if p.isNew { LiveBadge(text: "NEW", color: .white.opacity(0.22)) }
                        }
                        HStack {
                            Text(p.title).font(.headline)
                            Spacer(minLength: 8)
                            let following = state.followsShow(p.title)
                            Button(following ? "Following" : "Follow", systemImage: following ? "checkmark" : "plus") { state.toggleLiveShow(p.title) }
                                .font(.caption.weight(.semibold)).buttonStyle(.bordered).buttonBorderShape(.capsule)
                                .tint(following ? .wrenEmber : .secondary)
                        }
                        if let e = p.episode { Text(e).font(.caption).foregroundStyle(Color.wrenMuted) }
                        if let d = p.description, !d.isEmpty {
                            Text(d).font(.subheadline).foregroundStyle(Color.wrenMuted).lineLimit(3)
                        }
                        if airing { ProgressView(value: p.progress(at: now)).tint(.wrenEmber) }
                    }
                    .padding(.vertical, 2)
                    .listRowBackground(Color.clear)
                }
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .background(menuGround)
            .navigationTitle(channel.name)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    ChannelLogo(url: state.api?.liveLogoURL(channel.logo), name: channel.name).frame(width: 48, height: 30)
                }
                ToolbarItemGroup(placement: .topBarTrailing) {
                    Button(favorite ? "Remove from favorites" : "Add to favorites", systemImage: favorite ? "star.fill" : "star", action: toggleFavorite)
                        .tint(.wrenStar)
                    Button("Watch", systemImage: "play.fill", action: watch)
                }
            }
        }
    }
}

// MARK: Overview pieces

/// "7:00 PM", "Tomorrow 7:00 PM" or "Sat 7:00 PM".
func liveStartsAt(_ d: Date) -> String {
    let t = d.formatted(date: .omitted, time: .shortened)
    let cal = Calendar.current
    if cal.isDateInToday(d) { return t }
    if cal.isDateInTomorrow(d) { return "Tomorrow \(t)" }
    return "\(d.formatted(.dateTime.weekday(.abbreviated))) \(t)"
}

/// When a programme is on, said for where it is in time.
func liveTiming(_ p: LiveProgram, now: Date) -> String {
    if p.startDate > now { return "\(liveStartsAt(p.startDate)) – \(p.endDate.formatted(date: .omitted, time: .shortened))" }
    return "\(p.timeRange) · \(max(0, Int(p.endDate.timeIntervalSince(now) / 60))) min left"
}

/// A tile's tags: its start time when it's coming up, else LIVE and NEW; and the league.
struct TileBadges: View {
    let tile: LiveTile
    let now: Date

    var body: some View {
        HStack(spacing: 4) {
            if let p = tile.program {
                if p.startDate > now {
                    LiveBadge(text: liveStartsAt(p.startDate), color: .black.opacity(0.75))
                } else {
                    if p.isLive { LiveBadge(text: "LIVE", color: .wrenLive) }
                    if p.isNew { LiveBadge(text: "NEW", color: .white.opacity(0.22)) }
                }
            }
            if let l = tile.matchup?.league, !l.isEmpty { LiveBadge(text: l.uppercased(), color: .white.opacity(0.22)) }
        }
    }
}

/// A card on an overview shelf.
private struct TileCard: View {
    let tile: LiveTile
    let channel: LiveChannel
    let now: Date

    var body: some View {
        let p = tile.program
        let airing = p.map { $0.startDate <= now && now < $0.endDate } ?? false
        VStack(alignment: .leading, spacing: 2) {
            Color.clear.aspectRatio(16 / 9, contentMode: .fit)
                .overlay { LiveTileArt(tile: tile, channel: channel, big: false) }
                .overlay(alignment: .topLeading) { TileBadges(tile: tile, now: now).padding(8) }
                .overlay(alignment: .bottom) {
                    if airing, let p {
                        GeometryReader { g in
                            ZStack(alignment: .leading) {
                                Rectangle().fill(.white.opacity(0.2))
                                Rectangle().fill(Color.wrenEmber).frame(width: g.size.width * p.progress(at: now))
                            }
                        }
                        .frame(height: 3)
                    }
                }
                .clipShape(RoundedRectangle(cornerRadius: 10))
            Text(tile.matchup?.title(short: true) ?? p?.title ?? channel.name)
                .font(.subheadline.weight(.semibold)).lineLimit(1).padding(.top, 6)
            Text(airing ? "\(channel.name) · \(Int(p!.endDate.timeIntervalSince(now) / 60)) min left" : p != nil ? channel.name : channel.group ?? "")
                .font(.caption).foregroundStyle(Color.wrenMuted).lineLimit(1)
        }
        .contentShape(Rectangle())
    }
}

/// A tile's picture: the matchup, the programme's art over its channel's logo, or the logo alone.
struct LiveTileArt: View {
    @Environment(AppState.self) private var state
    let tile: LiveTile
    let channel: LiveChannel
    let big: Bool
    /// Its channel's logo in the corner.
    var bug = true

    var body: some View {
        let logo = state.api?.liveLogoURL(channel.logo)
        let art = state.api?.liveLogoURL(tile.art ?? tile.program?.icon)
        ZStack {
            if let m = tile.matchup {
                MatchupArt(matchup: m, mark: big ? 92 : 62)
            } else {
                LiveArt(program: nil, channel: channel, logo: logo)
                if let art {
                    AsyncImage(url: art) { phase in
                        if let image = phase.image { image.resizable().aspectRatio(contentMode: .fill) }
                    }
                }
            }
        }
        .clipped()
        .overlay(alignment: .bottomTrailing) {
            if bug, tile.matchup != nil || art != nil {
                // Which channel it's on, like a network's bug.
                ChannelLogo(url: logo, name: channel.name)
                    .frame(width: big ? 60 : 44, height: big ? 34 : 26)
                    .padding(3)
                    .background(.black.opacity(0.6), in: RoundedRectangle(cornerRadius: 6))
                    .padding(8)
            }
        }
    }
}

/// Two teams, each on its own colour.
struct MatchupArt: View {
    let matchup: LiveMatchup
    let mark: CGFloat
    /// Room kept clear under the logos, and to the left of them.
    var lift: CGFloat = 0
    var push: CGFloat = 0

    var body: some View {
        ZStack {
            Color(hex: matchup.home.color) ?? Color(red: 0.23, green: 0.21, blue: 0.26)
            GeometryReader { g in
                let split = push + (g.size.width - push) / 2, lean = min(g.size.height, g.size.width) * 0.16
                Path { p in
                    p.addLines([.zero, CGPoint(x: split + lean, y: 0), CGPoint(x: split - lean, y: g.size.height), CGPoint(x: 0, y: g.size.height)])
                }
                .fill(Color(hex: matchup.away.color) ?? Color(red: 0.17, green: 0.16, blue: 0.2))
            }
            Color.black.opacity(0.14)
            HStack(spacing: 0) {
                TeamMark(team: matchup.away, size: mark).frame(maxWidth: .infinity)
                TeamMark(team: matchup.home, size: mark).frame(maxWidth: .infinity)
            }
            .padding(.bottom, lift)
            .padding(.leading, push)
        }
    }
}

private struct TeamMark: View {
    let team: LiveTeam
    let size: CGFloat

    var body: some View {
        Group {
            if let logo = team.logo, let url = URL(string: logo) {
                AsyncImage(url: url) { phase in
                    if let image = phase.image { image.resizable().aspectRatio(contentMode: .fit) } else { initials }
                }
            } else {
                initials
            }
        }
        .frame(width: size, height: size)
        .shadow(color: .black.opacity(0.35), radius: size * 0.06, y: size * 0.03)
    }

    private var initials: some View {
        Text(String(team.name.split(separator: " ").prefix(2).compactMap(\.first)).uppercased())
            .font(.heading(size: size * 0.32)).foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(.white.opacity(0.16), in: Circle())
    }
}

/// A card's details and what can be done with it: watch, favorite the channel, follow the show.
private struct TileOptionsSheet: View {
    @Environment(AppState.self) private var state
    let tile: LiveTile
    let channel: LiveChannel
    let now: Date
    let preview: LivePreview
    let favorite: Bool
    let toggleFavorite: () -> Void
    let watch: () -> Void
    let seeSchedule: () -> Void

    var body: some View {
        let p = tile.program
        let upcoming = p.map { $0.startDate > now } ?? false
        ScrollView {
            VStack(alignment: .leading, spacing: 0) {
                Color.clear.aspectRatio(16 / 9, contentMode: .fit)
                    .overlay {
                        if upcoming { LiveTileArt(tile: tile, channel: channel, big: true) } else { LivePicture(channel: channel, program: p, preview: preview, tile: tile) }
                    }
                    .clipShape(RoundedRectangle(cornerRadius: 12))
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 7) {
                        TileBadges(tile: tile, now: now)
                        Text([channel.number, channel.name].compactMap { $0 }.joined(separator: " · ")).font(.footnote).foregroundStyle(Color.wrenMuted)
                    }
                    Text(tile.matchup?.title() ?? p?.title ?? channel.name).font(.heading(.title3))
                    if let p { Text(liveTiming(p, now: now)).font(.subheadline).foregroundStyle(Color.wrenMuted) }
                    if let d = p?.description, !d.isEmpty { Text(d).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.85)) }
                }
                .padding(.horizontal, 10).padding(.top, 16).padding(.bottom, 10)
                Button(action: watch) { Label(upcoming ? "Watch \(channel.name) now" : "Watch live", systemImage: "play.fill") }
                    .buttonStyle(PrimaryCapsuleStyle(wide: true)).padding(.vertical, 8)
                if let p, tile.matchup == nil {
                    let following = state.followsShow(p.title)
                    MenuRow(following ? "Stop following this" : "Follow this", detail: "Its airings, on any channel, gather on the overview",
                            symbol: following ? "checkmark" : "plus", keepsOpen: true) { state.toggleLiveShow(p.title) }
                }
                MenuRow(favorite ? "Remove channel from favorites" : "Add channel to favorites", symbol: favorite ? "star.fill" : "star", keepsOpen: true, action: toggleFavorite)
                MenuRow("Channel schedule", symbol: "calendar", keepsOpen: true, action: seeSchedule)
            }
            .padding(.horizontal, 16).padding(.top, 26).padding(.bottom, 20)
        }
        .scrollBounceBehavior(.basedOnSize)
        .foregroundStyle(Color.wrenCream)
        .presentationBackground(menuGround)
        .presentationDragIndicator(.visible)
    }
}

/// The programme's artwork, or the channel's logo large on a soft backdrop.
struct LiveArt: View {
    let program: LiveProgram?
    let channel: LiveChannel
    let logo: URL?

    var body: some View {
        ZStack {
            RadialGradient(colors: [Color(white: 0.2), Color(white: 0.06)], center: .topLeading, startRadius: 10, endRadius: 400)
            if let icon = program?.icon, let url = URL(string: icon) {
                AsyncImage(url: url) { phase in
                    if let image = phase.image { image.resizable().aspectRatio(contentMode: .fill) } else { logoView }
                }
            } else {
                logoView
            }
        }
        .clipped()
    }

    private var logoView: some View {
        GeometryReader { g in
            ChannelLogo(url: logo, name: channel.name)
                .frame(width: g.size.width * 0.36, height: g.size.height * 0.4)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

/// A small filled tag: LIVE, NEW, ON NOW.
struct LiveBadge: View {
    let text: String
    let color: Color

    var body: some View {
        Text(text)
            .font(.system(size: 9, weight: .heavy))
            .tracking(0.5)
            .foregroundStyle(.white)
            .padding(.horizontal, 5)
            .padding(.vertical, 1)
            .background(color, in: RoundedRectangle(cornerRadius: 3))
    }
}

/// A channel's logo, or its initials when it has none.
struct ChannelLogo: View {
    let url: URL?
    let name: String

    var body: some View {
        AsyncImage(url: url) { phase in
            if let image = phase.image {
                image.resizable().aspectRatio(contentMode: .fit)
            } else {
                Text(initials).font(.caption.bold()).foregroundStyle(Color.wrenMuted)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(.white.opacity(0.08), in: RoundedRectangle(cornerRadius: 6))
            }
        }
    }

    private var initials: String {
        String(name.split(separator: " ").prefix(2).compactMap(\.first)).uppercased()
    }
}
