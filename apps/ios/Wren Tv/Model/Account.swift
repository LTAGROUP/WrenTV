import Foundation

/// A signed-in Wren TV account (Supabase Auth session).
struct AccountSession: Codable, Sendable {
    var accessToken: String
    var refreshToken: String
    var expiresAt: Double
    var email: String
}

extension SupabaseInfo {
    /// The Wren TV account service. The publishable key is public: every
    /// account server hands it to its clients in /api/server.
    static let wrenTV = SupabaseInfo(url: "https://buycndonhmcafzzcvmgu.supabase.co",
                                     publishableKey: "sb_publishable_vNiXbucy_8L_RQBFPoBPvA_HNZv1i15")
}

extension AccountSession {
    /// The account's user id, from the access token.
    var userId: String? {
        let parts = accessToken.split(separator: ".")
        guard parts.count > 1 else { return nil }
        var b64 = parts[1].replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
        while b64.count % 4 != 0 { b64 += "=" }
        guard let data = Data(base64Encoded: b64),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return nil }
        return obj["sub"] as? String
    }
}

/// A server this account owns or has been shared, as the account service lists it.
struct AccountServer: Decodable, Identifiable, Hashable {
    var id: String
    var name: String
    var owner_id: String
    var local_urls: [String]?
    var public_url: String?
    var remote_url: String?
    var last_seen_at: String?

    var lastSeen: Date? {
        guard let s = last_seen_at else { return nil }
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        if let d = f.date(from: s) { return d }
        f.formatOptions = [.withInternetDateTime]
        return f.date(from: s)
    }

    /// Every address the server published, best first.
    var candidates: [URL] {
        AddressPicker.candidates(entered: nil, localUrls: local_urls ?? [], publicUrl: public_url, remoteUrl: remote_url)
    }
}

/// Talks to the Wren TV account service (Supabase Auth over REST).
struct AccountClient: Sendable {
    let url: URL
    let publishableKey: String

    init(_ info: SupabaseInfo) {
        url = URL(string: info.url)!
        publishableKey = info.publishableKey
    }

    /// Keychain account under which the session is stored; shared by every
    /// server that uses the same account service.
    var keychainKey: String { "account:" + url.absoluteString }

    private struct TokenResponse: Decodable {
        var access_token: String?
        var refresh_token: String?
        var expires_in: Double?
        var expires_at: Double?
        var user: U?
        struct U: Decodable { var email: String? }
    }

    private struct ErrorResponse: Decodable {
        var msg: String?
        var message: String?
        var error_description: String?
        var error: String?
    }

    private func request(_ path: String, body: [String: Any], bearer: String? = nil) async throws -> Data {
        var req = URLRequest(url: URL(string: path, relativeTo: url)!)
        req.httpMethod = "POST"
        req.setValue(publishableKey, forHTTPHeaderField: "apikey")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let bearer { req.setValue("Bearer \(bearer)", forHTTPHeaderField: "Authorization") }
        req.httpBody = try JSONSerialization.data(withJSONObject: body)
        let (data, resp) = try await URLSession.shared.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        if status >= 400 {
            let e = try? JSONDecoder().decode(ErrorResponse.self, from: data)
            let msg = e?.msg ?? e?.error_description ?? e?.message ?? e?.error ?? HTTPURLResponse.localizedString(forStatusCode: status)
            throw WrenTVError(message: msg.prefix(1).uppercased() + msg.dropFirst(), status: status)
        }
        return data
    }

    private func session(from data: Data, email fallback: String) throws -> AccountSession? {
        let t = try JSONDecoder().decode(TokenResponse.self, from: data)
        guard let access = t.access_token, let refresh = t.refresh_token else { return nil }
        let expires = t.expires_at ?? Date().timeIntervalSince1970 + (t.expires_in ?? 3600)
        return AccountSession(accessToken: access, refreshToken: refresh, expiresAt: expires, email: t.user?.email ?? fallback)
    }

    func signIn(email: String, password: String) async throws -> AccountSession {
        let data = try await request("/auth/v1/token?grant_type=password", body: ["email": email, "password": password])
        guard let s = try session(from: data, email: email) else { throw WrenTVError(message: "Sign-in failed") }
        return s
    }

    /// Returns nil when the account must confirm its email before signing in.
    func signUp(email: String, password: String, name: String) async throws -> AccountSession? {
        let data = try await request("/auth/v1/signup", body: ["email": email, "password": password, "data": ["display_name": name]])
        guard let s = try session(from: data, email: email) else { return nil }
        return s
    }

    func refresh(_ s: AccountSession) async throws -> AccountSession {
        let data = try await request("/auth/v1/token?grant_type=refresh_token", body: ["refresh_token": s.refreshToken])
        guard let n = try session(from: data, email: s.email) else { throw WrenTVError(message: "Your sign-in expired", status: 401) }
        return n
    }

    func signOut(_ s: AccountSession) async {
        _ = try? await request("/auth/v1/logout", body: [:], bearer: s.accessToken)
    }

    /// Deletes the account for good. The account service checks the password
    /// itself; signing in first gives it a token that can't have expired.
    func deleteAccount(email: String, password: String) async throws {
        let fresh: AccountSession
        do {
            fresh = try await signIn(email: email, password: password)
        } catch let e as WrenTVError where e.status == 400 {
            throw WrenTVError(message: "That password isn't right.", status: 400)
        }
        _ = try await request("/functions/v1/delete-account", body: ["password": password], bearer: fresh.accessToken)
    }

    struct ServerAddresses: Decodable {
        var local_urls: [String]?
        var public_url: String?
        var remote_url: String?
    }

    /// The addresses a server published in its heartbeat (visible to its
    /// owner and the accounts it's shared with).
    func addresses(server id: String, accessToken: String) async -> ServerAddresses? {
        guard var c = URLComponents(url: URL(string: "/rest/v1/servers", relativeTo: url)!, resolvingAgainstBaseURL: true) else { return nil }
        c.queryItems = [.init(name: "id", value: "eq." + id), .init(name: "select", value: "local_urls,public_url,remote_url")]
        guard let u = c.url else { return nil }
        var req = URLRequest(url: u)
        req.setValue(publishableKey, forHTTPHeaderField: "apikey")
        req.setValue("Bearer \(accessToken)", forHTTPHeaderField: "Authorization")
        guard let (data, resp) = try? await URLSession.shared.data(for: req),
              (resp as? HTTPURLResponse)?.statusCode == 200 else { return nil }
        return (try? JSONDecoder().decode([ServerAddresses].self, from: data))?.first
    }

    /// The servers this account owns or has been shared, most recently seen first.
    func servers(_ s: AccountSession) async throws -> [AccountServer] {
        var c = URLComponents(url: URL(string: "/rest/v1/servers", relativeTo: url)!, resolvingAgainstBaseURL: true)!
        c.queryItems = [.init(name: "select", value: "id,name,owner_id,local_urls,public_url,remote_url,last_seen_at"),
                        .init(name: "order", value: "last_seen_at.desc.nullslast")]
        var req = URLRequest(url: c.url!)
        req.setValue(publishableKey, forHTTPHeaderField: "apikey")
        req.setValue("Bearer \(s.accessToken)", forHTTPHeaderField: "Authorization")
        let (data, resp) = try await URLSession.shared.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        if status >= 400 { throw WrenTVError(message: "Couldn't load your servers", status: status) }
        return try JSONDecoder().decode([AccountServer].self, from: data)
    }

    struct LinkedDevice: Decodable { var deviceName: String }

    /// Looks up (check) or approves a sign-in code a TV shows before it knows
    /// any server; approving signs the TV in to this account.
    func linkDevice(code: String, check: Bool, accessToken: String) async throws -> LinkedDevice {
        var req = URLRequest(url: URL(string: "/functions/v1/link-device", relativeTo: url)!)
        req.httpMethod = "POST"
        req.setValue(publishableKey, forHTTPHeaderField: "apikey")
        req.setValue("Bearer \(accessToken)", forHTTPHeaderField: "Authorization")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONSerialization.data(withJSONObject: ["code": code, "check": check])
        let (data, resp) = try await URLSession.shared.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        if status >= 400 {
            let msg = (try? JSONDecoder().decode([String: String].self, from: data))?["error"]
            throw WrenTVError(message: msg ?? HTTPURLResponse.localizedString(forStatusCode: status), status: status)
        }
        return try JSONDecoder().decode(LinkedDevice.self, from: data)
    }

    /// A sign-in code shown on a TV until a signed-in phone or browser approves it.
    struct DeviceLink: Decodable, Sendable {
        var code: String
        var device_secret: String
    }

    /// Asks for a code to show on this TV; anyone signed in on a phone or
    /// browser can approve it.
    func startLink(deviceName: String, platform: String) async throws -> DeviceLink {
        let data = try await request("/rest/v1/rpc/create_device_link", body: ["p_device_name": deviceName, "p_platform": platform])
        guard let link = try JSONDecoder().decode([DeviceLink].self, from: data).first else { throw WrenTVError(message: "Couldn't get a sign-in code") }
        return link
    }

    /// The TV's own session once the code is approved; nil while waiting.
    /// Throws (404) once the code has expired.
    func pollLink(_ link: DeviceLink) async throws -> AccountSession? {
        struct Poll: Decodable { var status: String; var token_hash: String? }
        let data = try await request("/rest/v1/rpc/poll_device_link", body: ["p_code": link.code, "p_device_secret": link.device_secret])
        guard let p = try JSONDecoder().decode([Poll].self, from: data).first else { return nil }
        switch p.status {
        case "expired": throw WrenTVError(message: "This code has expired", status: 404)
        case "approved": break
        default: return nil
        }
        guard let hash = p.token_hash else { return nil }
        let verified = try await request("/auth/v1/verify", body: ["type": "magiclink", "token_hash": hash])
        guard let s = try session(from: verified, email: "") else { throw WrenTVError(message: "Sign-in failed") }
        return s
    }

    /// A ticket that signs this account in to one media server. The server
    /// redeems it with the account service to learn who is signing in; it
    /// works once, for that server only, for two minutes. This is what a
    /// media server is given instead of the account's own token, which
    /// would work everywhere.
    func serverTicket(server id: String, accessToken: String) async throws -> String {
        let data = try await request("/rest/v1/rpc/issue_server_ticket", body: ["p_server_id": id], bearer: accessToken)
        guard let ticket = try? JSONDecoder().decode(String.self, from: data), !ticket.isEmpty else {
            throw WrenTVError(message: "Couldn't sign in to the server")
        }
        return ticket
    }

    /// Servers other people want to share with this account, waiting for an
    /// answer. Empty when they can't be loaded: the server list still works.
    func invites(_ s: AccountSession) async -> [ServerInvite] {
        guard let data = try? await request("/rest/v1/rpc/my_invites", body: [:], bearer: s.accessToken) else { return [] }
        return (try? JSONDecoder().decode([ServerInvite].self, from: data)) ?? []
    }

    /// Accepts or declines an invite. Only an accepted one gives access.
    /// False when it's no longer there.
    func answerInvite(_ id: String, accept: Bool, _ s: AccountSession) async throws -> Bool {
        let data = try await request("/rest/v1/rpc/answer_invite", body: ["p_invite_id": id, "p_accept": accept], bearer: s.accessToken)
        return (try? JSONDecoder().decode(Bool.self, from: data)) ?? false
    }
}

/// Someone's offer to share their server with this account.
struct ServerInvite: Decodable, Identifiable, Hashable, Sendable {
    var id: String
    var server_name: String
    var from_name: String
    var from_email: String

    /// Who sent it. The email is always there: anyone can pick any name.
    var from: String { from_name.isEmpty ? from_email : "\(from_name), \(from_email)" }
}

/// Supplies the bearer token for media-server requests.
///
/// A server only ever gets a token it issued itself: a local sign-in, or the
/// token it gave in exchange for a server ticket. The Wren TV account's own
/// token works on the account service and on every server the account can
/// use, so it goes to the account service alone (`accountToken`), never to a
/// media server.
actor TokenSource {
    private enum Kind {
        case local(String)
        /// The server's own token, and the account it was issued to.
        case account(AccountClient, AccountSession, serverToken: String)
    }

    private var kind: Kind
    private var refreshing: Task<AccountSession, Error>?
    /// The last failed refresh. A rejected refresh token is never retried, and
    /// other failures wait a while, so a broken sign-in can't hammer the
    /// account service (which rate-limits every device on the same network).
    private var failure: (error: Error, at: Date, final: Bool)?

    init(localToken: String) { kind = .local(localToken) }
    init(account: AccountClient, session: AccountSession, serverToken: String) {
        kind = .account(account, session, serverToken: serverToken)
    }

    /// The same sign-in, with the token of another profile.
    func opening(_ token: String) -> TokenSource {
        switch kind {
        case .local: TokenSource(localToken: token)
        case .account(let c, let s, _): TokenSource(account: c, session: s, serverToken: token)
        }
    }

    var email: String? {
        if case .account(_, let s, _) = kind { return s.email }
        return nil
    }

    var accountSession: AccountSession? {
        if case .account(_, let s, _) = kind { return s }
        return nil
    }

    /// The bearer for the media server.
    func token() async throws -> String {
        switch kind {
        case .local(let t): return t
        case .account(_, _, let serverToken): return serverToken
        }
    }

    func setServerToken(_ t: String) {
        if case .account(let c, let s, _) = kind { kind = .account(c, s, serverToken: t) }
    }

    /// The account's own token, refreshed when it is about to expire. Only
    /// for requests to the account service.
    func accountToken() async throws -> String {
        guard case .account(let client, var s, let serverToken) = kind else {
            throw WrenTVError(message: "Not signed in to a Wren TV account", status: 401)
        }
        if s.expiresAt - 60 > Date().timeIntervalSince1970 { return s.accessToken }
        // Another part of the app may have refreshed already; its refresh
        // token replaced ours, which is now spent.
        if let saved = Keychain.session(for: client.keychainKey), saved.refreshToken != s.refreshToken, saved.expiresAt > s.expiresAt {
            s = saved
            kind = .account(client, saved, serverToken: serverToken)
            failure = nil
            if s.expiresAt - 60 > Date().timeIntervalSince1970 { return s.accessToken }
        }
        if let f = failure {
            if f.final { throw WrenTVError(message: "Your sign-in expired", status: 401) }
            if Date().timeIntervalSince(f.at) < 30 { throw f.error }
        }
        let task = refreshing ?? Task { [s] in try await client.refresh(s) }
        refreshing = task
        defer { refreshing = nil }
        do {
            let fresh = try await task.value
            // The server token may have been set while this waited.
            var current = serverToken
            if case .account(_, _, let t) = kind { current = t }
            kind = .account(client, fresh, serverToken: current)
            failure = nil
            Keychain.setSession(fresh, for: client.keychainKey)
            return fresh.accessToken
        } catch {
            let status = (error as? WrenTVError)?.status ?? 0
            let final = status == 400 || status == 401 || status == 403
            failure = (error, Date(), final)
            if final { throw WrenTVError(message: "Your sign-in expired", status: 401) }
            throw error
        }
    }
}

extension Keychain {
    static func session(for key: String) -> AccountSession? {
        guard let s = get(key) else { return nil }
        return try? JSONDecoder().decode(AccountSession.self, from: Data(s.utf8))
    }

    /// Where a media server's own token for this account is kept.
    static func serverTokenKey(_ serverId: String) -> String { "server-token:" + serverId }

    static func setSession(_ s: AccountSession?, for key: String) {
        set(s.flatMap { (try? JSONEncoder().encode($0)).flatMap { String(data: $0, encoding: .utf8) } }, for: key)
    }
}
