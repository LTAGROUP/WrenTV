package com.wrentv.tv.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.Studio
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.draw.clip
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WatchState
import com.wrentv.tv.data.comingDay
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.LocalAmbient
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.LocalRouteKey
import com.wrentv.tv.ui.PageGutter
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.WrenEasing
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.formatDuration
import com.wrentv.tv.ui.playTarget
import com.wrentv.tv.ui.rememberFocus
import com.wrentv.tv.ui.timeLeft
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** What a hero shows, and what its buttons act on. */
data class HeroEntry(
    val id: String,
    val title: String,
    val backdrop: String?,
    val logo: String? = null,
    val meta: List<String> = emptyList(),
    val overview: String? = null,
    val item: Item? = null,
    val tmdb: TitleView? = null,
    /** Set for a film that isn't out at home yet: the day, or "" when unknown. */
    val coming: String? = null,
    /** A studio's own page leads with its logo. */
    val studio: Studio? = null,
)

fun Item.heroEntry() = HeroEntry(
    id = id, title = if (kind == "episode") showTitle ?: title else title, backdrop = backdropPath, logo = if (kind == "episode") null else logoPath,
    meta = listOfNotNull(
        if (kind == "episode") "$episodeLabel · $title" else null,
        year?.toString(),
        contentRating?.takeIf { it.isNotEmpty() },
        genres?.firstOrNull(),
        runtimeMin?.takeIf { it > 0 }?.let { formatDuration(it * 60.0) },
        rating?.takeIf { it > 0 }?.let { "★ %.1f".format(it) },
    ),
    overview = overview, item = this,
)

fun TitleView.heroEntry(): HeroEntry {
    val soon = if (coming) comingDay(availableOn) ?: "" else null
    item?.let { i -> return i.heroEntry().let { it.copy(backdrop = it.backdrop ?: backdropPath, tmdb = this, coming = soon) } }
    return HeroEntry(
        id = id, title = title, backdrop = backdropPath,
        meta = listOfNotNull(year?.toString(), if (mediaType == "show") "Series" else "Movie", rating?.takeIf { it > 0 }?.let { "★ %.1f".format(it) }),
        overview = overview, tmdb = this, coming = soon,
    )
}

/** The top of Home: a few titles taking turns, with Play and Details. Its art is the page's own backdrop. */
@Composable
fun BoxScope.HomeHero(slides: List<HeroEntry>) {
    val state = LocalAppState.current
    val ambient = LocalAmbient.current
    val route = LocalRouteKey.current
    var index by rememberSaveable { mutableIntStateOf(0) }
    val at = index.coerceIn(0, slides.lastIndex)
    val entry = slides[at]
    var focused by remember { mutableStateOf(false) }
    // Each title's logo, ready before its turn.
    LaunchedEffect(slides.map { it.id }) { slides.forEach { e -> e.tmdb?.takeIf { e.logo == null }?.let { state.logos.want(it) } } }
    LaunchedEffect(entry.id, focused) { if (focused || ambient.route != route) ambient.show(route, entry.backdrop, entry) }
    // Rows below take the page's artwork over, so the turns stop until the remote is back up here.
    val fill = remember(at) { Animatable(0f) }
    LaunchedEffect(at, focused, slides.size) {
        if (slides.size < 2 || !focused) return@LaunchedEffect
        fill.animateTo(1f, tween(((1 - fill.value) * 8000).toInt(), easing = LinearEasing))
        index = (at + 1) % slides.size
    }
    val watching = entry.item?.let { it.inProgress || it.kind == "episode" } == true && entry.tmdb == null
    Column(
        Modifier.align(Alignment.BottomStart).padding(start = PageGutter, bottom = 18.dp).focusGroup().onFocusChanged { focused = it.hasFocus }.onPreviewKeyEvent { ev ->
            // The remote's fast-forward and rewind keys step through the titles.
            if (ev.type != KeyEventType.KeyDown || slides.size < 2) return@onPreviewKeyEvent false
            when (ev.key) {
                Key.MediaFastForward, Key.MediaNext -> { index = (at + 1) % slides.size; true }
                Key.MediaRewind, Key.MediaPrevious -> { index = (at - 1 + slides.size) % slides.size; true }
                else -> false
            }
        },
    ) {
        AnimatedContent(entry, transitionSpec = { (fadeIn(tween(550, easing = WrenEasing)) + slideInVertically(tween(550, easing = WrenEasing)) { 28 }) togetherWith fadeOut(tween(200)) },
            contentKey = { it.id }, contentAlignment = Alignment.BottomStart, label = "hero") { e -> HeroText(e, if (e.item?.inProgress == true || e.item?.kind == "episode") "Continue watching" else "Trending this week") }
        Row(Modifier.padding(top = 14.dp), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) { HeroActions(entry) }
        if (slides.size > 1) Row(Modifier.padding(top = 14.dp).height(12.dp), horizontalArrangement = Arrangement.spacedBy(7.dp), verticalAlignment = Alignment.CenterVertically) {
            slides.indices.forEach { i ->
                Box(Modifier.width(30.dp).height(2.dp).drawBehind {
                    drawRoundRect(Wren.cream.copy(alpha = 0.3f), cornerRadius = CornerRadius(size.height))
                    if (i == at) drawRoundRect(Wren.cream, size = Size(size.width * fill.value, size.height), cornerRadius = CornerRadius(size.height))
                })
            }
        }
    }
}

/** A title's name and details over its art. */
@Composable
fun HeroText(e: HeroEntry, label: String?, small: Boolean = false) {
    val state = LocalAppState.current
    Column(Modifier.widthIn(max = 540.dp)) {
        e.studio?.let { StudioLogo(it, Modifier.padding(bottom = 12.dp).size(150.dp, 72.dp).clip(RoundedCornerShape(12.dp))) }
        if (label != null) Words(label.uppercase(), 11.5.sp, Modifier.padding(bottom = if (small) 7.dp else 10.dp), heading = true, color = Color.White.copy(alpha = 0.7f))
        val logo = e.logo ?: e.tmdb?.let { state.logos[it] }
        if (logo != null) {
            AsyncImage(state.api?.imageUrl(logo, "w500"), e.title, if (small) Modifier.width(264.dp).height(66.dp) else Modifier.width(320.dp).height(98.dp),
                contentScale = ContentScale.Fit, alignment = Alignment.BottomStart)
        } else Words(e.title, if (small) 32.sp else 42.sp, heading = true, lines = if (small) 1 else 2)
        HeroMeta(e, Modifier.padding(top = if (small) 8.dp else 10.dp))
        e.overview?.takeIf { it.isNotEmpty() }?.let { Words(it, 14.5.sp, Modifier.padding(top = 7.dp), color = Wren.cream.copy(alpha = 0.88f), lines = 2) }
    }
}

@Composable
private fun HeroMeta(e: HeroEntry, modifier: Modifier = Modifier) {
    if (e.meta.isEmpty()) return
    Words(e.meta.joinToString(" · "), 14.5.sp, modifier, color = Wren.cream.copy(alpha = 0.8f), lines = 1)
}

/** Play, or when it's out, and Details for whatever a hero shows. */
@Composable
fun RowScope.HeroActions(entry: HeroEntry) {
    val state = LocalAppState.current
    val acts = rememberActs()
    val scope = rememberCoroutineScope()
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
    val word = if (n != null) "${if (n.inProgress) "Resume" else "Play"} ${n.episodeLabel}" else if (progress != null) "Resume" else "Play"
    // The same button whatever it says, so the remote isn't thrown off it as the titles change.
    PlayButton(
        word, progress, opening = opening, coming = entry.coming, modifier = Modifier.rememberFocus("hero:play", default = true),
    ) {
        if (opening) return@PlayButton
        if (entry.coming != null) { entry.tmdb?.let(acts::open) ?: item?.let(acts::open); return@PlayButton }
        scope.launch {
            opening = true
            if (n != null) acts.playNext(n, item?.title) else if (item != null) acts.play(item) else entry.tmdb?.let { acts.play(it) }
            opening = false
        }
    }
    Capsule("Details", { item?.let(acts::open) ?: entry.tmdb?.let(acts::open) }, Modifier.rememberFocus("hero:info"), icon = Icons.Outlined.Info)
}

/**
 * The cream Play button, with how far through something is inside it. For a
 * film that isn't out it says when instead, and never plays.
 */
@Composable
fun PlayButton(word: String, progress: WatchState? = null, modifier: Modifier = Modifier, opening: Boolean = false, coming: String? = null, onClick: () -> Unit) {
    Press(onClick, modifier, ring = false) { focused ->
        val soon = coming != null
        val ink = if (soon && !focused) Wren.cream else Wren.ink
        Row(
            Modifier.height(44.dp).background(if (focused) Color.White else if (soon) Wren.cream.copy(alpha = 0.12f) else Wren.cream.copy(alpha = 0.86f), CircleShape)
                .then(if (soon && !focused) Modifier.border(1.dp, Wren.cream.copy(alpha = 0.18f), CircleShape) else Modifier).padding(horizontal = 22.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp),
        ) {
            when {
                opening -> { Words("Opening…", 16.sp, weight = FontWeight.SemiBold, color = ink) }
                soon -> {
                    Symbol(Icons.Rounded.CalendarMonth, 20.dp, if (focused) Wren.ink else Wren.emberText)
                    Words("Coming soon", 16.sp, weight = FontWeight.SemiBold, color = ink)
                    if (!coming.isNullOrEmpty()) Words(coming, 14.sp, weight = FontWeight.Medium, color = ink.copy(alpha = 0.7f))
                }
                else -> {
                    Symbol(Icons.Rounded.PlayArrow, 23.dp, ink)
                    Words(word, 16.sp, weight = FontWeight.SemiBold, color = ink, lines = 1)
                    val left = progress?.let(::timeLeft)
                    if (left != null) {
                        Box(Modifier.width(46.dp).height(4.dp).background(Wren.ink.copy(alpha = 0.2f), CircleShape)) {
                            Box(Modifier.fillMaxHeight().fillMaxWidth(progress.fraction.toFloat().coerceIn(0.08f, 1f)).background(Wren.ember, CircleShape))
                        }
                        Words(left, 14.sp, weight = FontWeight.Medium, color = ink.copy(alpha = 0.7f), lines = 1)
                    }
                }
            }
        }
    }
}
