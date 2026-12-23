import SwiftUI

/// The tabs across the top, in every Wren TV's order: Home, Movies and TV Shows
/// (or each library when the server doesn't stream), Live TV, Collections,
/// Calendar and Watchlist, with Search first and Settings last.
struct MainView: View {
    @Environment(AppState.self) private var state
    @State private var tab = "home"
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    var body: some View {
        // Words without icons: with both, the last few don't fit the bar.
        TabView(selection: $tab) {
            Tab(value: "search") {
                TabStack { SearchView() }
            } label: {
                Image(systemName: "magnifyingglass").accessibilityLabel("Search")
            }
            Tab(value: "home") {
                TabStack { LayoutPageView(scope: "home") { HomeView() } }
            } label: {
                Text("Home")
            }
            if state.canStream {
                Tab(value: "movies") {
                    TabStack { LayoutPageView(scope: "movies", label: "Movies") { DiscoverView() } }
                } label: {
                    Text("Movies")
                }
                Tab(value: "shows") {
                    TabStack { LayoutPageView(scope: "shows", label: "TV Shows") { DiscoverView() } }
                } label: {
                    Text("TV Shows")
                }
            } else {
                ForEach(libraryTabs) { lib in
                    Tab(value: "lib:" + lib.id) {
                        TabStack { LibraryPage(library: lib) }
                    } label: {
                        Text(lib.name)
                    }
                }
                if libraryTabs.isEmpty && state.libraries.count > 0 {
                    Tab(value: "libraries") {
                        TabStack { LibrariesView() }
                    } label: {
                        Text("Libraries")
                    }
                }
            }
            if state.server?.liveTv == true {
                Tab(value: "live") {
                    TabStack { LiveTVView() }
                } label: {
                    Text("Live TV")
                }
            }
            Tab(value: "collections") {
                TabStack { CollectionsView() }
            } label: {
                Text("Collections")
            }
            Tab(value: "calendar") {
                TabStack { CalendarView() }
            } label: {
                Text("Calendar")
            }
            Tab(value: "watchlist") {
                TabStack { WatchlistView() }
            } label: {
                Text("Watchlist")
            }
            Tab(value: "settings") {
                TabStack { SettingsView() }
            } label: {
                Image(systemName: "gearshape").accessibilityLabel("Settings")
            }
        }
        // Card sizes are read as pages draw, so a new size redraws them.
        .id(posterSize)
    }

    /// Each library gets a tab while they fit; more than four share one.
    private var libraryTabs: [Library] {
        state.libraries.count <= 4 ? state.libraries : []
    }
}

/// A library's layout rows, or its grid on servers from before layouts.
struct LibraryPage: View {
    let library: Library

    var body: some View {
        LayoutPageView(scope: "library:\(library.id)", label: library.name) { LibraryView(library: library) }
    }
}

/// A tab's own navigation, with the pages it can open.
struct TabStack<Root: View>: View {
    @State private var router = Router()
    @ViewBuilder var root: () -> Root

    var body: some View {
        NavigationStack(path: $router.path) {
            root()
                .navigationDestination(for: ItemRoute.self) { DetailView(route: $0) }
                .navigationDestination(for: Library.self) { LibraryPage(library: $0) }
                .navigationDestination(for: StreamTitleRoute.self) { StreamTitleView(route: $0) }
                .navigationDestination(for: WrenCollection.self) { CollectionView(collection: $0) }
                .navigationDestination(for: WatchlistRoute.self) { _ in WatchlistView() }
                .navigationDestination(for: GenreRoute.self) { GenreView(route: $0) }
                .navigationDestination(for: PersonRoute.self) { PersonView(route: $0) }
                .navigationDestination(for: StudioRoute.self) { StudioView(route: $0) }
                .navigationDestination(for: HubRoute.self) { HubView(route: $0) }
                .navigationDestination(for: LayoutEditorRoute.self) { LayoutEditorView(route: $0) }
                .navigationDestination(for: LayoutsRoute.self) { _ in LayoutsView() }
        }
        .environment(router)
    }
}

/// Every library, when there are too many for a tab each.
struct LibrariesView: View {
    @Environment(AppState.self) private var state

    var body: some View {
        ScrollView {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 400), spacing: 48)], spacing: 48) {
                ForEach(state.libraries) { lib in
                    NavigationLink(value: lib) {
                        VStack(spacing: 18) {
                            Image(systemName: lib.symbol).font(.system(size: 60)).foregroundStyle(Color.wrenEmber)
                            Text(lib.name).font(.headline)
                            if let n = lib.itemCount { Text("\(n) titles").font(.caption).foregroundStyle(.secondary) }
                        }
                        .frame(maxWidth: .infinity, minHeight: 240)
                    }
                    .buttonStyle(.card)
                }
            }
            .padding(TV.gutter)
        }
    }
}
