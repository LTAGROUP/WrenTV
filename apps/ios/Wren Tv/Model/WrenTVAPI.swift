import Foundation
import Observation
#if os(macOS)
import AppKit
#else
import UIKit
#endif

struct WrenTVError: LocalizedError {
    var message: String
    var status: Int = 0
    /// The profile in use was deleted: only listing and opening others works.
    var profileGone = false
    /// The profile opens with its PIN, or with another than the one sent.
    var pinRequired = false
    /// Too many tries: seconds until the next.
    var retryAfter: Int?
    var errorDescription: String? { message }
}

/// Thin async client for the Wren TV server API.
struct WrenTVAPI: Sendable {
    let baseURL: URL
    var auth: TokenSource?

    private static let session: URLSession = {
        let c = URLSessionConfiguration.default
        c.timeoutIntervalForRequest = 30
        return URLSession(configuration: c)
    }()

    /// Posted when the server says the open profile was deleted.
    static let profileGone = Notification.Name("WrenTVProfileGone")

    static let decoder = JSONDecoder()
    static let encoder = JSONEncoder()

    func url(_ path: String, query: [URLQueryItem] = []) -> URL {
        var c = URLComponents(url: baseURL, resolvingAgainstBaseURL: false)!
        c.path = (c.path.hasSuffix("/") ? String(c.path.dropLast()) : c.path) + path
        if !query.isEmpty { c.queryItems = query }
        return c.url!
    }

    /// Absolute URL for a server-relative path like "/stream/…".
    func absolute(_ path: String) -> URL {
        URL(string: path, relativeTo: baseURL)!.absoluteURL
    }

    func imageURL(_ path: String?, size: String = "w342") -> URL? {
        guard let path, !path.isEmpty else { return nil }
        let file = path.hasPrefix("/") ? String(path.dropFirst()) : path
        return url("/api/images/\(size)/\(file)")
    }

    /// Shown next to sessions on the server ("Wren TV for iPhone").
    #if os(tvOS)
    static let clientName = "Wren TV for Apple TV"
    #elseif os(macOS)
    static let clientName = "Wren TV for Mac"
    #else
    static let clientName = "Wren TV for \(UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone")"
    #endif

    /// A random id for this install (not tied to the hardware), so the server
    /// can remember what this player couldn't play.
    static let deviceId: String = {
        if let id = UserDefaults.standard.string(forKey: "deviceId") { return id }
        let id = UUID().uuidString
        UserDefaults.standard.set(id, forKey: "deviceId")
        return id
    }()

    @discardableResult
    func send(_ method: String, _ path: String, query: [URLQueryItem] = [], body: (any Encodable)? = nil, timeout: TimeInterval? = nil) async throws -> (Data, Int) {
        var req = URLRequest(url: url(path, query: query))
        req.httpMethod = method
        if let timeout { req.timeoutInterval = timeout }
        req.setValue(Self.clientName, forHTTPHeaderField: "X-WrenTV-Client")
        req.setValue(Self.deviceId, forHTTPHeaderField: "X-WrenTV-Device")
        if let auth { req.setValue("Bearer \(try await auth.token())", forHTTPHeaderField: "Authorization") }
        if let body {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try Self.encoder.encode(body)
        }
        let (data, resp) = try await Self.session.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        if status >= 400 {
            // Not [String: String]: a stopped stream's also says "stopped": true.
            struct Body: Decodable { var error: String?; var profileGone: Bool?; var pinRequired: Bool?; var retryAfter: Int? }
            let b = try? JSONDecoder().decode(Body.self, from: data)
            if b?.profileGone == true { NotificationCenter.default.post(name: Self.profileGone, object: nil) }
            throw WrenTVError(message: b?.error ?? HTTPURLResponse.localizedString(forStatusCode: status), status: status,
                              profileGone: b?.profileGone ?? false, pinRequired: b?.pinRequired ?? false, retryAfter: b?.retryAfter)
        }
        return (data, status)
    }

    /// A subtitle file the app draws itself, and whether the server is done lining it up with the file.
    func subtitleText(_ path: String) async throws -> (String, Bool) {
        var req = URLRequest(url: url(path, query: []))
        req.setValue(Self.clientName, forHTTPHeaderField: "X-WrenTV-Client")
        req.setValue(Self.deviceId, forHTTPHeaderField: "X-WrenTV-Device")
        if let auth { req.setValue("Bearer \(try await auth.token())", forHTTPHeaderField: "Authorization") }
        let (data, resp) = try await Self.session.data(for: req)
        let http = resp as? HTTPURLResponse
        if let status = http?.statusCode, status >= 400 {
            throw WrenTVError(message: HTTPURLResponse.localizedString(forStatusCode: status), status: status)
        }
        return (String(decoding: data, as: UTF8.self), http?.value(forHTTPHeaderField: "X-Subtitle-Complete") != "false")
    }

    func get<T: Decodable>(_ path: String, query: [URLQueryItem] = []) async throws -> T {
        let (data, _) = try await send("GET", path, query: query)
        return try Self.decoder.decode(T.self, from: data)
    }

    func post<T: Decodable>(_ path: String, _ body: (any Encodable)? = nil) async throws -> T {
        let (data, _) = try await send("POST", path, body: body)
        return try Self.decoder.decode(T.self, from: data)
    }

    // MARK: Endpoints

    func serverInfo() async throws -> ServerInfo { try await get("/api/server") }

    /// Signs in with a server ticket from the account service; the server
    /// answers with a token of its own.
    func exchange(ticket: String, device: String) async throws -> AuthResponse {
        try await post("/api/auth/exchange", ["ticket": ticket, "device": device])
    }

    func login(username: String, password: String) async throws -> AuthResponse {
        try await post("/api/auth/login", ["username": username, "password": password, "device": await AppState.deviceName])
    }

    /// Collections the owner shows as rows on a library's page, in order.
    /// Older servers don't have them.
    func libraryRows(_ library: String) async throws -> [CollectionShelf] {
        do { return try await get("/api/libraries/\(library)/rows") } catch let e as WrenTVError where e.status == 404 { return [] }
    }

    /// A server-local sign-in code for a TV: a signed-in phone approves it.
    func startPair(device: String) async throws -> PairStart { try await post("/api/pair", ["device": device]) }
    func pollPair(_ code: String, secret: String) async throws -> PairPoll { try await post("/api/pair/\(code)/poll", ["secret": secret]) }

    func setupOwner(username: String, password: String) async throws -> AuthResponse {
        try await post("/api/setup/owner", ["username": username, "password": password, "displayName": username])
    }

    func me() async throws -> MeResponse { try await get("/api/me") }
    func home() async throws -> HomeResponse { try await get("/api/home") }
    func libraries() async throws -> [Library] { try await get("/api/libraries") }

    func items(library: String, sort: String, genre: String? = nil, unwatched: Bool = false) async throws -> ItemPage {
        var q: [URLQueryItem] = [.init(name: "sort", value: sort), .init(name: "limit", value: "5000")]
        if let genre { q.append(.init(name: "genre", value: genre)) }
        if unwatched { q.append(.init(name: "unwatched", value: "1")) }
        return try await get("/api/libraries/\(library)/items", query: q)
    }

    // Genres & collections
    func genres(library: String? = nil) async throws -> [GenreCount] {
        try await get("/api/genres", query: library.map { [.init(name: "libraryId", value: $0)] } ?? [])
    }

    func genreItems(_ genre: String, library: String? = nil, kind: String? = nil, sort: String = "title", unwatched: Bool = false) async throws -> ItemPage {
        var q: [URLQueryItem] = [.init(name: "genre", value: genre), .init(name: "sort", value: sort)]
        if let library { q.append(.init(name: "libraryId", value: library)) }
        if let kind { q.append(.init(name: "kind", value: kind)) }
        if unwatched { q.append(.init(name: "unwatched", value: "1")) }
        return try await get("/api/genres/items", query: q)
    }

    /// Collections whose names match, a franchise's among them.
    func searchCollections(_ q: String) async throws -> [WrenCollection] {
        try await get("/api/collections", query: [.init(name: "q", value: q)])
    }

    func collections(library: String? = nil) async throws -> [WrenCollection] {
        try await get("/api/collections", query: library.map { [.init(name: "libraryId", value: $0)] } ?? [])
    }

    /// What comes out from..to (YYYY-MM-DD, the device's own days); types is "all", "tv" or "movies".
    func calendar(from: String, to: String, types: String = "all") async throws -> CalendarResponse {
        try await get("/api/calendar", query: [
            .init(name: "from", value: from), .init(name: "to", value: to), .init(name: "types", value: types),
            .init(name: "movies", value: "library"), .init(name: "tz", value: String(TimeZone.current.secondsFromGMT())),
        ])
    }

    func collection(_ id: String, sort: String? = nil) async throws -> CollectionDetail {
        try await get("/api/collections/\(id)", query: sort.map { [.init(name: "sort", value: $0)] } ?? [])
    }

    func collectionPage(_ id: String, sort: String, offset: Int, limit: Int = 40) async throws -> CollectionPage {
        var q: [URLQueryItem] = [.init(name: "offset", value: "\(offset)"), .init(name: "limit", value: "\(limit)")]
        if !sort.isEmpty { q.append(.init(name: "sort", value: sort)) }
        return try await get("/api/collections/\(id)", query: q)
    }

    func addToCollection(_ id: String, items: [String]) async throws {
        try await send("POST", "/api/collections/\(id)/items", body: ["itemIds": items])
    }

    func removeFromCollection(_ id: String, item: String) async throws {
        try await send("DELETE", "/api/collections/\(id)/items/\(item)")
    }

    func itemCollections(_ id: String) async throws -> [String] { try await get("/api/items/\(id)/collections") }

    // Preferences follow the user across devices.
    func person(_ id: Int) async throws -> Person { try await get("/api/people/\(id)") }
    func company(_ id: Int) async throws -> Company { try await get("/api/companies/\(id)") }
    func prefs() async throws -> UserPrefs { try await get("/api/me/prefs") }
    /// Changes only whether the watchlist leaves out what's been watched.
    func setHideWatched(_ on: Bool) async throws { try await send("PATCH", "/api/me/prefs", body: ["hideWatched": on]) }
    func setPrefs(_ p: UserPrefs) async throws -> UserPrefs {
        let (data, _) = try await send("PATCH", "/api/me/prefs", body: p)
        return try Self.decoder.decode(UserPrefs.self, from: data)
    }

    // Simkl and Trakt: what's watched here is sent there, and its history imported.
    func tracker(_ t: Tracker) async throws -> TrackerStatus { try await get("/api/me/\(t.rawValue)") }
    func trackerLink(_ t: Tracker) async throws { try await send("POST", "/api/me/\(t.rawValue)/link") }
    func trackerCancelLink(_ t: Tracker) async throws { try await send("DELETE", "/api/me/\(t.rawValue)/link") }
    func trackerUnlink(_ t: Tracker) async throws { try await send("DELETE", "/api/me/\(t.rawValue)") }
    func trackerImport(_ t: Tracker) async throws { try await send("POST", "/api/me/\(t.rawValue)/import") }
    func trackerScrobble(_ t: Tracker, _ on: Bool) async throws { try await send("PATCH", "/api/me/\(t.rawValue)", body: ["scrobble": on]) }

    func stats(days: Int) async throws -> StatsResponse {
        let tz = TimeZone.current.secondsFromGMT()
        return try await get("/api/admin/stats", query: [.init(name: "days", value: String(days)), .init(name: "tz", value: String(tz))])
    }
    /// What's playing now, the bandwidth it takes and the machine's load.
    func activity() async throws -> ActivityResponse { try await get("/api/admin/activity") }
    /// CPU and memory over the last hour, six hours or day ("1h", "6h", "24h").
    func system(range: String) async throws -> SystemResponse {
        try await get("/api/admin/system", query: [.init(name: "range", value: range)])
    }
    func history(days: Int, user: String? = nil, kind: String? = nil, method: String? = nil, search: String? = nil,
                 offset: Int = 0, limit: Int = 50) async throws -> HistoryPage {
        var q: [URLQueryItem] = [.init(name: "days", value: String(days)), .init(name: "offset", value: String(offset)), .init(name: "limit", value: String(limit))]
        for (k, v) in [("user", user), ("kind", kind), ("method", method), ("q", search)] {
            if let v, !v.isEmpty { q.append(.init(name: k, value: v)) }
        }
        return try await get("/api/admin/history", query: q)
    }
    func viewers() async throws -> [Viewer] { try await get("/api/admin/viewers") }
    func viewer(_ id: String) async throws -> ViewerDetail { try await get("/api/admin/viewers/\(id)") }

    func item(_ id: String) async throws -> ItemDetail { try await get("/api/items/\(id)") }
    func extras(_ id: String) async throws -> Extras { try await get("/api/items/\(id)/extras") }
    func discoverHome() async throws -> DiscoverHome { try await get("/api/discover/home") }
    func catalog(type: String, sort: String, genre: Int?, page: Int, company: Int? = nil) async throws -> CatalogPage {
        try await get("/api/discover/browse", query: [.init(name: "type", value: type), .init(name: "sort", value: sort),
                                                      .init(name: "genre", value: genre.map(String.init) ?? ""), .init(name: "page", value: String(page)),
                                                      .init(name: "company", value: company.map(String.init) ?? "")])
    }
    func trending() async throws -> TrendingResponse { try await get("/api/discover/trending") }
    /// Logo paths by title id ("movie:<tmdbId>"), "" for a title without one.
    func titleLogos(_ ids: [String]) async throws -> [String: String] {
        try await get("/api/discover/logos", query: [.init(name: "ids", value: ids.joined(separator: ","))])
    }
    func search(_ q: String) async throws -> [Item] { try await get("/api/search", query: [.init(name: "q", value: q)]) }

    /// Returns the play response and whether the source is still pending (HTTP 202).
    func play(_ id: String, _ req: PlayRequest) async throws -> PlayResponse {
        // A first play can probe and index a remote file before answering.
        let (data, _) = try await send("POST", "/api/items/\(id)/play", body: req, timeout: 90)
        return try Self.decoder.decode(PlayResponse.self, from: data)
    }

    func versions(_ id: String) async throws -> VersionsResponse { try await get("/api/items/\(id)/versions") }

    /// Looks for new versions of a streamed movie or episode (a show means
    /// its next episode). `versions` says when it's over.
    func findVersions(_ id: String) async throws -> VersionsResponse { try await post("/api/items/\(id)/find-versions") }

    /// Has the server find subtitles in a language that fit what's playing.
    /// track is the file's own one to try first; wrong asks for another.
    func startAutoSubtitles(_ id: String, session: String, language: String, track: Int?, wrong: Bool) async throws -> AutoSubtitles {
        struct B: Encodable { var sessionId, language: String; var track: Int?; var wrong: Bool? }
        return try await post("/api/items/\(id)/subtitles/auto",
                              B(sessionId: session, language: language, track: track, wrong: wrong ? true : nil))
    }

    func autoSubtitles(_ id: String, session: String, language: String) async throws -> AutoSubtitles {
        try await get("/api/items/\(id)/subtitles/auto", query: [.init(name: "sid", value: session), .init(name: "lang", value: language)])
    }

    /// Searches the subtitle sites for an item, in the languages given (en,fr)
    /// or else the viewer's.
    func searchOnlineSubtitles(_ id: String, languages: String? = nil) async throws -> OnlineSubtitleSearch {
        let (data, _) = try await send("GET", "/api/items/\(id)/subtitles/online",
                                       query: languages.map { [.init(name: "lang", value: $0)] } ?? [], timeout: 40)
        return try Self.decoder.decode(OnlineSubtitleSearch.self, from: data)
    }

    /// Downloads a search result to the server; it comes back as a track of the session.
    func fetchOnlineSubtitle(_ id: String, _ sub: OnlineSubtitle, sessionId: String?) async throws -> SubtitleTrack {
        struct B: Encodable { var provider, id, language, name: String; var sessionId: String? }
        let (data, _) = try await send("POST", "/api/items/\(id)/subtitles/online",
                                       body: B(provider: sub.provider, id: sub.id, language: sub.language, name: sub.name, sessionId: sessionId), timeout: 60)
        return try Self.decoder.decode(SubtitleTrack.self, from: data)
    }

    /// Saves how far playback got. Returns the server owner's message when
    /// they've stopped this stream from the dashboard.
    @discardableResult
    func reportProgress(_ id: String, position: Double, duration: Double, paused: Bool? = nil,
                        health: PlaybackHealth = PlaybackHealth()) async -> String? {
        if case .stopped(let why) = await report(id, position: position, duration: duration, paused: paused, health: health) { return why }
        return nil
    }

    /// `reportProgress`, also telling whether the server answered at all.
    func report(_ id: String, position: Double, duration: Double, paused: Bool? = nil,
                health: PlaybackHealth = PlaybackHealth()) async -> ReportOutcome {
        struct P: Encodable {
            var position: Double; var duration: Double; var state: String?
            var sessionId: String?; var firstFrameMs: Int?; var stalls: Int?; var stallMs: Int?; var error: String?
        }
        do {
            try await send("POST", "/api/items/\(id)/progress", body: P(position: position, duration: duration, state: paused.map { $0 ? "paused" : "playing" },
                                                                      sessionId: health.sessionId, firstFrameMs: health.firstFrameMs, stalls: health.stalls, stallMs: health.stallMs, error: health.error))
        } catch let e as WrenTVError where e.status == 410 {
            return .stopped(e.message)
        } catch let e as WrenTVError {
            return RecoveryLimit.awayStatus(e.status) ? .away : .sent
        } catch is URLError {
            return .away
        } catch {}
        return .sent
    }

    /// Asks for a session's stream without reading it. The server brings back a
    /// session saved before a restart here, which can take a while.
    func streamState(_ path: String) async -> StreamState {
        var req = URLRequest(url: absolute(path))
        req.setValue("bytes=0-0", forHTTPHeaderField: "Range")
        req.cachePolicy = .reloadIgnoringLocalCacheData
        req.timeoutInterval = 70
        guard let (bytes, resp) = try? await URLSession.shared.bytes(for: req) else { return .away }
        bytes.task.cancel()
        switch (resp as? HTTPURLResponse)?.statusCode ?? 0 {
        case 404, 410: return .gone
        case 503: return .away
        default: return .there
        }
    }

    /// Waits up to 5 minutes for a server that stopped answering, then says
    /// whether the session is still there. nil when it never came back, or the
    /// task was cancelled.
    func waitForStream(_ path: String) async -> StreamState? {
        let until = Date().addingTimeInterval(300)
        while Date() < until {
            try? await Task.sleep(for: .seconds(2))
            if Task.isCancelled { return nil }
            var req = URLRequest(url: url("/api/server"))
            req.timeoutInterval = 8
            req.cachePolicy = .reloadIgnoringLocalCacheData
            guard let (_, resp) = try? await URLSession.shared.data(for: req),
                  (resp as? HTTPURLResponse)?.statusCode == 200 else { continue }
            let state = await streamState(path)
            if state != .away { return Task.isCancelled ? nil : state }
        }
        return nil
    }

    func setWatched(_ id: String, _ watched: Bool) async throws {
        try await send("POST", "/api/items/\(id)/watched", body: ["watched": watched])
    }

    /// Takes a movie, or an episode's show, off Continue Watching until it's
    /// watched again. Where it was left is kept.
    func hideFromContinue(_ id: String) async throws { try await send("DELETE", "/api/items/\(id)/continue") }

    // TV sign-in: a TV shows a code (and a QR of it); approving signs it in as this user.
    func pairInfo(_ code: String) async throws -> PairInfo { try await get("/api/pair/\(code)") }
    func approvePair(_ code: String) async throws { try await send("POST", "/api/pair/\(code)/approve") }

    // Watchlist
    func watchlist() async throws -> [Item] { try await get("/api/watchlist") }
    func setWatchlist(_ id: String, _ on: Bool) async throws {
        try await send(on ? "PUT" : "DELETE", "/api/items/\(id)/watchlist")
    }

    // Live TV
    func liveChannels() async throws -> [LiveChannel] {
        let r: LiveChannelsResponse = try await get("/api/livetv/channels")
        return r.channels
    }
    func liveGuide(hours: Int) async throws -> [LiveGuideChannel] {
        let r: LiveGuideResponse = try await get("/api/livetv/guide", query: [.init(name: "hours", value: String(hours))])
        return r.channels
    }
    /// hls asks the server to repackage plain TS channels as HLS, for AVPlayer.
    /// Plays a channel. A preview is the guide's muted picture: it doesn't
    /// count as watching the channel.
    func playChannel(_ id: String, hls: Bool, preview: Bool = false) async throws -> LivePlayResponse {
        try await post("/api/livetv/channels/\(id)/play", ["hls": hls, "preview": preview])
    }
    /// The channels with the viewer's favorites and recently watched.
    func liveLineup() async throws -> LiveChannelsResponse {
        try await get("/api/livetv/channels")
    }
    /// The guide from a time (now when nil) for some hours.
    func liveGuide(from: Date?, hours: Int) async throws -> [LiveGuideChannel] {
        var q = [URLQueryItem(name: "hours", value: String(hours))]
        if let from { q.append(.init(name: "from", value: String(Int(from.timeIntervalSince1970)))) }
        let r: LiveGuideResponse = try await get("/api/livetv/guide", query: q)
        return r.channels
    }
    func liveSearch(_ q: String) async throws -> LiveSearchResult {
        try await get("/api/livetv/search", query: [.init(name: "q", value: q), .init(name: "limit", value: "40")])
    }
    func setLiveFavorite(_ id: String, _ on: Bool) async throws {
        _ = try await send(on ? "PUT" : "DELETE", "/api/livetv/favorites/\(id)")
    }
    /// Live TV at a glance: games on now and coming up, the viewer's shows and channels, what's on by kind.
    func liveOverview() async throws -> [LiveShelf] {
        let r: LiveOverview = try await get("/api/livetv/overview")
        return (r.shelves ?? []).filter { !$0.tiles.isEmpty }
    }
    /// Follows a show, or stops: its airings gather on the overview.
    func setLiveShow(_ title: String, _ on: Bool) async throws {
        struct Body: Encodable { var title: String; var on: Bool }
        _ = try await send("POST", "/api/livetv/shows", body: Body(title: title, on: on))
    }
    func liveLogoURL(_ logo: String?) -> URL? {
        guard let logo, !logo.isEmpty else { return nil }
        if logo.hasPrefix("http://") || logo.hasPrefix("https://") { return URL(string: logo) }
        return absolute(logo)
    }

    func stopSession(_ sid: String) async {
        _ = try? await send("DELETE", "/api/sessions/\(sid)")
    }
    /// Ends someone's stream from the dashboard: their player stops and shows the message.
    func killSession(_ sid: String, message: String) async throws {
        try await send("DELETE", "/api/sessions/\(sid)", query: [.init(name: "kill", value: "1"), .init(name: "message", value: message)])
    }

    // Streaming
    func discoverSearch(_ q: String) async throws -> DiscoverSearch {
        try await get("/api/discover/search", query: [.init(name: "q", value: q)])
    }
    func addStreamTitle(tmdbId: Int, mediaType: String) async throws -> Item {
        struct B: Encodable { var tmdbId: Int; var mediaType: String }
        let body = B(tmdbId: tmdbId, mediaType: mediaType)
        // One quiet retry: a slow or failed first answer usually clears, while
        // a refusal (can't stream, unknown title) is shown as it is.
        do {
            return try await post("/api/streaming/titles", body)
        } catch let e as WrenTVError where (400..<500).contains(e.status) {
            throw e
        } catch {
            return try await post("/api/streaming/titles", body)
        }
    }
    /// Readies titles' detail pages on the server (details, artwork, cast).
    func warmTitles(_ ids: [String]) async throws {
        try await send("POST", "/api/discover/warm", query: [.init(name: "ids", value: ids.joined(separator: ","))])
    }
    /// A link to save the item's file on this device; status "pending" while
    /// a streamed title is still being found.
    func deviceDownload(_ id: String, fileId: String?) async throws -> DeviceDownload {
        try await post("/api/items/\(id)/download", ["fileId": fileId ?? ""])
    }

    // Admin
    func serverDownload(_ id: String) async throws -> Int {
        let r: [String: Int] = try await post("/api/items/\(id)/server-download")
        return r["queued"] ?? 0
    }
    func forgetStreams(_ id: String) async throws { try await send("DELETE", "/api/items/\(id)/streams") }
    func serverDownloads() async throws -> [ServerDownload] { try await get("/api/admin/downloads") }
    func cancelServerDownload(_ id: String) async throws { try await send("DELETE", "/api/admin/downloads/\(id)") }
    func retryServerDownload(_ id: String) async throws { try await send("POST", "/api/admin/downloads/\(id)/retry") }
    func checkDebrid(provider: String, key: String) async throws -> DebridAccount {
        try await post("/api/admin/streaming/check-debrid", ["provider": provider, "key": key])
    }
    func checkAddon(_ url: String) async throws -> AddonSetting {
        let r: [String: String] = try await post("/api/admin/streaming/check-addon", ["url": url])
        return AddonSetting(name: r["name"] ?? "", url: r["url"] ?? url, enabled: true)
    }
    func users() async throws -> [ServerUser] { try await get("/api/users") }
    func setUserLimits(_ id: String, _ l: UserLimitsPatch) async throws {
        struct B: Encodable { var limits: UserLimitsPatch }
        try await send("PATCH", "/api/users/\(id)", body: B(limits: l))
    }
    func settings() async throws -> ServerSettings { try await get("/api/admin/settings") }
    func patchSettings(_ patch: [String: AnyEncodable]) async throws -> ServerSettings {
        let (data, _) = try await send("PATCH", "/api/admin/settings", body: patch)
        return try Self.decoder.decode(ServerSettings.self, from: data)
    }
    func createLibrary(name: String, type: String, paths: [String]) async throws -> Library {
        struct B: Encodable { var name: String; var type: String; var paths: [String] }
        return try await post("/api/libraries", B(name: name, type: type, paths: paths))
    }
    func deleteLibrary(_ id: String) async throws { try await send("DELETE", "/api/libraries/\(id)") }
    func scanLibrary(_ id: String) async throws { try await send("POST", "/api/libraries/\(id)/scan") }

    /// Server-sent events: library changes and scans.
    func events() -> AsyncThrowingStream<ServerEvent, Error> {
        AsyncThrowingStream { cont in
            let task = Task {
                var req = URLRequest(url: url("/api/events"))
                req.timeoutInterval = .infinity
                do {
                    if let auth { req.setValue("Bearer \(try await auth.token())", forHTTPHeaderField: "Authorization") }
                    let (bytes, _) = try await URLSession.shared.bytes(for: req)
                    for try await line in bytes.lines where line.hasPrefix("data:") {
                        let json = line.dropFirst(5).trimmingCharacters(in: .whitespaces)
                        if let ev = try? Self.decoder.decode(ServerEvent.self, from: Data(json.utf8)) {
                            cont.yield(ev)
                        }
                    }
                    cont.finish()
                } catch {
                    cont.finish(throwing: error)
                }
            }
            cont.onTermination = { _ in task.cancel() }
        }
    }
}

struct AnyEncodable: Encodable {
    let value: any Encodable
    init(_ value: any Encodable) { self.value = value }
    func encode(to encoder: Encoder) throws { try value.encode(to: encoder) }
}

/// A collection's one shelf, loaded a page at a time as it's browsed toward
/// the end. Pagers live while the app runs (`of`), so coming back to a
/// collection finds the pages it had.
@MainActor @Observable
final class CollectionPager {
    let id: String
    let sort: String
    private(set) var collection: WrenCollection?
    /// Loaded so far; only ever appended to.
    private(set) var entries: [TitleView] = []
    private(set) var total = -1
    private(set) var countLabel = ""
    private(set) var loading = false
    /// Why the last page didn't load; the retry card loads it again.
    private(set) var error: String?
    private var tick = -1

    static let ahead = 15
    private static var pagers: [String: CollectionPager] = [:]

    static func of(_ id: String, sort: String) -> CollectionPager {
        if let p = pagers["\(id):\(sort)"] { return p }
        let p = CollectionPager(id: id, sort: sort)
        pagers["\(id):\(sort)"] = p
        return p
    }

    private init(id: String, sort: String) {
        self.id = id
        self.sort = sort
    }

    var done: Bool { total >= 0 && entries.count >= total }

    /// Loads the first page, again after `refresh` changes.
    func start(_ api: WrenTVAPI, refresh: Int) async {
        if tick == refresh && (total >= 0 || loading) { return }
        tick = refresh
        entries = []
        total = -1
        error = nil
        await load(api)
    }

    /// Loads the next page when entry `index` is within `ahead` of the end.
    func appeared(_ index: Int, _ api: WrenTVAPI) {
        guard index >= entries.count - Self.ahead, error == nil else { return }
        Task { await load(api) }
    }

    func retry(_ api: WrenTVAPI) {
        error = nil
        Task { await load(api) }
    }

    private func load(_ api: WrenTVAPI) async {
        guard !loading, !done else { return }
        loading = true
        defer { loading = false }
        let from = entries.count
        do {
            let p = try await api.collectionPage(id, sort: sort, offset: from)
            guard entries.count == from else { return }
            collection = p.collection
            countLabel = p.countLabel
            var seen = Set(entries.map(\.entryKey))
            entries += p.entries.filter { seen.insert($0.entryKey).inserted }
            total = p.entries.isEmpty ? entries.count : p.total
            error = nil
        } catch {
            self.error = error.localizedDescription
        }
    }
}
