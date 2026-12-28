@file:OptIn(UnstableApi::class)

package com.wrentv.tv.player

import android.view.ViewGroup
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material.icons.rounded.StarBorder
import androidx.compose.material.icons.rounded.VideoLibrary
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.sp
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Words
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.setValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import com.wrentv.tv.data.LiveChannel
import com.wrentv.tv.ui.Bar
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.Spinner
import com.wrentv.tv.ui.UiSounds
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.screens.ChannelLogo
import com.wrentv.tv.ui.screens.inGroup
import com.wrentv.tv.ui.screens.timeOf
import kotlinx.coroutines.android.awaitFrame
import kotlinx.coroutines.delay

/**
 * Live TV, full screen. Up and down (or channel up and down) flip channels,
 * OK shows the buttons with the channels under them, number keys tune straight to a channel, and
 * Back closes whatever is showing, then leaves.
 */
@Composable
fun LivePlayerScreen(channelId: String, group: String? = null, ids: List<String>? = null) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    // Opened from a group, flipping stays in it, in the order the group page shows.
    val pick = { all: List<LiveChannel> ->
        when {
            // By id, not a search per channel: a big provider's guide has thousands.
            ids != null -> all.associateBy { it.id }.let { byId -> ids.distinct().mapNotNull { byId[it] } }
            group != null -> all.inGroup(group, System.currentTimeMillis() / 1000)
            else -> all
        }
    }
    var channels by remember { mutableStateOf(pick(state.liveChannels)) }
    var error by remember { mutableStateOf<String?>(null) }
    // Opened without the list loaded (straight from Home, say): fetch it first.
    LaunchedEffect(Unit) {
        if (channels.none { it.id == channelId }) {
            runCatching { state.loadLiveChannels() }
                .onSuccess { channels = pick(it); if (it.none { c -> c.id == channelId }) error = "That channel isn’t available any more." }
                .onFailure { error = it.message ?: "Couldn’t load channels" }
        }
    }
    val start = channels.firstOrNull { it.id == channelId }
    when {
        start != null -> LivePlayer(channels, start, pick)
        error != null -> Box(Modifier.fillMaxSize().background(Color.Black)) {
            Failed(error!!, null, retry = null, next = null, back = { nav.back() })
        }
        else -> Box(Modifier.fillMaxSize().background(Color.Black), contentAlignment = Alignment.Center) { Spinner() }
    }
}

@Composable
private fun LivePlayer(channels: List<LiveChannel>, start: LiveChannel, pick: (List<LiveChannel>) -> List<LiveChannel>) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val context = LocalContext.current
    val c = remember { LiveController(context, state.api, channels, start, state.scope) }
    DisposableEffect(c) {
        c.start()
        onDispose { c.stop() }
    }
    DisposableEffect(Unit) {
        UiSounds.muted = true
        ThemeMusic.stop()
        onDispose { UiSounds.muted = false }
    }
    // Remember where to start next time, once a channel has actually been landed on.
    LaunchedEffect(c.channel.id, c.phase) {
        if (c.phase != LiveController.Phase.Playing) return@LaunchedEffect
        delay(3_000)
        state.lastChannel = c.channel.id
    }
    // Keep what's on now and next current.
    LaunchedEffect(c) {
        while (true) {
            delay(60_000)
            runCatching { state.loadLiveChannels() }.onSuccess { c.update(pick(it)) }
        }
    }

    var banner by remember { mutableStateOf(true) }
    // The buttons, which have the remote while they're up, and the channels under them.
    var controls by remember { mutableStateOf(false) }
    var shelf by remember { mutableStateOf(false) }
    var digits by remember { mutableStateOf("") }
    // Bumped on every key press so the banner stays up while in use.
    var touched by remember { mutableIntStateOf(0) }
    // The OK that opened the controls: its release would click the button focus
    // just moved to (TV buttons click on release), so it's eaten.
    var eatOkUp by remember { mutableStateOf(false) }
    val root = remember { FocusRequester() }
    val playButton = remember { FocusRequester() }
    val listButton = remember { FocusRequester() }

    fun showBanner() { banner = true; touched++ }

    // The banner shows on every channel change and goes after a few seconds.
    LaunchedEffect(c.channel.id) { showBanner() }
    LaunchedEffect(banner, controls, shelf, touched, c.paused, c.phase) {
        if ((banner || controls) && !shelf && !c.paused && c.phase == LiveController.Phase.Playing) {
            delay(5_000)
            banner = false
            controls = false
        }
    }
    // Number keys: tune once typing pauses.
    LaunchedEffect(digits) {
        if (digits.isEmpty()) return@LaunchedEffect
        delay(1_500)
        c.tuneNumber(digits)
        digits = ""
    }
    val failed = c.phase is LiveController.Phase.Failed
    LaunchedEffect(failed) { if (failed) { controls = false; shelf = false } }
    LaunchedEffect(controls, failed) {
        awaitFrame()
        if (!failed) runCatching { if (controls) playButton.requestFocus() else root.requestFocus() }
    }
    LaunchedEffect(controls) { if (!controls) shelf = false }
    // Closing the channels hands the remote back to their button.
    LaunchedEffect(shelf) {
        if (shelf || !controls) return@LaunchedEffect
        awaitFrame()
        runCatching { listButton.requestFocus() }
    }

    BackHandler {
        when {
            shelf -> shelf = false
            controls -> { controls = false; banner = false }
            // The banner is hidden behind the error, so Back leaves rather than dismissing it.
            c.phase is LiveController.Phase.Failed -> nav.back()
            digits.isNotEmpty() -> digits = ""
            banner -> banner = false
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
                // These work whatever has the remote.
                when (e.key) {
                    Key.ChannelUp -> { c.flip(1); true }
                    Key.ChannelDown -> { c.flip(-1); true }
                    Key.MediaPlayPause, Key.MediaPlay, Key.MediaPause -> { c.togglePause(); showBanner(); true }
                    else -> false
                }
            }
            .focusRequester(root)
            .focusable()
            .onKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown || controls || failed) return@onKeyEvent false
                digit(e.key)?.let { d ->
                    if (digits.length < 5) digits += d
                    return@onKeyEvent true
                }
                when (e.key) {
                    Key.DirectionUp -> { c.flip(1); true }
                    Key.DirectionDown -> { c.flip(-1); true }
                    Key.DirectionCenter, Key.Enter, Key.NumPadEnter -> {
                        eatOkUp = true
                        if (digits.isNotEmpty()) { c.tuneNumber(digits); digits = "" } else controls = true
                        true
                    }
                    Key.DirectionLeft, Key.DirectionRight, Key.Info, Key.Menu -> { showBanner(); true }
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
            modifier = Modifier.fillMaxSize(),
        )

        AnimatedVisibility((banner || controls) && !failed, enter = fadeIn(), exit = fadeOut()) { Scrims(shelf) }

        when (val phase = c.phase) {
            is LiveController.Phase.Failed -> Failed(phase.message, c.channel.name, retry = { c.retry() }, next = if (c.channels.size > 1) ({ c.flip(1) }) else null, back = { nav.back() })
            LiveController.Phase.Tuning -> Center {
                Spinner()
                Words("Tuning to ${c.channel.name}…", 16.sp, Modifier.padding(top = 18.dp), color = Wren.secondary)
            }
            LiveController.Phase.Playing -> if (c.buffering) Center { Spinner() }
        }

        AnimatedVisibility((banner || controls) && !failed, enter = fadeIn(), exit = fadeOut()) {
            Bars(c, controls, shelf, { shelf = it && c.channels.size > 1 }, playButton, listButton)
        }

        if (digits.isNotEmpty()) {
            Text(
                digits, style = MaterialTheme.typography.displayMedium, color = Color.White,
                modifier = Modifier.align(Alignment.TopEnd).padding(48.dp)
                    .background(Color.Black.copy(alpha = 0.6f), RoundedCornerShape(16.dp)).padding(horizontal = 24.dp, vertical = 8.dp),
            )
        }

    }
}

/** What's on over the top; how far into it, what's next and the buttons underneath, and the channels under those. */
@Composable
private fun Bars(c: LiveController, controls: Boolean, shelf: Boolean, onShelf: (Boolean) -> Unit, playButton: FocusRequester, listButton: FocusRequester) {
    val state = LocalAppState.current
    val ch = c.channel
    var now by remember { mutableLongStateOf(System.currentTimeMillis() / 1000) }
    LaunchedEffect(Unit) { while (true) { delay(15_000); now = System.currentTimeMillis() / 1000 } }
    val on = listOfNotNull(ch.now, ch.next).firstOrNull { it.start <= now && now < it.end }
    Box(Modifier.fillMaxSize()) {
        Row(Modifier.padding(horizontal = 48.dp, vertical = 30.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            if (ch.logo != null) ChannelLogo(ch, state.api, Modifier.width(76.dp).height(46.dp))
            Column {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Words(on?.title ?: ch.name, 23.sp, Modifier.widthIn(max = 640.dp), heading = true, lines = 1)
                    Words("LIVE", 11.5.sp, Modifier.background(Wren.live, RoundedCornerShape(5.dp)).padding(horizontal = 7.dp, vertical = 2.dp), weight = FontWeight.Bold, color = Color.White)
                }
                Words(listOfNotNull(ch.number?.takeIf { it.isNotEmpty() }?.let { "Channel $it" }, ch.name).joinToString(" · "), 14.5.sp, color = Wren.cream.copy(alpha = 0.75f), lines = 1)
            }
        }
        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(bottom = 26.dp)) {
            if (on != null) Row(Modifier.fillMaxWidth().padding(horizontal = 48.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Words(timeOf(on.start), 14.sp, color = Wren.cream.copy(alpha = 0.75f))
                Bar(on.progress(now), Modifier.weight(1f).height(4.dp))
                Words(timeOf(on.end), 14.sp, color = Wren.cream.copy(alpha = 0.75f))
            }
            val next = ch.next?.takeIf { it.start > now }
            if (!controls) {
                // Changing channel shows what's on without taking the remote, so up and down keep flipping.
                if (next != null) Words("Next: ${next.title} at ${timeOf(next.start)}", 14.5.sp, Modifier.padding(horizontal = 48.dp), color = Wren.cream.copy(alpha = 0.7f), lines = 1)
                return@Column
            }
            val flips = c.channels.size > 1
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 48.dp).onKeyEvent {
                    if (it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown && flips && !shelf) { onShelf(true); true } else false
                },
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Words(next?.let { "Next: ${it.title} at ${timeOf(it.start)}" } ?: "", 14.5.sp, Modifier.weight(1f).padding(end = 20.dp), color = Wren.cream.copy(alpha = 0.7f), lines = 1)
                Row(horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (flips) PlayerButton(Icons.Rounded.KeyboardArrowUp, "Channel up", { c.flip(1) })
                    PlayerButton(if (c.paused) Icons.Rounded.PlayArrow else Icons.Rounded.Pause, if (c.paused) "Play" else "Pause", { c.togglePause() }, Modifier.focusRequester(playButton), big = true)
                    if (flips) PlayerButton(Icons.Rounded.KeyboardArrowDown, "Channel down", { c.flip(-1) })
                }
                Row(Modifier.weight(1f), horizontalArrangement = Arrangement.End) {
                    val favorite = ch.id in state.liveFavorites
                    PlayerButton(if (favorite) Icons.Rounded.Star else Icons.Rounded.StarBorder, if (favorite) "Remove from favorites" else "Add to favorites", { state.toggleLiveFavorite(ch.id) }, on = favorite)
                    if (flips) PlayerButton(Icons.Rounded.VideoLibrary, "Channels", { onShelf(!shelf) }, Modifier.focusRequester(listButton), on = shelf)
                }
            }
            AnimatedVisibility(shelf, enter = expandVertically() + fadeIn(), exit = shrinkVertically() + fadeOut()) { ChannelShelf(c) { onShelf(false) } }
        }
    }
}

/** The channels in a row under the buttons, for flipping without leaving the picture. */
@Composable
private fun ChannelShelf(c: LiveController, onClose: () -> Unit) {
    val state = LocalAppState.current
    val start = remember { c.channels.indexOfFirst { it.id == c.channel.id }.coerceAtLeast(0) }
    val list = rememberLazyListState(initialFirstVisibleItemIndex = start)
    val current = remember { FocusRequester() }
    // Closes once focus has been in the row and left it.
    var entered by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { awaitFrame(); runCatching { current.requestFocus() } }
    LazyRow(
        Modifier.fillMaxWidth().padding(top = 8.dp).onFocusChanged { if (it.hasFocus) entered = true else if (entered) onClose() },
        state = list, contentPadding = PaddingValues(horizontal = 48.dp, vertical = 10.dp), horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        itemsIndexed(c.channels, key = { _, ch -> ch.id }) { i, ch ->
            val on = ch.id == c.channel.id
            Press({ if (!on) c.tune(ch) }, if (i == start) Modifier.focusRequester(current) else Modifier, shape = RoundedCornerShape(12.dp), label = ch.name) {
                Column(Modifier.width(190.dp).height(124.dp).background(Wren.surfaceHigh.copy(alpha = 0.85f), RoundedCornerShape(12.dp))
                    .border(if (on) 2.dp else 1.dp, if (on) Wren.ember else Color.White.copy(alpha = 0.09f), RoundedCornerShape(12.dp)).padding(12.dp)) {
                    ChannelLogo(ch, state.api, Modifier.width(78.dp).height(44.dp))
                    Spacer(Modifier.weight(1f))
                    Words(listOfNotNull(ch.number?.takeIf { it.isNotEmpty() }, ch.name).joinToString("  "), 14.sp, weight = FontWeight.SemiBold, lines = 1)
                    Words(ch.now?.title ?: " ", 13.sp, color = Wren.secondary, lines = 1)
                }
            }
        }
    }
}

private fun digit(key: Key): Char? = when (key) {
    Key.Zero, Key.NumPad0 -> '0'
    Key.One, Key.NumPad1 -> '1'
    Key.Two, Key.NumPad2 -> '2'
    Key.Three, Key.NumPad3 -> '3'
    Key.Four, Key.NumPad4 -> '4'
    Key.Five, Key.NumPad5 -> '5'
    Key.Six, Key.NumPad6 -> '6'
    Key.Seven, Key.NumPad7 -> '7'
    Key.Eight, Key.NumPad8 -> '8'
    Key.Nine, Key.NumPad9 -> '9'
    else -> null
}

@Composable
private fun Failed(message: String, name: String?, retry: (() -> Unit)?, next: (() -> Unit)?, back: () -> Unit) {
    val fr = remember { FocusRequester() }
    LaunchedEffect(message) { awaitFrame(); runCatching { fr.requestFocus() } }
    Center {
        Words(if (name != null) "Can’t play $name" else "Can’t play this channel", 28.sp, heading = true, align = TextAlign.Center)
        Words(message, 16.sp, Modifier.widthIn(max = 560.dp).padding(top = 10.dp), color = Wren.secondary, align = TextAlign.Center)
        Row(Modifier.padding(top = 24.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            if (retry != null) Capsule("Try again", retry, Modifier.focusRequester(fr), icon = Icons.Rounded.Refresh, primary = true)
            if (next != null) Capsule("Next channel", next)
            Capsule("Back", back, if (retry == null) Modifier.focusRequester(fr) else Modifier)
        }
    }
}
