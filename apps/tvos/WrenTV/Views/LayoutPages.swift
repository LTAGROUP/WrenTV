import SwiftUI

/// Pages already loaded, so going back to one from the menu shows it at once.
@MainActor
enum PageCache {
    private static var values: [String: Any] = [:]
    static func get<T>(_ key: String) -> T? { values[key] as? T }
    static func set(_ key: String, _ value: Any?) { values[key] = value }
    /// Someone else is watching now, and what they see is theirs.
    static func clear() { values = [:] }
}

/// Everything behind a page's rows, which the first tile of its Browse row opens.
@MainActor
struct Browse {
    let label: String
    let open: (Router) -> Void

    init(label: String, route: some Hashable) {
        self.label = label
        open = { $0.push(route) }
    }
}

/// A page made of the server's layout rows: Home, Movies, TV Shows or a
/// library. Servers from before layouts answer 404, and get `fallback`.
struct LayoutPageView<Fallback: View>: View {
    @Environment(AppState.self) private var state
    let scope: String
    var label: String?
    var browse: Browse?
    @ViewBuilder var fallback: () -> Fallback
    @State private var page: LayoutPage?
    @State private var error: String?
    @State private var unsupported = false
    /// Rows per request; the rest load as the page scrolls.
    private let pageRows = 6

    init(scope: String, label: String? = nil, browse: Browse? = nil, @ViewBuilder fallback: @escaping () -> Fallback) {
        self.scope = scope
        self.label = label
        self.browse = browse
        self.fallback = fallback
        _page = State(initialValue: PageCache.get("layout:\(scope)"))
    }

    var body: some View {
        ZStack {
            if unsupported { fallback() } else { content }
        }
        .task(id: "\(scope)|\(state.refreshTick)") { await load() }
    }

    private var content: some View {
        CinematicPage(fallback: first, label: label, slides: scope == "home" ? page.map(Self.slides) ?? [] : []) {
            if let p = page {
                // A page's genres sit beside the tile that opens everything.
                let genres = browse == nil ? nil : p.rows.first { $0.id.hasPrefix("category:genres:") }
                let shown = p.rows.filter { $0.id != genres?.id }
                let start = shown.first?.id == "continue" ? 1 : 0
                LayoutRows(rows: Array(shown.prefix(start)))
                if let browse {
                    CinematicRow(id: "browse") { BrowseRow(browse: browse, genres: genres?.hubs ?? [], posters: posters(p)) }
                }
                LayoutRows(rows: Array(shown.dropFirst(start)))
                if p.nextOffset != nil {
                    Loading(top: 30).padding(.bottom, 60).task(id: p.nextOffset) { await loadMore() }
                }
                if p.rows.isEmpty {
                    EmptyState(title: "Nothing here yet", message: state.isAdmin ? "Add a library in the server’s web console." : "Ask the server owner to share a library.")
                }
            } else if let error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
            } else {
                Loading()
            }
        }
    }

    /// Until a title has the remote, the hero shows the first.
    private var first: HeroEntry? {
        guard let p = page else { return nil }
        for r in p.rows where r.id != "continue" {
            if let t = r.titles?.first(where: { $0.backdropPath != nil }) { return t.heroEntry }
            if let i = r.items?.first(where: { $0.backdropPath != nil }) { return i.heroEntry }
        }
        return p.rows.first?.items?.first?.heroEntry
    }

    /// Home opens on what's being watched, then what's trending.
    private static func slides(_ p: LayoutPage) -> [HeroEntry] {
        var out: [HeroEntry] = []
        if let i = p.rows.first(where: { $0.id == "continue" })?.items?.first(where: { $0.backdropPath != nil }) { out.append(i.heroEntry) }
        let titled = p.rows.first { $0.id == "trending" } ?? p.rows.first { ($0.titles?.count ?? 0) > 2 }
        var picks = (titled?.titles ?? []).filter { $0.backdropPath != nil }.map(\.heroEntry)
        if picks.isEmpty {
            picks = p.rows.filter { $0.id != "continue" }.flatMap { $0.items ?? [] }.filter { $0.backdropPath != nil }.map(\.heroEntry)
        }
        for e in picks where out.count < 6 && !out.contains(where: { $0.title == e.title }) { out.append(e) }
        return out
    }

    /// A few posters from the page, for the tile that opens everything.
    private func posters(_ p: LayoutPage) -> [String] {
        var out: [String] = []
        for r in p.rows where r.id != "continue" {
            for path in (r.titles ?? []).compactMap(\.posterPath) + (r.items ?? []).compactMap(\.posterPath) where !out.contains(path) {
                out.append(path)
                if out.count == 5 { return out }
            }
        }
        return out
    }

    private func load() async {
        guard let api = state.api else { return }
        do {
            // A refresh keeps as many rows as were showing, so the page doesn't jump.
            let p = try await api.layout(scope, limit: max(pageRows, page?.rows.count ?? 0))
            page = p
            PageCache.set("layout:\(scope)", p)
            error = nil
        } catch let e as WrenTVError where e.status == 404 {
            unsupported = true
        } catch is CancellationError {
        } catch {
            if page == nil { self.error = error.localizedDescription }
        }
    }

    /// The next rows, once the last ones scroll into view.
    private func loadMore() async {
        guard let api = state.api, let next = page?.nextOffset else { return }
        guard let more = try? await api.layout(scope, offset: next, limit: pageRows), var cur = page, cur.nextOffset == next else { return }
        let have = Set(cur.rows.map(\.id))
        cur.rows += more.rows.filter { !have.contains($0.id) }
        cur.nextOffset = more.nextOffset
        page = cur
        PageCache.set("layout:\(scope)", cur)
    }
}

/// Everything, then each genre.
private struct BrowseRow: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    let browse: Browse
    let genres: [HubCard]
    let posters: [String]

    var body: some View {
        let h = Cinematic.hub.height
        Shelf(title: "Browse") {
            ArtCard(name: browse.label, width: 520, height: h, radius: 24, action: { browse.open(router) }) {
                ZStack {
                    Color.wrenRaisedHigh
                    HStack(alignment: .top, spacing: 12) {
                        ForEach(Array(posters.enumerated()), id: \.offset) { i, p in
                            RemoteImage(url: state.api?.imageURL(p)).frame(width: 116, height: 356).clipShape(RoundedRectangle(cornerRadius: 12)).padding(.top, i % 2 == 1 ? 44 : 0)
                        }
                    }
                    .fixedSize().rotationEffect(.degrees(-8))
                    LinearGradient(colors: [.wrenBackground.opacity(0.25), .wrenBackground.opacity(0.9)], startPoint: .top, endPoint: .bottom)
                }
                .frame(width: 520, height: h)
                .overlay(alignment: .bottom) {
                    HStack {
                        Text(browse.label).font(.heading(size: 34)).lineLimit(1)
                        Spacer()
                        Image(systemName: "chevron.right").font(.ui(28, .semibold))
                    }
                    .foregroundStyle(Color.wrenCream).padding(.horizontal, 28).padding(.bottom, 22)
                }
            }
            ForEach(genres.uniqued()) { HubTile(hub: $0) }
        }
    }
}

/// The server's rows, each drawn the way its kind asks.
struct LayoutRows: View {
    let rows: [LayoutRow]
    var body: some View { ForEach(rows) { row in CinematicRow(id: row.id) { LayoutShelf(row: row) } } }
}

private struct LayoutShelf: View {
    @Environment(Router.self) private var router
    let row: LayoutRow

    var body: some View {
        Shelf(title: row.title, subtitle: row.subtitle) {
            switch row.kind {
            case "landscape":
                ForEach((row.items ?? []).uniqued()) { LandscapeCard(item: $0, width: Cinematic.landscape, continuing: row.id == "continue") }
            case "hubs":
                ForEach((row.hubs ?? []).uniqued()) { HubTile(hub: $0, logos: row.style == "logos") }
            case "titles":
                ForEach(Array((row.titles ?? []).uniqued().enumerated()), id: \.element.id) { i, t in
                    TitleCard(title: t, rank: row.ranked == true && i < 10 ? i + 1 : nil, width: Cinematic.poster)
                }
            default:
                ForEach((row.items ?? []).uniqued()) { PosterCard(item: $0, width: Cinematic.poster, onWatchlist: row.id == "watchlist") }
                ForEach((row.missing ?? []).uniqued()) { TitleCard(title: $0, width: Cinematic.poster) }
            }
            // A collection's or hub's row leads to the rest of it.
            if let c = row.collection {
                MoreCard(label: row.more == true ? "View all" : "Open collection", width: Cinematic.poster) { router.push(c) }
            } else if let hub = row.hubId {
                MoreCard(label: "Open \(row.title)", width: Cinematic.poster) { router.push(HubRoute(id: hub, name: row.title)) }
            }
        }
    }
}

/// A hub's tile: its artwork with the name over it, or a service in its own colour.
struct HubTile: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    let hub: HubCard
    var logos = false

    var body: some View {
        let s = Cinematic.hub
        ArtCard(name: hub.name, width: s.width, height: s.height, radius: 24, entry: { hub.heroEntry }, action: { router.push(HubRoute(id: hub.id, name: hub.name)) }) {
            if logos, let logo = hub.logoPath {
                ServiceFace(name: hub.name, color: hub.color, logo: state.api?.imageURL(logo, size: "w500"), height: s.height)
            } else {
                RemoteImage(url: state.api?.imageURL(hub.backdropPath, size: "w500"))
                    .overlay { LinearGradient(colors: [.wrenBackground.opacity(0.1), .wrenBackground.opacity(0.82)], startPoint: .top, endPoint: .bottom) }
                    .overlay(alignment: .bottomLeading) {
                        Text(hub.name).font(.heading(size: 34)).foregroundStyle(Color.wrenCream).lineLimit(2).padding(.horizontal, 28).padding(.vertical, 20)
                    }
            }
        }
    }
}

/// A hub: a genre, a streaming service or an admin's own, as shelves.
struct HubView: View {
    @Environment(AppState.self) private var state
    let route: HubRoute
    @State private var page: HubPage?
    @State private var error: String?

    var body: some View {
        let hub = page?.hub ?? HubCard(id: route.id, name: route.name, kind: "custom")
        CinematicPage(fallback: hub.heroEntry, label: hub.kindLabel, owner: hub.name) {
            if let p = page {
                LayoutRows(rows: p.rows)
                if p.rows.isEmpty { EmptyState(title: "Nothing here yet", message: "None of this hub’s shelves found any titles.") }
            } else if let error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
            } else {
                Loading()
            }
        }
        .task(id: "\(route.id)|\(state.refreshTick)") {
            do {
                page = try await state.api?.hub(route.id)
                error = nil
            } catch is CancellationError {
            } catch {
                if page == nil { self.error = error.localizedDescription }
            }
        }
    }
}

// MARK: Collections

/// A collection's artwork with its name below. With the remote on it, its
/// first posters rise into the picture.
struct CollectionTile: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    let collection: WrenCollection
    var width: CGFloat = Cinematic.landscape
    var opened: (() -> Void)?
    @State private var focused = false

    var body: some View {
        let c = collection, h = width * 9 / 16
        let posters = Array((c.posters ?? []).prefix(3))
        VStack(alignment: .leading, spacing: 18) {
            ArtCard(name: c.name, width: width, height: h, radius: 24, entry: { c.heroEntry(count: count) }, onFocus: { focused = $0 }, action: { opened?(); router.push(c) }) {
                ZStack {
                    RemoteImage(url: state.api?.imageURL(c.backdropPath ?? c.posterPath, size: "w780"))
                    Color.wrenBackground.opacity(focused && !posters.isEmpty ? 0.62 : 0).animation(.easeOut(duration: 0.3), value: focused)
                    HStack(spacing: 24) {
                        ForEach(Array(posters.enumerated()), id: \.offset) { i, p in
                            RemoteImage(url: state.api?.imageURL(p, size: "w342")).frame(width: h * 0.52, height: h * 0.78).clipShape(RoundedRectangle(cornerRadius: 12))
                                .opacity(focused ? 1 : 0).offset(y: focused ? 0 : h * 0.7)
                                .animation(.wren(0.34).delay(focused ? 0.03 * Double(i) : 0), value: focused)
                        }
                    }
                }
                .frame(width: width, height: h)
                .overlay(alignment: .topLeading) { if c.active == false { CardTag(text: "Out of season", quiet: true) } }
            }
            Caption(title: c.name.hasSuffix(" Collection") ? String(c.name.dropLast(11)) : c.name, detail: count, focused: focused, width: width)
        }
        .frame(width: width)
    }

    private var count: String? { collection.itemCount.map { "\($0) title\($0 == 1 ? "" : "s")" } }
}

private let collectionSorts: [(String, String)] = [
    ("", "Collection order"), ("title", "Title"), ("year", "Year (newest)"), ("year_asc", "Year (oldest)"),
    ("rating", "Rating"), ("added", "Recently added"),
]

/// A collection's titles in its order, loaded a page at a time as it's browsed.
struct CollectionView: View {
    @Environment(AppState.self) private var state
    let collection: WrenCollection
    @State private var sort = ""
    @State private var opening = false

    var body: some View {
        let pager = CollectionPager.of(collection.id, sort: sort)
        let c = pager.collection ?? collection
        let playable = pager.entries.filter { $0.comingSoon != true && ($0.item != nil || state.canStream) }
        CinematicPage(fallback: entry(c, pager), label: c.group == "Franchises" ? "Franchise" : "Collection", owner: c.name) {
            if let first = playable.first {
                PlayButton(word: "Play first", opening: opening) { start(first) }
                if playable.count > 1 { RoundButton(symbol: "shuffle", name: "Shuffle") { start(playable.randomElement() ?? first) } }
            }
            PickChip(options: collectionSorts, selection: $sort, symbol: "arrow.up.arrow.down")
        } rows: {
            if !pager.entries.isEmpty {
                PosterLines(id: "titles:\(sort)", title: "Titles", subtitle: pager.total > 0 ? "\(pager.total)" : nil, entries: pager.entries.map(Keyed.init),
                            appeared: { n in if let api = state.api { pager.appeared(n + Cinematic.columns, api) } }) { TitleCard(title: $0.title, width: Cinematic.poster) }
                if pager.error != nil, let api = state.api {
                    PillButton("Couldn’t load more. Try again", symbol: "arrow.clockwise") { pager.retry(api) }.padding(.horizontal, TV.gutter).padding(.vertical, 20)
                }
            } else if let error = pager.error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
            } else if pager.done {
                EmptyState(title: "Nothing in this collection yet")
            } else {
                Loading()
            }
        }
        .task(id: "\(collection.id)|\(sort)|\(state.refreshTick)") {
            if let api = state.api { await CollectionPager.of(collection.id, sort: sort).start(api, refresh: state.refreshTick) }
        }
    }

    /// A title by its place in the collection, which can hold one twice.
    private struct Keyed: Identifiable {
        let title: TitleView
        var id: String { title.entryKey }
    }

    private func entry(_ c: WrenCollection, _ pager: CollectionPager) -> HeroEntry {
        var e = c.heroEntry(count: pager.countLabel.isEmpty ? nil : pager.countLabel)
        if !c.visibleFrom.isEmpty { e.meta = [e.meta, "Visible \(c.visibleFrom) – \(c.visibleUntil)"].filter { !$0.isEmpty }.joined(separator: " · ") }
        if state.isAdmin, let x = c.syncError, !x.isEmpty { e.overview = x }
        return e
    }

    private func start(_ t: TitleView) {
        guard !opening else { return }
        opening = true
        Task {
            await state.play(title: t)
            opening = false
        }
    }
}

// MARK: Watchlist

/// Movies and shows saved for later, newest added first: the banner over
/// them, then a row of each. Watched ones are hidden unless asked for.
struct WatchlistView: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    @State private var items: [Item]? = PageCache.get("watchlist")
    @State private var error: String?
    /// Saved to the account; what this TV last knew shows until the server answers.
    @AppStorage("watchlistHideWatched") private var hideWatched = true

    var body: some View {
        let shown = (items ?? []).filter { !hideWatched || !$0.isWatched }
        let movies = shown.filter { $0.kind == "movie" }, shows = shown.filter { $0.kind != "movie" }
        CinematicPage(fallback: (movies.first ?? shows.first)?.heroEntry ?? HeroEntry(id: "watchlist", title: "Watchlist", meta: "", overview: "Movies and shows you saved for later."),
                      label: "Watchlist") {
            if (items ?? []).contains(where: \.isWatched) {
                Chip("Hide watched", on: hideWatched) {
                    hideWatched.toggle()
                    let on = hideWatched
                    Task { try? await state.api?.setHideWatched(on) }
                }
            }
        } rows: {
            if let items {
                row("Movies", movies, to: WatchlistRoute(shows: false))
                row("TV Shows", shows, to: WatchlistRoute(shows: true))
                if items.isEmpty {
                    EmptyState(title: "Your watchlist is empty", message: "Add movies and shows from their pages to find them here.", symbol: "bookmark")
                } else if shown.isEmpty {
                    EmptyState(title: "You’ve watched everything", message: "Turn off Hide watched to see it all.", symbol: "bookmark")
                }
            } else if let error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
            } else {
                Loading()
            }
        }
        .task(id: state.refreshTick) {
            do {
                let list = try await state.api?.watchlist()
                items = list
                PageCache.set("watchlist", list)
            } catch is CancellationError {
            } catch {
                self.error = error.localizedDescription
            }
        }
        .task(id: state.user?.id) { if let hide = try? await state.api?.prefs().hideWatched { hideWatched = hide } }
    }

    @ViewBuilder private func row(_ title: String, _ list: [Item], to grid: WatchlistRoute) -> some View {
        if !list.isEmpty {
            CinematicRow(id: title) {
                Shelf(title: title, subtitle: list.count.formatted()) {
                    // A row is for what was added last. The rest of a long list is in its grid.
                    if WatchlistChoices.leadsToGrid(list.count) {
                        MoreCard(label: "All \(title)", sub: list.count.formatted(), posters: WatchlistChoices.cardPosters(list), width: Cinematic.poster) { router.push(grid) }
                    }
                    ForEach(list.prefix(WatchlistChoices.rowLimit)) { PosterCard(item: $0, width: Cinematic.poster, onWatchlist: true) }
                }
            }
        }
    }
}

// MARK: Person

/// An actor or crew member: photo and biography over a soft colour from their
/// photo, then rows of what they're in with the role under each title.
struct PersonView: View {
    @Environment(AppState.self) private var state
    let route: PersonRoute
    @State private var person: Person?
    @State private var error: String?
    @State private var reading = false

    var body: some View {
        let name = person?.name ?? route.name
        CinematicPage(fallback: HeroEntry(id: "person:\(route.id)", title: name,
                                          // Not their best-known title's art: that reads as if its poster had focus.
                                          backdrop: nil, meta: (person?.facts ?? []).filter { !$0.hasPrefix("Known for") }.joined(separator: " · "), wash: person?.profilePath),
                      label: person?.knownFor ?? "Person", owner: name) {
            if let p = person {
                CinematicRow(id: "about") { about(p) }
                ForEach(p.rows, id: \.title) { r in
                    CinematicRow(id: "row:\(r.title)") {
                        Shelf(title: r.title, subtitle: "\(r.credits.count)") { ForEach(r.credits.uniqued()) { TitleCard(title: $0, width: Cinematic.poster) } }
                    }
                }
                if p.rows.isEmpty { EmptyState(title: "No movies or shows listed", symbol: "film") }
            } else if let error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
            } else {
                Loading()
            }
        }
        .fullScreenCover(isPresented: $reading) { if let p = person { BioReader(person: p) } }
        .task(id: route.id) {
            do {
                person = try await state.api?.person(route.id)
            } catch is CancellationError {
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    @ViewBuilder private func about(_ p: Person) -> some View {
        HStack(alignment: .top, spacing: 56) {
            PersonPhoto(person: p)
            if let bio = p.biography, !bio.isEmpty { BioCard(text: bio) { reading = true } }
        }
        .padding(.horizontal, TV.gutter).padding(.vertical, 24)
        .focusSection()
    }
}

private struct BioCard: View {
    @Environment(Ambient.self) private var ambient
    @Environment(\.cinematicRow) private var row
    let text: String
    let action: () -> Void

    var body: some View {
        // Back up here, the page is theirs again.
        Press(grow: 1.02, name: "Biography. \(text)", onFocus: { if $0 { ambient.entry = nil; ambient.focus(nil, row: row) } }, action: action) { on in
            VStack(alignment: .leading, spacing: 12) {
                Text("Biography").font(.heading(size: 32))
                Text(text).font(.ui(29)).lineLimit(5).multilineTextAlignment(.leading).foregroundStyle(Color.wrenCream.opacity(0.9))
                Text("Read more").font(.ui(28, .medium)).foregroundStyle(Color.wrenEmberText).padding(.top, 4)
            }
            .foregroundStyle(Color.wrenCream).padding(36).frame(maxWidth: 1360, alignment: .leading)
            .background(Color.wrenCream.opacity(on ? 0.16 : 0.05), in: RoundedRectangle(cornerRadius: 24, style: .continuous))
        }
    }
}

/// The photo, or the person's initials when there isn't one.
private struct PersonPhoto: View {
    @Environment(AppState.self) private var state
    let person: Person

    var body: some View {
        ZStack {
            Color.wrenCream.opacity(0.06)
            if person.profilePath != nil { RemoteImage(url: state.api?.imageURL(person.profilePath, size: "w500")) }
            else { Text(person.name.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined()).font(.heading(size: 56)).foregroundStyle(Color.wrenMuted) }
        }
        .frame(width: 260, height: 390).clipShape(RoundedRectangle(cornerRadius: 24, style: .continuous))
    }
}

/// A biography read with the remote: each part has it in turn, so moving down
/// reads on through the text.
private struct BioReader: View {
    @Environment(\.dismiss) private var dismiss
    let person: Person
    @FocusState private var focused: Int?

    var body: some View {
        ScrollView {
            HStack(alignment: .top, spacing: 56) {
                PersonPhoto(person: person)
                VStack(alignment: .leading, spacing: 8) {
                    Text(person.name).font(.heading(size: 68))
                    Text(person.facts.joined(separator: " · ")).font(.ui(30)).foregroundStyle(Color.wrenMuted).padding(.bottom, 24)
                    ForEach(Array(bioChunks(person.biography ?? "").enumerated()), id: \.offset) { i, chunk in
                        Text(chunk).font(.ui(33)).lineSpacing(12)
                            .foregroundStyle(Color.wrenCream.opacity(focused == i ? 1 : 0.7))
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(.horizontal, 28).padding(.vertical, 18)
                            .background(.white.opacity(focused == i ? 0.05 : 0), in: RoundedRectangle(cornerRadius: 20))
                            .focusable().focused($focused, equals: i)
                            .onTapGesture { dismiss() }
                    }
                }
                .frame(width: 1360, alignment: .leading)
            }
            .padding(.horizontal, TV.gutter).padding(.vertical, 90)
        }
        .scrollIndicators(.hidden)
        .frame(width: 1920, height: 1080)
        .background { LinearGradient(colors: [.wrenRaised, .wrenBackground], startPoint: .top, endPoint: .bottom).ignoresSafeArea() }
        .ignoresSafeArea()
        .onAppear { focused = 0 }
    }
}

/// The text's paragraphs, with any too long for a screen split between sentences.
func bioChunks(_ text: String, limit: Int = 480) -> [String] {
    text.components(separatedBy: "\n").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }.flatMap { para -> [String] in
        guard para.count > limit else { return [para] }
        var out: [String] = []
        var cur = ""
        para.enumerateSubstrings(in: para.startIndex..., options: .bySentences) { sentence, _, _, _ in
            guard let sentence else { return }
            if !cur.isEmpty && cur.count + sentence.count > limit { out.append(cur.trimmingCharacters(in: .whitespaces)); cur = "" }
            cur += sentence
        }
        if !cur.isEmpty { out.append(cur.trimmingCharacters(in: .whitespaces)) }
        return out
    }
}

// MARK: Studio

/// A studio's logo on a light tile, or its name where there's no logo.
struct StudioLogo: View {
    @Environment(AppState.self) private var state
    let studio: Studio
    var width: CGFloat

    var body: some View {
        ZStack {
            Color(white: 0.95)
            if let url = state.api?.imageURL(studio.logoPath, size: "w300") {
                AsyncImage(url: url) { $0.resizable().scaledToFit() } placeholder: { Color.clear }.padding(.horizontal, width * 0.14).padding(.vertical, width * 0.09)
            } else {
                Text(studio.name).font(.ui(28, .semibold)).foregroundStyle(.black).multilineTextAlignment(.center).padding(14)
            }
        }
        .frame(width: width, height: width / 2)
    }
}

/// A studio's movies and shows over their artwork. Each shelf loads more as it nears its end.
struct StudioView: View {
    @Environment(AppState.self) private var state
    let route: StudioRoute
    @State private var company: Company?
    @State private var shelves: [StudioShelf] = []
    @State private var error: String?

    var body: some View {
        let c = company, name = c?.name ?? route.name
        let facts = [c?.headquarters, c?.originCountry].compactMap { $0 }.filter { !$0.isEmpty }
        CinematicPage(fallback: HeroEntry(id: "studio:\(route.id)", title: name, backdrop: c?.backdropPath, meta: facts.joined(separator: " · "), overview: c?.description,
                                          studio: c.flatMap { c in c.logoPath.map { Studio(id: c.id, name: c.name, logoPath: $0) } }),
                      label: "Studio", owner: name) {
            if c != nil {
                ForEach(shelves) { s in
                    CinematicRow(id: "row:\(s.id)") {
                        Shelf(title: s.row.title) { ForEach(s.items) { t in TitleCard(title: t, width: Cinematic.poster).onAppear { s.appeared(t, api: state.api) } } }
                    }
                }
                if shelves.isEmpty { EmptyState(title: "No movies or shows listed", symbol: "film") }
            } else if let error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
            } else {
                Loading()
            }
        }
        .task(id: route.id) {
            guard company == nil else { return }
            do {
                guard let c = try await state.api?.company(route.id) else { return }
                shelves = c.rows.map { StudioShelf(row: $0, studio: c.id) }
                company = c
            } catch is CancellationError {
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
