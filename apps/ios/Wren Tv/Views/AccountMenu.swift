import SwiftUI

/// The viewer's initial, which opens everything about them.
struct AccountButton: View {
    @Environment(AppState.self) private var state
    @Environment(\.openTab) private var openTab
    var size: CGFloat = 44
    var dashboard = false

    var body: some View {
        MenuButton(width: 300, style: { _ in PlainPress() }) {
            AccountMenu(dashboard: dashboard) { openTab($0) }
        } label: {
            ViewerFace(size: size)
                .overlay(alignment: .topTrailing) {
                    // Something is downloading.
                    if state.downloads.items.contains(where: \.active) {
                        Circle().fill(Color.wrenCream).frame(width: 11, height: 11).overlay(Circle().strokeBorder(Color.wrenBackground, lineWidth: 2))
                    }
                }
        }
        .accessibilityLabel("Account")
    }
}

extension EnvironmentValues {
    /// Goes to one of the menu's pages, wherever it is at this width.
    @Entry var openTab: (AppTab) -> Void = { _ in }
}

struct Avatar: View {
    let name: String
    let size: CGFloat
    /// Someone other than the viewer.
    var quiet = false
    /// Gives each person a color of their own, always the same one.
    var hue: String?

    private static let hues: [Color] = [Color(red: 0.88, green: 0.29, blue: 0.16), Color(red: 0.24, green: 0.45, blue: 0.75), Color(red: 0.2, green: 0.52, blue: 0.38),
                                        Color(red: 0.52, green: 0.36, blue: 0.7), Color(red: 0.66, green: 0.42, blue: 0.13), Color(red: 0.7, green: 0.28, blue: 0.45),
                                        Color(red: 0.16, green: 0.5, blue: 0.55)]

    private var ground: Color {
        if let hue { return Self.hues[Int(hue.utf8.reduce(UInt32(7)) { $0 &* 31 &+ UInt32($1) } % UInt32(Self.hues.count))] }
        return quiet ? .wrenRaisedHigh : .wrenEmber
    }

    var body: some View {
        Text(name.first.map { String($0).uppercased() } ?? "?")
            .font(.heading(size: size * 0.44)).foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(ground, in: Circle())
            .accessibilityHidden(true)
    }
}

struct AccountMenu: View {
    @Environment(AppState.self) private var state
    @Environment(\.openURL) private var openURL
    @Environment(\.closeMenu) private var closeMenu
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue
    /// On iPhone these pages are under More.
    var dashboard = false
    let open: (AppTab) -> Void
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
        .task { prefs = try? await state.api?.prefs() }
    }

    private var main: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 12) {
                ViewerFace(size: 50)
                VStack(alignment: .leading, spacing: 1) {
                    Text(state.viewerName).font(.heading(size: 17)).lineLimit(1)
                    Text(role).font(.footnote).foregroundStyle(Color.wrenMuted)
                }
            }
            .padding(.horizontal, 8).padding(.top, 8).padding(.bottom, 6)
            MenuDivider()
            if !state.profiles.list.isEmpty {
                ProfileSwitchRow(close: closeMenu)
                MenuDivider()
                if let me = state.profile, !me.kids {
                    MenuRow(me.main ? "Manage profiles" : "Edit my profile", symbol: "pencil") { state.profiles.page = me.main ? .manage : .edit(me.id) }
                    MenuDivider()
                }
            }
            if dashboard, state.isAdmin { MenuRow("Dashboard", symbol: "chart.bar") { open(.dashboard) } }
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
                    Text(state.server?.name ?? "").font(.callout.weight(.medium)).lineLimit(1)
                    Text("Connected").font(.footnote).foregroundStyle(Color.wrenMuted)
                }
                Spacer()
                Image(systemName: "checkmark").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenEmber)
            }
            .padding(.horizontal, 10).padding(.vertical, 6)
            if state.account != nil { MenuRow("Switch server", symbol: "server.rack") { state.switchServer() } }
            if state.isAdmin, let url = state.api?.baseURL { MenuRow("Manage server", symbol: "arrow.up.right.square") { openURL(url) } }
            MenuDivider()
            MenuRow("Sign out", symbol: "rectangle.portrait.and.arrow.right") { state.signOut() }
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
