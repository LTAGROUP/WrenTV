import SwiftUI

/// The home page when the server streams: everything on TMDB in rows, not
/// just what the libraries hold. Any title plays.
struct DiscoverHomeView: View {
    @Environment(AppState.self) private var state
    @State private var home: DiscoverHome?
    @State private var error: String?
    /// Servers older than discovery don't have the endpoint.
    @State private var unsupported = false

    var body: some View {
        if unsupported { LibraryHomeView() } else { discover }
    }

    private var discover: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 30) {
                if let home {
                    if !home.hero.isEmpty { RotatingHero(slides: Array(home.hero.map(\.heroEntry).prefix(6)), label: "Trending this week") } else { Color.clear.frame(height: 70) }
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
                    ForEach(Array(home.rows.enumerated()), id: \.element.id) { i, row in
                        if i == 1 { recentlyWatched(home) }
                        Shelf(title: row.title) {
                            ForEach(Array(row.items.enumerated()), id: \.element.id) { n, v in
                                TitleCard(title: v, rank: row.id == "trending" && n < 10 ? n + 1 : nil)
                            }
                        }
                    }
                    if home.rows.count < 2 { recentlyWatched(home) }
                    if !home.enabled {
                        ContentUnavailableView("Discovery needs TMDB", systemImage: "sparkles.tv",
                                               description: Text(state.isAdmin ? "Add a TMDB API key in the server’s web console." : "The server owner hasn’t set up TMDB yet."))
                            .padding(.top, 120)
                    } else if home.rows.isEmpty {
                        ContentUnavailableView("Nothing to show", systemImage: "wifi.exclamationmark",
                                               description: Text("TMDB didn’t answer. Try again in a moment."))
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
        .task(id: state.refreshTick) {
            do {
                home = try await state.api?.discoverHome()
                error = nil
            } catch let e as WrenTVError where e.status == 404 {
                unsupported = true
            } catch is DecodingError {
                unsupported = true
            } catch {
                if home == nil { self.error = error.localizedDescription }
            }
        }
    }

    @ViewBuilder
    private func recentlyWatched(_ home: DiscoverHome) -> some View {
        if !home.recentlyWatched.isEmpty {
            Shelf(title: "Recently Watched") {
                ForEach(home.recentlyWatched) { item in
                    NavigationLink(value: item) { PosterCard(item: item) }
                        .buttonStyle(.plain)
                        .contextMenu { ItemContextMenu(item: item) }
                }
            }
        }
    }
}
