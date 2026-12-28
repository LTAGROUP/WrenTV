@file:OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)

package com.wrentv.tv.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.BringIntoViewSpec
import androidx.compose.foundation.gestures.LocalBringIntoViewSpec
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableIntState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.sp
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import coil3.compose.AsyncImage
import com.wrentv.tv.ui.screens.HeroEntry
import com.wrentv.tv.ui.screens.HeroText
import androidx.compose.foundation.layout.BoxScope

/*
 * Home, libraries, hubs and collections share one cinematic layout: the
 * focused title's details in a hero at the top, over its artwork, and rows
 * of titles below. The hero is not part of the list; the list scrolls so
 * the focused row always settles on the same line, just under the hero,
 * which stays the same size whichever row is focused.
 */

/** The hero's height, as a share of the screen. */
private const val HeroHeight = 0.47f

/** Home's own hero, with its buttons, is taller while it has the remote. */
private const val HomeHeight = 0.72f

/** From a shelf's top to its cards: the title line and the row's own padding. */
private val ShelfHeader = 40.dp

/** Under a poster: its caption's title and year lines, and a little room below. */
private val CaptionRoom = 56.dp

/** How much bigger or smaller than usual posters are, from the Poster Size setting. */
val posterScale: Float
    @Composable @ReadOnlyComposable get() = when (LocalAppState.current.posterSize) {
        "small" -> 0.85f
        "large" -> 1.25f
        else -> 1f
    }

/** Card sizes on cinematic pages: smaller than a grid's, so the hero has room. */
val CinematicPoster: Dp @Composable @ReadOnlyComposable get() = 134.dp * posterScale
val CinematicLandscape: Dp @Composable @ReadOnlyComposable get() = 240.dp * posterScale
private val PosterGap = 16.dp

/**
 * Scrolls a focused card so its row's top sits on the focus line. With
 * the first row (or the page's pills) focused, the page goes back to the top.
 */
private class FocusLine(val focusedRow: MutableIntState, val list: LazyListState, val headerPx: Float, val readingPx: Float) : BringIntoViewSpec {
    /** The hero's height; the focus line sits just under it. */
    var heroPx = 0f

    /** While the page's reading rows have focus, there's no hero and the line sits near the top. */
    var reading = false

    /** The row that shows with the page at its top: Home's hero, or the first row. */
    var top = 0

    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float {
        if (focusedRow.intValue <= top) {
            return if (list.firstVisibleItemIndex == 0) -list.firstVisibleItemScrollOffset.toFloat() else -containerSize * 4
        }
        return offset - if (reading) readingPx else heroPx + headerPx
    }
}

/** Above the reading rows: room for the top bar. */
private val ReadingTop = 96.dp

class CinematicScope internal constructor(
    val lazy: LazyListScope, private val focusedRow: MutableIntState, private val rowSpec: BringIntoViewSpec,
    /** How many posters fit across the page. */
    val posterColumns: Int,
) {
    private var next = 0

    /** A row of the page. Rows above the focused one fade away as they pass behind the hero. */
    fun row(key: Any, content: @Composable () -> Unit) {
        val index = next++
        lazy.item(key) {
            val alpha by animateFloatAsState(if (index < focusedRow.intValue) 0f else 1f, tween(280), label = "row")
            // Within a row, cards scroll the usual way.
            CompositionLocalProvider(LocalBringIntoViewSpec provides rowSpec) {
                Box(Modifier.graphicsLayer { this.alpha = alpha }.onFocusChanged { if (it.hasFocus) focusedRow.intValue = index }) { content() }
            }
        }
    }

    /**
     * Too many titles for one row to browse: a titled grid of posters,
     * each line a row of the page, so it scrolls and settles like the rest.
     */
    fun <T> grid(key: Any, title: String, subtitle: String?, entries: List<T>, id: (T) -> Any, card: @Composable (T) -> Unit) {
        entries.chunked(posterColumns).forEachIndexed { i, line ->
            row("$key:$i") {
                Column(Modifier.fillMaxWidth()) {
                    if (i == 0) ShelfTitle(title, subtitle)
                    Row(Modifier.padding(start = PageGutter, end = PageGutter, top = if (i == 0) 16.dp else 0.dp, bottom = 16.dp),
                        horizontalArrangement = Arrangement.spacedBy(PosterGap)) {
                        line.forEach { androidx.compose.runtime.key(id(it)) { card(it) } }
                    }
                }
            }
        }
    }

    /** Anything else on the page: loading, an empty state. */
    fun extra(key: Any, content: @Composable () -> Unit) = lazy.item(key) { content() }
}

/**
 * A cinematic page. [fallback] fills the hero until something takes focus
 * (a hub's or collection's own details); [pills] sit under the hero, above
 * the first row, for the page's own choices (All Movies, sort). While one
 * of the first [reading] rows has focus (a person's long biography), the
 * hero and artwork give way to a plain page that's easy to read; they come
 * back once focus moves below those rows.
 */
@Composable
fun CinematicBrowse(
    list: LazyListState,
    fallback: HeroEntry? = null,
    label: String? = null,
    /** Whose page this is, over the title in focus. */
    owner: String? = null,
    pills: (@Composable () -> Unit)? = null,
    reading: Int = 0,
    /** Home's own hero, in place of the title with the remote on it until a row has it. */
    top: (@Composable BoxScope.() -> Unit)? = null,
    content: CinematicScope.() -> Unit,
) {
    val ambient = LocalAmbient.current
    val routeKey = LocalRouteKey.current
    val nav = LocalNavigator.current
    val bar = LocalTopBar.current
    val focusedRow = rememberSaveable(saver = androidx.compose.runtime.saveable.Saver<MutableIntState, Int>({ it.intValue }, { mutableIntStateOf(it) })) { mutableIntStateOf(if (top != null) -1 else 0) }
    val rowSpec = LocalBringIntoViewSpec.current
    val headerPx = with(LocalDensity.current) { ShelfHeader.toPx() }
    val readingPx = with(LocalDensity.current) { ReadingTop.toPx() }
    val spec = remember(list) { FocusLine(focusedRow, list, headerPx, readingPx) }
    val readingNow = reading > 0 && focusedRow.intValue < reading
    spec.reading = readingNow
    val start = if (top != null) -1 else 0
    spec.top = start
    // How far Home's own hero has given way to the title with the remote on it.
    val away by animateFloatAsState(if (top == null || focusedRow.intValue >= 0) 1f else 0f, tween(280), label = "away")
    val plain by animateFloatAsState(if (readingNow) 1f else 0f, tween(420), label = "reading")
    ReportScroll(list)
    // Up into the top bar takes the page back to its top.
    LaunchedEffect(bar) { snapshotFlow { bar.focused }.collect { if (it) focusedRow.intValue = spec.top } }
    // Home's hero can arrive after the page: it takes over unless a row already has the remote.
    var inList by remember { mutableStateOf(false) }
    LaunchedEffect(start) { if (!inList) focusedRow.intValue = start }
    LaunchedEffect(fallback?.id) {
        if (fallback != null && ambient.route != routeKey) ambient.show(routeKey, fallback.backdrop, fallback)
    }
    val entry = ambient.entry.takeIf { ambient.route == routeKey } ?: fallback
    val over = if (owner != null && entry?.id != fallback?.id) owner else label

    val poster = CinematicPoster
    BoxWithConstraints(
        Modifier.fillMaxSize().onPreviewKeyEvent { ev ->
            // Play on the remote plays the focused title.
            val item = entry?.item
            if (ev.type == KeyEventType.KeyDown && (ev.key == Key.MediaPlay || ev.key == Key.MediaPlayPause) && item != null && item.isPlayable) {
                nav.play(item.playTarget())
                true
            } else false
        },
    ) {
        val screen = maxHeight
        // Short enough that a focused row of posters, captions and all, fits on screen.
        val hero = minOf(screen * HeroHeight, screen - ShelfHeader - poster * 1.5f - CaptionRoom)
        spec.heroPx = with(LocalDensity.current) { hero.toPx() }
        // The pills sit under the hero, above the first row.
        // Covers the artwork while reading.
        if (plain > 0f) Box(Modifier.fillMaxSize().graphicsLayer { alpha = plain }.background(Brush.verticalGradient(listOf(Wren.surface, Wren.background))))
        if (top == null || away > 0f) Box(Modifier.graphicsLayer { alpha = (1f - plain) * away }) {
            CinematicHero(entry, over, hero - if (pills != null) 56.dp else 0.dp)
        }
        CompositionLocalProvider(LocalBringIntoViewSpec provides spec) {
            LazyColumn(
                Modifier.fillMaxSize().onFocusChanged { inList = it.hasFocus }, state = list,
                contentPadding = PaddingValues(bottom = screen * 0.4f),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                item("cinematic:top") {
                    Box(Modifier.fillMaxWidth().height(if (readingNow) ReadingTop else if (top != null) screen * HomeHeight else hero).onFocusChanged {
                        if (!it.hasFocus) return@onFocusChanged
                        focusedRow.intValue = start
                        // The page's own buttons are about the page, not the last title looked at.
                        if (top == null && fallback != null) ambient.show(routeKey, fallback.backdrop, fallback)
                    }) {
                        if (top != null) Box(Modifier.matchParentSize().graphicsLayer { alpha = 1f - away }) { top() }
                        if (pills != null) {
                            val alpha by animateFloatAsState(if (focusedRow.intValue > 0) 0f else 1f, tween(280), label = "pills")
                            Row(
                                Modifier.align(Alignment.BottomStart).padding(start = PageGutter, bottom = 8.dp).graphicsLayer { this.alpha = alpha },
                                horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically,
                            ) {
                                CompositionLocalProvider(LocalBringIntoViewSpec provides rowSpec) { pills() }
                            }
                        }
                    }
                }
                val columns = ((maxWidth - PageGutter * 2 + PosterGap) / (poster + PosterGap)).toInt().coerceAtLeast(1)
                CinematicScope(this, focusedRow, rowSpec, columns).content()
            }
        }
    }
}

/** The focused title's name, details and summary, low on the hero so it sits just above the rows. */
@Composable
private fun CinematicHero(entry: HeroEntry?, label: String?, height: Dp) {
    val state = LocalAppState.current
    val api = state.api
    Box(Modifier.fillMaxWidth().height(height)) {
        AnimatedContent(entry, transitionSpec = { fadeIn(tween(160)) togetherWith fadeOut(tween(120)) }, contentKey = { it?.id }, label = "hero",
            modifier = Modifier.align(Alignment.BottomStart).padding(start = PageGutter, bottom = 10.dp).widthIn(max = 600.dp)
                // A soft shade just behind the text, so it reads on bright art without boxing it in:
                // an oval that fades out before its edge, so no border shows.
                .drawBehind {
                    val c = Offset(size.width * 0.35f, size.height * 0.55f)
                    val r = size.width * 0.8f
                    scale(1f, size.height * 1.1f / r, pivot = c) {
                        drawCircle(Brush.radialGradient(
                            0f to Color.Black.copy(alpha = 0.34f), 0.55f to Color.Black.copy(alpha = 0.16f), 1f to Color.Transparent,
                            center = c, radius = r,
                        ), radius = r, center = c)
                    }
                }) { e ->
            if (e == null) return@AnimatedContent
            HeroText(e, label, small = true)
        }
    }
}
