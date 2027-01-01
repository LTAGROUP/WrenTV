@file:OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)

package com.wrentv.tv.ui

import android.view.KeyEvent
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import kotlinx.coroutines.android.awaitFrame
import kotlinx.coroutines.delay
import kotlin.math.roundToInt

// The app's own menus, opened beside the button they belong to.

/** Where the card with the remote on it is, for the menu a long press opens beside it. */
object FocusedCard {
    internal var at: LayoutCoordinates? = null
    val bounds: Rect get() = at?.takeIf { it.isAttached }?.boundsInWindow() ?: Rect.Zero
}

class MenuState {
    var open by mutableStateOf(false)
    internal var anchor = Rect.Zero
}

@Composable
fun rememberMenu(): MenuState = remember { MenuState() }

/** Marks the button a menu opens from. */
fun Modifier.menuAnchor(m: MenuState): Modifier = onGloballyPositioned { m.anchor = it.boundsInWindow() }

/**
 * A press that was already down when a window opened: its release isn't a
 * click on whatever has focus there.
 */
@Composable
fun Modifier.ignoreHeldOk(): Modifier {
    var armed by remember { mutableStateOf(false) }
    return onPreviewKeyEvent {
        val k = it.nativeKeyEvent
        if (k.keyCode != KeyEvent.KEYCODE_DPAD_CENTER && k.keyCode != KeyEvent.KEYCODE_ENTER && k.keyCode != KeyEvent.KEYCODE_NUMPAD_ENTER) return@onPreviewKeyEvent false
        if (k.action == KeyEvent.ACTION_DOWN && k.repeatCount == 0) armed = true
        !armed
    }
}

/** The menu itself: under its button, [above] it as the player's are, or [beside] the card it's about. */
@Composable
fun Menu(m: MenuState, above: Boolean = false, beside: Boolean = false, width: Dp? = null, minWidth: Dp = 220.dp, onClose: () -> Unit = {}, content: @Composable ColumnScope.() -> Unit) {
    if (!m.open) return
    fun close() { m.open = false; onClose() }
    Dialog(::close, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        // Nothing darkens: the page or the film stays as it was.
        (LocalView.current.parent as? DialogWindowProvider)?.window?.setDimAmount(0f)
        val group = remember { FocusRequester() }
        val show = remember { Animatable(0f) }
        // The remote is always on a line in here. A slow TV can turn the first
        // ask down, as the window isn't ready, and the line it's on can go when
        // a list is refreshed.
        val start = remember { MenuStart() }
        var inside by remember { mutableStateOf(false) }
        val slow = slowScreen()
        LaunchedEffect(inside) {
            repeat(if (slow) 1 else 3) { awaitFrame() }
            while (!inside) {
                start.line?.let { runCatching { it.requestFocus() }; delay(50) }
                if (!inside) runCatching { group.requestFocus() }
                delay(50)
            }
        }
        val scroll = rememberScrollState()
        LaunchedEffect(Unit) { if (slow) show.snapTo(1f) else show.animateTo(1f, tween(180, easing = WrenEasing)) }
        val shape = RoundedCornerShape(16.dp)
        Layout({
            Box(
                Modifier.ignoreHeldOk().graphicsLayer { alpha = show.value; translationY = (1 - show.value) * (if (above) 10 else -10).dp.toPx() }
                    .background(Color(0xF7201D25), shape).border(1.dp, Color.White.copy(alpha = 0.1f), shape),
            ) {
                CompositionLocalProvider(LocalBringIntoViewSpec provides KeepNextLine, LocalMenuStart provides start) {
                    Column(
                        Modifier.padding(6.dp)
                            .then(if (width != null) Modifier.width(width) else Modifier.width(IntrinsicSize.Max).widthIn(min = minWidth, max = 420.dp))
                            .onFocusChanged { inside = it.hasFocus }.focusRequester(group).focusGroup().verticalScroll(scroll), content = content,
                    )
                }
                if (scroll.canScrollBackward) MoreLines(Icons.Rounded.KeyboardArrowUp, Modifier.align(Alignment.TopEnd))
                if (scroll.canScrollForward) MoreLines(Icons.Rounded.KeyboardArrowDown, Modifier.align(Alignment.BottomEnd))
            }
        }, Modifier.fillMaxSize()) { parts, box ->
            val edge = 24.dp.roundToPx()
            val gap = 10.dp.roundToPx()
            val a = m.anchor
            val room = if (beside) box.maxHeight - edge * 2 else if (above) (a.top - gap - edge).roundToInt() else box.maxHeight - edge - (a.bottom + gap).roundToInt()
            // A long list covers its button rather than show only a few lines.
            val p = parts[0].measure(box.copy(minWidth = 0, minHeight = 0, maxHeight = room.coerceAtLeast(minOf(400.dp.roundToPx(), box.maxHeight - edge * 2))))
            val right = a.right + gap + p.width <= box.maxWidth - edge
            val x = (if (beside) (if (right) a.right + gap else a.left - gap - p.width) else if (above) a.center.x - p.width / 2 else if (a.left > box.maxWidth / 2) a.right - p.width else a.left).roundToInt()
            val y = (if (beside) a.top.coerceAtMost((box.maxHeight - edge - p.height).toFloat()) else if (above) a.top - gap - p.height else a.bottom + gap).roundToInt()
            layout(box.maxWidth, box.maxHeight) { p.place(x.coerceIn(edge, maxOf(edge, box.maxWidth - edge - p.width)), y.coerceIn(edge, maxOf(edge, box.maxHeight - edge - p.height))) }
        }
    }
}

/** The line a menu starts on. */
private class MenuStart { var line: FocusRequester? = null }
private val LocalMenuStart = staticCompositionLocalOf { MenuStart() }

/** Keeps the line before and after the one with the remote in view, and what's over the first. */
private val KeepNextLine = object : BringIntoViewSpec {
    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float {
        val margin = minOf(size, (containerSize - size) / 2).coerceAtLeast(0f)
        return when {
            offset < margin -> offset - margin
            offset + size > containerSize - margin -> offset + size - containerSize + margin
            else -> 0f
        }
    }
}

/** Says a menu goes on past its edge. */
@Composable
private fun MoreLines(arrow: ImageVector, modifier: Modifier) =
    Box(modifier.padding(horizontal = 12.dp, vertical = 6.dp).background(Color(0xFF3A3642), CircleShape).padding(horizontal = 14.dp)) { Symbol(arrow, 18.dp, Wren.cream) }

/** One line of a menu. [selected] is null where nothing in the menu is ticked. */
@Composable
fun MenuRow(
    title: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    detail: String? = null,
    icon: ImageVector? = null,
    selected: Boolean? = null,
    trailing: String? = null,
    isNew: Boolean = false,
    spinning: Boolean = false,
    danger: Boolean = false,
    /** Starts here when the menu opens; the ticked line does by itself. */
    first: Boolean = selected == true,
) {
    val here = remember { FocusRequester() }
    if (first) {
        val start = LocalMenuStart.current
        DisposableEffect(Unit) {
            start.line = here
            onDispose { if (start.line === here) start.line = null }
        }
        val slow = slowScreen()
        LaunchedEffect(Unit) { repeat(if (slow) 1 else 2) { awaitFrame() }; runCatching { here.requestFocus() } }
    }
    Press(onClick, modifier.fillMaxWidth().focusRequester(here), RoundedCornerShape(10.dp), ring = false, grow = 1f) { focused ->
        val ink = if (focused) Wren.ink else if (danger) Color(0xFFF2655A) else Wren.cream
        Row(
            Modifier.fillMaxWidth().background(if (focused) Wren.cream else Color.Transparent, RoundedCornerShape(10.dp)).heightIn(min = 40.dp).padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Box(Modifier.size(19.dp), contentAlignment = Alignment.Center) {
                when {
                    spinning -> WrenSpinner(size = 16.dp)
                    icon != null -> Symbol(icon, 19.dp, ink.copy(alpha = if (danger) 1f else 0.8f))
                    selected == true -> Tick(18.dp)
                }
            }
            Column(Modifier.weight(1f)) {
                Words(title, 15.sp, weight = if (selected == true) FontWeight.SemiBold else FontWeight.Medium, color = ink, lines = 1)
                if (!detail.isNullOrEmpty()) Words(detail, 12.5.sp, color = if (focused) Wren.ink.copy(alpha = 0.7f) else Wren.secondary, lines = 1)
            }
            if (isNew) Words("New", 11.sp, Modifier.background(Wren.ember, CircleShape).padding(horizontal = 7.dp, vertical = 1.dp), weight = FontWeight.Bold, color = Color.White)
            if (trailing != null) Words(trailing, 13.sp, color = if (focused) Wren.ink.copy(alpha = 0.7f) else Wren.secondary, lines = 1)
        }
    }
}

@Composable
fun MenuDivider() = Box(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 5.dp).height(1.dp).background(Color.White.copy(alpha = 0.09f)))

/** [note] is said at the other end of the line. */
@Composable
fun MenuHeading(text: String, note: String? = null) {
    Row(Modifier.fillMaxWidth().padding(start = 10.dp, end = 10.dp, top = 6.dp, bottom = 4.dp), horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        Words(text, 12.5.sp, Modifier.weight(1f), weight = FontWeight.SemiBold, color = Wren.secondary, lines = 1)
        if (note != null) Words(note, 12.5.sp, color = Wren.secondary.copy(alpha = 0.8f), lines = 1)
    }
}

/** A chip that opens a list to pick one thing from. */
@Composable
fun <T> PickChip(options: List<Pair<T, String>>, selection: T, onPick: (T) -> Unit, modifier: Modifier = Modifier, icon: ImageVector? = null, on: Boolean = false) {
    val m = rememberMenu()
    Chip(options.firstOrNull { it.first == selection }?.second ?: options.firstOrNull()?.second ?: "", on, { m.open = true }, modifier.menuAnchor(m), icon, opens = true)
    Menu(m) { options.forEach { (v, name) -> MenuRow(name, { m.open = false; onPick(v) }, selected = v == selection) } }
}
