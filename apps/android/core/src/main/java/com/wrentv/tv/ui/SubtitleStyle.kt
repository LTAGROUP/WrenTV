package com.wrentv.tv.ui

import android.content.Context
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.fromHtml
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.DialogWindowProvider
import com.wrentv.tv.data.Client
import com.wrentv.tv.data.json
import com.wrentv.tv.player.SubtitleShift
import kotlinx.coroutines.android.awaitFrame
import kotlinx.serialization.Serializable
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.roundToInt

/** How subtitles look, on this device: the file's own and those found online. */
@Serializable
data class SubtitleStyle(
    val size: Float = 1f,
    val tint: Tint = Tint.white,
    /** A color of the viewer's own, "#FF8800", in place of the tint. */
    val hex: String? = null,
    /** How solid the black behind the words is. */
    val background: Float = 0f,
    val edge: Edge = Edge.outline,
    val place: Place = Place.picture,
    /** How far up from where they rest, as a part of the picture's height. */
    val raised: Float = 0f,
    /** Heavier letters. */
    val bold: Boolean = false,
) {
    @Suppress("EnumEntryName")
    enum class Tint(val color: Color) {
        white(Color.White), yellow(Color(1f, 0.9f, 0.3f)), grey(Color(0.76f, 0.76f, 0.76f)), cyan(Color(0.5f, 0.93f, 1f)), green(Color(0.55f, 0.96f, 0.58f))
    }

    @Suppress("EnumEntryName")
    enum class Edge { outline, shadow, none }

    /** What the lowest line rests on: near the foot of the picture, or the very edge of the screen. */
    @Suppress("EnumEntryName")
    enum class Place { picture, screen }

    val color: Color get() = hex?.let(::hex)?.let { Color(0xFF000000 or it.drop(1).toLong(16)) } ?: tint.color

    /**
     * How far a line sits from the screen's bottom edge. [usual] is its place
     * near the foot of the picture, and [clear] what the controls need under it.
     */
    fun bottom(usual: Dp, clear: Dp, height: Dp): Dp = maxOf(if (place == Place.screen) height * 0.008f else usual, clear) + height * raised

    companion object {
        /** What someone typed as a color: "f80", "#FF8800". Null when it isn't one. */
        fun hex(typed: String): String? {
            var t = typed.trim().removePrefix("#").uppercase()
            if (t.length == 3) t = t.map { "$it$it" }.joinToString("")
            return if (t.length == 6 && t.all { it in '0'..'9' || it in 'A'..'F' }) "#$t" else null
        }

        val sizes = listOf(Triple(0.4f, "Tiny", "XXS"), Triple(0.55f, "Extra small", "XS"), Triple(0.75f, "Small", "S"), Triple(1f, "Medium", "M"), Triple(1.3f, "Large", "L"), Triple(1.65f, "Extra large", "XL"))
        const val HIGHEST = 0.3f
    }
}

/** The look in use, kept on this device. */
object SubtitleLook {
    private const val KEY = "subtitleStyle"
    private var saved: android.content.SharedPreferences? = null

    var style by mutableStateOf(SubtitleStyle())
        private set

    fun load(context: Context) {
        val p = context.applicationContext.getSharedPreferences(KEY, Context.MODE_PRIVATE)
        saved = p
        p.getString(KEY, null)?.let { s -> runCatching { json.decodeFromString<SubtitleStyle>(s) }.getOrNull()?.let { style = it } }
    }

    fun set(s: SubtitleStyle) {
        if (s == style) return
        style = s
        saved?.edit()?.putString(KEY, json.encodeToString(SubtitleStyle.serializer(), s))?.apply()
    }
}

/** The words of a line as the server sends them, which of them lean kept. */
fun cueWords(text: String): AnnotatedString = AnnotatedString.fromHtml(text.trimEnd().replace("\n", "<br>")).let { it.subSequence(0, it.text.trimEnd().length) }

/** A line of subtitles as the app draws it. [height] is the picture's, which the letters grow with. */
@Composable
fun CueText(text: AnnotatedString, style: SubtitleStyle, height: Dp, modifier: Modifier = Modifier) {
    val size = max(max(height.value * 0.048f, 15f) * style.size, 8f)
    val px = with(LocalDensity.current) { size.dp.toPx() }
    // In dp whatever the system's text size: the viewer sets this one here.
    val letters = with(LocalDensity.current) { size.dp.toSp() }
    val base = TextStyle(fontSize = letters, lineHeight = letters * 1.25f, fontWeight = if (style.bold) FontWeight.ExtraBold else FontWeight.SemiBold, textAlign = TextAlign.Center)
    Box(modifier.padding(horizontal = 24.dp).background(Color.Black.copy(alpha = style.background), RoundedCornerShape((size * 0.2f).dp)).padding(horizontal = (size * 0.35f).dp, vertical = (size * 0.12f).dp)) {
        if (style.edge == SubtitleStyle.Edge.outline) {
            BasicText(text, style = base.copy(color = Color.Black, drawStyle = Stroke(max(1.6f, px * 0.1f), join = StrokeJoin.Round)))
        }
        val shadow = when (style.edge) {
            SubtitleStyle.Edge.none -> null
            SubtitleStyle.Edge.shadow -> Shadow(Color.Black.copy(alpha = 0.9f), Offset(0f, px * 0.06f), px * 0.12f)
            SubtitleStyle.Edge.outline -> Shadow(Color.Black.copy(alpha = 0.7f), Offset.Zero, px * 0.12f)
        }
        BasicText(text, style = base.copy(color = style.color, shadow = shadow))
    }
}

/** The look on a made-up scene. */
@Composable
fun SubtitlePreview(modifier: Modifier = Modifier) {
    val style = SubtitleLook.style
    Box(modifier.fillMaxWidth().height(170.dp).clip(RoundedCornerShape(12.dp))
        .background(Brush.verticalGradient(listOf(Color(0.16f, 0.22f, 0.36f), Color(0.72f, 0.45f, 0.36f), Color(0.93f, 0.78f, 0.6f)))), contentAlignment = Alignment.BottomCenter) {
        CueText(AnnotatedString("I’ll meet you by the harbor\nbefore the lights go out."), style, 400.dp, Modifier.padding(bottom = ((if (style.place == SubtitleStyle.Place.screen) 1 else 18) + style.raised * 180).dp))
    }
}

// Choosing it

/** The choices, one to a line: in Settings, and over the film in the player. */
@Composable
fun SubtitleStyleRows(modifier: Modifier = Modifier, first: Modifier = Modifier) {
    val s = SubtitleLook.style
    fun set(n: SubtitleStyle) = SubtitleLook.set(n)
    Column(modifier) {
        Pick("Size", SubtitleStyle.sizes.indices.minBy { abs(SubtitleStyle.sizes[it].first - s.size) }, SubtitleStyle.sizes.size, { set(s.copy(size = SubtitleStyle.sizes[it].first)) }, first) { i, on, focused ->
            Segment(SubtitleStyle.sizes[i].third, on, focused)
        }
        Pick("Bold", if (s.bold) 1 else 0, 2, { set(s.copy(bold = it == 1)) }) { i, on, focused -> Segment(if (i == 0) "Off" else "On", on, focused) }
        Pick("Color", if (s.hex == null) s.tint.ordinal else -1, SubtitleStyle.Tint.entries.size, { set(s.copy(tint = SubtitleStyle.Tint.entries[it], hex = null)) }) { i, on, focused ->
            Box(Modifier.size(36.dp).then(if (on) Modifier.border(2.dp, if (focused) Wren.ink else Wren.ember, CircleShape) else Modifier), contentAlignment = Alignment.Center) {
                Box(Modifier.size(24.dp).background(SubtitleStyle.Tint.entries[i].color, CircleShape).border(1.dp, Color.Black.copy(alpha = 0.2f), CircleShape))
            }
        }
        CustomColor(s.hex) { set(SubtitleLook.style.copy(hex = it)) }
        Amount("Background", s.background, 1f, 0.1f) { set(s.copy(background = it)) }
        Pick("Edge", s.edge.ordinal, 3, { set(s.copy(edge = SubtitleStyle.Edge.entries[it])) }) { i, on, focused ->
            Segment(SubtitleStyle.Edge.entries[i].name.replaceFirstChar { it.uppercase() }, on, focused)
        }
        Pick("Rests on", s.place.ordinal, 2, { set(s.copy(place = SubtitleStyle.Place.entries[it])) }) { i, on, focused -> Segment(if (i == 0) "Picture" else "Screen edge", on, focused) }
        Amount("Height", s.raised, SubtitleStyle.HIGHEST, 0.03f) { set(s.copy(raised = it)) }
        if (s != SubtitleStyle()) Capsule("Reset", { set(SubtitleStyle()) }, Modifier.align(Alignment.End).padding(top = 6.dp), height = 38.dp)
    }
}

/** Typing a color of the viewer's own. On a TV it opens over the page, with room for the keyboard. */
@Composable
private fun CustomColor(hex: String?, set: (String?) -> Unit) {
    var open by remember { mutableStateOf(false) }
    if (Client.isTv) {
        Press({ open = true }, Modifier.fillMaxWidth(), RoundedCornerShape(12.dp), ring = false, grow = 1f) { focused ->
            val ink = if (focused) Wren.ink else Wren.cream
            Row(Modifier.fillMaxWidth().background(if (focused) Wren.cream else Color.Transparent, RoundedCornerShape(12.dp)).heightIn(min = 48.dp).padding(horizontal = 12.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Words("Custom color", 15.sp, Modifier.weight(1f), weight = FontWeight.Medium, color = ink, lines = 1)
                if (hex != null) Swatch(SubtitleLook.style.color)
                Words(hex ?: "None", 14.sp, color = ink.copy(alpha = 0.75f), lines = 1)
            }
        }
        if (open) HexPanel(hex, set) { open = false }
        return
    }
    var typed by remember { mutableStateOf(hex.orEmpty()) }
    // Picking a ready color empties it.
    LaunchedEffect(hex) { if (SubtitleStyle.hex(typed) != hex) typed = hex.orEmpty() }
    val bad = typed.isNotEmpty() && SubtitleStyle.hex(typed) == null
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).padding(horizontal = 4.dp, vertical = 3.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Words("Custom color", 15.sp, Modifier.weight(1f), weight = FontWeight.Medium, lines = 1)
        if (hex != null) Swatch(SubtitleLook.style.color)
        BasicTextField(
            typed, { t -> typed = t.take(8); val h = SubtitleStyle.hex(typed); if (h != null) set(h) else if (typed.isBlank()) set(null) },
            Modifier.width(112.dp).semantics { contentDescription = "Custom color, a HEX code" }, singleLine = true,
            textStyle = TextStyle(color = if (bad) Wren.bad else Wren.cream, fontSize = 15.sp, fontWeight = FontWeight.Medium), cursorBrush = SolidColor(Wren.ember), keyboardOptions = hexKeys,
            decorationBox = { inside ->
                Box(Modifier.background(Wren.cream.copy(alpha = 0.08f), RoundedCornerShape(10.dp)).padding(horizontal = 12.dp, vertical = 8.dp)) {
                    if (typed.isEmpty()) Words("#FF8800", 15.sp, color = Wren.secondary, lines = 1)
                    inside()
                }
            },
        )
    }
}

private val hexKeys = KeyboardOptions(capitalization = KeyboardCapitalization.Characters, autoCorrectEnabled = false, keyboardType = KeyboardType.Ascii, imeAction = ImeAction.Done)

@Composable
private fun Swatch(color: Color) = Box(Modifier.size(22.dp).background(color, CircleShape).border(1.dp, Color.White.copy(alpha = 0.25f), CircleShape))

@Composable
private fun HexPanel(hex: String?, set: (String?) -> Unit, close: () -> Unit) {
    var typed by remember { mutableStateOf(hex.orEmpty()) }
    val field = remember { FocusRequester() }
    Dialog(close, DialogProperties(usePlatformDefaultWidth = false)) {
        // The film stays as it was, to see the color on.
        (LocalView.current.parent as? DialogWindowProvider)?.window?.setDimAmount(0f)
        LaunchedEffect(Unit) { awaitFrame(); runCatching { field.requestFocus() } }
        val good = typed.isBlank() || SubtitleStyle.hex(typed) != null
        Column(Modifier.width(420.dp).background(Color(0xF7201D25), RoundedCornerShape(16.dp)).border(1.dp, Color.White.copy(alpha = 0.1f), RoundedCornerShape(16.dp)).padding(20.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Words("Custom color", 19.sp, heading = true)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Box(Modifier.size(34.dp).background(SubtitleLook.style.color, CircleShape).border(1.dp, Color.White.copy(alpha = 0.25f), CircleShape))
                WrenField(typed, { t -> typed = t.take(8); val h = SubtitleStyle.hex(typed); if (h != null) set(h) else if (typed.isBlank()) set(null) }, "#FF8800", Modifier.weight(1f), big = false, align = TextAlign.Start, focus = field)
            }
            Words(if (good) "A HEX code, like #FF8800. Leave it empty for the ready colors." else "That isn’t a HEX code. It’s six of 0–9 and A–F, like #FF8800.", 13.sp, color = if (good) Wren.secondary else Wren.bad)
            Capsule("Done", close, Modifier.align(Alignment.End), height = 38.dp)
        }
    }
}

@Composable
private fun Segment(text: String, on: Boolean, focused: Boolean) {
    val ground = if (on) if (focused) Wren.ink else Wren.cream else Color.Transparent
    Box(Modifier.heightIn(min = 34.dp).background(ground, CircleShape).padding(horizontal = if (Client.isTv) 13.dp else 11.dp), contentAlignment = Alignment.Center) {
        Words(text, 14.sp, weight = FontWeight.SemiBold, color = if (on) if (focused) Wren.cream else Wren.ink else if (focused) Wren.ink.copy(alpha = 0.7f) else Wren.cream, lines = 1)
    }
}

/** On a TV the whole line has focus, and left and right move along it. */
@Composable
private fun Line(title: String, modifier: Modifier = Modifier, step: (Int) -> Boolean, end: @Composable (focused: Boolean) -> Unit) {
    var focused by remember { mutableStateOf(false) }
    val move by rememberUpdatedState(step)
    val remote = if (!Client.isTv) Modifier else Modifier.onFocusChanged { focused = it.isFocused }.onKeyEvent {
        if (it.type != KeyEventType.KeyDown) return@onKeyEvent false
        when (it.key) {
            // At the end of the line, stay put rather than leave it.
            Key.DirectionLeft -> { move(-1); true }
            Key.DirectionRight -> { move(1); true }
            Key.DirectionCenter, Key.Enter -> { if (!move(1)) while (move(-1)) Unit; true }
            else -> false
        }
    }.focusable()
    Row(modifier.fillMaxWidth().then(remote).background(if (focused) Wren.cream else Color.Transparent, RoundedCornerShape(12.dp)).heightIn(min = 48.dp).padding(horizontal = if (Client.isTv) 12.dp else 4.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Words(title, 15.sp, Modifier.weight(1f), weight = FontWeight.Medium, color = if (focused) Wren.ink else Wren.cream, lines = 1)
        end(focused)
    }
}

@Composable
private fun Pick(title: String, at: Int, count: Int, set: (Int) -> Unit, modifier: Modifier = Modifier, option: @Composable (Int, on: Boolean, focused: Boolean) -> Unit) {
    var now = at
    Line(title, modifier, { d -> val n = now + d; (n in 0 until count).also { if (it) { now = n; set(n) } } }) { focused ->
        Row(Modifier.background(if (focused) Wren.ink.copy(alpha = 0.1f) else Wren.cream.copy(alpha = 0.08f), CircleShape).padding(2.dp)) {
            repeat(count) { i ->
                if (Client.isTv) option(i, i == at, focused) else Press({ set(i) }, ring = false) { option(i, i == at, false) }
            }
        }
    }
}

/** Moves the subtitles that are on earlier or later. */
@Composable
fun SubtitleShiftRows(shift: Double, move: (Double) -> Unit) = Column {
    Nudge("Seconds", shift, 1.0, move)
    Nudge("Tenths of a second", shift, 0.1, move)
}

/** Earlier on the left, later on the right; on a TV the remote's left and right do it. */
@Composable
private fun Nudge(title: String, shift: Double, by: Double, move: (Double) -> Unit) {
    Line(title, step = { d -> move(d * by); true }) { focused ->
        val ink = if (focused) Wren.ink else Wren.cream
        Row(verticalAlignment = Alignment.CenterVertically) {
            if (Client.isTv) Words("‹", 18.sp, color = ink) else Press({ move(-by) }, Modifier.semantics { contentDescription = "Earlier" }, ring = false) { Segment("−", false, false) }
            Words(SubtitleShift.name(shift), 14.sp, Modifier.width(96.dp), weight = FontWeight.SemiBold, color = ink, align = TextAlign.Center, lines = 1)
            if (Client.isTv) Words("›", 18.sp, color = ink) else Press({ move(by) }, Modifier.semantics { contentDescription = "Later" }, ring = false) { Segment("+", false, false) }
        }
    }
}

@Composable
private fun Amount(title: String, value: Float, top: Float, step: Float, set: (Float) -> Unit) {
    var now = value
    Line(title, step = { d ->
        val n = (((now + d * step) / step).roundToInt() * step).coerceIn(0f, top)
        (n != now).also { if (it) { now = n; set(n) } }
    }) { focused ->
        val f = value / top
        val latest by rememberUpdatedState(set)
        val touch = if (Client.isTv) Modifier else Modifier.pointerInput(top) {
            detectTapGestures { latest((it.x / size.width).coerceIn(0f, 1f) * top) }
        }.pointerInput(top) {
            detectHorizontalDragGestures { c, _ -> c.consume(); latest((c.position.x / size.width).coerceIn(0f, 1f) * top) }
        }.semantics {
            progressBarRangeInfo = ProgressBarRangeInfo(value, 0f..top)
            setProgress { latest(it); true }
        }
        Canvas(Modifier.widthIn(max = 200.dp).width(170.dp).height(40.dp).then(touch)) {
            val h = 5.dp.toPx()
            val y = (size.height - h) / 2
            drawRoundRect((if (focused) Wren.ink else Wren.cream).copy(alpha = 0.2f), Offset(0f, y), Size(size.width, h), CornerRadius(h))
            drawRoundRect(Wren.ember, Offset(0f, y), Size(size.width * f, h), CornerRadius(h))
            val r = 9.dp.toPx()
            drawCircle(if (focused) Wren.ink else Wren.cream, r, Offset(r + (size.width - 2 * r) * f, size.height / 2))
        }
        Words("${(f * 100).roundToInt()}%", 13.sp, Modifier.width(42.dp), color = if (focused) Wren.ink else Wren.secondary, align = TextAlign.End)
    }
}
