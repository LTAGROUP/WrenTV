import SwiftUI

/// Settings: a list of its parts down the side, and each of them as cards.
struct SettingsPage: View {
    @Environment(AppState.self) private var state
    @Environment(\.openURL) private var openURL
    /// In a window of its own rather than the main one.
    var ownWindow = false

    @State private var prefs = UserPrefs(audioLanguage: "en", subtitleLanguage: "", forcedSubtitles: true, foreignAudioSubtitles: true,
                                         watchedPercent: 90, continueAfter: 30)
    @State private var loaded = false
    @State private var links = TrackerLinks()
    @State private var part = "account"
    @Environment(\.openWindow) private var openWindow
    @AppStorage(ProfileStore.askKey) private var asks = false
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue
    @State private var samples: [String] = []

    private static let parts = [("account", "Account", "person"), ("playback", "Playback", "play"), ("subtitles", "Subtitles", "captions.bubble"), ("watching", "Watching", "eye"),
                                ("browsing", "Browsing", "square.grid.2x2"), ("tv", "Sign in a TV", "tv")]

    var body: some View {
        VStack(alignment: .leading, spacing: 26) {
            PageHeader("Settings").padding(.horizontal, pageGutter).padding(.top, ownWindow ? 60 : 104)
            ScrollViewReader { proxy in
                HStack(alignment: .top, spacing: 36) {
                    VStack(spacing: 2) {
                        ForEach(Self.parts, id: \.0) { p in
                            SettingsTab(title: p.1, symbol: p.2, on: part == p.0) {
                                part = p.0
                                withAnimation(.wren(0.4)) { proxy.scrollTo(p.0, anchor: .top) }
                            }
                        }
                    }
                    .frame(width: 190)
                    ScrollView(showsIndicators: false) {
                        VStack(alignment: .leading, spacing: 34) {
                            account.id("account")
                            playback.id("playback")
                            subtitleLook.id("subtitles")
                            watching.id("watching")
                            browsing.id("browsing")
                            LinkTVSection().id("tv")
                        }
                        .padding(.bottom, 60)
                    }
                }
                .frame(maxWidth: 1040, alignment: .leading)
                .padding(.horizontal, pageGutter)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .disabled(state.api == nil)
        .task(id: "\(state.user?.id ?? "") \(links.tick)") { await links.watch(state.api) }
        .task(id: state.user?.id) {
            guard let api = state.api else { return }
            if let p = try? await api.prefs() {
                prefs = p
                if let size = p.posterSize, PosterSize(rawValue: size) != nil { posterSize = size }
                loaded = true
            }
            // Real posters to show the sizes with.
            if let page = try? await api.layout("home", limit: 6) {
                samples = Array(Set(page.rows.flatMap { ($0.titles ?? []).compactMap(\.posterPath) + ($0.items ?? []).compactMap(\.posterPath) }).sorted().prefix(8))
            }
        }
    }

    /// A choice, saved to the account as it's made.
    private func bind<V: Equatable>(_ key: WritableKeyPath<UserPrefs, V?>, _ usual: V) -> Binding<V> {
        Binding(get: { prefs[keyPath: key] ?? usual }, set: { v in save { $0[keyPath: key] = v } })
    }

    private func save(_ change: (inout UserPrefs) -> Void) {
        guard loaded, let api = state.api else { return state.say("Your settings haven’t loaded yet") }
        let before = prefs
        change(&prefs)
        let next = prefs
        Task {
            do { _ = try await api.setPrefs(next) } catch {
                prefs = before
                state.say("Couldn’t save: \(error.localizedDescription)")
            }
        }
    }

    // MARK: Parts

    private var account: some View {
        VStack(alignment: .leading, spacing: 34) {
            profiles
            CardSection("Account") {
                HStack(spacing: 16) {
                    ViewerFace(size: 52)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(state.viewerName).font(.heading(size: 18))
                        Text(state.accountEmail ?? state.user?.username ?? "").font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted)
                    }
                    Spacer()
                    Button("Sign out") { state.signOut() }.buttonStyle(.softCapsule)
                }
                SettingRow("Server", detail: state.server?.name) {
                    HStack(spacing: 8) {
                        if state.account != nil { Button("Switch server") { state.switchServer() }.buttonStyle(.softCapsule) }
                        if state.isAdmin, let url = state.api?.baseURL { Button("Manage server") { openURL(url) }.buttonStyle(.softCapsule) }
                    }
                }
            }
            ForEach(Tracker.allCases) { TrackerSection(tracker: $0, links: links) }
        }
    }

    @ViewBuilder
    private var profiles: some View {
        if let me = state.profile {
            CardSection("Profiles", footer: state.profiles.canManage ? "Only the main profile sees this list. Everyone else can change their own name, monster and PIN." : nil) {
                ForEach(state.profiles.canManage ? state.profiles.list : [me]) { p in
                    person(p.name, p.about(now: p.id == me.id)) { ProfileFace(p, size: 42) } open: { state.profiles.page = .edit(p.id) }
                }
                if state.profiles.canManage { person("Add profile", nil) { AddFace(size: 42) } open: { state.profiles.page = .add } }
                if state.profiles.list.count > 1 || me.hasPin {
                    SettingToggle("Ask who’s watching", detail: asks ? "Every time Wren TV opens on this Mac" : "This Mac opens on the last profile used", isOn: $asks)
                }
            }
        }
    }

    private func person(_ name: String, _ detail: String?, @ViewBuilder face: () -> some View, open: @escaping () -> Void) -> some View {
        Button {
            open()
            // The pages about profiles are over the main window.
            if ownWindow { openWindow(id: "main") }
        } label: {
            HStack(spacing: 14) {
                face()
                VStack(alignment: .leading, spacing: 2) {
                    Text(name).font(.system(size: 14, weight: .medium))
                    if let detail { Text(detail).font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted) }
                }
                Spacer(minLength: 12)
                Image(systemName: "chevron.right").font(.system(size: 12, weight: .bold)).foregroundStyle(Color.wrenMuted)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).handPointer()
    }

    private var playback: some View {
        CardSection("Playback", footer: "\(state.profile == nil ? "Saved to your account" : "Saved to your profile"), so it applies on every device.") {
            SettingRow("Audio language", detail: "Movies and episodes start in it when they have it") {
                PickField(id: "audio", options: [("", "The file’s own")] + Languages.all,
                          selection: Binding(get: { prefs.audioLanguage }, set: { v in save { $0.audioLanguage = v } }))
            }
            SettingRow("Subtitles", detail: "Found online when a file has none that fit") {
                PickField(id: "subtitles", options: [("", "Off")] + Languages.all, selection: bind(\.subtitleLanguage, ""))
            }
            SettingToggle("Forced subtitles", detail: "Foreign-language lines and signs, even with subtitles off", isOn: bind(\.forcedSubtitles, true))
            SettingToggle("Subtitles with foreign audio", detail: "In your audio language, when a title plays in another", isOn: bind(\.foreignAudioSubtitles, true))
        }
    }

    private var subtitleLook: some View {
        CardSection("Subtitle style", footer: "Kept on this Mac. Subtitles that are pictures (from Blu-rays and DVDs), and some with a design of their own, only change size and height.") {
            SubtitlePreview()
            SubtitleStyleRows()
        }
    }

    private var watching: some View {
        let after = prefs.continueAfter ?? 30
        let known = UserPrefs.continueAfters
        return CardSection("Watching") {
            SettingRow("Counts as watched at", detail: "How far in a movie or episode is done") {
                PickField(id: "watched", options: UserPrefs.watchedPercents.map { ($0, "\($0)%") }, selection: bind(\.watchedPercent, 90))
            }
            SettingRow("Add to Continue Watching after", detail: "How long you watch before it’s there") {
                PickField(id: "after", options: known + (known.contains { $0.0 == after } ? [] : [(after, "\(after) seconds")]), selection: bind(\.continueAfter, 30))
            }
        }
    }

    private var browsing: some View {
        CardSection("Browsing", footer: "The poster size is saved to your account, so every app you sign in to uses it.") {
            VStack(alignment: .leading, spacing: 16) {
                SettingRow("Poster size", detail: "How big posters and tiles are") {
                    Segments(PosterSize.allCases.map { ($0.rawValue, $0.label) },
                             selection: Binding(get: { posterSize }, set: { v in posterSize = v; save { $0.posterSize = v } }))
                }
                let w = PosterSize.width(150) * 0.56
                Color.clear.frame(height: w * 1.5)
                    .overlay(alignment: .leading) {
                        HStack(spacing: 10) {
                            ForEach(samples, id: \.self) { p in
                                RemoteImage(url: state.api?.imageURL(p)).frame(width: w, height: w * 1.5).clipShape(RoundedRectangle(cornerRadius: 8))
                            }
                        }
                        .fixedSize()
                    }
                    .clipped()
                    .padding(.bottom, 6)
                    .accessibilityHidden(true)
            }
            if !ownWindow {
                SettingRow("Page layouts", detail: "Choose the rows on Home, Movies and TV Shows, and their order") {
                    NavigationLink(value: LayoutsRoute()) { Text("Edit") }.buttonStyle(.softCapsule)
                }
            }
        }
    }
}

private struct SettingsTab: View {
    let title: String
    let symbol: String
    let on: Bool
    let action: () -> Void
    @State private var hover = false

    var body: some View {
        Button(action: action) {
            HStack(spacing: 11) {
                Image(systemName: symbol).frame(width: 18)
                Text(title)
                Spacer(minLength: 0)
            }
            .font(.system(size: 14, weight: on ? .semibold : .regular))
            .foregroundStyle(Color.wrenCream.opacity(on ? 1 : 0.72))
            .padding(.horizontal, 12).frame(height: 38)
            .background(Color.wrenCream.opacity(on ? 0.11 : hover ? 0.06 : 0), in: RoundedRectangle(cornerRadius: 10))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain).handPointer()
        .onHover { hover = $0 }
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}

/// ⌘, opens the same settings in a window of their own.
struct SettingsWindow: View {
    @Environment(AppState.self) private var state
    @State private var menus = MenuHost()

    var body: some View {
        Group {
            if state.user == nil {
                ContentUnavailableView("Sign in first", systemImage: "gearshape", description: Text("Your settings are saved to your account."))
            } else if state.isKids {
                ContentUnavailableView("Not on kids’ profiles", systemImage: "gearshape", description: Text("Switch to another profile to change settings."))
            } else {
                SettingsPage(ownWindow: true)
            }
        }
        .frame(width: 900, height: 660)
        .background(Color.wrenBackground)
        .foregroundStyle(Color.wrenCream)
        .overlay { ToastLayer() }
        .menuHost(menus)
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
            for t in Tracker.allCases {
                if let s = try? await api.tracker(t) { status[t] = s }
            }
            guard status.values.contains(where: \.busy) else { return }
            try? await Task.sleep(for: .seconds(3))
        }
    }
}

/// Linking Simkl or Trakt: what's watched here is sent there, and its history
/// imported. Hidden when the server has no app for the tracker.
struct TrackerSection: View {
    let tracker: Tracker
    let links: TrackerLinks
    @Environment(AppState.self) private var state
    @Environment(\.openURL) private var openURL
    @State private var error: String?

    var body: some View {
        if let s = links.status[tracker], s.available || s.linked {
            CardSection(tracker.name, footer: error ?? footer(s)) { rows(s) }
        }
    }

    @ViewBuilder private func rows(_ s: TrackerStatus) -> some View {
        if s.linked, let a = s.account {
            SettingRow("Linked to \(a.username ?? tracker.name)") {
                HStack(spacing: 8) {
                    Button("Import history again") { act { try await $0.trackerImport(tracker) } }
                        .buttonStyle(.softCapsule)
                        .disabled(s.importing == true || a.importStatus == "running")
                    Button("Disconnect") { act { try await $0.trackerUnlink(tracker) } }.buttonStyle(.softCapsule)
                }
            }
            SettingToggle("Send what I watch to \(tracker.name)",
                          isOn: Binding(get: { a.scrobble }, set: { on in act { try await $0.trackerScrobble(tracker, on) } }))
        } else if let p = s.pending, (p.error ?? "").isEmpty {
            SettingRow("Enter this code", detail: p.url.replacingOccurrences(of: "https://", with: "")) {
                HStack(spacing: 8) {
                    Text(p.userCode).font(.system(size: 18, weight: .semibold, design: .monospaced)).textSelection(.enabled).padding(.trailing, 8)
                    Button("Open") { if let u = URL(string: p.urlComplete ?? p.url) { openURL(u) } }.buttonStyle(.softCapsule)
                    Button("Cancel") { act { try await $0.trackerCancelLink(tracker) } }.buttonStyle(.softCapsule)
                }
            }
        } else {
            SettingRow("Not linked") {
                Button("Connect") {
                    act { api in
                        try await api.trackerLink(tracker)
                        if let p = try? await api.tracker(tracker).pending, let u = URL(string: p.urlComplete ?? p.url) { openURL(u) }
                    }
                }
                .buttonStyle(.softCapsule)
            }
        }
    }

    private func footer(_ s: TrackerStatus) -> String {
        if s.linked, let a = s.account {
            if s.importing == true || a.importStatus == "running" { return "Importing your history…" }
            if a.importStatus == "done" {
                return "Last import: \(a.importMovies ?? 0) movies and \(a.importEpisodes ?? 0) episodes marked watched."
            }
            if let e = a.importStatus, !e.isEmpty { return "Import failed: \(e)" }
            return "What you watch here is marked watched on \(tracker.name)."
        }
        if let p = s.pending {
            if let e = p.error, !e.isEmpty { return e }
            return "Open the link and enter the code. Waiting for you to approve it on \(tracker.name)…"
        }
        return "Link your \(tracker.name) account to import what you've already watched and keep \(tracker.name) up to date as you watch here."
    }

    private func act(_ f: @escaping (WrenTVAPI) async throws -> Void) {
        guard let api = state.api else { return }
        Task {
            do {
                try await f(api)
                error = nil
            } catch {
                self.error = error.localizedDescription
            }
            links.reload()
        }
    }
}

/// Signs in a TV showing a code: to this account, or to this server as you.
/// A TV that doesn't know a server yet shows an account code; one connected
/// by address to a server with its own usernames shows that server's.
struct LinkTVSection: View {
    @Environment(AppState.self) private var state
    @State private var code = ""
    @State private var pending: Pending?
    @State private var linked: String?
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        CardSection("Sign in a TV", footer: error) {
            if let linked {
                SettingRow("\(linked) is signed in as \(state.user == nil ? "you" : state.viewerName)") {
                    Button("Sign in another") { self.linked = nil; code = "" }.buttonStyle(.softCapsule)
                }
            } else {
                VStack(alignment: .leading, spacing: 14) {
                    VStack(alignment: .leading, spacing: 2) {
                        Text("Type the code on your TV").font(.system(size: 14, weight: .medium))
                        Text("On the TV, choose Sign in with your phone").font(.system(size: 12.5)).foregroundStyle(Color.wrenMuted)
                    }
                    HStack(spacing: 10) {
                        TextField("Code", text: $code, prompt: Text("ABCD-EFGH").foregroundStyle(Color.wrenFaint))
                            .textFieldStyle(.plain)
                            .font(.system(size: 17, weight: .semibold, design: .monospaced))
                            .padding(.horizontal, 15).frame(width: 200, height: 44)
                            .background(Color.wrenBackground, in: RoundedRectangle(cornerRadius: 12))
                            .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(.white.opacity(0.14)))
                            .onSubmit { lookUp() }
                        Button("Continue") { lookUp() }.buttonStyle(.primaryCapsule)
                            .disabled(Self.normalize(code).count != 8 || busy || state.api == nil)
                    }
                }
                .padding(.vertical, 4)
            }
        }
        .alert("Sign in this TV?", isPresented: Binding(get: { pending != nil }, set: { if !$0 { pending = nil } }), presenting: pending) { p in
            Button("Sign In") { approve(p) }
            Button("Cancel", role: .cancel) {}
        } message: { p in
            if p.account {
                Text("\(p.device) will be signed in to your Wren TV account (\(state.accountEmail ?? "this account")) and open your servers.")
            } else {
                Text("\(p.device) will be signed in to \(state.server?.name ?? "this server") as \(state.user == nil ? "you" : state.viewerName).")
            }
        }
    }

    /// Codes are 8 characters; the TV shows them as ABCD-EFGH. A pasted
    /// link's code is used, never its address.
    static func normalize(_ s: String) -> String {
        var s = s
        if let c = URLComponents(string: s), let v = c.queryItems?.first(where: { $0.name == "code" })?.value { s = v }
        let alpha = Set("ABCDEFGHJKLMNPQRSTUVWXYZ23456789")
        return String(s.uppercased().filter { alpha.contains($0) })
    }

    struct Pending {
        var code: String
        var device: String
        /// An account sign-in code (the TV doesn't know a server yet), not this server's own.
        var account: Bool
    }

    /// The account's access token, when signed in with a Wren TV account.
    private func accountToken() async -> String? {
        guard let auth = state.api?.auth, await auth.accountSession != nil else { return nil }
        return try? await auth.accountToken()
    }

    private func lookUp() {
        let c = Self.normalize(code)
        guard c.count == 8, let api = state.api else { return }
        error = nil
        busy = true
        Task {
            defer { busy = false }
            var accountError: Error?
            if let token = await accountToken() {
                do {
                    let d = try await AccountClient(.wrenTV).linkDevice(code: c, check: true, accessToken: token)
                    pending = Pending(code: c, device: d.deviceName.isEmpty ? "TV" : d.deviceName, account: true)
                    return
                } catch {
                    accountError = error
                }
            }
            // Not an account code: one from this server's own sign-in.
            do {
                let info = try await api.pairInfo(c)
                if info.approved {
                    error = "This code was already used. Get a new one on the TV."
                } else {
                    pending = Pending(code: c, device: info.device, account: false)
                }
            } catch {
                self.error = (accountError ?? error).localizedDescription
            }
        }
    }

    private func approve(_ p: Pending) {
        guard let api = state.api else { return }
        Task {
            do {
                if p.account {
                    guard let token = await accountToken() else { return }
                    _ = try await AccountClient(.wrenTV).linkDevice(code: p.code, check: false, accessToken: token)
                } else {
                    try await api.approvePair(p.code)
                }
                linked = p.device
                code = ""
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
