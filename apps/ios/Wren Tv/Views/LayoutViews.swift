import SwiftUI

/*
 * Home, Movies, TV Shows, libraries and hubs are built from the server’s
 * layout rows, the same rows every Wren TV shows, under a hero of the
 * page’s first titles.
 */

/// Opens Movies' or TV Shows' whole catalog.
struct CatalogRoute: Hashable {
    var type: String
}

/// A page made of the server's layout rows. Servers from before layouts answer 404, and get fallback.
struct LayoutPageView<Fallback: View>: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let scope: String
    let title: String
    /// A tab's first page: no navigation bar, the search bar over the hero.
    var root = false
    /// Where "Browse all" goes, if anywhere.
    var browseAll: (any Hashable)?
    @ViewBuilder var fallback: () -> Fallback
    @State private var page: LayoutPage?
    @State private var error: String?
    @State private var unsupported = false
    /// Rows per request; the rest load as the page scrolls.
    private let pageRows = 6

    var body: some View {
        if unsupported {
            fallback()
        } else {
            content
        }
    }

    private var content: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 28) {
                if let p = page {
                    let slides = heroSlides(p)
                    if slides.isEmpty { Color.clear.frame(height: 110) } else { RotatingHero(slides: slides, label: heroLabel(p)) }
                    let genres = browseAll == nil ? nil : p.rows.first { $0.id.hasPrefix("category:genres:") }
                    let shown = p.rows.filter { $0.id != genres?.id }
                    let start = shown.first?.id == "continue" ? 1 : 0
                    LayoutRows(rows: Array(shown.prefix(start)))
                    if let browseAll { BrowseRow(title: "All \(title)", browse: browseAll, genres: genres?.hubs ?? [], posters: posters(p)) }
                    LayoutRows(rows: Array(shown.dropFirst(start)))
                    if p.nextOffset != nil {
                        WrenSpinner().frame(maxWidth: .infinity).padding(.vertical, 20)
                            .task(id: p.nextOffset) { await loadMore() }
                    }
                    if p.nextOffset == nil, !p.rows.isEmpty {
                        NavigationLink(value: LayoutEditorRoute(scope: scope, title: title)) { Label("Edit \(title)", systemImage: "slider.horizontal.3") }
                            .buttonStyle(.softCapsule).frame(maxWidth: .infinity)
                    }
                    if p.rows.isEmpty {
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
        .navigationTitle(title)
        .modifier(RootChrome(root: root))
        .refreshable { await load() }
        .task(id: "\(scope)|\(state.refreshTick)") { await load() }
    }

    /// Home opens on what's being watched, then what's trending.
    private func heroSlides(_ p: LayoutPage) -> [HeroEntry] {
        var out: [HeroEntry] = []
        if scope == "home", let c = p.rows.first(where: { $0.id == "continue" })?.items?.first(where: { $0.backdropPath != nil }) { out.append(c.heroEntry) }
        var picks = (titled(p)?.titles ?? []).filter { $0.backdropPath != nil }.map(\.heroEntry)
        if picks.isEmpty {
            picks = p.rows.filter { $0.kind == "items" || $0.kind == "collection" }.flatMap { $0.items ?? [] }
                .filter { $0.backdropPath != nil && $0.kind != "episode" }.map(\.heroEntry)
        }
        for e in picks where !out.contains(where: { $0.title == e.title }) && out.count < 6 { out.append(e) }
        return out
    }

    private func titled(_ p: LayoutPage) -> LayoutRow? {
        p.rows.first { $0.id == "trending" } ?? p.rows.first { $0.kind == "titles" && ($0.titles?.count ?? 0) > 2 }
    }

    private func heroLabel(_ p: LayoutPage) -> String { titled(p)?.title ?? title }

    /// A few posters from the page, for the tile that opens everything.
    private func posters(_ p: LayoutPage) -> [String] {
        var seen = Set<String>()
        return p.rows.filter { $0.id != "continue" }
            .flatMap { ($0.titles ?? []).compactMap(\.posterPath) + ($0.items ?? []).compactMap(\.posterPath) }
            .filter { seen.insert($0).inserted }.prefix(5).map { $0 }
    }

    private func load() async {
        guard let api = state.api else { return }
        do {
            // A refresh keeps as many rows as were showing, so the page doesn't jump.
            page = try await api.layout(scope, limit: max(pageRows, page?.rows.count ?? 0))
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
    }
}

/// A tab's first page hides the navigation bar and floats the search bar
/// over the hero; pushed pages keep the bar and its back button, see-through.
private struct RootChrome: ViewModifier {
    let root: Bool

    func body(content: Content) -> some View {
        if root {
            content
                .toolbar(.hidden, for: .navigationBar)
                .homeSearchBar()
        } else {
            content
                .navigationBarTitleDisplayMode(.inline)
                .toolbarBackground(.hidden, for: .navigationBar)
        }
    }
}

/// Everything, then each genre.
private struct BrowseRow: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let title: String
    let browse: any Hashable
    let genres: [HubCard]
    let posters: [String]

    var body: some View {
        Shelf(title: "Browse") {
            NavigationLink(value: browse) { all }.buttonStyle(PlainPress())
            ForEach(genres) { HubTile(hub: $0) }
        }
    }

    private var all: some View {
        let size = m.hub
        return ZStack {
            Color.wrenRaised
            HStack(spacing: 5) {
                ForEach(Array(posters.enumerated()), id: \.offset) { i, p in
                    RemoteImage(url: state.api?.imageURL(p, size: "w185"))
                        .frame(width: size.width / 4.4, height: size.height * 1.5)
                        .clipShape(RoundedRectangle(cornerRadius: 5))
                        .offset(y: i % 2 == 1 ? 16 : 0)
                }
            }
            .rotationEffect(.degrees(-8))
            .frame(width: size.width, height: size.height)
            Color.wrenBackground.opacity(0.62)
            HStack(spacing: 6) {
                Text(title).font(.heading(.subheadline)).lineLimit(1)
                Image(systemName: "chevron.right").font(.caption.bold())
            }
            .padding(.horizontal, 8)
        }
        .foregroundStyle(Color.wrenCream)
        .frame(width: size.width, height: size.height)
        .clipShape(RoundedRectangle(cornerRadius: 12))
        .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.white.opacity(0.1)))
    }
}

/// A hub: a genre, a streaming service or an admin's own, as shelves.
struct HubView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let route: HubRoute
    @State private var page: HubPage?
    @State private var error: String?

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 30) {
                header
                if let p = page {
                    LayoutRows(rows: p.rows)
                    if p.rows.isEmpty {
                        ContentUnavailableView("Nothing here yet", systemImage: "film.stack",
                                               description: Text("None of this hub’s shelves found any titles."))
                    }
                } else if let error {
                    ContentUnavailableView("Couldn’t load", systemImage: "exclamationmark.triangle", description: Text(error))
                } else {
                    WrenSpinner().frame(maxWidth: .infinity).padding(.top, 60)
                }
            }
            .padding(.bottom, 24)
        }
        .ignoresSafeArea(edges: .top)
        .artworkPage()
        .navigationTitle(route.name)
        .navigationBarTitleDisplayMode(.inline)
        .toolbarBackground(.hidden, for: .navigationBar)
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

    private var header: some View {
        HeroBox(backdrop: page?.hub.backdropPath, small: true) {
            if let hub = page?.hub { Eyebrow(hub.kindLabel) }
            Text(route.name).font(.heading(size: m.heroTitle))
            if let t = page?.hub.tagline, !t.isEmpty {
                Text(t).font(.subheadline).foregroundStyle(Color.wrenCream.opacity(0.86)).lineLimit(3).padding(.top, 8)
            }
        }
    }
}

/// The server's rows, each drawn the way its kind asks.
struct LayoutRows: View {
    @Environment(AppState.self) private var state
    let rows: [LayoutRow]

    var body: some View {
        ForEach(rows) { row in
            // A collection's title opens it, so the shelf needs no "View all" when it shows everything.
            Shelf(title: row.title, subtitle: row.subtitle, link: row.collection) {
                switch row.kind {
                case "landscape":
                    ForEach((row.items ?? []).uniqued()) { item in
                        Button { state.play(item) } label: { LandscapeCard(item: item) }
                            .buttonStyle(PlainPress())
                            .contextMenu { ItemContextMenu(item: item, continuing: row.id == "continue") }
                    }
                case "hubs":
                    ForEach((row.hubs ?? []).uniqued()) { HubTile(hub: $0, logos: row.style == "logos") }
                case "titles":
                    ForEach(Array((row.titles ?? []).uniqued().enumerated()), id: \.element.id) { i, t in
                        TitleCard(title: t, rank: row.ranked == true && i < 10 ? i + 1 : nil)
                    }
                default:
                    ForEach((row.items ?? []).uniqued()) { item in
                        NavigationLink(value: item) { PosterCard(item: item) }
                            .buttonStyle(.plain)
                            .contextMenu { ItemContextMenu(item: item, onWatchlist: row.id == "watchlist") }
                    }
                    ForEach((row.missing ?? []).uniqued()) { TitleCard(title: $0) }
                }
                // A collection's or hub's row leads to the rest of it.
                if let c = row.collection, row.more == true {
                    MoreCard(label: "View all", value: c)
                } else if let hub = row.hubId {
                    MoreCard(label: "Open \(row.title)", value: HubRoute(id: hub, name: row.title))
                }
            }
        }
    }

}

/// A hub's tile: its artwork with the name over it, or a service's icon and name.
struct HubTile: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    let hub: HubCard
    var logos = false

    var body: some View {
        NavigationLink(value: HubRoute(id: hub.id, name: hub.name)) {
            let size = m.hub
            ZStack {
                if logos, let logo = hub.logoPath {
                    ServiceFace(name: hub.name, color: hub.color, logo: state.api?.imageURL(logo, size: "w500"), height: size.height)
                } else {
                    Color.wrenRaised
                    RemoteImage(url: state.api?.imageURL(hub.backdropPath, size: "w500"))
                    Color.wrenBackground.opacity(0.5)
                    Text(hub.name).font(.heading(.subheadline)).foregroundStyle(Color.wrenCream).multilineTextAlignment(.center).lineLimit(2).padding(.horizontal, 8)
                }
            }
            .frame(width: size.width, height: size.height)
            .clipShape(RoundedRectangle(cornerRadius: 12))
            .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.white.opacity(0.1)))
        }
        .buttonStyle(PlainPress())
        .accessibilityLabel(hub.name)
    }
}

/// The card at the end of a row that opens the whole of it.
struct MoreCard<V: Hashable>: View {
    @Environment(\.metrics) private var m
    let label: String
    /// Under the words, such as how many there are.
    var sub: String?
    /// Artwork behind the words, from what it opens.
    var posters: [String] = []
    let value: V

    var body: some View {
        // As tall as a poster with its lines: a row takes its height from its
        // first card, and would squeeze the posters after a shorter one.
        VStack(alignment: .leading, spacing: 6) {
            card
            Text(" ").font(.subheadline.weight(.medium)).accessibilityHidden(true)
            Text(" ").font(.footnote).accessibilityHidden(true)
        }
    }

    private var card: some View {
        NavigationLink(value: value) {
            VStack(spacing: 10) {
                Image(systemName: "arrow.right").font(.title2)
                VStack(spacing: 2) {
                    Text(label).font(.callout).multilineTextAlignment(.center).lineLimit(2)
                    if let sub { Text(sub).font(.footnote).foregroundStyle(Color.wrenCream.opacity(0.8)) }
                }
            }
            .padding(10)
            .frame(width: m.poster, height: m.poster * 1.5)
            .background { PosterMosaic(posters: posters) }
            .background(.white.opacity(0.08))
            .clipShape(RoundedRectangle(cornerRadius: 10))
        }
        .buttonStyle(.plain)
    }
}

extension Color {
    /// "#rrggbb", or nil.
    init?(hex: String?) {
        guard var s = hex?.trimmingCharacters(in: .whitespaces), !s.isEmpty else { return nil }
        if s.hasPrefix("#") { s.removeFirst() }
        guard s.count == 6, let v = Int(s, radix: 16) else { return nil }
        self.init(red: Double((v >> 16) & 0xFF) / 255, green: Double((v >> 8) & 0xFF) / 255, blue: Double(v & 0xFF) / 255)
    }
}

// MARK: Layout editor

/// The pages whose rows can be chosen.
struct LayoutsView: View {
    @Environment(AppState.self) private var state

    var body: some View {
        List {
            Group {
                Section {
                    PageLink(title: "Home", symbol: "house", value: LayoutEditorRoute(scope: "home", title: "Home"))
                    if state.canStream {
                        PageLink(title: "Movies", symbol: "film", value: LayoutEditorRoute(scope: "movies", title: "Movies"))
                        PageLink(title: "TV Shows", symbol: "tv", value: LayoutEditorRoute(scope: "shows", title: "TV Shows"))
                    }
                } footer: {
                    Text("Choose which rows each page shows, and in what order.")
                }
                if !state.canStream && !state.libraries.isEmpty {
                    Section("Libraries") {
                        ForEach(state.libraries) { lib in
                            PageLink(title: lib.name, symbol: lib.symbol, value: LayoutEditorRoute(scope: "library:\(lib.id)", title: lib.name))
                        }
                    }
                }
            }
            .listRowBackground(Color.wrenPanel)
        }
        .navigationTitle("Page layouts")
    }
}

/// One page's rows: drag to reorder, swipe to hide or remove, add more.
/// The user's own layout only.
struct LayoutEditorView: View {
    @Environment(AppState.self) private var state
    let route: LayoutEditorRoute
    @State private var config: LayoutConfig?
    @State private var error: String?

    var body: some View {
        List {
            Group {
                if let c = config {
                    Section {
                        ForEach(Array(c.entries.enumerated()), id: \.element.id) { i, e in
                            Toggle(isOn: Binding(get: { !e.isHidden }, set: { _ in toggle(i) })) { RowName(e.title ?? e.ref, e.detail) }
                                .tint(.wrenEmber)
                            .swipeActions {
                                Button(role: .destructive) { remove(i) } label: { Label("Remove", systemImage: "trash") }
                            }
                            .contextMenu {
                                if i > 0 { Button { move(i, to: 0) } label: { Label("Move to Top", systemImage: "arrow.up.to.line") } }
                                Button { toggle(i) } label: { Label(e.isHidden ? "Show" : "Hide", systemImage: e.isHidden ? "eye" : "eye.slash") }
                                Button(role: .destructive) { remove(i) } label: { Label("Remove", systemImage: "trash") }
                            }
                        }
                        .onMove { from, to in
                            guard var e = config?.entries else { return }
                            e.move(fromOffsets: from, toOffset: to)
                            save(e)
                        }
                        if let options = available, !options.isEmpty {
                            Menu {
                                ForEach(options) { o in
                                    Button { add(o) } label: { Text([o.title ?? o.ref, o.detail].compactMap { $0 }.joined(separator: " — ")) }
                                }
                            } label: {
                                Label("Add a Row…", systemImage: "plus")
                            }
                        }
                    } footer: {
                        if c.custom == true {
                            Text("Only you see these changes.")
                        } else {
                            Text(c.hasDefault == true ? "Showing the server’s default. Changing anything makes it your own."
                                                                   : "Showing Wren TV's built-in layout.")
                        }
                    }
                    if c.custom == true {
                        Section {
                            Button(c.hasDefault == true ? "Use the Default Layout" : "Back to the Built-in Layout", role: .destructive) { reset() }
                        }
                    }
                } else if let error {
                    Text(error).foregroundStyle(Color.wrenBad)
                } else {
                    WrenSpinner().frame(maxWidth: .infinity)
                }
            }
            .listRowBackground(Color.wrenPanel)
        }
        .environment(\.editMode, .constant(.active))
        .navigationTitle("Edit \(route.title)")
        .task(id: "\(route.scope)") { await load() }
    }

    /// Options not already on the page.
    private var available: [LayoutEntry]? {
        guard let c = config else { return nil }
        let have = Set(c.entries.map(\.id))
        return c.options?.filter { !have.contains($0.id) }
    }

    private func load() async {
        do {
            config = try await state.api?.layoutConfig(route.scope, everyone: false)
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func move(_ i: Int, to j: Int) {
        guard var e = config?.entries else { return }
        e.insert(e.remove(at: i), at: j)
        save(e)
    }

    private func toggle(_ i: Int) {
        guard var e = config?.entries else { return }
        e[i].hidden = !e[i].isHidden
        save(e)
    }

    private func remove(_ i: Int) {
        guard var e = config?.entries else { return }
        e.remove(at: i)
        save(e)
    }

    private func add(_ o: LayoutEntry) {
        guard var e = config?.entries else { return }
        e.append(o)
        save(e)
    }

    private func save(_ entries: [LayoutEntry]) {
        config?.entries = entries
        config?.custom = true
        Task {
            do {
                try await state.api?.setLayout(route.scope, everyone: false, entries: entries)
                state.refreshTick += 1
            } catch {
                self.error = error.localizedDescription
                await load()
            }
        }
    }

    private func reset() {
        Task {
            do {
                try await state.api?.resetLayout(route.scope, everyone: false)
                state.refreshTick += 1
                await load()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
