@file:OptIn(UnstableApi::class)

package com.wrentv.tv.player

import android.content.Context
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.media3.common.C
import androidx.media3.common.Format
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.util.UnstableApi
import androidx.media3.common.util.Util
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.DecoderReuseEvaluation
import androidx.media3.exoplayer.analytics.AnalyticsListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.util.EventLogger
import com.wrentv.tv.data.Chapter
import com.wrentv.tv.data.DownloadManager
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.Markers
import com.wrentv.tv.data.MediaVersion
import com.wrentv.tv.data.OnlineSubtitle
import com.wrentv.tv.data.PlaybackHealth
import com.wrentv.tv.data.PlayRequest
import com.wrentv.tv.data.PlayResponse
import com.wrentv.tv.data.SeekThumbs
import com.wrentv.tv.data.SubtitleTrack
import com.wrentv.tv.data.TimeRange
import com.wrentv.tv.data.WrenTVApi
import com.wrentv.tv.data.awayStatus
import com.wrentv.tv.data.StreamState
import com.wrentv.tv.data.ReportOutcome
import com.wrentv.tv.data.WrenTVException
import com.wrentv.tv.data.languageName
import kotlin.math.roundToInt
import com.wrentv.tv.ui.PlayTarget
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.util.Locale

/** A track the viewer can pick in the audio or subtitle panel. */
data class TrackOption(val key: String, val label: String)

/** Seconds before an unmarked episode ends that the next-episode popup appears. */
private const val UP_NEXT_LEAD = 30.0

/**
 * Plays one title: asks the server how (direct file or HLS), drives
 * ExoPlayer, reports progress, offers intro and credit skips and moves on to
 * the next episode. Downloads play from the file on this TV.
 */
class PlayerController(
    private val context: Context,
    private val api: WrenTVApi?,
    private val downloads: DownloadManager,
    target: PlayTarget,
    /** Outlives the screen, so the last progress report and session stop get sent. */
    private val appScope: CoroutineScope,
) {
    sealed interface Phase {
        data object Loading : Phase
        data class Pending(val message: String) : Phase
        data class Failed(val message: String) : Phase
        data object Playing : Phase
        data object Ended : Phase
    }

    enum class Skip { Recap, Intro, Credits }

    var itemId by mutableStateOf(target.itemId); private set
    var title by mutableStateOf(target.title); private set
    var subtitle by mutableStateOf(target.subtitle); private set
    var phase by mutableStateOf<Phase>(Phase.Loading); private set
    var methodLabel by mutableStateOf(""); private set
    var position by mutableDoubleStateOf(0.0); private set
    var duration by mutableDoubleStateOf(0.0); private set
    var paused by mutableStateOf(false); private set
    var buffering by mutableStateOf(false); private set
    /** The playing video's frame rate, once known; the screen matches the TV's refresh rate to it. */
    var frameRate by mutableFloatStateOf(0f); private set

    var audioOptions by mutableStateOf<List<TrackOption>>(emptyList()); private set
    var audioKey by mutableStateOf<String?>(null); private set
    var subtitleOptions by mutableStateOf<List<TrackOption>>(emptyList()); private set
    var subtitleKey by mutableStateOf<String?>(null); private set
    /** A text subtitle from the server is on, drawn by the app: [sideCue] is its line showing now. */
    var sideShowing by mutableStateOf(false); private set
    var sideCue by mutableStateOf<String?>(null); private set
    /** The server can search subtitle sites for this title. */
    var onlineSubtitles by mutableStateOf(false); private set
    /** The playing episode, once looked up, for the episode picker. */
    var episode by mutableStateOf<Item?>(null); private set
    var versions by mutableStateOf<List<MediaVersion>>(emptyList()); private set
    var fileId by mutableStateOf(target.fileId); private set
    var chapters by mutableStateOf<List<Chapter>>(emptyList()); private set
    private var thumbs: SeekThumbs? = null
    /** Where the seek bar is headed while left/right are pressed; the jump happens once they let go. */
    var scrub by mutableStateOf<Double?>(null); private set
    var skip by mutableStateOf<Skip?>(null); private set
    var upNext by mutableStateOf<Item?>(null); private set
    /** Set when playback is over and the screen should close. */
    var closeRequested by mutableStateOf(false); private set

    val player: ExoPlayer = ExoPlayer.Builder(context, DefaultRenderersFactory(context).setEnableDecoderFallback(true))
        .setSeekBackIncrementMs(10_000)
        .setSeekForwardIncrementMs(10_000)
        .setHandleAudioBecomingNoisy(true)
        .setLoadControl(loadControl())
        .build()

    /**
     * The read-ahead buffer lives in the app's memory. ExoPlayer's default allows
     * ~140 MB for video, which a 4K remux fills within minutes and runs a TV out
     * of memory, so cap it at a quarter of what the app may use (a converted
     * stream goes over by up to one segment, 90 MB at worst). Up to two minutes
     * are kept within that, and after running dry playback waits for 8 seconds
     * of video (or a full buffer) rather than 2, so a slow stretch is one pause
     * and not a string of them.
     */
    private fun loadControl(): DefaultLoadControl {
        val cap = (Runtime.getRuntime().maxMemory() / 4).coerceIn(16L shl 20, 160L shl 20).toInt()
        return DefaultLoadControl.Builder()
            .setBufferDurationsMs(120_000, 120_000, 2_500, 8_000)
            .setTargetBufferBytes(cap)
            .setPrioritizeTimeOverSizeThresholds(false)
            .build()
    }

    private val scope = CoroutineScope(appScope.coroutineContext + Job())
    private var fromStart = target.fromStart
    private var localFile: String? = target.localFile
    private val localPosition = target.localPosition
    private var audioIndex: Int? = null
    private var response: PlayResponse? = null
    private var sessionId: String? = null
    private var markers = Markers()
    /** The episode after this one, offered during the credits. */
    var nextEpisode by mutableStateOf<Item?>(null); private set
    private var dismissed = mutableSetOf<Skip>()
    private var loadJob: Job? = null
    private var versionsJob: Job? = null
    private var subtitlePending = false
    private var sideJob: Job? = null
    private var sideUrl: String? = null
    private var stopped = false
    /** Audio codecs the server sent that didn't play here; they're converted to AAC instead. */
    private val failedAudio = mutableSetOf<String>()
    private var startedAt = 0.0
    private val recovery = RecoveryLimit()
    /** A broken stream is being started again; further errors are the same break. */
    private var recovering = false
    /** Looking into a failure, or waiting for the server to come back. */
    private var recoveryJob: Job? = null
    private var timing = PlaybackTiming(now())
    /** The next play is a retry, and the version that broke partway, if one did. */
    private var freshLink = false
    private var failedFile: String? = null
    /** When the audio output last ran dry (0 when it hasn't since the last resync), and when it was resynced. */
    private var underrunAt = 0L
    private var resyncedAt = 0L
    /** Where the clock last moved to and when, what's been tried since it froze, and when (see [unfreeze]). */
    private var clockSpot = 0L
    private var clockAt = 0L
    private var unfreezes = 0
    private var unfrozeAt = 0L
    /** The audio goes out undecoded (Dolby, DTS) for the receiver to decode. */
    private var passthrough = false

    val isOffline: Boolean get() = localFile != null

    private fun now() = android.os.SystemClock.elapsedRealtime()
    /** Where playback is, or where it was started if it never showed a picture. */
    private val spot: Double get() = if (timing.firstFrameMs == null) startedAt else position
    private fun health(error: String? = null) =
        PlaybackHealth(sessionId, timing.firstFrameMs, timing.stalls, timing.stallMs, error)
    val currentChapter: Chapter? get() = chapters.lastOrNull { it.start <= position + 0.01 }

    init {
        // Debug builds: dropped frames, audio underruns, buffering and loads in logcat (tag EventLogger).
        if (context.applicationInfo.flags and android.content.pm.ApplicationInfo.FLAG_DEBUGGABLE != 0) player.addAnalyticsListener(EventLogger())
        // Every build: audio timing trouble, which shows as lip sync drifting after a seek.
        player.addAnalyticsListener(object : AnalyticsListener {
            override fun onAudioSinkError(t: AnalyticsListener.EventTime, e: Exception) {
                android.util.Log.w("WrenAudio", "sink at ${t.currentPlaybackPositionMs} ms: $e")
            }
            override fun onAudioUnderrun(t: AnalyticsListener.EventTime, size: Int, ms: Long, since: Long) {
                android.util.Log.w("WrenAudio", "underrun at ${t.currentPlaybackPositionMs} ms")
                underrunAt = android.os.SystemClock.elapsedRealtime()
            }
            override fun onAudioInputFormatChanged(t: AnalyticsListener.EventTime, f: Format, r: DecoderReuseEvaluation?) {
                android.util.Log.i("WrenAudio", "format ${f.sampleMimeType} ${f.channelCount}ch")
            }
            override fun onAudioTrackInitialized(t: AnalyticsListener.EventTime, config: AudioSink.AudioTrackConfig) {
                passthrough = !Util.isEncodingLinearPcm(config.encoding)
            }
            override fun onPositionDiscontinuity(t: AnalyticsListener.EventTime, old: Player.PositionInfo, new: Player.PositionInfo, reason: Int) {
                android.util.Log.i("WrenAudio", "jump ${old.positionMs} -> ${new.positionMs} ms (reason $reason)")
            }
        })
        player.addListener(object : Player.Listener {
            override fun onPlaybackStateChanged(state: Int) {
                buffering = state == Player.STATE_BUFFERING
                if (state == Player.STATE_BUFFERING && player.playWhenReady) timing.waiting(now())
                if (state == Player.STATE_READY) {
                    if (player.playWhenReady) timing.playing(now()) else timing.endStall(now())
                }
                if (state == Player.STATE_ENDED) {
                    // A stream that breaks partway can end early instead of failing.
                    if (!isOffline && duration > 0 && position < duration - 120) failed("The stream ended early.") else finished()
                }
            }

            override fun onRenderedFirstFrame() = timing.playing(now())

            override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
                if (!playWhenReady) timing.endStall(now())
            }

            override fun onPositionDiscontinuity(old: Player.PositionInfo, new: Player.PositionInfo, reason: Int) {
                if (reason == Player.DISCONTINUITY_REASON_SEEK) timing.sought(now())
            }

            override fun onIsPlayingChanged(isPlaying: Boolean) {
                paused = !player.playWhenReady
            }

            override fun onPlayerError(error: PlaybackException) {
                // The TV took the format but its audio output didn't (passthrough that isn't really there).
                val audioOutput = error.errorCode == PlaybackException.ERROR_CODE_AUDIO_TRACK_INIT_FAILED ||
                    error.errorCode == PlaybackException.ERROR_CODE_AUDIO_TRACK_WRITE_FAILED
                if (audioOutput && fallBackFromAudio()) return
                failed(error.message ?: "Playback failed")
            }

            override fun onTracksChanged(tracks: Tracks) {
                groups(C.TRACK_TYPE_VIDEO).firstOrNull { it.isSelected }?.let { g ->
                    val f = (0 until g.length).firstOrNull { g.isTrackSelected(it) }?.let { g.getTrackFormat(it).frameRate } ?: -1f
                    if (f > 0) frameRate = DisplayMode.normalize(f)
                }
                if (isOffline) {
                    audioOptions = groups(C.TRACK_TYPE_AUDIO).mapIndexed { i, g -> TrackOption("t$i", formatLabel(g, "Track ${i + 1}")) }
                    subtitleOptions = groups(C.TRACK_TYPE_TEXT).mapIndexed { i, g -> TrackOption("t$i", formatLabel(g, "Subtitles ${i + 1}")) }
                    audioKey = groups(C.TRACK_TYPE_AUDIO).indexOfFirst { it.isSelected }.takeIf { it >= 0 }?.let { "t$it" }
                }
                checkAudio(tracks)
                if (subtitlePending && groups(C.TRACK_TYPE_TEXT).isNotEmpty()) {
                    subtitlePending = false
                    applySubtitle()
                }
            }
        })
        scope.launch {
            // The clock: position for the bar, skips and progress reports.
            while (isActive) {
                if (phase == Phase.Playing) {
                    position = player.currentPosition / 1000.0
                    val d = player.duration
                    if (d != C.TIME_UNSET && d > 0) duration = d / 1000.0
                    updateSkip()
                    resyncAudio()
                    unfreeze()
                }
                delay(250)
            }
        }
        scope.launch {
            while (isActive) {
                delay(10_000)
                if (phase == Phase.Playing && position > 5) report(position)
            }
        }
    }

    fun start(at: Double? = null) {
        loadJob?.cancel()
        loadJob = scope.launch { run(at) }
    }

    private suspend fun run(startAt: Double?) {
        phase = Phase.Loading
        timing = PlaybackTiming(now())
        startedAt = startAt ?: 0.0
        localFile?.let { path ->
            methodLabel = "Downloaded"
            subtitleKey = null
            subtitlePending = false
            play(MediaItem.fromUri(Uri.fromFile(File(path))), startAt ?: if (fromStart) 0.0 else localPosition ?: 0.0)
            return
        }
        val api = api ?: run { phase = Phase.Failed("Not connected to the server."); return }
        var resp: PlayResponse
        // Only the first ask says it's a retry.
        val restarting = freshLink
        var retry = freshLink
        var failed = failedFile
        freshLink = false
        failedFile = null
        var busy = 0
        var away = 0
        while (true) {
            if (stopped) return
            resp = try {
                api.play(itemId, PlayRequest(fileId = fileId, audioIndex = audioIndex, caps = DeviceCaps.current(context, failedAudio),
                    retry = retry, failedFileId = failed)).also { retry = false; failed = null }
            } catch (e: Exception) {
                if (e is kotlinx.coroutines.CancellationException) throw e
                val status = (e as? WrenTVException)?.status
                // The server is full: say so and ask a few more times.
                if ((status == 429 || status == 503) && busy < 5) {
                    busy++
                    phase = Phase.Pending(e.message ?: "The server is busy…")
                    delay(4000)
                    continue
                }
                // Starting a broken stream again while the server restarts.
                if (restarting && away < 6 && serverAway(e)) {
                    away++
                    phase = Phase.Pending("Reconnecting to the server…")
                    delay(5000)
                    continue
                }
                phase = Phase.Failed(e.message ?: "Couldn't start playback")
                return
            }
            // A streamed title is still being found: wait here and ask again.
            if (resp.status == "pending") {
                phase = Phase.Pending(resp.message ?: "Finding a stream…")
                delay(3000)
                continue
            }
            break
        }
        val path = resp.url ?: run { phase = Phase.Failed(resp.message ?: "The server didn't return a stream."); return }
        if (stopped) {
            resp.sessionId?.let { sid -> appScope.launch { runCatching { api.stopSession(sid) } } }
            return
        }
        response = resp
        sessionId = resp.sessionId
        fileId = resp.fileId ?: fileId
        versions = resp.versions.orEmpty()
        watchVersions()
        val audio = resp.info?.audio.orEmpty()
        audioOptions = audio.map { TrackOption("a${it.typeIndex}", it.label.ifEmpty { "Track ${it.typeIndex + 1}" }) }
        if (audioIndex == null) audioIndex = resp.decision?.audioIndex
        audioKey = audioIndex?.let { "a$it" }
        subtitleOptions = resp.subtitles.orEmpty().map(::subtitleOption)
        onlineSubtitles = resp.onlineSubtitles
        // The viewer's language setting picks the first time; restarts keep their choice.
        if (!subtitleChosen) {
            subtitleKey = resp.subtitleIndex?.takeIf { it >= 0 }?.let { "s$it" }
        }
        duration = resp.duration ?: 0.0
        chapters = resp.chapters ?: resp.info?.chapters.orEmpty()
        markers = resp.markers ?: Markers()
        thumbs = resp.thumbs
        methodLabel = describe(resp)

        val item = MediaItem.Builder().setUri(api.absolute(path))
        if (resp.method != "direct") item.setMimeType(MimeTypes.APPLICATION_M3U8)
        subtitlePending = true
        if (sideTrack(subtitleKey) != null) applySubtitle()
        play(item.build(), startAt ?: if (fromStart) 0.0 else resp.resumePosition ?: 0.0)
        if (nextEpisode == null) nextEpisode = findNextEpisode()
    }

    /** Not there right now (restarting), as opposed to this device being offline. */
    private fun serverAway(e: Exception) =
        (e is java.io.IOException && e !is java.net.UnknownHostException) || awayStatus((e as? WrenTVException)?.status ?: 0)

    private fun subtitleOption(s: SubtitleTrack) = TrackOption("s${s.index}",
        listOfNotNull(languageName(s.language), s.title?.takeIf { it.isNotEmpty() }, if (s.forced) "Forced" else null)
            .joinToString(" · ").ifEmpty { "Track ${s.index + 1}" })

    /** Searches the subtitle sites for this title; throws when the search fails. */
    suspend fun searchOnlineSubtitles(): List<OnlineSubtitle> =
        api?.searchOnlineSubtitles(itemId)?.results.orEmpty()

    /** Downloads a subtitle the search found and shows it. */
    suspend fun addOnlineSubtitle(sub: OnlineSubtitle) {
        val api = api ?: return
        val resp = response ?: return
        val track = api.fetchOnlineSubtitle(itemId, sub, sessionId)
        val subs = resp.subtitles.orEmpty().filter { it.index != track.index } + track
        response = resp.copy(subtitles = subs)
        subtitleOptions = subs.map(::subtitleOption)
        subtitleChosen = true
        subtitleKey = "s${track.index}"
        applySubtitle()
    }

    /** The text subtitle the server sends for a key, or null for none and for picture ones, which are in the stream. */
    private fun sideTrack(key: String?): SubtitleTrack? {
        val index = key?.takeIf { !isOffline }?.removePrefix("s")?.toIntOrNull() ?: return null
        return response?.subtitles?.firstOrNull { it.index == index && it.url != null }
    }

    /**
     * Draws a text subtitle from the server, or stops. The server answers with
     * what it has so far, so it's asked again until it says it's done: one of
     * the file's own tracks is converted by reading the whole file, and a
     * subtitle-site download is moved onto the file's timing as that goes on.
     */
    private fun showSide(track: SubtitleTrack?) {
        val url = track?.url
        sideShowing = url != null
        if (url == sideUrl) return
        sideJob?.cancel()
        sideUrl = url
        sideCue = null
        val api = api ?: return
        if (track == null || url == null) return
        // Without partial=1 a file's own track is sent only as fast as it's converted. With
        // the position, the server sends the lines around it first and converts the rest at
        // low priority; at full speed that leaves the video too little of the connection.
        fun ask() = if (track.index >= ONLINE_SUBTITLE_INDEX) url
            else url + (if ('?' in url) "&" else "?") + "partial=1&at=" + player.currentPosition / 1000
        sideJob = scope.launch {
            var sub = SideSubtitle(emptyList())
            var refused = 0
            launch {
                while (isActive) {
                    sideCue = sub.at(player.currentPosition / 1000.0)
                    delay(100)
                }
            }
            while (isActive) {
                val got = try {
                    api.subtitleText(ask())
                } catch (e: Exception) {
                    if (e is kotlinx.coroutines.CancellationException) throw e
                    // A track that can't be converted: each ask reads the file again.
                    val status = (e as? WrenTVException)?.status
                    if ((status == 404 || status == 500) && ++refused >= 3) break
                    null
                }
                if (got != null) {
                    refused = 0
                    sub = withContext(Dispatchers.Default) { SideSubtitle.parse(got.first, got.second) }
                    if (got.second) break
                }
                delay(if (got == null) 10_000 else 4_000)
            }
        }
    }

    /** A season's episodes, or a show's seasons. */
    suspend fun children(id: String): List<Item> = api?.item(id)?.children.orEmpty()

    /** What the stats overlay shows: how the title is playing right now. */
    fun stats(): List<Pair<String, String>> {
        val rows = mutableListOf<Pair<String, String>>()
        val r = response
        rows += "Playback" to listOfNotNull(methodLabel.ifEmpty { null }, r?.engine).joinToString(" · ").ifEmpty { if (isOffline) "Downloaded" else "—" }
        versions.firstOrNull { it.id == fileId }?.label?.takeIf { it.isNotEmpty() }?.let { rows += "Version" to it }
        r?.info?.let { info ->
            if (info.container.isNotEmpty()) rows += "Container" to info.container
            info.bitrate?.takeIf { it > 0 }?.let { rows += "Bitrate" to mbps(it) }
        }
        player.videoFormat?.let { f ->
            rows += "Video" to listOfNotNull(f.codecs ?: f.sampleMimeType, if (f.width > 0) "${f.width}×${f.height}" else null,
                f.frameRate.takeIf { it > 0 }?.let { String.format(Locale.ROOT, "%.3g fps", it) },
                f.bitrate.takeIf { it > 0 }?.let { mbps(it.toLong()) }).joinToString(" · ")
        }
        player.audioFormat?.let { f ->
            rows += "Audio" to listOfNotNull(f.codecs ?: f.sampleMimeType, f.channelCount.takeIf { it > 0 }?.let { "${it}ch" },
                f.sampleRate.takeIf { it > 0 }?.let { "${it / 1000.0} kHz" }).joinToString(" · ")
        }
        rows += "Buffered" to String.format(Locale.ROOT, "%.1f s", player.totalBufferedDuration / 1000.0)
        player.videoDecoderCounters?.let { c ->
            c.ensureUpdated()
            rows += "Dropped frames" to "${c.droppedBufferCount} of ${c.renderedOutputBufferCount + c.droppedBufferCount}"
        }
        markers.source?.takeIf { it.isNotEmpty() }?.let { rows += "Skip markers" to it }
        r?.decision?.reasons?.takeIf { it.isNotEmpty() }?.let { rows += "Why" to it.joinToString("; ") }
        return rows
    }

    private fun mbps(bps: Long) = String.format(Locale.ROOT, "%.1f Mbps", bps / 1_000_000.0)

    private fun play(item: MediaItem, start: Double) {
        startedAt = start
        player.setMediaItem(item, (start * 1000).toLong().coerceAtLeast(0))
        player.prepare()
        player.playWhenReady = true
        paused = false
        phase = Phase.Playing
        if (localFile == null) applySubtitle()
    }

    /** A streamed title's lookup goes on after play starts: pick up the
     *  versions it finds while it's still looking. */
    private fun watchVersions() {
        versionsJob?.cancel()
        val id = itemId
        versionsJob = scope.launch {
            delay(5_000)
            repeat(15) {
                val r = runCatching { api?.versions(id) }.getOrNull() ?: return@launch
                if (id != itemId) return@launch
                if (r.versions.isNotEmpty()) versions = r.versions
                if (!r.looking) return@launch
                delay(20_000)
            }
        }
    }

    /** Asks for the versions again, for when the picker opens. */
    fun refreshVersions() {
        val id = itemId
        scope.launch {
            val r = runCatching { api?.versions(id) }.getOrNull() ?: return@launch
            if (id == itemId && r.versions.isNotEmpty()) versions = r.versions
        }
    }

    fun stop() {
        if (stopped) return
        stopped = true
        loadJob?.cancel()
        val pos = position
        if (pos > 5) report(pos)
        sessionId?.let { sid -> api?.let { a -> appScope.launch { runCatching { a.stopSession(sid) } } } }
        sessionId = null
        scope.coroutineContext[Job]?.cancel()
        player.release()
    }

    private fun report(pos: Double) {
        val id = itemId
        val dur = duration
        if (isOffline) downloads.savePosition(id, pos, dur)
        val held = paused
        val health = health()
        api?.let { a ->
            appScope.launch {
                val reason = a.reportProgress(id, pos, dur, held, health) ?: return@launch
                scope.launch { stoppedByServer(reason) }
            }
        }
    }

    /** The server owner ended this stream from the dashboard: stop and say why. */
    private fun stoppedByServer(message: String) {
        if (stopped || phase != Phase.Playing) return
        dropRecovery()
        sessionId = null
        // Stopped on purpose: the file didn't fail.
        failedFile = null
        player.stop()
        phase = Phase.Failed(message)
    }

    // Controls

    fun togglePause() {
        if (phase != Phase.Playing) return
        player.playWhenReady = !player.playWhenReady
        paused = !player.playWhenReady
    }

    fun seekBy(seconds: Double) = seekTo(position + seconds)

    /**
     * Moves the scrub point. A tap is 10 seconds; holding the button picks up
     * speed, the way Plex and YouTube do, so crossing a film doesn't take a minute.
     */
    fun scrubBy(direction: Int, repeat: Int) {
        if (phase != Phase.Playing || duration <= 0) return
        val step = when {
            repeat < 6 -> 10.0
            repeat < 16 -> 30.0
            repeat < 30 -> 60.0
            else -> 120.0
        }
        scrub = ((scrub ?: position) + direction * step).coerceIn(0.0, duration - 1)
    }

    /** Jumps to the scrub point. */
    fun commitScrub() {
        val t = scrub ?: return
        scrub = null
        seekTo(t)
    }

    fun cancelScrub() { scrub = null }

    /** The seek bar frame nearest a time, or null when the server has none. */
    fun thumbUrl(seconds: Double): String? {
        val t = thumbs ?: return null
        val a = api ?: return null
        if (isOffline) return null
        val n = (seconds / t.interval).roundToInt().coerceAtLeast(0)
        return a.absolute(t.url + n + ".jpg")
    }

    /**
     * Dolby and DTS sent through to the receiver keep a clock that slips when
     * the stream starves (a long skip ahead, a slow stretch) and the output
     * underruns: the sound then trails the picture until the audio track is
     * made anew, which leaving and coming back did. Once playback has been
     * steady for a moment, seeking to where it is makes the track anew.
     */
    private fun resyncAudio() {
        if (underrunAt == 0L || !passthrough) return
        val now = android.os.SystemClock.elapsedRealtime()
        if (!player.isPlaying || player.playbackState != Player.STATE_READY || now - underrunAt < 2_000 || now - resyncedAt < 20_000) return
        android.util.Log.i("WrenAudio", "resync at ${player.currentPosition} ms")
        underrunAt = 0L
        resyncedAt = now
        player.seekTo(player.currentPosition)
    }

    /**
     * The picture follows the audio output's clock. Some outputs keep sounding
     * while their clock stands still (seen on a Fire TV), which freezes the
     * picture and the time. After 4 seconds of that the audio track is made
     * anew; if it freezes again, the server is asked for AAC in place of that
     * audio, or for the stream again when it's AAC already.
     */
    private fun unfreeze() {
        val now = now()
        val spot = player.currentPosition
        val nearEnd = duration > 0 && spot / 1000.0 > duration - 5
        if (!player.isPlaying || nearEnd || kotlin.math.abs(spot - clockSpot) >= 500) {
            clockSpot = spot
            clockAt = now
            if (player.isPlaying && now - unfrozeAt > 60_000) unfreezes = 0
            return
        }
        if (now - clockAt < 4_000 || unfreezes >= 2) return
        clockAt = now
        unfrozeAt = now
        unfreezes++
        android.util.Log.w("WrenAudio", "clock frozen at $spot ms (passthrough $passthrough), try $unfreezes")
        if (unfreezes == 1) player.seekTo(spot) else if (!fallBackFromAudio()) restart()
    }

    fun seekTo(seconds: Double) {
        val t = seconds.coerceIn(0.0, if (duration > 0) duration - 1 else Double.MAX_VALUE)
        player.seekTo((t * 1000).toLong())
        position = t
        updateSkip()
    }

    fun selectAudio(key: String) {
        if (key == audioKey) return
        if (isOffline) {
            val i = key.removePrefix("t").toIntOrNull() ?: return
            val g = groups(C.TRACK_TYPE_AUDIO).getOrNull(i) ?: return
            player.trackSelectionParameters = player.trackSelectionParameters.buildUpon()
                .setOverrideForType(TrackSelectionOverride(g.mediaTrackGroup, 0)).build()
            audioKey = key
            return
        }
        // A different track needs a new stream from the server.
        audioIndex = key.removePrefix("a").toIntOrNull()
        audioKey = key
        restart()
    }

    private var subtitleChosen = false

    fun selectSubtitle(key: String?) {
        subtitleChosen = true
        subtitleKey = key
        applySubtitle()
    }

    /** Plays another version of the title from the same spot. */
    fun selectVersion(id: String) {
        if (id == fileId) return
        fileId = id
        // Track numbers differ between files; let the server pick again.
        audioIndex = null
        subtitleChosen = false
        subtitleKey = null
        restart()
    }

    private fun dropRecovery() {
        recoveryJob?.cancel()
        recovering = false
    }

    private fun restart() {
        dropRecovery()
        // Before the clock first ticks, position is still 0: keep where playback began.
        val pos = position.takeIf { it > 0 } ?: startedAt
        val old = sessionId
        sessionId = null
        player.stop()
        old?.let { sid -> api?.let { a -> appScope.launch { runCatching { a.stopSession(sid) } } } }
        start(pos)
    }

    /**
     * A stream that fails partway is started again from the same spot, a few
     * times at most: the server resolves a fresh link or plays another version.
     * A server that stopped answering is waited for instead, since the file
     * did nothing wrong.
     */
    private fun failed(message: String) {
        if (phase != Phase.Playing || recovering) return
        if (isOffline) {
            phase = Phase.Failed(message)
            return
        }
        val a = api ?: return fail(message)
        recovering = true
        val id = itemId
        val sid = sessionId
        val pos = spot
        val health = health()
        // The server owner may have stopped it: say so rather than starting again.
        recoveryJob = scope.launch {
            val away = when (val outcome = a.report(id, pos, duration, true, health)) {
                is ReportOutcome.Stopped -> {
                    recovering = false
                    if (id == itemId && sid == sessionId) stoppedByServer(outcome.why)
                    return@launch
                }
                ReportOutcome.Away -> true
                // A server that is stopping still answers, but not for streams.
                ReportOutcome.Sent -> response?.url?.let { a.streamState(it) } == StreamState.Away
            }
            recovering = false
            if (stopped || id != itemId || sid != sessionId || phase != Phase.Playing) return@launch
            if (away) {
                waitForServer(a, pos)
                return@launch
            }
            // Reported with the next play, whether it's this retry or Try Again.
            failedFile = fileId
            if (recovery.allow(now())) retry() else fail(message)
        }
    }

    /**
     * Waits out a server that is restarting or unreachable, then carries on in
     * the same session. Only one the server no longer has is asked for again.
     */
    private fun waitForServer(a: WrenTVApi, pos: Double) {
        val path = response?.url ?: return retry()
        val id = itemId
        val sid = sessionId
        // Stopping keeps the media and the chosen tracks for preparing again.
        player.stop()
        phase = Phase.Pending("Waiting for the server…")
        recoveryJob = scope.launch {
            val state = a.waitForStream(path)
            if (stopped || id != itemId || sid != sessionId) return@launch
            when (state) {
                StreamState.There -> {
                    startedAt = pos
                    player.seekTo((pos * 1000).toLong())
                    player.prepare()
                    player.playWhenReady = true
                    paused = false
                    phase = Phase.Playing
                }
                StreamState.Gone -> {
                    // It may be gone because the server owner stopped it.
                    val outcome = a.report(id, pos, duration, health = health())
                    if (stopped || id != itemId || sid != sessionId) return@launch
                    if (outcome is ReportOutcome.Stopped) {
                        sessionId = null
                        phase = Phase.Failed(outcome.why)
                    } else {
                        retry()
                    }
                }
                else -> phase = Phase.Failed("Couldn't reach the server.")
            }
        }
    }

    /** Gives up on this stream, telling the server why. */
    private fun fail(message: String) {
        if (sessionId != null) {
            val id = itemId
            val pos = spot
            val dur = duration
            val health = health(message)
            api?.let { a -> appScope.launch { a.reportProgress(id, pos, dur, health = health) } }
        }
        phase = Phase.Failed(message)
    }

    /** Starts over after a failure, closing the failed stream on the server first. */
    fun retry() {
        dropRecovery()
        freshLink = true
        val old = sessionId
        sessionId = null
        player.stop()
        old?.let { sid -> api?.let { a -> appScope.launch { runCatching { a.stopSession(sid) } } } }
        start(spot.takeIf { it > 0 })
    }

    /**
     * A stream whose audio the player can't use plays silently, so ask the
     * server again with that codec ruled out and it converts the audio.
     */
    private fun checkAudio(tracks: Tracks) {
        if (isOffline || phase != Phase.Playing) return
        // Until the video shows up the tracks aren't known yet.
        if (tracks.groups.none { it.type == C.TRACK_TYPE_VIDEO }) return
        if (tracks.groups.any { it.type == C.TRACK_TYPE_AUDIO && it.isSupported }) return
        fallBackFromAudio()
    }

    private fun fallBackFromAudio(): Boolean {
        val decision = response?.decision ?: return false
        val codec = decision.audioCodec ?: return false
        if ((decision.audioIndex ?: -1) < 0 || codec == "aac" || codec in failedAudio) return false
        failedAudio += codec
        restart()
        return true
    }

    private fun groups(type: Int): List<Tracks.Group> = player.currentTracks.groups.filter { it.type == type }

    /** Shows the chosen subtitle track, or none. */
    private fun applySubtitle() {
        val params = player.trackSelectionParameters.buildUpon().clearOverridesOfType(C.TRACK_TYPE_TEXT)
        val key = subtitleKey
        val side = sideTrack(key)
        showSide(side)
        if (key == null || side != null) {
            player.trackSelectionParameters = params.setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true).build()
            return
        }
        val text = groups(C.TRACK_TYPE_TEXT)
        val group = if (isOffline) {
            text.getOrNull(key.removePrefix("t").toIntOrNull() ?: -1)
        } else {
            val index = key.removePrefix("s").toIntOrNull() ?: -1
            val resp = response
            // Only picture subtitles (PGS) get here; the app draws the text ones.
            if (resp?.method == "direct") {
                text.getOrNull(resp.subtitles.orEmpty().indexOfFirst { it.index == index })
            } else {
                // The server names stream track 2 "English (3)".
                text.firstOrNull { g -> g.getTrackFormat(0).label?.endsWith("(${index + 1})") == true }
            }
        }
        if (group == null) {
            // Tracks aren't known until the stream loads.
            subtitlePending = true
            player.trackSelectionParameters = params.setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true).build()
            return
        }
        player.trackSelectionParameters = params.setTrackTypeDisabled(C.TRACK_TYPE_TEXT, false)
            .setOverrideForType(TrackSelectionOverride(group.mediaTrackGroup, 0)).build()
    }

    private fun formatLabel(g: Tracks.Group, fallback: String): String {
        val f = g.getTrackFormat(0)
        return listOfNotNull(languageName(f.language), f.label?.takeIf { it.isNotEmpty() }).distinct().joinToString(" · ").ifEmpty { fallback }
    }

    // Skipping

    private fun updateSkip() {
        val t = position
        val recap = markers.recap
        val intro = markers.intro
        // An episode with no credits marker offers the next one over its last
        // seconds instead. It only moves on when the viewer picks it.
        val credits = markers.credits
            ?: if (nextEpisode != null && duration >= 300) TimeRange(duration - UP_NEXT_LEAD, duration + 1) else null
        // Seeking back before a marker offers it again.
        if (recap != null && t < recap.start) dismissed.remove(Skip.Recap)
        if (intro != null && t < intro.start) dismissed.remove(Skip.Intro)
        if (credits != null && t < credits.start - 1) dismissed.remove(Skip.Credits)
        val next = when {
            recap != null && t >= recap.start && t < recap.end - 1 && Skip.Recap !in dismissed -> Skip.Recap
            intro != null && t >= intro.start && t < intro.end - 1 && Skip.Intro !in dismissed -> Skip.Intro
            credits != null && t >= credits.start && t < credits.end - 1 && Skip.Credits !in dismissed -> Skip.Credits
            else -> null
        }
        if (skip != next) skip = next
    }

    fun skipRecap() {
        val r = markers.recap ?: return
        dismissed += Skip.Recap
        skip = null
        seekTo(r.end)
    }

    fun skipIntro() {
        val i = markers.intro ?: return
        dismissed += Skip.Intro
        skip = null
        seekTo(i.end)
    }

    /** Skips the credits: on to the next episode when there is one, else the end. */
    fun skipCredits() {
        dismissed += Skip.Credits
        skip = null
        val next = nextEpisode
        if (next != null) {
            upNext = next
            playNext()
        } else {
            finished()
            closeRequested = true
        }
    }

    /** Keeps watching the credits. */
    fun dismissCredits() {
        dismissed += Skip.Credits
        skip = null
    }

    /** The episode after this one: next in its season, else the first of the next season. */
    private suspend fun findNextEpisode(): Item? {
        val api = api ?: return null
        return runCatching {
            val ep = api.item(itemId).item
            if (ep.kind != "episode") return null
            episode = ep
            ep.parentId?.let { pid ->
                api.item(pid).children.orEmpty().filter { it.episodeNumber > ep.episodeNumber }.minByOrNull { it.episodeNumber }
            }?.let { return it }
            val showId = ep.showId ?: return null
            val season = api.item(showId).children.orEmpty().filter { it.seasonNumber > ep.seasonNumber }.minByOrNull { it.seasonNumber } ?: return null
            api.item(season.id).children.orEmpty().minByOrNull { it.episodeNumber }
        }.getOrNull()
    }

    // The end

    private fun finished() {
        if (phase != Phase.Playing) return
        phase = Phase.Ended
        val dur = duration
        val id = itemId
        report(dur)
        nextEpisode?.let { upNext = it; return }
        if (isOffline) {
            closeRequested = true
            return
        }
        scope.launch {
            val api = api ?: return@launch
            val next = runCatching {
                val d = api.item(id).item
                if (d.kind == "episode" && d.showId != null) api.item(d.showId).nextEpisode?.takeIf { it.id != id } else null
            }.getOrNull()
            if (next != null) upNext = next else closeRequested = true
        }
    }

    fun playNext() {
        val next = upNext ?: return
        // Moving on counts as finishing this one.
        if (phase == Phase.Playing) report(duration)
        switchTo(next)
    }

    /** Plays another episode picked from the episode list. */
    fun playEpisode(ep: Item) {
        if (ep.id == itemId) return
        if (phase == Phase.Playing && position > 5) report(position)
        switchTo(ep)
    }

    private fun switchTo(next: Item) {
        dropRecovery()
        freshLink = false
        failedFile = null
        localFile = downloads.item(next.id)?.let { x -> downloads.localFile(x)?.absolutePath }
        val old = sessionId
        sessionId = null
        player.stop()
        old?.let { sid -> api?.let { a -> appScope.launch { runCatching { a.stopSession(sid) } } } }
        itemId = next.id
        subtitle = "${next.episodeLabel} — ${next.title}"
        upNext = null
        nextEpisode = null
        episode = null
        dismissed.clear()
        skip = null
        chapters = emptyList()
        markers = Markers()
        thumbs = null
        scrub = null
        fromStart = false
        fileId = null
        versions = emptyList()
        audioIndex = null
        subtitleChosen = false
        subtitleKey = null
        position = 0.0
        duration = 0.0
        start()
    }

    private fun describe(r: PlayResponse): String {
        val parts = mutableListOf<String>()
        when (r.method) {
            "direct" -> parts += "Direct Play"
            "remux" -> parts += "Direct Stream"
            "transcode" -> parts += "Transcode"
        }
        r.info?.video?.firstOrNull()?.let { v ->
            v.hdr?.takeIf { it.isNotEmpty() }?.let { h -> parts += v.dvProfile?.let { "$h P$it" } ?: h }
        }
        r.info?.audio?.firstOrNull { it.typeIndex == r.decision?.audioIndex }?.let { a ->
            val out = r.decision?.audioCodec
            parts += if (out != null && out != a.codec && r.method != "direct") "${a.codecLabel} → ${out.uppercase(Locale.ROOT)}" else a.codecLabel
        }
        return parts.joinToString(" · ")
    }
}

/** Where the server numbers subtitle-site downloads from. */
const val ONLINE_SUBTITLE_INDEX = 10000
