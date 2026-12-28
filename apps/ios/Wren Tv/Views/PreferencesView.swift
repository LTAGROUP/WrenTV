import SwiftUI

/// The signed-in user's own settings. They're stored on the server, so they
/// follow the user to every device and the web app.
struct PreferencesView: View {
    @Environment(AppState.self) private var state
    @Environment(\.metrics) private var m
    @Environment(\.openURL) private var openURL
    @State private var prefs = UserPrefs(audioLanguage: "en", subtitleLanguage: "", forcedSubtitles: true, foreignAudioSubtitles: true,
                                         watchedPercent: 90, continueAfter: 30)
    @State private var loaded = false
    @State private var links = TrackerLinks()
    @State private var confirmSignOut = false
    @State private var part = Part.account
    @AppStorage(ProfileStore.askKey) private var asks = false
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    private enum Part: String, CaseIterable {
        case account = "Account", playback = "Playback", subtitles = "Subtitle style", watching = "Watching", trackers = "Trackers", browsing = "Browsing", device
        var name: String { self == .device ? "This \(UIDevice.current.model)" : rawValue }
        var symbol: String {
            switch self {
            case .account: "person"
            case .playback: "play"
            case .subtitles: "captions.bubble"
            case .watching: "checkmark"
            case .trackers: "arrow.triangle.2.circlepath"
            case .browsing: "square.grid.2x2"
            case .device: "arrow.down.to.line"
            }
        }
    }

    private var tracked: Bool { Tracker.allCases.contains { links.status[$0].map { $0.available || $0.linked } ?? false } }

    var body: some View {
        ScrollViewReader { proxy in
            HStack(alignment: .top, spacing: 0) {
                if !m.compact {
                    VStack(spacing: 2) {
                        ForEach(Part.allCases.filter { $0 != .trackers || tracked }, id: \.self) { p in
                            sideTab(p) {
                                part = p
                                withAnimation(.wren(0.4)) { proxy.scrollTo(p, anchor: .top) }
                            }
                        }
                    }
                    .frame(width: 190)
                    .padding(.leading, m.gutter).padding(.top, 24)
                }
                form.frame(maxWidth: m.compact ? .infinity : 660)
                if !m.compact { Spacer(minLength: 0) }
            }
        }
        .navigationTitle("Settings")
        .alert(state.account != nil ? "Sign out of your Wren TV account?" : "Sign out of \(state.server?.name ?? "this server")?",
               isPresented: $confirmSignOut) {
            Button("Sign out", role: .destructive) { state.signOut() }
            Button("Cancel", role: .cancel) {}
        }
        .task(id: "\(state.user?.id ?? "") \(links.tick)") { await links.watch(state.api) }
        .task(id: state.user?.id) {
            guard let api = state.api, let p = try? await api.prefs() else { return }
            prefs = p
            if let size = p.posterSize, PosterSize(rawValue: size) != nil { posterSize = size }
            loaded = true
        }
    }

    private func sideTab(_ p: Part, _ go: @escaping () -> Void) -> some View {
        let on = part == p
        return Button(action: go) {
            HStack(spacing: 11) {
                Image(systemName: p.symbol).frame(width: 20)
                Text(p.name)
                Spacer(minLength: 0)
            }
            .font(.subheadline.weight(on ? .semibold : .regular))
            .foregroundStyle(Color.wrenCream.opacity(on ? 1 : 0.72))
            .padding(.horizontal, 12).frame(height: 42)
            .background(Color.wrenEmber.opacity(on ? 0.2 : 0), in: RoundedRectangle(cornerRadius: 10))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .hoverEffect(.highlight)
        .accessibilityAddTraits(on ? .isSelected : [])
    }

    private var form: some View {
        Form {
            Group {
                profiles
                account
                playback.disabled(!loaded)
                Section {
                    SubtitlePreview().listRowInsets(EdgeInsets(top: 12, leading: 14, bottom: 6, trailing: 14)).listRowSeparator(.hidden).id(Part.subtitles)
                    SubtitleStyleRows()
                } header: { RowsHeading("Subtitle style") } footer: {
                    Text("Kept on this \(UIDevice.current.model). Subtitles that are pictures, from Blu-rays and DVDs, keep their own look.")
                }
                watching.disabled(!loaded)
                ForEach(Tracker.allCases) { t in
                    if t == Tracker.allCases.first { TrackerSection(tracker: t, links: links, anchor: Part.trackers) } else { TrackerSection(tracker: t, links: links) }
                }
                browsing
                device
            }
            .listRowBackground(Color.wrenPanel)
        }
        .tint(Color.wrenEmberText)
        .toggleStyle(SwitchToggleStyle(tint: .wrenEmber))
    }

    // MARK: Parts

    @ViewBuilder
    private var profiles: some View {
        if let me = state.profile {
            Section {
                ForEach(state.profiles.canManage ? state.profiles.list : [me]) { p in
                    Button { state.profiles.page = .edit(p.id) } label: {
                        HStack(spacing: 13) {
                            ProfileFace(p, size: 42)
                            RowName(p.name, p.about(now: p.id == me.id))
                            Spacer(minLength: 8)
                            Image(systemName: "chevron.right").font(.footnote.bold()).foregroundStyle(Color.wrenMuted)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
                }
                if state.profiles.canManage {
                    Button { state.profiles.page = .add } label: {
                        HStack(spacing: 13) {
                            AddFace(size: 42)
                            RowName("Add profile")
                            Spacer(minLength: 0)
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
                }
                if state.profiles.list.count > 1 || me.hasPin {
                    Toggle(isOn: $asks) {
                        RowName("Ask who’s watching", asks ? "Every time Wren TV opens on this \(UIDevice.current.model)" : "This \(UIDevice.current.model) opens on the last profile used")
                    }
                }
            } header: { RowsHeading("Profiles") } footer: {
                if state.profiles.canManage { Text("Only the main profile sees this list. Everyone else can change their own name, monster and PIN.") }
            }
        }
    }

    private var account: some View {
        Section {
            HStack(spacing: 14) {
                ViewerFace(size: 50)
                VStack(alignment: .leading, spacing: 2) {
                    Text(state.viewerName).font(.heading(size: 18))
                    Text(state.accountEmail ?? state.user?.username ?? "").font(.footnote).foregroundStyle(Color.wrenMuted).lineLimit(1)
                }
            }
            .padding(.vertical, 4)
            .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
            .id(Part.account)
            HStack {
                RowName("Server", state.server.map { "\($0.name), connected" })
                Spacer()
                if state.account != nil { Button("Switch") { state.switchServer() }.buttonStyle(.softCapsule) }
            }
            if state.isAdmin, let url = state.api?.baseURL {
                HStack {
                    RowName("Manage server", "Opens the web console")
                    Spacer()
                    Button { openURL(url) } label: { Label("Open", systemImage: "arrow.up.right.square") }.buttonStyle(.softCapsule)
                }
                .alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
            }
            NavigationLink(value: PageRoute.linkTV) { RowName("Sign in a TV", "With the code it shows") }
        } header: { RowsHeading("Account") }
    }

    private var playback: some View {
        Section {
            Picker(selection: bind(\.audioLanguage)) {
                Text("The file’s own").tag("")
                ForEach(Languages.all, id: \.0) { Text($0.1).tag($0.0) }
            } label: { RowName("Audio language", "What movies and episodes start in") }
                .id(Part.playback)
            Picker(selection: bind(\.subtitleLanguage, "")) {
                Text("Off").tag("")
                ForEach(Languages.all, id: \.0) { Text($0.1).tag($0.0) }
            } label: { RowName("Subtitles", "Found online when a file has none that fit") }
            Toggle(isOn: bind(\.forcedSubtitles, true)) { RowName("Forced subtitles", "Foreign-language lines and signs, even with subtitles off") }
            Toggle(isOn: bind(\.foreignAudioSubtitles, true)) { RowName("Subtitles with foreign audio", "In your audio language, when a title plays in another") }
        } header: { RowsHeading("Playback") } footer: { Text("\(state.profile == nil ? "Saved to your account" : "Saved to your profile"), so it applies on every device.") }
    }

    private var watching: some View {
        let after = prefs.continueAfter ?? 30
        return Section {
            Picker(selection: bind(\.watchedPercent, 90)) {
                ForEach(UserPrefs.watchedPercents, id: \.self) { Text("\($0)%").tag($0) }
            } label: { RowName("Counts as watched at", "How far in a movie or episode is done") }
                .id(Part.watching)
            Picker(selection: bind(\.continueAfter, 30)) {
                ForEach(UserPrefs.continueAfters, id: \.0) { Text($0.1).tag($0.0) }
                if !UserPrefs.continueAfters.contains(where: { $0.0 == after }) { Text("\(after) seconds").tag(after) }
            } label: { RowName("Continue Watching after", "How long you watch before it’s there") }
        } header: { RowsHeading("Watching") }
    }

    private var browsing: some View {
        Section {
            VStack(alignment: .leading, spacing: 10) {
                RowName("Poster size", "How big posters and tiles are, in every app you sign in to")
                Segments(PosterSize.allCases.map { ($0.rawValue, $0.label) },
                         selection: Binding(get: { posterSize }, set: { v in posterSize = v; save { $0.posterSize = v } }))
            }
            .padding(.vertical, 4)
            .id(Part.browsing)
            NavigationLink(value: LayoutsRoute()) { RowName("Page layouts", "The rows on Home, Movies and TV Shows, and their order") }
        } header: { RowsHeading("Browsing") }
    }

    @ViewBuilder
    private var device: some View {
        let used = state.downloads.usedBytes
        Section {
            NavigationLink(value: PageRoute.downloads) {
                RowName("Downloads", used > 0 ? ByteCountFormatter.string(fromByteCount: used, countStyle: .file) : "None")
            }
            .id(Part.device)
            Button("Sign out", role: .destructive) { confirmSignOut = true }.font(.subheadline.weight(.semibold))
            if state.account != nil { DeleteAccountButton().font(.subheadline.weight(.semibold)) }
        } header: { RowsHeading(Part.device.name) } footer: {
            Text(state.account != nil ? "Downloads stay on this device when you sign out. Deleting your account is permanent." : "Downloads stay on this device when you sign out.")
        }
        Section { TMDBCredit() } header: { RowsHeading("About") }
    }

    // MARK: Saving

    /// A choice, saved to the account as it's made.
    private func bind<V: Equatable>(_ key: WritableKeyPath<UserPrefs, V?>, _ usual: V) -> Binding<V> {
        Binding(get: { prefs[keyPath: key] ?? usual }, set: { v in save { $0[keyPath: key] = v } })
    }

    private func bind<V: Equatable>(_ key: WritableKeyPath<UserPrefs, V>) -> Binding<V> {
        Binding(get: { prefs[keyPath: key] }, set: { v in save { $0[keyPath: key] = v } })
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
    /// What the settings page scrolls to.
    var anchor: AnyHashable?
    @Environment(AppState.self) private var state
    @Environment(\.openURL) private var openURL
    @State private var error: String?

    var body: some View {
        if let s = links.status[tracker], s.available || s.linked {
            Section {
                rows(s)
            } header: {
                RowsHeading(tracker.name).id(anchor ?? AnyHashable(tracker))
            } footer: {
                Text(error ?? footer(s)).foregroundStyle(error == nil ? Color.secondary : Color.red)
            }
        }
    }

    @ViewBuilder private func rows(_ s: TrackerStatus) -> some View {
        if s.linked, let a = s.account {
            LabeledContent("Linked to", value: a.username ?? tracker.name)
            Toggle("Send what I watch to \(tracker.name)", isOn: Binding(get: { a.scrobble }, set: { on in act { try await $0.trackerScrobble(tracker, on) } }))
            Button("Import history again") { act { try await $0.trackerImport(tracker) } }
                .disabled(s.importing == true || a.importStatus == "running")
            Button("Disconnect", role: .destructive) { act { try await $0.trackerUnlink(tracker) } }
        } else if let p = s.pending, (p.error ?? "").isEmpty {
            LabeledContent("Code", value: p.userCode)
                .font(.title3.monospaced())
                .textSelection(.enabled)
            Button("Open \(p.url.replacingOccurrences(of: "https://", with: ""))") {
                if let u = URL(string: p.urlComplete ?? p.url) { openURL(u) }
            }
            Button("Cancel") { act { try await $0.trackerCancelLink(tracker) } }
        } else {
            Button("Connect \(tracker.name)") {
                act { api in
                    try await api.trackerLink(tracker)
                    if let p = try? await api.tracker(tracker).pending, let u = URL(string: p.urlComplete ?? p.url) { openURL(u) }
                }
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
        return "Link your \(tracker.name) account to import what you’ve already watched and keep \(tracker.name) up to date as you watch here."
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
