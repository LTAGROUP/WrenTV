package com.wrentv.phone.player

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.horizontalDrag
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.wrapContentSize
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.FormatListBulleted
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.outlined.ClosedCaption
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Layers
import androidx.compose.material.icons.outlined.VideoLibrary
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Forward10
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Language
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Replay10
import androidx.compose.material.icons.rounded.SwapHoriz
import androidx.compose.material.icons.rounded.TextFields
import androidx.compose.material.icons.rounded.Timer
import androidx.compose.material.icons.rounded.WarningAmber
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.RoundRect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.phone.ui.EpisodeCard
import com.wrentv.phone.ui.LocalAppState
import com.wrentv.phone.ui.LocalNavigator
import com.wrentv.phone.ui.MenuButton
import com.wrentv.phone.ui.MenuDivider
import com.wrentv.phone.ui.MenuGround
import com.wrentv.phone.ui.MenuHeading
import com.wrentv.phone.ui.MenuRow
import com.wrentv.phone.ui.RemoteImage
import com.wrentv.phone.ui.RoundButton
import com.wrentv.phone.ui.Wren
import com.wrentv.phone.ui.formatClock
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.languageName
import com.wrentv.tv.ui.PlayTarget
import com.wrentv.tv.player.PlayerController
import com.wrentv.tv.player.PlayerController.Skip
import com.wrentv.tv.player.SubtitleChoice
import com.wrentv.tv.player.sameLanguage
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.CueText
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.SubtitleLook
import com.wrentv.tv.ui.SubtitleStyleRows
import com.wrentv.tv.ui.SubtitleShiftRows
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.cueWords
import com.wrentv.tv.ui.holdLast
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private enum class PlayerMenu { Chapters, Audio, Subtitles, Versions }

/** A film or episode, full screen, whichever way the device is held. */
@Composable
fun PlayerScreen(target: PlayTarget) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val context = LocalContext.current
    val c = remember(target) { PlayerController(context, state.api, state.downloads, target, state.scope) }
    DisposableEffect(c) {
        c.start()
        onDispose {
            c.stop()
            // Let the server hear where it stopped before the pages ask.
            state.scope.launch { delay(600); state.refreshTick++ }
        }
    }
    val close = { nav.playing = null }
    LaunchedEffect(c.closeRequested) { if (c.closeRequested) close() }

    var up by remember { mutableStateOf(true) }
    var touched by remember { mutableIntStateOf(0) }
    var menu by remember { mutableStateOf<PlayerMenu?>(null) }
    var shelf by remember { mutableStateOf(false) }
    var stats by remember { mutableStateOf(false) }
    var drag by remember { mutableStateOf<Double?>(null) }
    var fill by remember { mutableStateOf(false) }
    val phase = c.phase
    val playing = phase == PlayerController.Phase.Playing
    // What keeps the controls up for as long as it lasts.
    val holding = menu != null || shelf || drag != null || c.paused || !playing
    LaunchedEffect(up, touched, holding) { if (up && !holding) { delay(4000); up = false } }
    // Another episode starts with the picture clear.
    LaunchedEffect(c.itemId) { menu = null; shelf = false }
    fun poke() { up = true; touched++ }
    fun tap() { if (menu != null) menu = null else if (shelf) shelf = false else if (up) up = false else poke() }
    BackHandler { if (menu != null) menu = null else if (stats) stats = false else if (shelf) shelf = false else close() }
    Immersive(up || !playing)
    // Paused when the floating window is closed, so coming back finds it where it was.
    val pip = rememberPictureInPicture(c.player, c.paused, { c.togglePause() }) { if (!c.paused) c.togglePause() }

    BoxWithConstraints(
        Modifier.fillMaxSize().background(Color.Black).pointerInput(Unit) { detectTapGestures {} }.onPreviewKeyEvent { e ->
            if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
            when (e.key) {
                Key.Spacebar, Key.MediaPlayPause -> c.togglePause()
                Key.DirectionLeft, Key.MediaRewind -> c.seekBy(-10.0)
                Key.DirectionRight, Key.MediaFastForward -> c.seekBy(10.0)
                else -> return@onPreviewKeyEvent false
            }
            poke()
            true
        },
    ) {
        val shape = PlayerShape.of(DpSize(maxWidth, maxHeight))
        val full = DpSize(maxWidth, maxHeight)
        val density = LocalDensity.current
        var deck by remember { mutableStateOf(0.dp) }
        // Films are wider than this and shows about this; the words only need to land near the bottom of either.
        val picture = if (fill) full.height else minOf(full.height, full.width * 9f / 16f)
        val gap = (full.height - picture) / 2
        val below = WindowInsets.safeDrawing.asPaddingValues().calculateBottomPadding()
        val rest = if (pip) 4.dp else if (shape == PlayerShape.Wide) 44.dp else 20.dp
        // The controls push the words up, wherever they rest.
        val clear = if (up && !pip) deck + below + 6.dp else 0.dp
        val look = SubtitleLook.style

        VideoSurface(c.player, Modifier.fillMaxSize(), fill, c.cue != null, if (up && shape != PlayerShape.Upright && !pip) 0.2f else 0f)
        if (playing && !pip) {
            Box(Modifier.fillMaxSize().pointerInput(Unit) { detectTapGestures(onDoubleTap = { fill = !fill }) { tap() } }
                .semantics { contentDescription = "Video"; onClick("Play or pause") { c.togglePause(); true } })
            AnimatedVisibility(up, enter = fadeIn(), exit = fadeOut()) { PlayerScrims(shape) }
        }
        val line = c.cue?.let { t -> remember(t) { cueWords(t) } } ?: if (c.stylingSubtitles && !c.picturesOn) AnnotatedString("This is how subtitles will look") else null
        if (line != null && playing) {
            val lift by animateDpAsState(look.bottom(maxOf(gap + 10.dp, rest), clear, picture), label = "words")
            Box(Modifier.fillMaxSize().padding(bottom = lift.coerceAtLeast(0.dp), end = if (menu != null && shape == PlayerShape.Sideways) 340.dp else 0.dp), contentAlignment = Alignment.BottomCenter) { CueText(line, look, picture) }
        }
        if (pip) return@BoxWithConstraints

        Box(Modifier.fillMaxSize().safeDrawingPadding()) {
            when (phase) {
                PlayerController.Phase.Loading -> PlayerWaiting("Preparing…")
                is PlayerController.Phase.Pending -> PlayerWaiting(phase.message)
                is PlayerController.Phase.Failed -> Failed(c, phase.message, shape)
                // Around the play button where that's in the same place.
                else -> if (c.buffering) Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { WrenSpinner(size = if (up && shape == PlayerShape.Sideways && !shelf) 88.dp else 46.dp) }
            }
            val transport: @Composable (Boolean) -> Unit = { big ->
                Transport(c.paused, big, PlayerStep(Icons.Rounded.Replay10, "Back 10 seconds") { c.seekBy(-10.0); poke() }, PlayerStep(Icons.Rounded.Forward10, "Forward 10 seconds") { c.seekBy(10.0); poke() }) { c.togglePause(); poke() }
            }
            AnimatedVisibility(up || !playing, enter = fadeIn(), exit = fadeOut()) {
                PlayerTopBar(c.title, c.subtitle, shape, close, picture = playing, fill = fill) { fill = !fill }
            }
            if (playing) {
                Note(c, Modifier.align(Alignment.TopCenter).padding(
                    top = if (shape == PlayerShape.Upright && gap > 140.dp) gap - 90.dp else if (up) (if (shape == PlayerShape.Wide) 78.dp else 60.dp) else 14.dp,
                    end = if (menu != null && shape == PlayerShape.Sideways) 330.dp else 0.dp))
                AnimatedVisibility(up && shape == PlayerShape.Sideways && !shelf, Modifier.align(Alignment.Center), enter = fadeIn(), exit = fadeOut()) { transport(true) }
                AnimatedVisibility(up && c.upNext == null, Modifier.align(Alignment.BottomCenter), enter = fadeIn(), exit = fadeOut()) {
                    Column(Modifier.onSizeChanged { deck = with(density) { it.height.toDp() } }) {
                        PlayerDeck(shape, line = { Timeline(c, drag) { drag = it } }, times = {
                            val at = drag ?: c.position
                            Words(formatClock(at), 13.5.sp, weight = FontWeight.Medium, lines = 1)
                            if (c.duration > 0) Words("−" + formatClock((c.duration - at).coerceAtLeast(0.0)), 13.5.sp, weight = FontWeight.Medium, color = Wren.cream.copy(alpha = 0.6f), lines = 1)
                        }, play = { transport(shape == PlayerShape.Upright) }, buttons = {
                            val button: @Composable (PlayerMenu, ImageVector, String) -> Unit = { m, icon, name ->
                                RoundButton(icon, name, { menu = if (menu == m) null else m; if (menu == PlayerMenu.Versions) c.refreshVersions() }, size = 42.dp, on = menu == m, filled = false)
                            }
                            if (c.episode != null) RoundButton(Icons.Outlined.VideoLibrary, "Episodes", { menu = null; shelf = !shelf }, size = 42.dp, on = shelf, filled = false)
                            if (c.chapters.size > 1) button(PlayerMenu.Chapters, Icons.AutoMirrored.Rounded.FormatListBulleted, "Chapters")
                            if (c.audioOptions.isNotEmpty()) button(PlayerMenu.Audio, Icons.Rounded.GraphicEq, "Audio")
                            if (c.subtitleChoices.isNotEmpty() || c.onlineSubtitles) button(PlayerMenu.Subtitles, Icons.Outlined.ClosedCaption, "Subtitles")
                            if (!c.isOffline) button(PlayerMenu.Versions, Icons.Outlined.Layers, "Version")
                            RoundButton(Icons.Outlined.Info, "Stats", { menu = null; stats = !stats }, size = 42.dp, on = stats, filled = false)
                        })
                        AnimatedVisibility(shelf, enter = expandVertically() + fadeIn(), exit = shrinkVertically() + fadeOut()) {
                            EpisodeShelf(c, shape.margin, if (shape == PlayerShape.Wide) 220.dp else 158.dp, Modifier.padding(top = if (shape == PlayerShape.Sideways) 2.dp else 8.dp, bottom = 8.dp)) { shelf = false }
                        }
                    }
                }
                if (stats) StatsPanel(c, Modifier.padding(horizontal = shape.margin).padding(top = if (shape == PlayerShape.Wide) 76.dp else 58.dp), full.height - 110.dp) { stats = false }
            }
            if (!shelf || c.upNext != null) Offers(c, shape, menu != null, close, Modifier.align(Alignment.BottomEnd).padding(horizontal = shape.margin).padding(bottom = if (up && c.upNext == null) deck + 8.dp else 24.dp))
            menu?.takeIf { playing }?.let { m ->
                PlayerSheet(shape, full.height, { menu = null }) {
                    when (m) {
                        PlayerMenu.Chapters -> {
                            MenuHeading("Chapters")
                            c.chapters.forEachIndexed { i, ch -> MenuRow(ch.title.ifEmpty { "Chapter ${i + 1}" }, { c.seekTo(ch.start) }, selected = c.currentChapter == ch, trailing = formatClock(ch.start)) }
                        }
                        PlayerMenu.Audio -> {
                            MenuHeading("Audio")
                            c.audioOptions.forEach { a -> MenuRow(a.label, { c.selectAudio(a.key) }, selected = c.audioOptions.size == 1 || a.key == c.audioKey) }
                        }
                        PlayerMenu.Subtitles -> SubtitlesMenu(c)
                        PlayerMenu.Versions -> VersionsMenu(c)
                    }
                }
            }
        }
    }
}

/** What's happening with subtitles or versions, over the picture for a moment. */
@Composable
private fun Note(c: PlayerController, modifier: Modifier) {
    val sub = c.subtitleNote
    val text = sub?.text ?: c.notice
    AnimatedVisibility(text != null, modifier, enter = fadeIn(), exit = fadeOut()) { PlayerNote(holdLast(text).orEmpty(), sub?.done == true, sub?.busy ?: c.looking) }
}

/** Skip, and the next episode. */
@Composable
private fun Offers(c: PlayerController, shape: PlayerShape, menu: Boolean, close: () -> Unit, modifier: Modifier) {
    val ended = c.upNext
    val next = c.nextEpisode
    val small = shape != PlayerShape.Wide
    Box(modifier) {
        when {
            ended != null -> NextCard(ended, true, small, { c.playNext() }, close)
            menu || c.phase != PlayerController.Phase.Playing -> {}
            // It waits here for the viewer, however long the credits are.
            c.skip == Skip.Credits && next != null -> NextCard(next, false, small, { c.skipCredits() }, { c.dismissCredits() })
            c.skip == Skip.Recap -> Capsule("Skip recap", { c.skipRecap() }, primary = true, height = 44.dp)
            c.skip == Skip.Intro -> Capsule("Skip intro", { c.skipIntro() }, primary = true, height = 44.dp)
            c.skip == Skip.Credits -> Capsule("Skip credits", { c.skipCredits() }, primary = true, height = 44.dp)
        }
    }
}

/** Up next: during the credits it waits; once the episode is over it [counts] down and plays. */
@Composable
private fun NextCard(next: Item, counts: Boolean, small: Boolean, play: () -> Unit, stay: () -> Unit) {
    val state = LocalAppState.current
    var left by remember(next.id) { mutableIntStateOf(10) }
    LaunchedEffect(next.id) {
        if (!counts) return@LaunchedEffect
        while (left > 0) { delay(1000); left-- }
        play()
    }
    val shape = RoundedCornerShape(18.dp)
    Row(Modifier.widthIn(max = if (small) 390.dp else 500.dp).fillMaxWidth().shadow(24.dp, shape).background(MenuGround.copy(alpha = 0.97f), shape).border(1.dp, Color.White.copy(alpha = 0.09f), shape).padding(if (small) 12.dp else 16.dp),
        horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
        RemoteImage(state.api?.imageUrl(next.stillPath ?: next.backdropPath, "w500"), Modifier.size(if (small) 112.dp else 196.dp, if (small) 63.dp else 110.dp).clip(RoundedCornerShape(if (small) 8.dp else 11.dp)))
        Column(Modifier.weight(1f)) {
            Words("Up next · ${next.episodeLabel}", 12.5.sp, weight = FontWeight.SemiBold, color = Wren.emberText, lines = 1)
            Words(next.title, if (small) 15.sp else 17.sp, Modifier.padding(top = 2.dp), heading = true, lines = if (small) 1 else 2)
            Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Capsule(if (counts) "Play in $left" else "Play", play, primary = true, icon = if (small) null else Icons.Rounded.PlayArrow, height = 36.dp)
                Capsule(if (counts) "Not now" else "Credits", stay, height = 36.dp)
            }
        }
    }
}

@Composable
private fun Failed(c: PlayerController, why: String, shape: PlayerShape) {
    Column(Modifier.fillMaxSize().padding(top = 56.dp).verticalScroll(rememberScrollState()).padding(24.dp), Arrangement.spacedBy(12.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
        Symbol(Icons.Rounded.WarningAmber, 38.dp, Wren.emberText)
        Words("Can’t play this right now", 22.sp, heading = true, align = TextAlign.Center)
        Words(why, 15.sp, Modifier.widthIn(max = 460.dp), color = Wren.secondary, align = TextAlign.Center)
        if (c.isOffline) Capsule("Try again", { c.retry() }, Modifier.padding(top = 6.dp), primary = true, icon = Icons.Rounded.Refresh)
        else {
            val fixes: @Composable (Modifier, Boolean) -> Unit = { m, wide ->
                Capsule("Try another version", { c.tryAnotherVersion() }, m, primary = true, icon = Icons.Outlined.Layers, wide = wide)
                Capsule(if (c.looking) "Looking…" else "Look for new versions", { c.lookForVersions() }, m, icon = Icons.Rounded.Refresh, enabled = !c.looking, wide = wide)
            }
            if (shape == PlayerShape.Upright) Column(Modifier.padding(top = 6.dp).widthIn(max = 340.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) { fixes(Modifier.fillMaxWidth(), true) }
            else Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) { fixes(Modifier, false) }
            Press({ c.retry() }, ring = false) { Words("Try the same one again", 15.sp, Modifier.padding(12.dp), weight = FontWeight.Medium, color = Wren.secondary) }
        }
        c.notice?.let { Words(it, 13.5.sp, color = Wren.secondary, align = TextAlign.Center) }
    }
}

// The timeline

/** The film's length: where it is, its chapters, and somewhere to drag. */
@Composable
private fun Timeline(c: PlayerController, drag: Double?, onDrag: (Double?) -> Unit) {
    val length = c.duration.coerceAtLeast(1.0)
    val long by rememberUpdatedState(length)
    val tell by rememberUpdatedState(onDrag)
    val at = drag ?: c.position
    val thick by animateDpAsState(if (drag != null) 7.dp else 5.dp, label = "line")
    val knob by animateDpAsState(if (drag != null) 10.dp else 7.5.dp, label = "knob")
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        Canvas(
            Modifier.fillMaxWidth().height(36.dp).pointerInput(c) {
                awaitEachGesture {
                    fun spot(x: Float) = (x / size.width).coerceIn(0f, 1f) * long
                    val down = awaitFirstDown()
                    down.consume()
                    var to = spot(down.position.x)
                    tell(to)
                    val done = horizontalDrag(down.id) { p -> p.consume(); to = spot(p.position.x); tell(to) }
                    // Seeking moves the position at once, so the knob stays where it was let go.
                    if (done) c.seekTo(to)
                    tell(null)
                }
            }.semantics {
                contentDescription = "Position"
                progressBarRangeInfo = ProgressBarRangeInfo(at.toFloat(), 0f..length.toFloat())
                setProgress { c.seekTo(it.toDouble()); true }
            },
        ) {
            val h = thick.toPx()
            val top = (size.height - h) / 2
            fun x(t: Double) = (t / length).toFloat().coerceIn(0f, 1f) * size.width
            clipPath(Path().apply { addRoundRect(RoundRect(0f, top, size.width, top + h, CornerRadius(h / 2))) }) {
                fun bar(from: Float, to: Float, color: Color) = drawRect(color, Offset(from, top), Size((to - from).coerceAtLeast(0f), h))
                bar(0f, size.width, Wren.cream.copy(alpha = 0.25f))
                // What's ready to play.
                bar(0f, x(c.ready), Wren.cream.copy(alpha = 0.32f))
                listOfNotNull(c.markers.recap, c.markers.intro, c.markers.credits).forEach { bar(x(it.start), maxOf(x(it.end), x(it.start) + 2.dp.toPx()), Wren.ember.copy(alpha = 0.4f)) }
                bar(0f, x(at), Wren.ember)
                c.chapters.filter { it.start > 0.5 }.forEach { bar(x(it.start) - 1.dp.toPx(), x(it.start) + 1.dp.toPx(), Wren.background.copy(alpha = 0.7f)) }
            }
            drawCircle(Wren.cream, knob.toPx(), Offset(x(at), size.height / 2))
        }
        if (drag != null) {
            val name = c.chapters.lastOrNull { it.start <= drag + 0.01 }?.title.orEmpty()
            val x = (maxWidth * (drag / length).toFloat()).coerceIn(40.dp, (maxWidth - 40.dp).coerceAtLeast(40.dp))
            Box(Modifier.offset(x = x, y = 0.dp).size(0.dp).wrapContentSize(Alignment.BottomCenter, unbounded = true)) {
                Column(Modifier.background(Wren.surfaceHigh.copy(alpha = 0.96f), RoundedCornerShape(9.dp)).padding(horizontal = 11.dp, vertical = 6.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    Words(formatClock(drag), 15.sp, weight = FontWeight.SemiBold, lines = 1)
                    if (name.isNotEmpty()) Words(name, 12.sp, color = Wren.secondary, lines = 1)
                }
            }
        }
    }
}

// Its menus

@Composable
private fun VersionsMenu(c: PlayerController) {
    MenuHeading("Version")
    c.versions.forEach { v ->
        val parts = v.label.ifEmpty { if (v.height > 0) "${v.height}p" else "Version" }.split(" · ")
        MenuRow(parts.take(2).joinToString(" · "), { c.selectVersion(v.id) }, detail = parts.drop(2).joinToString(" · "), selected = v.id == c.fileId)
    }
    if (c.versions.isEmpty()) MenuRow("The best one for this device", {}, selected = true)
    MenuDivider()
    MenuHeading("Trouble playing?")
    MenuRow("Try another version", { c.tryAnotherVersion() }, detail = "Keeps your place", icon = Icons.Outlined.Layers)
    MenuRow(if (c.looking) "Looking for new versions…" else "Look for new versions", { c.lookForVersions() }, detail = "Searches while this keeps playing", icon = Icons.Rounded.Refresh, busy = c.looking)
}

/** Subtitles in the viewer's language first, then the rest. */
@Composable
private fun SubtitlesMenu(c: PlayerController) {
    var page by remember { mutableStateOf("") }
    if (page.isNotEmpty()) BackHandler { page = "" }
    val mine = c.viewerLanguage
    val (first, rest) = c.subtitleChoices.partition { sameLanguage(it.language, mine) }
    val row: @Composable (SubtitleChoice) -> Unit = { s -> MenuRow(s.title, { c.selectSubtitle(s.key) }, detail = s.detail, selected = s.key == c.subtitleKey) }
    when (page) {
        "style" -> {
            DisposableEffect(Unit) { c.stylingSubtitles = true; onDispose { c.stylingSubtitles = false } }
            MenuRow("Subtitle style", { page = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft, keepsOpen = true)
            MenuDivider()
            if (c.picturesOn) Words("The subtitles on now are pictures, so only size and height change them.", 13.sp, Modifier.padding(horizontal = 10.dp, vertical = 4.dp), color = Wren.secondary)
            SubtitleStyleRows()
        }
        "timing" -> {
            MenuRow("Subtitle timing", { page = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft, keepsOpen = true)
            MenuDivider()
            SubtitleShiftRows(c.subtitleShift, c::moveSubtitles)
            if (c.subtitleShift != 0.0) MenuRow("Reset", { c.moveSubtitles(-c.subtitleShift) }, keepsOpen = true)
        }
        "languages" -> {
            MenuRow("More languages", { page = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft, keepsOpen = true)
            MenuDivider()
            rest.forEach { row(it) }
        }
        else -> {
            val name = languageName(mine) ?: mine
            // Why these come first.
            MenuHeading("Subtitles", "Default: $name")
            first.forEach { row(it) }
            if (first.all { it.forced } && c.onlineSubtitles) {
                val finding = c.autoLanguage != null && c.subtitleNote?.busy == true
                MenuRow(name, { c.findSubtitles(mine) }, detail = if (finding) "Finding the best match…" else "Finds the best match online", busy = finding)
            }
            // One in another language is here too while it's on.
            rest.filter { it.key == c.subtitleKey }.forEach { row(it) }
            MenuRow("Off", { c.selectSubtitle(null) }, selected = c.subtitleKey == null)
            MenuDivider()
            if (c.canSwapSubtitles) MenuRow("Wrong subtitles? Try another", { c.wrongSubtitles() }, icon = Icons.Rounded.SwapHoriz)
            if (c.canMoveSubtitles) MenuRow("Subtitle timing", { page = "timing" }, icon = Icons.Rounded.Timer, trailing = if (c.subtitleShift == 0.0) "›" else "Moved  ›", keepsOpen = true)
            MenuRow("Subtitle style", { page = "style" }, icon = Icons.Rounded.TextFields, trailing = "›", keepsOpen = true)
            if (rest.isNotEmpty()) MenuRow("More languages", { page = "languages" }, icon = Icons.Rounded.Language, trailing = "${rest.size}  ›", keepsOpen = true)
        }
    }
}

/** The show's episodes, under the controls. */
@Composable
private fun EpisodeShelf(c: PlayerController, inset: Dp, width: Dp, modifier: Modifier, close: () -> Unit) {
    val ep = c.episode ?: return
    var seasons by remember { mutableStateOf<List<Item>>(emptyList()) }
    var seasonId by remember { mutableStateOf(ep.parentId) }
    var episodes by remember { mutableStateOf<List<Item>?>(null) }
    val list = rememberLazyListState()
    LaunchedEffect(ep.showId) { seasons = ep.showId?.let { runCatching { c.children(it) }.getOrNull() }.orEmpty().sortedBy { it.seasonNumber } }
    LaunchedEffect(seasonId) {
        episodes = null
        val got = seasonId?.let { runCatching { c.children(it) }.getOrNull() }.orEmpty().sortedBy { it.episodeNumber }
        episodes = got
        list.scrollToItem(got.indexOfFirst { it.id == c.itemId }.coerceAtLeast(0))
    }
    val season = seasons.firstOrNull { it.id == seasonId }
    Column(modifier.fillMaxWidth()) {
        Row(Modifier.padding(horizontal = inset), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            if (seasons.size > 1) MenuButton(260.dp, menu = { seasons.forEach { s -> MenuRow(s.displayTitle, { seasonId = s.id }, selected = s.id == seasonId, trailing = s.childCount?.toString()) } }) { open ->
                Press(open, ring = false) {
                    Row(Modifier.heightIn(min = 40.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                        Words(season?.displayTitle ?: "Season", 18.sp, heading = true, lines = 1)
                        Symbol(Icons.Rounded.KeyboardArrowDown, 21.dp, Wren.secondary)
                    }
                }
            } else Words(season?.displayTitle ?: "Episodes", 18.sp, Modifier.padding(vertical = 8.dp), heading = true, lines = 1)
            episodes?.let { Words("${it.size} episode${if (it.size == 1) "" else "s"}", 13.sp, color = Wren.secondary, lines = 1) }
        }
        Box(Modifier.fillMaxWidth().height(width * 9f / 16f + 34.dp)) {
            val eps = episodes ?: return@Box WrenSpinner(Modifier.align(Alignment.Center), 34.dp)
            LazyRow(state = list, contentPadding = PaddingValues(horizontal = inset), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                items(eps, { it.id }) { e -> EpisodeCard(e, { close(); if (e.id != c.itemId) c.playEpisode(e) }, width, if (e.id == c.itemId) "Playing" else null, compact = true) }
            }
        }
    }
}

/** How the title is playing, refreshed every second. */
@Composable
private fun BoxScope.StatsPanel(c: PlayerController, modifier: Modifier, room: Dp, close: () -> Unit) {
    var rows by remember { mutableStateOf(c.stats()) }
    LaunchedEffect(c) { while (true) { rows = c.stats(); delay(1000) } }
    val shape = RoundedCornerShape(16.dp)
    Column(modifier.align(Alignment.TopStart).widthIn(max = 340.dp).fillMaxWidth().background(MenuGround.copy(alpha = 0.94f), shape).border(1.dp, Color.White.copy(alpha = 0.09f), shape).pointerInput(Unit) { detectTapGestures {} }.padding(14.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Words("Stats", 15.sp, Modifier.weight(1f), heading = true)
            RoundButton(Icons.Rounded.Close, "Close", close, size = 34.dp, filled = false)
        }
        Column(Modifier.heightIn(max = room.coerceAtLeast(80.dp)).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(5.dp)) {
            rows.forEach { (k, v) ->
                Row {
                    Words(k, 12.5.sp, Modifier.width(104.dp), color = Wren.secondary)
                    Words(v, 12.5.sp)
                }
            }
        }
    }
}
