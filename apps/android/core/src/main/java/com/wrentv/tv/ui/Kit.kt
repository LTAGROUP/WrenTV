package com.wrentv.tv.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.Client
import kotlinx.coroutines.android.awaitFrame

// The pages both apps share are drawn with these, as the TV and phone apps
// each have a design library the other doesn't.

/** The app's movement: quick to start, soft to land. */
val WrenEasing = CubicBezierEasing(0.2f, 0.8f, 0.2f, 1f)

/**
 * The TV is showing so few pictures a second (24, in a film) that a short
 * movement is only a few jumps, and each one keeps the remote waiting. What
 * answers the remote goes straight to where it ends up there.
 */
@Composable
fun slowScreen(): Boolean = Client.isTv && (LocalView.current.display?.refreshRate ?: 60f) < 40f

@Composable
fun Words(
    text: String,
    size: TextUnit,
    modifier: Modifier = Modifier,
    weight: FontWeight = FontWeight.Normal,
    color: Color = Wren.cream,
    heading: Boolean = false,
    lines: Int = Int.MAX_VALUE,
    align: TextAlign = TextAlign.Start,
) {
    BasicText(
        text, modifier, maxLines = lines, overflow = TextOverflow.Ellipsis,
        style = TextStyle(color = color, fontSize = size, lineHeight = size * 1.35f, fontWeight = if (heading) FontWeight.Bold else weight,
            fontFamily = if (heading) Figtree else FontFamily.Default, textAlign = align),
    )
}

@Composable
fun Symbol(icon: ImageVector, size: Dp, tint: Color = Wren.cream, modifier: Modifier = Modifier) {
    androidx.compose.foundation.Image(rememberVectorPainter(icon), null, modifier.size(size), colorFilter = ColorFilter.tint(tint))
}

/** Something to press: it sinks under a finger, and grows with a ring where a remote or keyboard points. */
@Composable
fun Press(
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    shape: Shape = CircleShape,
    enabled: Boolean = true,
    label: String? = null,
    ring: Boolean = true,
    grow: Float = 1.04f,
    role: Role = Role.Button,
    content: @Composable BoxScope.(focused: Boolean) -> Unit,
) {
    val source = remember { MutableInteractionSource() }
    val focused by source.collectIsFocusedAsState()
    val pressed by source.collectIsPressedAsState()
    val scale by animateFloatAsState(if (pressed) 0.96f else if (focused && Client.isTv) grow else 1f, if (slowScreen()) snap() else tween(170, easing = WrenEasing), label = "press")
    Box(
        modifier
            .scale(scale)
            .alpha(if (enabled) 1f else 0.4f)
            .then(if (ring && focused) Modifier.border(2.5.dp, Wren.cream, shape).padding(4.dp) else if (ring && Client.isTv) Modifier.padding(4.dp) else Modifier)
            .clip(shape)
            .clickable(source, null, enabled = enabled, role = role, onClick = onClick)
            .then(if (label != null) Modifier.semantics { contentDescription = label } else Modifier),
        contentAlignment = Alignment.Center,
    ) { content(focused) }
}

/** The main action, cream with dark text; or a faint one beside it. */
@Composable
fun Capsule(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    primary: Boolean = false,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    danger: Boolean = false,
    wide: Boolean = false,
    height: Dp = if (Client.isTv) 44.dp else 48.dp,
) {
    Press(onClick, modifier, enabled = enabled, ring = false) { focused ->
        val bright = primary || focused
        val ink = when { danger && focused -> Color.White; bright -> Wren.ink; danger -> Wren.bad; else -> Wren.cream }
        val ground by animateColorAsState(when { danger && focused -> Wren.bad; focused -> Color.White; primary -> if (Client.isTv) Wren.cream.copy(alpha = 0.86f) else Wren.cream; else -> Wren.cream.copy(alpha = 0.11f) }, label = "ground")
        Row(
            Modifier.then(if (wide) Modifier.fillMaxWidth() else Modifier).height(height).background(ground, CircleShape)
                .then(if (bright) Modifier else Modifier.border(1.dp, Wren.cream.copy(alpha = 0.1f), CircleShape))
                .padding(horizontal = if (height > 40.dp) 22.dp else 16.dp),
            horizontalArrangement = Arrangement.spacedBy(9.dp, Alignment.CenterHorizontally), verticalAlignment = Alignment.CenterVertically,
        ) {
            if (icon != null) Symbol(icon, if (height > 40.dp) 20.dp else 17.dp, ink)
            Words(text, if (height > 40.dp) 15.5.sp else 13.5.sp, weight = FontWeight.SemiBold, color = ink, lines = 1)
        }
    }
}

/** Words that do something. */
@Composable
fun LinkWords(text: String, onClick: () -> Unit, modifier: Modifier = Modifier, color: Color = Wren.emberText, enabled: Boolean = true) {
    Press(onClick, modifier, RoundedCornerShape(12.dp), enabled = enabled, ring = false) { focused ->
        Words(text, 15.sp, Modifier.background(if (focused) Wren.cream else Color.Transparent, RoundedCornerShape(12.dp)).padding(horizontal = 12.dp, vertical = if (Client.isTv) 7.dp else 12.dp),
            weight = FontWeight.Medium, color = if (focused) Wren.ink else color, lines = 1)
    }
}

/** An ember switch. Drawn only: whatever it's in is what's pressed. */
@Composable
fun EmberSwitch(on: Boolean, modifier: Modifier = Modifier) {
    val at by animateFloatAsState(if (on) 1f else 0f, tween(200, easing = WrenEasing), label = "switch")
    val track by animateColorAsState(if (on) Wren.ember else Wren.cream.copy(alpha = 0.2f), label = "track")
    Canvas(modifier.size(46.dp, 27.dp)) {
        drawRoundRect(track, cornerRadius = androidx.compose.ui.geometry.CornerRadius(size.height / 2))
        val r = size.height / 2 - 3.dp.toPx()
        drawCircle(Wren.cream, r, Offset(size.height / 2 + (size.width - size.height) * at, size.height / 2))
    }
}

/** A turning ember ring: the apps' one spinner. */
@Composable
fun WrenSpinner(modifier: Modifier = Modifier, size: Dp = 46.dp) {
    val turn by rememberInfiniteTransition(label = "spin").animateFloat(0f, 360f, infiniteRepeatable(tween(900, easing = LinearEasing), RepeatMode.Restart), label = "turn")
    Canvas(modifier.size(size).semantics { contentDescription = "Loading" }) {
        val w = this.size.width / 13
        val box = Size(this.size.width - w, this.size.height - w)
        drawCircle(Wren.cream.copy(alpha = 0.18f), box.width / 2, style = Stroke(w))
        drawArc(Wren.cream, turn - 90, 100f, false, Offset(w / 2, w / 2), box, style = Stroke(w, cap = StrokeCap.Round))
    }
}

/**
 * The one thing to type on a page. On a TV, moving onto it doesn't bring the
 * keyboard up; pressing it does.
 */
@Composable
fun WrenField(
    value: String,
    onValue: (String) -> Unit,
    hint: String,
    modifier: Modifier = Modifier,
    secret: Boolean = false,
    big: Boolean = true,
    align: TextAlign = TextAlign.Center,
    focus: FocusRequester = remember { FocusRequester() },
    onDone: () -> Unit = {},
) {
    val shape = RoundedCornerShape(14.dp)
    val style = TextStyle(color = Wren.cream, fontSize = if (big) 20.sp else 16.sp, fontWeight = FontWeight.Medium, textAlign = align)
    val inner = remember { FocusRequester() }
    var editing by remember { mutableStateOf(false) }
    var typing by remember { mutableStateOf(false) }
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(editing) {
        if (!editing) return@LaunchedEffect
        awaitFrame()
        runCatching { inner.requestFocus() }
        keyboard?.show()
    }
    fun finish(next: Boolean) {
        keyboard?.hide()
        editing = false
        if (Client.isTv) runCatching { focus.requestFocus() }
        if (next) onDone()
    }

    val field = @Composable { m: Modifier ->
        BasicTextField(
            value, onValue, m.fillMaxWidth().onFocusChanged {
                typing = it.isFocused
                if (!it.isFocused && Client.isTv) editing = false
            },
            singleLine = true, textStyle = style, cursorBrush = SolidColor(Wren.ember),
            visualTransformation = if (secret) PasswordVisualTransformation() else VisualTransformation.None,
            keyboardOptions = KeyboardOptions(capitalization = if (secret) KeyboardCapitalization.None else KeyboardCapitalization.Words, autoCorrectEnabled = false,
                keyboardType = if (secret) KeyboardType.Password else KeyboardType.Text, imeAction = ImeAction.Done),
            keyboardActions = KeyboardActions(onDone = { finish(true) }),
            decorationBox = { inside ->
                Box(contentAlignment = if (align == TextAlign.Center) Alignment.Center else if (align == TextAlign.End) Alignment.CenterEnd else Alignment.CenterStart) {
                    if (value.isEmpty()) Words(hint, style.fontSize, Modifier.fillMaxWidth(), color = Wren.secondary, align = align, lines = 1)
                    inside()
                }
            },
        )
    }
    if (!Client.isTv) {
        Box(modifier.defaultMinSize(minHeight = 58.dp).background(Wren.surfaceHigh.copy(alpha = 0.9f), shape)
            .border(BorderStroke(if (typing) 2.dp else 1.dp, if (typing) Wren.emberText else Color.White.copy(alpha = 0.16f)), shape).padding(horizontal = 18.dp),
            contentAlignment = Alignment.Center) { field(Modifier.focusRequester(focus)) }
        return
    }
    Press({ editing = true }, modifier.focusRequester(focus).focusProperties { canFocus = !editing }, shape) { _ ->
        Box(Modifier.fillMaxWidth().height(if (big) 54.dp else 44.dp).background(Wren.surfaceHigh.copy(alpha = 0.9f), shape)
            .border(BorderStroke(if (typing) 2.dp else 1.dp, if (typing) Wren.emberText else Color.White.copy(alpha = 0.16f)), shape).padding(horizontal = 18.dp),
            contentAlignment = Alignment.Center) {
            field(Modifier.focusRequester(inner).focusProperties { canFocus = editing }.onPreviewKeyEvent {
                if (it.key == Key.Back && editing) { if (it.type == androidx.compose.ui.input.key.KeyEventType.KeyUp) finish(false); true } else false
            })
        }
    }
}

/** A tick, for whichever choice is on. */
@Composable
fun Tick(size: Dp = 18.dp, tint: Color = Wren.ember) = Symbol(Icons.Rounded.Check, size, tint)

/** "4.2 GB". */
fun formatBytes(b: Long): String {
    if (b < 1024) return "$b B"
    val units = listOf("KB", "MB", "GB", "TB")
    var v = b / 1024.0
    var i = 0
    while (v >= 1000 && i < units.lastIndex) { v /= 1024; i++ }
    return if (v >= 100) "%.0f %s".format(v, units[i]) else "%.1f %s".format(v, units[i])
}
