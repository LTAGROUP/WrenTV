package com.wrentv.phone.player

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.FormatListBulleted
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.WarningAmber
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.phone.ui.LiveTarget
import com.wrentv.phone.ui.LocalAppState
import com.wrentv.phone.ui.LocalNavigator
import com.wrentv.phone.ui.MenuHeading
import com.wrentv.phone.ui.MenuRow
import com.wrentv.phone.ui.RoundButton
import com.wrentv.phone.ui.Wren
import com.wrentv.phone.ui.clock
import com.wrentv.tv.data.LiveChannel
import com.wrentv.tv.player.LiveController
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenSpinner
import kotlinx.coroutines.delay

/** A live channel, with the film player's controls: channel up and down take the place of the 10 second steps. */
@Composable
fun LivePlayerScreen(target: LiveTarget) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val pick = { all: List<LiveChannel> ->
        when {
            target.ids != null -> all.associateBy { it.id }.let { byId -> target.ids.distinct().mapNotNull { byId[it] } }
            target.group != null -> all.filter { it.group == target.group }
            else -> all
        }
    }
    var channels by remember(target) { mutableStateOf(pick(state.liveChannels)) }
    var error by remember(target) { mutableStateOf<String?>(null) }
    LaunchedEffect(target) {
        if (channels.none { it.id == target.channelId }) runCatching { state.loadLiveChannels() }
            .onSuccess { channels = pick(it); if (it.none { c -> c.id == target.channelId }) error = "That channel isn’t available any more." }
            .onFailure { error = it.message ?: "Couldn’t load channels" }
    }
    val close = { nav.live = null }
    val start = channels.firstOrNull { it.id == target.channelId }
    Box(Modifier.fillMaxSize().background(Color.Black).pointerInput(Unit) { detectTapGestures {} }) {
        when {
            start != null -> LivePlayer(channels, start, close)
            else -> {
                BackHandler(onBack = close)
                if (error != null) Column(Modifier.fillMaxSize(), Arrangement.spacedBy(16.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) { Words(error!!, 16.sp); Capsule("Back", close) }
                else PlayerWaiting("Tuning…")
            }
        }
    }
}

@Composable
private fun LivePlayer(channels: List<LiveChannel>, start: LiveChannel, close: () -> Unit) {
    val state = LocalAppState.current
    val context = LocalContext.current
    val c = remember { LiveController(context, state.api, channels, start, state.scope) }
    DisposableEffect(c) { c.start(); onDispose { c.stop() } }
    var up by remember { mutableStateOf(true) }
    var touched by remember { mutableIntStateOf(0) }
    var list by remember { mutableStateOf(false) }
    var fill by remember { mutableStateOf(false) }
    var now by remember { mutableLongStateOf(System.currentTimeMillis() / 1000) }
    LaunchedEffect(Unit) { while (true) { delay(30_000); now = System.currentTimeMillis() / 1000 } }
    val phase = c.phase
    val playing = phase !is LiveController.Phase.Failed && phase != LiveController.Phase.Tuning
    val holding = list || c.paused || !playing
    LaunchedEffect(up, touched, holding) { if (up && !holding) { delay(4000); up = false } }
    fun poke() { up = true; touched++ }
    fun step(n: Int) { c.flip(n); poke() }
    Immersive(up || !playing)
    BackHandler { if (list) list = false else close() }
    // Closing the floating window stops watching: live has nowhere to come back to.
    val pip = rememberPictureInPicture(c.player, c.paused, { c.togglePause() }, close)
    val ch = c.channel
    val program = listOfNotNull(ch.now, ch.next).firstOrNull { it.start <= now && now < it.end }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        val shape = PlayerShape.of(DpSize(maxWidth, maxHeight))
        val height = maxHeight
        VideoSurface(c.player, Modifier.fillMaxSize(), fill)
        Box(Modifier.fillMaxSize()
            .pointerInput(Unit) { detectTapGestures(onDoubleTap = { fill = !fill }) { if (list) list = false else if (up) up = false else poke() } }
            // Swipe up for the next channel, down for the one before.
            .pointerInput(Unit) {
                var moved = 0f
                detectVerticalDragGestures(onDragStart = { moved = 0f }, onDragEnd = { if (kotlin.math.abs(moved) > 40.dp.toPx()) step(if (moved < 0) 1 else -1) }) { _, d -> moved += d }
            }
            .semantics { contentDescription = "Video"; onClick("Play or pause") { c.togglePause(); true } })
        if (pip) return@BoxWithConstraints
        AnimatedVisibility(up || !playing, enter = fadeIn(), exit = fadeOut()) { PlayerScrims(shape) }
        when (phase) {
            is LiveController.Phase.Failed -> Column(Modifier.fillMaxSize().padding(24.dp), Arrangement.spacedBy(12.dp, Alignment.CenterVertically), Alignment.CenterHorizontally) {
                Symbol(Icons.Rounded.WarningAmber, 38.dp, Wren.emberText)
                Words("Can’t play ${ch.name}", 22.sp, heading = true, align = TextAlign.Center)
                Words(phase.message, 15.sp, Modifier.widthIn(max = 460.dp), color = Wren.secondary, align = TextAlign.Center)
                Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Capsule("Try again", { c.retry() }, primary = true)
                    if (c.channels.size > 1) Capsule("Next channel", { step(1) })
                }
            }
            LiveController.Phase.Tuning -> PlayerWaiting("Tuning to ${ch.name}…")
            else -> if (c.buffering) Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { WrenSpinner(size = if (up && shape == PlayerShape.Sideways) 88.dp else 46.dp) }
        }
        val transport: @Composable (Boolean) -> Unit = { big ->
            Transport(c.paused, big, PlayerStep(Icons.Rounded.KeyboardArrowUp, "Previous channel") { step(-1) }, PlayerStep(Icons.Rounded.KeyboardArrowDown, "Next channel") { step(1) }, canStep = c.channels.size > 1) { c.togglePause(); poke() }
        }
        AnimatedVisibility(up || !playing, enter = fadeIn(), exit = fadeOut()) {
            Box(Modifier.fillMaxSize().safeDrawingPadding()) {
                PlayerTopBar(program?.title ?: ch.name, if (program == null) ch.number?.let { "Channel $it" } else listOfNotNull(ch.number, ch.name).joinToString(" · "), shape, close, live = true, picture = playing, fill = fill) { fill = !fill }
                if (shape == PlayerShape.Sideways && playing) Box(Modifier.align(Alignment.Center)) { transport(true) }
                if (phase !is LiveController.Phase.Failed) Box(Modifier.align(Alignment.BottomCenter)) {
                    PlayerDeck(shape, line = {
                        Box(Modifier.padding(vertical = 10.dp).fillMaxWidth().height(4.dp).background(Wren.cream.copy(alpha = 0.22f), CircleShape)) {
                            Box(Modifier.fillMaxWidth(program?.progress(now) ?: 1f).height(4.dp).background(Wren.ember, CircleShape))
                        }
                    }, times = {
                        if (program != null) {
                            val ink = Wren.cream.copy(alpha = 0.8f)
                            Words("${clock(program.start)} – ${clock(program.end)}", 13.5.sp, color = ink, lines = 1)
                            if (shape != PlayerShape.Upright) Words("·", 13.5.sp, color = ink)
                            Words("${(program.end - now).coerceAtLeast(0) / 60} min left", 13.5.sp, color = ink, lines = 1)
                        }
                    }, play = { transport(shape == PlayerShape.Upright) }, buttons = {
                        if (c.channels.size > 1) RoundButton(Icons.AutoMirrored.Rounded.FormatListBulleted, "Channels", { list = !list }, size = 42.dp, on = list, filled = false)
                    })
                }
            }
        }
        if (list) Box(Modifier.fillMaxSize().safeDrawingPadding()) { PlayerSheet(shape, height, { list = false }, scrolls = false) { ChannelMenu(c, now) } }
    }
}

/** The channels over the picture, for flipping without leaving it. */
@Composable
private fun ChannelMenu(c: LiveController, now: Long) {
    val at = c.channels.indexOfFirst { it.id == c.channel.id }
    MenuHeading("Channels", if (c.channels.size > 20) "${c.channels.size}" else null)
    LazyColumn(state = rememberLazyListState((at - 2).coerceAtLeast(0))) {
        items(c.channels, { it.id }) { ch ->
            MenuRow(listOfNotNull(ch.number, ch.name).joinToString("  "), { c.tune(ch) }, detail = ch.now?.takeIf { it.end > now }?.title, selected = ch.id == c.channel.id)
        }
    }
}
