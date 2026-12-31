@file:OptIn(UnstableApi::class)

package com.wrentv.phone.player

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.ActivityInfo
import android.view.View
import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.annotation.OptIn
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.CloseFullscreen
import androidx.compose.material.icons.rounded.OpenInFull
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PictureInPictureAlt
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.AspectRatioFrameLayout
import androidx.media3.ui.PlayerView
import com.wrentv.phone.ui.LocalCloseMenu
import com.wrentv.phone.ui.MenuGround
import com.wrentv.phone.ui.RoundButton
import com.wrentv.phone.ui.Wren
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.SubtitleLook
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Tick
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenSpinner

// What the film player and the live player share, drawn over the picture.

fun Context.activity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.activity()
    else -> null
}

/** Full screen while a player is up, turning with the device; the app's own layout afterwards. */
@Composable
fun Immersive(bars: Boolean) {
    val activity = LocalContext.current.activity() ?: return
    val insets = remember(activity) { WindowCompat.getInsetsController(activity.window, activity.window.decorView) }
    DisposableEffect(Unit) {
        val before = activity.requestedOrientation
        // Turns even with the phone's rotation locked, as a picture this shape is worth turning for.
        activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR
        insets.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        onDispose {
            insets.show(WindowInsetsCompat.Type.systemBars())
            activity.requestedOrientation = before
        }
    }
    LaunchedEffect(bars) { if (bars) insets.show(WindowInsetsCompat.Type.statusBars()) else insets.hide(WindowInsetsCompat.Type.statusBars()); insets.hide(WindowInsetsCompat.Type.navigationBars()) }
}

/**
 * How much room the player has. A tablet puts the playing buttons in the
 * bar; a phone puts them, bigger, in the middle of the picture, or under it
 * when it's upright.
 */
enum class PlayerShape(val margin: Dp) {
    Wide(28.dp), Sideways(14.dp), Upright(16.dp);

    companion object {
        fun of(size: DpSize) = if (minOf(size.width, size.height) >= 600.dp) Wide else if (size.width > size.height) Sideways else Upright
    }
}

/** ExoPlayer's surface without its controls; ours draw on top. Only subtitles that are pictures are left to it, at [raise] of the height up. */
@Composable
fun VideoSurface(player: Player, modifier: Modifier = Modifier, fill: Boolean = false, words: Boolean = false, raise: Float = 0f) {
    AndroidView(
        factory = { ctx ->
            PlayerView(ctx).apply {
                layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
                useController = false
                keepScreenOn = true
                setShowBuffering(PlayerView.SHOW_BUFFERING_NEVER)
                setBackgroundColor(android.graphics.Color.BLACK)
                this.player = player
            }
        },
        update = {
            it.player = player
            it.resizeMode = if (fill) AspectRatioFrameLayout.RESIZE_MODE_ZOOM else AspectRatioFrameLayout.RESIZE_MODE_FIT
            val look = SubtitleLook.style
            it.subtitleView?.apply {
                visibility = if (words) View.INVISIBLE else View.VISIBLE
                pivotX = width / 2f
                pivotY = height.toFloat()
                scaleX = look.size
                scaleY = look.size
                translationY = -(look.raised + raise) * height
            }
        },
        onRelease = { it.player = null },
        modifier = modifier.onGloballyPositioned { Pip.surface = it.boundsInWindow() },
    )
}

/** Darkens the picture behind the controls. Pure black: the app's own ground would light up the bars around the picture. */
@Composable
fun PlayerScrims(shape: PlayerShape) {
    val g = Color.Black
    Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to g.copy(alpha = 0.85f), 0.26f to g.copy(alpha = 0f), 0.55f to g.copy(alpha = 0f), 1f to g.copy(alpha = 0.92f)))) {
        // The buttons are on the picture itself here.
        if (shape == PlayerShape.Sideways) Box(Modifier.fillMaxSize().background(g.copy(alpha = 0.28f)))
    }
}

/** The way back, what's on, and how to show it. [picture] is whether there's one to show. */
@Composable
fun PlayerTopBar(title: String, subtitle: String?, shape: PlayerShape, close: () -> Unit, modifier: Modifier = Modifier, live: Boolean = false, picture: Boolean = true, fill: Boolean = false, onFill: () -> Unit = {}) {
    Row(modifier.fillMaxWidth().padding(horizontal = shape.margin).padding(top = if (shape == PlayerShape.Wide) 14.dp else 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        RoundButton(Icons.AutoMirrored.Rounded.ArrowBack, "Back", close)
        Column(Modifier.weight(1f).padding(start = 4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Words(title, if (shape == PlayerShape.Wide) 20.sp else 17.sp, Modifier.weight(1f, fill = false), heading = true, lines = 1)
                if (live) Words("LIVE", 10.5.sp, Modifier.background(Wren.live, RoundedCornerShape(5.dp)).padding(horizontal = 6.dp, vertical = 2.dp), weight = FontWeight.Bold, color = Color.White)
            }
            if (!subtitle.isNullOrEmpty()) Words(subtitle, 13.5.sp, color = Wren.cream.copy(alpha = 0.75f), lines = 1)
        }
        if (picture) {
            val activity = LocalContext.current.activity() as? ComponentActivity
            if (activity != null && remember { Pip.supported(activity) }) RoundButton(Icons.Rounded.PictureInPictureAlt, "Picture in picture", { Pip.enter(activity) }, size = 42.dp, filled = false)
            RoundButton(if (fill) Icons.Rounded.CloseFullscreen else Icons.Rounded.OpenInFull, if (fill) "Show the whole picture" else "Fill the screen", onFill, size = 42.dp, filled = false)
        }
    }
}

class PlayerStep(val icon: ImageVector, val name: String, val go: () -> Unit)

/** Play, with a step either side: 10 seconds, or a channel. */
@Composable
fun Transport(paused: Boolean, big: Boolean, back: PlayerStep, ahead: PlayerStep, modifier: Modifier = Modifier, canStep: Boolean = true, toggle: () -> Unit) {
    val step: @Composable (PlayerStep) -> Unit = { s ->
        Press(s.go, enabled = canStep, label = s.name, ring = false) {
            Box(Modifier.size(if (big) 54.dp else 44.dp).background(Color.Black.copy(alpha = if (big) 0.45f else 0f), CircleShape), contentAlignment = Alignment.Center) { Symbol(s.icon, if (big) 31.dp else 25.dp) }
        }
    }
    Row(modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(if (big) 40.dp else 14.dp)) {
        step(back)
        Press(toggle, label = if (paused) "Play" else "Pause", ring = false) {
            Box(Modifier.size(if (big) 70.dp else 54.dp).background(Wren.cream, CircleShape), contentAlignment = Alignment.Center) { Symbol(if (paused) Icons.Rounded.PlayArrow else Icons.Rounded.Pause, if (big) 41.dp else 31.dp, Wren.ink) }
        }
        step(ahead)
    }
}

/** The controls along the bottom, arranged for the room there is. */
@Composable
fun PlayerDeck(shape: PlayerShape, line: @Composable () -> Unit, times: @Composable RowScope.() -> Unit, play: @Composable () -> Unit, buttons: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(horizontal = shape.margin).padding(bottom = if (shape == PlayerShape.Sideways) 4.dp else 12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        line()
        when (shape) {
            // Play stays in the middle, whatever is on either side of it.
            PlayerShape.Wide -> Row(Modifier.fillMaxWidth().padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Row(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(7.dp), content = times)
                play()
                Row(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End)) { buttons() }
            }
            PlayerShape.Sideways -> Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Row(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(7.dp), content = times)
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) { buttons() }
            }
            PlayerShape.Upright -> {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, content = times)
                Box(Modifier.padding(top = 14.dp)) { play() }
                Row(Modifier.fillMaxWidth().padding(top = 18.dp), horizontalArrangement = Arrangement.SpaceEvenly) { buttons() }
            }
        }
    }
}

/** One of the player's menus: at the side of a phone held sideways, along the bottom of an upright one, over the buttons on a tablet. */
@Composable
fun BoxScope.PlayerSheet(shape: PlayerShape, height: Dp, close: () -> Unit, scrolls: Boolean = true, content: @Composable ColumnScope.() -> Unit) {
    val ground = RoundedCornerShape(18.dp)
    val limit = when (shape) { PlayerShape.Wide -> minOf(560.dp, height * 0.66f); PlayerShape.Sideways -> height - 16.dp; PlayerShape.Upright -> height * 0.62f }
    Column(
        Modifier.align(if (shape == PlayerShape.Upright) Alignment.BottomCenter else Alignment.BottomEnd)
            .padding(horizontal = if (shape == PlayerShape.Upright) 10.dp else shape.margin).padding(bottom = if (shape == PlayerShape.Wide) 96.dp else 8.dp)
            .then(if (shape == PlayerShape.Upright) Modifier.fillMaxWidth() else Modifier.width(330.dp))
            .shadow(24.dp, ground).background(MenuGround.copy(alpha = 0.97f), ground).border(1.dp, Color.White.copy(alpha = 0.1f), ground).clip(ground)
            // A tap between its rows isn't one on the picture.
            .clickable(remember { MutableInteractionSource() }, null) {}
            .heightIn(max = limit).then(if (scrolls) Modifier.verticalScroll(rememberScrollState()) else Modifier).padding(8.dp),
    ) { CompositionLocalProvider(LocalCloseMenu provides close) { content() } }
}

/** What's happening, said near the top of the picture. */
@Composable
fun PlayerNote(text: String, done: Boolean, busy: Boolean, modifier: Modifier = Modifier) {
    Row(modifier.padding(horizontal = 20.dp).background(Wren.surfaceHigh.copy(alpha = 0.94f), RoundedCornerShape(19.dp)).border(1.dp, Color.White.copy(alpha = 0.1f), RoundedCornerShape(19.dp))
        .heightIn(min = 38.dp).padding(horizontal = 16.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp)) {
        if (done) Tick(17.dp, Wren.good) else if (busy) WrenSpinner(size = 16.dp)
        Words(text, 14.sp, weight = FontWeight.Medium, align = TextAlign.Center)
    }
}

/** A wait with nothing to look at yet. */
@Composable
fun PlayerWaiting(text: String) {
    Column(Modifier.fillMaxSize().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(18.dp, Alignment.CenterVertically)) {
        WrenSpinner()
        Words(text, 16.sp, Modifier.widthIn(max = 420.dp), color = Wren.secondary, align = TextAlign.Center)
    }
}
