import Foundation

// Who can use a server, for its owner's dashboard. Shares and invites belong
// to the account service, which lets only the server's owner change them.

/// Someone the server is shared with. No library list means all of them.
struct ServerShare: Decodable, Hashable, Sendable {
    var user_id: String
    var library_ids: [String]?
}

/// An invite its recipient hasn't answered yet.
struct SentInvite: Decodable, Hashable, Identifiable, Sendable {
    var id: String
    var email: String
    var library_ids: [String]?
}

struct AccountProfile: Decodable, Hashable, Sendable {
    var id: String
    var display_name: String?
    var email: String?
}

struct ServerSharing: Sendable {
    var shares: [ServerShare] = []
    var invites: [SentInvite] = []
    var profiles: [AccountProfile] = []
}

private struct RowFailure: Decodable {
    var message: String?
    var code: String?
}

extension AccountClient {
    private func rows<T: Decodable>(_ method: String, _ table: String, _ filters: [String: String], body: (any Encodable)? = nil,
                                    bearer: String) async throws -> [T] {
        var c = URLComponents(url: URL(string: "/rest/v1/" + table, relativeTo: url)!, resolvingAgainstBaseURL: true)!
        if !filters.isEmpty { c.queryItems = filters.map { .init(name: $0.key, value: $0.value) } }
        var req = URLRequest(url: c.url!)
        req.httpMethod = method
        req.setValue(publishableKey, forHTTPHeaderField: "apikey")
        req.setValue("Bearer \(bearer)", forHTTPHeaderField: "Authorization")
        if let body {
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
            req.httpBody = try JSONEncoder().encode(body)
        }
        if method != "GET" { req.setValue("return=representation", forHTTPHeaderField: "Prefer") }
        let (data, resp) = try await URLSession.shared.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        if status >= 400 {
            let f = try? JSONDecoder().decode(RowFailure.self, from: data)
            // 23505: that row exists already.
            throw WrenTVError(message: f?.code == "23505" ? "They've already been invited." : f?.message ?? "Couldn't reach your Wren TV account.", status: status)
        }
        return try JSONDecoder().decode([T].self, from: data)
    }

    /// Everyone a server is shared with, and the invites still waiting.
    func sharing(server id: String, accessToken t: String) async throws -> ServerSharing {
        async let shares: [ServerShare] = rows("GET", "server_shares", ["server_id": "eq." + id, "select": "user_id,library_ids", "order": "created_at"], bearer: t)
        async let invites: [SentInvite] = rows("GET", "share_invites", ["server_id": "eq." + id, "select": "id,email,library_ids", "order": "created_at"], bearer: t)
        var out = try await ServerSharing(shares: shares, invites: invites)
        if !out.shares.isEmpty {
            out.profiles = try await rows("GET", "profiles", ["id": "in.(" + out.shares.map(\.user_id).joined(separator: ",") + ")",
                                                              "select": "id,display_name,email"], bearer: t)
        }
        return out
    }

    func invite(_ email: String, server id: String, libraries: [String]?, accessToken t: String) async throws -> SentInvite {
        struct Row: Encodable {
            var server_id: String, email: String, library_ids: [String]?
        }
        let made: [SentInvite] = try await rows("POST", "share_invites", [:], body: Row(server_id: id, email: email, library_ids: libraries), bearer: t)
        guard let invite = made.first else { throw WrenTVError(message: "Couldn't save the invite.") }
        return invite
    }

    /// Emails an invite, or emails it again. It stands even when this fails.
    func emailInvite(_ id: String, accessToken t: String) async throws {
        var req = URLRequest(url: URL(string: "/functions/v1/invite-email", relativeTo: url)!)
        req.httpMethod = "POST"
        req.setValue(publishableKey, forHTTPHeaderField: "apikey")
        req.setValue("Bearer \(t)", forHTTPHeaderField: "Authorization")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONEncoder().encode(["inviteId": id])
        let (data, resp) = try await URLSession.shared.data(for: req)
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        if status >= 400 {
            struct Failure: Decodable { var error: String? }
            throw WrenTVError(message: (try? JSONDecoder().decode(Failure.self, from: data))?.error ?? "The email couldn't be sent.", status: status)
        }
    }

    func cancelInvite(_ id: String, accessToken t: String) async throws {
        let _: [SentInvite] = try await rows("DELETE", "share_invites", ["id": "eq." + id, "select": "id,email,library_ids"], bearer: t)
    }

    func setShare(server id: String, user: String, libraries: [String]?, accessToken t: String) async throws {
        // Spelled out, so "all libraries" is sent as null and not left out.
        struct Patch: Encodable {
            var library_ids: [String]?
            enum Key: CodingKey { case library_ids }
            func encode(to e: Encoder) throws {
                var c = e.container(keyedBy: Key.self)
                try c.encode(library_ids, forKey: .library_ids)
            }
        }
        let changed: [ServerShare] = try await rows("PATCH", "server_shares", ["server_id": "eq." + id, "user_id": "eq." + user, "select": "user_id,library_ids"],
                                                    body: Patch(library_ids: libraries), bearer: t)
        if changed.isEmpty { throw WrenTVError(message: "They no longer have access to this server.") }
    }

    func removeShare(server id: String, user: String, accessToken t: String) async throws {
        let _: [ServerShare] = try await rows("DELETE", "server_shares", ["server_id": "eq." + id, "user_id": "eq." + user, "select": "user_id,library_ids"], bearer: t)
    }
}

/// What an owner limits one viewer to. Every field is kept, so saving one
/// from a phone doesn't lose what only the server console can edit.
struct ViewerRules: Codable, Hashable, Sendable {
    struct Hours: Codable, Hashable, Sendable {
        var from: String
        var to: String
    }
    var maxRating: String?
    /// "allow" or "block" (the default), for titles without a rating.
    var unrated: String?
    var allowedHours: [String: [Hours]]?
    var timezone: String?
    var maxHeight: Int?
    /// Away from home.
    var maxKbps: Int?
    var allowTranscode: Bool?
    var localOnly: Bool?
}

struct ViewerRulesResponse: Codable, Sendable {
    var rules: ViewerRules
    /// Owners and admins, whom rules don't apply to.
    var exempt: Bool
}

/// A device someone has signed in with.
struct ViewerDevice: Codable, Hashable, Identifiable, Sendable {
    var id: String
    var name: String
    var client: String
    var version: String?
    var ip: String?
    var lastSeen: Int64
}

/// One press of play and how it went.
struct PlayAttempt: Codable, Hashable, Identifiable, Sendable {
    var id: String
    var userId: String?
    var userName: String
    var title: String
    var client: String
    var device: String?
    var method: String?
    var startedAt: Int64
    var outcome: String
    var error: String?
}

struct AttemptPage: Codable, Sendable {
    var total: Int
    var rows: [PlayAttempt]
}

extension WrenTVAPI {
    func rules(for user: String) async throws -> ViewerRulesResponse { try await get("/api/admin/viewers/\(user)/rules") }
    func setRules(_ r: ViewerRules, for user: String) async throws { try await send("PUT", "/api/admin/viewers/\(user)/rules", body: r) }
    func devices(of user: String) async throws -> [ViewerDevice] { try await get("/api/admin/viewers/\(user)/devices") }
    /// Signs someone out of every device, and stops what they're playing.
    func signOut(user: String) async throws { try await send("POST", "/api/users/\(user)/signout") }
    func deleteUser(_ id: String) async throws { try await send("DELETE", "/api/users/\(id)") }
    /// Libraries for an account that lives on this server only.
    func setLibraries(_ ids: [String], for user: String) async throws { try await send("PATCH", "/api/users/\(user)", body: ["libraryIds": ids]) }
    func attempts(days: Int, user: String, outcome: String, search: String, offset: Int, limit: Int) async throws -> AttemptPage {
        try await get("/api/admin/attempts", query: [.init(name: "days", value: String(days)), .init(name: "user", value: user), .init(name: "outcome", value: outcome),
                                                     .init(name: "q", value: search), .init(name: "offset", value: String(offset)), .init(name: "limit", value: String(limit))])
    }
}
