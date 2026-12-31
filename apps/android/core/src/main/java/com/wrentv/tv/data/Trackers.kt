package com.wrentv.tv.data

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** The credit Trakt's API policy asks for in an app's About or Settings. */
const val TRAKT_CREDIT = "Wren TV uses Trakt but is not endorsed or certified by Trakt."

/** A watch tracker accounts can be linked to. The server says which it has. */
data class Tracker(val id: String, val label: String) {
    companion object {
        /** What servers from before the list have. */
        val first = listOf(Tracker("simkl", "Simkl"), Tracker("trakt", "Trakt"))
    }
}

/** The caller's link to a tracker, from /api/me/trackers or /api/me/<tracker>. */
@Serializable
data class TrackerStatus(
    val id: String? = null,
    val label: String? = null,
    val available: Boolean = false,
    val linked: Boolean = false,
    val account: TrackerAccount? = null,
    val pending: TrackerPending? = null,
    val importing: Boolean = false,
) {
    /** Worth checking again soon: waiting on approval or an import. */
    val busy: Boolean get() = waiting || bringing
    /** A code is up, for the viewer to approve. */
    val waiting: Boolean get() = pending != null && pending.error.isNullOrEmpty()
    /** Its history is being imported. */
    val bringing: Boolean get() = importing || account?.importStatus == "running"

    /** What a page says under a tracker's rows. */
    fun note(name: String): String {
        val a = account
        return when {
            linked && a != null -> when {
                bringing -> "Importing your history…"
                a.importStatus == "done" -> "Last import: ${counted(a.importMovies, "movie")} and ${counted(a.importEpisodes, "episode")} marked watched."
                a.importStatus.isNotEmpty() -> "Import failed: ${a.importStatus}"
                else -> "What you watch here is marked watched on $name."
            }
            !pending?.error.isNullOrEmpty() -> pending?.error.orEmpty()
            waiting -> "Waiting for you to approve it on $name…"
            else -> "Link your $name account to import what you’ve already watched, and keep $name and your watchlist up to date from here."
        }
    }
}

@Serializable
data class TrackerAccount(
    val username: String = "",
    val scrobble: Boolean = false,
    /** The watchlists follow each other; null on servers that can't. */
    val watchlist: Boolean? = null,
    val importStatus: String = "",
    val importAt: Long = 0,
    val importMovies: Int = 0,
    val importEpisodes: Int = 0,
)

@Serializable
data class TrackerPending(val userCode: String = "", val url: String = "", val urlComplete: String? = null, val error: String? = null)

/** What the watchlist switch does, in every app's words. */
fun watchlistSyncNote(name: String) = "Titles you add or remove here change on $name too, and the other way around"

/** The caller's tracker links. */
class TrackerLinks {
    private var all by mutableStateOf<List<Pair<Tracker, TrackerStatus>>>(emptyList())
    /** Those the server has set up, or the viewer still has linked. */
    val shown: List<Pair<Tracker, TrackerStatus>> get() = all.filter { it.second.available || it.second.linked }
    /** Changing it loads again. */
    var tick by mutableIntStateOf(0); private set

    fun reload() { tick++ }

    /** Loads them, then keeps checking while one waits on approval or an import. */
    suspend fun watch(api: WrenTVApi?) {
        if (api == null) return
        while (true) {
            try { all = api.trackers() } catch (e: CancellationException) { throw e } catch (_: Exception) {}
            if (all.none { it.second.busy }) return
            delay(3000)
        }
    }
}

@Serializable private data class AllTrackers(val trackers: List<TrackerStatus> = emptyList())

suspend fun WrenTVApi.trackers(): List<Pair<Tracker, TrackerStatus>> = try {
    json.decodeFromString<AllTrackers>(send("GET", "/api/me/trackers")).trackers.mapNotNull { s -> s.id?.let { Tracker(it, s.label ?: it) to s } }
} catch (e: WrenTVException) {
    if (e.status != 404) throw e
    Tracker.first.mapNotNull { t -> try { t to tracker(t) } catch (_: WrenTVException) { null } }
}

// Link with a code; then what's watched here is sent there, its history
// imported, and the watchlists follow each other.
suspend fun WrenTVApi.tracker(t: Tracker): TrackerStatus = json.decodeFromString(send("GET", "/api/me/${t.id}"))
suspend fun WrenTVApi.trackerLink(t: Tracker): TrackerPending = json.decodeFromString(send("POST", "/api/me/${t.id}/link"))
suspend fun WrenTVApi.trackerCancelLink(t: Tracker) { send("DELETE", "/api/me/${t.id}/link") }
suspend fun WrenTVApi.trackerUnlink(t: Tracker) { send("DELETE", "/api/me/${t.id}") }
suspend fun WrenTVApi.trackerImport(t: Tracker) { send("POST", "/api/me/${t.id}/import") }
suspend fun WrenTVApi.trackerScrobble(t: Tracker, on: Boolean) = change(t, buildJsonObject { put("scrobble", on) })
suspend fun WrenTVApi.trackerWatchlist(t: Tracker, on: Boolean) = change(t, buildJsonObject { put("watchlist", on) })
private suspend fun WrenTVApi.change(t: Tracker, body: JsonObject) { send("PATCH", "/api/me/${t.id}", body = body) }
