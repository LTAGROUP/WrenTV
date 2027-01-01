package com.wrentv.tv.data

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/** Everything the app knows about the server and who's signed in. Lives as long as the process. */
class AppState(private val context: Context) {
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    /** The account's profiles, and the page about them that's open. */
    val profiles = ProfileStore()
    val store = Store(context)
    private val appContext: Context = context.applicationContext

    /** A wrentv:// link from the TV's home screen or a voice search, waiting to be opened. */
    var link by mutableStateOf<android.net.Uri?>(null)
    /** Text for the search page to start with (from a voice search). */
    var searchSeed by mutableStateOf<String?>(null)

    /** Clicks as focus moves, kept on this TV. */
    private var uiSoundsOn by mutableStateOf(store.bool("uiSounds", true))
    var uiSounds: Boolean
        get() = uiSoundsOn
        set(v) { uiSoundsOn = v; store.setBool("uiSounds", v) }
    /** A show's or movie's theme on its details page, kept on this TV. */
    private var themeMusicOn by mutableStateOf(store.bool("themeMusic", true))
    var themeMusic: Boolean
        get() = themeMusicOn
        set(v) { themeMusicOn = v; store.setBool("themeMusic", v) }
    /** HDR output: "auto" (what the display reports), "on" or "off". Kept on this TV; DeviceCaps reads it
     *  when a play starts, for TVs whose HDR the device can't see. */
    private var hdrModeValue by mutableStateOf(store.string("hdrMode", "auto"))
    var hdrMode: String
        get() = hdrModeValue
        set(v) { hdrModeValue = v; store.setString("hdrMode", v) }
    /** Whether Wren TV's own screensaver comes up when idle, kept on this TV. Off leaves it to the TV's. */
    private var screensaverOnValue by mutableStateOf(store.bool("screensaverOn", true))
    var screensaverOn: Boolean
        get() = screensaverOnValue
        set(v) { screensaverOnValue = v; store.setBool("screensaverOn", v) }
    /** What the screensaver shows: "auto" (the library's highlights), "collection:<id>" or "clock". Kept on this TV. */
    private var screensaverValue by mutableStateOf(store.string("screensaver", "auto"))
    var screensaver: String
        get() = screensaverValue
        set(v) { screensaverValue = v; store.setString("screensaver", v) }
    /** How big posters are on browsing pages: "small", "medium" or "large". Saved to the account so every
     *  device shows the same, and kept here too so the first page opens at the right size. */
    private var posterSizeValue by mutableStateOf(store.string("posterSize", "medium"))
    var posterSize: String
        get() = posterSizeValue
        set(v) {
            if (v == posterSizeValue) return
            posterSizeValue = v; store.setString("posterSize", v)
            api?.let { a -> scope.launch { runCatching { a.setPosterSize(v) } } }
        }

    var serverUrl by mutableStateOf<HttpUrl?>(null)
        private set

    /** The server's live TV channels, kept for flipping through them in the player. */
    var liveChannels by mutableStateOf<List<LiveChannel>>(emptyList())
        private set
    val liveTv: Boolean get() = server?.liveTv == true
    /** The channel last watched on this TV, where Live TV starts. */
    var lastChannel: String?
        get() = store.string("lastChannel", "").ifEmpty { null }
        set(v) { store.setString("lastChannel", v ?: "") }

    /** What was searched for on this TV, newest first. */
    var recentSearches: List<String>
        get() = store.string("recentSearches", "").split('\n').filter { it.isNotBlank() }
        set(v) { store.setString("recentSearches", v.joinToString("\n")) }

    fun rememberSearch(q: String) {
        val t = q.trim().takeIf { it.length >= 2 } ?: return
        recentSearches = (listOf(t) + recentSearches.filterNot { it.equals(t, ignoreCase = true) }).take(8)
    }

    /** The viewer's starred channels, and the ones they watched last (newest first). */
    var liveFavorites by mutableStateOf<Set<String>>(emptySet())
        private set
    var liveRecents by mutableStateOf<List<String>>(emptyList())
        private set
    /** The show titles the viewer follows, by [showKey]. */
    var liveShows by mutableStateOf<Set<String>>(emptySet())
        private set

    /** The providers the channels come from; the guide offers a choice when there's more than one. */
    var liveProviders by mutableStateOf<List<LiveProvider>>(emptyList())
        private set

    /** Fetches the channels and what's on them now. */
    suspend fun loadLiveChannels(): List<LiveChannel> {
        val api = api ?: return liveChannels
        val l = api.liveLineup()
        liveFavorites = l.favorites.toSet()
        liveRecents = l.recents
        liveShows = l.shows.map(::showKey).toSet()
        liveProviders = l.providers
        // Lists are keyed by channel: a provider listing one twice mustn't break them.
        return l.channels.distinctBy { it.id }.also { liveChannels = it }
    }

    fun toggleLiveFavorite(id: String) {
        val on = id !in liveFavorites
        liveFavorites = if (on) liveFavorites + id else liveFavorites - id
        val api = api ?: return
        scope.launch {
            runCatching { api.setLiveFavorite(id, on) }
                .onFailure { liveFavorites = if (on) liveFavorites - id else liveFavorites + id }
        }
    }

    fun followsShow(title: String): Boolean = showKey(title) in liveShows

    /** Follows a show, or stops: its airings gather on Live TV's overview. */
    fun toggleLiveShow(title: String) {
        val key = showKey(title)
        val on = key !in liveShows
        liveShows = if (on) liveShows + key else liveShows - key
        val api = api ?: return
        scope.launch {
            runCatching { api.setLiveShow(title, on) }
                .onFailure { liveShows = if (on) liveShows - key else liveShows + key }
        }
    }

    /** A channel was watched: it's first among the recent ones. */
    fun watchedChannel(id: String) {
        liveRecents = listOf(id) + liveRecents.filter { it != id }
    }
    var api by mutableStateOf<WrenTVApi?>(null)
        internal set
    /** Clear logos for titles the server doesn't have yet, for the home hero. */
    val logos = TitleLogos(scope) { api }
    var user by mutableStateOf<User?>(null)
        internal set
    var server by mutableStateOf<ServerInfo?>(null)
        private set
    var libraries by mutableStateOf<List<Library>>(emptyList())
        private set
    /** Bumped when the server reports library changes; screens reload on change. */
    var refreshTick by mutableIntStateOf(0)
    var restoring by mutableStateOf(true)
        private set
    /** What this user may do: stream, download to this TV, how many at once. */
    var limits by mutableStateOf<UserLimitsInfo?>(null)
        internal set

    /** Signed in to an account that can't use this server yet (not shared, or the server isn't claimed). */
    var accessIssue by mutableStateOf<String?>(null)
    var accountEmail by mutableStateOf<String?>(null)
        private set

    /** Signed in to a Wren TV account but no server picked yet: the TV lists the account's servers. */
    var account by mutableStateOf<AccountSession?>(null)
        private set
    var accountServers by mutableStateOf<List<AccountServer>?>(null)
        private set
    var accountServersError by mutableStateOf<String?>(null)

    /** Servers others want to share with this account, until answered. */
    var accountInvites by mutableStateOf<List<ServerInvite>>(emptyList())
        private set
    internal val accounts = AccountClient(WrenAccounts)

    /** Movies and episodes saved on this TV for offline viewing. */
    val downloads = DownloadManager(context, scope)

    /** Streaming is on for this server and this user may use it. */
    val canStream: Boolean get() = (server?.streaming ?: false) && (limits?.canStream ?: true)

    val isAdmin: Boolean get() = user?.let { it.isAdmin || it.role == "owner" || it.role == "admin" } ?: false

    /** Extra clean-up on sign-out, like the TV's Play Next row. */
    var onSignOut: (suspend (Context) -> Unit)? = null
    /** Drops what the app's pages kept, before someone else comes in. */
    var onForgetViewer: (() -> Unit)? = null

    private var awayAt = 0L

    /** The app left the screen, or the TV went to sleep. */
    fun wentAway() { awayAt = android.os.SystemClock.elapsedRealtime() }

    /** It's back. After a few hours on a TV, it may be someone else holding the remote. */
    fun cameBack() {
        val away = if (awayAt == 0L) 0 else android.os.SystemClock.elapsedRealtime() - awayAt
        awayAt = 0L
        if (Client.isTv && away >= 4 * 3_600_000L) askAgain()
    }

    private var eventsJob: Job? = null
    private var picking: Job? = null

    /** Asks before signing in over a connection that isn't encrypted. */
    val plainHttp = PlainHttp(store)

    init {
        // It may be a late answer about whoever was here before, so ask again.
        WrenTVApi.onProfileGone = { scope.launch { if (user != null) refreshStatus() } }
        com.wrentv.tv.ui.SubtitleLook.load(context)
        com.wrentv.tv.update.Updater.busy = { downloads.anyActive }
        scope.launch { Monsters.use(withContext(Dispatchers.Default) { Monsters.read(context) }) }
        scope.launch { restore() }
        watchNetwork(context)
    }

    private suspend fun restore() {
        try {
            val url = store.serverUrl?.toHttpUrlOrNull() ?: return restoreAccount()
            serverUrl = url
            // The typed address may only work at home: also try every address the server published last time.
            allowLocalNetwork(listOf(url) + store.serverAddresses.mapNotNull { it.toHttpUrlOrNull() })
            var base = url
            // One that isn't encrypted comes after those: there may be an https one now.
            var info = if (url.isExposed) null else runCatching { WrenTVApi(url).serverInfo() }.getOrNull()
            val id = store.serverId
            if (info == null && id != null) {
                AddressPicker.best(store.serverAddresses.mapNotNull { it.toHttpUrlOrNull() }, id)?.let { found ->
                    base = found
                    info = runCatching { WrenTVApi(found).serverInfo() }.getOrNull()
                }
            }
            if (info == null && url.isExposed) {
                base = url
                info = runCatching { WrenTVApi(url).serverInfo() }.getOrNull()
            }
            // Server offline: list the account's servers, or show the connect screen.
            val i = info ?: return restoreAccount()
            server = i
            // A TV linked from a phone keeps its device token, whatever the auth mode.
            store.token(key(url))?.let {
                if (plainHttp.allows(base, again = false)) finishSignIn(base, TokenSource(it), null, key(url))
                return
            }
            if (i.usesAccounts) {
                val session = store.session(accounts.storeKey) ?: return
                serverSignIn(base, store.serverId ?: i.serverId, session)
            }
        } finally {
            restoring = false
        }
    }

    // Wren TV account

    /** Picks up a saved account sign-in and lists its servers. */
    private suspend fun restoreAccount() {
        val session = store.session(accounts.storeKey) ?: return
        account = session
        accountEmail = session.email
        loadAccountServers(open = true)
    }

    /** Signs in to a Wren TV account without a server address. Returns false when a new account must confirm its email first. */
    suspend fun signInToAccount(email: String, password: String, name: String?): Boolean {
        val session = if (name != null) accounts.signUp(email, password, name) ?: return false else accounts.signIn(email, password)
        accountSignedIn(session)
        return true
    }

    /** A code for this TV, approved from a phone or browser signed in to the account. */
    suspend fun startAccountLink(): DeviceLink = accounts.startLink(deviceName())

    /** True once approved, and the TV is then signed in; false while waiting. Throws (404) when the code expired. */
    suspend fun pollAccountLink(link: DeviceLink): Boolean {
        val session = accounts.pollLink(link) ?: return false
        accountSignedIn(session)
        return true
    }

    private suspend fun accountSignedIn(session: AccountSession) {
        store.setSession(accounts.storeKey, session)
        account = session
        accountEmail = session.email
        // The sign-in screen goes away now, taking its coroutine with it: connect from the app's own scope.
        scope.launch { loadAccountServers(open = true) }
    }

    /**
     * Lists the servers the account owns or has been shared, and the invites waiting for an answer.
     * With [open], goes straight to the server when there's only one, or only one online, and no invite to answer.
     */
    suspend fun loadAccountServers(open: Boolean = false) {
        var session = account ?: return
        if (session.expiresAt - 60 < System.currentTimeMillis() / 1000.0) {
            val fresh = runCatching { accounts.refresh(session) }.getOrNull()
            if (fresh == null) {
                // The sign-in expired for good: sign in again.
                store.setSession(accounts.storeKey, null)
                account = null
                return
            }
            session = fresh
            account = fresh
            store.setSession(accounts.storeKey, fresh)
        }
        accountInvites = accounts.invites(session)
        val servers = try {
            accounts.servers(session).also { accountServersError = null }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            accountServersError = e.message
            return
        }
        accountServers = servers
        if (!open || accountInvites.isNotEmpty()) return
        val pick = servers.singleOrNull() ?: servers.filter { it.online }.singleOrNull() ?: return
        try {
            open(pick)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            accountServersError = e.message
        }
    }

    /** Accepts or declines an invite, then shows the servers as they are now. */
    suspend fun answer(invite: ServerInvite, accept: Boolean) {
        var session = account ?: return
        if (session.expiresAt - 60 < System.currentTimeMillis() / 1000.0) {
            session = accounts.refresh(session)
            account = session
            store.setSession(accounts.storeKey, session)
        }
        val found = accounts.answerInvite(invite.id, accept, session)
        loadAccountServers()
        if (accept && !found) throw WrenTVException("That invite is no longer available.")
        // Waiting on this server's owner: it may be the one just accepted.
        if (accept && accessIssue != null) retryAccess()
    }

    /** Connects to one of the account's servers at whichever published address answers (home network first, then remote). */
    suspend fun open(s: AccountServer) {
        val session = account ?: return
        allowLocalNetwork(s.candidates)
        val url = AddressPicker.best(s.candidates, s.id)
            // Nothing else answered, so it's worth asking again after a no.
            ?: (if (allowLocalNetwork(s.candidates, again = true)) AddressPicker.best(s.candidates, s.id) else null)
            ?: throw WrenTVException(if (LocalNetwork.blocked(context) && LocalNetwork.anyLocal(s.candidates)) LocalNetwork.DENIED else "Couldn't reach ${s.name}. Make sure it's running, and connected to the internet if you're away from home.")
        val info = WrenTVApi(url).serverInfo()
        serverUrl = url
        server = info
        accessIssue = null
        store.serverUrl = url.toString()
        store.serverId = s.id
        store.serverAddresses = s.candidates.map { it.toString() }
        serverSignIn(url, s.id, session)
    }

    /** Leaves this server but stays signed in to the account. */
    fun switchServer() {
        leaveServer()
        serverUrl?.let { store.setToken(key(it), null) }
        serverUrl = null
        server = null
        accessIssue = null
        store.serverUrl = null
        scope.launch { loadAccountServers() }
    }

    private fun leaveServer() {
        forgetViewer()
        profiles.clear()
        api = null
        user = null
        limits = null
        downloads.disconnect()
    }

    /** Lets go of everything that's one viewer's, before another comes in. */
    internal fun forgetViewer() {
        eventsJob?.cancel()
        pendingRefresh?.cancel()
        libraries = emptyList()
        liveChannels = emptyList()
        liveFavorites = emptySet()
        liveRecents = emptyList()
        liveShows = emptySet()
        link = null
        searchSeed = null
        CollectionPager.forgetAll()
        onForgetViewer?.invoke()
    }

    /**
     * Runs a sign-in to its end in the app's own scope. The sign-in page goes
     * away partway through, as soon as there's an account and a server, and
     * would take a sign-in running in its scope with it.
     */
    private suspend fun staying(signIn: suspend () -> Unit) = scope.launch { signIn() }.join()

    /**
     * Asks for the home network when one of these addresses is on it and the
     * app isn't allowed there yet: once, or [again] when someone is waiting
     * for exactly that. True when it's newly allowed.
     */
    private suspend fun allowLocalNetwork(urls: List<HttpUrl>, again: Boolean = false): Boolean {
        if (!LocalNetwork.blocked(context) || !again && store.bool("askedLocalNetwork", false)) return false
        if (!LocalNetwork.anyLocal(urls)) return false
        if (!LocalNetwork.ask(context)) return false
        store.setBool("askedLocalNetwork", true)
        return !LocalNetwork.blocked(context)
    }

    suspend fun connect(raw: String): ServerInfo {
        var s = raw.trim()
        if (!s.contains("://")) s = "http://$s"
        val parsed = s.toHttpUrlOrNull() ?: throw WrenTVException("Invalid server address")
        // No port typed: the server's default, unless it's https behind a proxy.
        val hasPort = Regex("^[a-z]+://[^/]+:\\d+").containsMatchIn(s)
        val url = if (!hasPort && parsed.scheme == "http") parsed.newBuilder().port(32500).build() else parsed
        allowLocalNetwork(listOf(url), again = true)
        if (LocalNetwork.blocked(context) && LocalNetwork.anyLocal(listOf(url))) throw WrenTVException(LocalNetwork.DENIED)
        val info = WrenTVApi(url).serverInfo()
        serverUrl = url
        server = info
        accessIssue = null
        store.serverUrl = url.toString()
        // Still signed in, when the app opened while the server couldn't be reached.
        store.token(key(url))?.let {
            if (!plainHttp.allows(url, again = true)) throw WrenTVException(PlainHttp.REFUSED)
            staying { finishSignIn(url, TokenSource(it), null, key(url)) }
            return info
        }
        // Already signed in to this server's account service (e.g. from another server)?
        if (info.usesAccounts) {
            store.session(accounts.storeKey)?.let { staying { serverSignIn(url, info.serverId, it) } }
        }
        return info
    }

    /** Local-account servers: username and password stored on the server. */
    suspend fun login(username: String, password: String, createOwner: Boolean) {
        val url = serverUrl ?: return
        if (!plainHttp.allows(url, again = true)) throw WrenTVException(PlainHttp.REFUSED)
        val anon = WrenTVApi(url)
        val resp = if (createOwner) anon.setupOwner(username, password) else anon.login(username, password)
        // The token is saved once someone has said who's watching.
        staying { finishSignIn(url, TokenSource(resp.token), null, key(url), fresh = true) }
    }

    /** Wren TV account servers. Returns false when the new account must confirm its email before it can sign in. */
    suspend fun accountSignIn(email: String, password: String, name: String?): Boolean {
        val url = serverUrl ?: return false
        // The account service's address is the app's own, never one a server names.
        if (server?.usesAccounts != true) return false
        val client = accounts
        val session = if (name != null) client.signUp(email, password, name) ?: return false else client.signIn(email, password)
        store.setSession(client.storeKey, session)
        staying {
            account = session
            serverSignIn(url, server?.serverId, session)
        }
        return true
    }

    /** Starts a sign-in approved from a phone or browser: the TV shows the code and polls. */
    suspend fun startPairing(): PairStart {
        val url = serverUrl ?: throw WrenTVException("Not connected")
        // The server answers with a sign-in, and the app asks by itself.
        if (!plainHttp.allows(url, again = false)) throw WrenTVException(PlainHttp.REFUSED)
        return WrenTVApi(url).startPair()
    }

    /** The page a phone opens to approve the code (what the QR code holds). */
    fun pairingLink(p: PairStart): String {
        val base = serverUrl ?: return ""
        return base.resolve(p.path.ifEmpty { "/link?code=${p.code}" })?.toString() ?: ""
    }

    /** True once approved, and the TV is then signed in; false while waiting. Throws when the code expired. */
    suspend fun pollPairing(p: PairStart): Boolean {
        val url = serverUrl ?: return false
        val r = WrenTVApi(url).pollPair(p.code, p.secret)
        val token = r.token
        if (r.status != "approved" || token == null) return false
        scope.launch { finishSignIn(url, TokenSource(token), null, key(url), fresh = true) }
        return true
    }

    /** A sign-in code a TV shows, looked up before it's approved. [account]: the TV doesn't know a server yet. */
    data class TvCode(val code: String, val device: String, val account: Boolean)

    /** Finds the TV behind a code: an account code first, then this server's own. */
    suspend fun lookUpTvCode(raw: String): TvCode {
        val code = normalizeTvCode(raw)
        if (code.length != 8) throw WrenTVException("Codes are 8 letters and numbers, like ABCD-EFGH")
        val api = api ?: throw WrenTVException("Not connected")
        var accountError: Exception? = null
        val auth = api.auth
        if (auth?.accountSession != null) {
            try {
                val d = accounts.linkDevice(code, true, auth.accountToken())
                return TvCode(code, d.deviceName.ifEmpty { "TV" }, true)
            } catch (e: Exception) {
                accountError = e
            }
        }
        val info = try { api.pairInfo(code) } catch (e: Exception) { throw accountError ?: e }
        if (info.approved) throw WrenTVException("This code was already used. Get a new one on the TV.")
        return TvCode(code, info.device, false)
    }

    /** Signs the TV in: to this account, or to this server as this user. */
    suspend fun approveTvCode(c: TvCode) {
        val api = api ?: throw WrenTVException("Not connected")
        if (c.account) {
            val auth = api.auth ?: throw WrenTVException("Not signed in")
            accounts.linkDevice(c.code, false, auth.accountToken())
        } else {
            api.approvePair(c.code)
        }
    }

    /** Re-checks access after the owner shares the server. */
    suspend fun retryAccess() {
        val url = serverUrl ?: return
        if (server?.usesAccounts != true) return
        val client = accounts
        val session = store.session(client.storeKey) ?: return
        accountInvites = client.invites(session)
        server = runCatching { WrenTVApi(url).serverInfo() }.getOrNull() ?: server
        staying { serverSignIn(url, server?.serverId, session) }
    }

    private fun serverTokenKey(serverId: String) = "server:$serverId"

    /**
     * Signs in to a media server with the Wren TV account, without showing the
     * server the account's token (which would work on the account service and
     * on every other server too). The app asks the account service for a
     * ticket for this one server and hands that over; the server answers with
     * a token of its own, kept for next time.
     */
    private suspend fun serverSignIn(at: HttpUrl, serverId: String?, session: AccountSession, retried: Boolean = false) {
        accountEmail = session.email
        val name = server?.name ?: "This server"
        if (serverId.isNullOrEmpty()) {
            accessIssue = "$name hasn't been set up yet. Open it in a web browser to claim it with your account."
            return
        }
        val key = serverTokenKey(serverId)
        val saved = store.token(key)
        val auth = TokenSource(accounts, session, store, saved ?: "")
        val url = secured(at, serverId, auth)
        if (!plainHttp.allows(url, again = true)) {
            accessIssue = PlainHttp.REFUSED
            return
        }
        if (saved == null) {
            try {
                val ticket = accounts.serverTicket(serverId, auth.accountToken())
                val r = WrenTVApi(url).exchange(ticket, deviceName())
                // Saved once someone has said who's watching.
                auth.setServerToken(r.token)
            } catch (e: CancellationException) {
                throw e
            } catch (e: WrenTVException) {
                when {
                    e.status == 404 || e.status == 405 -> accessIssue = "$name needs to be updated before this version of the app can sign in to it."
                    e.status == 401 && e.message == "Your sign-in expired" -> clearCredentials()
                    e.status == 403 || e.message?.contains("access", ignoreCase = true) == true ->
                        accessIssue = "${session.email} doesn't have access to $name. Ask the owner to share it with this email address."
                    e.status == 409 -> accessIssue = "$name hasn't been set up yet. Open it in a web browser to claim it with your account."
                    else -> accessIssue = e.message
                }
                return
            } catch (e: Exception) {
                accessIssue = e.message ?: "Couldn't reach the server"
                return
            }
        }
        val rejected = finishSignIn(url, auth, session.email, key, fresh = saved == null, keepAccountOn401 = !retried)
        if (rejected && !retried) {
            // The server no longer takes its old token (signed out there, or
            // it was reset): ask for a new one, once.
            store.setToken(key, null)
            serverSignIn(url, serverId, session, retried = true)
        }
    }

    /** An https address for the same server, when this one is exposed and the account knows a better one that answers. */
    private suspend fun secured(url: HttpUrl, serverId: String, auth: TokenSource): HttpUrl {
        if (!url.isExposed) return url
        val token = runCatching { auth.accountToken() }.getOrNull() ?: return url
        val row = accounts.addresses(serverId, token) ?: return url
        return AddressPicker.best(AddressPicker.candidates(url, row.local_urls ?: emptyList(), row.public_url, row.remote_url), serverId) ?: url
    }

    /** Returns true when the server turned the token down and [keepAccountOn401] left the sign-in alone for the caller to retry. */
    private suspend fun finishSignIn(
        url: HttpUrl, auth: TokenSource, email: String?, key: String, fresh: Boolean = false, keepAccountOn401: Boolean = false,
    ): Boolean {
        val api = WrenTVApi(url, auth)
        accountEmail = email
        try {
            val me = api.me()
            accessIssue = null
            arrive(api, me, key, fresh)
        } catch (e: CancellationException) {
            throw e
        } catch (e: WrenTVException) {
            if (e.profileGone) { profileWasDeleted(api); return false }
            val name = server?.name ?: "this server"
            when (e.status) {
                401 -> if (keepAccountOn401) return true else clearCredentials()
                403 -> accessIssue = "${email ?: "This account"} doesn't have access to $name. Ask the owner to share it with this email address."
                409 -> accessIssue = "$name hasn't been set up yet. Open it in a web browser to claim it with your account."
                else -> accessIssue = e.message
            }
        } catch (e: Exception) {
            accessIssue = e.message ?: "Couldn't reach the server"
        }
        return false
    }

    internal fun signedIn(api: WrenTVApi, user: User) {
        this.api = api
        this.user = user
        downloads.connect(api, limits)
        scope.launch { reloadLibraries() }
        scope.launch {
            val p = runCatching { api.prefs() }.getOrNull() ?: return@launch
            if (this@AppState.user?.id != user.id) return@launch
            // Not the last person's.
            val size = p.posterSize?.takeIf { it in listOf("small", "medium", "large") } ?: if (profiles.list.size > 1) "medium" else return@launch
            posterSizeValue = size; store.setString("posterSize", size)
        }
        listen()
        pickAddress()
    }

    private fun clearCredentials() {
        serverUrl?.let { store.setToken(key(it), null) }
        // The address may have changed since signing in.
        if (profiles.key.isNotEmpty()) store.setToken(profiles.key, null)
        account?.let { s -> scope.launch { accounts.signOut(s) } }
        store.setSession(accounts.storeKey, null)
        account = null
        accountServers = null
        accountInvites = emptyList()
        listOfNotNull(server?.serverId, store.serverId).filter { it.isNotEmpty() }.forEach { store.setToken(serverTokenKey(it), null) }
        accountEmail = null
        accessIssue = null
    }

    // Addresses

    /**
     * Switches to the best address the server published (secure LAN at home,
     * the public or automatic remote address elsewhere). Runs after sign-in
     * and whenever the network changes.
     */
    fun pickAddress() {
        picking?.cancel()
        picking = scope.launch {
            val api = api ?: return@launch
            val entered = serverUrl ?: return@launch
            val info = server ?: return@launch
            val id = info.addressId
            var local = info.localUrls ?: emptyList()
            var publicUrl: String? = null
            var remoteUrl: String? = null
            val auth = api.auth
            val accountToken = if (auth?.accountSession != null) runCatching { auth.accountToken() }.getOrNull() else null
            if (accountToken != null) {
                accounts.addresses(id, accountToken)?.let { row ->
                    local = row.local_urls ?: local
                    publicUrl = row.public_url
                    remoteUrl = row.remote_url
                }
            }
            val candidates = AddressPicker.candidates(entered, local, publicUrl, remoteUrl)
            store.serverId = id
            store.serverAddresses = candidates.map { it.toString() }
            val best = AddressPicker.best(candidates, id) ?: return@launch
            val current = this@AppState.api ?: return@launch
            if (AddressPicker.key(best) == AddressPicker.key(current.baseUrl)) return@launch
            if (!plainHttp.allows(best, again = false) || this@AppState.api?.auth !== current.auth) return@launch
            val next = WrenTVApi(best, current.auth)
            this@AppState.api = next
            downloads.connect(next, limits)
            listen()
        }
    }

    private fun watchNetwork(context: Context) {
        val cm = context.getSystemService(ConnectivityManager::class.java) ?: return
        var first = true
        cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                if (first) { first = false; return }
                scope.launch {
                    delay(2000) // let the new network settle
                    pickAddress()
                }
            }
        })
    }

    /** Deletes the Wren TV account, then signs out. */
    suspend fun deleteAccount(password: String) {
        val session = account ?: return
        // Listed first: afterwards the account can't say which servers it used.
        val servers = runCatching { accounts.servers(session) }.getOrNull() ?: accountServers.orEmpty()
        accounts.deleteAccount(session.email, password)
        servers.forEach { store.setToken(serverTokenKey(it.id), null) }
        signOut()
    }

    fun signOut() {
        // Account servers are found again through the account, so forget the address too.
        val viaAccount = account != null || server?.usesAccounts == true
        onSignOut?.let { f -> scope.launch { f(appContext) } }
        clearCredentials()
        val hide = profiles.list.any { it.kids || it.hasPin }
        leaveServer()
        downloads.signedOut(hide)
        if (viaAccount) {
            serverUrl = null
            server = null
            store.serverUrl = null
        }
    }

    suspend fun reloadLibraries() {
        val api = api ?: return
        runCatching { api.libraries() }.getOrNull()?.let { libraries = it }
        refreshStatus()
    }

    /**
     * Streaming can be turned on or off (or lose its debrid key) at any time,
     * and the user's limits can change, so this runs on every reconnect and
     * whenever the app comes back to the front.
     */
    suspend fun refreshStatus() {
        val api = api ?: return
        runCatching { api.serverInfo() }.getOrNull()?.let { info -> server = server?.copy(streaming = info.streaming, liveTv = info.liveTv) }
        try {
            val me = api.me()
            // Someone else may have come in meanwhile.
            if (me.user.id != user?.id) return
            limits = me.limits
            downloads.connect(this.api ?: api, me.limits)
            refreshProfiles()
        } catch (e: CancellationException) {
            throw e
        } catch (e: WrenTVException) {
            if (e.profileGone && user != null) profileWasDeleted(api)
        } catch (_: Exception) {}
    }

    private fun listen() {
        eventsJob?.cancel()
        eventsJob = scope.launch {
            var first = true
            while (isActive) {
                val api = api ?: return@launch
                if (!first) refreshStatus()
                first = false
                runCatching { api.events().collect { handle(it) } }
                delay(3000)
            }
        }
    }

    private var pendingRefresh: Job? = null

    private fun handle(ev: ServerEvent) {
        when (ev.type) {
            "library.updated", "item.added", "item.updated", "scan.finished" -> scheduleRefresh()
        }
    }

    /** Coalesce bursts of events (a scan emits many) into one refresh. */
    private fun scheduleRefresh() {
        pendingRefresh?.cancel()
        pendingRefresh = scope.launch {
            delay(800)
            refreshTick++
            reloadLibraries()
        }
    }

    private fun key(url: HttpUrl) = AddressPicker.key(url)
}

/** Codes are 8 characters; TVs show them as ABCD-EFGH. A scanned /link?code= link gives just its code. */
fun normalizeTvCode(s: String): String {
    val raw = Regex("""[?&]code=([^&#]+)""").find(s)?.groupValues?.get(1) ?: s
    return raw.uppercase().filter { it in "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" }
}

/** A show's title as the server matches it: case and punctuation don't count. */
fun showKey(title: String): String = title.lowercase().split(Regex("[^\\p{L}\\p{N}]+")).filter { it.isNotEmpty() }.joinToString(" ")
