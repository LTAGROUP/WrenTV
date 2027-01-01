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
import androidx.media3.exoplayer.ExoPlaybackException
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.DecoderReuseEvaluation
import androidx.media3.exoplayer.analytics.AnalyticsListener
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.exoplayer.util.EventLogger
import com.wrentv.tv.data.Chapter
import com.wrentv.tv.data.DownloadManager
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.Markers
import com.wrentv.tv.data.MediaStream
import com.wrentv.tv.data.MediaVersion
import androidx.media3.common.text.CueGroup
import com.wrentv.tv.data.AutoSubtitles
import com.wrentv.tv.data.UserPrefs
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
data class TrackOption(val key: String, val label: String, val detail: String? = null)

/** What's happening with the subtitles, said over the picture. */
data class SubtitleNote(val text: String, val done: Boolean = false, val busy: Boolean = true)

/** A subtitle as the menu lists it. */
data class SubtitleChoice(
    val key: String,
    val title: String,
    val detail: String?,
    val language: String?,
    /** Found online, rather than in the file. */
    val online: Boolean = false,
    /** Only the lines in another language. */
    val forced: Boolean = false,
)

/** Seconds before an unmarked episode ends that the next-episode popup appears. */
private const val UP_NEXT_LEAD = 30.0

/** How long HDMI sound is given to come back: first a pause, then this many checks this far apart. */
private const val AUDIO_SETTLE_MS = 1_500L
private const val AUDIO_CHECKS = 14
private const val AUDIO_CHECK_MS = 250L

/** How many looks, a second apart, say that subtitles are on while they're still being checked. */
private const val NOTE_CHECKS = 2

/** Sound a TV box usually sends on undecoded, which needs the other end of the HDMI cable to be there. */
private val HDMI_AUDIO = setOf("ac3", "eac3", "dts", "truehd")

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
    /** Matches the TV's refresh rate to a frame rate before anything plays, and says whether it had to switch. */
    private val matchDisplay: (suspend (Float) -> Boolean)? = null,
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
    private var sideCue by mutableStateOf<String?>(null)
    /** How many seconds later the viewer has moved the subtitles that are on. */
    var subtitleShift by mutableStateOf(0.0); private set
    /** A line from the file's own text track, as a download has; pictures of text are left to the player's view. */
    private var fileCue by mutableStateOf<String?>(null)
    /** The line to draw now. */
    val cue: String? get() = if (sideShowing) sideCue else fileCue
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
    /** What's happening with the subtitles, said over the picture. */
    var subtitleNote by mutableStateOf<SubtitleNote?>(null); private set
    /** The language the server is finding (or found) subtitles in. */
    var autoLanguage by mutableStateOf<String?>(null); private set
    /** A word about versions, said over the picture for a moment. */
    var notice by mutableStateOf<String?>(null); private set
    /** Looking for new versions right now. */
    var looking by mutableStateOf(false); private set
    /** The viewer's settings, for putting their language first. */
    var prefs by mutableStateOf<UserPrefs?>(null); private set
    /** The style is being chosen, so there should be a line to see it on. */
    var stylingSubtitles by mutableStateOf(false)
    /** Every subtitle the server lists for this file, and those it found since. */
    var subtitles by mutableStateOf<List<SubtitleTrack>>(emptyList()); private set

    private val meter = ConnectionMeter(context)
    val player: ExoPlayer = ExoPlayer.Builder(context, DefaultRenderersFactory(context).setEnableDecoderFallback(true))
        .setSeekBackIncrementMs(10_000)
        .setSeekForwardIncrementMs(10_000)
        .setHandleAudioBecomingNoisy(true)
        .setLoadControl(loadControl())
        .setMediaSourceFactory(DefaultMediaSourceFactory(meter))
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
    var markers by mutableStateOf(Markers()); private set
    /** How far the video is ready, in seconds from its start. */
    var ready by mutableDoubleStateOf(0.0); private set
    private var decoder: String? = null
    /** The episode after this one, offered during the credits. */
    var nextEpisode by mutableStateOf<Item?>(null); private set
    private var dismissed = mutableSetOf<Skip>()
    private var loadJob: Job? = null
    private var versionsJob: Job? = null
    private var subtitlePending = false
    private var sideJob: Job? = null
    private var sideUrl: String? = null
    private var stopped = false
    private var autoJob: Job? = null
    private var noticeJob: Job? = null
    private var lookJob: Job? = null
    /** The subtitle on now was the server's pick for this file. */
    private var subtitleIsAuto = false
    /** Whose spot in a download this is, as the app may move on to someone else. */
    private val viewer = downloads.viewer
    /** Audio codecs the server sent that didn't play here; they're converted to AAC instead. */
    private val failedAudio = mutableSetOf<String>()
    /** Audio codecs already given their second try on this file (see [retryAudio]), and why the last one was given up. */
    private val retriedAudio = mutableSetOf<String>()
    private var audioProblem: String? = null
    /** Video codecs this device's decoders took on and then failed at (HEVC in 10-bit, often). */
    private val failedVideo = mutableSetOf<String>()
    /** Something the server had already converted didn't play either: it converts everything. */
    private var convertAll = false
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
            override fun onVideoDecoderInitialized(t: AnalyticsListener.EventTime, name: String, at: Long, took: Long) {
                decoder = name
            }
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

            override fun onCues(cueGroup: CueGroup) {
                fileCue = cueGroup.cues.mapNotNull { it.text }.takeIf { it.isNotEmpty() }?.joinToString("\n") { t ->
                    val lean = (t as? android.text.Spanned)?.getSpans(0, t.length, android.text.style.StyleSpan::class.java).orEmpty().any { it.style and android.graphics.Typeface.ITALIC != 0 }
                    android.text.TextUtils.htmlEncode(t.toString()).let { if (lean) "<i>$it</i>" else it }
                }
            }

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
                if (audioOutput && (retryAudio(reason(error)) || fallBackFromAudio(reason(error)))) return
                if (fallBackFromDecoder(error)) return
                failed(describe(error), error.message)
            }

            override fun onTracksChanged(tracks: Tracks) {
                groups(C.TRACK_TYPE_VIDEO).firstOrNull { it.isSelected }?.let { g ->
                    val f = (0 until g.length).firstOrNull { g.isTrackSelected(it) }?.let { g.getTrackFormat(it).frameRate } ?: -1f
                    if (f > 0) frameRate = DisplayMode.normalize(f)
                }
                if (isOffline) {
                    audioOptions = groups(C.TRACK_TYPE_AUDIO).mapIndexed { i, g -> TrackOption("t$i", formatLabel(g, "Track ${i + 1}")) }
                    subtitleOptions = groups(C.TRACK_TYPE_TEXT).mapIndexed { i, g -> TrackOption("t$i", formatLabel(g, "Subtitles ${i + 1}"), g.getTrackFormat(0).language) }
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
                    ready = player.bufferedPosition / 1000.0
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
            val askedAt = now()
            resp = try {
                api.play(itemId, PlayRequest(fileId = fileId, audioIndex = audioIndex, caps = DeviceCaps.current(context, failedAudio, failedVideo, convertAll),
                    retry = retry, failedFileId = failed, audioProblem = audioProblem)).also { retry = false; failed = null }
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
                // One the server already held for a while has the next source on its way.
                delay((3_000 - (now() - askedAt)).coerceAtLeast(300))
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
        fileId = resp.fileId ?: fileId.takeIf { it != "auto" }
        versions = resp.versions.orEmpty()
        watchVersions()
        val audio = resp.info?.audio.orEmpty()
        audioOptions = audio.map { TrackOption("a${it.typeIndex}", plainTrackName(it.label).ifEmpty { "Track ${it.typeIndex + 1}" }) }
        if (audioIndex == null) audioIndex = resp.decision?.audioIndex
        audioKey = audioIndex?.let { "a$it" }
        // A restarted stream may not list what was found for it before.
        val found = subtitles.filter { it.index >= ONLINE_SUBTITLE_INDEX && resp.subtitles.orEmpty().none { s -> s.index == it.index } }
        subtitles = resp.subtitles.orEmpty() + found
        onlineSubtitles = resp.onlineSubtitles
        // The viewer's language setting picks the first time; restarts keep their choice.
        if (!subtitleChosen && !subtitleIsAuto) {
            subtitleKey = resp.subtitleIndex?.takeIf { it >= 0 }?.let { "s$it" }
        }
        duration = resp.duration ?: 0.0
        chapters = resp.chapters ?: resp.info?.chapters.orEmpty()
        markers = resp.markers ?: Markers()
        thumbs = resp.thumbs
        methodLabel = describe(resp)

        // Switch the TV before the sound starts, not as it does.
        val fps = resp.info?.video?.firstOrNull()?.frameRate?.toFloat() ?: 0f
        if (fps > 0 && matchDisplay?.invoke(DisplayMode.normalize(fps)) == true) {
            resp.decision?.audioCodec?.takeIf { it in HDMI_AUDIO }?.let { awaitAudio(it) }
        }

        val item = MediaItem.Builder().setUri(api.absolute(path))
        if (resp.method != "direct") item.setMimeType(MimeTypes.APPLICATION_M3U8)
        subtitlePending = true
        if (sideTrack(subtitleKey) != null) applySubtitle()
        play(item.build(), startAt ?: if (fromStart) 0.0 else resp.resumePosition ?: 0.0)
        if (!subtitleChosen && !subtitleIsAuto) autoStart(resp)
        if (prefs == null) scope.launch { prefs = runCatching { api.prefs() }.getOrNull() }
        if (nextEpisode == null) nextEpisode = findNextEpisode()
    }

    /** Finds subtitles where the file has none in the viewer's language, or makes sure that its own load. */
    private fun autoStart(resp: PlayResponse) {
        resp.autoSubtitles?.takeIf { it.isNotEmpty() }?.let { return startAuto(it) }
        val t = resp.subtitles?.firstOrNull { it.index == resp.subtitleIndex } ?: return
        val lang = t.language?.takeIf { it.isNotEmpty() } ?: return
        if (isPicture(t.codec)) startAuto(lang, standIn = true) else startAuto(lang, track = t.index)
    }

    /** Not there right now (restarting), as opposed to this device being offline. */
    private fun serverAway(e: Exception) =
        (e is java.io.IOException && e !is java.net.UnknownHostException) || awayStatus((e as? WrenTVException)?.status ?: 0)

    // Subtitles

    /** The language subtitles are wanted in: the viewer's setting, or else the device's. */
    val viewerLanguage: String get() = prefs?.subtitleLanguage?.takeIf { it.isNotEmpty() } ?: autoLanguage ?: Locale.getDefault().language.ifEmpty { "en" }

    /** Everything there is, with what the file has first. */
    val subtitleChoices: List<SubtitleChoice> get() {
        if (isOffline) return subtitleOptions.map { SubtitleChoice(it.key, it.label, "In this file", it.detail) }
        val all = subtitles.map { s ->
            val name = languageName(s.language)
            if (s.index >= ONLINE_SUBTITLE_INDEX) {
                val from = s.title?.replace(" (online)", "")?.takeIf { it.isNotEmpty() }
                SubtitleChoice("s${s.index}", name ?: "Subtitles", listOfNotNull("Found online", from).joinToString(" · "), s.language, online = true)
            } else {
                val forced = s.forced || s.title?.contains("forced", ignoreCase = true) == true
                val title = listOfNotNull(name, s.title?.takeIf { it.isNotEmpty() }, if (s.forced && s.title?.contains("forced", true) != true) "Forced" else null)
                SubtitleChoice("s${s.index}", plainTrackName(title.joinToString(" · ")).ifEmpty { "Track ${s.index + 1}" },
                    if (isPicture(s.codec)) "In this file, as pictures" else "In this file", s.language, forced = forced)
            }
        }
        // The file's own switch to one from online by themselves when they
        // don't work, so those are only listed for a language the file
        // doesn't have in full, or while one is on.
        val own = all.filter { !it.online && !it.forced }
        return all.filter { s -> !s.online || s.key == subtitleKey || own.none { sameLanguage(it.language, s.language) } }
    }

    /** The subtitles on now are pictures: they can't be restyled. */
    val picturesOn: Boolean get() = subtitles.firstOrNull { "s${it.index}" == subtitleKey }?.let { isPicture(it.codec) } == true

    /** The subtitles on now can be swapped for another match. */
    val canSwapSubtitles: Boolean get() = onlineSubtitles && !isOffline && subtitleKey != null

    /** Only those the app draws can be moved: ExoPlayer times the others. */
    val canMoveSubtitles: Boolean get() = sideShowing

    fun moveSubtitles(by: Double) {
        if (sideShowing) subtitleShift = SubtitleShift.moved(subtitleShift, by)
    }

    private fun byHand() {
        subtitleChosen = true
        subtitleIsAuto = false
        autoJob?.cancel()
        autoLanguage = null
        subtitleNote = null
    }

    /** The viewer asked for a language the file doesn't have. */
    fun findSubtitles(lang: String) {
        byHand()
        subtitleChosen = false
        startAuto(lang)
    }

    /** The viewer says the subtitles showing are wrong. */
    fun wrongSubtitles() {
        val lang = autoLanguage ?: subtitles.firstOrNull { "s${it.index}" == subtitleKey }?.language?.takeIf { it.isNotEmpty() } ?: viewerLanguage
        subtitleChosen = false
        dropSubtitle()
        startAuto(lang, wrong = true)
    }

    /**
     * Has the server find subtitles that fit, and shows what it's doing. The
     * video never waits for it. [standIn]: the file's own is showing and
     * right, but as pictures, so a text one takes over only once it's known
     * to fit, and nothing is said.
     */
    private fun startAuto(lang: String, track: Int? = null, wrong: Boolean = false, standIn: Boolean = false) {
        val api = api ?: return
        val sid = sessionId ?: return
        if (!onlineSubtitles) return
        autoJob?.cancel()
        autoLanguage = lang
        val id = itemId
        val name = languageName(lang) ?: lang
        if (wrong) subtitleNote = SubtitleNote("Finding a better match…")
        autoJob = scope.launch {
            var tried = wrong
            var misses = 0
            var checks = 0
            var a = ask { api.startAutoSubtitles(id, sid, lang, track, wrong) }
            if (a == null) {
                // A server from before this: whatever the player shows stays.
                subtitleNote = if (wrong) SubtitleNote("Another match couldn’t be looked for.", busy = false) else null
                delay(4_000)
                subtitleNote = null
                return@launch
            }
            while (a != null && sid == sessionId) {
                val now = a
                if (!standIn || now.state == "on") when (now.state) {
                    "loading" -> subtitleNote = SubtitleNote("Loading $name subtitles…")
                    "searching" -> if (!tried) {
                        subtitleNote = SubtitleNote(if (track == null) "Finding $name subtitles…" else "Those didn’t load. Finding the best match online…")
                    }
                    "checking" -> {
                        now.track?.let(::showAuto)
                        // They're showing, and a check can take minutes, so it isn't mentioned.
                        checks++
                        subtitleNote = if (checks <= NOTE_CHECKS) SubtitleNote("$name subtitles are on", done = true, busy = false) else null
                    }
                    "retrying" -> {
                        dropSubtitle()
                        if (!wrong) subtitleNote = SubtitleNote("Those don’t line up. Trying another…")
                        tried = true
                        checks = 0
                    }
                    "on" -> {
                        now.track?.let(::showAuto)
                        subtitleNote = if (checks > NOTE_CHECKS) null else SubtitleNote("$name subtitles are on", done = true, busy = false)
                    }
                    "none" -> {
                        dropSubtitle()
                        subtitleNote = SubtitleNote(now.message ?: "No subtitles were found.", busy = false)
                    }
                    else -> subtitleNote = null
                }
                if (now.done) {
                    delay(if (now.state == "none") 5_000 else 2_200)
                    break
                }
                delay(1_000)
                val next = ask { api.autoSubtitles(id, sid, lang) }
                misses = if (next == null) misses + 1 else 0
                if (misses > 10) break
                a = next ?: now
            }
            subtitleNote = null
        }
    }

    private suspend fun ask(f: suspend () -> AutoSubtitles): AutoSubtitles? = try {
        f()
    } catch (e: kotlinx.coroutines.CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    private fun showAuto(t: SubtitleTrack) {
        val key = "s${t.index}"
        if (subtitles.none { it == t }) subtitles = subtitles.filter { it.index != t.index } + t
        if (subtitleIsAuto && subtitleKey == key) return
        subtitleIsAuto = true
        subtitleKey = key
        applySubtitle()
    }

    private fun dropSubtitle() {
        subtitleIsAuto = false
        subtitleKey = null
        applySubtitle()
    }

    /** Says something over the picture for a moment, or until the next word. */
    private fun say(text: String, ms: Long? = 3_000) {
        notice = text
        noticeJob?.cancel()
        if (ms != null) noticeJob = scope.launch { delay(ms); notice = null }
    }

    /** This version doesn't work right: the server picks another, from the same spot. */
    fun tryAnotherVersion() {
        failedFile = fileId
        freshLink = true
        fileId = null
        forgetFile()
        restart()
    }

    /** Looks for new versions while this one keeps playing. */
    fun lookForVersions() {
        val api = api ?: return
        if (looking || isOffline) return
        looking = true
        val id = itemId
        val had = versions.map { it.id }.toSet()
        say("Looking for new versions…", null)
        lookJob = scope.launch {
            try {
                var r = api.findVersions(id)
                var misses = 0
                while (r.looking && misses < 4) {
                    delay(3_000)
                    try { r = api.versions(id) } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (_: Exception) { misses++ }
                }
                if (r.versions.isNotEmpty()) versions = r.versions
                val n = versions.count { it.id !in had }
                say(if (n == 0) "Nothing new was found." else "Found $n new version${if (n == 1) "" else "s"}.")
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (e: Exception) {
                say(e.message ?: "Couldn’t look for versions.", 5_000)
            }
            looking = false
        }
    }

    /** Another file: its tracks are its own, and a subtitle that fitted the last one may not fit this. */
    private fun forgetFile() {
        audioIndex = null
        subtitleShift = 0.0
        failedVideo.clear()
        retriedAudio.clear()
        convertAll = false
        val found = !subtitleIsAuto && (subtitleKey?.drop(1)?.toIntOrNull() ?: 0) >= ONLINE_SUBTITLE_INDEX
        // Off stays off, and one picked from online stays on.
        if (subtitleChosen && (subtitleKey == null || found)) return
        subtitleChosen = false
        subtitleIsAuto = false
        subtitleKey = null
        subtitles = emptyList()
    }

    /** The text subtitle the server sends for a key, or null for none and for picture ones, which are in the stream. */
    private fun sideTrack(key: String?): SubtitleTrack? {
        val index = key?.takeIf { !isOffline }?.removePrefix("s")?.toIntOrNull() ?: return null
        return subtitles.firstOrNull { it.index == index && it.url != null }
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
        subtitleShift = 0.0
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
                    sideCue = sub.at(player.currentPosition / 1000.0 - subtitleShift)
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
                    val read = withContext(Dispatchers.Default) { SideSubtitle.parse(got.first, got.second) }
                    // Better timing where the viewer is takes the place of their own.
                    if (track.index >= ONLINE_SUBTITLE_INDEX && !sub.agrees(read, player.currentPosition / 1000.0 - subtitleShift)) subtitleShift = 0.0
                    sub = read
                    if (got.second) break
                }
                delay(if (got == null) 10_000 else 4_000)
            }
        }
    }

    /** A season's episodes, or a show's seasons. */
    suspend fun children(id: String): List<Item> = api?.item(id)?.children.orEmpty()

    /** What the stats overlay shows: how the title is playing right now. The rows, their names and their order are the same in every app. */
    fun stats(): List<Pair<String, String>> {
        val rows = mutableListOf<Pair<String, String>>()
        fun row(name: String, value: String?) { if (!value.isNullOrEmpty()) rows += name to value }
        fun join(vararg parts: String?) = parts.filter { !it.isNullOrEmpty() }.joinToString(" · ")
        val r = response
        val d = r?.decision
        val info = r?.info
        val shown = player.videoFormat
        row("Playback", join(methodLabel, r?.engine).ifEmpty { if (isOffline) "Downloaded" else "—" })
        row("Version", versions.firstOrNull { it.id == fileId }?.label)
        row("Container", info?.container)
        info?.video?.firstOrNull()?.let { v ->
            row("Video", join(v.codec, v.width?.let { "$it×${v.height ?: 0}" }, v.hdr) + if (d == null) "" else if (d.method == "direct" || d.videoCopy) " → original" else " → transcoded")
        }
        val playing = audioIndex ?: d?.audioIndex
        (info?.audio?.firstOrNull { it.typeIndex == playing } ?: info?.audio?.firstOrNull())?.let { a ->
            row("Audio", a.codecLabel + if (d == null) "" else " → " + if (d.method == "direct" || d.audioCopy) "original" else d.audioCodec?.takeIf { it.isNotEmpty() }?.uppercase() ?: "transcoded")
        }
        row("Source bitrate", mbps((info?.bitrate ?: 0).toDouble()))
        row("Showing", shown?.takeIf { it.width > 0 }?.let { "${it.width}×${it.height}" })
        row("Decoder", decoder)
        // Only a stream in pieces says; for a file it's the source's.
        row("Stream bitrate", if (r?.method == "direct") null else mbps((shown?.bitrate ?: 0).toDouble()))
        row("Buffer ahead", String.format(Locale.ROOT, "%.1f s", player.totalBufferedDuration / 1000.0))
        player.videoDecoderCounters?.let { c ->
            c.ensureUpdated()
            row("Dropped frames", "${c.droppedBufferCount}")
        }
        if (!isOffline) row("Connection", mbps(meter.speed))
        row("Stalls", timing.stalls.takeIf { it > 0 }?.toString())
        row("Subtitles", subtitlesLabel())
        row("Skip markers", markers.source?.takeIf { it.isNotEmpty() } ?: "none")
        row("Why", d?.reasons?.joinToString("; "))
        return rows
    }

    private fun subtitlesLabel(): String {
        val on = subtitleKey?.let { k -> subtitleChoices.firstOrNull { it.key == k } } ?: return "Off"
        if (on.online) return "${on.title} · Found online"
        val codec = subtitles.firstOrNull { "s${it.index}" == on.key }?.codec.orEmpty()
        return listOf(on.title, if (codec.isEmpty()) "" else MediaStream(codec = codec).codecLabel).filter { it.isNotEmpty() }.joinToString(" · ")
    }

    private fun mbps(bps: Double): String? = if (bps > 0) String.format(Locale.ROOT, "%.1f Mbps", bps / 1_000_000) else null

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
                r.markers?.get(response?.fileId)?.let { markers = it }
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
        if (isOffline) downloads.savePosition(id, pos, dur, viewer)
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
        if (unfreezes == 1) player.seekTo(spot) else if (!fallBackFromAudio("the audio clock froze twice")) restart()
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
        byHand()
        subtitleKey = key
        applySubtitle()
        // One of the file's own: watch that it loads.
        val t = subtitles.firstOrNull { "s${it.index}" == key && it.index < ONLINE_SUBTITLE_INDEX && !isPicture(it.codec) } ?: return
        t.language?.takeIf { it.isNotEmpty() }?.let { startAuto(it, track = t.index) }
    }

    /** Plays another version of the title from the same spot. */
    fun selectVersion(id: String) {
        if (id == fileId) return
        fileId = id
        // Track numbers differ between files; let the server pick again.
        forgetFile()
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
        autoJob?.cancel()
        subtitleNote = null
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
    private fun failed(message: String, detail: String? = null) {
        if (phase != Phase.Playing || recovering) return
        if (isOffline) {
            phase = Phase.Failed(message)
            return
        }
        val a = api ?: return fail(message, detail)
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
            if (recovery.allow(now())) retry() else fail(message, detail)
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

    /**
     * Gives up on this stream, telling the server why. It gets the player's own
     * words ([detail]): it learns from them what this device can't play.
     */
    private fun fail(message: String, detail: String? = null) {
        if (sessionId != null) {
            val id = itemId
            val pos = spot
            val dur = duration
            val health = health(detail ?: message)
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
        val why = "the audio output doesn't list this format"
        if (!retryAudio(why)) fallBackFromAudio(why)
    }

    /** The codec being sent, if the server could convert it instead. */
    private fun convertibleAudio(): String? {
        val decision = response?.decision ?: return null
        return decision.audioCodec?.takeIf { (decision.audioIndex ?: -1) >= 0 && it != "aac" && it !in failedAudio }
    }

    /**
     * Waits for the audio output to take [codec]: HDMI sound goes away for a
     * moment when the TV changes its refresh rate or turns HDR on. False when
     * it still doesn't after a few seconds.
     */
    private suspend fun awaitAudio(codec: String): Boolean {
        // What's reported can lag behind the switch, so the first answers don't count.
        delay(AUDIO_SETTLE_MS)
        repeat(AUDIO_CHECKS) {
            if (codec in DeviceCaps.current(context).nativeAudio) return true
            delay(AUDIO_CHECK_MS)
        }
        return false
    }

    /**
     * The same stream once more, after the audio output has had time to come
     * back. HDR turns on with the first picture, which can't be waited for
     * beforehand, and takes the sound away just as it starts.
     */
    private fun retryAudio(why: String): Boolean {
        if (isOffline || phase != Phase.Playing) return false
        val codec = convertibleAudio() ?: return false
        if (!retriedAudio.add(codec)) return false
        android.util.Log.w("WrenAudio", "$codec didn't play ($why); trying once more")
        dropRecovery()
        val id = itemId
        val sid = sessionId
        val pos = spot
        // Stopping keeps the media and the chosen tracks for preparing again.
        player.stop()
        phase = Phase.Loading
        recoveryJob = scope.launch {
            val back = awaitAudio(codec)
            if (stopped || id != itemId || sid != sessionId) return@launch
            if (!back) {
                fallBackFromAudio("$why, and the output didn't come back")
                return@launch
            }
            startedAt = pos
            player.seekTo((pos * 1000).toLong())
            player.prepare()
            phase = Phase.Playing
        }
        return true
    }

    private fun fallBackFromAudio(why: String): Boolean {
        val codec = convertibleAudio() ?: return false
        failedAudio += codec
        audioProblem = "$codec: $why" + if (codec in retriedAudio) " (tried twice)" else ""
        android.util.Log.w("WrenAudio", "asking for AAC; $audioProblem")
        restart()
        return true
    }

    /**
     * A decoder that gave up would do the same with the same stream, so the
     * server is asked to convert what failed instead of sending it again. False
     * when there is nothing left to convert.
     */
    private fun fallBackFromDecoder(error: PlaybackException): Boolean {
        if (isOffline || phase != Phase.Playing || response == null) return false
        val e = error as? ExoPlaybackException ?: return false
        if (e.type != ExoPlaybackException.TYPE_RENDERER || error.errorCode !in DECODER_ERRORS) return false
        val mime = e.rendererFormat?.sampleMimeType
        if (MimeTypes.isAudio(mime) && fallBackFromAudio(reason(error))) return true
        if (response?.decision?.method == "transcode") return false
        val video = DeviceCaps.videoCodec(mime)
        // The server converts to H.264, so ruling that out says nothing new.
        if (video != null && video != "h264" && failedVideo.add(video)) {
            android.util.Log.w("WrenPlayer", "$video didn't decode; asking for it converted")
        } else if (!convertAll) {
            android.util.Log.w("WrenPlayer", "$mime didn't decode; asking for everything converted")
            convertAll = true
        } else {
            return false
        }
        restart()
        return true
    }

    /** What went wrong in the player's own words, with the cause, which says more. */
    private fun reason(error: PlaybackException): String =
        listOfNotNull(error.errorCodeName, error.cause?.let { it.message ?: it.javaClass.simpleName }).joinToString(": ")

    /** ExoPlayer's own messages mean nothing to someone on the couch; the details are in the log. */
    private fun describe(error: PlaybackException): String = when (error.errorCode) {
        in DECODER_ERRORS -> "This device couldn’t play this version. Another one may work."
        in 2000..2999 -> "The stream stopped coming through."
        in 3000..3999 -> "This version couldn’t be read. Another one may work."
        PlaybackException.ERROR_CODE_AUDIO_TRACK_INIT_FAILED, PlaybackException.ERROR_CODE_AUDIO_TRACK_WRITE_FAILED ->
            "The sound couldn’t be played on this device."
        else -> "Something went wrong during playback."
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
        autoJob?.cancel()
        lookJob?.cancel()
        noticeJob?.cancel()
        subtitleNote = null
        notice = null
        looking = false
        autoLanguage = null
        subtitleIsAuto = false
        subtitles = emptyList()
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
        retriedAudio.clear()
        audioIndex = null
        subtitleChosen = false
        subtitleKey = null
        position = 0.0
        ready = 0.0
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

/** A decoder failing or refusing what it was given (4001 to 4005), rather than one taken by another app. */
private val DECODER_ERRORS = PlaybackException.ERROR_CODE_DECODER_INIT_FAILED..PlaybackException.ERROR_CODE_DECODING_FORMAT_UNSUPPORTED

/** Pictures of text (Blu-ray, DVD, broadcast). */
fun isPicture(codec: String?): Boolean = codec in setOf("hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle", "xsub")

/** "en", "eng" and "en-US" are the same language here. */
fun sameLanguage(a: String?, b: String?): Boolean {
    if (a.isNullOrEmpty() || b.isNullOrEmpty()) return false
    fun key(s: String) = runCatching { Locale.forLanguageTag(s.replace('_', '-')).isO3Language }.getOrNull()?.ifEmpty { null } ?: s.lowercase()
    return key(a) == key(b)
}

/**
 * A track's name without what it says twice: files often name a track for its
 * language, which gives "English · English (SDH)".
 */
fun plainTrackName(name: String): String {
    val parts = name.split(" · ")
    return parts.filterIndexed { i, p -> parts.drop(i + 1).none { it.equals(p, true) || it.lowercase().startsWith(p.lowercase() + " ") } }.joinToString(" · ")
}

/** Where the server numbers subtitle-site downloads from. */
const val ONLINE_SUBTITLE_INDEX = 10000
