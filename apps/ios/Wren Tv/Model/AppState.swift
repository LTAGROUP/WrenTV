import UIKit
import Foundation
import Network
import Observation

@MainActor
@Observable
final class AppState {
    var serverURL: URL?
    var api: WrenTVAPI?
    /// Clear logos for titles the server doesn't have yet, for heroes.
    let logos = TitleLogos()
    var user: User?
    var server: ServerInfo?
    var libraries: [Library] = []
    /// Bumped when the server reports library changes; views reload on change.
    var refreshTick = 0
    /// The server's live TV channels, kept for flipping through them in the player.
    var liveChannels: [LiveChannel] = []
    /// The viewer's starred channels, and the ones they watched last.
    var liveFavorites: Set<String> = []
    var liveRecents: [String] = []
    /// The shows the viewer follows, as `liveShowKey`s.
    var liveShows: Set<String> = []

    func followsShow(_ title: String) -> Bool { liveShows.contains(liveShowKey(title)) }

    /// Follows a show, or stops: its airings gather under Your shows on Live TV's overview.
    func toggleLiveShow(_ title: String) {
        let key = liveShowKey(title)
        let on = !liveShows.contains(key)
        if on { liveShows.insert(key) } else { liveShows.remove(key) }
        Task {
            do { try await api?.setLiveShow(title, on) } catch {
                if on { liveShows.remove(key) } else { liveShows.insert(key) }
            }
        }
    }

    func toggleLiveFavorite(_ id: String) {
        let on = !liveFavorites.contains(id)
        if on { liveFavorites.insert(id) } else { liveFavorites.remove(id) }
        Task {
            do { try await api?.setLiveFavorite(id, on) } catch {
                if on { liveFavorites.remove(id) } else { liveFavorites.insert(id) }
            }
        }
    }
    var restoring = true
    /// What this user may do: stream, download to this device, how many at once.
    var limits: UserLimitsInfo?
    /// Movies and episodes saved on this device for offline viewing.
    let downloads = DownloadManager()

    /// Streaming is on for this server and this user may use it.
    var canStream: Bool { (server?.streaming ?? false) && (limits?.canStream ?? true) }

    /// The account's profiles, and the page about them that's open.
    let profiles = ProfileStore()

    private var eventsTask: Task<Void, Never>?
    private var pathMonitor: NWPathMonitor?
    private var sawFirstPath = false
    private var picking: Task<Void, Never>?

    /// Signed in to an account that can't use this server yet (not shared, or
    /// the server isn't claimed). Shown on the sign-in screen.
    var accessIssue: String?
    var accountEmail: String?

    /// Signed in to a Wren TV account but no server picked yet: the app
    /// lists the account's servers.
    var account: AccountSession?
    var accountServers: [AccountServer]?
    var accountServersError: String?
    /// Servers others want to share with this account, until answered.
    var accountInvites: [ServerInvite] = []
    let accountClient = AccountClient(.wrenTV)

    /// What the full-screen player is showing, if anything.
    var playing: PlayTarget?

    func play(_ target: PlayTarget) { playing = target }

    /// The title being put in collections, while its sheet is open.
    var collecting: Item?
    /// A few words at the bottom of the screen; see `say`.
    var toast: String?
    @ObservationIgnored var toastTask: Task<Void, Never>?

    /// Plays a movie or episode from where it was left.
    func play(_ item: Item, show: String? = nil, fromStart: Bool = false, fileId: String? = nil) {
        let episode = item.kind == "episode"
        playing = PlayTarget(itemId: item.id, title: episode ? (show ?? item.showTitle ?? item.title) : item.title,
                             subtitle: episode ? "\(item.episodeLabel) · \(item.title)" : item.year.map(String.init),
                             fromStart: fromStart, fileId: fileId)
    }

    /// Plays the copy saved on this device.
    func play(_ x: OfflineItem, fromStart: Bool = false) {
        guard let url = downloads.localURL(x) else { return }
        playing = PlayTarget(itemId: x.id, title: x.displayTitle, subtitle: x.subtitle ?? x.year.map(String.init), fromStart: fromStart,
                             localFile: url.path, localPosition: x.position)
    }

    /// The live channel the full-screen live player is showing, if any.
    var playingLive: LiveTarget?

    var isAdmin: Bool { user.map { $0.isAdmin || $0.role == "owner" || $0.role == "admin" } ?? false }

    init() {
        logos.api = { [weak self] in self?.api }
        Self.adoptLegacyDefaults()
        Task { await restore() }
        watchNetwork()
    }

    /// Copies settings saved under the app's pre-rename bundle id.
    private static func adoptLegacyDefaults() {
        let d = UserDefaults.standard
        guard d.string(forKey: "serverURL") == nil,
              let old = d.persistentDomain(forName: "com.haven.mac") else { return }
        for (k, v) in old where d.object(forKey: k) == nil { d.set(v, forKey: k) }
    }

    private func restore() async {
        defer { restoring = false }
        guard let s = UserDefaults.standard.string(forKey: "serverURL"), let url = URL(string: s) else {
            await restoreAccount()
            return
        }
        serverURL = url
        // The typed address may only work at home: also try every address the
        // server published last time.
        var base = url
        var info = try? await WrenTVAPI(baseURL: url).serverInfo()
        if info == nil, let id = UserDefaults.standard.string(forKey: "serverId"),
           let known = UserDefaults.standard.stringArray(forKey: "serverAddresses"),
           let found = await AddressPicker.best(known.compactMap(URL.init(string:)), id: id) {
            base = found
            info = try? await WrenTVAPI(baseURL: found).serverInfo()
        }
        guard let info else {
            // Server offline: list the account's servers, or show the connect
            // screen with the URL filled in.
            await restoreAccount()
            return
        }
        server = info
        // Account servers can also have local accounts, so fall back to a saved local token.
        if info.usesAccounts, let session = Keychain.session(for: accountClient.keychainKey) {
            await serverSignIn(url: base, serverId: UserDefaults.standard.string(forKey: "serverId") ?? info.serverId, session: session)
        } else if let token = Keychain.get(s) {
            await finishSignIn(url: url, auth: TokenSource(localToken: token), email: nil, key: s)
        }
    }

    // MARK: Wren TV account

    /// Picks up a saved account sign-in and lists its servers.
    private func restoreAccount() async {
        guard let session = Keychain.session(for: accountClient.keychainKey) else { return }
        account = session
        accountEmail = session.email
        await loadAccountServers()
        if accountInvites.isEmpty, let servers = accountServers, servers.count == 1 {
            try? await open(servers[0])
        }
    }

    /// Signs in to a Wren TV account without a server address. Returns false
    /// when a new account must confirm its email first.
    @discardableResult
    func signInToAccount(email: String, password: String, name: String?) async throws -> Bool {
        let session: AccountSession
        if let name {
            guard let s = try await accountClient.signUp(email: email, password: password, name: name) else { return false }
            session = s
        } else {
            session = try await accountClient.signIn(email: email, password: password)
        }
        Keychain.setSession(session, for: accountClient.keychainKey)
        account = session
        accountEmail = session.email
        await loadAccountServers()
        // One server: go straight to it.
        if accountInvites.isEmpty, let servers = accountServers, servers.count == 1 {
            try? await open(servers[0])
        }
        return true
    }

    // MARK: Sign-in codes (TV)

    /// A code this TV shows until a signed-in phone or browser approves it,
    /// before it knows any server.
    func startAccountLink() async throws -> AccountClient.DeviceLink {
        try await accountClient.startLink(deviceName: Self.deviceName, platform: "appletv")
    }

    /// True once the code is approved and the TV is signed in to the account.
    /// Throws (404) when the code expired.
    func pollAccountLink(_ link: AccountClient.DeviceLink) async throws -> Bool {
        guard let session = try await accountClient.pollLink(link) else { return false }
        Keychain.setSession(session, for: accountClient.keychainKey)
        account = session
        accountEmail = session.email
        await loadAccountServers()
        if accountInvites.isEmpty, let servers = accountServers, servers.count == 1 {
            try? await open(servers[0])
        }
        return true
    }

    /// A server-local sign-in code (servers with their own usernames).
    func startPairing() async throws -> PairStart {
        guard let url = serverURL else { throw WrenTVError(message: "Not connected") }
        return try await WrenTVAPI(baseURL: url).startPair(device: Self.deviceName)
    }

    /// The page a phone opens to approve a server-local code (what the QR holds).
    func pairingLink(_ p: PairStart) -> URL? {
        guard let base = serverURL else { return nil }
        let path = (p.path?.isEmpty == false) ? p.path! : "/link?code=\(p.code)"
        return URL(string: path, relativeTo: base)?.absoluteURL
    }

    /// True once approved, and the TV is then signed in. Throws (404) when expired.
    func pollPairing(_ p: PairStart) async throws -> Bool {
        guard let url = serverURL else { return false }
        let r = try await WrenTVAPI(baseURL: url).pollPair(p.code, secret: p.secret)
        guard r.status == "approved", let token = r.token else { return false }
        await finishSignIn(url: url, auth: TokenSource(localToken: token), email: nil, key: url.absoluteString, fresh: true)
        return true
    }

    static var deviceName: String {
        #if os(tvOS)
        UIDevice.current.name.isEmpty ? "Apple TV" : UIDevice.current.name
        #else
        UIDevice.current.name
        #endif
    }

    /// Lists the servers the account owns or has been shared, and the invites
    /// waiting for an answer.
    func loadAccountServers() async {
        guard var session = account else { return }
        if session.expiresAt - 60 < Date().timeIntervalSince1970 {
            guard let fresh = try? await accountClient.refresh(session) else {
                // The sign-in expired for good: sign in again.
                Keychain.setSession(nil, for: accountClient.keychainKey)
                account = nil
                return
            }
            session = fresh
            account = fresh
            Keychain.setSession(fresh, for: accountClient.keychainKey)
        }
        accountInvites = await accountClient.invites(session)
        do {
            accountServers = try await accountClient.servers(session)
            accountServersError = nil
        } catch {
            accountServersError = error.localizedDescription
        }
    }

    /// Accepts or declines an invite, then shows the servers as they are now.
    func answer(_ invite: ServerInvite, accept: Bool) async throws {
        guard var session = account else { return }
        if session.expiresAt - 60 < Date().timeIntervalSince1970 {
            session = try await accountClient.refresh(session)
            account = session
            Keychain.setSession(session, for: accountClient.keychainKey)
        }
        let found = try await accountClient.answerInvite(invite.id, accept: accept, session)
        await loadAccountServers()
        if accept, !found { throw WrenTVError(message: "That invite is no longer available.") }
        // Waiting on this server's owner: it may be the one just accepted.
        if accept, accessIssue != nil { await retryAccess() }
    }

    /// Connects to one of the account's servers at whichever published address
    /// answers (home network first, then the remote addresses).
    func open(_ server: AccountServer) async throws {
        guard let session = account else { return }
        guard let url = await AddressPicker.best(server.candidates, id: server.id) else {
            throw WrenTVError(message: "Couldn't reach \(server.name). Make sure it's running, and connected to the internet if you're away from home.")
        }
        let info = try await WrenTVAPI(baseURL: url).serverInfo()
        serverURL = url
        self.server = info
        accessIssue = nil
        let d = UserDefaults.standard
        d.set(url.absoluteString, forKey: "serverURL")
        d.set(server.id, forKey: "serverId")
        d.set(server.candidates.map(\.absoluteString), forKey: "serverAddresses")
        await serverSignIn(url: url, serverId: server.id, session: session)
    }

    /// Leaves this server but stays signed in to the account.
    func switchServer() {
        eventsTask?.cancel()
        api = nil
        user = nil
        limits = nil
        forgetViewer()
        profiles.clear()
        accessIssue = nil
        downloads.disconnect()
        forgetServer()
        Task { await loadAccountServers() }
    }

    private func forgetServer() {
        serverURL = nil
        server = nil
        UserDefaults.standard.removeObject(forKey: "serverURL")
    }

    func connect(_ raw: String) async throws -> ServerInfo {
        var s = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if !s.contains("://") { s = "http://" + s }
        if URL(string: s)?.port == nil, !s.dropFirst(8).contains(":"), !s.hasPrefix("https://") { s += ":32500" }
        guard let url = URL(string: s) else { throw WrenTVError(message: "Invalid server address") }
        let info: ServerInfo
        do {
            info = try await WrenTVAPI(baseURL: url).serverInfo()
        } catch let e as URLError where e.code == .appTransportSecurityRequiresSecureConnection {
            // With NSAllowsLocalNetworking set, the system blocks http:// to
            // anywhere but the home network, whatever NSAllowsArbitraryLoads says.
            throw WrenTVError(message: "That address isn’t encrypted. Away from home, a server needs an https:// address. Ask its owner for one.")
        }
        serverURL = url
        server = info
        accessIssue = nil
        UserDefaults.standard.set(url.absoluteString, forKey: "serverURL")
        // Already signed in to this server's account service (e.g. from another server)?
        if info.usesAccounts, let session = Keychain.session(for: accountClient.keychainKey) {
            await serverSignIn(url: url, serverId: info.serverId, session: session)
        }
        return info
    }

    /// Local-account servers: username and password stored on the server.
    func login(username: String, password: String, createOwner: Bool) async throws {
        guard let url = serverURL else { return }
        let anon = WrenTVAPI(baseURL: url)
        let resp = createOwner
            ? try await anon.setupOwner(username: username, password: password)
            : try await anon.login(username: username, password: password)
        await finishSignIn(url: url, auth: TokenSource(localToken: resp.token), email: nil, key: url.absoluteString, fresh: true)
        if let issue = accessIssue { accessIssue = nil; throw WrenTVError(message: issue) }
    }

    /// Wren TV account servers. Returns false when the new account must confirm
    /// its email before it can sign in.
    @discardableResult
    func accountSignIn(email: String, password: String, name: String?) async throws -> Bool {
        // The account service's address is the app's own, never one a server names.
        guard let url = serverURL, server?.usesAccounts == true else { return false }
        let client = accountClient
        let session: AccountSession
        if let name {
            guard let s = try await client.signUp(email: email, password: password, name: name) else { return false }
            session = s
        } else {
            session = try await client.signIn(email: email, password: password)
        }
        Keychain.setSession(session, for: client.keychainKey)
        await serverSignIn(url: url, serverId: server?.serverId, session: session)
        return true
    }

    /// Re-checks access after the owner shares the server.
    func retryAccess() async {
        guard let url = serverURL, server?.usesAccounts == true else { return }
        let client = accountClient
        guard let session = Keychain.session(for: client.keychainKey) else { return }
        accountInvites = await client.invites(session)
        server = (try? await WrenTVAPI(baseURL: url).serverInfo()) ?? server
        await serverSignIn(url: url, serverId: server?.serverId, session: session)
    }

    /// Signs in to a media server with the Wren TV account, without showing
    /// the server the account's token (which would work on the account
    /// service and on every other server too). The app asks the account
    /// service for a ticket for this one server and hands that over; the
    /// server answers with a token of its own, kept for next time.
    private func serverSignIn(url: URL, serverId: String?, session: AccountSession, retried: Bool = false) async {
        accountEmail = session.email
        account = session
        let name = server?.name ?? "This server"
        guard let id = serverId, !id.isEmpty else {
            accessIssue = "\(name) hasn't been set up yet. Open it in a web browser to claim it with your account."
            return
        }
        let key = Keychain.serverTokenKey(id)
        let auth = TokenSource(account: accountClient, session: session, serverToken: Keychain.get(key) ?? "")
        let fresh = Keychain.get(key) == nil
        if fresh {
            do {
                let ticket = try await accountClient.serverTicket(server: id, accessToken: try await auth.accountToken())
                let r = try await WrenTVAPI(baseURL: url).exchange(ticket: ticket, device: Self.deviceName)
                // Saved once someone has said who's watching.
                await auth.setServerToken(r.token)
            } catch let e as WrenTVError where e.status == 404 || e.status == 405 {
                accessIssue = "\(name) needs to be updated before this version of the app can sign in to it."
                return
            } catch let e as WrenTVError where e.status == 401 && e.message == "Your sign-in expired" {
                clearCredentials()
                return
            } catch let e as WrenTVError where e.status == 403 || e.message.lowercased().contains("access") {
                accessIssue = "\(session.email) doesn't have access to \(name). Ask the owner to share it with this email address."
                return
            } catch let e as WrenTVError where e.status == 409 {
                accessIssue = "\(name) hasn't been set up yet. Open it in a web browser to claim it with your account."
                return
            } catch {
                accessIssue = error.localizedDescription
                return
            }
        }
        let rejected = await finishSignIn(url: url, auth: auth, email: session.email, key: key, fresh: fresh, keepAccountOn401: !retried)
        if rejected, !retried {
            // The server no longer takes its old token (signed out there, or
            // it was reset): ask for a new one, once.
            Keychain.set(nil, for: key)
            await serverSignIn(url: url, serverId: id, session: session, retried: true)
        }
    }

    /// Returns true when the server turned the token down and
    /// `keepAccountOn401` left the sign-in alone for the caller to retry.
    @discardableResult
    private func finishSignIn(url: URL, auth: TokenSource, email: String?, key: String, fresh: Bool = false, keepAccountOn401: Bool = false) async -> Bool {
        let api = WrenTVAPI(baseURL: url, auth: auth)
        accountEmail = email
        if let session = await auth.accountSession { account = session }
        do {
            let me = try await api.me()
            accessIssue = nil
            await arrive(api: api, me: me, key: key, fresh: fresh)
        } catch let e as WrenTVError where e.profileGone {
            await profileWasDeleted(api: api)
        } catch let e as WrenTVError where e.status == 401 {
            if keepAccountOn401 { return true }
            clearCredentials()
        } catch let e as WrenTVError where e.status == 403 {
            accessIssue = "\(email ?? "This account") doesn't have access to \(server?.name ?? "this server"). Ask the owner to share it with this email address."
        } catch let e as WrenTVError where e.status == 409 {
            accessIssue = "\(server?.name ?? "This server") hasn't been set up yet. Open it in a web browser to claim it with your account."
        } catch {
            accessIssue = error.localizedDescription
        }
        return false
    }

    func signedIn(api: WrenTVAPI, user: User) {
        self.api = api
        self.user = user
        downloads.connect(api: api, limits: limits)
        Task { await reloadLibraries() }
        // Poster size follows the account to every device.
        Task {
            guard let p = try? await api.prefs(), self.user?.id == user.id else { return }
            if let size = p.posterSize, PosterSize(rawValue: size) != nil {
                UserDefaults.standard.set(size, forKey: PosterSize.key)
            } else if profiles.list.count > 1 {
                // Not the last person's.
                UserDefaults.standard.removeObject(forKey: PosterSize.key)
            }
        }
        listen()
        pickAddress()
    }

    /// Lets go of everything that's one viewer's, before another comes in.
    func forgetViewer() {
        eventsTask?.cancel()
        pendingRefresh?.cancel()
        playing = nil
        playingLive = nil
        collecting = nil
        toast = nil
        libraries = []
        liveChannels = []
        liveFavorites = []
        liveRecents = []
        liveShows = []
    }

    private func clearCredentials() {
        if let url = serverURL { Keychain.set(nil, for: url.absoluteString) }
        // The address may have changed since signing in.
        if !profiles.key.isEmpty { Keychain.set(nil, for: profiles.key) }
        for id in [server?.serverId, UserDefaults.standard.string(forKey: "serverId")] {
            if let id, !id.isEmpty { Keychain.set(nil, for: Keychain.serverTokenKey(id)) }
        }
        if let s = account ?? Keychain.session(for: accountClient.keychainKey) {
            Task { [accountClient] in await accountClient.signOut(s) }
        }
        Keychain.setSession(nil, for: accountClient.keychainKey)
        account = nil
        accountServers = nil
        accountInvites = []
        accountEmail = nil
        accessIssue = nil
    }

    // MARK: Addresses

    /// Switches to the best address the server published (secure LAN at home,
    /// the public or automatic remote address elsewhere). Runs after sign-in
    /// and whenever the device's network changes.
    func pickAddress() {
        picking?.cancel()
        picking = Task { [weak self] in
            guard let self, let api = self.api, let entered = self.serverURL, let info = self.server else { return }
            let id = (info.serverId?.isEmpty == false ? info.serverId : info.machineId) ?? info.machineId
            var local = info.localUrls ?? []
            var publicUrl: String?, remoteUrl: String?
            if let auth = api.auth, await auth.accountSession != nil, let token = try? await auth.accountToken(),
               let row = await self.accountClient.addresses(server: id, accessToken: token) {
                local = row.local_urls ?? local
                publicUrl = row.public_url
                remoteUrl = row.remote_url
            }
            let candidates = AddressPicker.candidates(entered: entered, localUrls: local, publicUrl: publicUrl, remoteUrl: remoteUrl)
            UserDefaults.standard.set(id, forKey: "serverId")
            UserDefaults.standard.set(candidates.map(\.absoluteString), forKey: "serverAddresses")
            guard let best = await AddressPicker.best(candidates, id: id), !Task.isCancelled,
                  let current = self.api, AddressPicker.key(best) != AddressPicker.key(current.baseURL) else { return }
            self.api = WrenTVAPI(baseURL: best, auth: current.auth)
            self.downloads.connect(api: self.api!, limits: self.limits)
            self.listen()
        }
    }

    private func watchNetwork() {
        let m = NWPathMonitor()
        sawFirstPath = false
        m.pathUpdateHandler = { [weak self] path in
            guard path.status == .satisfied else { return }
            // The monitor runs on the main queue (below).
            MainActor.assumeIsolated {
                guard let self else { return }
                if !self.sawFirstPath { self.sawFirstPath = true; return }
                Task { [weak self] in
                    try? await Task.sleep(for: .seconds(2)) // let the new network settle
                    self?.pickAddress()
                }
            }
        }
        m.start(queue: .main)
        pathMonitor = m
    }

    func signOut() {
        let byAccount = server?.usesAccounts == true || account != nil
        clearCredentials()
        // Account servers are found through the account next time, not by
        // address. After the above, which goes by the address.
        if byAccount { forgetServer() }
        eventsTask?.cancel()
        api = nil
        user = nil
        limits = nil
        forgetViewer()
        let hide = profiles.list.contains { $0.kids || $0.hasPin }
        profiles.clear()
        downloads.signedOut(hide: hide)
    }

    /// Deletes the Wren TV account, then signs out. Nothing changes here when
    /// the account service turns it down.
    func deleteAccount(password: String) async throws {
        guard let session = account else { return }
        // Listed first: afterwards the account can't say which servers it used.
        let servers = (try? await accountClient.servers(session)) ?? accountServers ?? []
        try await accountClient.deleteAccount(email: session.email, password: password)
        for s in servers { Keychain.set(nil, for: Keychain.serverTokenKey(s.id)) }
        signOut()
    }

    func reloadLibraries() async {
        guard let api else { return }
        if let libs = try? await api.libraries() { libraries = libs }
        await refreshStatus()
    }

    /// Streaming can be turned on or off (or lose its debrid key) at any
    /// time, and the user's limits can change, so this runs on every
    /// reconnect and whenever the app comes to the front.
    func refreshStatus() async {
        guard let api else { return }
        if let info = try? await api.serverInfo() {
            server?.streaming = info.streaming
            server?.liveTv = info.liveTv
        }
        do {
            let me = try await api.me()
            // Someone else may have come in meanwhile.
            guard me.user.id == user?.id else { return }
            limits = me.limits
            downloads.connect(api: self.api ?? api, limits: me.limits)
            await refreshProfiles()
        } catch let e as WrenTVError where e.profileGone {
            if user != nil { await profileWasDeleted(api: api) }
        } catch {}
    }

    @ObservationIgnored private var activeObserver: NSObjectProtocol?
    @ObservationIgnored private var goneObserver: NSObjectProtocol?

    private func listen() {
        eventsTask?.cancel()
        if goneObserver == nil {
            goneObserver = NotificationCenter.default.addObserver(forName: WrenTVAPI.profileGone, object: nil, queue: .main) { [weak self] _ in
                Task { @MainActor in
                    // Asks again: it may be a late answer about whoever was here before.
                    guard let self, self.user != nil else { return }
                    await self.refreshStatus()
                }
            }
        }
        if activeObserver == nil {
            activeObserver = NotificationCenter.default.addObserver(forName: UIApplication.didBecomeActiveNotification, object: nil, queue: .main) { [weak self] _ in
                Task { @MainActor in await self?.refreshStatus() }
            }
        }
        eventsTask = Task { [weak self] in
            var first = true
            while !Task.isCancelled {
                guard let api = self?.api else { return }
                if !first { await self?.refreshStatus() }
                first = false
                do {
                    for try await ev in api.events() {
                        self?.handle(ev)
                    }
                } catch let e as WrenTVError where e.status == 401 {
                    // The sign-in is gone for good: ask for it again rather than retrying.
                    self?.signOut()
                    return
                } catch {}
                try? await Task.sleep(for: .seconds(3))
            }
        }
    }

    private var pendingRefresh: Task<Void, Never>?

    private func handle(_ ev: ServerEvent) {
        switch ev.type {
        case "library.updated", "item.added", "item.updated", "scan.finished":
            scheduleRefresh()
        default:
            break
        }
    }

    /// Coalesce bursts of events (a scan emits many) into one refresh.
    private func scheduleRefresh() {
        pendingRefresh?.cancel()
        pendingRefresh = Task {
            try? await Task.sleep(for: .milliseconds(800))
            guard !Task.isCancelled else { return }
            refreshTick += 1
            await reloadLibraries()
        }
    }
}
