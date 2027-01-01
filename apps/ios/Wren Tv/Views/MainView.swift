import SwiftUI

/// The menu's pages, in every app's order.
enum AppTab: Hashable {
    case home, movies, shows, library, liveTV, collections, calendar, watchlist, downloads, dashboard, settings, more
}

/// Five tabs on iPhone, with the rest under More; on iPad a menu along the top.
struct MainView: View {
    @Environment(AppState.self) private var state
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.verticalSizeClass) private var heightClass
    @State private var tab: AppTab = .home
    /// What each tab has open, kept here so folding a phone can move it to another tab.
    @State private var paths: [AppTab: OpenPages] = [:]
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue
    @State private var search = ""
    @State private var scroll = PageScrollState()

    /// A big phone held sideways is wide but short, and keeps the phone's tabs:
    /// swapping them as it turns crashes UIKit's tab bar.
    private var compact: Bool { sizeClass == .compact || heightClass == .compact }

    var body: some View {
        Group {
            if compact { phone } else { wide }
        }
        // A tab this width doesn't have would leave nothing selected.
        .onChange(of: compact) { keepPlace() }
        // Card sizes are read as pages draw, so a new size redraws them.
        .id(posterSize)
        .environment(\.openTab, go)
        .overlay { ToastLayer() }
        .sheet(item: Bindable(state).collecting) { CollectSheet(item: $0) }
    }

    private var phone: some View {
        TabView(selection: $tab) {
            Tab("Home", systemImage: "house", value: AppTab.home) { TabStack(path: path(.home)) { root(.home) } }
            if state.canStream {
                // Everything plays, so there are no libraries to pick from:
                // just movies and shows.
                Tab("Movies", systemImage: "film", value: AppTab.movies) { TabStack(path: path(.movies)) { root(.movies) } }
                Tab("TV Shows", systemImage: "tv", value: AppTab.shows) { TabStack(path: path(.shows)) { root(.shows) } }
            } else {
                Tab("Library", systemImage: "square.stack", value: AppTab.library) { TabStack(path: path(.library)) { root(.library) } }
            }
            if state.hasLiveTV {
                Tab("Live TV", systemImage: "antenna.radiowaves.left.and.right", value: AppTab.liveTV) { TabStack(path: path(.liveTV)) { root(.liveTV) } }
            }
            Tab("More", systemImage: "ellipsis", value: AppTab.more) { TabStack(path: path(.more)) { root(.more) } }
        }
        .minimizesTabBarOnScroll()
        .tint(Color.wrenEmberText)
    }

    private var wide: some View {
        TabStack(path: path(tab)) {
            if search.isEmpty {
                root(tab)
            } else {
                SearchView(query: search.trimmingCharacters(in: .whitespaces))
                    .toolbar(.hidden, for: .navigationBar)
            }
        }
        .id(tab)
        .overlay(alignment: .top) {
            TopMenu(items: items, tab: tab, searching: !search.isEmpty, search: $search, open: go)
        }
        .environment(\.topMenu, true)
        .environment(scroll)
        // Typing again goes back to the results from a page they led to.
        .onChange(of: search) { if !search.isEmpty { paths[tab] = nil } }
    }

    /// The same pages in the same order as every Wren TV app.
    private var items: [TabItem] {
        var out = [TabItem(tab: .home, title: "Home")]
        if state.canStream {
            out += [TabItem(tab: .movies, title: "Movies"), TabItem(tab: .shows, title: "TV Shows")]
        } else {
            out.append(TabItem(tab: .library, title: "Library"))
        }
        if state.hasLiveTV { out.append(TabItem(tab: .liveTV, title: "Live TV")) }
        return out + [TabItem(tab: .collections, title: "Collections"), TabItem(tab: .calendar, title: "Calendar"), TabItem(tab: .watchlist, title: "Watchlist")]
    }

    @ViewBuilder
    private func root(_ tab: AppTab) -> some View {
        switch tab {
        case .home: LayoutPageView(scope: "home", title: "Home", root: true) { HomeView() }
        case .movies: LayoutPageView(scope: "movies", title: "Movies", root: true, browseAll: CatalogRoute(type: "movie")) { CatalogView(type: "movie") }
        case .shows: LayoutPageView(scope: "shows", title: "TV Shows", root: true, browseAll: CatalogRoute(type: "show")) { CatalogView(type: "show") }
        case .library: LibrariesView()
        case .liveTV: LiveTVView()
        case .more: MoreView()
        default: PageRoute(tab: tab)?.page
        }
    }

    /// Opens a page of the menu's from its start.
    private func go(_ to: AppTab) {
        search = ""
        if compact, let page = PageRoute(tab: to) {
            paths[.more] = OpenPages([page])
            tab = .more
        } else {
            paths[to] = nil
            tab = to
        }
    }

    private func path(_ tab: AppTab) -> Binding<OpenPages> {
        Binding { paths[tab] ?? OpenPages() } set: { paths[tab] = $0 }
    }

    /// Folding or opening a phone, or resizing an iPad window, swaps More for
    /// tabs of its pages or back. The open page moves to where it is now.
    private func keepPlace() {
        search = ""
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
            root.wrenPage().barsBelowMenu().wrenDestinations { path.opened($0) }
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
            .page(AnyRoute.self, opened) {
                switch $0 {
                case .item(let i): ItemDetailView(itemId: i.id, seed: i)
                case .show(let id): ItemDetailView(itemId: id)
                }
            }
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
            .page(WatchlistRoute.self, opened) { WatchlistGridView(route: $0) }
            .page(LayoutsRoute.self, opened) { _ in LayoutsView() }
            .page(CatalogsRoute.self, opened) { _ in MyCatalogsView() }
            .page(PageRoute.self, opened) { $0.page }
    }

    /// Every page's ground, under the system's lists too.
    func wrenPage() -> some View {
        frame(maxWidth: .infinity, maxHeight: .infinity)
            .scrollContentBackground(.hidden)
            .background(Color.wrenBackground.ignoresSafeArea())
    }

    private func page<Value: Hashable>(_ type: Value.Type, _ opened: @escaping (AnyHashable) -> Void,
                                       @ViewBuilder _ content: @escaping (Value) -> some View) -> some View {
        navigationDestination(for: type) { value in
            content(value).wrenPage().barsBelowMenu().onAppear { opened(AnyHashable(value)) }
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
            PageLink(title: lib.name, symbol: lib.symbol, value: LibraryPageRoute(library: lib)).listRowBackground(Color.wrenPanel)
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
    @State private var saved: Int?
    @State private var today = 0

    var body: some View {
        let loading = state.downloads.items.filter(\.active).count
        List {
            Group {
                if state.isAdmin {
                    Section { PageLink(title: "Dashboard", symbol: "chart.bar", note: watching > 0 ? "\(watching) watching" : nil, value: PageRoute.dashboard) }
                }
                Section {
                    PageLink(title: "Collections", symbol: "rectangle.stack", value: PageRoute.collections)
                    PageLink(title: "Calendar", symbol: "calendar", note: today > 0 ? "\(today) today" : nil, value: PageRoute.calendar)
                    PageLink(title: "Watchlist", symbol: "bookmark", note: saved.flatMap { $0 > 0 ? "\($0)" : nil }, value: PageRoute.watchlist)
                    PageLink(title: "Downloads", symbol: "arrow.down.to.line", note: loading > 0 ? "\(loading) now" : nil, value: PageRoute.downloads)
                }
                if !state.isKids {
                    Section {
                        PageLink(title: "Settings", symbol: "gearshape", value: PageRoute.preferences)
                        PageLink(title: "Sign in a TV", symbol: "tv", value: PageRoute.linkTV)
                    }
                }
            }
            .listRowBackground(Color.wrenPanel)
        }
        .listSectionSpacing(14)
        .navigationTitle("More")
        .task(id: state.refreshTick) {
            saved = (try? await state.api?.watchlist())?.count
            let day = CalendarEntry.today
            today = (try? await state.api?.calendar(from: day, to: day))?.all.count ?? 0
        }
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
    @Environment(\.topMenu) private var topMenu
    @State private var query = ""
    @FocusState private var focused: Bool

    private var text: String { query.trimmingCharacters(in: .whitespaces) }
    /// One letter finds nothing, so the page stays until there are two.
    private var showsResults: Bool { text.count >= 2 }
    private var open: Bool { focused || !query.isEmpty }

    func body(content: Content) -> some View {
        if topMenu { content } else { searching(content) }
    }

    private func searching(_ content: Content) -> some View {
        content
            // The page stays where it is under the keyboard.
            .ignoresSafeArea(.keyboard)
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
            .overlay(alignment: .top) {
                HStack(spacing: 10) {
                    if open {
                        RoundButton("chevron.left", "Close search", action: close)
                            .transition(.scale(scale: 0.6).combined(with: .opacity))
                    }
                    bar
                    AccountButton()
                }
                .frame(maxWidth: 620)
                .padding(.horizontal, 16)
                .padding(.top, 4)
            }
            .animation(.easeOut(duration: 0.18), value: showsResults)
            .animation(.easeOut(duration: 0.18), value: open)
    }

    private var bar: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
            TextField("Search movies and shows", text: $query, prompt: Text("Search movies and shows").foregroundStyle(Color.wrenCream.opacity(0.7)))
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
        .foregroundStyle(Color.wrenCream.opacity(0.8))
        .padding(.horizontal, 14)
        .frame(maxWidth: .infinity, minHeight: 44)
        .searchCapsuleBackground()
        .contentShape(Capsule())
        .onTapGesture { focused = true }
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
            glassEffect(.regular.tint(Color.wrenRaised.opacity(0.7)).interactive(), in: Capsule())
        } else {
            background(Color.wrenRaised.opacity(0.72), in: Capsule())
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
    var hasLiveTV: Bool { server?.liveTv == true && !isKids }
}
