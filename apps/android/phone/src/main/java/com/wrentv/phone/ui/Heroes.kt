package com.wrentv.phone.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.rounded.CalendarMonth
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.min
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WatchState
import com.wrentv.tv.data.comingDay
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenEasing
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.playTarget
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.abs

// The artwork at the top of a page, and what's written over it: centered on a
// phone, to the left on a tablet.

/** What a hero shows, and what its buttons act on. */
data class HeroEntry(
    val id: String,
    val title: String,
    val backdrop: String?,
    val logo: String? = null,
    val meta: String = "",
    val overview: String? = null,
    val item: Item? = null,
    val tmdb: TitleView? = null,
    /** Set for a film that isn't out at home yet: the day, or "" when unknown. */
    val coming: String? = null,
)

fun Item.metaParts(): List<String> = listOfNotNull(
    year?.toString(), contentRating?.takeIf { it.isNotEmpty() }, runtimeMin?.takeIf { it > 0 }?.let { formatDuration(it * 60.0) },
    rating?.takeIf { it > 0 }?.let { "★ %.1f".format(it) },
)

fun Item.heroEntry() = HeroEntry(
    id = id, title = if (kind == "episode") showTitle ?: title else title, backdrop = backdropPath ?: stillPath, logo = logoPath,
    meta = if (kind == "episode") "$episodeLabel · $title" else metaParts().joinToString(" · "), overview = overview, item = this,
)

fun TitleView.heroEntry(): HeroEntry {
    val soon = if (coming) comingDay(availableOn) ?: "" else null
    item?.let { i -> return i.heroEntry().let { it.copy(backdrop = it.backdrop ?: backdropPath, coming = soon) } }
    return HeroEntry(
        id = id, title = title, backdrop = backdropPath, overview = overview, tmdb = this, coming = soon,
        meta = listOfNotNull(year?.toString(), if (mediaType == "show") "Series" else "Movie", rating?.takeIf { it > 0 }?.let { "★ %.1f".format(it) }).joinToString(" · "),
    )
}

/** Fades whatever is at the top of a page into it. */
@Composable
fun Modifier.heroFade(): Modifier {
    val compact = metrics().compact
    return graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }.drawWithContent {
        drawContent()
        drawRect(Brush.verticalGradient(0.36f to Color.Black, 0.62f to Color.Black.copy(alpha = 0.6f), 0.84f to Color.Black.copy(alpha = 0.2f), 0.98f to Color.Transparent), blendMode = BlendMode.DstIn)
        if (!compact) drawRect(Brush.horizontalGradient(0f to Wren.background.copy(alpha = 0.78f), 0.36f to Wren.background.copy(alpha = 0.42f), 0.64f to Wren.background.copy(alpha = 0f)), blendMode = BlendMode.SrcAtop)
    }
}

/** A page's top: its artwork, with the words at the bottom of it. Grows when the words need more room. */
@Composable
fun HeroBox(backdrop: String?, modifier: Modifier = Modifier, small: Boolean = false, tall: Boolean = false, art: (@Composable () -> Unit)? = null, words: @Composable ColumnScope.() -> Unit) {
    val state = LocalAppState.current
    val m = metrics()
    val page = LocalConfiguration.current.screenHeightDp.dp
    val least = min(if (small) 470.dp else if (m.compact) 610.dp else 600.dp, page * (if (small) 0.56f else if (m.compact) 0.74f else 0.72f)).coerceAtLeast(if (page < 480.dp) 240.dp else 320.dp)
    Box(modifier.fillMaxWidth().heightIn(min = least), contentAlignment = if (m.compact) Alignment.BottomCenter else Alignment.BottomStart) {
        Box(Modifier.matchParentSize().heroFade()) {
            if (art != null) art()
            else Crossfade(backdrop, animationSpec = tween(800), label = "art") { b -> if (b != null) RemoteImage(state.api?.imageUrl(b, "w1280"), Modifier.fillMaxSize(), ground = Color.Transparent) }
        }
        Column(
            Modifier.padding(horizontal = m.gutter).padding(top = if (page < 480.dp) 66.dp else if (tall && m.compact) 250.dp else 140.dp, bottom = 14.dp).widthIn(max = if (m.compact) 480.dp else 540.dp)
                .then(if (m.compact) Modifier.fillMaxWidth() else Modifier),
            horizontalAlignment = if (m.compact) Alignment.CenterHorizontally else Alignment.Start, content = words,
        )
    }
}

@Composable
fun heroAlign(): TextAlign = if (metrics().compact) TextAlign.Center else TextAlign.Start

/** A small line over a hero's title. */
@Composable
fun Eyebrow(text: String) = Words(text.uppercase(), 11.5.sp, Modifier.padding(bottom = 12.dp), heading = true, color = Color.White.copy(alpha = 0.77f), align = heroAlign(), lines = 1)

/** A title's logo, or its name where it has none. */
@Composable
fun TitleMark(title: String, logo: String?, small: Boolean = false) {
    val state = LocalAppState.current
    val m = metrics()
    var broken by remember(logo) { mutableStateOf(false) }
    if (logo != null && !broken) AsyncImage(
        state.api?.imageUrl(logo, "w500"), title,
        Modifier.width(if (small) 200.dp else if (m.compact) 270.dp else 340.dp).height(if (small) 56.dp else if (m.compact) 92.dp else 118.dp).semantics { heading() },
        contentScale = ContentScale.Fit, alignment = if (m.compact) Alignment.BottomCenter else Alignment.BottomStart, onError = { broken = true },
    ) else Words(title, if (small) 20.sp else m.heroTitle.sp, Modifier.semantics { heading() }, heading = true, color = if (small) Wren.secondary else Wren.cream, lines = 3, align = heroAlign())
}

/** A hero's words for a title. */
@Composable
fun HeroText(e: HeroEntry, label: String?) {
    val state = LocalAppState.current
    if (label != null) Eyebrow(label)
    TitleMark(e.title, e.logo ?: e.tmdb?.let { state.logos[it] })
    if (e.meta.isNotEmpty()) Words(e.meta, 15.sp, Modifier.padding(top = 12.dp), color = Wren.cream.copy(alpha = 0.8f), lines = 1, align = heroAlign())
    e.overview?.takeIf { it.isNotEmpty() }?.let { Words(it, 15.sp, Modifier.padding(top = 7.dp), color = Wren.cream.copy(alpha = 0.86f), lines = 2, align = heroAlign()) }
}

/** The cream Play button, with what's left beside Resume. */
@Composable
fun PlayButton(word: String, onClick: () -> Unit, modifier: Modifier = Modifier, progress: WatchState? = null, busy: Boolean = false, wide: Boolean = false) {
    Press(onClick, modifier, enabled = !busy, ring = false) {
        Row(Modifier.then(if (wide) Modifier.fillMaxWidth() else Modifier).height(48.dp).background(Wren.cream, CircleShape).padding(start = 18.dp, end = 23.dp),
            horizontalArrangement = Arrangement.spacedBy(7.dp, Alignment.CenterHorizontally), verticalAlignment = Alignment.CenterVertically) {
            if (busy) Box(Modifier.size(24.dp).padding(2.dp).background(Wren.ink, CircleShape), contentAlignment = Alignment.Center) { WrenSpinner(size = 16.dp) } else Symbol(Icons.Rounded.PlayArrow, 25.dp, Wren.ink)
            Words(word, 16.sp, weight = FontWeight.SemiBold, color = Wren.ink, lines = 1)
            progress?.let(::timeLeft)?.let { Words(it, 13.5.sp, Modifier.padding(start = 2.dp), weight = FontWeight.Medium, color = Wren.ink.copy(alpha = 0.62f), lines = 1) }
        }
    }
}

/** In place of Play for a film that isn't out at home. */
@Composable
fun ComingPill(day: String, modifier: Modifier = Modifier, wide: Boolean = false) {
    Row(
        modifier.then(if (wide) Modifier.fillMaxWidth() else Modifier).height(48.dp).background(Wren.background.copy(alpha = 0.62f), CircleShape).background(Wren.warn.copy(alpha = 0.16f), CircleShape)
            .border(1.dp, Wren.warn.copy(alpha = 0.4f), CircleShape).padding(horizontal = 22.dp).semantics(mergeDescendants = true) {},
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp, Alignment.CenterHorizontally),
    ) {
        Symbol(Icons.Rounded.CalendarMonth, 20.dp, Wren.warn)
        Words("Coming soon", 16.sp, weight = FontWeight.SemiBold, color = Wren.warn, lines = 1)
        if (day.isNotEmpty()) Words(day, 13.5.sp, weight = FontWeight.Medium, color = Wren.warn.copy(alpha = 0.8f), lines = 1)
    }
}

/** A see-through button over artwork. */
@Composable
fun GlassButton(text: String, onClick: () -> Unit, icon: androidx.compose.ui.graphics.vector.ImageVector? = null, modifier: Modifier = Modifier) =
    Box(modifier.background(Wren.background.copy(alpha = 0.34f), CircleShape)) { Capsule(text, onClick, icon = icon) }

/** Play, or when it's out, and Details for whatever a hero shows. */
@Composable
fun RowScope.HeroActions(entry: HeroEntry, word: String? = null) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val acts = rememberActs()
    val scope = rememberCoroutineScope()
    // A show's next episode, once known.
    var next by remember(entry.id) { mutableStateOf<Item?>(null) }
    var opening by remember(entry.id) { mutableStateOf(false) }
    val item = entry.item
    LaunchedEffect(entry.id) {
        if (item?.kind != "show") return@LaunchedEffect
        delay(300)
        next = runCatching { state.api?.item(item.id)?.nextEpisode }.getOrNull()
    }
    val n = next
    val progress = if (item != null && item.kind != "show") item.progress?.takeIf { item.inProgress } else n?.progress?.takeIf { n.inProgress }
    if (entry.coming != null) ComingPill(entry.coming)
    else if (item != null || state.canStream) PlayButton(
        word ?: if (n != null) "${if (n.inProgress) "Resume" else "Play"} ${n.episodeLabel}" else if (progress != null) "Resume" else "Play", {
            scope.launch {
                opening = true
                if (n != null) nav.play(n.playTarget(item?.title)) else if (item != null) acts.play(item) else entry.tmdb?.let { acts.play(it) }
                opening = false
            }
        }, progress = progress, busy = opening,
    )
    if (word == null) GlassButton("Details", { if (item?.kind == "episode" && item.showId != null) nav.push(Route.Detail(item.showId!!)) else item?.let(acts::open) ?: entry.tmdb?.let(acts::open) }, Icons.Outlined.Info)
}

/** The top of Home, Movies and TV Shows: a few titles taking turns. */
@Composable
fun RotatingHero(slides: List<HeroEntry>, label: String) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val m = metrics()
    var index by rememberSaveable { mutableIntStateOf(0) }
    val at = index.coerceIn(0, slides.lastIndex)
    val entry = slides[at]
    val covered = nav.playing != null || nav.live != null
    // Each title's logo, ready before its turn.
    LaunchedEffect(slides.map { it.id }) { slides.forEach { e -> e.tmdb?.let { state.logos.want(it) } } }
    LaunchedEffect(at, covered, slides.size) {
        if (slides.size < 2 || covered) return@LaunchedEffect
        delay(8000)
        index = (at + 1) % slides.size
    }
    HeroBox(entry.backdrop, Modifier.pointerInput(slides.size, at) {
        if (slides.size < 2) return@pointerInput
        var moved = 0f
        detectHorizontalDragGestures(onDragStart = { moved = 0f }, onDragEnd = {
            if (abs(moved) > 48.dp.toPx()) index = (at + if (moved < 0) 1 else slides.size - 1) % slides.size
        }) { _, by -> moved += by }
    }) {
        AnimatedContent(entry, transitionSpec = { fadeIn(tween(550, easing = WrenEasing)) togetherWith fadeOut(tween(220)) }, contentKey = { it.id },
            contentAlignment = if (m.compact) Alignment.BottomCenter else Alignment.BottomStart, label = "hero") { e ->
            Column(if (m.compact) Modifier.fillMaxWidth() else Modifier, horizontalAlignment = if (m.compact) Alignment.CenterHorizontally else Alignment.Start) {
                HeroText(e, if (e.item != null && (e.item.inProgress || e.item.kind == "episode")) "Continue watching" else label)
                Row(Modifier.padding(top = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) { HeroActions(e) }
            }
        }
        if (slides.size > 1) Row(Modifier.padding(top = 8.dp)) {
            slides.forEachIndexed { i, s ->
                Box(Modifier.clickable(null, null) { index = i }.semantics { contentDescription = "Show ${s.title}"; selected = i == at }.padding(horizontal = 3.dp).height(30.dp), contentAlignment = Alignment.Center) {
                    Box(Modifier.size(24.dp, 2.5.dp).background(Wren.cream.copy(alpha = if (i == at) 0.95f else 0.28f), CircleShape))
                }
            }
        }
    }
}
