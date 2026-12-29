import SwiftUI

/// The pages in the menu along the top.
enum Tab: Hashable {
    case search, home, movies, shows, library(String), live, collections, calendar, watchlist, settings
}

/// What the page tells the menu over it, and the other way round.
@MainActor
@Observable
final class Chrome {
    /// The page is at its top, where the menu is part of it.
    var atTop = true
    /// The menu has the remote.
    var inMenu = false
    /// Back was pressed on a page, wherever it was: the menu shows, to take the remote.
    var calling = false
    /// The remote is meant to land on the page, not the menu: at the start.
    var landing = true
    /// Counts the times the menu took the remote, for pages to go back to their top.
    var toTop = 0
}

extension View {
    /// Tells the menu when this scroll view has left its top, and goes back there with the menu.
    func reportsScroll() -> some View { modifier(ScrollReport()) }
}

private struct ScrollReport: ViewModifier {
    @Environment(Chrome.self) private var chrome: Chrome?
    @State private var position = ScrollPosition(edge: .top)

    func body(content: Content) -> some View {
        content
            .scrollPosition($position)
            .onScrollGeometryChange(for: Bool.self) { $0.contentOffset.y + $0.contentInsets.top < 30 } action: { _, top in chrome?.atTop = top }
            .onChange(of: chrome?.toTop) { withAnimation(.wren(0.3)) { position.scrollTo(edge: .top) } }
            .onAppear { chrome?.atTop = true }
    }
}

/// The app's menu, along the top of every page and part of it, as on the Mac.
struct TopMenu: View {
    @Environment(AppState.self) private var state
    @Environment(Chrome.self) private var chrome
    @Environment(Menus.self) private var menus
    static let height: CGFloat = 168
    @Binding var tab: Tab
    let select: (Tab) -> Void
    @FocusState private var focus: Spot?
    /// Something here really has the remote, rather than having been asked to take it.
    @State private var held = false
    /// A menu opened from here has the remote.
    @State private var away = false
    /// Counts the tries at taking the remote from a page.
    @State private var pull = 0

    private enum Spot: Hashable { case tab(Tab), account }

    static func tabs(_ state: AppState) -> [(Tab, String)] {
        var t: [(Tab, String)] = [(.home, "Home")]
        if state.canStream {
            // Everything plays, so there are no libraries to pick from: just movies and shows.
            t += [(.movies, "Movies"), (.shows, "TV Shows")]
        } else {
            t += state.libraries.map { (.library($0.id), $0.name) }
        }
        if state.server?.liveTv == true, !state.isKids { t.append((.live, "Live TV")) }
        t.append((.collections, "Collections"))
        if !state.isKids, state.canStream || state.libraries.contains(where: { $0.type == "shows" }) { t.append((.calendar, "Calendar")) }
        t.append((.watchlist, "Watchlist"))
        return t
    }

    var body: some View {
        let current: Spot = tab == .settings ? .account : .tab(tab)
        HStack(spacing: 0) {
            Image("Lockup").resizable().scaledToFit().frame(height: 54).padding(.trailing, 26).accessibilityHidden(true)
            item(.tab(.search), name: "Search") { on in
                let here = tab == .search
                Image(systemName: "magnifyingglass").font(.ui(34, .semibold))
                    .foregroundStyle(on ? Color.wrenInk : here ? .wrenEmberText : .wrenCream.opacity(0.85))
                    .frame(width: 76, height: 76)
                    .background(on ? Color.wrenCream : here ? .wrenEmber.opacity(0.22) : .clear, in: Circle())
            } action: { select(.search) }
            .padding(.trailing, 8)
            // Many libraries don't all fit: the row scrolls to the one with the remote.
            ScrollView(.horizontal) {
                HStack(spacing: 0) {
                    ForEach(Self.tabs(state), id: \.0) { t, title in
                        item(.tab(t), name: title) { MenuTab(title: title, on: tab == t, focused: $0) } action: { select(t) }
                    }
                }
            }
            .scrollIndicators(.hidden)
            .scrollClipDisabled()
            item(.account, name: "Account") { on in
                ViewerFace(size: 68).padding(10).overlay(Circle().strokeBorder(on ? Color.wrenCream : .clear, lineWidth: 5))
            } action: {
                menus.show(CGRect(x: 1700, y: 20, width: 124, height: 106), width: 640) { AccountMenu(select: select) }
            }
            .padding(.leading, 20)
        }
        .padding(.horizontal, TV.gutter)
        .padding(.top, 28)
        .frame(height: Self.height, alignment: .top)
        .background {
            LinearGradient(stops: [.init(color: .wrenBackground.opacity(0.85), location: 0), .init(color: .wrenBackground.opacity(0.5), location: 0.55), .init(color: .wrenBackground.opacity(0), location: 1)],
                           startPoint: .top, endPoint: .bottom).allowsHitTesting(false)
        }
        .focusSection()
        .defaultFocus($focus, current, priority: .userInitiated)
        .onChange(of: focus) { old, new in
            chrome.inMenu = new != nil
            if new == nil { away = menus.open != nil }
            guard new != nil, old == nil else { return }
            // Back from the account menu, not up from the page.
            if away { away = false; return }
            chrome.toTop += 1
            // Coming up from the page lands on its own name, whichever is nearest.
            if new != current { focus = current }
        }
        .task {
            // Made by Back on a page, to take the remote from it.
            guard chrome.calling else { return }
            for _ in 0..<20 where !held {
                try? await Task.sleep(for: .milliseconds(50))
                pull += 1
            }
            chrome.calling = false
        }
        .onExitCommand(perform: tab == .home ? nil : { select(.home); focus = .tab(.home) })
    }

    private func item(_ s: Spot, name: String, @ViewBuilder label: @escaping (Bool) -> some View, action: @escaping () -> Void) -> some View {
        let here = s == (tab == .settings ? .account : .tab(tab))
        return Press(grow: s == .account || s == .tab(.search) ? 1.06 : 1, name: name, first: here && chrome.calling, pull: here ? pull : 0, onFocus: { held = $0 }, action: action, label: label).focused($focus, equals: s)
    }
}

private struct MenuTab: View {
    let title: String
    let on: Bool
    let focused: Bool

    var body: some View {
        // Sized as if chosen, so choosing doesn't nudge the others.
        Text(title).font(.ui(30, .semibold)).opacity(0)
            .overlay {
                Text(title).font(.ui(30, on || focused ? .semibold : .medium))
                    .foregroundStyle(focused ? Color.wrenInk : .wrenCream.opacity(on ? 1 : 0.72))
            }
            .fixedSize()
            .overlay(alignment: .bottom) { if on { Capsule().fill(Color.wrenEmber).frame(height: 4).offset(y: focused ? 10 : 16) } }
            .padding(.horizontal, 22).frame(height: 76)
            .background(focused ? Color.wrenCream : .clear, in: RoundedRectangle(cornerRadius: 20, style: .continuous))
            .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// Everything about whoever is watching.
private struct AccountMenu: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    let select: (Tab) -> Void
    @State private var part = ""
    @State private var prefs: UserPrefs?
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            switch part {
            case "size":
                MenuRow("Poster size", symbol: "chevron.left", stays: true) { part = "" }
                MenuDivider()
                ForEach(PosterSize.allCases) { s in MenuRow(s.label, selected: posterSize == s.rawValue) { state.setPosterSize(s) } }
            case "subs":
                MenuRow("Subtitles", symbol: "chevron.left", stays: true) { part = "" }
                MenuDivider()
                let now = prefs?.subtitleLanguage ?? ""
                ForEach([("", "Off")] + ViewerLanguage.all, id: \.0) { code, name in
                    MenuRow(name, selected: code == now) {
                        guard var p = prefs else { return }
                        p.subtitleLanguage = code
                        Task { do { _ = try await state.api?.setPrefs(p) } catch { state.say(error.localizedDescription) } }
                    }
                }
            default: main
            }
        }
        .id(part)
        .onChange(of: part) { menus.back = part.isEmpty ? nil : { part = "" } }
        .task {
            prefs = try? await state.api?.prefs()
            await state.refreshProfiles()
        }
    }

    @ViewBuilder private var main: some View {
        let me = state.profile
        HStack(spacing: 24) {
            ViewerFace(size: 84)
            VStack(alignment: .leading, spacing: 4) {
                Text(state.viewerName).font(.heading(size: 36)).lineLimit(1)
                Text(role).font(.ui(26)).foregroundStyle(Color.wrenMuted).lineLimit(1)
            }
        }
        .padding(.horizontal, 20).padding(.top, 10).padding(.bottom, 6)
        MenuDivider()
        if !state.profiles.list.isEmpty {
            SwitchRow().padding(.bottom, 8)
            if let me, !me.kids {
                MenuRow(me.main ? "Manage profiles" : "Edit my profile", symbol: "pencil") { state.profiles.page = me.main ? .manage : .edit(me.id) }
            }
        }
        MenuRow("Watchlist", symbol: "bookmark", first: state.profiles.list.isEmpty) { select(.watchlist) }
        // What a kids' profile goes without.
        if !state.isKids {
            MenuRow("Settings", symbol: "gearshape") { select(.settings) }
            MenuDivider()
            MenuRow("Poster size", symbol: "square.grid.2x2", trailing: "\(PosterSize(rawValue: posterSize)?.label ?? "Medium")  ›", stays: true) { part = "size" }
            MenuRow("Subtitles", symbol: "captions.bubble", trailing: prefs.map { ViewerLanguage.name($0.subtitleLanguage) + "  ›" }, stays: true) { if prefs != nil { part = "subs" } }
            MenuDivider()
            HStack(spacing: 20) {
                Text(state.server?.name ?? "").font(.ui(28, .medium)).lineLimit(1)
                Spacer()
                Text("Connected").font(.ui(25)).foregroundStyle(Color.wrenMuted)
                Image(systemName: "checkmark").font(.ui(24, .bold)).foregroundStyle(Color.wrenEmber)
            }
            .padding(.horizontal, 20).padding(.vertical, 10)
            if state.account != nil { MenuRow("Switch server", symbol: "server.rack") { state.switchServer() } }
            MenuRow("Sign out", symbol: "rectangle.portrait.and.arrow.right") { state.signOut() }
        }
    }

    private var role: String {
        let role = state.user?.role == "owner" ? "Owner" : state.isAdmin ? "Admin" : nil
        guard let p = state.profile else { return role ?? "Member" }
        if p.kids { return "Kids’ profile" }
        return [p.main ? "Main profile" : "Profile", role].compactMap { $0 }.joined(separator: " · ")
    }
}

/// The other people here, one press away.
private struct SwitchRow: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus

    var body: some View {
        let others = state.profiles.list.filter { $0.id != state.profile?.id }
        ScrollView(.horizontal) {
            HStack(alignment: .top, spacing: 0) {
                // Opens on the first of them, as switching is what this menu is mostly for.
                ForEach(others) { p in
                    cell(p.name, first: p.id == others.first?.id) {
                        ProfileFace(p, size: 92).overlay(alignment: .bottomTrailing) { if p.hasPin { FaceBadge(symbol: "lock.fill", size: 38, ground: .wrenPanel).offset(x: 6, y: 6) } }
                    } action: { state.switchTo(p) }
                }
                if state.profiles.canManage { cell("Add", first: others.isEmpty) { AddFace(size: 92) } action: { state.profiles.page = .add } }
            }
            .padding(.vertical, 2)
        }
        .scrollIndicators(.hidden)
        .focusSection()
    }

    private func cell(_ name: String, first: Bool, @ViewBuilder face: @escaping () -> some View, action: @escaping () -> Void) -> some View {
        Press(name: name == "Add" ? "Add profile" : "Switch to \(name)", first: first) {
            menus.close()
            action()
        } label: { on in
            VStack(spacing: 14) {
                face()
                Text(name).font(.ui(26, .medium)).foregroundStyle(on ? Color.white : .wrenCream).lineLimit(1)
            }
            .frame(width: 148).padding(.vertical, 12)
            .background(on ? Color.wrenCream.opacity(0.16) : .clear, in: RoundedRectangle(cornerRadius: 24, style: .continuous))
        }
    }
}

/// The languages the server understands, by their names here.
enum ViewerLanguage {
    static let all: [(String, String)] = {
        let codes = ["en", "es", "fr", "de", "it", "pt", "ja", "ko", "zh", "hi", "ru", "ar", "nl", "sv", "no", "da", "fi", "pl", "tr", "el", "he", "th", "vi", "id", "cs", "hu", "ro", "uk", "ta", "te", "tl", "fa"]
        let named: [(String, String)] = codes.map { ($0, Locale.current.localizedString(forLanguageCode: $0) ?? $0) }
        return named.sorted { $0.1.localizedCompare($1.1) == .orderedAscending }
    }()

    static func name(_ code: String?) -> String {
        guard let code, !code.isEmpty else { return "Off" }
        return all.first { $0.0 == code }?.1 ?? Locale.current.localizedString(forLanguageCode: code) ?? code
    }
}

extension AppState {
    /// Kept here for the next start, and on the account for every other app.
    func setPosterSize(_ s: PosterSize) {
        UserDefaults.standard.set(s.rawValue, forKey: PosterSize.key)
        Task {
            guard let api, var p = try? await api.prefs() else { return }
            p.posterSize = s.rawValue
            _ = try? await api.setPrefs(p)
        }
    }
}
