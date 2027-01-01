package com.wrentv.phone.ui

import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WatchState
import com.wrentv.tv.data.comingDay
import com.wrentv.tv.ui.PosterMosaic
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Sizes that change between phones and tablets. */
class Metrics(val compact: Boolean, val scale: Float = 1f, side: Dp = 0.dp) {
    /** The margin at a page's sides, wider beside a camera on a phone held sideways. */
    val gutter: Dp = maxOf(if (compact) 16.dp else 28.dp, side + 8.dp)
    /** Posters and tiles scale with the poster size setting. */
    val poster: Dp get() = (if (compact) 112.dp else 150.dp) * scale
    val landscape: Dp get() = (if (compact) 250.dp else 280.dp) * scale
    val cardSpacing: Dp get() = if (compact) 12.dp else 16.dp
    val rowSpacing: Dp get() = if (compact) 18.dp else 26.dp
    val gridMin: Dp get() = (if (compact) 100.dp else 150.dp) * scale
    val hubWidth: Dp get() = if (compact) 148.dp else 184.dp
    val hubHeight: Dp get() = if (compact) 84.dp else 104.dp
    val heroTitle: Int get() = if (compact) 33 else 44
}

@Composable
fun metrics(): Metrics = Metrics(
    LocalConfiguration.current.screenWidthDp < 600,
    when (LocalAppState.current.posterSize) {
        "small" -> 0.85f
        "large" -> 1.25f
        else -> 1f
    },
    WindowInsets.displayCutout.asPaddingValues().let { maxOf(it.calculateLeftPadding(LayoutDirection.Ltr), it.calculateRightPadding(LayoutDirection.Ltr)) },
)

// The page's frame

/** The menu runs along the top, so pages have no search bar of their own. */
val LocalTopMenu = staticCompositionLocalOf { false }
val TopMenuHeight = 60.dp

/** Clears the status bar, and the menu on a tablet. */
@Composable
fun Modifier.pageTop(): Modifier = statusBarsPadding().padding(top = if (LocalTopMenu.current) TopMenuHeight else 0.dp)

/** How far the page on show has scrolled, so the menu can turn solid over it. Pages without artwork say nothing and get a solid menu. */
class PageScroll {
    val pages = mutableStateListOf<State<Boolean>>()
    val solid: Boolean get() = pages.lastOrNull()?.value ?: true
}

val LocalPageScroll = compositionLocalOf { PageScroll() }

/** Lets the menu stay clear over a page's artwork until it scrolls by. */
@Composable
fun ArtworkPage(list: LazyListState) {
    val scroll = LocalPageScroll.current
    val far = with(LocalDensity.current) { 220.dp.toPx() }
    val solid = remember(list) { derivedStateOf { list.firstVisibleItemIndex > 0 || list.firstVisibleItemScrollOffset > far } }
    DisposableEffect(solid) { scroll.pages += solid; onDispose { scroll.pages -= solid } }
}

/** Pulling the page down loads it again. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PullDown(refresh: () -> Unit, content: @Composable BoxScope.() -> Unit) {
    val scope = rememberCoroutineScope()
    val pull = rememberPullToRefreshState()
    var on by remember { mutableStateOf(false) }
    PullToRefreshBox(on, { on = true; refresh(); scope.launch { delay(900); on = false } }, Modifier.fillMaxSize(), pull, indicator = {
        PullToRefreshDefaults.Indicator(pull, on, Modifier.align(Alignment.TopCenter).pageTop().padding(top = if (LocalTopMenu.current) 0.dp else 50.dp), containerColor = Wren.surfaceHigh, color = Wren.cream)
    }, content = content)
}

/** A page with its name at the top. A pushed one has an arrow back. */
@Composable
fun Page(title: String, subtitle: String? = null, actions: @Composable RowScope.() -> Unit = {}, content: @Composable BoxScope.() -> Unit) {
    val m = metrics()
    val nav = LocalNavigator.current
    Column(Modifier.fillMaxSize().pageTop()) {
        val back = nav.stack().isNotEmpty()
        Row(Modifier.fillMaxWidth().padding(start = if (back) m.gutter - 4.dp else m.gutter, end = m.gutter, top = 8.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            if (back) RoundButton(Icons.AutoMirrored.Rounded.ArrowBack, "Back", { nav.back() }, size = 42.dp)
            Column(Modifier.weight(1f)) {
                Words(title, if (back) 23.sp else 30.sp, Modifier.semantics { heading() }, heading = true, lines = 1)
                if (subtitle != null) Words(subtitle, 13.5.sp, color = Wren.secondary, lines = 1)
            }
            actions()
        }
        Box(Modifier.weight(1f).fillMaxWidth(), content = content)
    }
}

// Pictures

@Composable
fun RemoteImage(url: String?, modifier: Modifier = Modifier, contentScale: ContentScale = ContentScale.Crop, alignment: Alignment = Alignment.Center, ground: Color = Color.White.copy(alpha = 0.06f)) {
    Box(modifier.background(if (contentScale == ContentScale.Crop) ground else Color.Transparent)) {
        if (url != null) AsyncImage(url, null, Modifier.fillMaxSize(), contentScale = contentScale, alignment = alignment)
    }
}

/** How far through something is, over the bottom of its artwork. */
@Composable
fun BoxScope.ProgressStrip(fraction: Double) {
    Box(Modifier.align(Alignment.BottomCenter).padding(start = 8.dp, end = 8.dp, bottom = 8.dp).fillMaxWidth().height(4.dp).shadow(3.dp, CircleShape).background(Color(0xFF8A8790), CircleShape)) {
        Box(Modifier.fillMaxWidth(fraction.toFloat().coerceIn(0.03f, 1f)).height(4.dp).background(Wren.ember, CircleShape))
    }
}

/** "52m left" for something partly watched. */
fun timeLeft(p: WatchState): String? {
    val left = p.duration - p.position
    if (p.duration <= 0 || left <= 60) return null
    return "${formatDuration(left)} left"
}

fun formatDuration(seconds: Double): String {
    val s = Math.round(seconds).toInt()
    val h = s / 3600
    val m = (s % 3600) / 60
    return if (h > 0) "${h}h ${m}m" else "${m}m"
}

fun formatClock(seconds: Double): String {
    if (!seconds.isFinite() || seconds < 0) return "0:00"
    val s = seconds.toInt()
    val h = s / 3600
    val m = (s % 3600) / 60
    val sec = s % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, sec) else "%d:%02d".format(m, sec)
}

// Cards

/** Artwork to tap, which sinks a little under a finger; holding it opens [menu]. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun Tappable(onClick: () -> Unit, label: String, modifier: Modifier = Modifier, menu: (@Composable (close: () -> Unit) -> Unit)? = null, content: @Composable () -> Unit) {
    val source = remember { MutableInteractionSource() }
    val pressed by source.collectIsPressedAsState()
    val haptic = LocalHapticFeedback.current
    var open by remember { mutableStateOf(false) }
    Box(modifier) {
        Box(Modifier.scale(if (pressed || open) 0.97f else 1f).alpha(if (pressed) 0.85f else 1f).semantics(mergeDescendants = true) { contentDescription = label }
            .combinedClickable(source, null, onLongClick = if (menu != null) { { haptic.performHapticFeedback(HapticFeedbackType.LongPress); open = true } } else null, onLongClickLabel = "More", onClick = onClick)) { content() }
        if (menu != null) PopMenu(open, { open = false }, 290.dp) { menu { open = false } }
    }
}

private val CardShape = RoundedCornerShape(10.dp)

/** A card's name and a line under it. */
@Composable
private fun CardWords(title: String, detail: String?, warn: Boolean = false) {
    Words(title, 15.sp, Modifier.padding(top = 6.dp), weight = FontWeight.Medium, lines = 1)
    if (!detail.isNullOrEmpty()) Words(detail, 13.sp, color = if (warn) Wren.warn else Wren.secondary, lines = 1)
}

/** A poster that opens its title. Without [width] it fills its column of a grid. */
@Composable
fun PosterCard(item: Item, modifier: Modifier = Modifier, width: Dp? = null, onWatchlist: Boolean = false) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    Tappable({ nav.push(Route.Detail(item.id, item)) }, item.displayTitle, modifier.then(if (width != null) Modifier.width(width) else Modifier.fillMaxWidth()), { ItemMenu(item, onWatchlist = onWatchlist) }) {
        Column {
            Box(Modifier.fillMaxWidth().aspectRatio(2f / 3f).clip(CardShape), contentAlignment = Alignment.Center) {
                RemoteImage(state.api?.imageUrl(item.posterPath), Modifier.fillMaxSize())
                if (item.posterPath == null) Words(item.title, 16.sp, Modifier.padding(8.dp), heading = true, align = TextAlign.Center, lines = 4)
                if (item.inProgress) item.progress?.let { ProgressStrip(it.fraction) }
                val left = item.unwatchedCount ?: 0
                if (item.isWatched) WatchedTick(Modifier.align(Alignment.TopEnd).padding(7.dp))
                else if (left > 0) Words("$left", 12.sp, Modifier.align(Alignment.TopEnd).padding(6.dp).background(Wren.ember, CircleShape).padding(horizontal = 7.dp, vertical = 2.dp), weight = FontWeight.Bold, color = Color.White)
            }
            val n = item.childCount ?: 0
            CardWords(item.displayTitle, if (item.kind == "show" && n > 0) "$n episode${if (n == 1) "" else "s"}" else if (item.kind != "season") item.year?.toString() else null)
        }
    }
}

/** The card that opens all of what a row shows a part of, over some of its [posters]. */
@Composable
fun MoreCard(label: String, sub: String, posters: List<String>, width: Dp, onClick: () -> Unit) {
    val state = LocalAppState.current
    Tappable(onClick, "$label, $sub", Modifier.width(width)) {
        Box(Modifier.fillMaxWidth().aspectRatio(2f / 3f).clip(CardShape).background(Wren.surfaceHigh).border(1.dp, Color.White.copy(alpha = 0.1f), CardShape), contentAlignment = Alignment.Center) {
            PosterMosaic(posters.mapNotNull { state.api?.imageUrl(it, "w185") }, Modifier.fillMaxSize())
            Column(Modifier.padding(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Symbol(Icons.AutoMirrored.Rounded.ArrowForward, 24.dp)
                Words(label, 15.sp, Modifier.padding(top = 8.dp), weight = FontWeight.Medium, lines = 2, align = TextAlign.Center)
                Words(sub, 13.sp, color = Wren.cream.copy(alpha = 0.8f), lines = 1)
            }
        }
    }
}

/** Something being watched: tapping it carries on. */
@Composable
fun LandscapeCard(item: Item, width: Dp? = null, continuing: Boolean = false) {
    val state = LocalAppState.current
    val acts = rememberActs()
    val scope = rememberCoroutineScope()
    Tappable({ scope.launch { acts.play(item) } }, item.showTitle ?: item.title, if (width != null) Modifier.width(width) else Modifier.fillMaxWidth(), { ItemMenu(item, continuing = continuing) }) {
        Column {
            Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(CardShape)) {
                RemoteImage(state.api?.imageUrl(item.stillPath ?: item.backdropPath, "w500"), Modifier.fillMaxSize())
                item.progress?.takeIf { it.position > 0 }?.let { ProgressStrip(it.fraction) }
            }
            val left = item.progress?.let(::timeLeft)
            if (item.kind == "episode") CardWords(item.showTitle ?: item.title, listOfNotNull("${item.episodeLabel} · ${item.title}", left).joinToString(" · "))
            else CardWords(item.title, listOfNotNull(item.year?.toString(), left).joinToString(" · "))
        }
    }
}

/** A TMDB title: the server's own copy when it has one, else its listing. */
@Composable
fun TitleCard(t: TitleView, width: Dp? = null, rank: Int? = null, detail: String? = null) {
    val state = LocalAppState.current
    val acts = rememberActs()
    val item = t.item
    val shape = if (width != null) Modifier.width(width) else Modifier.fillMaxWidth()
    Tappable({ acts.open(t) }, t.title, shape, { if (item != null) ItemMenu(item) else TitleMenu(t) }) {
        Column {
            Box(Modifier.fillMaxWidth().aspectRatio(2f / 3f).clip(CardShape), contentAlignment = Alignment.Center) {
                val poster = item?.posterPath ?: t.posterPath
                RemoteImage(state.api?.imageUrl(poster), Modifier.fillMaxSize().alpha(if (item == null && !state.canStream) 0.55f else 1f))
                if (poster == null) Words(t.title, 16.sp, Modifier.padding(8.dp), heading = true, align = TextAlign.Center, lines = 4)
                if (item?.inProgress == true) item.progress?.let { ProgressStrip(it.fraction) }
                if (item?.isWatched == true || t.watched) WatchedTick(Modifier.align(Alignment.TopEnd).padding(7.dp))
                if (rank != null) Words("$rank", 15.sp, Modifier.align(Alignment.TopStart).padding(6.dp).background(Wren.background.copy(alpha = 0.82f), RoundedCornerShape(7.dp)).padding(horizontal = 8.dp, vertical = 2.dp), heading = true)
            }
            val home = if (t.coming) comingDay(t.availableOn)?.let { if (it == "Today" || it == "Tomorrow") "At home ${it.lowercase()}" else "At home $it" } ?: "Coming soon" else null
            CardWords(t.title, home ?: detail ?: t.role?.takeIf { it.isNotEmpty() } ?: t.year?.toString(), warn = home != null)
        }
    }
}

// Rows and grids

/** A row of cards under its name, which leads to the rest when there's somewhere to go. */
@Composable
fun Shelf(title: String, subtitle: String? = null, onOpen: (() -> Unit)? = null, state: LazyListState = rememberLazyListState(), modifier: Modifier = Modifier, content: LazyListScope.() -> Unit) {
    val m = metrics()
    Column(modifier) {
        ShelfTitle(title, subtitle, onOpen)
        LazyRow(state = state, contentPadding = PaddingValues(horizontal = m.gutter), horizontalArrangement = Arrangement.spacedBy(m.cardSpacing), content = content)
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
fun ShelfTitle(title: String, subtitle: String? = null, onOpen: (() -> Unit)? = null) {
    Row(
        Modifier.padding(horizontal = metrics().gutter).padding(bottom = 10.dp).then(if (onOpen != null) Modifier.combinedClickable(null, null, onClick = onOpen) else Modifier).semantics { heading() },
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Words(title, 20.sp, Modifier.weight(1f, fill = false), heading = true, lines = 1)
        if (onOpen != null) Symbol(Icons.Rounded.ChevronRight, 23.dp, Wren.secondary)
        if (subtitle != null) Words(subtitle, 13.sp, Modifier.padding(start = 8.dp, top = 3.dp), color = Wren.secondary, lines = 1)
    }
}

/** Cards in as many columns as fit. */
@Composable
fun CardGrid(state: LazyGridState = rememberLazyGridState(), min: Dp = metrics().gridMin, top: Dp = 8.dp, content: LazyGridScope.() -> Unit) {
    val m = metrics()
    LazyVerticalGrid(
        GridCells.Adaptive(min), Modifier.fillMaxSize(), state,
        contentPadding = PaddingValues(start = m.gutter, end = m.gutter, top = top, bottom = 28.dp),
        horizontalArrangement = Arrangement.spacedBy(m.cardSpacing), verticalArrangement = Arrangement.spacedBy(m.rowSpacing), content = content,
    )
}

fun LazyGridScope.fullWidth(key: Any? = null, content: @Composable () -> Unit) = item(key, span = { GridItemSpan(maxLineSpan) }) { content() }

/** Loads what's next as the end of a grid comes near. */
@Composable
fun NearEnd(grid: LazyGridState, count: Int, act: () -> Unit) {
    val near by remember(grid, count) { derivedStateOf { count > 0 && (grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= count - 12 } }
    LaunchedEffect(near, count) { if (near) act() }
}

/** Reaches [by] past both sides of what it's in. */
fun Modifier.wide(by: Dp): Modifier = layout { m, c ->
    val more = by.roundToPx() * 2
    val p = m.measure(c.copy(minWidth = c.maxWidth + more, maxWidth = c.maxWidth + more))
    layout(c.maxWidth, p.height) { p.place(-more / 2, 0) }
}

/** An episode a search found, which opens its page. */
@Composable
fun EpisodeResult(item: Item) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    Tappable({ nav.push(Route.Detail(item.id, item)) }, "${item.showTitle}, ${item.title}", Modifier.width(metrics().landscape), { ItemMenu(item) }) {
        Column {
            Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(CardShape)) { RemoteImage(state.api?.imageUrl(item.stillPath ?: item.backdropPath, "w500"), Modifier.fillMaxSize()) }
            CardWords(item.showTitle ?: item.title, "${item.episodeLabel} · ${item.title}")
        }
    }
}
