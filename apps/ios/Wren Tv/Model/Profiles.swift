import Foundation
import Observation

// Profiles: several people on one account, each with their own history,
// watchlist and settings. The server keeps them and says who a token is for,
// so switching means swapping the app's token for another person's.
//
// Only the open profile's token is ever saved. The one from signing in is the
// main profile's, and keeping it beside a child's would be a way around its PIN.

struct Profile: Codable, Hashable, Identifiable, Sendable {
    let id: String
    var name: String
    /// One of `Monster.all`, unless a newer app picked it.
    var avatar: String
    /// "#rrggbb", or nil for the monster's own.
    var color: String?
    /// The account's first profile, which looks after the others.
    var main: Bool
    var kids: Bool
    var kidsRating: String?
    var hasPin: Bool
}

struct ProfileList: Codable, Sendable {
    var profiles: [Profile]
    /// The open profile may add, change and delete the others.
    var canManage: Bool
    /// A new account that hasn't picked a name and monster yet.
    var setup: Bool
}

/// What to change about a profile. Whatever is nil stays as it is.
struct ProfileChange: Encodable, Sendable {
    var name: String?
    var avatar: String?
    /// "" for the monster's own.
    var color: String?
    var kids: Bool?
    var kidsRating: String?
    /// Four numbers, or "" to remove it.
    var pin: String?
}

struct OpenedProfile: Codable, Sendable {
    var token: String
    var profile: Profile
}

extension WrenTVAPI {
    func profiles() async throws -> ProfileList { try await get("/api/me/profiles") }

    func openProfile(_ id: String, pin: String?) async throws -> OpenedProfile {
        try await post("/api/me/profiles/\(id)/open", pin.map { ["pin": $0] } ?? [:])
    }

    func createProfile(_ c: ProfileChange) async throws -> Profile { try await post("/api/me/profiles", c) }

    func changeProfile(_ id: String, _ c: ProfileChange) async throws -> Profile {
        let (data, _) = try await send("PATCH", "/api/me/profiles/\(id)", body: c)
        return try Self.decoder.decode(Profile.self, from: data)
    }

    func deleteProfile(_ id: String) async throws { try await send("DELETE", "/api/me/profiles/\(id)") }

    /// Takes the main profile's PIN away and opens it: `ticket` from signing
    /// in to the account again, or `password` for a username made on the server.
    func resetMainPIN(_ proof: [String: String]) async throws -> OpenedProfile {
        try await post("/api/me/profiles/reset-pin", proof)
    }
}

/// A page about profiles, over the whole app.
enum ProfilePage: Hashable {
    case who, setup, manage, add, news
    case edit(String)
    /// Asks for this one's PIN.
    case open(String)
}

/// The account's profiles, and the page about them that's open.
@MainActor
@Observable
final class ProfileStore {
    fileprivate(set) var list: [Profile] = []
    fileprivate(set) var canManage = false
    var page: ProfilePage?
    /// Said above Who's watching, when something changed.
    var note: String?
    /// Just opened: greeted while their pages load.
    fileprivate(set) var greeting: Profile?
    /// Signed in, but nobody has said who's watching yet.
    fileprivate(set) var waiting: WrenTVAPI?
    /// Where the open profile's token is kept.
    @ObservationIgnored fileprivate(set) var key = ""

    var main: Profile? { list.first(where: \.main) }

    fileprivate func take(_ l: ProfileList) {
        list = l.profiles
        canManage = l.canManage
    }

    func clear() {
        list = []
        canManage = false
        page = nil
        note = nil
        greeting = nil
        waiting = nil
    }

    /// Ask who's watching each time the app opens, rather than going to the
    /// last one. Kept on this device.
    static let askKey = "askWhosWatching"
    #if os(tvOS)
    /// A TV is everyone's, so it always asks.
    fileprivate static let asks = true
    #else
    fileprivate static var asks: Bool { UserDefaults.standard.bool(forKey: askKey) }
    #endif
}

extension AppState {
    /// Who's watching. Nil on a server from before profiles.
    var profile: Profile? { profiles.list.first { $0.id == user?.id } }
    var viewerName: String { profile?.name ?? user?.displayName ?? "" }
    var isKids: Bool { profile?.kids == true }

    // MARK: Coming in

    /// Signed in: goes to the profile the token names, or asks who's watching.
    /// `fresh` when the token came from signing in just now, so it's the main
    /// profile's whoever is holding the device.
    func arrive(api: WrenTVAPI, me: MeResponse, key: String, fresh: Bool) async {
        profiles.key = key
        if server?.profiles == true {
            do {
                let l = try await api.profiles()
                profiles.take(l)
                if l.canManage, l.setup { return wait(api, .setup) }
                let choice = l.profiles.count > 1 || l.profiles.contains(where: \.hasPin)
                if choice, fresh || ProfileStore.asks { return wait(api, .who) }
            } catch {
                // Never past a PIN just because the list didn't load.
                if fresh || ProfileStore.asks { accessIssue = error.localizedDescription; return }
                if let p = me.profile { profiles.take(ProfileList(profiles: [p], canManage: false, setup: false)) }
            }
        } else {
            profiles.clear()
        }
        await admit(api: api, me: me)
    }

    private func wait(_ api: WrenTVAPI, _ page: ProfilePage) {
        profiles.waiting = api
        profiles.page = page
    }

    private func admit(api: WrenTVAPI, me: MeResponse) async {
        if let token = try? await api.auth?.token(), Keychain.get(profiles.key) != token { Keychain.set(token, for: profiles.key) }
        profiles.waiting = nil
        profiles.page = nil
        profiles.note = nil
        limits = me.limits
        downloads.show(for: me.user.id, main: profiles.main?.id ?? me.user.id, others: profiles.list.map(\.id))
        signedIn(api: api, user: me.user)
        // Told once that others can have their own.
        let told = "profilesNews:" + me.user.id
        if profiles.canManage, profiles.list.count == 1, !UserDefaults.standard.bool(forKey: told) {
            UserDefaults.standard.set(true, forKey: told)
            profiles.page = .news
        }
    }

    /// Goes in as the profile that's open but waiting, once it's set up.
    func enterWaitingProfile() async throws {
        guard let api = profiles.waiting else { return profiles.page = nil }
        let me = try await api.me()
        UserDefaults.standard.set(true, forKey: "profilesNews:" + me.user.id)
        await admit(api: api, me: me)
    }

    // MARK: Switching

    /// The client for changing profiles: the open one's, or the waiting one's.
    private var profileAPI: WrenTVAPI? { profiles.waiting ?? api }

    func openProfile(_ p: Profile, pin: String? = nil) async throws {
        guard let old = profileAPI else { return }
        let r = try await old.openProfile(p.id, pin: pin)
        try await become(r, from: old)
    }

    /// Opens the main profile to add or change the others, while the app is
    /// still asking who's watching.
    func unlockMainProfile(pin: String?) async throws {
        guard let old = profiles.waiting, let main = profiles.main else { return }
        let r = try await old.openProfile(main.id, pin: pin)
        let api = await old.opening(r.token)
        profiles.waiting = api
        profiles.take(try await api.profiles())
    }

    private func become(_ r: OpenedProfile, from old: WrenTVAPI) async throws {
        let next = await old.opening(r.token)
        let me = try await next.me()
        let list = try await next.profiles()
        forgetViewer()
        profiles.take(list)
        profiles.greeting = r.profile
        await admit(api: next, me: me)
        Task {
            try? await Task.sleep(for: .seconds(1.1))
            if profiles.greeting?.id == r.profile.id { profiles.greeting = nil }
        }
    }

    /// Removes the main profile's forgotten PIN and opens it, for whoever
    /// knows the account's password.
    func resetMainPIN(password: String) async throws {
        guard let old = profileAPI else { return }
        guard let session = await old.auth?.accountSession else {
            return try await become(try await old.resetMainPIN(["password": password]), from: old)
        }
        let fresh: AccountSession
        do {
            fresh = try await accountClient.signIn(email: session.email, password: password)
        } catch let e as WrenTVError where e.status == 400 {
            throw WrenTVError(message: "That password isn’t right.", status: 400)
        }
        let ticket = try await accountClient.serverTicket(server: server?.serverId ?? "", accessToken: fresh.accessToken)
        try await become(try await old.resetMainPIN(["ticket": ticket]), from: old)
    }

    /// The open profile was deleted, here or on another device.
    func profileWasDeleted(api: WrenTVAPI) async {
        profiles.greeting = nil
        // Every page open at the time hears of it.
        guard let l = try? await api.profiles(), profiles.waiting == nil else { return }
        profiles.take(l)
        profiles.note = "That profile was deleted on another device."
        wait(api, .who)
        forgetViewer()
        user = nil
        self.api = nil
        limits = nil
        downloads.disconnect()
    }

    /// Asks who's watching again, as when the app opens: the TV has been left for hours.
    func askAgain() async {
        guard let api, profiles.waiting == nil, server?.profiles == true, let l = try? await api.profiles() else { return }
        guard l.profiles.count > 1 || l.profiles.contains(where: \.hasPin) else { return }
        profiles.take(l)
        wait(api, .who)
        forgetViewer()
        user = nil
        self.api = nil
        limits = nil
        downloads.disconnect()
    }

    // MARK: Changing them

    func refreshProfiles() async {
        guard server?.profiles == true, let api = profileAPI, let l = try? await api.profiles() else { return }
        profiles.take(l)
        if let me = profile, profiles.waiting == nil { downloads.show(for: me.id, main: profiles.main?.id ?? me.id, others: l.profiles.map(\.id)) }
    }

    /// Adds a profile, or changes the one with this ID.
    func saveProfile(_ id: String?, _ change: ProfileChange) async throws {
        guard let api = profileAPI else { return }
        if let id { _ = try await api.changeProfile(id, change) } else { _ = try await api.createProfile(change) }
        await refreshProfiles()
    }

    func deleteProfile(_ id: String) async throws {
        guard let api = profileAPI else { return }
        try await api.deleteProfile(id)
        await refreshProfiles()
    }
}

extension WrenTVAPI {
    /// The same server as someone else. It has a token source of its own, so
    /// what the last person's pages still send stays theirs.
    func opening(_ token: String) async -> WrenTVAPI {
        WrenTVAPI(baseURL: baseURL, auth: await auth?.opening(token))
    }
}

// MARK: Downloads

/// Whose downloads are on show.
struct DownloadViewer: Codable, Equatable {
    var id: String
    /// The account's main profile.
    var main: String
    var others: Set<String>

    /// Has no downloads.
    static let nobody = DownloadViewer(id: "", main: "-", others: [])
    static let key = "downloadsViewer"
    static var saved: DownloadViewer? {
        UserDefaults.standard.data(forKey: key).flatMap { try? JSONDecoder().decode(DownloadViewer.self, from: $0) }
    }

    static func save(_ v: DownloadViewer?) {
        UserDefaults.standard.set(v.flatMap { try? JSONEncoder().encode($0) }, forKey: key)
    }

    var isMain: Bool { id == main }

    init(id: String, main: String, others: [String]) {
        self.id = id
        self.main = main
        self.others = Set(others).subtracting([id])
    }

    /// The file is kept once, however many people downloaded it. The main
    /// profile also gets what nobody here downloaded: from before profiles,
    /// or a deleted one's.
    func has(_ owners: [String]?) -> Bool {
        let owners = owners ?? []
        return owners.contains(id) || (isMain && others.isDisjoint(with: owners))
    }
}

extension OfflineItem {
    /// As one viewer left it.
    func seen(by v: DownloadViewer) -> OfflineItem? {
        guard v.has(owners) else { return nil }
        guard owners != nil else { return self }
        var x = self
        x.position = places?[v.id] ?? 0
        return x
    }

    /// Notes that someone wants it. What was watched before profiles is the
    /// main profile's.
    mutating func claim(_ v: DownloadViewer) {
        if owners == nil { places = [v.main: position] }
        owners = (owners ?? [v.main]).filter { $0 != v.id } + [v.id]
    }
}
