import SwiftUI

/// The app once someone is watching: the menu along the top, and the page
/// that's open under it. Pages opened from a page cover both.
struct MainView: View {
    @Environment(AppState.self) private var state
    @State private var tab = Tab.home
    @State private var chrome = Chrome()
    @State private var router = Router()
    @State private var menuCalls = 0
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    var body: some View {
        let root = router.path.isEmpty
        let menu = root && (chrome.atTop || chrome.inMenu || chrome.calling)
        ZStack(alignment: .top) {
            NavigationStack(path: $router.path) {
                PageRoot(tab: tab)
                    // Card sizes are read as pages draw, so a new size redraws them.
                    .id("\(tab) \(posterSize)")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .focusSection()
                    // Back on a page goes up to the menu; from there, to Home, and then out.
                    .onExitCommand { chrome.calling = true; menuCalls += 1 }
                    .destinations()
            }
            // Nothing on the page can hold on to the remote while the menu takes it.
            .disabled(chrome.calling)
            if root {
                TopMenu(tab: $tab, select: select)
                    // Back makes a new one: one that was switched off won't take the remote again.
                    .id(menuCalls)
                    .opacity(menu ? 1 : 0)
                    .disabled(!menu || chrome.landing)
                    .animation(.wren(0.25), value: menu)
                    .ignoresSafeArea()
            }
        }
        .environment(chrome)
        .environment(router)
        .modifier(CollectHost())
        .menuHost()
        .onAppear { LastPress.nowhere = { if router.path.isEmpty, !chrome.calling, !chrome.inMenu { chrome.calling = true; menuCalls += 1 } } }
        .task {
            // A page with nothing to land on leaves the remote to the menu.
            try? await Task.sleep(for: .seconds(4))
            chrome.landing = false
        }
        .onChange(of: state.libraries) { _, libs in
            // The library that was open is gone.
            if case .library(let id) = tab, !libs.contains(where: { $0.id == id }) { tab = .home }
        }
    }

    private func select(_ t: Tab) {
        router.path = NavigationPath()
        chrome.atTop = true
        tab = t
    }
}

/// The page for a name in the menu.
private struct PageRoot: View {
    @Environment(AppState.self) private var state
    let tab: Tab

    var body: some View {
        switch tab {
        case .search: SearchView()
        case .home: LayoutPageView(scope: "home") { EarlierHome() }
        case .movies: LayoutPageView(scope: "movies", label: "Movies", browse: Browse(label: "All Movies", route: CatalogRoute(type: "movie"))) { CatalogView(type: "movie") }
        case .shows: LayoutPageView(scope: "shows", label: "TV Shows", browse: Browse(label: "All TV Shows", route: CatalogRoute(type: "show"))) { CatalogView(type: "show") }
        case .library(let id):
            if let lib = state.libraries.first(where: { $0.id == id }) { LibraryPage(library: lib) }
        case .live: LiveTVView()
        case .collections: CollectionsView()
        case .calendar: CalendarView()
        case .watchlist: WatchlistView()
        case .settings: SettingsView()
        }
    }
}

/// A library's layout rows, or its grid on servers from before layouts.
struct LibraryPage: View {
    let library: Library

    var body: some View {
        LayoutPageView(scope: "library:\(library.id)", label: library.name,
                       browse: Browse(label: library.type == "shows" ? "All TV Shows" : "All Movies", route: LibraryTitlesRoute(library: library))) {
            LibraryView(library: library)
        }
    }
}

/// Every movie or show there is, as a grid.
struct CatalogRoute: Hashable { var type: String }
/// Every title of a library, as a grid.
struct LibraryTitlesRoute: Hashable { var library: Library }

private extension View {
    /// The pages any page can open.
    func destinations() -> some View {
        navigationDestination(for: ItemRoute.self) { DetailView(route: $0) }
            .navigationDestination(for: StreamTitleRoute.self) { StreamTitleView(route: $0) }
            .navigationDestination(for: CatalogRoute.self) { CatalogView(type: $0.type) }
            .navigationDestination(for: LibraryTitlesRoute.self) { LibraryView(library: $0.library) }
            .navigationDestination(for: WrenCollection.self) { CollectionView(collection: $0) }
            .navigationDestination(for: WatchlistRoute.self) { WatchlistGridView(route: $0) }
            .navigationDestination(for: GenreRoute.self) { GenreView(route: $0) }
            .navigationDestination(for: PersonRoute.self) { PersonView(route: $0) }
            .navigationDestination(for: StudioRoute.self) { StudioView(route: $0) }
            .navigationDestination(for: HubRoute.self) { HubView(route: $0) }
            .navigationDestination(for: LayoutEditorRoute.self) { LayoutEditorView(route: $0) }
            .navigationDestination(for: LayoutsRoute.self) { _ in LayoutsView() }
            .navigationDestination(for: CatalogsRoute.self) { _ in MyCatalogsView() }
    }
}
