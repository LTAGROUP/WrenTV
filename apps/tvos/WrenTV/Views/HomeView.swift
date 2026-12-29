import SwiftUI

/// Home on servers from before layouts: a few featured titles, then the same
/// rows the server's layout would give.
struct EarlierHome: View {
    @Environment(AppState.self) private var state
    @State private var page: LayoutPage?
    @State private var slides: [HeroEntry] = []
    @State private var error: String?

    var body: some View {
        CinematicPage(slides: slides) {
            if let p = page {
                LayoutRows(rows: p.rows)
                if p.rows.isEmpty { EmptyState(title: "Nothing here yet", message: state.isAdmin ? "Add a library in the server’s web console." : "Ask the server owner to share a library.") }
            } else if let error {
                EmptyState(title: "Couldn’t load", message: error, symbol: "wifi.exclamationmark")
            } else {
                Loading()
            }
        }
        .task(id: state.refreshTick) { await load() }
    }

    private func load() async {
        guard let api = state.api else { return }
        var rows: [LayoutRow] = []
        func add(_ id: String, _ kind: String, _ title: String, items: [Item]? = nil, titles: [TitleView]? = nil, missing: [TitleView]? = nil, collection: WrenCollection? = nil) {
            guard items?.isEmpty == false || titles?.isEmpty == false else { return }
            rows.append(LayoutRow(id: id, kind: kind, title: title, items: items, titles: titles, collection: collection, missing: missing, ranked: id == "trending"))
        }
        do {
            if state.canStream, let h = try? await api.discoverHome() {
                add("continue", "landscape", "Continue Watching", items: h.continueWatching)
                add("watchlist", "items", "My Watchlist", items: h.watchlist)
                for r in h.rows { add(r.id, "titles", r.title, titles: r.items) }
                slides = h.hero.prefix(6).map(\.heroEntry)
            } else {
                let h = try await api.home()
                add("continue", "landscape", "Continue Watching", items: h.continueWatching)
                add("watchlist", "items", "My Watchlist", items: h.watchlist)
                if let t = try? await api.trending(), t.enabled { add("trending", "titles", "Trending This Week", titles: t.items) }
                for r in h.collections ?? [] { add("collection:\(r.collection.id)", "collection", r.collection.name, items: r.items, missing: r.missing, collection: r.collection) }
                for r in h.recentlyAdded { add("recent:\(r.library.id)", "items", "Recently Added in \(r.library.name)", items: r.items) }
                if let top = h.topRated, top.count >= 4 { add("top", "items", "Top Rated in Your Library", items: top) }
                for r in h.genres ?? [] { add("genre:\(r.genre)", "items", r.genre, items: r.items) }
                slides = Self.featured(h).map(\.heroEntry)
            }
            page = LayoutPage(rows: rows)
            error = nil
        } catch is CancellationError {
        } catch {
            if page == nil { self.error = error.localizedDescription }
        }
    }

    /// A few titles with artwork, changing every hour.
    private static func featured(_ h: HomeResponse) -> [Item] {
        let pool = ((h.topRated ?? []) + h.recentlyAdded.flatMap(\.items)).filter { $0.backdropPath != nil }.uniqued()
        guard !pool.isEmpty else { return [] }
        let start = Int(Date().timeIntervalSince1970 / 3600) % pool.count
        return (0..<min(6, pool.count)).map { pool[(start + $0 * 3) % pool.count] }.uniqued()
    }
}
