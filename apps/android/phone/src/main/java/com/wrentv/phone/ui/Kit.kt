package com.wrentv.phone.ui

import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.Brush
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Cancel
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.DpOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.ui.EmberSwitch
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenEasing
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.holdLast
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

// The app's own controls, shared by the pages and the player so they look and
// move the same everywhere.

/** A round icon button. */
@Composable
fun RoundButton(
    icon: ImageVector, name: String, onClick: () -> Unit, modifier: Modifier = Modifier,
    size: Dp = 44.dp, on: Boolean = false, filled: Boolean = true, enabled: Boolean = true, solid: Boolean = false,
) {
    Press(onClick, modifier, enabled = enabled, label = name, ring = false) {
        Box(
            Modifier.size(size).background(if (filled) Wren.background.copy(alpha = if (solid) 0.66f else 0.34f) else Color.Transparent, CircleShape)
                .background(if (on) Wren.ember.copy(alpha = 0.22f) else Wren.cream.copy(alpha = if (filled) 0.13f else 0f), CircleShape)
                .then(if (filled && !on) Modifier.border(1.dp, Wren.cream.copy(alpha = 0.1f), CircleShape) else Modifier),
            contentAlignment = Alignment.Center,
        ) { Symbol(icon, size * 0.48f, if (on) Wren.emberText else Wren.cream) }
    }
}

// Menus

/** How many menus are open, which dims the page behind them. */
private var menus by mutableIntStateOf(0)

/** Drawn over the app while a menu is open. */
@Composable
fun MenuDim() {
    val dim by animateFloatAsState(if (menus > 0) 0.5f else 0f, tween(220), label = "dim")
    if (dim > 0f) Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = dim)))
}

val MenuGround = Color(0xFF201D25)

/** Closes the menu a row is in. */
val LocalCloseMenu = compositionLocalOf<() -> Unit> { {} }

/** The app's one menu, beside whatever it's put in a box with. */
@Composable
fun PopMenu(open: Boolean, close: () -> Unit, width: Dp = 280.dp, offset: DpOffset = DpOffset(0.dp, 6.dp), content: @Composable ColumnScope.() -> Unit) {
    if (open) DisposableEffect(Unit) { menus++; onDispose { menus-- } }
    // Lined up with what it's beside, but never against the edge of the screen.
    var left by remember { mutableFloatStateOf(0f) }
    Spacer(Modifier.onGloballyPositioned { left = it.positionInWindow().x })
    val x = with(LocalDensity.current) { left.toDp() }
    val margin = 12.dp
    val shift = x.coerceIn(margin, (LocalConfiguration.current.screenWidthDp.dp - width - margin).coerceAtLeast(margin)) - x
    DropdownMenu(
        open, close, Modifier.width(width).heightIn(max = (LocalConfiguration.current.screenHeightDp - 130).coerceAtLeast(240).dp), offset = DpOffset(offset.x + shift, offset.y), shape = RoundedCornerShape(20.dp), containerColor = MenuGround,
        tonalElevation = 0.dp, shadowElevation = 14.dp, border = BorderStroke(1.dp, Color.White.copy(alpha = 0.09f)),
    ) {
        CompositionLocalProvider(LocalCloseMenu provides close) { Column(Modifier.padding(horizontal = 8.dp), content = content) }
    }
}

/** A button of any look that opens a menu. */
@Composable
fun MenuButton(width: Dp = 280.dp, modifier: Modifier = Modifier, menu: @Composable ColumnScope.() -> Unit, button: @Composable (open: () -> Unit) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box(modifier) {
        button { open = true }
        PopMenu(open, { open = false }, width, content = menu)
    }
}

/** One line of a menu. */
@Composable
fun MenuRow(
    title: String, onClick: () -> Unit, icon: ImageVector? = null, detail: String? = null, selected: Boolean? = null, trailing: String? = null,
    isNew: Boolean = false, busy: Boolean = false, keepsOpen: Boolean = false, danger: Boolean = false, enabled: Boolean = true,
) {
    val close = LocalCloseMenu.current
    Row(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).clickable(enabled = enabled, role = Role.Button) { if (!keepsOpen) close(); onClick() }
            .then(if (selected != null) Modifier.semantics { this.selected = selected } else Modifier)
            .heightIn(min = 46.dp).padding(horizontal = 10.dp, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(Modifier.size(22.dp), contentAlignment = Alignment.Center) {
            when {
                busy -> WrenSpinner(size = 18.dp)
                icon != null -> Symbol(icon, 21.dp, if (danger) Wren.bad else Wren.secondary)
                selected == true -> Symbol(Icons.Rounded.Check, 20.dp, Wren.emberText)
            }
        }
        Column(Modifier.weight(1f)) {
            Words(title, 16.sp, weight = if (selected == true) FontWeight.SemiBold else FontWeight.Medium, color = if (danger) Wren.bad else Wren.cream, lines = 2)
            if (!detail.isNullOrEmpty()) Words(detail, 13.sp, color = Wren.secondary, lines = 2)
        }
        if (isNew) Words("New", 11.sp, Modifier.background(Wren.ember, CircleShape).padding(horizontal = 7.dp, vertical = 2.dp), weight = FontWeight.Bold, color = Color.White)
        if (trailing != null) Words(trailing, 13.sp, color = Wren.secondary, lines = 1)
    }
}

@Composable
fun MenuDivider() = Box(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 5.dp).height(1.dp).background(Color.White.copy(alpha = 0.09f)))

@Composable
fun MenuHeading(text: String, note: String? = null) {
    Row(Modifier.fillMaxWidth().padding(start = 10.dp, end = 10.dp, top = 8.dp, bottom = 4.dp).semantics { heading() }, horizontalArrangement = Arrangement.SpaceBetween) {
        Words(text, 13.sp, weight = FontWeight.SemiBold, color = Wren.secondary, lines = 1)
        if (note != null) Words(note, 13.sp, color = Wren.secondary, lines = 1)
    }
}

// Choices

/** A choice on a page: cream when it's on. */
@Composable
fun Chip(text: String, selected: Boolean, icon: ImageVector? = null, more: Boolean = false, onClick: () -> Unit) {
    val ink = if (selected) Wren.ink else Wren.cream
    Press(onClick, ring = false) {
        Row(
            Modifier.height(37.dp).background(if (selected) Wren.cream else Color.White.copy(alpha = 0.08f), CircleShape).padding(horizontal = 14.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (icon != null) Symbol(icon, 17.dp, ink)
            Words(text, 15.sp, weight = if (selected) FontWeight.SemiBold else FontWeight.Medium, color = ink, lines = 1)
            if (more) Symbol(Icons.Rounded.KeyboardArrowDown, 18.dp, if (selected) Wren.ink else Wren.secondary)
        }
    }
}

/** A chip that opens a menu of choices. */
@Composable
fun <T> ChipMenu(icon: ImageVector, options: List<Pair<T, String>>, selected: T, width: Dp = 240.dp, pick: (T) -> Unit) {
    MenuButton(width, menu = { options.forEach { (v, name) -> MenuRow(name, { pick(v) }, selected = v == selected) } }) { open ->
        Chip(options.firstOrNull { it.first == selected }?.second ?: options.firstOrNull()?.second.orEmpty(), false, icon, more = true, onClick = open)
    }
}

/** The page's choices in one row, scrolling when they don't fit. */
@Composable
fun ChipRow(modifier: Modifier = Modifier, chips: @Composable RowScope.() -> Unit) {
    Row(modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = metrics().gutter),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp), content = chips)
}

/** A few choices side by side, one of them on. */
@Composable
fun <T> Segments(options: List<Pair<T, String>>, selected: T, modifier: Modifier = Modifier, pick: (T) -> Unit) {
    Row(modifier.background(Wren.cream.copy(alpha = 0.08f), RoundedCornerShape(11.dp)).padding(3.dp)) {
        options.forEach { (v, name) ->
            val on = v == selected
            Box(
                Modifier.height(34.dp).clip(RoundedCornerShape(8.dp)).background(Wren.cream.copy(alpha = if (on) 0.17f else 0f)).clickable { pick(v) }
                    .semantics { this.selected = on }.padding(horizontal = 12.dp),
                contentAlignment = Alignment.Center,
            ) { Words(name, 14.5.sp, weight = if (on) FontWeight.SemiBold else FontWeight.Normal, color = if (on) Wren.cream else Wren.secondary, lines = 1) }
        }
    }
}

/** A large switch between a page's views: the open one in ember. */
@Composable
fun <T> ViewSwitch(options: List<Triple<T, String, ImageVector>>, selected: T, modifier: Modifier = Modifier, pick: (T) -> Unit) {
    Row(modifier.background(Wren.surfaceHigh, CircleShape).border(1.dp, Color.White.copy(alpha = 0.12f), CircleShape).padding(4.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        options.forEach { (key, label, icon) ->
            val on = key == selected
            val ground by animateColorAsState(if (on) Wren.ember else Color.Transparent, tween(150), label = "view")
            Row(
                Modifier.weight(1f, fill = false).widthIn(max = 180.dp).height(42.dp).clip(CircleShape).background(ground).clickable { pick(key) }.semantics { this.selected = on }.padding(horizontal = 24.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp, Alignment.CenterHorizontally),
            ) {
                Symbol(icon, 19.dp, if (on) Color.White else Wren.secondary)
                Words(label, 16.sp, weight = FontWeight.SemiBold, color = if (on) Color.White else Wren.secondary, lines = 1)
            }
        }
    }
}

/** Where you type to look for something on a page. */
@Composable
fun FindField(hint: String, text: String, onText: (String) -> Unit, modifier: Modifier = Modifier) {
    val focus = LocalFocusManager.current
    Row(
        modifier.height(46.dp).background(Wren.surfaceHigh, CircleShape).border(1.dp, Color.White.copy(alpha = 0.11f), CircleShape).padding(start = 15.dp, end = 5.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp),
    ) {
        Symbol(Icons.Rounded.Search, 21.dp, Wren.secondary)
        PlainField(text, onText, hint, Modifier.weight(1f)) { focus.clearFocus() }
        if (text.isNotEmpty()) RoundButton(Icons.Rounded.Cancel, "Clear", { onText("") }, size = 38.dp, filled = false)
    }
}

/** A line to type in, with no box of its own. */
@Composable
fun PlainField(text: String, onText: (String) -> Unit, hint: String, modifier: Modifier = Modifier, action: ImeAction = ImeAction.Search, type: KeyboardType = KeyboardType.Text, onDone: () -> Unit) {
    BasicTextField(
        text, onText, modifier.semantics { contentDescription = hint }, singleLine = true, textStyle = TextStyle(color = Wren.cream, fontSize = 16.sp), cursorBrush = SolidColor(Wren.ember),
        keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, imeAction = action, keyboardType = type), keyboardActions = KeyboardActions { onDone() },
        decorationBox = { inside ->
            Box(contentAlignment = Alignment.CenterStart) {
                if (text.isEmpty()) Words(hint, 16.sp, color = Wren.secondary, lines = 1)
                inside()
            }
        },
    )
}

// Marks

/** A word on a card's artwork. */
@Composable
fun CardTag(text: String, modifier: Modifier = Modifier, quiet: Boolean = false) {
    Words(text, 11.sp, modifier.background(if (quiet) Wren.background.copy(alpha = 0.8f) else Wren.ember, RoundedCornerShape(6.dp)).padding(horizontal = 7.dp, vertical = 2.dp),
        weight = FontWeight.Bold, color = Color.White, lines = 1)
}

@Composable
fun WatchedTick(modifier: Modifier = Modifier) {
    Box(modifier.size(22.dp).shadow(3.dp, CircleShape).background(Wren.ember, CircleShape).semantics { contentDescription = "Watched" }, contentAlignment = Alignment.Center) {
        Symbol(Icons.Rounded.Check, 15.dp, Color.White)
    }
}

/** A small quality tag ("4K", "DOLBY VISION"). */
@Composable
fun Badge(text: String) {
    Words(text.uppercase(), 10.sp, Modifier.background(Color.White.copy(alpha = 0.16f), RoundedCornerShape(4.dp)).padding(horizontal = 6.dp, vertical = 3.dp), weight = FontWeight.Bold, lines = 1)
}

@Composable
fun Loading(modifier: Modifier = Modifier.fillMaxSize()) = Box(modifier, contentAlignment = Alignment.Center) { WrenSpinner() }

/** An icon, a title and a line of help, where there's nothing else to show. */
@Composable
fun EmptyState(icon: ImageVector, title: String, message: String? = null, modifier: Modifier = Modifier.fillMaxWidth().padding(top = 120.dp)) {
    Column(modifier.padding(horizontal = 32.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(7.dp)) {
        Symbol(icon, 46.dp, Wren.secondary)
        Words(title, 21.sp, Modifier.padding(top = 4.dp), heading = true, align = TextAlign.Center)
        if (message != null) Words(message, 15.sp, Modifier.widthIn(max = 420.dp), color = Wren.secondary, align = TextAlign.Center)
    }
}

// Rows in cards, for the settings and list pages

/** Rows on one card, with a name over them and a note under. */
@Composable
fun RowCard(modifier: Modifier = Modifier, title: String? = null, note: String? = null, content: @Composable ColumnScope.() -> Unit) {
    Column(modifier.fillMaxWidth()) {
        if (title != null) Words(title, 18.sp, Modifier.padding(start = 4.dp, bottom = 9.dp).semantics { heading() }, heading = true)
        Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(Wren.surface).border(1.dp, Color.White.copy(alpha = 0.05f), RoundedCornerShape(16.dp)), content = content)
        if (note != null) Words(note, 13.sp, Modifier.padding(start = 6.dp, end = 6.dp, top = 8.dp), color = Wren.secondary)
    }
}

@Composable
fun RowLine(inset: Dp = 16.dp) = Box(Modifier.fillMaxWidth().padding(start = inset).height(1.dp).background(Color.White.copy(alpha = 0.07f)))

/** A line of a card: a name with what it does under it, and something at its end. */
@Composable
fun CardRow(
    title: String, detail: String? = null, icon: ImageVector? = null, onClick: (() -> Unit)? = null, danger: Boolean = false, enabled: Boolean = true,
    line: Boolean = false, end: @Composable RowScope.() -> Unit = {},
) {
    if (line) RowLine(if (icon != null) 55.dp else 16.dp)
    Row(
        Modifier.fillMaxWidth().then(if (onClick != null) Modifier.clickable(enabled = enabled, role = Role.Button, onClick = onClick) else Modifier)
            .heightIn(min = 54.dp).padding(horizontal = 16.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        if (icon != null) Symbol(icon, 23.dp, if (danger) Wren.bad else Wren.secondary)
        Column(Modifier.weight(1f)) {
            Words(title, 16.sp, weight = FontWeight.Medium, color = (if (danger) Wren.bad else Wren.cream).copy(alpha = if (enabled) 1f else 0.4f))
            if (!detail.isNullOrEmpty()) Words(detail, 13.sp, color = Wren.secondary)
        }
        end()
    }
}

/** A row that opens a page, with a word at its end. */
@Composable
fun LinkRow(title: String, icon: ImageVector? = null, note: String? = null, detail: String? = null, line: Boolean = false, onClick: () -> Unit) =
    CardRow(title, detail, icon, onClick, line = line) {
        if (note != null) Words(note, 14.sp, color = Wren.secondary, lines = 1)
        Symbol(Icons.Rounded.ChevronRight, 21.dp, Wren.secondary.copy(alpha = 0.7f))
    }

/** A row that's on or off. */
@Composable
fun SwitchRow(title: String, on: Boolean, detail: String? = null, icon: ImageVector? = null, line: Boolean = false, enabled: Boolean = true, set: (Boolean) -> Unit) {
    CardRow(title, detail, icon, { set(!on) }, line = line, enabled = enabled) { EmberSwitch(on) }
}

/** A row whose choice opens a menu. */
@Composable
fun <T> ChoiceRow(title: String, options: List<Pair<T, String>>, selected: T, detail: String? = null, icon: ImageVector? = null, line: Boolean = false, width: Dp = 260.dp, pick: (T) -> Unit) {
    var open by remember { mutableStateOf(false) }
    CardRow(title, detail, icon, { open = true }, line = line) {
        Box {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                Words(options.firstOrNull { it.first == selected }?.second.orEmpty(), 15.sp, Modifier.widthIn(max = 170.dp), color = Wren.secondary, lines = 1)
                Symbol(Icons.Rounded.KeyboardArrowDown, 20.dp, Wren.secondary)
            }
            PopMenu(open, { open = false }, width) { options.forEach { (v, name) -> MenuRow(name, { pick(v) }, selected = v == selected) } }
        }
    }
}

/** An amount picked by sliding. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WrenSlider(value: Float, onValue: (Float) -> Unit, modifier: Modifier = Modifier, range: ClosedFloatingPointRange<Float> = 0f..1f, steps: Int = 0, onDone: () -> Unit = {}) {
    val source = remember { MutableInteractionSource() }
    Slider(
        value, onValue, modifier.height(36.dp), valueRange = range, steps = steps, onValueChangeFinished = onDone, interactionSource = source,
        thumb = { Box(Modifier.size(20.dp).shadow(3.dp, CircleShape).background(Wren.cream, CircleShape)) },
        track = { s ->
            val at = ((s.value - range.start) / (range.endInclusive - range.start)).coerceIn(0f, 1f)
            Box(Modifier.fillMaxWidth().height(4.dp).background(Wren.cream.copy(alpha = 0.2f), CircleShape)) {
                Box(Modifier.fillMaxWidth(at).height(4.dp).background(Wren.ember, CircleShape))
            }
        },
        colors = SliderDefaults.colors(),
    )
}

/** A page that slides up from the bottom. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun Sheet(close: () -> Unit, title: String? = null, whole: Boolean = false, content: @Composable ColumnScope.() -> Unit) {
    ModalBottomSheet(close, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = whole), containerColor = MenuGround, contentColor = Wren.cream, scrimColor = Color.Black.copy(alpha = 0.55f)) {
        CompositionLocalProvider(LocalCloseMenu provides close) {
            Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 14.dp).padding(bottom = 20.dp).navigationBarsPadding()) {
                if (title != null) Words(title, 21.sp, Modifier.padding(start = 10.dp, end = 10.dp, bottom = 10.dp).semantics { heading() }, heading = true)
                content()
            }
        }
    }
}

/** Asks before doing something that can't be taken back. */
@Composable
fun AskSheet(title: String, message: String?, action: String, close: () -> Unit, danger: Boolean = true, act: () -> Unit) = Sheet(close, title, whole = true) {
    if (message != null) Words(message, 15.sp, Modifier.padding(start = 10.dp, end = 10.dp, bottom = 18.dp), color = Wren.secondary)
    com.wrentv.tv.ui.Capsule(action, { close(); act() }, primary = !danger, danger = danger, wide = true)
    Spacer(Modifier.height(10.dp))
    com.wrentv.tv.ui.Capsule("Cancel", close, wide = true)
}

// Words at the bottom of the screen

class Notices(private val scope: CoroutineScope) {
    var text by mutableStateOf<String?>(null)
        private set
    private var hide: Job? = null

    fun show(t: String?) {
        if (t.isNullOrBlank()) return
        text = t
        hide?.cancel()
        hide = scope.launch { delay(3200); text = null }
    }

    @Composable
    fun Host(bottom: Dp = 84.dp) {
        Box(Modifier.fillMaxSize().navigationBarsPadding().padding(start = 32.dp, end = 32.dp, bottom = bottom), contentAlignment = Alignment.BottomCenter) {
            AnimatedVisibility(text != null, enter = fadeIn(tween(250)) + slideInVertically(tween(300, easing = WrenEasing)) { it / 3 }, exit = fadeOut(tween(250))) {
                Words(
                    holdLast(text).orEmpty(), 15.sp,
                    Modifier.shadow(14.dp, RoundedCornerShape(24.dp)).background(Wren.raisedHigh, RoundedCornerShape(24.dp)).border(1.dp, Color.White.copy(alpha = 0.1f), RoundedCornerShape(24.dp))
                        .padding(horizontal = 18.dp, vertical = 11.dp),
                    weight = FontWeight.Medium, align = TextAlign.Center,
                )
            }
        }
    }
}

val LocalNotices = staticCompositionLocalOf<Notices> { error("no Notices") }

@Composable
fun Gap(h: Dp) = Spacer(Modifier.height(h))

/** The arrow back over a page's artwork, clear of the menu on a tablet. */
@Composable
fun BoxScope.FloatingBack() {
    val nav = LocalNavigator.current
    // A page opened from a tablet's menu has nothing to go back to.
    if (nav.stack().isEmpty()) return
    if (!LocalTopMenu.current) TopShade(104.dp)
    RoundButton(Icons.AutoMirrored.Rounded.ArrowBack, "Back", { nav.back() }, Modifier.align(Alignment.TopStart).pageTop().padding(start = metrics().gutter - 4.dp, top = 6.dp), size = 42.dp, solid = true)
}

/** Darkens the top of a phone's page once it has scrolled, so the clock and what floats there stay readable over it. */
@Composable
fun BoxScope.TopShade(height: Dp) {
    val shown by animateFloatAsState(if (LocalPageScroll.current.solid) 1f else 0f, tween(220), label = "shade")
    if (shown > 0f) Box(Modifier.align(Alignment.TopCenter).fillMaxWidth().height(height).graphicsLayer { alpha = shown }
        .background(Brush.verticalGradient(0f to Wren.background.copy(alpha = 0.94f), 0.62f to Wren.background.copy(alpha = 0.72f), 1f to Color.Transparent)))
}
