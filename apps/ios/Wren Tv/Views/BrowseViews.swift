import SwiftUI

/// The home page: a discovery page of everything on TMDB when the server
/// streams, otherwise what's in the libraries.
struct HomeView: View {
    @Environment(AppState.self) private var state

    var body: some View {
        if state.canStream { DiscoverHomeView() } else { LibraryHomeView() }
    }
}

struct LibraryHomeView: View {
    @Environment(AppState.self) private var state
    @State private var home: HomeResponse?
    @State private var error: String?
    @State private var trending: TrendingResponse?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 30) {
                if let home {
                    let picks = featured(home)
                    if !picks.isEmpty { RotatingHero(slides: picks.map(\.heroEntry), label: "In your library") } else { Color.clear.frame(height: 70) }
                    if !home.continueWatching.isEmpty {
                        Shelf(title: "Continue Watching") {
                            ForEach(home.continueWatching) { item in
                                Button { state.play(item) } label: { LandscapeCard(item: item) }
                                    .buttonStyle(PlainPress())
                                    .contextMenu { ItemContextMenu(item: item, continuing: true) }
                            }
                        }
                    }
                    WatchlistShelf(items: home.watchlist)
                    if let t = trending {
                        if t.enabled && !t.items.isEmpty {
                            Shelf(title: "Trending This Week", subtitle: "\(t.items.filter { $0.item != nil }.count) in your library") {
                                ForEach(Array(t.items.enumerated()), id: \.element.id) { i, v in TitleCard(title: v, rank: i + 1) }
                            }
                        }
                    } else {
                        SkeletonShelf(title: "Trending This Week")
                    }
                    ForEach(home.collections ?? [], id: \.collection.id) { row in
                        CollectionShelfView(row: row)
                    }
                    ForEach(home.recentlyAdded, id: \.library.id) { shelf in
                        Shelf(title: "Recently Added in \(shelf.library.name)") {
                            ForEach(shelf.items) { item in
                                NavigationLink(value: item) { PosterCard(item: item) }
                                    .buttonStyle(.plain)
                                    .contextMenu { ItemContextMenu(item: item) }
                            }
                        }
                    }
                    if let top = home.topRated, top.count >= 4 {
                        itemShelf("Top Rated in Your Library", top)
                    }
                    ForEach(home.genres ?? [], id: \.genre) { row in
                        itemShelf(row.genre, row.items)
                    }
                    if home.continueWatching.isEmpty && home.recentlyAdded.isEmpty && (home.watchlist ?? []).isEmpty {
                        ContentUnavailableView("Nothing here yet", systemImage: "film.stack",
                                               description: Text(state.isAdmin ? "Add a library in the server’s web console." : "Ask the server owner to share a library."))
                            .padding(.top, 120)
                    }
                } else if let error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
                        .padding(.top, 120)
                } else {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.top, 200)
                }
            }
            .padding(.bottom, 24)
        }
        .ignoresSafeArea(edges: .top)
        .artworkPage()
        .navigationTitle("Home")
        .toolbar(.hidden, for: .navigationBar)
        .toolbarBackground(.hidden, for: .navigationBar)
        .homeSearchBar()
        .task(id: state.refreshTick) { await load() }
        .task { trending = (try? await state.api?.trending()) ?? TrendingResponse(enabled: false, items: []) }
    }

    private func itemShelf(_ title: String, _ items: [Item]) -> some View {
        Shelf(title: title) {
            ForEach(items) { item in
                NavigationLink(value: item) { PosterCard(item: item) }
                    .buttonStyle(.plain)
                    .contextMenu { ItemContextMenu(item: item) }
            }
        }
    }

    /// A handful of well-rated and new titles with artwork, a different
    /// set each hour.
    private func featured(_ home: HomeResponse) -> [Item] {
        var seen = Set<String>()
        let pool = ((home.topRated ?? []) + home.recentlyAdded.flatMap(\.items))
            .filter { $0.backdropPath != nil && seen.insert($0.id).inserted }
        guard !pool.isEmpty else { return [] }
        let start = Int(Date().timeIntervalSince1970 / 3600) % pool.count
        return (0..<min(6, pool.count)).map { pool[(start + $0 * 3) % pool.count] }
            .reduce(into: [Item]()) { out, it in if !out.contains(it) { out.append(it) } }
    }

    private func load() async {
        do { home = try await state.api?.home() } catch { self.error = error.localizedDescription }
    }

}

/// What pressing and holding a title offers.
struct ItemContextMenu: View {
    @Environment(AppState.self) private var state
    let item: Item
    /// Opened from the watchlist, so the menu can take it off.
    var onWatchlist = false
    /// Opened from Continue Watching, so the menu can take it off there.
    var continuing = false
    /// On its show's page, which needs no link to itself.
    var onOwnShow = false

    var body: some View {
        if item.isPlayable {
            Section {
                Button(resume.map { "Resume from \(formatClock($0))" } ?? "Play", systemImage: "play.fill") { state.play(item) }
                if resume != nil { Button("Start over", systemImage: "arrow.counterclockwise") { state.play(item, fromStart: true) } }
                if onOwnShow {
                    EmptyView()
                } else if item.kind == "episode", let show = item.showId {
                    NavigationLink(value: ItemIDRoute(id: show)) { Label("Go to show", systemImage: "info.circle") }
                } else {
                    NavigationLink(value: item) { Label("Open details", systemImage: "info.circle") }
                }
            }
        }
        Section {
            if !item.isWatched { Button("Mark as watched", systemImage: "checkmark.circle") { set(true) } }
            // Part way through counts too: unwatching clears where it left off.
            if item.isWatched || (item.progress?.position ?? 0) > 0 { Button("Mark as unwatched", systemImage: "circle") { set(false) } }
            if item.kind == "movie" || item.kind == "show" {
                Button(onWatchlist ? "Remove from watchlist" : "Add to watchlist", systemImage: onWatchlist ? "bookmark.slash" : "bookmark") { watchlist(!onWatchlist) }
                if state.isAdmin { Button("Add to collection…", systemImage: "plus") { state.collecting = item } }
            }
            if item.isPlayable, state.limits?.canDownload == true {
                if let x = state.downloads.item(item.id) {
                    Button("Remove download", systemImage: "trash") { state.downloads.remove(x.id) }
                } else {
                    Button("Download", systemImage: "arrow.down.circle") { state.download(item) }
                }
            }
        }
        Section {
            if state.canStream, item.kind != "season" {
                Button(item.kind == "show" ? "Look for new episodes and versions" : "Look for new versions", systemImage: "arrow.clockwise") { state.findVersions(item) }
            }
            if continuing {
                Button("Remove from Continue Watching", systemImage: "trash", role: .destructive) { state.stopContinuing(item) }
            }
        }
    }

    private var resume: Double? { item.inProgress ? item.progress?.position : nil }

    private func watchlist(_ on: Bool) {
        Task {
            do {
                try await state.api?.setWatchlist(item.id, on)
                state.say(on ? "Added to your watchlist" : "Removed from your watchlist")
                state.refreshTick += 1
            } catch { state.say(error.localizedDescription) }
        }
    }

    private func set(_ w: Bool) {
        Task {
            do {
                try await state.api?.setWatched(item.id, w)
                state.say(w ? "Marked as watched" : "Marked as unwatched")
                state.refreshTick += 1
            } catch { state.say(error.localizedDescription) }
        }
    }
}

/// The same for a title the server doesn't have yet, which streaming adds.
struct TitleContextMenu: View {
    @Environment(AppState.self) private var state
    let title: TitleView

    var body: some View {
        NavigationLink(value: StreamTitleRoute(tmdbId: title.tmdbId, mediaType: title.mediaType, title: title.title)) { Label("Open details", systemImage: "info.circle") }
        Button("Add to watchlist", systemImage: "bookmark") {
            Task {
                do {
                    guard let api = state.api else { return }
                    let item = try await api.addStreamTitle(tmdbId: title.tmdbId, mediaType: title.mediaType)
                    try await api.setWatchlist(item.id, true)
                    state.say("Added to your watchlist")
                    state.refreshTick += 1
                } catch { state.say("Couldn’t add it: \(error.localizedDescription)") }
            }
        }
    }
}

struct LibraryView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let library: Library
    @AppStorage("librarySort") private var sort = "title"
    @State private var tab = "titles"
    @State private var genre: String?
    @State private var unwatched = false
    @State private var genres: [GenreCount] = []
    @State private var items: [Item] = []
    @State private var loaded = false
    @State private var filter = ""

    private var shown: [Item] {
        filter.isEmpty ? items : items.filter { $0.title.localizedCaseInsensitiveContains(filter) }
    }

    var body: some View {
        Group {
            switch tab {
            case "collections": CollectionsView(libraryId: library.id, embedded: true)
            case "genres": GenresView(libraryId: library.id, embedded: true)
            default: titles
            }
        }
        .navigationTitle(library.name)
        .navigationSubtitleIfAvailable(!m.compact && tab == "titles" && loaded ? "\(items.count) \(library.type == "shows" ? "shows" : "movies")" : "")
        .toolbar {
            ToolbarItem(placement: .principal) {
                Picker("View", selection: $tab) {
                    Text(library.type == "shows" ? "Shows" : "Movies").tag("titles")
                    Text("Collections").tag("collections")
                    Text("Genres").tag("genres")
                }
                .pickerStyle(.segmented)
                .fixedSize()
            }
        }
        .task(id: library.id) {
            genres = (try? await state.api?.genres(library: library.id)) ?? []
        }
    }

    private var titles: some View {
        ScrollViewReader { proxy in
        ScrollView {
            FindField(m.compact && loaded ? "Find in \(items.count) \(library.type == "shows" ? "shows" : "movies")" : "Find in \(library.name)", text: $filter)
                .frame(maxWidth: m.compact ? .infinity : 420).frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, m.gutter).padding(.top, 8)
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ChipMenu(symbol: "tag", options: [(String?.none, "All genres")] + genres.map { (Optional($0.genre), "\($0.genre) (\($0.count))") }, selection: $genre)
                    ChipMenu(symbol: "arrow.up.arrow.down", options: SortMenu.options, selection: $sort)
                    Chip("Hide watched", selected: unwatched) { unwatched.toggle() }
                }
                .padding(.horizontal, m.gutter)
            }
            .padding(.top, 8)
            LazyVGrid(columns: m.columns, alignment: .leading, spacing: m.rowSpacing) {
                ForEach(shown) { item in
                    NavigationLink(value: item) { PosterCard(item: item, fill: true) }
                        .buttonStyle(.plain)
                        .contextMenu { ItemContextMenu(item: item) }
                        .id(item.id)
                }
            }
            .padding(m.gutter)
            .padding(.trailing, sort == "title" ? 14 : 0)
            if loaded && !items.isEmpty && shown.isEmpty {
                ContentUnavailableView.search(text: filter)
            }
            if loaded && items.isEmpty {
                if genre != nil || unwatched {
                    ContentUnavailableView("Nothing matches", systemImage: "line.3.horizontal.decrease.circle",
                                           description: Text("Try a different genre or show watched titles too."))
                } else {
                    ContentUnavailableView("Empty library", systemImage: library.symbol, description: Text("New files appear here automatically."))
                }
            }
        }
        .overlay(alignment: .trailing) {
            if sort == "title" && shown.count > 30 {
                LetterBar(items: shown) { id in
                    withAnimation(.easeInOut(duration: 0.25)) { proxy.scrollTo(id, anchor: .top) }
                }
                .padding(.trailing, 6)
            }
        }
        }
        .scrollDismissesKeyboard(.immediately)
        .task(id: "\(library.id)|\(sort)|\(genre ?? "")|\(unwatched)|\(state.refreshTick)") {
            if let page = try? await state.api?.items(library: library.id, sort: sort, genre: genre, unwatched: unwatched) {
                items = page.items
            }
            loaded = true
        }
    }
}

/// A–Z down the edge of a title-sorted grid; a letter jumps to its first title.
private struct LetterBar: View {
    let items: [Item]
    let jump: (String) -> Void
    @State private var hover: String?

    private static let letters = ["#"] + "ABCDEFGHIJKLMNOPQRSTUVWXYZ".map(String.init)

    /// The first item for each letter, keyed the way titles sort ("The Bear" under B).
    private var firsts: [String: String] {
        var out: [String: String] = [:]
        for it in items {
            let key = Self.key(it.title)
            if out[key] == nil { out[key] = it.id }
        }
        return out
    }

    static func key(_ title: String) -> String {
        var t = title.uppercased()
        for a in ["THE ", "A ", "AN "] where t.hasPrefix(a) { t.removeFirst(a.count); break }
        guard let c = t.first, c.isLetter, c.isASCII else { return "#" }
        return String(c)
    }

    var body: some View {
        let f = firsts
        VStack(spacing: 1) {
            ForEach(Self.letters, id: \.self) { l in
                Button { if let id = f[l] { jump(id) } } label: {
                    Text(l)
                        .font(.system(size: 10, weight: .semibold))
                        .frame(width: 18, height: 15)
                        .foregroundStyle(f[l] == nil ? Color.secondary.opacity(0.35) : (hover == l ? Color.white : Color.secondary))
                        .background(hover == l && f[l] != nil ? Color.white.opacity(0.15) : .clear, in: RoundedRectangle(cornerRadius: 4))
                }
                .buttonStyle(.plain)
                .disabled(f[l] == nil)
                .onHover { hover = $0 ? l : (hover == l ? nil : hover) }
            }
        }
        .padding(.vertical, 6)
        .background(.ultraThinMaterial.opacity(0.6), in: Capsule())
    }
}

/// A collection as a Home row.
struct CollectionShelfView: View {
    let row: CollectionShelf

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Shelf(title: row.collection.name, subtitle: row.collection.description.isEmpty ? nil : row.collection.description) {
                ForEach(row.items) { item in
                    NavigationLink(value: item) { PosterCard(item: item) }
                        .buttonStyle(.plain)
                        .contextMenu { ItemContextMenu(item: item) }
                }
                ForEach(row.missing ?? []) { TitleCard(title: $0) }
                NavigationLink(value: row.collection) {
                    VStack(spacing: 8) {
                        Image(systemName: "chevron.right.circle").font(.largeTitle)
                        Text("See All").font(.callout)
                    }
                    .foregroundStyle(.secondary)
                    .frame(width: 120, height: 225)
                    .background(.white.opacity(0.04), in: RoundedRectangle(cornerRadius: 8))
                    .hoverLift()
                }
                .buttonStyle(.plain)
            }
        }
    }
}

/// Results for the search bar at the top of a page: library matches first,
/// then everything else TMDB knows.
struct SearchView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let query: String
    @State private var results: [Item] = []
    /// Titles from TMDB the server doesn't have (playable when streaming is on).
    @State private var more: [TitleView] = []
    /// Collections whose names match, a franchise's among them.
    @State private var collections: [WrenCollection] = []
    @State private var searched = ""

    private var titles: [Item] { results.filter { $0.kind != "episode" } }
    private var episodes: [Item] { results.filter { $0.kind == "episode" } }

    /// One line that scrolls sideways, to the edges of the screen.
    private func row<Cards: View>(_ title: String, @ViewBuilder cards: () -> Cards) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(title).font(.heading(.title3))
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(alignment: .top, spacing: m.cardSpacing) { cards() }
                    .padding(.horizontal, m.gutter)
            }
            .padding(.horizontal, -m.gutter)
        }
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 18) {
                if !collections.isEmpty {
                    row("Collections") {
                        ForEach(collections) { c in
                            NavigationLink(value: c) { CollectionTile(collection: c).frame(width: m.compact ? 200 : 250) }.buttonStyle(PlainPress())
                        }
                    }
                }
                if !titles.isEmpty || (state.canStream && !more.isEmpty) {
                    // When streaming everything plays, so it's one list.
                    Text(state.canStream || more.isEmpty ? "Movies and shows" : "On this server").font(.heading(.title3))
                    LazyVGrid(columns: m.columns, alignment: .leading, spacing: m.rowSpacing) {
                        ForEach(titles) { item in
                            NavigationLink(value: item) { PosterCard(item: item, fill: true) }.buttonStyle(.plain)
                        }
                        if state.canStream { ForEach(more) { TitleCard(title: $0, fill: true) } }
                    }
                }
                if !state.canStream, !more.isEmpty {
                    Text("Not on this server").font(.heading(.title3)).padding(.top, titles.isEmpty ? 0 : 10)
                    LazyVGrid(columns: m.columns, alignment: .leading, spacing: m.rowSpacing) {
                        ForEach(more) { TitleCard(title: $0, fill: true) }
                    }
                }
                if !episodes.isEmpty {
                    row("Episodes") {
                        ForEach(episodes) { item in
                            NavigationLink(value: item) { LandscapeCard(item: item) }.buttonStyle(.plain)
                        }
                    }
                }
            }
            .padding(m.gutter)
            // Before results arrive there's nothing to hold the page's width.
            .frame(maxWidth: .infinity, alignment: .leading)
            if !query.isEmpty && searched == query && results.isEmpty && more.isEmpty && collections.isEmpty {
                ContentUnavailableView.search(text: query)
            }
        }
        .task(id: query) {
            guard query.count >= 2 else { results = []; more = []; collections = []; return }
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled, let api = state.api else { return }
            async let lib = api.search(query)
            async let tmdb = api.discoverSearch(query)
            async let colls = api.searchCollections(query)
            let found = (try? await lib) ?? []
            let titles = (try? await tmdb)?.items ?? []
            let cs = (try? await colls) ?? []
            guard !Task.isCancelled else { return }
            collections = cs
            // Library matches TMDB didn't return (episodes, local-only files) stay first.
            let ids = Set(found.map(\.id))
            results = found + titles.compactMap(\.item).filter { !ids.contains($0.id) }
            more = titles.filter { $0.item == nil }
            searched = query
        }
    }
}

/// Picks a button style at run time.
struct AnyButtonStyle: ButtonStyle {
    private let make: (Configuration) -> AnyView
    init<S: ButtonStyle>(_ style: S) { make = { AnyView(style.makeBody(configuration: $0)) } }
    func makeBody(configuration: Configuration) -> some View { make(configuration) }
}
