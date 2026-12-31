import Foundation

/// A watch tracker accounts can be linked to. The server says which it has.
struct Tracker: Identifiable, Hashable {
    let id: String
    let name: String

    /// The credit Trakt's API policy asks for in an app's About or Settings.
    static let traktCredit = "Wren TV uses Trakt but is not endorsed or certified by Trakt."

    /// What servers from before the list have.
    static let first = [Tracker(id: "simkl", name: "Simkl"), Tracker(id: "trakt", name: "Trakt")]
}

/// The caller's link to a tracker, from /api/me/trackers or /api/me/<tracker>.
struct TrackerStatus: Decodable {
    var id: String?
    var label: String?
    var available: Bool
    var linked: Bool
    var account: Account?
    var pending: Pending?
    var importing: Bool?

    struct Account: Decodable {
        var username: String?
        var scrobble: Bool
        /// The watchlists follow each other; nil on servers that can't.
        var watchlist: Bool?
        var importStatus: String?
        var importAt: Int64?
        var importMovies: Int?
        var importEpisodes: Int?
    }

    struct Pending: Decodable {
        var userCode: String
        var url: String
        var urlComplete: String?
        var error: String?
    }

    /// Worth checking again soon: waiting on approval or an import.
    var busy: Bool { waiting || bringing }
    /// A code is up, for the viewer to approve.
    var waiting: Bool { pending != nil && (pending?.error ?? "").isEmpty }
    /// Its history is being imported.
    var bringing: Bool { importing == true || account?.importStatus == "running" }

    /// What a page says under a tracker's rows.
    func note(_ name: String) -> String {
        if linked, let a = account {
            if bringing { return "Importing your history…" }
            if a.importStatus == "done" {
                return "Last import: \(counted(a.importMovies ?? 0, "movie")) and \(counted(a.importEpisodes ?? 0, "episode")) marked watched."
            }
            if let e = a.importStatus, !e.isEmpty { return "Import failed: \(e)" }
            return "What you watch here is marked watched on \(name)."
        }
        if let e = pending?.error, !e.isEmpty { return e }
        if waiting { return "Waiting for you to approve it on \(name)…" }
        return "Link your \(name) account to import what you’ve already watched, and keep \(name) and your watchlist up to date from here."
    }
}

/// What the watchlist switch does, in every app's words.
func watchlistSyncNote(_ name: String) -> String { "Titles you add or remove here change on \(name) too, and the other way around" }

/// "1 title", "8 titles".
func counted(_ n: Int, _ word: String) -> String { "\(n) \(word)\(n == 1 ? "" : "s")" }

/// The caller's tracker links. The settings page loads them, not the
/// sections: a section with nothing to show yet never runs its own task.
@MainActor @Observable
final class TrackerLinks {
    private(set) var status: [Tracker: TrackerStatus] = [:]
    /// Those the server has set up, or the viewer still has linked.
    private(set) var shown: [Tracker] = []
    /// Changing it loads again.
    private(set) var tick = 0

    func reload() { tick += 1 }

    /// Loads them, then keeps checking while one waits on approval or an import.
    func watch(_ api: WrenTVAPI?) async {
        guard let api else { return }
        while !Task.isCancelled {
            if let all = try? await api.trackers(), !Task.isCancelled {
                status = Dictionary(all, uniquingKeysWith: { a, _ in a })
                shown = all.filter { $0.1.available || $0.1.linked }.map(\.0)
            }
            guard status.values.contains(where: \.busy) else { return }
            try? await Task.sleep(for: .seconds(3))
        }
    }
}

extension WrenTVAPI {
    func trackers() async throws -> [(Tracker, TrackerStatus)] {
        struct All: Decodable { var trackers: [TrackerStatus] }
        do {
            let all: All = try await get("/api/me/trackers")
            return all.trackers.compactMap { s in s.id.map { (Tracker(id: $0, name: s.label ?? $0), s) } }
        } catch let e as WrenTVError where e.status == 404 {
            var out: [(Tracker, TrackerStatus)] = []
            for t in Tracker.first { if let s = try? await tracker(t) { out.append((t, s)) } }
            return out
        }
    }

    // What's watched here is sent there, its history imported, and the
    // watchlists follow each other.
    func tracker(_ t: Tracker) async throws -> TrackerStatus { try await get("/api/me/\(t.id)") }
    func trackerLink(_ t: Tracker) async throws { try await send("POST", "/api/me/\(t.id)/link") }
    func trackerCancelLink(_ t: Tracker) async throws { try await send("DELETE", "/api/me/\(t.id)/link") }
    func trackerUnlink(_ t: Tracker) async throws { try await send("DELETE", "/api/me/\(t.id)") }
    func trackerImport(_ t: Tracker) async throws { try await send("POST", "/api/me/\(t.id)/import") }
    func trackerScrobble(_ t: Tracker, _ on: Bool) async throws { try await send("PATCH", "/api/me/\(t.id)", body: ["scrobble": on]) }
    func trackerWatchlist(_ t: Tracker, _ on: Bool) async throws { try await send("PATCH", "/api/me/\(t.id)", body: ["watchlist": on]) }
}
