@file:OptIn(UnstableApi::class)

package com.wrentv.tv.player

import android.view.ViewGroup
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.wrapContentHeight
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.tv.material3.Surface
import androidx.tv.material3.Icon
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.draw.alpha
import androidx.compose.material.icons.rounded.Forward10
import androidx.compose.material.icons.rounded.Replay10
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.unit.Constraints
import coil3.compose.AsyncImage
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.EnterTransition
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.runtime.derivedStateOf
import com.wrentv.tv.ui.slowScreen
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.Language
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.TextFields
import androidx.compose.material.icons.rounded.Timer
import androidx.compose.material.icons.rounded.VideoLibrary
import androidx.compose.material.icons.rounded.FormatListBulleted
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.rounded.ClosedCaption
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.lazy.rememberLazyListState
import com.wrentv.tv.ui.ArtCard
import com.wrentv.tv.ui.ProgressStrip
import androidx.compose.material.icons.rounded.Layers
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.SkipNext
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import com.wrentv.tv.ui.UiSounds
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.languageName
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.launch
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.CueText
import com.wrentv.tv.ui.Menu
import com.wrentv.tv.ui.MenuDivider
import com.wrentv.tv.ui.MenuHeading
import com.wrentv.tv.ui.MenuRow
import com.wrentv.tv.ui.MenuState
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.SubtitleLook
import com.wrentv.tv.ui.SubtitleStyle
import com.wrentv.tv.ui.SubtitleStyleRows
import com.wrentv.tv.ui.SubtitleShiftRows
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Tick
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.cueWords
import com.wrentv.tv.ui.menuAnchor
import com.wrentv.tv.ui.rememberMenu
import com.wrentv.tv.ui.timeLeft
import androidx.compose.animation.expandVertically
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.heightIn
import androidx.compose.ui.draw.blur
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.PillButton
import com.wrentv.tv.ui.PlayTarget
import com.wrentv.tv.ui.RemoteImage
import com.wrentv.tv.ui.Spinner
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.formatClock
import kotlinx.coroutines.android.awaitFrame
import kotlinx.coroutines.delay


/**
 * Full-screen playback. With the controls hidden the remote works the
 * player directly: OK shows the controls on Play (so a second OK pauses),
 * left and right skip 10 seconds, up and down show the controls. Down from
 * the buttons opens the season's episodes beneath them. Back hides the
 * controls, then leaves.
 */
@Composable
fun PlayerScreen(target: PlayTarget) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val context = LocalContext.current
    val c = remember(target) { PlayerController(context, state.api, state.downloads, target, state.scope, matchDisplay = { DisplayMode.match(context, it) }) }
    DisposableEffect(c) {
        c.start()
        onDispose { c.stop() }
    }
    // Play film at a matching refresh rate. The controller does this before it plays when
    // the server says the rate; this covers the rest, like downloads. Give the TV back its own mode on the way out.
    LaunchedEffect(c.frameRate) { DisplayMode.apply(context, c.frameRate) }
    DisposableEffect(Unit) { onDispose { DisplayMode.apply(context, 0f) } }
    DisposableEffect(Unit) {
        UiSounds.muted = true
        ThemeMusic.stop()
        onDispose { UiSounds.muted = false }
    }
    LaunchedEffect(c.closeRequested) { if (c.closeRequested) nav.back() }

    var controls by remember { mutableStateOf(false) }
    val menus = remember { PlayerMenus() }
    val menuOpen = menus.anyOpen
    var stats by remember { mutableStateOf(false) }
    // The row of episodes under the timeline.
    var shelf by remember { mutableStateOf(false) }
    // Bumped on every key press so the controls stay up while in use.
    var touched by remember { mutableIntStateOf(0) }
    val root = remember { FocusRequester() }
    val playButton = remember { FocusRequester() }
    val seekBar = remember { FocusRequester() }
    // Controls opened by left/right land on the seek bar instead of Play.
    var toSeek by remember { mutableStateOf(false) }
    // The OK that opened the controls: its release would click whatever
    // button focus just moved to (TV buttons click on release), so it's eaten.
    var eatOkUp by remember { mutableStateOf(false) }

    fun show() { controls = true; touched++ }

    // The jump happens a moment after the last press, so holding left or right
    // moves the preview rather than stuttering through every point on the way.
    LaunchedEffect(c.scrub) {
        if (c.scrub == null) return@LaunchedEffect
        delay(800)
        c.commitScrub()
    }

    // Resuming hides the controls sooner; any later press goes back to the usual wait.
    // The press clears it before the resume sets it, so these two stay in this order.
    var resumed by remember { mutableStateOf(false) }
    var wasPaused by remember { mutableStateOf(c.paused) }
    LaunchedEffect(touched) { resumed = false }
    LaunchedEffect(c.paused) {
        if (wasPaused && !c.paused) resumed = true
        wasPaused = c.paused
    }

    LaunchedEffect(controls, touched, c.paused, menuOpen, shelf, resumed) {
        if (controls && !menuOpen && !shelf && !c.paused) {
            delay(if (resumed) 3000 else 5000)
            controls = false
        }
    }
    LaunchedEffect(controls) { if (!controls) shelf = false }
    // Closing the row hands focus back to its button.
    val episodesButton = remember { FocusRequester() }
    LaunchedEffect(shelf) {
        if (shelf || !controls) return@LaunchedEffect
        awaitFrame()
        runCatching { episodesButton.requestFocus() }
    }
    // The next episode's card during the credits: it waits, and has the remote while the controls are away.
    val credits = c.skip == PlayerController.Skip.Credits && c.nextEpisode != null && c.upNext == null
    LaunchedEffect(controls, c.phase, c.upNext, credits) {
        awaitFrame()
        if (c.upNext != null || c.phase is PlayerController.Phase.Failed || (credits && !controls)) return@LaunchedEffect
        runCatching { if (controls) (if (toSeek) seekBar else playButton).requestFocus() else root.requestFocus() }
        toSeek = false
    }

    BackHandler {
        when {
            c.scrub != null -> c.cancelScrub()
            shelf -> shelf = false
            controls -> controls = false
            credits -> c.dismissCredits()
            else -> nav.back()
        }
    }

    Box(
        Modifier.fillMaxSize().background(Color.Black)
            .onPreviewKeyEvent { e ->
                if (e.type == KeyEventType.KeyUp && e.key.isOk()) {
                    val eat = eatOkUp
                    eatOkUp = false
                    return@onPreviewKeyEvent eat
                }
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                touched++
                // The remote's play/pause works whatever has focus, controls up or not.
                val media = when (e.key) {
                    Key.MediaPlayPause -> true
                    Key.MediaPlay -> c.paused
                    Key.MediaPause -> !c.paused
                    else -> return@onPreviewKeyEvent false
                }
                if (c.upNext != null) return@onPreviewKeyEvent false
                if (media) c.togglePause()
                show()
                true
            }
            .focusRequester(root)
            .focusable()
            .onKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown || controls || c.upNext != null || c.phase is PlayerController.Phase.Failed) return@onKeyEvent false
                when (e.key) {
                    Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> {
                        eatOkUp = true
                        when (c.skip) {
                            PlayerController.Skip.Recap -> c.skipRecap()
                            PlayerController.Skip.Intro -> c.skipIntro()
                            PlayerController.Skip.Credits -> c.skipCredits()
                            // Opens the controls on Play; a second OK pauses.
                            null -> show()
                        }
                        true
                    }
                    Key.DirectionLeft, Key.MediaRewind, Key.DirectionRight, Key.MediaFastForward -> {
                        val dir = if (e.key == Key.DirectionLeft || e.key == Key.MediaRewind) -1 else 1
                        c.scrubBy(dir, e.nativeKeyEvent.repeatCount)
                        toSeek = true
                        show()
                        true
                    }
                    Key.DirectionUp, Key.DirectionDown, Key.Menu -> { show(); true }
                    else -> false
                }
            },
    ) {
        AndroidView(
            factory = { ctx ->
                PlayerView(ctx).apply {
                    layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
                    useController = false
                    keepScreenOn = true
                    resizeMode = AspectRatioFrameLayout.RESIZE_MODE_FIT
                    setShowBuffering(PlayerView.SHOW_BUFFERING_NEVER)
                    isFocusable = false
                    player = c.player
                }
            },
            // Only pictures of text are left to it; the app draws words itself. Size and height are all that change a picture.
            update = {
                val look = SubtitleLook.style
                it.subtitleView?.apply {
                    visibility = if (c.cue == null) android.view.View.VISIBLE else android.view.View.INVISIBLE
                    pivotX = width / 2f
                    pivotY = height.toFloat()
                    scaleX = look.size
                    scaleY = look.size
                    translationY = -(look.raised + if (controls) 0.16f else 0f) * height
                }
            },
            modifier = Modifier.fillMaxSize(),
        )

        val playing = c.phase == PlayerController.Phase.Playing
        val appear = if (slowScreen()) EnterTransition.None else fadeIn()
        AnimatedVisibility(controls && playing && c.upNext == null, enter = appear, exit = fadeOut()) { Scrims(shelf) }

        // A line of subtitles, clear of what's under it.
        val room = when { !controls -> if (credits) 236.dp else 40.dp; shelf -> 352.dp; else -> 136.dp }
        val look = SubtitleLook.style
        val line = c.cue?.let { text -> remember(text) { cueWords(text) } }
            ?: if (c.stylingSubtitles && !c.picturesOn) AnnotatedString("This is how subtitles will look") else null
        if (line != null && playing) BoxWithConstraints(Modifier.fillMaxSize(), contentAlignment = Alignment.BottomCenter) {
            CueText(line, look, maxHeight, Modifier.padding(bottom = look.bottom(40.dp, if (controls || credits) room else 0.dp, maxHeight)))
        }
        if (playing) Note(c, room + if (line != null) 62.dp else 0.dp)

        when (val phase = c.phase) {
            PlayerController.Phase.Loading -> Waiting(c, "Preparing…")
            is PlayerController.Phase.Pending -> Waiting(c, phase.message)
            is PlayerController.Phase.Failed -> Failed(c, phase.message)
            else -> if (c.buffering) Center { Spinner() }
        }

        // The skip button shows on its own while the controls are hidden; OK takes it.
        val skip = c.skip.takeIf { !credits }
        AnimatedVisibility(skip != null && !controls && c.upNext == null, Modifier.align(Alignment.BottomEnd).padding(48.dp), enter = fadeIn(), exit = fadeOut()) {
            val kind = com.wrentv.tv.ui.holdLast(skip)
            SkipPill(skipText(kind))
        }
        val next = c.nextEpisode
        AnimatedVisibility(credits && playing && !shelf, Modifier.align(Alignment.BottomEnd).padding(end = 48.dp, bottom = if (controls) 132.dp else 40.dp), enter = fadeIn(), exit = fadeOut()) {
            if (next != null) NextCard(next, counts = false, takesFocus = !controls, play = { c.skipCredits() }, stay = { c.dismissCredits() })
        }

        AnimatedVisibility(controls && c.upNext == null && playing, enter = appear, exit = fadeOut()) {
            Controls(c, menus, playButton, seekBar, episodesButton, shelf, { shelf = it && c.episode != null }, stats, { stats = !stats }) {
                when (c.skip) {
                    PlayerController.Skip.Recap -> c.skipRecap()
                    PlayerController.Skip.Intro -> c.skipIntro()
                    PlayerController.Skip.Credits -> c.skipCredits()
                    null -> {}
                }
            }
        }

        if (stats && playing) Stats(c, Modifier.align(Alignment.TopEnd).padding(top = 84.dp, end = 48.dp))

        c.upNext?.let { up ->
            Scrims(false)
            Box(Modifier.align(Alignment.BottomEnd).padding(48.dp)) {
                // The episode is over: the next one starts by itself after a countdown.
                NextCard(up, counts = true, takesFocus = true, play = { c.playNext() }, stay = { nav.back() })
            }
        }
    }
}

/** What's happening with subtitles or versions, over the picture for a moment. */
@Composable
private fun BoxScope.Note(c: PlayerController, bottom: Dp) {
    val sub = c.subtitleNote
    val text = sub?.text ?: c.notice
    AnimatedVisibility(text != null, Modifier.align(Alignment.BottomCenter).padding(bottom = bottom), enter = fadeIn(), exit = fadeOut()) {
        val said = com.wrentv.tv.ui.holdLast(text) ?: ""
        Row(Modifier.background(Wren.surfaceHigh.copy(alpha = 0.94f), CircleShape).border(1.dp, Color.White.copy(alpha = 0.1f), CircleShape).padding(horizontal = 18.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            if (sub?.done == true) Tick(18.dp, Wren.good) else if (sub?.busy ?: c.looking) WrenSpinner(size = 16.dp)
            Words(said, 15.sp, weight = FontWeight.Medium)
        }
    }
}

/** Darkens the picture behind the controls. Pure black: the app's own ground would light up the bars around the picture. */
@Composable
internal fun Scrims(more: Boolean) {
    val from by animateFloatAsState(if (more) 0.3f else 0.6f, label = "scrim")
    Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.85f), 0.22f to Color.Black.copy(alpha = 0f), from to Color.Black.copy(alpha = 0f), 1f to Color.Black.copy(alpha = 0.92f))))
}

/** The menus over the bar, which hold it up while they're open. */
private class PlayerMenus {
    val chapters = MenuState()
    val audio = MenuState()
    val subtitles = MenuState()
    val versions = MenuState()
    val anyOpen get() = chapters.open || audio.open || subtitles.open || versions.open
}

@Composable
private fun Controls(
    c: PlayerController, menus: PlayerMenus, playButton: FocusRequester, seekBar: FocusRequester, episodesButton: FocusRequester,
    shelf: Boolean, onShelf: (Boolean) -> Unit, stats: Boolean, onStats: () -> Unit, onSkip: () -> Unit,
) {
    Box(Modifier.fillMaxSize()) {
        Column(Modifier.padding(horizontal = 48.dp, vertical = 30.dp)) {
            Text(c.title, style = MaterialTheme.typography.headlineSmall, color = Wren.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
            c.subtitle?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = Wren.text.copy(alpha = 0.75f), maxLines = 1) }
        }
        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(bottom = 26.dp)) {
            // The next episode has a card of its own.
            if (c.skip != null && !(c.skip == PlayerController.Skip.Credits && c.nextEpisode != null)) {
                Box(Modifier.fillMaxWidth().padding(horizontal = 48.dp).padding(bottom = 8.dp), contentAlignment = Alignment.CenterEnd) { Capsule(skipText(c.skip), onSkip, primary = true) }
            }
            SeekBar(c, Modifier.focusRequester(seekBar))
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 48.dp).padding(top = 4.dp).onKeyEvent {
                    if (it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown && c.episode != null && !shelf) { onShelf(true); true } else false
                },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Times(c, Modifier.weight(1f))
                // Play stays in the middle of the picture, whatever is on either side of it.
                Row(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
                    PlayerButton(Icons.Rounded.Replay10, "Back 10 seconds", { c.seekBy(-10.0) })
                    PlayerButton(if (c.paused) Icons.Rounded.PlayArrow else Icons.Rounded.Pause, if (c.paused) "Play" else "Pause", { c.togglePause() }, Modifier.focusRequester(playButton), big = true)
                    PlayerButton(Icons.Rounded.Forward10, "Forward 10 seconds", { c.seekBy(10.0) })
                }
                Row(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(2.dp, Alignment.End), verticalAlignment = Alignment.CenterVertically) {
                    if (c.episode != null) PlayerButton(Icons.Rounded.VideoLibrary, "Episodes", { onShelf(!shelf) }, Modifier.focusRequester(episodesButton), on = shelf)
                    if (c.chapters.size > 1) {
                        PlayerButton(Icons.Rounded.FormatListBulleted, "Chapters", { menus.chapters.open = true }, Modifier.menuAnchor(menus.chapters))
                        ChaptersMenu(c, menus.chapters)
                    }
                    if (c.audioOptions.isNotEmpty()) {
                        PlayerButton(Icons.Rounded.GraphicEq, "Audio", { menus.audio.open = true }, Modifier.menuAnchor(menus.audio))
                        AudioMenu(c, menus.audio)
                    }
                    if (c.subtitleChoices.isNotEmpty() || c.onlineSubtitles) {
                        PlayerButton(Icons.Rounded.ClosedCaption, "Subtitles", { menus.subtitles.open = true }, Modifier.menuAnchor(menus.subtitles))
                        SubtitlesMenu(c, menus.subtitles)
                    }
                    if (!c.isOffline) {
                        PlayerButton(Icons.Rounded.Layers, "Version", { c.refreshVersions(); menus.versions.open = true }, Modifier.menuAnchor(menus.versions))
                        VersionsMenu(c, menus.versions)
                    }
                    PlayerButton(Icons.Rounded.Info, "Stats", onStats, on = stats)
                }
            }
            AnimatedVisibility(shelf, enter = expandVertically() + fadeIn(), exit = shrinkVertically() + fadeOut()) { EpisodeShelf(c, onClose = { onShelf(false) }) }
        }
    }
}

/** How far in it is, and how long is left. On its own, and by the second, so the clock doesn't redraw the whole bar. */
@Composable
private fun Times(c: PlayerController, modifier: Modifier) {
    val at by remember(c) { derivedStateOf { formatClock(c.scrub ?: c.position) } }
    val left by remember(c) { derivedStateOf { if (c.duration > 0) "−" + formatClock((c.duration - (c.scrub ?: c.position)).coerceAtLeast(0.0)) else null } }
    val style = MaterialTheme.typography.titleSmall.copy(fontFeatureSettings = "tnum")
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
        Text(at, style = style, color = Wren.text)
        left?.let { Text(it, style = style, color = Wren.text.copy(alpha = 0.6f)) }
    }
}

// Its menus

@Composable
private fun ChaptersMenu(c: PlayerController, m: MenuState) = Menu(m, above = true, minWidth = 270.dp) {
    val now by remember(c) { derivedStateOf { c.currentChapter } }
    c.chapters.forEachIndexed { i, ch ->
        MenuRow(ch.title.ifEmpty { "Chapter ${i + 1}" }, { m.open = false; c.seekTo(ch.start) }, selected = now == ch, trailing = formatClock(ch.start))
    }
}

@Composable
private fun AudioMenu(c: PlayerController, m: MenuState) = Menu(m, above = true, minWidth = 240.dp) {
    MenuHeading("Audio")
    c.audioOptions.forEach { a -> MenuRow(a.label, { m.open = false; c.selectAudio(a.key) }, selected = c.audioOptions.size == 1 || a.key == c.audioKey) }
}

@Composable
private fun VersionsMenu(c: PlayerController, m: MenuState) = Menu(m, above = true, minWidth = 290.dp) {
    MenuHeading("Version")
    c.versions.forEach { v -> MenuRow(v.label.ifEmpty { if (v.height > 0) "${v.height}p" else "Version" }, { m.open = false; c.selectVersion(v.id) }, selected = v.id == c.fileId) }
    if (c.versions.isEmpty()) MenuRow("The best one for this TV", { m.open = false }, selected = true)
    MenuDivider()
    MenuHeading("Trouble playing?")
    MenuRow("Try another version", { m.open = false; c.tryAnotherVersion() }, detail = "Keeps your place", icon = Icons.Rounded.Layers)
    MenuRow(if (c.looking) "Looking for new versions…" else "Look for new versions", { m.open = false; c.lookForVersions() }, detail = "Searches while this keeps playing",
        icon = Icons.Rounded.Refresh, spinning = c.looking)
}

/** Subtitles in the viewer's language first, then the rest. */
@Composable
private fun SubtitlesMenu(c: PlayerController, m: MenuState) {
    var page by remember(m.open) { mutableStateOf("") }
    // Back goes to the list first, as it does anywhere else.
    if (!m.open) return
    Menu(m, above = true, width = when (page) { "style" -> 400.dp; "timing" -> 460.dp; else -> null }, minWidth = 290.dp) {
        if (page.isNotEmpty()) BackHandler { page = "" }
        androidx.compose.runtime.key(page) {
            Column {
                when (page) {
                    "style" -> {
                        DisposableEffect(Unit) {
                            c.stylingSubtitles = true
                            onDispose { c.stylingSubtitles = false }
                        }
                        MenuRow("Subtitle style", { page = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft, first = true)
                        MenuDivider()
                        if (c.picturesOn) Words("The subtitles on now are pictures, so only size and height change them.", 12.5.sp, Modifier.padding(horizontal = 12.dp, vertical = 4.dp), color = Wren.secondary)
                        SubtitleStyleRows()
                    }
                    "timing" -> {
                        MenuRow("Subtitle timing", { page = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft, first = true)
                        MenuDivider()
                        SubtitleShiftRows(c.subtitleShift, c::moveSubtitles)
                        if (c.subtitleShift != 0.0) MenuRow("Reset", { c.moveSubtitles(-c.subtitleShift) })
                    }
                    "languages" -> {
                        MenuRow("More languages", { page = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft, first = true)
                        MenuDivider()
                        c.subtitleChoices.filter { !sameLanguage(it.language, c.viewerLanguage) }.forEach { SubtitleRow(c, m, it) }
                    }
                    else -> SubtitleList(c, m) { page = it }
                }
            }
        }
    }
}

@Composable
private fun SubtitleRow(c: PlayerController, m: MenuState, s: SubtitleChoice) =
    MenuRow(s.title, { m.open = false; c.selectSubtitle(s.key) }, detail = s.detail, selected = s.key == c.subtitleKey)

@Composable
private fun SubtitleList(c: PlayerController, m: MenuState, open: (String) -> Unit) {
    val mine = c.viewerLanguage
    val name = languageName(mine) ?: mine
    val all = c.subtitleChoices
    val (first, rest) = all.partition { sameLanguage(it.language, mine) }
    // Why these come first.
    MenuHeading("Subtitles", "Default: $name")
    first.forEach { SubtitleRow(c, m, it) }
    if (first.all { it.forced } && c.onlineSubtitles) {
        val finding = c.autoLanguage != null && c.subtitleNote?.busy == true
        MenuRow(name, { m.open = false; c.findSubtitles(mine) }, detail = if (finding) "Finding the best match…" else "Finds the best match online", selected = false, spinning = finding)
    }
    // One in another language is here too while it's on.
    rest.filter { it.key == c.subtitleKey }.forEach { SubtitleRow(c, m, it) }
    MenuRow("Off", { m.open = false; c.selectSubtitle(null) }, selected = c.subtitleKey == null)
    MenuDivider()
    if (c.canSwapSubtitles) MenuRow("Wrong subtitles? Try another", { m.open = false; c.wrongSubtitles() }, icon = Icons.Rounded.SwapHoriz)
    if (c.canMoveSubtitles) MenuRow("Subtitle timing", { open("timing") }, icon = Icons.Rounded.Timer, trailing = if (c.subtitleShift == 0.0) "›" else "Moved  ›")
    MenuRow("Subtitle style", { open("style") }, icon = Icons.Rounded.TextFields, trailing = "›")
    if (rest.isNotEmpty()) MenuRow("More languages", { open("languages") }, icon = Icons.Rounded.Language, trailing = "${rest.size}  ›")
}

/** How the title is playing, refreshed every second while it shows. */
@Composable
private fun Stats(c: PlayerController, modifier: Modifier = Modifier) {
    var rows by remember { mutableStateOf(c.stats()) }
    LaunchedEffect(c) {
        while (true) {
            rows = c.stats()
            delay(1000)
        }
    }
    Column(
        modifier.width(400.dp).background(Color(0xF21B1820), RoundedCornerShape(16.dp)).border(1.dp, Color.White.copy(alpha = 0.09f), RoundedCornerShape(16.dp)).padding(horizontal = 18.dp, vertical = 14.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        Text("Stats", style = MaterialTheme.typography.titleLarge.copy(fontSize = 16.sp), color = Wren.text, modifier = Modifier.padding(bottom = 3.dp))
        rows.forEach { (k, v) ->
            Row {
                Text(k, style = MaterialTheme.typography.bodySmall, color = Wren.secondary, modifier = Modifier.width(112.dp))
                Text(v, style = MaterialTheme.typography.bodySmall, color = Wren.text)
            }
        }
    }
}

/**
 * The season's episodes in a row under the buttons, opened with down. Up
 * goes to the season's name, then back to the buttons, which closes the row.
 */
@Composable
private fun EpisodeShelf(c: PlayerController, onClose: () -> Unit) {
    val ep = c.episode ?: return
    var seasons by remember { mutableStateOf<List<Item>>(emptyList()) }
    var seasonId by remember { mutableStateOf(ep.parentId) }
    var episodes by remember { mutableStateOf<List<Item>?>(null) }
    val current = remember { FocusRequester() }
    val list = rememberLazyListState()
    // Closes once focus has been in the row and left it, unless it's for the season menu.
    var entered by remember { mutableStateOf(false) }
    val menu = rememberMenu()
    LaunchedEffect(ep.showId) {
        seasons = ep.showId?.let { runCatching { c.children(it) }.getOrNull() }.orEmpty().sortedBy { it.seasonNumber }
    }
    LaunchedEffect(seasonId) {
        val fresh = seasonId?.let { runCatching { c.children(it) }.getOrNull() }.orEmpty().sortedBy { it.episodeNumber }
        val first = episodes == null
        episodes = fresh
        list.scrollToItem(fresh.indexOfFirst { it.id == c.itemId }.coerceAtLeast(0))
        // Opening lands on what's playing; switching season stays on its name.
        if (first) {
            awaitFrame()
            runCatching { current.requestFocus() }
        }
    }
    Column(Modifier.fillMaxWidth().padding(top = 12.dp).onFocusChanged { if (it.hasFocus) entered = true else if (entered && !menu.open) onClose() }) {
        val season = seasons.firstOrNull { it.id == seasonId }
        Row(Modifier.padding(horizontal = 44.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            if (seasons.size > 1) {
                com.wrentv.tv.ui.SeasonName(season?.displayTitle ?: "Season", { menu.open = true }, Modifier.menuAnchor(menu))
                Menu(menu, above = true) { seasons.forEach { s -> MenuRow(s.displayTitle, { menu.open = false; seasonId = s.id }, selected = s.id == seasonId, trailing = s.childCount?.toString()) } }
            } else Text(season?.displayTitle ?: "Episodes", style = MaterialTheme.typography.titleLarge, color = Wren.text, modifier = Modifier.padding(horizontal = 4.dp))
            episodes?.let { Text("${it.size} episode${if (it.size == 1) "" else "s"}", style = MaterialTheme.typography.bodySmall, color = Wren.secondary) }
        }
        val eps = episodes
        if (eps == null) {
            Box(Modifier.fillMaxWidth().height(EpisodeCardHeight + 24.dp), contentAlignment = Alignment.Center) { Spinner() }
            return@Column
        }
        val focusAt = eps.indexOfFirst { it.id == c.itemId }.coerceAtLeast(0)
        LazyRow(Modifier.height(EpisodeCardHeight + 24.dp), state = list, horizontalArrangement = Arrangement.spacedBy(16.dp), contentPadding = PaddingValues(horizontal = 48.dp, vertical = 12.dp)) {
            itemsIndexed(eps, key = { _, e -> e.id }) { i, e ->
                com.wrentv.tv.ui.EpisodeCard(e, { if (e.id != c.itemId) c.playEpisode(e); onClose() }, if (i == focusAt) Modifier.focusRequester(current) else Modifier,
                    width = EpisodeCardWidth, tag = if (e.id == c.itemId) "Playing" else null, compact = true)
            }
        }
    }
}

private val EpisodeCardWidth = 200.dp
private val EpisodeCardHeight = 160.dp

/** An icon on the bar, cream while the remote is on it, with its name over it. Play is always cream, and has a ring instead. */
@Composable
internal fun PlayerButton(icon: ImageVector, label: String, onClick: () -> Unit, modifier: Modifier = Modifier, big: Boolean = false, on: Boolean = false) {
    var focused by remember { mutableStateOf(false) }
    val tip by animateFloatAsState(if (focused) 1f else 0f, if (slowScreen()) snap() else spring(), label = "tip")
    val size = if (big) 54.dp else 44.dp
    Box(Modifier.size(if (big) 64.dp else 44.dp), contentAlignment = Alignment.Center) {
        Press(onClick, modifier.onFocusChanged { focused = it.hasFocus }, label = label, ring = false, grow = 1.06f) { f ->
            Box(Modifier.size(if (big) 64.dp else 44.dp).then(if (big && f) Modifier.border(3.dp, Wren.cream, CircleShape) else Modifier), contentAlignment = Alignment.Center) {
                val ground = if (big || f) Wren.cream else if (on) Wren.ember.copy(alpha = 0.22f) else Color.Transparent
                Box(Modifier.size(size).background(ground, CircleShape), contentAlignment = Alignment.Center) {
                    Symbol(icon, if (big) 32.dp else 24.dp, if (big || f) Wren.ink else if (on) Wren.emberText else Wren.cream)
                }
            }
        }
        // Takes no room, so the buttons stay evenly spaced, and stays inside the screen's edge.
        if (tip > 0f) Text(
            label, style = MaterialTheme.typography.labelMedium, color = Wren.text, maxLines = 1,
            modifier = Modifier.align(Alignment.TopCenter)
                .layout { m, _ ->
                    val p = m.measure(Constraints())
                    layout(0, 0) { p.place(-p.width / 2, -p.height - (if (big) 2.dp else 8.dp).roundToPx()) }
                }
                .alpha(tip).background(Wren.raisedHigh, RoundedCornerShape(7.dp)).padding(horizontal = 9.dp, vertical = 4.dp),
        )
    }
}

/**
 * The timeline. Focused, left and right move a preview of where you'll land
 * (10 seconds a tap, faster while held); OK jumps there at once.
 */
@Composable
private fun SeekBar(c: PlayerController, modifier: Modifier = Modifier) {
    var focused by remember { mutableStateOf(false) }
    val at = c.scrub
    val length = c.duration
    fun part(t: Double) = if (length > 0) (t / length).toFloat().coerceIn(0f, 1f) else 0f
    val live by animateFloatAsState(if (focused) 1f else 0f, if (slowScreen()) snap() else spring(), label = "timeline")
    BoxWithConstraints(Modifier.fillMaxWidth().padding(horizontal = 48.dp)) {
        val barWidth = maxWidth
        androidx.compose.foundation.Canvas(
            modifier.fillMaxWidth().height(24.dp)
                .onFocusChanged { focused = it.isFocused }
                .onKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onKeyEvent false
                    when (e.key) {
                        Key.DirectionLeft, Key.MediaRewind -> { c.scrubBy(-1, e.nativeKeyEvent.repeatCount); true }
                        Key.DirectionRight, Key.MediaFastForward -> { c.scrubBy(1, e.nativeKeyEvent.repeatCount); true }
                        Key.DirectionCenter, Key.Enter -> { if (c.scrub != null) c.commitScrub() else c.togglePause(); true }
                        else -> false
                    }
                }
                .focusable(),
        ) {
            // Read while drawing, so time passing only redraws the line.
            val fraction = part(at ?: c.position)
            val h = (4 + 3 * live).dp.toPx()
            val top = (size.height - h) / 2
            fun x(t: Double) = (t / length).toFloat().coerceIn(0f, 1f) * size.width
            val track = androidx.compose.ui.graphics.Path().apply { addRoundRect(androidx.compose.ui.geometry.RoundRect(0f, top, size.width, top + h, androidx.compose.ui.geometry.CornerRadius(h / 2))) }
            clipPath(track) {
                fun bar(from: Float, to: Float, color: Color) = drawRect(color, androidx.compose.ui.geometry.Offset(from, top), androidx.compose.ui.geometry.Size((to - from).coerceAtLeast(0f), h))
                bar(0f, size.width, Wren.cream.copy(alpha = 0.25f))
                if (length > 0) {
                    // What's ready to play.
                    bar(0f, x(c.ready), Wren.cream.copy(alpha = 0.32f))
                    listOfNotNull(c.markers.recap, c.markers.intro, c.markers.credits).forEach { bar(x(it.start), maxOf(x(it.end), x(it.start) + 2f), Wren.ember.copy(alpha = 0.4f)) }
                    bar(0f, size.width * fraction, Wren.ember)
                    c.chapters.filter { it.start > 0.5 }.forEach { bar(x(it.start) - 1.dp.toPx(), x(it.start) + 1.dp.toPx(), Wren.background.copy(alpha = 0.7f)) }
                }
            }
            val r = 8.dp.toPx() * live
            if (r > 0) drawCircle(Wren.cream, r, androidx.compose.ui.geometry.Offset((size.width * fraction).coerceIn(r, size.width - r), size.height / 2))
        }
        if (at != null) {
            // Rides above the bar at the scrub point, kept on screen at the ends.
            val w = PreviewWidth
            val x = (barWidth * part(at) - w / 2).coerceIn(0.dp, (barWidth - w).coerceAtLeast(0.dp))
            // Takes no height: it hangs above the bar.
            Box(Modifier.offset(x = x).height(0.dp).wrapContentHeight(Alignment.Bottom, unbounded = true)) {
                ScrubPreview(c.thumbUrl(at), at, c.chapters.lastOrNull { it.start <= at + 0.01 }?.title.orEmpty(), Modifier.padding(bottom = 6.dp))
            }
        }
    }
}

private val PreviewWidth = 256.dp
private val PreviewHeight = 144.dp

/** The frame at the scrub point. The last frame stays up until the next arrives, so holding a direction doesn't flicker. */
@Composable
private fun ScrubPreview(url: String?, seconds: Double, chapter: String, modifier: Modifier = Modifier) {
    var shown by remember { mutableStateOf<String?>(null) }
    Column(modifier.width(PreviewWidth), horizontalAlignment = Alignment.CenterHorizontally) {
        if (url != null) {
            Box(Modifier.size(PreviewWidth, PreviewHeight).clip(RoundedCornerShape(10.dp)).background(Color.Black)
                .border(2.dp, Wren.cream, RoundedCornerShape(10.dp))) {
                AsyncImage(model = shown, contentDescription = null, contentScale = ContentScale.Fit, modifier = Modifier.fillMaxSize())
                AsyncImage(model = url, contentDescription = null, contentScale = ContentScale.Fit, modifier = Modifier.fillMaxSize(),
                    onSuccess = { shown = url })
            }
        }
        Column(Modifier.padding(top = 8.dp).background(Wren.surfaceHigh.copy(alpha = 0.96f), RoundedCornerShape(8.dp)).padding(horizontal = 11.dp, vertical = 5.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Text(formatClock(seconds), style = MaterialTheme.typography.titleSmall, color = Wren.text)
            if (chapter.isNotEmpty()) Text(chapter, style = MaterialTheme.typography.bodySmall, color = Wren.secondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

private fun skipText(skip: PlayerController.Skip?): String = when (skip) {
    PlayerController.Skip.Recap -> "Skip recap"
    PlayerController.Skip.Intro -> "Skip intro"
    PlayerController.Skip.Credits -> "Skip credits"
    null -> ""
}

/** Shown without the controls, where OK takes it. */
@Composable
private fun SkipPill(text: String) {
    Row(Modifier.background(Wren.cream, CircleShape).padding(horizontal = 24.dp, vertical = 11.dp), verticalAlignment = Alignment.CenterVertically) {
        Words(text, 16.sp, weight = FontWeight.SemiBold, color = Wren.ink)
        Words("  ·  OK", 14.sp, color = Wren.ink.copy(alpha = 0.55f))
    }
}

/** Up next: during the credits it waits; once the episode is over it [counts] down and plays. */
@Composable
private fun NextCard(next: Item, counts: Boolean, takesFocus: Boolean, play: () -> Unit, stay: () -> Unit) {
    val state = LocalAppState.current
    val button = remember { FocusRequester() }
    LaunchedEffect(next.id, takesFocus) { if (takesFocus) { awaitFrame(); runCatching { button.requestFocus() } } }
    var left by remember(next.id) { mutableIntStateOf(10) }
    LaunchedEffect(next.id) {
        if (!counts) return@LaunchedEffect
        while (left > 0) {
            delay(1000)
            left--
        }
        play()
    }
    val shape = RoundedCornerShape(18.dp)
    Row(Modifier.width(510.dp).background(Color(0xF51B1820), shape).border(1.dp, Color.White.copy(alpha = 0.09f), shape).padding(16.dp),
        horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
        RemoteImage(state.api?.imageUrl(next.stillPath ?: next.backdropPath, "w500"), Modifier.size(196.dp, 110.dp).clip(RoundedCornerShape(11.dp)))
        Column {
            Words("Up next", 13.sp, weight = FontWeight.SemiBold, color = Wren.emberText)
            Words(next.title, 18.sp, Modifier.padding(top = 3.dp), heading = true, lines = 2)
            Words(next.episodeLabel, 13.sp, Modifier.padding(top = 2.dp), color = Wren.secondary)
            Row(Modifier.padding(top = 10.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Capsule(if (counts) "Play in $left" else "Play", play, Modifier.focusRequester(button), primary = true, icon = Icons.Rounded.PlayArrow, height = 38.dp)
                Capsule(if (counts) "Not now" else "Watch credits", stay, height = 38.dp)
            }
        }
    }
}

@Composable
private fun Waiting(c: PlayerController, text: String) {
    Center {
        Spinner()
        Words(text, 16.sp, Modifier.padding(top = 18.dp).widthIn(max = 480.dp), color = Wren.secondary, align = TextAlign.Center)
    }
    Column(Modifier.padding(horizontal = 48.dp, vertical = 30.dp)) {
        Text(c.title, style = MaterialTheme.typography.headlineSmall, color = Wren.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
        c.subtitle?.let { Text(it, style = MaterialTheme.typography.bodyMedium, color = Wren.text.copy(alpha = 0.75f), maxLines = 1) }
    }
}

@Composable
private fun Failed(c: PlayerController, why: String) {
    val state = LocalAppState.current
    val fr = remember { FocusRequester() }
    LaunchedEffect(why) { awaitFrame(); runCatching { fr.requestFocus() } }
    val art = c.episode?.let { it.backdropPath ?: it.stillPath }
    if (art != null) Box(Modifier.fillMaxSize().alpha(0.25f)) { RemoteImage(state.api?.imageUrl(art, "w1280"), Modifier.fillMaxSize().blur(24.dp)) }
    Center {
        Words("Can’t play this right now", 28.sp, heading = true, align = TextAlign.Center)
        Words(why, 16.sp, Modifier.padding(top = 10.dp).widthIn(max = 560.dp), color = Wren.secondary, align = TextAlign.Center)
        Row(Modifier.padding(top = 24.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Capsule("Try again", { c.retry() }, Modifier.focusRequester(fr), primary = true, icon = Icons.Rounded.Refresh)
            if (!c.isOffline) {
                Capsule("Try another version", { c.tryAnotherVersion() })
                Capsule(if (c.looking) "Looking…" else "Look for new versions", { c.lookForVersions() })
            }
        }
        Words(c.notice ?: " ", 14.sp, Modifier.padding(top = 14.dp), color = Wren.secondary)
    }
}

@Composable
internal fun Center(content: @Composable () -> Unit) {
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        Column(horizontalAlignment = Alignment.CenterHorizontally) { content() }
    }
}

internal fun Key.isOk() = this == Key.DirectionCenter || this == Key.Enter || this == Key.NumPadEnter
