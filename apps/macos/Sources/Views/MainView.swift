import SwiftUI

enum SidebarItem: Hashable {
    case home, watchlist, liveTV, collections, calendar, movies, shows, layouts
    case library(String)
    case downloads
    case stats, serverDownloads, users, manageLibraries, settings
}

struct MainView: View {
    @Environment(AppState.self) private var state
    @State private var selection: SidebarItem? = .home
    @State private var path = NavigationPath()
    @State private var search = ""
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    var body: some View {
        NavigationSplitView {
            Sidebar(groups: groups, selection: $selection) {
                HStack {
                    Image(systemName: "person.crop.circle")
                    Text(state.user?.displayName ?? "").lineLimit(1)
                    Spacer()
                    SettingsLink { Image(systemName: "gearshape") }
                        .buttonStyle(.borderless)
                        .help("Your Settings")
                    if state.account != nil {
                        Button { state.switchServer() } label: { Image(systemName: "arrow.left.arrow.right") }
                            .buttonStyle(.borderless)
                            .help("Switch Server")
                    }
                    Button { state.signOut() } label: { Image(systemName: "rectangle.portrait.and.arrow.right") }
                        .buttonStyle(.borderless)
                        .help("Sign Out")
                }
                .font(.callout)
                .foregroundStyle(Color.wrenCream.opacity(0.62))
                .padding(12)
            }
            .navigationSplitViewColumnWidth(min: 200, ideal: 220)
        } detail: {
            NavigationStack(path: $path) {
                content
                    .searchBar($search)
                    .navigationDestination(for: Item.self) { ItemDetailView(itemId: $0.id, seed: $0).searchBar($search) }
                    .navigationDestination(for: ItemIDRoute.self) { ItemDetailView(itemId: $0.id).searchBar($search) }
                    .navigationDestination(for: WrenCollection.self) { CollectionDetailView(seed: $0).searchBar($search) }
                    .navigationDestination(for: GenreRoute.self) { GenreItemsView(route: $0).searchBar($search) }
                    .navigationDestination(for: StreamTitleRoute.self) { StreamTitleView(route: $0).searchBar($search) }
                    .navigationDestination(for: PersonRoute.self) { PersonView(route: $0).searchBar($search) }
                    .navigationDestination(for: StudioRoute.self) { StudioView(route: $0).searchBar($search) }
                    .navigationDestination(for: HubRoute.self) { HubView(route: $0).searchBar($search) }
                    .navigationDestination(for: LayoutEditorRoute.self) { LayoutEditorView(route: $0).searchBar($search) }
                    .navigationDestination(for: Library.self) { LibraryView(library: $0).searchBar($search) }
                    .navigationDestination(for: CatalogRoute.self) { CatalogView(type: $0.type).searchBar($search) }
            }
            // Card sizes are read as pages draw, so a new size redraws them.
            .id(posterSize)
        }
        .onChange(of: selection) {
            path = NavigationPath()
            search = ""
        }
        .onChange(of: search) { if !search.isEmpty { path = NavigationPath() } }
    }

    private var groups: [SidebarGroup] {
        typealias Row = SidebarGroup.Row
        var main = [Row(item: .home, title: "Home", symbol: "house"), Row(item: .watchlist, title: "Watchlist", symbol: "bookmark")]
        if state.server?.liveTv == true {
            main.append(Row(item: .liveTV, title: "Live TV", symbol: "antenna.radiowaves.left.and.right"))
        }
        if state.canStream {
            // Everything plays, so there are no libraries to pick from: just
            // movies and shows.
            main.append(Row(item: .movies, title: "Movies", symbol: "film"))
            main.append(Row(item: .shows, title: "TV Shows", symbol: "tv"))
        }
        main.append(Row(item: .collections, title: "Collections", symbol: "square.stack"))
        if state.canStream || state.libraries.contains(where: { $0.type == "shows" }) {
            main.append(Row(item: .calendar, title: "Calendar", symbol: "calendar"))
        }
        var out = [SidebarGroup(id: "main", rows: main)]
        if !state.canStream && !state.libraries.isEmpty {
            out.append(SidebarGroup(id: "libraries", title: "Libraries",
                                    rows: state.libraries.map { Row(item: .library($0.id), title: $0.name, symbol: $0.symbol) }))
        }
        var mac = [Row(item: .layouts, title: "Layouts", symbol: "rectangle.3.group")]
        if !state.downloads.items.isEmpty || state.limits?.canDownload == true {
            mac.append(Row(item: .downloads, title: "Downloads", symbol: "arrow.down.circle",
                           badge: state.downloads.items.filter(\.active).count))
        }
        out.append(SidebarGroup(id: "mac", title: "This Mac", rows: mac))
        if state.isAdmin {
            var server = [Row(item: .stats, title: "Stats", symbol: "chart.bar"),
                          Row(item: .manageLibraries, title: "Libraries", symbol: "folder"),
                          Row(item: .users, title: "Users", symbol: "person.2")]
            if state.server?.streaming == true {
                server.append(Row(item: .serverDownloads, title: "Server Downloads", symbol: "externaldrive.badge.plus"))
            }
            server.append(Row(item: .settings, title: "Settings", symbol: "gearshape"))
            out.append(SidebarGroup(id: "server", title: "Server", rows: server))
        }
        return out
    }

    @ViewBuilder
    private var content: some View {
        if !search.isEmpty {
            SearchView(query: search)
        } else {
            page
        }
    }

    @ViewBuilder
    private var page: some View {
        switch selection ?? .home {
        case .home: LayoutPageView(scope: "home", title: "Home") { HomeView() }
        case .watchlist: WatchlistView()
        case .liveTV: LiveTVView()
        case .collections: CollectionsView()
        case .calendar: CalendarView()
        case .movies:
            LayoutPageView(scope: "movies", title: "Movies", label: "Movies", browseAll: CatalogRoute(type: "movie")) { CatalogView(type: "movie") }
        case .shows:
            LayoutPageView(scope: "shows", title: "TV Shows", label: "TV Shows", browseAll: CatalogRoute(type: "show")) { CatalogView(type: "show") }
        case .layouts: LayoutsView()
        case .stats: StatsView()
        case .library(let id):
            if let lib = state.libraries.first(where: { $0.id == id }) {
                LayoutPageView(scope: "library:\(lib.id)", title: lib.name, label: lib.name, browseAll: lib) { LibraryView(library: lib) }
                    .id(lib.id)
            }
        case .downloads: DownloadsView()
        case .serverDownloads: ServerDownloadsView()
        case .users: UsersView()
        case .manageLibraries: ManageLibrariesView()
        case .settings: ServerSettingsView()
        }
    }
}

/// The search field centered at the top of every page.
struct ToolbarSearchField: View {
    @Binding var text: String
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
            TextField("Search movies and shows", text: $text)
                .textFieldStyle(.plain)
                .focused($focused)
                .onExitCommand { text = ""; focused = false }
            if !text.isEmpty {
                Button { text = "" } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary) }
                    .buttonStyle(.plain)
                    .help("Clear")
            }
        }
        .font(.callout)
        .padding(.horizontal, 10)
        .frame(width: 340, height: 28)
        .modifier(SearchFieldBackground())
        .background {
            // ⌘F jumps to search from anywhere.
            Button("") { focused = true }.keyboardShortcut("f").hidden()
        }
    }
}

/// macOS 26 already puts toolbar items in a glass capsule; older systems
/// need one drawn.
private struct SearchFieldBackground: ViewModifier {
    func body(content: Content) -> some View {
        if #available(macOS 26, *) {
            content
        } else {
            content
                .background(.regularMaterial, in: Capsule())
                .overlay(Capsule().strokeBorder(.white.opacity(0.1)))
        }
    }
}

extension View {
    /// One search field, centered in the toolbar on every page, pushed
    /// pages included.
    func searchBar(_ text: Binding<String>) -> some View {
        toolbar {
            ToolbarItem(placement: .principal) { ToolbarSearchField(text: text) }
        }
    }
}
