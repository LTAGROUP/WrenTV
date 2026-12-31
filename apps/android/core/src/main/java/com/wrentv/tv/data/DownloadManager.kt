package com.wrentv.tv.data

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import okhttp3.Request
import java.io.File
import java.io.FileOutputStream

/** A movie or episode saved on this TV for offline viewing. */
@Serializable
data class OfflineItem(
    val id: String, // the server's item id
    val server: String = "",
    val kind: String = "movie",
    val title: String = "",
    val showId: String? = null,
    val showTitle: String? = null,
    val seasonNumber: Int = 0,
    val episodeNumber: Int = 0,
    val year: Int? = null,
    val overview: String? = null,
    val runtimeMin: Int? = null,
    val posterPath: String? = null,
    val fileId: String? = null,
    val label: String? = null,
    val fileName: String? = null,
    val size: Long = 0,
    val received: Long = 0,
    val status: Status = Status.WAITING,
    val message: String? = null,
    /** The video's name in the downloads folder once complete. */
    val file: String? = null,
    /** The poster's name in the downloads folder. */
    val poster: String? = null,
    val position: Double = 0.0,
    val duration: Double = 0.0,
    val addedAt: Long = System.currentTimeMillis(),
    /** The profiles that downloaded it, and where each is in it. Null from before there were profiles. */
    val owners: List<String>? = null,
    val places: Map<String, Double>? = null,
) {
    @Serializable
    enum class Status { WAITING, PREPARING, DOWNLOADING, PAUSED, DONE, FAILED }

    val isEpisode: Boolean get() = kind == "episode"
    val displayTitle: String get() = if (isEpisode) showTitle ?: title else title
    val subtitle: String? get() = if (isEpisode) "S$seasonNumber · E$episodeNumber — $title" else null
    val fraction: Float get() = if (size > 0) (received.toFloat() / size).coerceAtMost(1f) else 0f
    val active: Boolean get() = status == Status.PREPARING || status == Status.DOWNLOADING
}

/**
 * Saves the original file of a movie or episode on this TV through a
 * short-lived link from the server, resuming interrupted transfers with HTTP
 * ranges, and keeps an index so downloads play without a connection.
 */
class DownloadManager(context: Context, private val scope: CoroutineScope) {
    private var all by mutableStateOf<List<OfflineItem>>(emptyList())
    private val store = context.getSharedPreferences("wrentv", Context.MODE_PRIVATE)
    /** Whose downloads are on show; null shows everyone's. */
    var viewer by mutableStateOf(store.getString(VIEWER_KEY, null)?.let { runCatching { json.decodeFromString<DownloadViewer>(it) }.getOrNull() })
        private set

    /** Something is being saved, for this viewer or another. */
    val anyActive: Boolean get() = all.any { it.active }

    /** The viewer's downloads, each at the place they left it. */
    val items: List<OfflineItem> get() = viewer?.let { v -> all.mapNotNull { it.seenBy(v) } } ?: all

    private var api: WrenTVApi? = null
    private var maxConcurrent = 2
    private val jobs = mutableMapOf<String, Job>()
    private var lastSave = 0L

    val folder: File = (context.getExternalFilesDir("Downloads") ?: File(context.filesDir, "Downloads")).apply { mkdirs() }
    private val index = File(folder, "downloads.json")

    init {
        runCatching { json.decodeFromString<List<OfflineItem>>(index.readText()) }.getOrNull()?.let { saved ->
            // Transfers don't survive the app closing; they resume once signed in.
            all = saved.map { if (it.active) it.copy(status = OfflineItem.Status.WAITING, message = null) else it }
        }
    }

    fun connect(api: WrenTVApi, limits: UserLimitsInfo?) {
        this.api = api
        val m = limits?.maxDownloads ?: 2
        maxConcurrent = if (m > 0) minOf(m, 4) else 3
        pump()
    }

    /** Shows one profile's downloads. */
    fun showFor(id: String, main: String, others: List<String>) = look(DownloadViewer(id, main, others.toSet() - id))

    /**
     * Nobody is signed in, so everything that plays offline is listed. Not
     * where someone has a PIN or a kids' profile, which signing out would
     * otherwise be a way around: those wait for someone to sign in.
     */
    fun signedOut(hide: Boolean) = look(if (hide) DownloadViewer("", "-", emptySet()) else null)

    private fun look(v: DownloadViewer?) {
        if (v == viewer) return
        viewer = v
        store.edit().apply { if (v == null) remove(VIEWER_KEY) else putString(VIEWER_KEY, json.encodeToString(DownloadViewer.serializer(), v)) }.apply()
    }

    fun disconnect() {
        api = null
        jobs.values.forEach { it.cancel() }
        jobs.clear()
        all = all.map { if (it.active) it.copy(status = OfflineItem.Status.WAITING) else it }
    }

    fun item(id: String): OfflineItem? = items.firstOrNull { it.id == id }
    private fun stored(id: String): OfflineItem? = all.firstOrNull { it.id == id }

    fun localFile(x: OfflineItem): File? {
        if (x.status != OfflineItem.Status.DONE) return null
        return x.file?.let { File(folder, it) }?.takeIf { it.exists() }
    }

    fun posterFile(x: OfflineItem): File? = x.poster?.let { File(folder, it) }?.takeIf { it.exists() }

    val usedBytes: Long get() = items.filter { it.status == OfflineItem.Status.DONE }.sumOf { it.size }

    /** Queues a movie or episode. `show` names the show for episodes. */
    fun add(it: Item, show: Item?, fileId: String? = null, server: String) {
        if (!it.isPlayable) return
        stored(it.id)?.let { x ->
            viewer?.let { v ->
                if (!v.has(x.owners)) {
                    update(it.id) { o -> o.claimedBy(v) }
                    save()
                }
            }
            if (x.status == OfflineItem.Status.FAILED || x.status == OfflineItem.Status.PAUSED) resume(it.id)
            return
        }
        all = all + OfflineItem(
            id = it.id, server = server, kind = it.kind, title = it.title, showId = it.showId ?: show?.id,
            showTitle = show?.title ?: it.showTitle, seasonNumber = it.seasonNumber, episodeNumber = it.episodeNumber,
            year = it.year ?: show?.year, overview = it.overview, runtimeMin = it.runtimeMin,
            posterPath = if (it.kind == "episode") it.stillPath ?: show?.posterPath else it.posterPath, fileId = fileId,
            owners = viewer?.let { v -> listOf(v.id) },
        )
        save()
        pump()
    }

    fun pause(id: String) {
        jobs.remove(id)?.cancel()
        update(id) { it.copy(status = OfflineItem.Status.PAUSED, message = null) }
        save()
        pump()
    }

    fun resume(id: String) {
        update(id) { it.copy(status = OfflineItem.Status.WAITING, message = null) }
        pump()
    }

    fun remove(id: String) {
        val v = viewer
        if (v != null && stored(id)?.owners.orEmpty().any { it in v.others }) {
            // Someone else's too: it only leaves this list.
            update(id) { it.copy(owners = it.owners?.minus(v.id), places = it.places?.minus(v.id)) }
            save()
            return
        }
        jobs.remove(id)?.cancel()
        stored(id)?.let { x -> listOfNotNull(x.file, x.poster, partName(x)).forEach { File(folder, it).delete() } }
        all = all.filterNot { it.id == id }
        save()
        pump()
    }

    /** [who] was watching, as the player may finish after someone else came in. */
    fun savePosition(id: String, position: Double, duration: Double, who: DownloadViewer? = viewer) {
        update(id) {
            val x = if (who != null && it.owners == null && who.isMain) it.claimedBy(who) else it
            val d = if (duration > 0) duration else x.duration
            if (who == null) x.copy(position = position, duration = d) else x.copy(places = x.places.orEmpty() + (who.id to position), duration = d)
        }
        save()
    }

    /** Starts waiting downloads up to the per-user limit. */
    private fun pump() {
        if (api == null) return
        var running = all.count { it.active }
        for (x in all.filter { it.status == OfflineItem.Status.WAITING }) {
            if (running >= maxConcurrent) break
            running++
            start(x.id)
        }
    }

    private fun partName(x: OfflineItem) = "${x.id}.part"

    private fun start(id: String) {
        val api = api ?: return
        val x = stored(id) ?: return
        update(id) { it.copy(status = OfflineItem.Status.PREPARING, message = null) }
        jobs[id] = scope.launch {
            try {
                var link: DeviceDownload
                var tries = 0
                while (true) {
                    link = api.deviceDownload(id, x.fileId)
                    if (link.status != "pending") break
                    if (++tries > 40) throw WrenTVException("No stream found yet. Try again later.")
                    update(id) { it.copy(message = link.message ?: "Finding a stream…") }
                    delay(3000)
                }
                val path = link.url ?: throw WrenTVException("The server didn't return a link.")
                update(id) {
                    it.copy(
                        fileName = link.fileName, fileId = link.fileId ?: it.fileId, label = link.label,
                        size = link.size?.takeIf { s -> s > 0 } ?: it.size, status = OfflineItem.Status.DOWNLOADING, message = null,
                    )
                }
                save()
                launch { fetchPoster(id, api) }
                transfer(id, api.absolute(path))
                jobs.remove(id)
                save()
                pump()
            } catch (e: CancellationException) {
                throw e
            } catch (e: WrenTVException) {
                if (e.status == 429) {
                    // Over this user's download limit; wait for another to finish.
                    update(id) { it.copy(status = OfflineItem.Status.PAUSED, message = e.message) }
                    jobs.remove(id)
                    save()
                    delay(30_000)
                    if (stored(id)?.status == OfflineItem.Status.PAUSED) resume(id)
                } else fail(id, e.message ?: "Failed")
            } catch (e: Exception) {
                fail(id, e.message ?: "Failed")
            }
        }
    }

    /** Downloads into a .part file, continuing from what's there. */
    private suspend fun transfer(id: String, url: String) = withContext(Dispatchers.IO) {
        val x = stored(id) ?: return@withContext
        val part = File(folder, partName(x))
        val have = if (part.exists()) part.length() else 0L
        val req = Request.Builder().url(url).apply { if (have > 0) header("Range", "bytes=$have-") }.build()
        Http.streaming.newCall(req).await().use { r ->
            if (r.code >= 400) {
                val msg = runCatching { json.decodeFromString<Map<String, String>>(r.body!!.string())["error"] }.getOrNull()
                throw WrenTVException(msg ?: "HTTP ${r.code}", r.code)
            }
            val append = r.code == 206
            val start = if (append) have else 0L
            val total = r.body!!.contentLength().let { if (it > 0) it + start else 0L }
            if (total > 0) withContext(Dispatchers.Main) { update(id) { it.copy(size = total) } }
            val buf = ByteArray(256 * 1024)
            var received = start
            var lastUi = 0L
            r.body!!.byteStream().use { input ->
                FileOutputStream(part, append).use { out ->
                    while (true) {
                        ensureActive()
                        val n = input.read(buf)
                        if (n < 0) break
                        out.write(buf, 0, n)
                        received += n
                        val now = System.currentTimeMillis()
                        if (now - lastUi > 500) {
                            lastUi = now
                            val got = received
                            withContext(Dispatchers.Main) {
                                update(id) { it.copy(received = got) }
                                if (now - lastSave > 5000) save()
                            }
                        }
                    }
                }
            }
            val ext = x.fileName?.substringAfterLast('.', "")?.takeIf { it.isNotEmpty() && it.length <= 4 } ?: "mkv"
            val name = "$id.$ext"
            val dest = File(folder, name)
            dest.delete()
            if (!part.renameTo(dest)) throw WrenTVException("Couldn't save the file")
            withContext(Dispatchers.Main) {
                update(id) { it.copy(file = name, status = OfflineItem.Status.DONE, message = null, size = dest.length(), received = dest.length()) }
            }
        }
    }

    private suspend fun fetchPoster(id: String, api: WrenTVApi) {
        val x = stored(id) ?: return
        if (x.poster != null) return
        val url = api.imageUrl(x.posterPath, if (x.isEpisode) "w300" else "w342") ?: return
        val name = "$id.jpg"
        val ok = withContext(Dispatchers.IO) {
            runCatching {
                Http.client.newCall(Request.Builder().url(url).build()).await().use { r ->
                    if (!r.isSuccessful) return@use false
                    File(folder, name).writeBytes(r.body!!.bytes())
                    true
                }
            }.getOrDefault(false)
        }
        if (ok) {
            update(id) { it.copy(poster = name) }
            save()
        }
    }

    private fun fail(id: String, message: String) {
        jobs.remove(id)
        update(id) { it.copy(status = OfflineItem.Status.FAILED, message = message) }
        save()
        pump()
    }

    private fun update(id: String, f: (OfflineItem) -> OfflineItem) {
        all = all.map { if (it.id == id) f(it) else it }
    }

    private fun save() {
        lastSave = System.currentTimeMillis()
        val text = json.encodeToString(kotlinx.serialization.builtins.ListSerializer(OfflineItem.serializer()), all)
        scope.launch(Dispatchers.IO) { runCatching { index.writeText(text) } }
    }

    private companion object {
        const val VIEWER_KEY = "downloadsViewer"
    }
}

/** Whose downloads are on show. */
@Serializable
data class DownloadViewer(
    val id: String,
    /** The account's main profile. */
    val main: String,
    val others: Set<String>,
) {
    val isMain: Boolean get() = id == main

    /**
     * The file is kept once, however many people downloaded it. The main
     * profile also gets what nobody here downloaded: from before profiles, or
     * a deleted one's.
     */
    fun has(owners: List<String>?): Boolean = id in owners.orEmpty() || (isMain && owners.orEmpty().none { it in others })
}

/** As one viewer left it. */
private fun OfflineItem.seenBy(v: DownloadViewer): OfflineItem? = when {
    !v.has(owners) -> null
    owners == null -> this
    else -> copy(position = places?.get(v.id) ?: 0.0)
}

/** Notes that someone wants it. What was watched before profiles is the main profile's. */
private fun OfflineItem.claimedBy(v: DownloadViewer): OfflineItem =
    copy(owners = (owners ?: listOf(v.main)).filter { it != v.id } + v.id, places = if (owners == null) mapOf(v.main to position) else places)
