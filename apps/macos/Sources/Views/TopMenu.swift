import SwiftUI

/// The pages the menu leads to.
enum Tab: Hashable {
    case home, movies, shows, liveTV, collections, calendar, watchlist
    case library(String)
    case downloads, settings
}

struct TabItem: Identifiable {
    var tab: Tab
    var title: String
    var id: Tab { tab }
}

/// How far the page on show has scrolled, so the menu can turn solid over it.
@MainActor
@Observable
final class PageScrollState {
    private var pages: [(id: UUID, solid: Bool)] = []
    var solid: Bool { pages.last?.solid ?? false }

    func appeared(_ id: UUID, _ solid: Bool) {
        pages.removeAll { $0.id == id }
        pages.append((id, solid))
    }

    func left(_ id: UUID) { pages.removeAll { $0.id == id } }

    func set(_ id: UUID, _ solid: Bool) {
        guard let i = pages.firstIndex(where: { $0.id == id }), pages[i].solid != solid else { return }
        pages[i].solid = solid
    }
}

extension View {
    /// Tells the menu when a page has scrolled under it. Pages with artwork
    /// at the top let it stay clear for longer.
    func pageScroll(artwork: Bool = false) -> some View { modifier(PageScrollReport(limit: artwork ? 200 : 8)) }
}

private struct PageScrollReport: ViewModifier {
    @Environment(PageScrollState.self) private var state: PageScrollState?
    let limit: CGFloat
    @State private var id = UUID()
    @State private var solid = false

    func body(content: Content) -> some View {
        content
            .onScrollGeometryChange(for: Bool.self, of: { $0.contentOffset.y + $0.contentInsets.top > limit }) { _, on in
                solid = on
                state?.set(id, on)
            }
            .onAppear { state?.appeared(id, solid) }
            .onDisappear { state?.left(id) }
    }
}

/// The app's menu, along the top of every page and part of it.
struct TopMenu: View {
    @Environment(PageScrollState.self) private var scroll
    let items: [TabItem]
    let tab: Tab
    let searching: Bool
    let fullScreen: Bool
    @Binding var search: String
    let open: (Tab) -> Void

    static let height: CGFloat = 64

    var body: some View {
        let solid = scroll.solid
        HStack(spacing: 0) {
            Button { open(.home) } label: {
                Image("Lockup").resizable().scaledToFit().frame(height: 27)
            }
            .buttonStyle(PlainPress())
            .accessibilityLabel("Wren TV, Home")
            .padding(.trailing, 18)
            // As many pages as fit, the rest under More.
            ViewThatFits(in: .horizontal) {
                ForEach((min(2, items.count)...items.count).reversed(), id: \.self) { n in row(n) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            SearchField(text: $search)
            AccountButton(open: open).padding(.leading, 12)
        }
        // The window's buttons are at the start, except in full screen.
        .padding(.leading, fullScreen ? pageGutter : 96)
        .padding(.trailing, 28)
        .frame(height: Self.height)
        .background(alignment: .top) {
            LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.85), location: 0), .init(color: .wrenBackground.opacity(0.5), location: 0.55),
                                   .init(color: .wrenBackground.opacity(0), location: 1)], startPoint: .top, endPoint: .bottom)
                .frame(height: Self.height + 34)
                .opacity(solid ? 0 : 1)
                .allowsHitTesting(false)
        }
        // On its own, so it's the bar's height and not the longer fade's.
        .background {
            Color.wrenBackground
                .overlay(alignment: .bottom) { Rectangle().fill(.white.opacity(0.07)).frame(height: 1) }
                .opacity(solid ? 1 : 0)
        }
        .animation(.easeOut(duration: 0.2), value: solid)
    }

    private func row(_ n: Int) -> some View {
        HStack(spacing: 0) {
            ForEach(items.prefix(n)) { i in MenuTab(title: i.title, on: !searching && i.tab == tab) { open(i.tab) } }
            if n < items.count {
                let rest = Array(items.dropFirst(n))
                MenuButton(id: "more", style: { _ in PlainPress() }) {
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(rest) { i in MenuRow(i.title, selected: i.tab == tab) { open(i.tab) } }
                    }
                } label: {
                    MenuTabLabel(title: "More", on: !searching && rest.contains { $0.tab == tab }, chevron: true)
                }
            }
        }
        .fixedSize()
    }
}

private struct MenuTab: View {
    let title: String
    let on: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) { MenuTabLabel(title: title, on: on) }
            .buttonStyle(PlainPress())
            .accessibilityAddTraits(on ? .isSelected : [])
    }
}

private struct MenuTabLabel: View {
    let title: String
    let on: Bool
    var chevron = false
    @State private var hover = false

    var body: some View {
        HStack(spacing: 5) {
            // Sized as if chosen, so choosing doesn't nudge the others.
            Text(title).font(.system(size: 14, weight: .semibold)).hidden()
                .overlay { Text(title).font(.system(size: 14, weight: on ? .semibold : .medium)).fixedSize() }
            if chevron { Image(systemName: "chevron.down").font(.system(size: 9, weight: .bold)) }
        }
        .foregroundStyle(Color.wrenCream.opacity(on || hover ? 1 : 0.72))
        .padding(.horizontal, 12)
        .frame(height: 38)
        .overlay(alignment: .bottom) {
            Capsule().fill(Color.wrenEmber).frame(height: 2).padding(.horizontal, 12).opacity(on ? 1 : 0)
        }
        .contentShape(Rectangle())
        .onHover { hover = $0 }
        .animation(.wren(0.15), value: hover)
        .animation(.wren(0.25), value: on)
    }
}

/// Search, at the end of the menu.
struct SearchField: View {
    @Binding var text: String
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 7) {
            Image(systemName: "magnifyingglass").font(.system(size: 12, weight: .semibold)).foregroundStyle(Color.wrenMuted)
            TextField("Search", text: $text, prompt: Text("Search").foregroundStyle(Color.wrenMuted))
                .textFieldStyle(.plain)
                .focused($focused)
                .onExitCommand { text = ""; focused = false }
            if !text.isEmpty {
                Button { text = "" } label: { Image(systemName: "xmark.circle.fill").foregroundStyle(Color.wrenMuted) }
                    .buttonStyle(.plain).handPointer()
                    .accessibilityLabel("Clear")
            }
        }
        .font(.system(size: 13))
        .padding(.horizontal, 12)
        .frame(width: 220, height: 32)
        .background(Color.wrenBackground.opacity(0.72), in: Capsule())
        .overlay(Capsule().strokeBorder(.white.opacity(focused ? 0.35 : 0.12)))
        .contentShape(Capsule())
        .onTapGesture { focused = true }
        .background {
            // ⌘F jumps to search from anywhere.
            Button("") { focused = true }.keyboardShortcut("f").hidden()
        }
    }
}

// MARK: The account

/// The viewer's initial, which opens everything about them.
private struct AccountButton: View {
    @Environment(AppState.self) private var state
    @Environment(\.menus) private var menus
    let open: (Tab) -> Void

    var body: some View {
        let on = menus?.open?.id == "account"
        MenuButton(id: "account", minWidth: 286, style: { _ in PlainPress() }) {
            AccountMenu(open: open)
        } label: {
            ViewerFace(size: 34)
                .overlay(Circle().strokeBorder(Color.wrenCream, lineWidth: 2).padding(-4).opacity(on ? 1 : 0))
                .overlay(alignment: .topTrailing) {
                    // Something is downloading.
                    if state.downloads.items.contains(where: \.active) {
                        Circle().fill(Color.wrenCream).frame(width: 9, height: 9).overlay(Circle().strokeBorder(Color.wrenBackground, lineWidth: 2))
                    }
                }
        }
        .accessibilityLabel("Account")
    }
}

struct Avatar: View {
    let name: String
    let size: CGFloat

    var body: some View {
        Text(name.first.map { String($0).uppercased() } ?? "?")
            .font(.heading(size: size * 0.44)).foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(Color.wrenEmber, in: Circle())
            .accessibilityHidden(true)
    }
}

private struct AccountMenu: View {
    @Environment(AppState.self) private var state
    @Environment(\.menus) private var menus
    @Environment(\.openURL) private var openURL
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue
    let open: (Tab) -> Void
    @State private var part = ""
    @State private var prefs: UserPrefs?

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            switch part {
            case "size":
                MenuRow("Poster size", symbol: "chevron.left", keepsOpen: true) { part = "" }
                MenuDivider()
                ForEach(PosterSize.allCases) { s in
                    MenuRow(s.label, selected: posterSize == s.rawValue) {
                        posterSize = s.rawValue
                        save { $0.posterSize = s.rawValue }
                    }
                }
            case "subs":
                MenuRow("Subtitles", symbol: "chevron.left", keepsOpen: true) { part = "" }
                MenuDivider()
                ForEach([("", "Off")] + Languages.all, id: \.0) { l in
                    MenuRow(l.1, selected: (prefs?.subtitleLanguage ?? "") == l.0) { save { $0.subtitleLanguage = l.0 } }
                }
            default: main
            }
        }
        .padding(4)
        .frame(width: 274)
        .task { prefs = try? await state.api?.prefs() }
    }

    private var main: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 12) {
                ViewerFace(size: 50)
                VStack(alignment: .leading, spacing: 1) {
                    Text(state.viewerName).font(.heading(size: 17)).lineLimit(1)
                    Text(role).font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted)
                }
            }
            .padding(.horizontal, 8).padding(.top, 8).padding(.bottom, 6)
            MenuDivider()
            if !state.profiles.list.isEmpty {
                ProfileSwitchRow { menus?.close() }
                MenuDivider()
                if let me = state.profile, !me.kids {
                    MenuRow(me.main ? "Manage profiles" : "Edit my profile", symbol: "pencil") { state.profiles.page = me.main ? .manage : .edit(me.id) }
                    MenuDivider()
                }
            }
            MenuRow("Watchlist", symbol: "bookmark") { open(.watchlist) }
            if showsDownloads {
                let n = state.downloads.items.filter(\.active).count
                MenuRow("Downloads", symbol: "arrow.down.circle", trailing: n > 0 ? "\(n) now" : nil) { open(.downloads) }
            }
            if !state.isKids { grownUps }
        }
        .task { await state.refreshProfiles() }
    }

    /// What a kids' profile goes without.
    @ViewBuilder
    private var grownUps: some View {
        Group {
            MenuRow("Settings", symbol: "gearshape") { open(.settings) }
            MenuDivider()
            MenuRow("Poster size", symbol: "rectangle.grid.2x2", trailing: "\(PosterSize(rawValue: posterSize)?.label ?? "Medium")  ›", keepsOpen: true) { part = "size" }
            MenuRow("Subtitles", symbol: "captions.bubble", trailing: "\(subtitles)  ›", keepsOpen: true) { part = "subs" }
            MenuDivider()
            MenuHeading("Server")
            HStack {
                VStack(alignment: .leading, spacing: 1) {
                    Text(state.server?.name ?? "").font(.system(size: 13.5, weight: .medium)).lineLimit(1)
                    Text("Connected").font(.system(size: 12)).foregroundStyle(Color.wrenMuted)
                }
                Spacer()
                Image(systemName: "checkmark").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenEmber)
            }
            .padding(.horizontal, 10).padding(.vertical, 6)
            if state.account != nil { MenuRow("Switch server", symbol: "server.rack") { state.switchServer() } }
            if state.isAdmin, let url = state.api?.baseURL { MenuRow("Manage server", symbol: "arrow.up.right.square") { openURL(url) } }
            MenuDivider()
            MenuRow("Sign out", symbol: "rectangle.portrait.and.arrow.right") { state.signOut() }
            Text("Wren TV for Mac").font(.system(size: 11.5)).foregroundStyle(Color.wrenFaint).padding(.horizontal, 10).padding(.top, 8).padding(.bottom, 5)
        }
    }

    private var showsDownloads: Bool { !state.downloads.items.isEmpty || state.limits?.canDownload == true }

    private var role: String {
        guard let u = state.user else { return "" }
        let role = u.role == "owner" ? "Owner" : state.isAdmin ? "Admin" : nil
        guard let p = state.profile else { return role ?? "Member" }
        if p.kids { return "Kids’ profile" }
        return ([p.main ? "Main profile" : "Profile"] + [role].compactMap { $0 }).joined(separator: " · ")
    }

    private var subtitles: String {
        guard let p = prefs else { return "" }
        return p.subtitleLanguage.flatMap { $0.isEmpty ? nil : languageName($0) } ?? "Off"
    }

    private func save(_ change: (inout UserPrefs) -> Void) {
        guard var p = prefs, let api = state.api else { return }
        change(&p)
        prefs = p
        Task { _ = try? await api.setPrefs(p) }
    }
}

/// The languages the server understands, by their names here.
enum Languages {
    static let codes = ["en", "es", "fr", "de", "it", "pt", "ja", "ko", "zh", "hi", "ru", "ar", "nl", "sv", "no", "da", "fi",
                        "pl", "tr", "el", "he", "th", "vi", "id", "cs", "hu", "ro", "uk", "ta", "te", "tl", "fa"]
    static let all: [(String, String)] = codes.map { ($0, languageName($0)) }.sorted { $0.1.localizedCaseInsensitiveCompare($1.1) == .orderedAscending }
}
