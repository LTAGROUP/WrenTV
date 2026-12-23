import SwiftUI

enum SidebarItem: Hashable {
    case home, movies, shows, liveTV, collections, calendar, watchlist
    case library(String)
    case downloads, settings
}

struct MainView: View {
    @Environment(AppState.self) private var state
    @State private var selection: SidebarItem? = .home
    @State private var path = NavigationPath()
    /// The window while it fills the screen.
    @State private var fullScreenWindow: NSWindow?
    private var fullScreen: Bool { fullScreenWindow != nil }
    @State private var columns = NavigationSplitViewVisibility.automatic
    @State private var search = ""
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    var body: some View {
        NavigationSplitView(columnVisibility: $columns) {
            Sidebar(groups: [SidebarGroup(id: "main", rows: rows)], bottom: bottom, selection: $selection,
                    fullScreenWindow: fullScreenWindow)
                .navigationSplitViewColumnWidth(min: 200, ideal: 220)
        } detail: {
            NavigationStack(path: $path) {
                content
                    .pageChrome($search, fullScreen: fullScreen, back: back)
                    .navigationDestination(for: Item.self) { ItemDetailView(itemId: $0.id, seed: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: ItemIDRoute.self) { ItemDetailView(itemId: $0.id).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: WrenCollection.self) { CollectionDetailView(seed: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: GenreRoute.self) { GenreItemsView(route: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: StreamTitleRoute.self) { StreamTitleView(route: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: PersonRoute.self) { PersonView(route: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: StudioRoute.self) { StudioView(route: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: HubRoute.self) { HubView(route: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: LayoutsRoute.self) { _ in LayoutsView().pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: LayoutEditorRoute.self) { LayoutEditorView(route: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: Library.self) { LibraryView(library: $0).pageChrome($search, fullScreen: fullScreen, back: back) }
                    .navigationDestination(for: CatalogRoute.self) { CatalogView(type: $0.type).pageChrome($search, fullScreen: fullScreen, back: back) }
            }
            // Card sizes are read as pages draw, so a new size redraws them.
            .id(posterSize)
        }
        .onChange(of: selection) {
            path = NavigationPath()
            search = ""
        }
        .onChange(of: search) { if !search.isEmpty { path = NavigationPath() } }
        .toolbar(fullScreen ? .hidden : .automatic, for: .windowToolbar)
        // macOS would draw the toolbar on a grey bar in full screen, so search
        // floats over the pages there. One field for all of them keeps the
        // cursor in it when typing closes an open page.
        .topBar(alignment: .trailing) {
            if fullScreen { SearchField(text: $search).padding(.trailing, 8) }
        }
        .background(FullScreenReader(window: $fullScreenWindow))
        // The button that brings a hidden menu back isn't there in full screen.
        .onChange(of: fullScreen) { if fullScreen { columns = .all } }
    }

    /// Closes the page on top; nil on a menu page.
    private var back: (() -> Void)? { path.isEmpty ? nil : { path.removeLast() } }

    /// The same pages in the same order as every Wren TV app.
    private var rows: [SidebarGroup.Row] {
        typealias Row = SidebarGroup.Row
        var out = [Row(item: .home, title: "Home", symbol: "house")]
        if state.canStream {
            // Everything plays, so there are no libraries to pick from: just
            // movies and shows.
            out.append(Row(item: .movies, title: "Movies", symbol: "film"))
            out.append(Row(item: .shows, title: "TV Shows", symbol: "tv"))
        } else {
            out += state.libraries.map { Row(item: .library($0.id), title: $0.name, symbol: $0.symbol) }
        }
        if state.server?.liveTv == true {
            out.append(Row(item: .liveTV, title: "Live TV", symbol: "antenna.radiowaves.left.and.right"))
        }
        out.append(Row(item: .collections, title: "Collections", symbol: "square.stack"))
        if state.canStream || state.libraries.contains(where: { $0.type == "shows" }) {
            out.append(Row(item: .calendar, title: "Calendar", symbol: "calendar"))
        }
        out.append(Row(item: .watchlist, title: "Watchlist", symbol: "bookmark"))
        return out
    }

    private var bottom: [SidebarGroup.Row] {
        var out: [SidebarGroup.Row] = []
        if !state.downloads.items.isEmpty || state.limits?.canDownload == true {
            out.append(.init(item: .downloads, title: "Downloads", symbol: "arrow.down.circle",
                             badge: state.downloads.items.filter(\.active).count))
        }
        out.append(.init(item: .settings, title: "Settings", symbol: "gearshape"))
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
        case .library(let id):
            if let lib = state.libraries.first(where: { $0.id == id }) {
                LayoutPageView(scope: "library:\(lib.id)", title: lib.name, label: lib.name, browseAll: lib) { LibraryView(library: lib) }
                    .id(lib.id)
            }
        case .downloads: DownloadsView()
        case .settings: SettingsPage()
        }
    }
}

/// Search, floating over the top right of every page.
struct SearchField: View {
    @Binding var text: String
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 7) {
            Image(systemName: "magnifyingglass").foregroundStyle(Color.wrenMuted)
            TextField("Search", text: $text, prompt: Text("Search movies and shows").foregroundStyle(Color.wrenMuted))
                .textFieldStyle(.plain)
                .focused($focused)
                .onExitCommand { text = ""; focused = false }
            if !text.isEmpty {
                Button { text = "" } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(Color.wrenMuted) }
                    .buttonStyle(.plain)
                    .help("Clear")
            }
        }
        .font(.callout)
        .padding(.horizontal, 12)
        .frame(width: 260, height: 32)
        .background(Color.wrenBackground.opacity(0.72), in: Capsule())
        .overlay(Capsule().strokeBorder(.white.opacity(focused ? 0.35 : 0.12)))
        .background {
            // ⌘F jumps to search from anywhere.
            Button("") { focused = true }.keyboardShortcut("f").hidden()
        }
    }
}

/// The way back in full screen, where there's no toolbar to hold one.
private struct BackButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: "chevron.left").font(.body.weight(.semibold))
                .frame(width: 32, height: 32)
                .background(Color.wrenBackground.opacity(0.72), in: Circle())
                .overlay(Circle().strokeBorder(.white.opacity(0.12)))
                .contentShape(Circle())
        }
        .buttonStyle(.plain)
        .keyboardShortcut("[")
        .help("Back")
        .accessibilityLabel("Back")
    }
}

private struct PageChrome: ViewModifier {
    @Binding var search: String
    let fullScreen: Bool
    let back: (() -> Void)?

    func body(content: Content) -> some View {
        content
            .topBar(alignment: .leading) {
                if fullScreen, let back { BackButton(action: back).padding(.leading, 8) }
            }
            .background(Color.wrenBackground.ignoresSafeArea())
            .toolbar { field }
            .toolbar(removing: .title)
            .toolbar(fullScreen ? .hidden : .automatic, for: .windowToolbar)
            .toolbarBackground(.hidden, for: .windowToolbar)
    }

    @ToolbarContentBuilder
    private var field: some ToolbarContent {
        // The field draws its own capsule; macOS 26 would add a glass one.
        if #available(macOS 26, *) {
            ToolbarSpacer(.flexible)
            ToolbarItem { SearchField(text: $search) }.sharedBackgroundVisibility(.hidden)
        } else {
            ToolbarItem { Spacer() }
            ToolbarItem { SearchField(text: $search) }
        }
    }
}

/// Says when the window it's in enters or leaves full screen.
private struct FullScreenReader: NSViewRepresentable {
    @Binding var window: NSWindow?

    func makeNSView(context: Context) -> Reader { Reader() }

    func updateNSView(_ view: Reader, context: Context) {
        view.changed = { if window !== $0 { window = $0 } }
    }

    final class Reader: NSView {
        var changed: (NSWindow?) -> Void = { _ in }

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            let center = NotificationCenter.default
            center.removeObserver(self)
            guard let window else { return }
            center.addObserver(self, selector: #selector(entered), name: NSWindow.willEnterFullScreenNotification, object: window)
            center.addObserver(self, selector: #selector(filled), name: NSWindow.didEnterFullScreenNotification, object: window)
            center.addObserver(self, selector: #selector(left), name: NSWindow.willExitFullScreenNotification, object: window)
            // A window can be reopened already in full screen.
            if window.styleMask.contains(.fullScreen) { DispatchQueue.main.async { self.changed(window); self.filled() } }
        }

        @objc private func entered() { changed(window) }
        /// macOS moves the title bar to a window of its own, which stays over
        /// the top of the page unseen and would take every click there.
        @objc private func filled() {
            guard let strip = window?.standardWindowButton(.closeButton)?.window, strip !== window else { return }
            strip.ignoresMouseEvents = true
        }

        @objc private func left() { changed(nil) }
    }
}

extension View {
    /// Puts controls where a window's toolbar has them: at the very top. In
    /// full screen macOS keeps that strip clear even with the toolbar hidden.
    func topBar(alignment: HorizontalAlignment, @ViewBuilder _ controls: () -> some View) -> some View {
        overlay {
            controls()
                .frame(height: 52)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: Alignment(horizontal: alignment, vertical: .top))
                .ignoresSafeArea(.container, edges: .top)
        }
    }

    /// What every page shares: the app's background to the window's top
    /// edge, no title bar over it, and search.
    func pageChrome(_ search: Binding<String>, fullScreen: Bool, back: (() -> Void)?) -> some View {
        modifier(PageChrome(search: search, fullScreen: fullScreen, back: back))
    }
}

/// The name at the top of a page that has no artwork, with its controls
/// under it.
struct PageHeader<Controls: View>: View {
    let title: String
    var subtitle: String?
    @ViewBuilder var controls: Controls

    init(_ title: String, subtitle: String? = nil, @ViewBuilder controls: () -> Controls = { EmptyView() }) {
        self.title = title
        self.subtitle = subtitle
        self.controls = controls()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack(alignment: .firstTextBaseline, spacing: 10) {
                Text(title).font(.heading(size: 30)).foregroundStyle(Color.wrenText)
                if let subtitle, !subtitle.isEmpty { Text(subtitle).font(.callout).foregroundStyle(Color.wrenMuted) }
            }
            HStack(spacing: 8) { controls }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
