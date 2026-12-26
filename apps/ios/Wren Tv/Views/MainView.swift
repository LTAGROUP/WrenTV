import SwiftUI

/// The menu's pages, in every app's order.
enum AppTab: Hashable {
    case home, movies, shows, library, liveTV, collections, calendar, watchlist, downloads, dashboard, settings, more
}

/// Five tabs on iPhone, with the rest under More; on iPad every page is in the sidebar.
struct MainView: View {
    @Environment(AppState.self) private var state
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.verticalSizeClass) private var heightClass
    @State private var tab: AppTab = .home
    /// What each tab has open, kept here so folding a phone can move it to another tab.
    @State private var paths: [AppTab: OpenPages] = [:]
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    /// A big phone held sideways is wide but short, and keeps the phone's tabs:
    /// swapping them as it turns crashes UIKit's tab bar.
    private var compact: Bool { sizeClass == .compact || heightClass == .compact }

    var body: some View {
        TabView(selection: $tab) {
            Tab("Home", systemImage: "house", value: AppTab.home) {
                TabStack(path: path(.home)) { LayoutPageView(scope: "home", title: "Home", root: true) { HomeView() } }
            }
            if state.canStream {
                // Everything plays, so there are no libraries to pick from:
                // just movies and shows.
                Tab("Movies", systemImage: "film", value: AppTab.movies) {
                    TabStack(path: path(.movies)) { LayoutPageView(scope: "movies", title: "Movies", root: true, browseAll: CatalogRoute(type: "movie")) { CatalogView(type: "movie") } }
                }
                Tab("TV Shows", systemImage: "tv", value: AppTab.shows) {
                    TabStack(path: path(.shows)) { LayoutPageView(scope: "shows", title: "TV Shows", root: true, browseAll: CatalogRoute(type: "show")) { CatalogView(type: "show") } }
                }
            } else {
                Tab("Library", systemImage: "square.stack", value: AppTab.library) {
                    TabStack(path: path(.library)) { LibrariesView() }
                }
            }
            if state.hasLiveTV {
                Tab("Live TV", systemImage: "antenna.radiowaves.left.and.right", value: AppTab.liveTV) {
                    TabStack(path: path(.liveTV)) { LiveTVView() }
                }
            }
            if compact {
                Tab("More", systemImage: "ellipsis.circle", value: AppTab.more) {
                    TabStack(path: path(.more)) { MoreView() }
                }
            } else {
                Tab("Collections", systemImage: "rectangle.stack", value: AppTab.collections) { TabStack(path: path(.collections)) { CollectionsView() } }
                Tab("Calendar", systemImage: "calendar", value: AppTab.calendar) { TabStack(path: path(.calendar)) { CalendarView() } }
                Tab("Watchlist", systemImage: "bookmark", value: AppTab.watchlist) { TabStack(path: path(.watchlist)) { WatchlistView() } }
                Tab("Downloads", systemImage: "arrow.down.circle", value: AppTab.downloads) { TabStack(path: path(.downloads)) { DownloadsView() } }
                    .badge(state.downloads.items.filter(\.active).count)
                if state.isAdmin {
                    Tab("Dashboard", systemImage: "chart.bar", value: AppTab.dashboard) { TabStack(path: path(.dashboard)) { DashboardView() } }
                }
                Tab("Settings", systemImage: "gearshape", value: AppTab.settings) { TabStack(path: path(.settings)) { PreferencesView() } }
            }
        }
        .tabViewStyle(.sidebarAdaptable)
        .minimizesTabBarOnScroll()
        // A tab this width doesn't have would leave nothing selected.
        .onChange(of: compact) { keepPlace() }
        // Card sizes are read as pages draw, so a new size redraws them.
        .id(posterSize)
    }

    private func path(_ tab: AppTab) -> Binding<OpenPages> {
        Binding { paths[tab] ?? OpenPages() } set: { paths[tab] = $0 }
    }

    /// Folding or opening a phone, or resizing an iPad window, swaps More for
    /// tabs of its pages or back. The open page moves to where it is now.
    private func keepPlace() {
        if compact {
            guard let page = PageRoute(tab: tab) else { return }
            paths[.more] = OpenPages([page] + (paths[tab]?.values ?? []))
            paths[tab] = nil
            tab = .more
        } else if tab == .more {
            let open = paths[.more]?.values ?? []
            paths[.more] = nil
            if let page = open.first?.base as? PageRoute {
                // Signing in a TV has no tab of its own.
                paths[page.tab ?? .settings] = OpenPages(page.tab == nil ? open : Array(open.dropFirst()))
                tab = page.tab ?? .settings
            } else {
                tab = .home
            }
        }
    }
}

/// The pages open in a tab. A `NavigationPath` can't be read back, so the
/// values are kept beside it for moving them to another tab.
struct OpenPages {
    var path = NavigationPath() {
        didSet { if values.count > path.count { values.removeLast(values.count - path.count) } }
    }
    private(set) var values: [AnyHashable] = []

    init(_ values: [AnyHashable] = []) {
        for case let value as any Hashable in values.map(\.base) { add(value) }
        self.values = values
    }

    private mutating func add(_ value: some Hashable) { path.append(value) }

    /// Called as a page appears. Going back shows a page already counted.
    mutating func opened(_ value: AnyHashable) {
        if values.count < path.count { values.append(value) }
    }
}

/// A tab's navigation stack, with every page the app can push.
struct TabStack<Root: View>: View {
    @Binding var path: OpenPages
    @ViewBuilder var root: Root

    var body: some View {
        NavigationStack(path: $path.path) {
            root.wrenDestinations { path.opened($0) }
        }
    }
}

/// The More tab's pages. They're pushed as values like every other page,
/// since a stack that mixes value links with view links pops the view-linked
/// page as soon as something is pushed from it.
enum PageRoute: Hashable {
    case watchlist, downloads, collections, calendar, preferences, linkTV, dashboard

    /// The page a wide screen's tab shows.
    init?(tab: AppTab) {
        switch tab {
        case .watchlist: self = .watchlist
        case .downloads: self = .downloads
        case .collections: self = .collections
        case .calendar: self = .calendar
        case .settings: self = .preferences
        case .dashboard: self = .dashboard
        default: return nil
        }
    }

    /// The page's own tab on a wide screen.
    var tab: AppTab? {
        switch self {
        case .watchlist: .watchlist
        case .downloads: .downloads
        case .collections: .collections
        case .calendar: .calendar
        case .preferences: .settings
        case .dashboard: .dashboard
        case .linkTV: nil
        }
    }

    @ViewBuilder var page: some View {
        switch self {
        case .watchlist: WatchlistView()
        case .downloads: DownloadsView()
        case .collections: CollectionsView()
        case .calendar: CalendarView()
        case .preferences: PreferencesView()
        case .linkTV: LinkTVView()
        case .dashboard: DashboardView()
        }
    }
}

extension View {
    func wrenDestinations(opened: @escaping (AnyHashable) -> Void) -> some View {
        page(Item.self, opened) { ItemDetailView(itemId: $0.id, seed: $0) }
            .page(ItemIDRoute.self, opened) { ItemDetailView(itemId: $0.id) }
            .page(WrenCollection.self, opened) { CollectionDetailView(seed: $0) }
            .page(GenreRoute.self, opened) { GenreItemsView(route: $0) }
            .page(StreamTitleRoute.self, opened) { StreamTitleView(route: $0) }
            .page(PersonRoute.self, opened) { PersonView(route: $0) }
            .page(StudioRoute.self, opened) { StudioView(route: $0) }
            .page(HubRoute.self, opened) { HubView(route: $0) }
            .page(LayoutEditorRoute.self, opened) { LayoutEditorView(route: $0) }
            .page(CatalogRoute.self, opened) { CatalogView(type: $0.type) }
            .page(Library.self, opened) { LibraryView(library: $0) }
            .page(LibraryPageRoute.self, opened) { LibraryPage(library: $0.library) }
            .page(LayoutsRoute.self, opened) { _ in LayoutsView() }
            .page(PageRoute.self, opened) { $0.page }
    }

    private func page<Value: Hashable>(_ type: Value.Type, _ opened: @escaping (AnyHashable) -> Void,
                                       @ViewBuilder _ content: @escaping (Value) -> some View) -> some View {
        navigationDestination(for: type) { value in
            content(value).onAppear { opened(AnyHashable(value)) }
        }
    }
}

/// A library's own page: its layout rows, then the whole library under Browse All.
struct LibraryPage: View {
    let library: Library

    var body: some View {
        LayoutPageView(scope: "library:\(library.id)", title: library.name, browseAll: library) { LibraryView(library: library) }
            .id(library.id)
    }
}

/// The libraries, when the server doesn't stream.
struct LibrariesView: View {
    @Environment(AppState.self) private var state

    var body: some View {
        List(state.libraries) { lib in
            NavigationLink(value: LibraryPageRoute(library: lib)) { Label(lib.name, systemImage: lib.symbol) }
        }
        .overlay {
            if state.libraries.isEmpty {
                ContentUnavailableView("No libraries", systemImage: "folder", description: Text("Ask the server owner to share a library."))
            }
        }
        .navigationTitle("Library")
        .refreshable { await state.reloadLibraries() }
    }
}

/// The pages a phone's tab bar has no room for.
struct MoreView: View {
    @Environment(AppState.self) private var state
    @State private var watching = 0

    var body: some View {
        List {
            if state.isAdmin {
                Section {
                    NavigationLink(value: PageRoute.dashboard) { Label("Dashboard", systemImage: "chart.bar") }
                        .badge(watching > 0 ? Text("\(watching) watching") : nil)
                }
            }
            Section {
                NavigationLink(value: PageRoute.collections) { Label("Collections", systemImage: "rectangle.stack") }
                NavigationLink(value: PageRoute.calendar) { Label("Calendar", systemImage: "calendar") }
                NavigationLink(value: PageRoute.watchlist) { Label("Watchlist", systemImage: "bookmark") }
                NavigationLink(value: PageRoute.downloads) { Label("Downloads", systemImage: "arrow.down.circle") }
                    .badge(state.downloads.items.filter(\.active).count)
            }
            Section {
                NavigationLink(value: PageRoute.preferences) { Label("Settings", systemImage: "gearshape") }
                NavigationLink(value: PageRoute.linkTV) { Label("Sign in a TV", systemImage: "tv.badge.wifi") }
            }
        }
        .navigationTitle("More")
        .task {
            // Counted only while the page is open.
            while state.isAdmin, !Task.isCancelled {
                if let a = try? await state.api?.activity() { watching = a.sessions.count }
                try? await Task.sleep(for: .seconds(15))
            }
        }
    }
}

/// The search bar floating over the top of a tab's page. Typing shows the
/// results over the page, which stays as it was underneath; the arrow goes
/// back to it.
private struct InPlaceSearch: ViewModifier {
    @State private var query = ""
    @FocusState private var focused: Bool

    private var text: String { query.trimmingCharacters(in: .whitespaces) }
    /// One letter finds nothing, so the page stays until there are two.
    private var showsResults: Bool { text.count >= 2 }
    private var open: Bool { focused || !query.isEmpty }

    func body(content: Content) -> some View {
        content
            .accessibilityHidden(showsResults)
            .overlay {
                if showsResults {
                    SearchView(query: text)
                        .safeAreaPadding(.top, 54)
                        .scrollDismissesKeyboard(.immediately)
                        .background(Color.wrenBackground.ignoresSafeArea())
                        .overlay(alignment: .leading) { backEdge }
                } else if open {
                    Color.black.opacity(0.35)
                        .ignoresSafeArea()
                        .onTapGesture(perform: close)
                }
            }
            .overlay(alignment: .top) { bar }
            .animation(.easeOut(duration: 0.18), value: showsResults)
            .animation(.easeOut(duration: 0.18), value: open)
    }

    private var bar: some View {
        HStack(spacing: 8) {
            if open {
                Button(action: close) {
                    Image(systemName: "chevron.backward").fontWeight(.semibold).frame(width: 28, height: 42).contentShape(Rectangle())
                }
                .accessibilityLabel("Close Search")
            } else {
                Image(systemName: "magnifyingglass")
            }
            TextField("Search movies and shows", text: $query)
                .focused($focused)
                .submitLabel(.search)
                .autocorrectionDisabled()
                .foregroundStyle(.primary)
            if !query.isEmpty {
                Button { query = ""; focused = true } label: {
                    Image(systemName: "xmark.circle.fill").frame(width: 28, height: 42).contentShape(Rectangle())
                }
                .accessibilityLabel("Clear")
            }
        }
        .buttonStyle(.plain)
        .font(.body)
        .foregroundStyle(.secondary)
        .padding(.horizontal, 14)
        .frame(maxWidth: 560, minHeight: 42)
        .searchCapsuleBackground()
        .contentShape(Capsule())
        .onTapGesture { focused = true }
        .padding(.horizontal, 16)
        .padding(.top, 4)
    }

    /// Swiping in from the left edge goes back, as it does on a pushed page.
    private var backEdge: some View {
        Color.clear
            .frame(width: 16)
            .contentShape(Rectangle())
            .gesture(DragGesture(minimumDistance: 12).onEnded { if $0.translation.width > 60 { close() } })
            .ignoresSafeArea()
            .accessibilityHidden(true)
    }

    private func close() {
        query = ""
        focused = false
    }
}

private extension View {
    @ViewBuilder
    func searchCapsuleBackground() -> some View {
        if #available(iOS 26, *) {
            glassEffect(.regular.interactive(), in: Capsule())
        } else {
            background(.ultraThinMaterial, in: Capsule())
        }
    }
}

extension View {
    func homeSearchBar() -> some View {
        modifier(InPlaceSearch())
    }
}

extension AppState {
    /// The server has live TV channels.
    var hasLiveTV: Bool { server?.liveTv == true }

}
