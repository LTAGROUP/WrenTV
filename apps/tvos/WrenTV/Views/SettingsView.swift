import SwiftUI

/// Settings: its parts down the side, and the one the remote is on beside them.
struct SettingsView: View {
    @Environment(AppState.self) private var state
    @State private var part = SettingsView.last
    /// Kept, as a new poster size draws every page again.
    private static var last = Part.account
    @State private var prefs: UserPrefs?
    @State private var links = TrackerLinks()
    /// The list of parts has the remote.
    @State private var inParts = false

    enum Part: String, CaseIterable, Identifiable {
        case account = "Account", playback = "Playback", subtitles = "Subtitles", watching = "Watching", browsing = "Browsing", tv = "This TV"
        var id: String { rawValue }
        var symbol: String {
            switch self {
            case .account: "person"
            case .playback: "play.fill"
            case .subtitles: "captions.bubble"
            case .watching: "eye"
            case .browsing: "square.grid.2x2"
            case .tv: "tv"
            }
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 32) {
            Text("Settings").font(.heading(size: 68)).foregroundStyle(Color.wrenCream)
            HStack(alignment: .top, spacing: 56) {
                VStack(spacing: 4) {
                    ForEach(Part.allCases) { p in
                        // Moving onto one shows it. Coming in from the side lands on the one that's showing.
                        PartTab(part: p, on: p == part) { part = p; Self.last = p }.disabled(!inParts && p != part)
                    }
                }
                .frame(width: 372)
                .focusSection()
                .onFocusChange { inParts = $0 }
                ScrollView {
                    VStack(alignment: .leading, spacing: 0) { page }.padding(.horizontal, 12).padding(.bottom, 120)
                }
                .scrollIndicators(.hidden)
                .reportsScroll()
                .focusSection()
                .id(part)
            }
        }
        .padding(.horizontal, TV.gutter).padding(.top, 168)
        .frame(width: 1920, height: 1080, alignment: .topLeading)
        .background { WrenBackground() }
        .ignoresSafeArea()
        .task(id: "\(state.user?.id ?? "") \(links.tick)") { await links.watch(state.api) }
        .task(id: state.user?.id) { prefs = try? await state.api?.prefs() }
    }

    @ViewBuilder private var page: some View {
        switch part {
        case .account: AccountPart(links: links)
        case .playback: PlaybackPart(prefs: prefs, save: save)
        case .subtitles: SubtitlesPart()
        case .watching: WatchingPart(prefs: prefs, save: save)
        case .browsing: BrowsingPart()
        case .tv: ThisTVPart()
        }
    }

    private func save(_ change: (inout UserPrefs) -> Void) {
        guard let api = state.api, var p = prefs else { return }
        let before = p
        change(&p)
        prefs = p
        Task {
            do { prefs = try await api.setPrefs(p) } catch {
                prefs = before
                state.say("Couldn’t save: \(error.localizedDescription)")
            }
        }
    }
}

private struct PartTab: View {
    let part: SettingsView.Part
    let on: Bool
    let choose: () -> Void

    var body: some View {
        Press(grow: 1, name: part.rawValue, onFocus: { if $0 { choose() } }, action: choose) { focused in
            HStack(spacing: 22) {
                Image(systemName: part.symbol).font(.ui(30, .medium)).frame(width: 40)
                Text(part.rawValue).font(.ui(32, on ? .semibold : .regular))
                Spacer(minLength: 0)
            }
            .foregroundStyle(focused ? Color.wrenInk : .wrenCream).opacity(on || focused ? 1 : 0.72)
            .padding(.horizontal, 24).frame(height: 84)
            .background(focused ? Color.wrenCream : .wrenCream.opacity(on ? 0.11 : 0), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
        }
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// A line that only says something. It takes the remote, so the page can scroll to it.
private struct Fact<Leading: View>: View {
    let title: String
    let detail: String
    var heading = false
    @ViewBuilder var leading: () -> Leading
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 28) {
            leading()
            VStack(alignment: .leading, spacing: 4) {
                Text(title).font(heading ? .heading(size: 36) : .ui(32, .medium)).foregroundStyle(Color.wrenCream)
                if !detail.isEmpty { Text(detail).font(.ui(26)).foregroundStyle(Color.wrenMuted) }
            }
            .lineLimit(1)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 28).padding(.vertical, 18).frame(minHeight: 100)
        .background(.white.opacity(focused ? 0.08 : 0), in: RoundedRectangle(cornerRadius: 24, style: .continuous))
        .focusable().focused($focused)
        .accessibilityElement(children: .combine)
    }
}

private struct AccountPart: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    let links: TrackerLinks

    var body: some View {
        if let me = state.profile {
            let manage = state.profiles.canManage
            FormSection("Profiles", footer: manage ? "Only the main profile sees this list. Everyone else can change their own name, monster and PIN." : nil) {
                ForEach(manage ? state.profiles.list : [me]) { p in
                    ListRow(title: p.name, detail: p.about(now: p.id == me.id), leading: { ProfileFace(p, size: 84) }, trailing: { Chevron(focused: $0) }) { state.profiles.page = .edit(p.id) }
                }
                if manage { ListRow(title: "Add profile", leading: { AddFace(size: 84) }, trailing: { Chevron(focused: $0) }) { state.profiles.page = .add } }
            }
        }
        FormSection("Account") {
            Fact(title: state.viewerName, detail: state.accountEmail ?? state.user?.username ?? "", heading: true) { ViewerFace(size: 100) }
            let where_ = [state.server?.name, connection].compactMap { $0 }.joined(separator: " · ")
            if state.account != nil { ListRow("Server", detail: where_, value: "Switch server") { state.switchServer() } } else { Fact(title: "Server", detail: where_) { EmptyView() } }
            ListRow("Sign out") {
                menus.confirm("Sign out?", "You’ll need to sign in again to watch from \(state.server?.name ?? "this server").", "Sign out", danger: true) { state.signOut() }
            }
            // The App Store asks for this in any app that can create accounts.
            if state.account != nil, state.profile?.main != false {
                ListRow("Delete account", detail: "Permanently deletes your Wren TV account", danger: true) { menus.panel(width: 1100) { DeleteAccountPanel() } }
            }
        }
        ForEach(Tracker.allCases) { TrackerSection(tracker: $0, links: links) }
    }

    /// Where the TV reaches the server, in words: the address itself means nothing on the couch.
    private var connection: String? {
        guard let host = state.api?.baseURL.host() else { return nil }
        // Relay-style names carry the home address dashed ("192-168-1-5.<id>.wrentv.net").
        let ip = host.contains(".wrentv.net") ? (host.split(separator: ".").first.map(String.init) ?? host).replacingOccurrences(of: "-", with: ".") : host
        let parts = ip.split(separator: ".").compactMap { Int($0) }
        let inner = parts.count == 4 && (parts[0] == 10 || parts[0] == 127 || (parts[0] == 192 && parts[1] == 168) || (parts[0] == 172 && (16...31).contains(parts[1])))
        return inner || host == "localhost" || host.hasSuffix(".local") ? "Connected on your home network" : "Connected over the internet"
    }
}

/// Says what deleting does, and asks for the password.
private struct DeleteAccountPanel: View {
    @Environment(AppState.self) private var state
    @Environment(Menus.self) private var menus
    @State private var password = ""
    @State private var busy = false
    @State private var error: String?

    var body: some View {
        VStack(alignment: .leading, spacing: 24) {
            Text("Delete account").font(.heading(size: 46))
            Group {
                Text("This permanently deletes \(state.accountEmail ?? "your account") and can’t be undone.")
                Text("Servers you own are removed from Wren TV accounts, and the people you share them with lose access. Your media files aren’t touched.")
                Text("Servers other people shared with you keep the watch history you have there. Ask their owners to remove it.")
            }
            .font(.ui(29)).foregroundStyle(Color.wrenMuted).fixedSize(horizontal: false, vertical: true)
            SecureField("Password", text: $password).textContentType(.password).disabled(busy)
            Text(error ?? "Forgot it? Reset it at watch.wrentv.com first.").font(.ui(26)).foregroundStyle(error == nil ? Color.wrenMuted : .wrenBad)
            HStack(spacing: 28) {
                PillButton("Cancel", first: true) { menus.close() }
                PillButton("Delete account permanently", danger: true, busy: busy, action: delete).disabled(password.isEmpty || busy)
            }
        }
    }

    private func delete() {
        busy = true
        error = nil
        Task {
            defer { busy = false }
            // Signs out too, which takes this page away with the rest.
            do { try await state.deleteAccount(password: password); menus.close() } catch { self.error = error.localizedDescription }
        }
    }
}

private struct PlaybackPart: View {
    @Environment(AppState.self) private var state
    let prefs: UserPrefs?
    let save: ((inout UserPrefs) -> Void) -> Void

    var body: some View {
        FormSection("Playback", footer: "\(state.profile == nil ? "Saved to your account" : "Saved to your profile"), so it applies on every device.") {
            PickRow(title: "Audio language", detail: "Movies and episodes start in it when they have it", options: [("", "The file’s own")] + ViewerLanguage.all, selection: prefs?.audioLanguage ?? "") { v in save { $0.audioLanguage = v } }
            PickRow(title: "Subtitles", detail: "Found online when a file has none that fit", options: [("", "Off")] + ViewerLanguage.all, selection: prefs?.subtitleLanguage ?? "") { v in save { $0.subtitleLanguage = v } }
            ToggleRow(title: "Forced subtitles", detail: "Foreign-language lines and signs, even with subtitles off", on: prefs?.forcedSubtitles ?? true) { v in save { $0.forcedSubtitles = v } }
            ToggleRow(title: "Subtitles with foreign audio", detail: "In your audio language, when a title plays in another", on: prefs?.foreignAudioSubtitles ?? true) { v in save { $0.foreignAudioSubtitles = v } }
        }
        .disabled(prefs == nil)
    }
}

private struct SubtitlesPart: View {
    var body: some View {
        FormSection("Subtitle style", footer: "Kept on this Apple TV. Subtitles that are pictures (from Blu-rays and DVDs), and some with a design of their own, only change size and height.") {
            SubtitleSample().padding(12)
            SubtitleStyleRows()
        }
    }
}

/// The look on a made-up scene.
private struct SubtitleSample: View {
    private let look = SubtitleLook.shared

    var body: some View {
        LinearGradient(colors: [Color(red: 0.16, green: 0.22, blue: 0.36), Color(red: 0.72, green: 0.45, blue: 0.36), Color(red: 0.93, green: 0.78, blue: 0.6)], startPoint: .top, endPoint: .bottom)
            .overlay(alignment: .bottom) {
                CueText("I’ll meet you by the harbor\nbefore the lights go out.", style: look.style, height: 860).padding(.bottom, 24 + look.style.raised * 340)
            }
            .frame(height: 300).clipShape(RoundedRectangle(cornerRadius: 20, style: .continuous))
            .accessibilityHidden(true)
    }
}

/// The parts of how subtitles look, for the lines here and the player's menu.
enum SubtitleLookPart: CaseIterable {
    case size, color, background, edge, height

    var name: String { "\(self)".capitalized }

    @MainActor var choices: [(name: String, set: () -> Void)] {
        let look = SubtitleLook.shared
        return switch self {
        case .size: SubtitleStyle.sizes.map { s in (s.name, { look.style.size = s.value }) }
        case .color: SubtitleStyle.Tint.allCases.map { t in (t.rawValue.capitalized, { look.style.tint = t }) }
        case .background: Self.solid.map { s in (s.1, { look.style.background = s.0 }) }
        case .edge: SubtitleStyle.Edge.allCases.map { e in (e.rawValue.capitalized, { look.style.edge = e }) }
        case .height: Self.heights.map { h in (h.1, { look.style.raised = h.0 }) }
        }
    }

    /// The name of the choice in use.
    @MainActor var now: String {
        let style = SubtitleLook.shared.style
        return switch self {
        case .size: SubtitleStyle.sizes.min { abs($0.value - style.size) < abs($1.value - style.size) }?.name ?? ""
        case .color: style.tint.rawValue.capitalized
        case .background: Self.near(Self.solid, style.background)
        case .edge: style.edge.rawValue.capitalized
        case .height: Self.near(Self.heights, style.raised)
        }
    }

    private static let solid: [(Double, String)] = [(0, "None"), (0.25, "25%"), (0.5, "50%"), (0.75, "75%"), (1, "Solid")]
    private static let heights: [(Double, String)] = [(0, "Bottom"), (0.05, "A little higher"), (0.1, "Higher"), (0.2, "Much higher"), (0.3, "Highest")]
    private static func near(_ l: [(Double, String)], _ v: Double) -> String { l.min { abs($0.0 - v) < abs($1.0 - v) }?.1 ?? "" }
}

/// How subtitles look, one choice to a line.
private struct SubtitleStyleRows: View {
    private let look = SubtitleLook.shared

    var body: some View {
        ForEach(SubtitleLookPart.allCases, id: \.self) { p in
            PickRow(title: p.name, options: p.choices.map { ($0.name, $0.name) }, selection: p.now) { name in p.choices.first { $0.name == name }?.set() }
        }
        if look.style != SubtitleStyle() { ListRow("Reset") { look.style = SubtitleStyle() } }
    }
}

private struct WatchingPart: View {
    let prefs: UserPrefs?
    let save: ((inout UserPrefs) -> Void) -> Void

    var body: some View {
        let after = prefs?.continueAfter ?? 30
        let known = UserPrefs.continueAfters.contains { $0.0 == after }
        FormSection("Watching") {
            PickRow(title: "Counts as watched at", detail: "How far in a movie or episode is done", options: UserPrefs.watchedPercents.map { ($0, "\($0)%") }, selection: prefs?.watchedPercent ?? 90) { v in save { $0.watchedPercent = v } }
            PickRow(title: "Add to Continue Watching after", detail: "How long you watch before it’s there", options: UserPrefs.continueAfters + (known ? [] : [(after, "\(after) seconds")]), selection: after) { v in save { $0.continueAfter = v } }
        }
        .disabled(prefs == nil)
    }
}

private struct BrowsingPart: View {
    @Environment(AppState.self) private var state
    @Environment(Router.self) private var router
    /// Real posters to show the sizes with.
    @State private var samples: [String] = []

    var body: some View {
        let size = PosterSize.current, w = 148 * size.scale
        FormSection("Browsing", footer: "The poster size is saved to your account, so every app you sign in to uses it.") {
            PickRow(title: "Poster size", detail: "How big posters and tiles are", options: PosterSize.allCases.map { ($0, $0.label) }, selection: size) { state.setPosterSize($0) }
            // As many as fit, cut off at the card's edge without widening it.
            Color.clear.frame(height: w * 1.5 + 32).overlay(alignment: .leading) {
                HStack(spacing: 20) {
                    ForEach(samples, id: \.self) { RemoteImage(url: state.api?.imageURL($0, size: "w185")).frame(width: w, height: w * 1.5).clipShape(RoundedRectangle(cornerRadius: 14)) }
                }
                .padding(.leading, 28).fixedSize()
            }
            .clipped()
            .accessibilityHidden(true)
            ListRow(title: "Page layouts", detail: "Choose the rows on Home, Movies and TV Shows, and their order", leading: { EmptyView() }, trailing: { Chevron(focused: $0) }) { router.push(LayoutsRoute()) }
        }
        .task {
            guard let p = try? await state.api?.layout("home", offset: 0, limit: 6) else { return }
            let paths = p.rows.flatMap { r in (r.titles ?? []).compactMap(\.posterPath) + (r.items ?? []).compactMap(\.posterPath) }
            samples = Array(paths.uniqueInOrder.prefix(9))
        }
    }
}

private struct ThisTVPart: View {
    @AppStorage(ApplePlayerChoice.key) private var applePlayer = false

    var body: some View {
        FormSection("Player") {
            ToggleRow(title: "Use Apple’s player", detail: "Its own controls and menus, in place of Wren TV’s", on: applePlayer) { applePlayer = $0 }
        }
        FormSection("About") {
            Fact(title: "Wren TV for Apple TV", detail: "Version \(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")") { EmptyView() }
            // Takes the remote, or it couldn't scroll down to it.
            Credit()
        }
    }
}

private struct Credit: View {
    @FocusState private var focused: Bool
    var body: some View {
        TMDBCredit().padding(28).frame(maxWidth: .infinity, alignment: .leading)
            .background(.white.opacity(focused ? 0.08 : 0), in: RoundedRectangle(cornerRadius: 24, style: .continuous))
            .focusable().focused($focused)
    }
}

/// The caller's Simkl and Trakt links. The settings page loads them, not the
/// sections: a section with nothing to show yet never runs its own task.
@MainActor @Observable
final class TrackerLinks {
    private(set) var status: [Tracker: TrackerStatus] = [:]
    /// Changing it loads again.
    private(set) var tick = 0

    func reload() { tick += 1 }

    /// Loads both, then keeps checking while one waits on approval or an import.
    func watch(_ api: WrenTVAPI?) async {
        guard let api else { return }
        while !Task.isCancelled {
            for t in Tracker.allCases { if let s = try? await api.tracker(t) { status[t] = s } }
            guard status.values.contains(where: \.busy) else { return }
            try? await Task.sleep(for: .seconds(3))
        }
    }
}

/// Linking Simkl or Trakt: what's watched here is sent there, and its history
/// imported. The code is entered on a phone. Hidden when the server has no
/// app for the tracker.
private struct TrackerSection: View {
    let tracker: Tracker
    let links: TrackerLinks
    @Environment(AppState.self) private var state

    var body: some View {
        if let s = links.status[tracker], s.available || s.linked {
            FormSection(tracker.name, footer: footer(s)) {
                if s.linked, let a = s.account {
                    Fact(title: "Linked to \(a.username ?? tracker.name)", detail: "") { EmptyView() }
                    ToggleRow(title: "Send what I watch to \(tracker.name)", on: a.scrobble) { on in act { try await $0.trackerScrobble(tracker, on) } }
                    ListRow("Import history again") { act { try await $0.trackerImport(tracker) } }.disabled(s.importing == true || a.importStatus == "running")
                    ListRow("Disconnect") { act { try await $0.trackerUnlink(tracker) } }
                } else if let p = s.pending, (p.error ?? "").isEmpty {
                    HStack(spacing: 56) {
                        QRCode(text: p.urlComplete ?? p.url).padding(18).background(.white, in: RoundedRectangle(cornerRadius: 24)).frame(width: 300, height: 300)
                        VStack(alignment: .leading, spacing: 12) {
                            Text("On your phone, open \(p.url.replacingOccurrences(of: "https://", with: "")) and enter").font(.ui(30)).foregroundStyle(Color.wrenMuted)
                            Text(p.userCode).font(.heading(size: 68))
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(28)
                    ListRow("Cancel") { act { try await $0.trackerCancelLink(tracker) } }
                } else {
                    ListRow("Connect \(tracker.name)") { act { try await $0.trackerLink(tracker) } }
                }
            }
        }
    }

    private func footer(_ s: TrackerStatus) -> String? {
        if s.linked, let a = s.account {
            if s.importing == true || a.importStatus == "running" { return "Importing your history…" }
            if a.importStatus == "done" { return "Last import: \(a.importMovies ?? 0) movies and \(a.importEpisodes ?? 0) episodes marked watched." }
            if let e = a.importStatus, !e.isEmpty { return "Import failed: \(e)" }
            return nil
        }
        if let p = s.pending {
            if let e = p.error, !e.isEmpty { return e }
            return "Waiting for you to approve it on \(tracker.name)…"
        }
        return "Link your \(tracker.name) account to import what you’ve already watched and keep \(tracker.name) up to date as you watch here."
    }

    private func act(_ f: @escaping (WrenTVAPI) async throws -> Void) {
        guard let api = state.api else { return }
        Task {
            do { try await f(api) } catch { state.say("\(tracker.name): \(error.localizedDescription)") }
            links.reload()
        }
    }
}
