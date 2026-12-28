package com.wrentv.tv.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.job
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.serializer
import okhttp3.Call
import okhttp3.Callback
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import java.io.IOException
import java.util.TimeZone
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resumeWithException

class WrenTVException(
    message: String,
    val status: Int = 0,
    /** The profile this app was using was deleted. */
    val profileGone: Boolean = false,
    /** The profile has a PIN. */
    val pinRequired: Boolean = false,
    /** Seconds until another PIN can be tried. */
    val retryAfter: Int? = null,
) : Exception(message)

/** An answer that means a proxy couldn't reach the server, or that it is stopping. */
fun awayStatus(status: Int) = status in 502..504 || status in 520..599

/** What became of a progress report. */
sealed interface ReportOutcome {
    data object Sent : ReportOutcome
    /** The server didn't answer: it says nothing about the file. */
    data object Away : ReportOutcome
    /** The server owner stopped this stream, and said why. */
    data class Stopped(val why: String) : ReportOutcome
}

/** Whether a session's stream can still be read. */
enum class StreamState { There, Gone, Away }

val json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    coerceInputValues = true
    encodeDefaults = true
}

object Http {
    val client: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(15, TimeUnit.SECONDS)
        .readTimeout(30, TimeUnit.SECONDS)
        .build()

    /** For play, which can take a while to get a stream ready. */
    val slow: OkHttpClient = client.newBuilder().readTimeout(90, TimeUnit.SECONDS).build()

    /** For the server's event stream, which stays open. */
    val streaming: OkHttpClient = client.newBuilder().readTimeout(0, TimeUnit.SECONDS).build()
}

suspend fun Call.await(): Response = suspendCancellableCoroutine { cont ->
    enqueue(object : Callback {
        override fun onFailure(call: Call, e: IOException) {
            if (!cont.isCancelled) cont.resumeWithException(e)
        }

        override fun onResponse(call: Call, response: Response) {
            cont.resume(response) { _, _, _ -> response.close() }
        }
    })
    cont.invokeOnCancellation { runCatching { cancel() } }
}

/**
 * Makes the call and hands its answer to [block], all off the main thread.
 * Closing an answer that wasn't read to the end writes to the connection, and
 * over HTTPS Android stops an app that does that on the main thread. Being
 * cancelled halfway closes it early too, so nothing here should [await] a call
 * on the main thread and close it there.
 */
suspend fun <T> Call.read(block: suspend (Response) -> T): T = withContext(Dispatchers.IO) { await().use { block(it) } }

private val jsonType = "application/json".toMediaType()

/** Thin async client for the Wren TV server API. */
class WrenTVApi(val baseUrl: HttpUrl, val auth: TokenSource? = null) {

    fun url(path: String, query: Map<String, String> = emptyMap()): HttpUrl {
        val b = baseUrl.newBuilder()
        val base = baseUrl.encodedPath.trimEnd('/')
        b.encodedPath(base + path.substringBefore('?'))
        query.forEach { (k, v) -> b.addQueryParameter(k, v) }
        return b.build()
    }

    /** Absolute URL for a server-relative path like "/stream/…". */
    fun absolute(path: String): String = baseUrl.resolve(path)?.toString() ?: (baseUrl.toString().trimEnd('/') + path)

    fun imageUrl(path: String?, size: String = "w342"): String? {
        if (path.isNullOrEmpty()) return null
        return url("/api/images/$size/${path.removePrefix("/")}").toString()
    }

    suspend fun send(method: String, path: String, query: Map<String, String> = emptyMap(), body: JsonElement? = null, http: OkHttpClient = Http.client): String {
        val b = Request.Builder().url(url(path, query)).header("X-WrenTV-Client", CLIENT_NAME).header("X-WrenTV-Device", Client.deviceId)
        auth?.let { b.header("Authorization", "Bearer ${it.token()}") }
        val rb = body?.toString()?.toRequestBody(jsonType) ?: if (method == "GET" || method == "DELETE") null else "".toRequestBody(jsonType)
        b.method(method, rb)
        return http.newCall(b.build()).read { r ->
            val text = r.body?.string() ?: ""
            if (r.code >= 400) {
                val e = runCatching { json.parseToJsonElement(text).jsonObject }.getOrNull()
                fun said(k: String) = runCatching { e?.get(k)?.jsonPrimitive?.content }.getOrNull()
                val gone = said("profileGone") == "true"
                if (gone) onProfileGone?.invoke()
                throw WrenTVException(said("error") ?: r.message.ifEmpty { "HTTP ${r.code}" }, r.code, gone,
                    said("pinRequired") == "true", said("retryAfter")?.toDoubleOrNull()?.toInt())
            }
            text
        }
    }

    suspend inline fun <reified T> get(path: String, query: Map<String, String> = emptyMap()): T =
        json.decodeFromString(serializer<T>(), send("GET", path, query))

    suspend inline fun <reified T> post(path: String, body: JsonElement? = null): T =
        json.decodeFromString(serializer<T>(), send("POST", path, body = body))

    private inline fun <reified T> enc(v: T): JsonElement = json.encodeToJsonElement(serializer<T>(), v)

    // Endpoints

    suspend fun serverInfo(): ServerInfo = get("/api/server")

    /** Signs in with a server ticket from the account service; the server answers with a token of its own. */
    suspend fun exchange(ticket: String, device: String): AuthResponse = post("/api/auth/exchange", buildJsonObject {
        put("ticket", ticket); put("device", device)
    })

    suspend fun login(username: String, password: String): AuthResponse = post("/api/auth/login", buildJsonObject {
        put("username", username); put("password", password); put("device", deviceName())
    })

    suspend fun setupOwner(username: String, password: String): AuthResponse = post("/api/setup/owner", buildJsonObject {
        put("username", username); put("password", password); put("displayName", username); put("device", deviceName())
    })

    // TV sign-in from a phone or browser
    suspend fun startPair(): PairStart = post("/api/pair", buildJsonObject { put("device", deviceName()) })
    suspend fun pollPair(code: String, secret: String): PairPoll = post("/api/pair/$code/poll", buildJsonObject { put("secret", secret) })

    suspend fun me(): MeResponse = get("/api/me")
    suspend fun home(): HomeResponse = get("/api/home")
    suspend fun libraries(): List<Library> = get("/api/libraries")

    suspend fun items(library: String, sort: String, genre: String? = null, unwatched: Boolean = false): ItemPage {
        val q = mutableMapOf("sort" to sort, "limit" to "5000")
        genre?.let { q["genre"] = it }
        if (unwatched) q["unwatched"] = "1"
        return get("/api/libraries/$library/items", q)
    }

    suspend fun genres(library: String? = null): List<GenreCount> =
        get("/api/genres", library?.let { mapOf("libraryId" to it) } ?: emptyMap())

    suspend fun genreItems(genre: String, library: String? = null, kind: String? = null, sort: String = "title", unwatched: Boolean = false): ItemPage {
        val q = mutableMapOf("genre" to genre, "sort" to sort)
        library?.let { q["libraryId"] = it }
        kind?.let { q["kind"] = it }
        if (unwatched) q["unwatched"] = "1"
        return get("/api/genres/items", q)
    }

    /** Collection rows the admin put on a library's page, in order (empty on servers without them). */
    suspend fun libraryRows(library: String): List<CollectionShelf> =
        try { get("/api/libraries/$library/rows") } catch (e: WrenTVException) { if (e.status == 404) emptyList() else throw e }

    suspend fun collections(library: String? = null): List<WrenCollection> =
        get("/api/collections", library?.let { mapOf("libraryId" to it) } ?: emptyMap())

    /** Collections named like [q], for search. Older servers ignore q, so the names are checked here too. */
    suspend fun searchCollections(q: String): List<WrenCollection> {
        val key = { s: String -> s.lowercase().filter { it.isLetterOrDigit() } }
        return get<List<WrenCollection>>("/api/collections", mapOf("q" to q)).filter { key(it.name).contains(key(q)) }
    }

    suspend fun collection(id: String, sort: String? = null): CollectionDetail =
        get("/api/collections/$id", sort?.let { mapOf("sort" to it) } ?: emptyMap())

    suspend fun collectionPage(id: String, sort: String, offset: Int, limit: Int = CollectionPager.PageSize): CollectionPage =
        get("/api/collections/$id", buildMap {
            put("offset", "$offset")
            put("limit", "$limit")
            if (sort.isNotEmpty()) put("sort", sort)
        })

    suspend fun addToCollection(id: String, items: List<String>) {
        send("POST", "/api/collections/$id/items", body = buildJsonObject { put("itemIds", enc(items)) })
    }

    suspend fun removeFromCollection(id: String, item: String) {
        send("DELETE", "/api/collections/$id/items/$item")
    }

    suspend fun itemCollections(id: String): List<String> = get("/api/items/$id/collections")

    // Profiles: several people on one account.
    suspend fun profiles(): ProfileList = get("/api/me/profiles")
    suspend fun openProfile(id: String, pin: String?): OpenedProfile =
        post("/api/me/profiles/$id/open", buildJsonObject { pin?.let { put("pin", it) } })
    suspend fun createProfile(c: ProfileChange): Profile = post("/api/me/profiles", enc(c))
    suspend fun changeProfile(id: String, c: ProfileChange): Profile = json.decodeFromString(send("PATCH", "/api/me/profiles/$id", body = enc(c)))
    suspend fun deleteProfile(id: String) { send("DELETE", "/api/me/profiles/$id") }

    /**
     * Takes the main profile's PIN away and opens it: "ticket" from signing in
     * to the account again, or "password" for a username made on the server.
     */
    suspend fun resetMainPin(proof: String, value: String): OpenedProfile =
        post("/api/me/profiles/reset-pin", buildJsonObject { put(proof, value) })

    /** The same server as someone else, with a token source of its own, so what the last person's pages still send stays theirs. */
    fun opening(token: String) = WrenTVApi(baseUrl, auth?.opening(token))

    // Preferences follow the user across devices.
    suspend fun prefs(): UserPrefs = get("/api/me/prefs")
    suspend fun setPrefs(p: UserPrefs): UserPrefs = json.decodeFromString(send("PATCH", "/api/me/prefs", body = enc(p)))
    suspend fun setHideWatched(v: Boolean) { send("PATCH", "/api/me/prefs", body = buildJsonObject { put("hideWatched", v) }) }
    suspend fun posterSize(): String = get<PosterPref>("/api/me/prefs").posterSize
    suspend fun setPosterSize(v: String) { send("PATCH", "/api/me/prefs", body = buildJsonObject { put("posterSize", v) }) }

    suspend fun person(id: Int): Person = get("/api/people/$id")
    suspend fun company(id: Int): Company = get("/api/companies/$id")

    // Simkl and Trakt: link with a code, then what's watched here goes there.
    suspend fun tracker(t: Tracker): TrackerStatus = get("/api/me/${t.id}")
    suspend fun trackerLink(t: Tracker): TrackerPending = post("/api/me/${t.id}/link")
    suspend fun trackerCancelLink(t: Tracker) { send("DELETE", "/api/me/${t.id}/link") }
    suspend fun trackerUnlink(t: Tracker) { send("DELETE", "/api/me/${t.id}") }
    suspend fun trackerImport(t: Tracker) { send("POST", "/api/me/${t.id}/import") }
    suspend fun trackerScrobble(t: Tracker, on: Boolean) { send("PATCH", "/api/me/${t.id}", body = buildJsonObject { put("scrobble", on) }) }

    // A sign-in code a TV shows: a signed-in phone approves it.
    suspend fun pairInfo(code: String): PairInfo = get("/api/pair/$code")
    suspend fun approvePair(code: String) { send("POST", "/api/pair/$code/approve") }

    suspend fun stats(days: Int): StatsResponse {
        val tz = TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 1000
        return get("/api/admin/stats", mapOf("days" to days.toString(), "tz" to tz.toString()))
    }

    /** What's playing now, the bandwidth it takes and the machine's load. */
    suspend fun activity(): ActivityResponse = get("/api/admin/activity")
    /** CPU and memory over the last hour, six hours or day ("1h", "6h", "24h"). */
    suspend fun system(range: String): SystemResponse = get("/api/admin/system", mapOf("range" to range))
    /** Ends someone's stream from the dashboard: their player stops and shows the message. */
    suspend fun killSession(sid: String, message: String) {
        send("DELETE", "/api/sessions/$sid", mapOf("kill" to "1", "message" to message))
    }

    suspend fun item(id: String): ItemDetail = get("/api/items/$id")
    suspend fun extras(id: String): Extras = get("/api/items/$id/extras")

    /** The theme for a movie or show (a season or episode gets its show's), saved to [into]; null when it has none. */
    suspend fun theme(id: String, into: java.io.File): java.io.File? {
        val b = Request.Builder().url(url("/api/items/$id/theme")).header("X-WrenTV-Client", CLIENT_NAME).header("X-WrenTV-Device", Client.deviceId)
        auth?.let { b.header("Authorization", "Bearer ${it.token()}") }
        return Http.client.newCall(b.build()).read { r ->
            if (!r.isSuccessful) return@read null
            into.parentFile?.mkdirs()
            val tmp = java.io.File(into.path + ".part")
            r.body?.byteStream()?.use { input -> tmp.outputStream().use { input.copyTo(it) } } ?: return@read null
            if (tmp.renameTo(into)) into else null
        }
    }
    suspend fun discoverHome(): DiscoverHome = get("/api/discover/home")

    /** A page's rows: "home", "movies", "shows" or "library:<id>". */
    suspend fun layout(scope: String): LayoutPage = get("/api/layouts/$scope")
    /** [limit] of the page's rows from [offset]; servers without paging send them all. */
    suspend fun layout(scope: String, offset: Int, limit: Int): LayoutPage =
        get("/api/layouts/$scope", mapOf("offset" to offset.toString(), "limit" to limit.toString()))
    suspend fun hub(id: String): HubPage = get("/api/hubs/${java.net.URLEncoder.encode(id, "UTF-8").replace("+", "%20")}")

    /** [default] edits everyone's default (admins); otherwise the user's own layout. */
    suspend fun layoutConfig(scope: String, default: Boolean): LayoutConfig =
        get("/api/layouts/$scope/config", mapOf("target" to if (default) "default" else "me"))
    suspend fun setLayout(scope: String, default: Boolean, entries: List<LayoutEntry>) {
        send("PUT", "/api/layouts/$scope", mapOf("target" to if (default) "default" else "me"), buildJsonObject {
            put("entries", kotlinx.serialization.json.JsonArray(entries.map {
                buildJsonObject { put("type", it.type); put("ref", it.ref); put("hidden", it.hidden) }
            }))
        })
    }
    suspend fun resetLayout(scope: String, default: Boolean) {
        send("DELETE", "/api/layouts/$scope", mapOf("target" to if (default) "default" else "me"))
    }
    suspend fun catalog(type: String, sort: String, genre: Int?, page: Int, company: Int? = null): CatalogPage =
        get("/api/discover/browse", mapOf("type" to type, "sort" to sort, "genre" to (genre?.toString() ?: ""), "page" to page.toString(),
            "company" to (company?.toString() ?: "")))

    suspend fun trending(): TrendingResponse = get("/api/discover/trending")
    /** Logo paths by title id ("movie:<tmdbId>"), "" for a title without one. */
    suspend fun titleLogos(ids: List<String>): Map<String, String> = get("/api/discover/logos", mapOf("ids" to ids.joinToString(",")))
    /** Asks the server to ready these titles' detail pages in the background; it answers at once. */
    suspend fun warmTitles(ids: List<String>) { send("POST", "/api/discover/warm", mapOf("ids" to ids.joinToString(","))) }
    suspend fun search(q: String): List<Item> = get("/api/search", mapOf("q" to q))

    suspend fun play(id: String, req: PlayRequest): PlayResponse =
        json.decodeFromString(serializer<PlayResponse>(), send("POST", "/api/items/$id/play", body = enc(req), http = Http.slow))
    suspend fun versions(id: String): VersionsResponse = get("/api/items/$id/versions")
    /** Has the server look for versions again; [versions] says how it's going. */
    suspend fun findVersions(id: String): VersionsResponse = post("/api/items/$id/find-versions")

    /**
     * Has the server find subtitles in a language that fit what's playing.
     * [track] is the file's own one to try first; [wrong] asks for another.
     */
    suspend fun startAutoSubtitles(id: String, sid: String, lang: String, track: Int?, wrong: Boolean): AutoSubtitles =
        post("/api/items/$id/subtitles/auto", buildJsonObject {
            put("sessionId", sid); put("language", lang)
            track?.let { put("track", it) }
            if (wrong) put("wrong", true)
        })
    suspend fun autoSubtitles(id: String, sid: String, lang: String): AutoSubtitles =
        get("/api/items/$id/subtitles/auto", mapOf("sid" to sid, "lang" to lang))

    /** Searches the subtitle sites the server has set up, in [lang] (e.g. "en,fr") or the viewer's languages. */
    suspend fun searchOnlineSubtitles(id: String, lang: String? = null): OnlineSubtitleSearch =
        json.decodeFromString(serializer<OnlineSubtitleSearch>(),
            send("GET", "/api/items/$id/subtitles/online", lang?.let { mapOf("lang" to it) } ?: emptyMap(), http = Http.slow))

    /** Downloads a search result to the server and returns it as a track of session [sid]. */
    /** A subtitle file the app draws itself, and whether the server is done lining it up with the file. */
    suspend fun subtitleText(path: String): Pair<String, Boolean> {
        val b = Request.Builder().url(absolute(path)).header("X-WrenTV-Client", CLIENT_NAME).header("X-WrenTV-Device", Client.deviceId)
        auth?.let { b.header("Authorization", "Bearer ${it.token()}") }
        return Http.client.newCall(b.build()).read { r ->
            val text = r.body?.string() ?: ""
            if (r.code >= 400) throw WrenTVException(r.message.ifEmpty { "HTTP ${r.code}" }, r.code)
            text to (r.header("X-Subtitle-Complete") != "false")
        }
    }

    suspend fun fetchOnlineSubtitle(id: String, sub: OnlineSubtitle, sid: String?): SubtitleTrack =
        json.decodeFromString(serializer<SubtitleTrack>(), send("POST", "/api/items/$id/subtitles/online", body = buildJsonObject {
            put("provider", sub.provider); put("id", sub.id); put("language", sub.language); put("name", sub.name)
            sid?.let { put("sessionId", it) }
        }, http = Http.slow))

    /** Null, or why the server owner stopped this stream. */
    suspend fun reportProgress(id: String, position: Double, duration: Double, paused: Boolean = false, health: PlaybackHealth = PlaybackHealth()): String? =
        (report(id, position, duration, paused, health) as? ReportOutcome.Stopped)?.why

    /** [reportProgress], also telling whether the server answered at all. */
    suspend fun report(id: String, position: Double, duration: Double, paused: Boolean = false, health: PlaybackHealth = PlaybackHealth()): ReportOutcome = try {
        send("POST", "/api/items/$id/progress", body = buildJsonObject {
            put("position", position); put("duration", duration); put("state", if (paused) "paused" else "playing")
            health.sessionId?.let { put("sessionId", it) }
            health.firstFrameMs?.let { put("firstFrameMs", it) }
            if (health.stalls > 0) { put("stalls", health.stalls); put("stallMs", health.stallMs) }
            health.error?.let { put("error", it.take(200)) }
        })
        ReportOutcome.Sent
    } catch (e: WrenTVException) {
        when {
            e.status == 410 -> ReportOutcome.Stopped(e.message.orEmpty())
            awayStatus(e.status) -> ReportOutcome.Away
            else -> ReportOutcome.Sent
        }
    } catch (e: kotlinx.coroutines.CancellationException) {
        throw e
    } catch (e: IOException) {
        ReportOutcome.Away
    } catch (e: Exception) {
        ReportOutcome.Sent
    }

    /**
     * Asks for a session's stream without reading it. The server brings back a
     * session saved before a restart here, which can take a while.
     */
    suspend fun streamState(path: String): StreamState = try {
        val req = Request.Builder().url(absolute(path)).header("Range", "bytes=0-0")
            .header("X-WrenTV-Client", CLIENT_NAME).header("X-WrenTV-Device", Client.deviceId).build()
        Http.slow.newCall(req).read {
            when (it.code) {
                404, 410 -> StreamState.Gone
                503 -> StreamState.Away
                else -> StreamState.There
            }
        }
    } catch (e: IOException) {
        StreamState.Away
    }

    /**
     * Waits up to 5 minutes for a server that stopped answering, then says
     * whether the session is still there. Null when it never came back.
     */
    suspend fun waitForStream(path: String): StreamState? = withTimeoutOrNull<StreamState>(300_000) {
        var state = StreamState.Away
        while (state == StreamState.Away) {
            delay(2_000)
            if (serverUp()) state = streamState(path)
        }
        state
    }

    private suspend fun serverUp(): Boolean = try {
        withTimeoutOrNull(8_000) { send("GET", "/api/server") } != null
    } catch (e: kotlinx.coroutines.CancellationException) {
        throw e
    } catch (e: Exception) {
        false
    }

    suspend fun setWatched(id: String, watched: Boolean) {
        send("POST", "/api/items/$id/watched", body = buildJsonObject { put("watched", watched) })
    }

    /** Takes a title off Continue Watching until it's played again. */
    suspend fun hideFromContinue(id: String) { send("DELETE", "/api/items/$id/continue") }

    suspend fun setWatchlist(id: String, on: Boolean) { send(if (on) "PUT" else "DELETE", "/api/items/$id/watchlist") }
    suspend fun watchlist(): List<Item> = get("/api/watchlist")

    /** Episodes airing from..to (YYYY-MM-DD; the server picks a week back to a month ahead when null). */
    /** [types] is "all", "tv" or "movies"; days are the device's own. */
    suspend fun calendar(from: String, to: String, types: String = "all"): CalendarResponse =
        get("/api/calendar", mapOf("from" to from, "to" to to, "types" to types, "movies" to "library",
            "tz" to (java.util.TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 1000).toString()))

    suspend fun liveChannels(): List<LiveChannel> = liveLineup().channels
    /** The channels with the viewer's favorites and recently watched. */
    suspend fun liveLineup(): LiveChannelsResponse = get("/api/livetv/channels")
    /** Every channel's programmes for [hours], from [from] (Unix seconds) or now. */
    suspend fun liveGuide(hours: Int, from: Long? = null): List<LiveGuideChannel> =
        get<LiveGuideResponse>("/api/livetv/guide", buildMap { put("hours", hours.toString()); from?.let { put("from", it.toString()) } }).channels
    suspend fun liveSearch(q: String): LiveSearchResult = get("/api/livetv/search", mapOf("q" to q))
    suspend fun setLiveFavorite(id: String, on: Boolean) { send(if (on) "PUT" else "DELETE", "/api/livetv/favorites/$id") }
    /** Live TV's home: games, the viewer's channels and shows, what's on by kind. */
    suspend fun liveOverview(): List<LiveShelf> = get<LiveOverview>("/api/livetv/overview").shelves
    suspend fun setLiveShow(title: String, on: Boolean) {
        send("POST", "/api/livetv/shows", body = buildJsonObject { put("title", title); put("on", on) })
    }

    suspend fun playChannel(id: String, caps: ClientCaps, preview: Boolean = false): LivePlayResponse =
        post("/api/livetv/channels/$id/play", enc(LivePlayRequest(caps, preview = preview)))

    suspend fun stopSession(sid: String) {
        runCatching { send("DELETE", "/api/sessions/$sid") }
    }

    // Streaming
    suspend fun discoverSearch(q: String): DiscoverSearch = get("/api/discover/search", mapOf("q" to q))

    /**
     * Adds the title with one quiet retry: a timeout or a server hiccup
     * usually clears, while a refusal (can't stream, unknown title) is
     * thrown as it is.
     */
    suspend fun addStreamTitle(tmdbId: Int, mediaType: String): Item {
        suspend fun add(): Item = post("/api/streaming/titles", buildJsonObject {
            put("tmdbId", tmdbId); put("mediaType", mediaType)
        })
        return try {
            add()
        } catch (e: WrenTVException) {
            if (e.status in 400..499) throw e
            add()
        } catch (e: java.io.IOException) {
            add()
        }
    }

    /** A link to save the item's file on this device; status "pending" while a streamed title is still being found. */
    suspend fun deviceDownload(id: String, fileId: String?): DeviceDownload =
        post("/api/items/$id/download", buildJsonObject { put("fileId", fileId ?: "") })

    // Admin
    suspend fun serverDownload(id: String): Int {
        val r: Map<String, Int> = post("/api/items/$id/server-download")
        return r["queued"] ?: 0
    }

    suspend fun forgetStreams(id: String) { send("DELETE", "/api/items/$id/streams") }

    suspend fun users(): List<ServerUser> = get("/api/users")

    suspend fun setUserLimits(id: String, l: UserLimitsPatch) {
        send("PATCH", "/api/users/$id", body = buildJsonObject { put("limits", enc(l)) })
    }

    suspend fun settings(): ServerSettings = get("/api/admin/settings")

    /** Past plays, newest first. */
    suspend fun history(days: Int, user: String, kind: String, method: String, search: String, limit: Int): HistoryPage =
        get("/api/admin/history", mapOf("days" to "$days", "user" to user, "kind" to kind, "method" to method, "q" to search, "limit" to "$limit").filterValues { it.isNotEmpty() })
    /** Presses of play that ended a certain way ("failed"), and why. */
    suspend fun attempts(days: Int, outcome: String, search: String, limit: Int): AttemptPage =
        get("/api/admin/attempts", mapOf("days" to "$days", "outcome" to outcome, "q" to search, "limit" to "$limit").filterValues { it.isNotEmpty() })
    suspend fun viewers(): List<Viewer> = get("/api/admin/viewers")
    suspend fun viewer(id: String): ViewerDetail = get("/api/admin/viewers/$id")
    suspend fun devices(user: String): List<ViewerDevice> = get("/api/admin/viewers/$user/devices")
    suspend fun rules(user: String): ViewerRulesResponse = get("/api/admin/viewers/$user/rules")
    suspend fun setRules(user: String, r: ViewerRules) { send("PUT", "/api/admin/viewers/$user/rules", body = enc(r)) }
    /** Signs someone out of every device, and stops what they're playing. */
    suspend fun signOutUser(id: String) { send("POST", "/api/users/$id/signout") }
    suspend fun deleteUser(id: String) { send("DELETE", "/api/users/$id") }
    /** Libraries for an account that lives on this server only. */
    suspend fun setLibraries(user: String, ids: List<String>) { send("PATCH", "/api/users/$user", body = buildJsonObject { put("libraryIds", enc(ids)) }) }

    /** Server-sent events: library changes and scans. Completes when the connection drops. */
    fun events(): Flow<ServerEvent> = flow {
        val b = Request.Builder().url(url("/api/events")).header("Accept", "text/event-stream")
        auth?.let { b.header("Authorization", "Bearer ${it.token()}") }
        val call = Http.streaming.newCall(b.build())
        // Reads block, so cancelling the collector cancels the call.
        val handle = currentCoroutineContext().job.invokeOnCompletion { call.cancel() }
        try {
            call.execute().use { r ->
                if (!r.isSuccessful) throw WrenTVException("events: HTTP ${r.code}", r.code)
                val source = r.body!!.source()
                while (true) {
                    val line = source.readUtf8Line() ?: break
                    if (!line.startsWith("data:")) continue
                    runCatching { json.decodeFromString<ServerEvent>(line.removePrefix("data:").trim()) }.getOrNull()?.let { emit(it) }
                }
            }
        } finally {
            handle.dispose()
        }
    }.flowOn(Dispatchers.IO)

    companion object {
        /** Told, on any thread, when a request came from a profile that was deleted. */
        @Volatile var onProfileGone: (() -> Unit)? = null

        /** Sent with every request so the server's dashboard can say what's playing where. */
        val CLIENT_NAME: String get() = Client.name

        fun parseBase(s: String): HttpUrl = s.toHttpUrl()
    }
}

/** The optional part of a progress report; older servers ignore it. [error] is set only when playback failed. */
data class PlaybackHealth(
    val sessionId: String? = null,
    val firstFrameMs: Long? = null,
    val stalls: Int = 0,
    val stallMs: Long = 0,
    val error: String? = null,
)

/** Which app this is: the TV app and the phone app share this code. */
object Client {
    var name = "Wren TV for Android TV"
    /** A TV is everyone's: it asks who's watching each time. */
    var isTv = true
    /** The account service's name for the platform, on sign-in codes. */
    var platform = "androidtv"
    var fallbackDevice = "Android TV"
    /** A random id for this install (not tied to the hardware), so the server can remember what it couldn't play. */
    var deviceId = ""
}

fun deviceName(): String {
    val model = android.os.Build.MODEL ?: Client.fallbackDevice
    return if (model.contains("SHIELD", ignoreCase = true)) "NVIDIA SHIELD" else model
}
