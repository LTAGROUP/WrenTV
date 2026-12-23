import SwiftUI

/// The account, the server, and playback languages.
struct SettingsView: View {
    @Environment(AppState.self) private var state
    @State private var audioLanguage = "en"
    @State private var subtitleLanguage = ""
    @State private var forcedSubtitles = true
    @State private var foreignAudioSubtitles = true
    @State private var watchedPercent = 90
    @State private var continueAfter = 30
    @State private var loaded = false
    @State private var status: String?
    @State private var links = TrackerLinks()
    @AppStorage(PosterSize.key) private var posterSize = PosterSize.medium.rawValue

    /// ISO 639-1 codes the server understands, shown in the user's language.
    private static let languages = ["en", "es", "fr", "de", "it", "pt", "ja", "ko", "zh", "hi", "ru", "ar", "nl", "sv", "no", "da", "fi",
                                    "pl", "tr", "el", "he", "th", "vi", "id", "cs", "hu", "ro", "uk", "ta", "te", "tl", "fa"]

    private var options: [(String, String)] {
        Self.languages
            .map { ($0, Locale.current.localizedString(forLanguageCode: $0) ?? $0) }
            .sorted { $0.1.localizedCaseInsensitiveCompare($1.1) == .orderedAscending }
    }

    var body: some View {
        HStack(alignment: .top, spacing: 100) {
            VStack(alignment: .leading, spacing: 24) {
                Image("Lockup").resizable().scaledToFit().frame(height: 64)
                Text("Version \(Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "")")
                    .font(.caption).foregroundStyle(.secondary)
                Spacer()
            }
            .frame(width: 520, alignment: .leading)

            Form {
                Section("Account") {
                    LabeledContent("Signed in as", value: state.user?.displayName ?? "")
                    if let email = state.accountEmail { LabeledContent("Email", value: email) }
                    LabeledContent("Server", value: state.server?.name ?? "")
                    if let v = state.server?.version { LabeledContent("Server version", value: v) }
                    if state.account != nil {
                        Button("Switch Server") { state.switchServer() }
                    }
                    Button("Sign Out", role: .destructive) { state.signOut() }
                }
                Section {
                    NavigationLink("Layouts", value: LayoutsRoute())
                    Picker("Poster size", selection: $posterSize) {
                        ForEach(PosterSize.allCases) { Text($0.label).tag($0.rawValue) }
                    }
                } header: {
                    Text("Pages")
                } footer: {
                    Text("Choose which rows Home, Movies, TV Shows and each library show, and in what order. Layouts and poster size are saved to your account, so every app you sign in to uses them.")
                }
                Section {
                    Picker("Audio language", selection: $audioLanguage) {
                        Text("File's default track").tag("")
                        ForEach(options, id: \.0) { Text($0.1).tag($0.0) }
                    }
                    Picker("Subtitles", selection: $subtitleLanguage) {
                        Text("Off").tag("")
                        ForEach(options, id: \.0) { Text($0.1).tag($0.0) }
                    }
                    Toggle("Forced subtitles", isOn: $forcedSubtitles)
                    Toggle("Subtitles with foreign audio", isOn: $foreignAudioSubtitles)
                } header: {
                    Text("Playback")
                } footer: {
                    Text(status ?? "Movies and episodes start with audio and subtitles in these languages when they have them. Forced subtitles cover only foreign-language lines and signs, and show even with subtitles off. With foreign audio, subtitles in your audio language turn on. Saved to your account, so it applies on every device.")
                }
                .disabled(!loaded)
                Section {
                    Picker("Counts as watched at", selection: $watchedPercent) {
                        ForEach(UserPrefs.watchedPercents, id: \.self) { Text("\($0)%").tag($0) }
                    }
                    Picker("Add to Continue Watching after", selection: $continueAfter) {
                        ForEach(UserPrefs.continueAfters, id: \.0) { Text($0.1).tag($0.0) }
                        if !UserPrefs.continueAfters.contains(where: { $0.0 == continueAfter }) {
                            Text("\(continueAfter) seconds").tag(continueAfter)
                        }
                    }
                } header: {
                    Text("Watching")
                } footer: {
                    Text("How far in a movie or episode counts as watched, and how long you watch before it's on Continue Watching.")
                }
                .disabled(!loaded)
                ForEach(Tracker.allCases) { TrackerSection(tracker: $0, links: links) }
                if state.isAdmin {
                    Section {
                        ForEach(state.libraries) { lib in
                            Button { scan(lib) } label: {
                                LabeledContent(lib.name, value: lib.itemCount.map { "\($0) titles · Scan" } ?? "Scan")
                            }
                        }
                    } header: {
                        Text("Libraries")
                    } footer: {
                        Text("Server settings, users and libraries are managed in the Wren TV app on a computer or in a web browser.")
                    }
                }
            }
        }
        .padding(.horizontal, TV.gutter)
        .padding(.vertical, 40)
        .task(id: "\(state.user?.id ?? "") \(links.tick)") { await links.watch(state.api) }
        .task(id: state.user?.id) {
            guard let api = state.api else { return }
            if let p = try? await api.prefs() {
                audioLanguage = p.audioLanguage
                subtitleLanguage = p.subtitleLanguage ?? ""
                forcedSubtitles = p.forcedSubtitles ?? true
                foreignAudioSubtitles = p.foreignAudioSubtitles ?? true
                watchedPercent = p.watchedPercent ?? 90
                continueAfter = p.continueAfter ?? 30
                if let size = p.posterSize, PosterSize(rawValue: size) != nil { posterSize = size }
            }
            // Let the pickers settle before changes count as the viewer's.
            try? await Task.sleep(for: .milliseconds(200))
            loaded = true
        }
        .onChange(of: audioLanguage) { save() }
        .onChange(of: subtitleLanguage) { save() }
        .onChange(of: forcedSubtitles) { save() }
        .onChange(of: foreignAudioSubtitles) { save() }
        .onChange(of: watchedPercent) { save() }
        .onChange(of: continueAfter) { save() }
        .onChange(of: posterSize) { save() }
    }

    private func save() {
        guard loaded, let api = state.api else { return }
        let prefs = UserPrefs(audioLanguage: audioLanguage, subtitleLanguage: subtitleLanguage,
                              forcedSubtitles: forcedSubtitles, foreignAudioSubtitles: foreignAudioSubtitles,
                              watchedPercent: watchedPercent, continueAfter: continueAfter, posterSize: posterSize)
        Task {
            do {
                _ = try await api.setPrefs(prefs)
                status = "Saved."
            } catch {
                status = "Couldn't save: \(error.localizedDescription)"
            }
        }
    }

    private func scan(_ lib: Library) {
        Task {
            do {
                try await state.api?.scanLibrary(lib.id)
                status = "Scanning \(lib.name)…"
            } catch {
                status = error.localizedDescription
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
/// imported. The code is entered on a phone. Hidden when the server has no
/// app for the tracker.
struct TrackerSection: View {
    let tracker: Tracker
    let links: TrackerLinks
    @Environment(AppState.self) private var state
    @State private var error: String?

    var body: some View {
        if let s = links.status[tracker], s.available || s.linked {
            Section {
                if s.linked, let a = s.account {
                    LabeledContent("Linked to", value: a.username ?? tracker.name)
                    Button { act { try await $0.trackerScrobble(tracker, !a.scrobble) } } label: {
                        LabeledContent("Send what I watch to \(tracker.name)", value: a.scrobble ? "On" : "Off")
                    }
                    Button("Import history again") { act { try await $0.trackerImport(tracker) } }
                        .disabled(s.importing == true || a.importStatus == "running")
                    Button("Disconnect", role: .destructive) { act { try await $0.trackerUnlink(tracker) } }
                } else if let p = s.pending, (p.error ?? "").isEmpty {
                    HStack(spacing: 40) {
                        QRCode(text: p.urlComplete ?? p.url).frame(width: 200, height: 200)
                        VStack(alignment: .leading, spacing: 8) {
                            Text("On your phone, open \(p.url.replacingOccurrences(of: "https://", with: "")) and enter")
                                .foregroundStyle(.secondary)
                            Text(p.userCode).font(.largeTitle.monospaced().bold())
                        }
                    }
                    .padding(.vertical, 12)
                    Button("Cancel") { act { try await $0.trackerCancelLink(tracker) } }
                } else {
                    Button("Connect \(tracker.name)") { act { try await $0.trackerLink(tracker) } }
                }
            } header: {
                Text(tracker.name)
            } footer: {
                Text(error ?? footer(s))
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
            return "Waiting for you to approve it on \(tracker.name)…"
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
