import SwiftUI

private let sortOptions: [(String, String)] = [
    ("title", "Title"), ("added", "Recently added"), ("year", "Year (newest)"), ("year_asc", "Year (oldest)"), ("rating", "Rating"),
]

private var gridColumns: [GridItem] { Array(repeating: GridItem(.fixed(TV.gridPoster), spacing: TV.gap, alignment: .top), count: TV.columns) }
/// Three across, for collections and episodes.
private var wideTile: CGFloat { (1920 - TV.gutter * 2 - TV.gap * 2) / 3 }
private var wideColumns: [GridItem] { Array(repeating: GridItem(.fixed(wideTile), spacing: TV.gap, alignment: .top), count: 3) }

/// A page of posters under its name and choices, over a quiet picture.
private struct GridPage<Chips: View, Rows: View>: View {
    let title: String
    var subtitle: String?
    var art: String?
    @ViewBuilder var chips: () -> Chips
    @ViewBuilder var rows: () -> Rows

    var body: some View {
        ZStack(alignment: .top) {
            Backdrop(entry: art.map { HeroEntry(id: "grid", title: "", backdrop: $0, meta: "") }, floor: 0.5)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    HStack(alignment: .firstTextBaseline, spacing: 24) {
                        Text(title).font(.heading(size: 68)).lineLimit(1)
                        if let subtitle { Text(subtitle).font(.ui(30)).foregroundStyle(Color.wrenMuted) }
                    }
                    HStack(spacing: 18) { chips() }.padding(.top, 28).padding(.bottom, 40).focusSection()
                    rows()
                }
                .padding(.horizontal, TV.gutter).padding(.top, TopMenu.height).padding(.bottom, 100)
            }
            .scrollIndicators(.hidden)
            .reportsScroll()
        }
        .ignoresSafeArea()
    }
}

private struct ChipLine: View { var body: some View { Rectangle().fill(.white.opacity(0.12)).frame(width: 2, height: 48).padding(.horizontal, 8) } }

private struct SectionTitle: View {
    let text: String
    init(_ text: String) { self.text = text }
    var body: some View { Text(text).font(.heading(size: 38)).padding(.top, 16).padding(.bottom, 24) }
}

// MARK: Movies and TV shows

/// TMDB's whole catalog when the server streams, loading more as you go.
struct CatalogView: View {
    @Environment(AppState.self) private var state
    let type: String
    @AppStorage("catalogSort") private var sort = "popular"
    @State private var genre: Int?
    @State private var titles: [TitleView] = []
    @State private var genres: [CatalogPage.Genre] = []
    @State private var page = 0
    @State private var total = 1
    @State private var enabled = true
    @State private var loading = false
    @State private var error: String?

    var body: some View {
        let label = type == "show" ? "TV Shows" : "Movies"
        GridPage(title: "All \(label)", art: titles.first { $0.backdropPath != nil }?.backdropPath) {
            PickChip(options: [(Int?.none, "All genres")] + genres.map { (Int?.some($0.id), $0.name) }, selection: $genre, on: genre != nil)
            PickChip(options: [("popular", "Popular"), ("top_rated", "Top rated"), ("new", "Newest")], selection: $sort, symbol: "arrow.up.arrow.down")
        } rows: {
            LazyVGrid(columns: gridColumns, alignment: .leading, spacing: 44) {
                ForEach(Array(titles.enumerated()), id: \.element.id) { i, t in
                    TitleCard(title: t, width: TV.gridPoster).onAppear { if i >= titles.count - TV.columns * 2 { Task { await more() } } }
                }
            }
            if loading { Loading(top: titles.isEmpty ? 120 : 30) }
            else if !enabled { EmptyState(title: "\(label) need TMDB", message: state.isAdmin ? "Add a TMDB API key in the server’s web console." : "The server owner hasn’t set up TMDB yet.", symbol: "sparkles") }
            else if let error, titles.isEmpty { EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark") }
            else if titles.isEmpty, page > 0 { EmptyState(title: "Nothing matches") }
        }
        .task(id: "\(sort)|\(genre ?? 0)") {
            titles = []
            page = 0
            total = 1
            loading = false
            await more()
        }
    }

    private func more() async {
        guard !loading, page < total, let api = state.api else { return }
        let asked = "\(sort)|\(genre ?? 0)"
        loading = true
        defer { if asked == "\(sort)|\(genre ?? 0)" { loading = false } }
        do {
            let r = try await api.catalog(type: type, sort: sort, genre: genre, page: page + 1)
            guard asked == "\(sort)|\(genre ?? 0)" else { return }
            enabled = r.enabled
            if !r.genres.isEmpty { genres = r.genres }
            let have = Set(titles.map(\.id))
            titles += r.items.uniqued().filter { !have.contains($0.id) }
            page = r.page
            total = r.totalPages
            error = nil
        } catch is CancellationError {
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// Everything in a library: its titles, its collections or its genres.
struct LibraryView: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    let library: Library
    @AppStorage("librarySort") private var sort = "title"
    @State private var part = "titles"
    @State private var genre: String?
    @State private var unwatched = false
    @State private var items: [Item]?
    @State private var genres: [GenreCount] = []
    @State private var collections: [WrenCollection] = []
    @State private var error: String?
    @FocusState private var card: String?

    var body: some View {
        let letters = part == "titles" && sort == "title" && (items?.count ?? 0) > 30
        ScrollViewReader { proxy in
            // Over the page's edge: beside it, they'd push the page off the screen.
            ZStack(alignment: .topTrailing) {
                page
                if letters, let items {
                    LetterRail(items: items) { id in withAnimation(.wren(0.35)) { proxy.scrollTo(id, anchor: .center) } }
                }
            }
        }
        .ignoresSafeArea()
        .task(id: "\(library.id)|\(sort)|\(genre ?? "")|\(unwatched)|\(state.refreshTick)") {
            do {
                items = try await state.api?.items(library: library.id, sort: sort, genre: genre, unwatched: unwatched).items
                error = nil
            } catch is CancellationError {
            } catch {
                if items == nil { self.error = error.localizedDescription }
            }
        }
        .task(id: library.id) {
            async let g = state.api?.genres(library: library.id)
            async let c = state.api?.collections(library: library.id)
            genres = (try? await g) ?? []
            collections = (try? await c) ?? []
        }
    }

    private var count: String? {
        switch part {
        case "collections": "\(collections.count) collection\(collections.count == 1 ? "" : "s")"
        case "genres": "\(genres.count) genre\(genres.count == 1 ? "" : "s")"
        default: items.map { "\($0.count) title\($0.count == 1 ? "" : "s")" }
        }
    }

    private var page: some View {
        GridPage(title: library.name, subtitle: count, art: items?.first { $0.backdropPath != nil }?.backdropPath) {
            Chip(library.type == "shows" ? "TV Shows" : "Movies", on: part == "titles") { part = "titles" }
            if !collections.isEmpty { Chip("Collections", on: part == "collections") { part = "collections" } }
            if !genres.isEmpty { Chip("Genres", on: part == "genres") { part = "genres" } }
            if part == "titles" {
                ChipLine()
                PickChip(options: [(String?.none, "All genres")] + genres.map { (String?.some($0.genre), $0.genre) }, selection: $genre, on: genre != nil)
                Chip("Hide watched", on: unwatched) { unwatched.toggle() }
                PickChip(options: sortOptions, selection: $sort, symbol: "arrow.up.arrow.down")
            }
        } rows: {
            switch part {
            case "collections": LazyVGrid(columns: wideColumns, alignment: .leading, spacing: 44) { ForEach(collections) { CollectionTile(collection: $0, width: wideTile) } }
            case "genres": LazyVGrid(columns: wideColumns, alignment: .leading, spacing: TV.gap) { ForEach(genres) { g in GenreTile(genre: g) { router.push(GenreRoute(genre: g.genre, libraryId: library.id)) } } }
            default:
                if let items {
                    if items.isEmpty {
                        if genre != nil || unwatched { EmptyState(title: "Nothing matches", message: "Try a different genre or show watched titles too.", symbol: "line.3.horizontal.decrease") }
                        else { EmptyState(title: "Empty library", message: "New files appear here automatically.") }
                    }
                    LazyVGrid(columns: gridColumns, alignment: .leading, spacing: 44) { ForEach(items) { PosterCard(item: $0, width: TV.gridPoster).id($0.id) } }
                } else if let error {
                    EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
                } else {
                    Loading()
                }
            }
        }
    }
}

/// The whole watchlist of one kind, to narrow down and pick from.
struct WatchlistGridView: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    let route: WatchlistRoute
    @State private var items: [Item]?
    @State private var error: String?
    @State private var choices = WatchlistChoices()
    @State private var lastPick: String?
    /// Shared with the watchlist page.
    @AppStorage("watchlistHideWatched") private var hideWatched = true

    var body: some View {
        let all = items ?? [], shown = choices.shown(all)
        ScrollViewReader { proxy in
            ZStack(alignment: .topTrailing) {
                page(all, shown)
                if choices.sort == .title, shown.count > 30 {
                    LetterRail(items: shown) { id in withAnimation(.wren(0.35)) { proxy.scrollTo(id, anchor: .center) } }
                }
            }
        }
        .ignoresSafeArea()
        .onChange(of: hideWatched, initial: true) { choices.hideWatched = hideWatched }
        .task(id: state.refreshTick) {
            do {
                let list = try await state.api?.watchlist() ?? []
                PageCache.set("watchlist", list)
                items = list.filter { ($0.kind != "movie") == route.shows }
                error = nil
            } catch is CancellationError {
            } catch {
                if items == nil { self.error = error.localizedDescription }
            }
        }
        .task(id: state.user?.id) { if let hide = try? await state.api?.prefs().hideWatched { hideWatched = hide } }
    }

    private func page(_ all: [Item], _ shown: [Item]) -> some View {
        GridPage(title: route.title, subtitle: items == nil ? nil : count(shown.count, of: choices.open(all).count), art: shown.first { $0.backdropPath != nil }?.backdropPath) {
            Chip("Pick for me", symbol: "dice") {
                guard let it = WatchlistChoices.pick(from: shown, after: lastPick) else { return state.say("Nothing to pick from") }
                lastPick = it.id
                router.open(it)
            }
            ChipLine()
            PickChip(options: [(String?.none, "All genres")] + choices.genres(all).map { (String?.some($0.name), "\($0.name) (\($0.count))") }, selection: $choices.genre, on: choices.genre != nil)
            if !route.shows {
                PickChip(options: WatchlistChoices.Length.allCases.map { ($0, $0.label) }, selection: $choices.length, symbol: "clock", on: choices.length != .any)
            }
            if all.contains(where: \.isWatched) {
                // Saved to the account, so every app hides the same titles.
                Chip("Hide watched", on: hideWatched) {
                    hideWatched.toggle()
                    let on = hideWatched
                    Task { try? await state.api?.setHideWatched(on) }
                }
            }
            PickChip(options: WatchlistChoices.Sort.allCases.filter { !route.shows || $0 != .shortest }.map { ($0, $0.label) }, selection: $choices.sort, symbol: "arrow.up.arrow.down")
        } rows: {
            if items == nil {
                if let error { EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark") } else { Loading() }
            } else if all.isEmpty {
                EmptyState(title: "No \(noun)s on your watchlist", message: "Add them from their pages to find them here.", symbol: "bookmark")
            } else if choices.open(all).isEmpty {
                EmptyState(title: "You’ve watched everything", message: "Turn off Hide watched to see it all.", symbol: "bookmark")
            } else if shown.isEmpty {
                EmptyState(title: "Nothing matches", message: "Try fewer filters.", symbol: "line.3.horizontal.decrease")
            }
            LazyVGrid(columns: gridColumns, alignment: .leading, spacing: 44) {
                ForEach(shown) { PosterCard(item: $0, width: TV.gridPoster, onWatchlist: true).id($0.id) }
            }
        }
    }

    private var noun: String { route.shows ? "show" : "movie" }

    private func count(_ n: Int, of total: Int) -> String {
        let words = "\(total.formatted()) \(noun)\(total == 1 ? "" : "s")"
        return n == total ? words : "\(n.formatted()) of \(words)"
    }
}

private struct GenreTile: View {
    let genre: GenreCount
    let action: () -> Void

    var body: some View {
        Press(grow: 1.03, name: genre.genre, action: action) { on in
            HStack {
                Text(genre.genre).font(.heading(size: 34)).foregroundStyle(on ? Color.wrenInk : .wrenCream).lineLimit(1)
                Spacer()
                Text("\(genre.count)").font(.ui(28)).foregroundStyle(on ? Color.wrenInk.opacity(0.7) : .wrenMuted)
            }
            .padding(.horizontal, 36).frame(width: wideTile, height: 128)
            .background(on ? Color.wrenCream : .wrenCream.opacity(0.07), in: RoundedRectangle(cornerRadius: 24, style: .continuous))
        }
    }
}

/// A–Z down the right edge of a title-sorted grid; a letter goes to its first title.
private struct LetterRail: View {
    let items: [Item]
    let jump: (String) -> Void

    var body: some View {
        var firsts: [String: String] = [:]
        var order: [String] = []
        for i in items {
            let l = Self.letter(i.title)
            if firsts[l] == nil { firsts[l] = i.id; order.append(l) }
        }
        return VStack(spacing: 0) {
            ForEach(order, id: \.self) { l in
                Press(grow: 1.1, name: l, action: { if let id = firsts[l] { jump(id) } }) { on in
                    Text(l).font(.ui(22, .semibold)).foregroundStyle(on ? Color.wrenInk : .wrenMuted)
                        .frame(width: 44, height: min(44, 820 / CGFloat(order.count)))
                        .background(on ? Color.wrenCream : .clear, in: Circle())
                }
            }
        }
        .frame(width: 60).padding(.top, TopMenu.height).padding(.trailing, 20)
        .frame(maxHeight: .infinity, alignment: .top)
        .focusSection()
    }

    /// The letter a title files under: "The Bear" under B, digits under #.
    private static func letter(_ title: String) -> String {
        var t = title.uppercased()
        for a in ["THE ", "A ", "AN "] where t.hasPrefix(a) { t.removeFirst(a.count); break }
        guard let c = t.first, ("A"..."Z").contains(c) else { return "#" }
        return String(c)
    }
}

/// One genre's titles.
struct GenreView: View {
    @Environment(AppState.self) private var state
    let route: GenreRoute
    @AppStorage("librarySort") private var sort = "title"
    @State private var kind = ""
    @State private var unwatched = false
    @State private var items: [Item]?

    var body: some View {
        GridPage(title: route.genre, subtitle: items.map { "\($0.count) title\($0.count == 1 ? "" : "s")" }, art: items?.first { $0.backdropPath != nil }?.backdropPath) {
            ForEach([("", "All"), ("movie", "Movies"), ("show", "TV Shows")], id: \.0) { k, name in Chip(name, on: kind == k) { kind = k } }
            ChipLine()
            Chip("Hide watched", on: unwatched) { unwatched.toggle() }
            PickChip(options: sortOptions, selection: $sort, symbol: "arrow.up.arrow.down")
        } rows: {
            if let items {
                if items.isEmpty { EmptyState(title: "Nothing matches", symbol: "line.3.horizontal.decrease") }
                LazyVGrid(columns: gridColumns, alignment: .leading, spacing: 44) { ForEach(items) { PosterCard(item: $0, width: TV.gridPoster) } }
            } else {
                Loading()
            }
        }
        .task(id: "\(kind)|\(sort)|\(unwatched)|\(state.refreshTick)") {
            let r = try? await state.api?.genreItems(route.genre, library: route.libraryId, kind: kind.isEmpty ? nil : kind, sort: sort, unwatched: unwatched)
            if !Task.isCancelled { items = r?.items ?? items ?? [] }
        }
    }
}

/// Every collection: the lists and charts, then the film series.
struct CollectionsView: View {
    @Environment(AppState.self) private var state
    @State private var collections: [WrenCollection]? = PageCache.get("collections")
    @State private var error: String?

    var body: some View {
        let all = collections ?? []
        let lists = all.filter { $0.group != "Franchises" }, series = all.filter { $0.group == "Franchises" }
        GridPage(title: "Collections", subtitle: all.isEmpty ? nil : "\(all.count) collection\(all.count == 1 ? "" : "s")", art: all.first { $0.backdropPath != nil }?.backdropPath) {
        } rows: {
            tiles("Lists and charts", lists, titled: !series.isEmpty)
            tiles("Franchises", series, titled: !lists.isEmpty)
            if collections == nil {
                if let error { EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark") } else { Loading() }
            } else if all.isEmpty {
                EmptyState(title: "No collections yet", message: state.isAdmin ? "Create collections in the server’s web console: hand-picked, smart rules, or synced from TMDB."
                    : "Collections the server owner makes show up here.", symbol: "rectangle.stack")
            }
        }
        .task(id: state.refreshTick) {
            do {
                let c = try await state.api?.collections()
                collections = c
                PageCache.set("collections", c)
                error = nil
            } catch is CancellationError {
            } catch {
                self.error = error.localizedDescription
            }
        }
    }

    @ViewBuilder private func tiles(_ title: String, _ list: [WrenCollection], titled: Bool) -> some View {
        if !list.isEmpty {
            if titled { SectionTitle(title) }
            LazyVGrid(columns: wideColumns, alignment: .leading, spacing: 44) { ForEach(list) { CollectionTile(collection: $0, width: wideTile) } }.padding(.bottom, 40)
        }
    }
}

// MARK: Search

/// Search the libraries, and TMDB too when streaming is on. Before anything
/// is typed: recent searches and what's popular, rather than a blank page.
struct SearchView: View {
    @Environment(AppState.self) private var state
    @State private var query = ""
    @State private var items: [Item] = []
    @State private var more: [TitleView] = []
    @State private var collections: [WrenCollection] = []
    @State private var popular: [TitleView] = []
    @State private var searched = ""
    @State private var busy = false
    @State private var recent = Recent.all

    /// The last few searches that led somewhere, on this TV.
    private enum Recent {
        static var all: [String] { UserDefaults.standard.stringArray(forKey: "recentSearches") ?? [] }
        static func add(_ q: String) {
            guard q.count > 1 else { return }
            UserDefaults.standard.set(Array(([q] + all.filter { $0.lowercased() != q.lowercased() }).prefix(6)), forKey: "recentSearches")
        }
    }

    var body: some View {
        let titles = items.filter { $0.kind != "episode" }, episodes = items.filter { $0.kind == "episode" }
        let q = query.trimmingCharacters(in: .whitespaces)
        ZStack {
            WrenBackground()
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: 28) {
                        Image(systemName: "magnifyingglass").font(.ui(50, .medium)).foregroundStyle(Color.wrenMuted)
                        TextField("Movies, shows, episodes…", text: $query).autocorrectionDisabled().textInputAutocapitalization(.never).frame(width: 1200)
                        if busy { WrenSpinner(size: 48) }
                    }
                    .padding(.bottom, 36)
                    .focusSection()
                    if q.isEmpty {
                        if !recent.isEmpty {
                            SectionTitle("Recent searches")
                            HStack(spacing: 18) { ForEach(recent, id: \.self) { r in Chip(r, symbol: "clock.arrow.circlepath") { query = r } } }.padding(.bottom, 28).focusSection()
                        }
                        if !popular.isEmpty { SectionTitle("Popular right now"); grid { ForEach(popular) { TitleCard(title: $0, width: TV.gridPoster) } } }
                    } else {
                        if !collections.isEmpty {
                            SectionTitle("Collections")
                            ScrollView(.horizontal) {
                                LazyHStack(alignment: .top, spacing: TV.gap) { ForEach(collections) { CollectionTile(collection: $0, width: wideTile, opened: remember) } }.padding(.vertical, 20)
                            }
                            .scrollClipDisabled().scrollIndicators(.hidden).focusSection()
                        }
                        if !titles.isEmpty {
                            if !collections.isEmpty || !more.isEmpty { SectionTitle(!more.isEmpty && !state.canStream ? "On this server" : "Titles") }
                            grid { ForEach(titles) { PosterCard(item: $0, width: TV.gridPoster, opened: remember) } }
                        }
                        if !episodes.isEmpty {
                            SectionTitle("Episodes")
                            LazyVGrid(columns: wideColumns, alignment: .leading, spacing: 44) { ForEach(episodes) { LandscapeCard(item: $0, width: wideTile, opens: true, opened: remember) } }.padding(.bottom, 40)
                        }
                        if !more.isEmpty {
                            // When streaming everything plays, so it's one list.
                            if !state.canStream { SectionTitle("Not on this server") }
                            grid { ForEach(more) { TitleCard(title: $0, width: TV.gridPoster, opened: remember) } }
                        }
                        if !searched.isEmpty, searched == q, items.isEmpty, more.isEmpty, collections.isEmpty {
                            EmptyState(title: "Nothing found for “\(searched)”", message: "Check the spelling or try a different title.", symbol: "magnifyingglass")
                        }
                    }
                }
                .padding(.horizontal, TV.gutter).padding(.top, TopMenu.height + 10).padding(.bottom, 100)
            }
            .scrollIndicators(.hidden)
            .reportsScroll()
        }
        .ignoresSafeArea()
        .task { if state.canStream { popular = Array(((try? await state.api?.discoverHome())?.rows.first?.items ?? []).uniqued().prefix(TV.columns * 3)) } }
        // Searched again after a change from the menu, so its marks are current.
        .task(id: "\(query)|\(state.refreshTick)") {
            guard q.count >= 2 else { items = []; more = []; collections = []; searched = ""; return }
            try? await Task.sleep(for: .milliseconds(350))
            guard !Task.isCancelled, let api = state.api else { return }
            busy = true
            async let a = api.search(q)
            async let b = api.discoverSearch(q)
            async let c = api.searchCollections(q)
            let found = (try? await a) ?? [], tmdb = (try? await b)?.items ?? [], colls = (try? await c) ?? []
            guard !Task.isCancelled else { return }
            // Library matches TMDB didn't return (episodes, local-only files) stay first.
            let ids = Set(found.map(\.id))
            items = (found + tmdb.compactMap(\.item).filter { !ids.contains($0.id) }).uniqued()
            more = tmdb.filter { $0.item == nil }.uniqued()
            collections = colls
            searched = q
            busy = false
        }
    }

    private func grid(@ViewBuilder _ cards: () -> some View) -> some View {
        LazyVGrid(columns: gridColumns, alignment: .leading, spacing: 44) { cards() }.padding(.bottom, 40)
    }

    private func remember() {
        Recent.add(query.trimmingCharacters(in: .whitespaces))
        recent = Recent.all
    }
}

/// A title the server doesn't have yet: adds it to the streaming library,
/// then shows it like any other.
struct StreamTitleView: View {
    @Environment(AppState.self) private var state
    let route: StreamTitleRoute
    @State private var item: Item?
    @State private var error: String?

    var body: some View {
        Group {
            if let item {
                DetailView(route: ItemRoute(id: item.id, title: item.title))
            } else if let error {
                EmptyState(title: "Couldn’t open \(route.title)", message: error, symbol: "exclamationmark.triangle")
            } else {
                VStack(spacing: 32) {
                    WrenSpinner()
                    Text("Opening \(route.title)…").font(.ui(32)).foregroundStyle(Color.wrenMuted)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .task(id: route) {
            do {
                item = try await state.api?.addStreamTitle(tmdbId: route.tmdbId, mediaType: route.mediaType)
                await state.reloadLibraries()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
