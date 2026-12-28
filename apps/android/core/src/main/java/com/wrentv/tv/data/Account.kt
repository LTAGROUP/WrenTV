package com.wrentv.tv.data

import android.content.Context
import android.content.SharedPreferences
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

/** A signed-in Wren TV account (Supabase Auth session). */
@Serializable
data class AccountSession(val accessToken: String, val refreshToken: String, val expiresAt: Double, val email: String) {
    /** The account's user id, from the access token. */
    val userId: String? get() = runCatching {
        val part = accessToken.split('.')[1]
        val body = String(android.util.Base64.decode(part, android.util.Base64.URL_SAFE or android.util.Base64.NO_PADDING or android.util.Base64.NO_WRAP))
        json.parseToJsonElement(body).jsonObject["sub"]?.jsonPrimitive?.content
    }.getOrNull()
}

/** Where sign-ins and server addresses are kept. The app's private storage is only readable by this app. */
class Store(context: Context) {
    private val prefs: SharedPreferences = context.getSharedPreferences("wrentv", Context.MODE_PRIVATE)

    init {
        Client.deviceId = prefs.getString("deviceId", null)
            ?: java.util.UUID.randomUUID().toString().also { prefs.edit().putString("deviceId", it).apply() }
    }

    var serverUrl: String?
        get() = prefs.getString("serverURL", null)
        set(v) = prefs.edit().putString("serverURL", v).apply()

    var serverId: String?
        get() = prefs.getString("serverId", null)
        set(v) = prefs.edit().putString("serverId", v).apply()

    var serverAddresses: List<String>
        get() = prefs.getString("serverAddresses", null)?.split('\n')?.filter { it.isNotEmpty() } ?: emptyList()
        set(v) = prefs.edit().putString("serverAddresses", v.joinToString("\n")).apply()

    /** Local-account tokens and device tokens, by server address. */
    fun token(key: String): String? = prefs.getString("token:$key", null)
    fun setToken(key: String, token: String?) = prefs.edit().apply { if (token == null) remove("token:$key") else putString("token:$key", token) }.apply()

    fun session(key: String): AccountSession? =
        prefs.getString("session:$key", null)?.let { runCatching { json.decodeFromString<AccountSession>(it) }.getOrNull() }

    fun setSession(key: String, s: AccountSession?) = prefs.edit().apply {
        if (s == null) remove("session:$key") else putString("session:$key", json.encodeToString(AccountSession.serializer(), s))
    }.apply()

    fun string(key: String, def: String): String = prefs.getString(key, def) ?: def
    fun setString(key: String, v: String) = prefs.edit().putString(key, v).apply()
    fun int(key: String, def: Int): Int = prefs.getInt(key, def)
    fun setInt(key: String, v: Int) = prefs.edit().putInt(key, v).apply()
    fun bool(key: String, def: Boolean): Boolean = prefs.getBoolean(key, def)
    fun setBool(key: String, v: Boolean) = prefs.edit().putBoolean(key, v).apply()
}

/** The Wren TV account service. The publishable key is public: every account server hands it to its clients in /api/server. */
val WrenAccounts = SupabaseInfo("https://buycndonhmcafzzcvmgu.supabase.co", "sb_publishable_vNiXbucy_8L_RQBFPoBPvA_HNZv1i15")

/** A server this account owns or has been shared, as the account service lists it. */
@Serializable
data class AccountServer(
    val id: String,
    val name: String,
    val owner_id: String,
    val local_urls: List<String>? = null,
    val public_url: String? = null,
    val remote_url: String? = null,
    val last_seen_at: String? = null,
) {
    /** Every address the server published, best first. */
    val candidates: List<HttpUrl> get() = AddressPicker.candidates(null, local_urls ?: emptyList(), public_url, remote_url)

    /** Heard from in the last ten minutes. */
    val online: Boolean get() = runCatching {
        System.currentTimeMillis() - java.time.OffsetDateTime.parse(last_seen_at).toInstant().toEpochMilli() < 10 * 60_000
    }.getOrDefault(false)
}

/** Someone's offer to share their server with this account. */
@Serializable
data class ServerInvite(val id: String, val server_name: String = "", val from_name: String = "", val from_email: String = "") {
    /** Who sent it. The email is always there: anyone can pick any name. */
    val from: String get() = if (from_name.isEmpty()) from_email else "$from_name, $from_email"
}

/** A sign-in code shown on this TV until a signed-in phone or browser approves it. */
@Serializable
data class DeviceLink(val code: String, val device_secret: String, val expires_at: String = "")

/** Talks to the Wren TV account service (Supabase Auth over REST). */
class AccountClient(info: SupabaseInfo) {
    private val url = info.url.trimEnd('/')
    private val key = info.publishableKey

    /** Key under which the session is stored; shared by every server that uses the same account service. */
    val storeKey: String get() = "account:$url"

    @Serializable
    private data class TokenResponse(
        val access_token: String? = null,
        val refresh_token: String? = null,
        val expires_in: Double? = null,
        val expires_at: Double? = null,
        val user: U? = null,
    ) {
        @Serializable
        data class U(val email: String? = null)
    }

    @Serializable
    private data class ErrorResponse(val msg: String? = null, val message: String? = null, val error_description: String? = null, val error: String? = null)

    private suspend fun request(path: String, body: JsonElement, bearer: String? = null): String {
        val b = Request.Builder().url("$url$path").header("apikey", key)
            .post(body.toString().toRequestBody("application/json".toMediaType()))
        bearer?.let { b.header("Authorization", "Bearer $it") }
        return Http.client.newCall(b.build()).await().use { r ->
            val text = withContext(Dispatchers.IO) { r.body?.string() ?: "" }
            if (r.code >= 400) {
                val e = runCatching { json.decodeFromString<ErrorResponse>(text) }.getOrNull()
                val msg = e?.msg ?: e?.error_description ?: e?.message ?: e?.error ?: "HTTP ${r.code}"
                throw WrenTVException(msg.replaceFirstChar { it.uppercase() }, r.code)
            }
            text
        }
    }

    private fun session(text: String, fallback: String): AccountSession? {
        val t = json.decodeFromString<TokenResponse>(text)
        val access = t.access_token ?: return null
        val refresh = t.refresh_token ?: return null
        val expires = t.expires_at ?: (System.currentTimeMillis() / 1000.0 + (t.expires_in ?: 3600.0))
        return AccountSession(access, refresh, expires, t.user?.email ?: fallback)
    }

    suspend fun signIn(email: String, password: String): AccountSession {
        val text = request("/auth/v1/token?grant_type=password", buildJsonObject { put("email", email); put("password", password) })
        val s = session(text, email) ?: throw WrenTVException("Sign-in failed")
        return s
    }

    /** Deletes the account for good. Signs in first, so only its password can. */
    suspend fun deleteAccount(email: String, password: String) {
        val fresh = try { signIn(email, password) } catch (e: WrenTVException) { throw if (e.status == 400) WrenTVException("That password isn’t right.", 400) else e }
        request("/functions/v1/delete-account", buildJsonObject { put("password", password) }, fresh.accessToken)
    }

    /** Returns null when the account must confirm its email before signing in. */
    suspend fun signUp(email: String, password: String, name: String): AccountSession? {
        val text = request("/auth/v1/signup", buildJsonObject {
            put("email", email); put("password", password)
            putJsonObject("data") { put("display_name", name) }
        })
        val s = session(text, email) ?: return null
        return s
    }

    suspend fun refresh(s: AccountSession): AccountSession {
        val text = request("/auth/v1/token?grant_type=refresh_token", buildJsonObject { put("refresh_token", s.refreshToken) })
        return session(text, s.email) ?: throw WrenTVException("Your sign-in expired", 401)
    }

    suspend fun signOut(s: AccountSession) {
        runCatching { request("/auth/v1/logout", buildJsonObject {}, s.accessToken) }
    }

    @Serializable
    data class ServerAddresses(val local_urls: List<String>? = null, val public_url: String? = null, val remote_url: String? = null)

    /** The addresses a server published in its heartbeat (visible to its owner and the accounts it's shared with). */
    suspend fun addresses(serverId: String, accessToken: String): ServerAddresses? = runCatching {
        val u = "$url/rest/v1/servers".toHttpUrl().newBuilder()
            .addQueryParameter("id", "eq.$serverId")
            .addQueryParameter("select", "local_urls,public_url,remote_url").build()
        val req = Request.Builder().url(u).header("apikey", key).header("Authorization", "Bearer $accessToken").build()
        Http.client.newCall(req).await().use { r ->
            if (r.code != 200) return null
            json.decodeFromString<List<ServerAddresses>>(withContext(Dispatchers.IO) { r.body!!.string() }).firstOrNull()
        }
    }.getOrNull()

    private suspend fun get(path: String, bearer: String): String {
        val req = Request.Builder().url("$url$path").header("apikey", key).header("Authorization", "Bearer $bearer").build()
        return Http.client.newCall(req).await().use { r ->
            val text = withContext(Dispatchers.IO) { r.body?.string() ?: "" }
            if (r.code >= 400) throw WrenTVException("Couldn't load your servers", r.code)
            text
        }
    }

    /** The servers this account owns or has been shared, most recently seen first. */
    suspend fun servers(s: AccountSession): List<AccountServer> =
        json.decodeFromString(get("/rest/v1/servers?select=id,name,owner_id,local_urls,public_url,remote_url,last_seen_at&order=last_seen_at.desc.nullslast", s.accessToken))

    /** Asks for a code to show on this TV; anyone signed in on a phone or browser can approve it. */
    suspend fun startLink(deviceName: String): DeviceLink {
        val text = request("/rest/v1/rpc/create_device_link", buildJsonObject { put("p_device_name", deviceName); put("p_platform", Client.platform) })
        return json.decodeFromString<List<DeviceLink>>(text).first()
    }

    @Serializable
    private data class LinkPoll(val status: String, val token_hash: String? = null)

    /**
     * The TV's own session once the code is approved; null while waiting.
     * Throws (404) once the code has expired.
     */
    suspend fun pollLink(link: DeviceLink): AccountSession? {
        val text = request("/rest/v1/rpc/poll_device_link", buildJsonObject { put("p_code", link.code); put("p_device_secret", link.device_secret) })
        val p = json.decodeFromString<List<LinkPoll>>(text).firstOrNull() ?: return null
        when (p.status) {
            "expired" -> throw WrenTVException("This code has expired", 404)
            "approved" -> {}
            else -> return null
        }
        val hash = p.token_hash ?: return null
        val s = session(request("/auth/v1/verify", buildJsonObject { put("type", "magiclink"); put("token_hash", hash) }), "")
            ?: throw WrenTVException("Sign-in failed")
        return s
    }

    @Serializable
    data class LinkedDevice(val deviceName: String = "")

    /** Looks up ([check]) or approves a sign-in code a TV shows before it knows any server; approving signs the TV in to this account. */
    suspend fun linkDevice(code: String, check: Boolean, accessToken: String): LinkedDevice {
        val text = request("/functions/v1/link-device", buildJsonObject { put("code", code); put("check", check) }, accessToken)
        return json.decodeFromString(text)
    }

    /**
     * A ticket that signs this account in to one media server. The server
     * redeems it with the account service to learn who is signing in; it works
     * once, for that server only, for two minutes. This is what a media server
     * is given instead of the account's own token, which would work everywhere.
     */
    suspend fun serverTicket(serverId: String, accessToken: String): String {
        val text = request("/rest/v1/rpc/issue_server_ticket", buildJsonObject { put("p_server_id", serverId) }, accessToken)
        return runCatching { json.decodeFromString<String>(text) }.getOrNull()?.takeIf { it.isNotEmpty() }
            ?: throw WrenTVException("Couldn't sign in to the server")
    }

    /** Servers other people want to share with this account. Empty when they can't be loaded: the server list still works. */
    suspend fun invites(s: AccountSession): List<ServerInvite> = try {
        json.decodeFromString(request("/rest/v1/rpc/my_invites", buildJsonObject {}, s.accessToken))
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        emptyList()
    }

    /** Accepts or declines an invite; only an accepted one gives access. False when it's no longer there. */
    suspend fun answerInvite(id: String, accept: Boolean, s: AccountSession): Boolean =
        request("/rest/v1/rpc/answer_invite", buildJsonObject { put("p_invite_id", id); put("p_accept", accept) }, s.accessToken).trim() == "true"

    // Who a server is shared with. The account service lets only its owner change this.

    /** Reads or changes rows of a table; what changed comes back. */
    private suspend fun rows(method: String, table: String, filters: Map<String, String>, bearer: String, body: JsonElement? = null): String {
        val u = "$url/rest/v1/$table".toHttpUrl().newBuilder().apply { filters.forEach { (k, v) -> addQueryParameter(k, v) } }.build()
        val b = Request.Builder().url(u).header("apikey", key).header("Authorization", "Bearer $bearer")
            .method(method, body?.toString()?.toRequestBody("application/json".toMediaType()))
        if (method != "GET") b.header("Prefer", "return=representation")
        return Http.client.newCall(b.build()).await().use { r ->
            val text = withContext(Dispatchers.IO) { r.body?.string() ?: "" }
            if (r.code >= 400) {
                val e = runCatching { json.parseToJsonElement(text).jsonObject }.getOrNull()
                // 23505: that row exists already.
                throw WrenTVException(if (e?.get("code")?.jsonPrimitive?.content == "23505") "They've already been invited."
                    else e?.get("message")?.jsonPrimitive?.content ?: "Couldn't reach your Wren TV account.", r.code)
            }
            text
        }
    }

    suspend fun sharing(serverId: String, token: String): ServerSharing {
        val shares: List<ServerShare> = json.decodeFromString(rows("GET", "server_shares",
            mapOf("server_id" to "eq.$serverId", "select" to "user_id,library_ids", "order" to "created_at"), token))
        val invites: List<SentInvite> = json.decodeFromString(rows("GET", "share_invites",
            mapOf("server_id" to "eq.$serverId", "select" to "id,email,library_ids", "order" to "created_at"), token))
        val profiles: List<AccountProfile> = if (shares.isEmpty()) emptyList() else json.decodeFromString(rows("GET", "profiles",
            mapOf("id" to "in.(${shares.joinToString(",") { it.user_id }})", "select" to "id,display_name,email"), token))
        return ServerSharing(shares, invites, profiles)
    }

    private fun libraryIds(ids: List<String>?): JsonElement =
        ids?.let { l -> kotlinx.serialization.json.JsonArray(l.map { kotlinx.serialization.json.JsonPrimitive(it) }) } ?: kotlinx.serialization.json.JsonNull

    suspend fun invite(email: String, serverId: String, libraries: List<String>?, token: String): SentInvite {
        val text = rows("POST", "share_invites", emptyMap(), token,
            buildJsonObject { put("server_id", serverId); put("email", email); put("library_ids", libraryIds(libraries)) })
        return json.decodeFromString<List<SentInvite>>(text).firstOrNull() ?: throw WrenTVException("Couldn't save the invite.")
    }

    /** Emails an invite, or emails it again. It stands even when this fails. */
    suspend fun emailInvite(id: String, token: String) { request("/functions/v1/invite-email", buildJsonObject { put("inviteId", id) }, token) }

    suspend fun cancelInvite(id: String, token: String) { rows("DELETE", "share_invites", mapOf("id" to "eq.$id"), token) }

    suspend fun setShare(serverId: String, user: String, libraries: List<String>?, token: String) {
        val text = rows("PATCH", "server_shares", mapOf("server_id" to "eq.$serverId", "user_id" to "eq.$user", "select" to "user_id,library_ids"), token,
            buildJsonObject { put("library_ids", libraryIds(libraries)) })
        if (json.decodeFromString<List<ServerShare>>(text).isEmpty()) throw WrenTVException("They no longer have access to this server.")
    }

    suspend fun removeShare(serverId: String, user: String, token: String) {
        rows("DELETE", "server_shares", mapOf("server_id" to "eq.$serverId", "user_id" to "eq.$user"), token)
    }
}

/**
 * Supplies the bearer token for media-server requests.
 *
 * A server only ever gets a token it issued itself: a local sign-in, a linked
 * device's token, or the token it gave in exchange for a server ticket. The
 * Wren TV account's own token works on the account service and on every
 * server the account can use, so it goes to the account service alone
 * ([accountToken]), never to a media server.
 */
class TokenSource private constructor(
    @Volatile private var server: String,
    private val client: AccountClient?,
    private var session: AccountSession?,
    private val store: Store?,
) {
    constructor(localToken: String) : this(localToken, null, null, null)
    /** [serverToken] is the server's own token for this account ("" until it's exchanged). */
    constructor(client: AccountClient, session: AccountSession, store: Store, serverToken: String) : this(serverToken, client, session, store)

    private val mutex = Mutex()
    /**
     * The last failed refresh. A rejected refresh token is never retried, and
     * other failures wait a while, so a broken sign-in can't hammer the account
     * service (which rate-limits every device on the same network).
     */
    private var failure: Exception? = null
    private var failedAt = 0L
    private var spent = false

    val accountSession: AccountSession? get() = session
    val email: String? get() = session?.email

    /** The bearer for the media server. */
    @Suppress("RedundantSuspendModifier")
    suspend fun token(): String = server

    fun setServerToken(t: String) { server = t }

    /** The same sign-in, with the token of another profile. */
    fun opening(token: String): TokenSource = TokenSource(token, client, session, store)

    /** The account's own token, refreshed when it is about to expire. Only for requests to the account service. */
    suspend fun accountToken(): String {
        val client = client ?: throw WrenTVException("Not signed in to a Wren TV account", 401)
        return mutex.withLock {
            val s = session ?: throw WrenTVException("Not signed in to a Wren TV account", 401)
            if (s.expiresAt - 60 > System.currentTimeMillis() / 1000.0) return@withLock s.accessToken
            if (spent) throw WrenTVException("Your sign-in expired", 401)
            failure?.let { if (System.currentTimeMillis() - failedAt < 30_000) throw it }
            val fresh = try {
                client.refresh(s)
            } catch (e: WrenTVException) {
                failure = e
                failedAt = System.currentTimeMillis()
                if (e.status == 400 || e.status == 401 || e.status == 403) {
                    spent = true
                    throw WrenTVException("Your sign-in expired", 401)
                }
                throw e
            }
            failure = null
            session = fresh
            store?.setSession(client.storeKey, fresh)
            fresh.accessToken
        }
    }
}
