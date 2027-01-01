import SwiftUI

/// Every page, under the menu.
struct MainView: View {
    @Environment(AppState.self) private var state
    @State private var tab = Tab.home
    @State private var path = NavigationPath()
    @State private var search = ""
    @State private var fullScreen = false
    @State private var menus = MenuHost()
    @State private var scroll = PageScrollState()
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    var body: some View {
        let _ = menus.depth = path.count
        NavigationStack(path: $path) {
            root.pageChrome(sub: false)
                .navigationDestination(for: Item.self) { ItemDetailView(itemId: $0.id, seed: $0).pageChrome() }
                .navigationDestination(for: ItemIDRoute.self) { ItemDetailView(itemId: $0.id).pageChrome() }
                .navigationDestination(for: WrenCollection.self) { CollectionDetailView(seed: $0).pageChrome() }
                .navigationDestination(for: GenreRoute.self) { GenreItemsView(route: $0).pageChrome() }
                .navigationDestination(for: StreamTitleRoute.self) { StreamTitleView(route: $0).pageChrome() }
                .navigationDestination(for: PersonRoute.self) { PersonView(route: $0).pageChrome() }
                .navigationDestination(for: StudioRoute.self) { StudioView(route: $0).pageChrome() }
                .navigationDestination(for: HubRoute.self) { HubView(route: $0).pageChrome() }
                .navigationDestination(for: LayoutsRoute.self) { _ in LayoutsView().pageChrome() }
                .navigationDestination(for: CatalogsRoute.self) { _ in MyCatalogsView().pageChrome() }
                .navigationDestination(for: LayoutEditorRoute.self) { LayoutEditorView(route: $0).pageChrome() }
                .navigationDestination(for: Library.self) { LibraryView(library: $0).pageChrome() }
                .navigationDestination(for: WatchlistRoute.self) { WatchlistGridView(route: $0).pageChrome() }
                .navigationDestination(for: CatalogRoute.self) { CatalogView(route: $0).pageChrome() }
        }
        // Card sizes are read as pages draw, so a new size redraws them.
        .id(posterSize)
        .ignoresSafeArea(.container, edges: .top)
        .overlay(alignment: .top) {
            VStack(alignment: .leading, spacing: 8) {
                TopMenu(items: items, tab: tab, searching: !search.isEmpty, fullScreen: fullScreen, search: $search, open: go)
                if !path.isEmpty {
                    Button { back() } label: { Image(systemName: "chevron.left") }
                        .buttonStyle(BackStyle())
                        .keyboardShortcut("[")
                        .help("Back")
                        .accessibilityLabel("Back")
                        .padding(.leading, 28)
                        .transition(.opacity)
                }
            }
            .ignoresSafeArea(.container, edges: .top)
            .animation(.wren(0.2), value: path.isEmpty)
        }
        .overlay { ToastLayer() }
        .menuHost(menus)
        .environment(scroll)
        .sheet(item: Bindable(state).collecting) { CollectSheet(item: $0) }
        .background {
            KeyCatcher { e in
                guard e.keyCode == Key.escape, state.playing == nil, state.live == nil, state.profiles.page == nil else { return false }
                if menus.open != nil { menus.close(); return true }
                guard !path.isEmpty else { return false }
                back()
                return true
            }
            .frame(width: 0, height: 0)
        }
        .background(FullScreenReader(on: $fullScreen))
        .onChange(of: search) { if !search.isEmpty { path = NavigationPath() } }
        .onChange(of: state.playing != nil || state.live != nil, initial: true) { _, on in
            menus.covered = on
            menus.close()
        }
        .onAppear { menus.go = { path.append($0) } }
    }

    private func back() { if !path.isEmpty { path.removeLast() } }

    private func go(_ t: Tab) {
        tab = t
        path = NavigationPath()
        search = ""
    }

    /// The same pages in the same order as every Wren TV app.
    private var items: [TabItem] {
        var out = [TabItem(tab: .home, title: "Home")]
        if state.canStream {
            // Everything plays, so there are no libraries to pick from: just
            // movies and shows.
            out += [TabItem(tab: .movies, title: "Movies"), TabItem(tab: .shows, title: "TV Shows")]
        } else {
            out += state.libraries.map { TabItem(tab: .library($0.id), title: $0.name) }
        }
        if state.server?.liveTv == true, !state.isKids { out.append(TabItem(tab: .liveTV, title: "Live TV")) }
        out.append(TabItem(tab: .collections, title: "Collections"))
        if state.canStream || state.libraries.contains(where: { $0.type == "shows" }) { out.append(TabItem(tab: .calendar, title: "Calendar")) }
        out.append(TabItem(tab: .watchlist, title: "Watchlist"))
        return out
    }

    @ViewBuilder
    private var root: some View {
        if !search.isEmpty {
            SearchView(query: search)
        } else {
            switch tab {
            case .home: LayoutPageView(scope: "home", title: "Home") { HomeView() }
            case .watchlist: WatchlistView()
            case .liveTV: LiveTVView()
            case .collections: CollectionsView()
            case .calendar: CalendarView()
            case .movies:
                LayoutPageView(scope: "movies", title: "Movies", browse: .catalog("movie")) { CatalogView(route: CatalogRoute(type: "movie")) }
                    .id(tab)
            case .shows:
                LayoutPageView(scope: "shows", title: "TV Shows", browse: .catalog("show")) { CatalogView(route: CatalogRoute(type: "show")) }
                    .id(tab)
            case .library(let id):
                if let lib = state.libraries.first(where: { $0.id == id }) {
                    LayoutPageView(scope: "library:\(lib.id)", title: lib.name, browse: .library(lib)) { LibraryView(library: lib) }
                        .id(lib.id)
                }
            case .downloads: DownloadsView()
            case .settings: SettingsPage()
            }
        }
    }
}

/// The way back, on every page opened from another.
struct BackStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 15, weight: .semibold)).foregroundStyle(Color.wrenCream)
            .frame(width: 40, height: 40)
            .background(Color.wrenBackground.opacity(0.72), in: Circle())
            .overlay(Circle().strokeBorder(.white.opacity(0.12)))
            .contentShape(Circle())
            .scaleEffect(configuration.isPressed ? 0.94 : 1)
            .animation(.wren(0.15), value: configuration.isPressed)
            .handPointer()
    }
}

/// Says whether the window it's in fills the screen.
private struct FullScreenReader: NSViewRepresentable {
    @Binding var on: Bool

    func makeNSView(context: Context) -> Reader { Reader() }
    func updateNSView(_ view: Reader, context: Context) { view.changed = { if on != $0 { on = $0 } } }

    final class Reader: NSView {
        var changed: (Bool) -> Void = { _ in }
        private var monitors: [Any] = []

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            stop()
            let center = NotificationCenter.default
            center.removeObserver(self)
            guard let window else { return }
            center.addObserver(self, selector: #selector(entered), name: NSWindow.willEnterFullScreenNotification, object: window)
            center.addObserver(self, selector: #selector(filled), name: NSWindow.didEnterFullScreenNotification, object: window)
            center.addObserver(self, selector: #selector(left), name: NSWindow.willExitFullScreenNotification, object: window)
            // A window can be reopened already in full screen.
            if window.styleMask.contains(.fullScreen) { DispatchQueue.main.async { self.changed(true); self.filled() } }
        }

        @objc private func entered() { changed(true) }
        /// macOS moves the title bar to a window of its own, which stays over
        /// the top of the page unseen and would take every click there. It's
        /// brought out by the pointer reaching the top of the screen, so it
        /// takes clicks from then until the pointer has gone back below it.
        @objc private func filled() {
            stop()
            guard let strip else { return }
            strip.ignoresMouseEvents = true
            let moves: NSEvent.EventTypeMask = [.mouseMoved, .leftMouseDragged]
            // The menu bar's own moves only reach the second.
            let own = NSEvent.addLocalMonitorForEvents(matching: moves) { [weak self] e in
                self?.pointer(at: e.window?.convertPoint(toScreen: e.locationInWindow) ?? NSEvent.mouseLocation)
                return e
            }
            let others = NSEvent.addGlobalMonitorForEvents(matching: moves) { [weak self] _ in self?.pointer(at: NSEvent.mouseLocation) }
            monitors = [own, others].compactMap { $0 }
        }

        private var strip: NSWindow? {
            guard let s = window?.standardWindowButton(.closeButton)?.window, s !== window else { return nil }
            return s
        }

        private func pointer(at p: NSPoint) {
            guard let strip, let screen = window?.screen, screen.frame.insetBy(dx: 0, dy: -2).contains(p) else { return }
            let down = screen.frame.maxY - p.y
            if down <= max(screen.safeAreaInsets.top, 3) {
                strip.ignoresMouseEvents = false
            } else if down > (NSApp.mainMenu?.menuBarHeight ?? 24) + 44 {
                strip.ignoresMouseEvents = true
            }
        }

        private func stop() {
            monitors.forEach(NSEvent.removeMonitor)
            monitors = []
        }

        @objc private func left() {
            stop()
            strip?.ignoresMouseEvents = false
            changed(false)
        }
    }
}

extension EnvironmentValues {
    /// Opened from another page, so there's a Back button at the top left.
    @Entry var subPage = false
}

extension View {
    /// What every page shares: the app's background to the window's edges,
    /// and nothing of the system's over it.
    func pageChrome(sub: Bool = true) -> some View {
        frame(maxWidth: .infinity, maxHeight: .infinity)
            .environment(\.subPage, sub)
            .modifier(PageDepth(sub: sub))
            .background(Color.wrenBackground.ignoresSafeArea())
            .ignoresSafeArea(.container, edges: .top)
            .navigationBarBackButtonHidden()
            .toolbar(removing: .title)
    }

    /// Room at the top of a page for the menu, and Back under it.
    func underMenu() -> some View { modifier(UnderMenu()) }
}

/// Tells a page's cards which page they're on, so a right click finds only
/// those on the one in front.
private struct PageDepth: ViewModifier {
    @Environment(\.menus) private var menus
    let sub: Bool
    @State private var own = Own()

    /// Set once, as the page is made: pages opened over it later don't move it.
    private final class Own { var depth: Int? }

    func body(content: Content) -> some View {
        content.environment(\.pageDepth, depth)
    }

    private var depth: Int {
        guard sub else { return 0 }
        if let d = own.depth { return d }
        own.depth = menus?.depth
        return own.depth ?? 0
    }
}

private struct UnderMenu: ViewModifier {
    @Environment(\.subPage) private var sub
    func body(content: Content) -> some View { content.padding(.top, sub ? 128 : 104) }
}

/// A page's faint artwork, behind its heading.
struct HeaderArt: View {
    @Environment(AppState.self) private var state
    let path: String?

    var body: some View {
        RemoteImage(url: state.api?.imageURL(path, size: "w780"))
            .frame(height: 420)
            .frame(maxWidth: .infinity)
            .clipped()
            .blur(radius: 26, opaque: true)
            .opacity(path == nil ? 0 : 0.3)
            .mask(LinearGradient(colors: [.black, .clear], startPoint: .top, endPoint: .bottom))
            .frame(maxHeight: .infinity, alignment: .top)
            .ignoresSafeArea()
            .allowsHitTesting(false)
            .animation(.easeOut(duration: 0.4), value: path)
    }
}

/// The name at the top of a page that has no hero, with its controls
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
        VStack(alignment: .leading, spacing: 16) {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                Text(title).font(.heading(size: 34)).foregroundStyle(Color.wrenText)
                if let subtitle, !subtitle.isEmpty { Text(subtitle).font(.system(size: 14)).foregroundStyle(Color.wrenMuted) }
            }
            if Controls.self != EmptyView.self { HStack(spacing: 8) { controls } }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
