package com.wrentv.tv.ui.screens

import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import com.wrentv.tv.ui.VersionPick
import com.wrentv.tv.ui.LocalRouteKey
import kotlinx.coroutines.android.awaitFrame
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Bookmark
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.DownloadDone
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Replay
import androidx.compose.material.icons.rounded.Theaters
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.SubcomposeLayout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import coil3.compose.AsyncImage
import com.wrentv.tv.data.CastMember
import com.wrentv.tv.data.Extras
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.ItemDetail
import com.wrentv.tv.data.MediaFileView
import com.wrentv.tv.data.OfflineItem
import com.wrentv.tv.data.Ratings
import com.wrentv.tv.data.Studio
import com.wrentv.tv.data.UpcomingEpisode
import com.wrentv.tv.data.comingDay
import com.wrentv.tv.player.ThemeMusic
import com.wrentv.tv.ui.ArtCard
import com.wrentv.tv.ui.Badge
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.EmptyState
import com.wrentv.tv.ui.EpisodeCard
import com.wrentv.tv.ui.HeroScrim
import com.wrentv.tv.ui.ListRow
import com.wrentv.tv.ui.Loaded
import com.wrentv.tv.ui.Loading
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.LocalNotices
import com.wrentv.tv.ui.Menu
import com.wrentv.tv.ui.MenuDivider
import com.wrentv.tv.ui.MenuRow
import com.wrentv.tv.ui.PageGutter
import com.wrentv.tv.ui.Panel
import com.wrentv.tv.ui.PillButton
import com.wrentv.tv.ui.PlayTarget
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.RemoteImage
import com.wrentv.tv.ui.RoundButton
import com.wrentv.tv.ui.Route
import com.wrentv.tv.ui.SeasonName
import com.wrentv.tv.ui.SectionTitle
import com.wrentv.tv.ui.Shelf
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.TitleCard
import com.wrentv.tv.ui.UpcomingCard
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.formatBytes
import com.wrentv.tv.ui.formatDuration
import com.wrentv.tv.ui.menuAnchor
import com.wrentv.tv.ui.playTarget
import com.wrentv.tv.ui.rememberFocus
import com.wrentv.tv.ui.rememberLoaded
import com.wrentv.tv.ui.rememberMenu
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** A movie, show, season or episode, filling the screen. */
@Composable
fun DetailScreen(itemId: String, seed: Item?) {
    val state = LocalAppState.current
    val detail = rememberLoaded<ItemDetail>("item:$itemId", state.refreshTick) { state.api?.item(itemId) }
    val extras = rememberLoaded<Extras>("extras:$itemId") { state.api?.extras(itemId) }
    val item = detail.value?.item ?: seed
    if (item == null) {
        if (detail.error != null) EmptyState("Couldn’t load", detail.error, Modifier.padding(top = 120.dp), Icons.Rounded.WifiOff) else Loading(Modifier.padding(top = 120.dp))
        return
    }
    DetailPage(item, detail, extras.value, extras.value != null || extras.error != null)
}

/** Looking for more versions of a title, and what came of it. */
private class Look {
    var on by mutableStateOf(false)
    var note by mutableStateOf<String?>(null)
    /** The versions there were before the last look, so new ones say so. */
    var known by mutableStateOf<Set<String>?>(null)
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun DetailPage(item: Item, loaded: Loaded<ItemDetail>, extras: Extras?, extrasLoaded: Boolean) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val detail = loaded.value
    // The file to play; null lets the server pick the best fit.
    val version = rememberSaveable(item.id, saver = VersionPick.Saver) { VersionPick() }
    val versionId = version.id
    var downloading by remember { mutableStateOf<Item?>(null) }
    val look = remember(item.id) { Look() }
    val menu = rememberItemMenu()
    val list = rememberLazyListState()
    val show = detail?.show ?: if (item.kind == "show") item else null
    val backdrop = item.backdropPath ?: detail?.show?.backdropPath ?: item.stillPath
    ThemeEffect(item, show)
    WatchLook(item.id, loaded, look)
    LaunchedEffect(detail) { version.loaded(detail) }

    fun play(target: Item, fromStart: Boolean = false) {
        val showTitle = if (target.kind == "episode") detail?.show?.title ?: (if (item.kind == "show") item.title else null) ?: target.showTitle else null
        nav.play(target.playTarget(showTitle, fromStart, if (target.id == item.id) version.toPlay(detail) else null))
    }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        // The artwork stays put behind everything and dims as the page scrolls.
        val dim by animateFloatAsState(
            // In steps, so it only animates when the page has really moved on.
            when { list.firstVisibleItemIndex > 0 -> 0.22f; list.firstVisibleItemScrollOffset > with(LocalDensity.current) { 120.dp.roundToPx() } -> 0.4f; else -> 1f }, tween(300), label = "dim")
        Box(Modifier.fillMaxSize().alpha(dim)) {
            RemoteImage(state.api?.imageUrl(backdrop, "w1280"), Modifier.fillMaxSize(), alignment = Alignment.TopCenter)
            HeroScrim(Modifier.fillMaxSize())
        }
        // The TV default keeps whatever has focus at a fixed spot, so moving along the
        // buttons nudged the page up and down. This page scrolls only to bring
        // something on screen; the rows inside keep the default.
        val rows = LocalBringIntoViewSpec.current
        var heroHeight by remember { mutableIntStateOf(0) }
        var inHero by remember { mutableStateOf(false) }
        // The logo gets the room the rest of the hero leaves: with the buttons above the
        // bottom band, a long summary would otherwise push it off the top of the screen.
        val logoRoom = maxHeight * (1 - HeroBottomBand) - LogoTopMargin
        // Ratings arrive just after the page opens and grow the hero; it shows once
        // they're in (or after a moment without them), so the logo is sized only once.
        val settled = detail != null && (extrasLoaded || (item.kind != "movie" && item.kind != "show"))
        var waited by remember { mutableStateOf(false) }
        LaunchedEffect(Unit) { delay(1200); waited = true }
        val heroAlpha by animateFloatAsState(if (settled || waited) 1f else 0f, tween(240), label = "hero")
        val spec = remember(list) { DetailScroll(list) { if (inHero) heroHeight else null } }
        LaunchedEffect(heroHeight, inHero) {
            if (inHero) list.animateScrollToItem(0, spec.heroScroll(heroHeight, list.layoutInfo.viewportSize.height.toFloat()))
        }
        val heroMin = maxHeight * 0.8f
        CompositionLocalProvider(LocalBringIntoViewSpec provides spec) {
            LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = PaddingValues(bottom = 56.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                item("hero") {
                    Box(
                        Modifier.fillMaxWidth().heightIn(min = heroMin).onSizeChanged { heroHeight = it.height }.onFocusChanged { inHero = it.hasFocus }
                            .graphicsLayer { alpha = heroAlpha }.padding(start = PageGutter, end = PageGutter, top = LogoTopMargin),
                        contentAlignment = Alignment.BottomStart,
                    ) {
                        FitTitle(logoRoom, { TitleBlock(item, detail, it) }) {
                            Hero(item, detail, extras, versionId)
                            Actions(item, detail, extras, versionId, version::pick, look, ::play, { menu.collect(it) }) { downloading = it }
                            val note = look.note ?: if (detail?.coming == true) "This isn’t out to watch at home yet. Add it to your watchlist to find it when it is." else null
                            Box(Modifier.height(if (note != null) 54.dp else 30.dp).padding(top = 32.dp)) { if (note != null) Words(note, 14.sp, color = Wren.secondary, lines = 1) }
                        }
                    }
                }
                fun row(key: String, content: @Composable () -> Unit) = item(key) { CompositionLocalProvider(LocalBringIntoViewSpec provides rows) { content() } }
                when {
                    item.kind == "show" && !detail?.children.isNullOrEmpty() -> row("seasons") { Seasons(item, detail!!, ::play, menu) }
                    item.kind == "season" && detail != null -> row("episodes") { EpisodeStrip(detail.children.orEmpty(), detail.upcoming.orEmpty(), detail.nextEpisode?.id, ::play, menu) }
                }
                if (extras != null && (item.kind == "movie" || item.kind == "show")) {
                    if (extras.cast.isNotEmpty()) row("cast") { CastShelf(extras.cast) }
                    extras.franchise?.takeIf { it.titles.isNotEmpty() }?.let { f ->
                        row("franchise") {
                            Shelf(f.name, subtitle = "${f.titles.size} films") {
                                items(f.titles.distinctBy { it.id }, key = { it.id }) { t -> TitleCard(t, Modifier.rememberFocus("franchise:${t.id}"), onLongClick = { menu.open(t) }) }
                            }
                        }
                    }
                    val shown = extras.franchise?.titles.orEmpty().map { it.id }.toSet()
                    val like = extras.moreLikeThis.distinctBy { it.id }.filter { it.id !in shown }
                    if (like.isNotEmpty()) row("more") {
                        Shelf("More like this") {
                            items(like, key = { it.id }) { t -> TitleCard(t, Modifier.rememberFocus("more:${t.id}"), onLongClick = { menu.open(t) }) }
                        }
                    }
                    if (extras.studios.isNotEmpty()) row("studios") { StudioShelf(extras.studios) }
                }
                val files = detail?.files.orEmpty()
                if (files.isNotEmpty()) item("files") { FileSection(files) }
            }
        }
    }
    downloading?.let { DownloadPanel(it, show, if (it.id == item.id) versionId else null) { downloading = null } }
}

/** Follows a look for versions until it's over, showing what it finds as it comes. */
@Composable
private fun WatchLook(id: String, loaded: Loaded<ItemDetail>, look: Look) {
    val state = LocalAppState.current
    LaunchedEffect(id, loaded.value?.looking) {
        val api = state.api
        if (loaded.value?.looking != true || api == null) return@LaunchedEffect
        if (look.known == null) look.known = loaded.value?.files.orEmpty().map { it.id }.toSet()
        look.on = true
        look.note = "Looking for new versions…"
        var misses = 0
        while (true) {
            delay(2000)
            val v = try { api.versions(id) } catch (e: CancellationException) { throw e } catch (_: Exception) { if (++misses > 5) break else continue }
            misses = 0
            if (v.versions.size != loaded.value?.files.orEmpty().size) {
                try { api.item(id) } catch (e: CancellationException) { throw e } catch (_: Exception) { null }?.let { loaded.value = it.copy(looking = true) }
            }
            if (!v.looking) break
        }
        val new = loaded.value?.files.orEmpty().count { it.id !in look.known.orEmpty() }
        look.on = false
        look.note = if (new > 0) "Found $new new version${if (new == 1) "" else "s"}." else "Nothing new was found. You have the best there is right now."
        // In the app's scope, as the page having what it asked for ends this.
        state.scope.launch {
            runCatching { api.item(id) }.getOrNull()?.let { loaded.value = it }
            delay(8000)
            look.note = null
        }
    }
}

/** The share of the screen kept clear below the hero's buttons. */
private const val HeroBottomBand = 0.16f
private val LogoMax = 140.dp
private val LogoMin = 64.dp
private val LogoTopMargin = 40.dp

/**
 * Scrolls only as far as it takes to show the target, keeping a band at the top
 * and a bigger one at the bottom (for the text under a card); doesn't move for
 * what's already inside. Something too tall for both bands gets them shrunk.
 *
 * While the hero has focus ([hero] gives its height), the page sits where it
 * opened instead: at the top, or only as far down as shows the buttons.
 */
@OptIn(ExperimentalFoundationApi::class)
private class DetailScroll(val list: LazyListState, val hero: () -> Int?) : BringIntoViewSpec {
    private val TOP = 0.06f
    private val BOTTOM = HeroBottomBand

    /** Where the page sits with the hero focused: its bottom just above the bottom band. */
    fun heroScroll(height: Int, containerSize: Float): Int = (height - containerSize * (1 - BOTTOM)).coerceAtLeast(0f).toInt()

    override fun calculateScrollDistance(offset: Float, size: Float, containerSize: Float): Float {
        hero()?.let { h ->
            // Below the hero, the scroll isn't known exactly; head up until it is.
            return if (list.firstVisibleItemIndex == 0) (heroScroll(h, containerSize) - list.firstVisibleItemScrollOffset).toFloat() else -containerSize * 4
        }
        val room = (containerSize - size).coerceAtLeast(0f)
        val fit = (room / ((TOP + BOTTOM) * containerSize)).coerceAtMost(1f)
        val top = TOP * containerSize * fit
        val bottom = containerSize - BOTTOM * containerSize * fit
        val end = offset + size
        return when {
            offset >= top - 0.5f && end <= bottom + 0.5f -> 0f
            size > containerSize -> offset
            offset < top -> offset - top
            else -> end - bottom
        }
    }
}

/** The movie's or show's theme while its page (or a season's) is open. */
@Composable
private fun ThemeEffect(item: Item, show: Item?) {
    val state = LocalAppState.current
    val context = LocalContext.current
    val key = when (item.kind) {
        "movie" -> item.id
        "show", "season" -> show?.id ?: item.parentId?.takeIf { item.kind == "season" }
        else -> null
    }
    val api = state.api
    DisposableEffect(key, api, state.themeMusic) {
        if (key != null && api != null && state.themeMusic) ThemeMusic.play(context.applicationContext, api, key, item.id)
        onDispose { ThemeMusic.leave() }
    }
}

/**
 * The title over what's below it, with the logo sized in the same pass to the room the
 * rest leaves, so it opens at its final size.
 */
@Composable
private fun FitTitle(room: Dp, title: @Composable (logoHeight: Dp) -> Unit, below: @Composable () -> Unit) {
    SubcomposeLayout { c ->
        val loose = c.copy(minWidth = 0, minHeight = 0)
        val under = subcompose("below") { Column { below() } }.map { it.measure(loose) }
        val underHeight = under.sumOf { it.height }
        val logo = (room - underHeight.toDp()).coerceIn(LogoMin, LogoMax)
        val top = subcompose("title") { Column { title(logo) } }.map { it.measure(loose) }
        val width = (top + under).maxOfOrNull { it.width } ?: 0
        layout(width, top.sumOf { it.height } + underHeight) {
            var y = 0
            (top + under).forEach { it.place(0, y); y += it.height }
        }
    }
}


@Composable
private fun TitleBlock(item: Item, detail: ItemDetail?, logoHeight: Dp) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val logo = item.logoPath ?: detail?.show?.logoPath
    if (item.kind == "episode" || item.kind == "season") {
        detail?.show?.let { show ->
            // The show's name leads to it.
            Press({ nav.push(Route.Detail(show.id, show)) }, Modifier.rememberFocus("act:show").padding(bottom = 6.dp), RoundedCornerShape(10.dp), label = show.title, ring = false) { focused ->
                Box(Modifier.border(2.dp, if (focused) Wren.cream else Color.Transparent, RoundedCornerShape(10.dp)).padding(6.dp)) {
                    if (logo != null) AsyncImage(state.api?.imageUrl(logo, "w500"), show.title, Modifier.width(220.dp).height(58.dp), contentScale = ContentScale.Fit, alignment = Alignment.CenterStart)
                    else Words(show.title, 20.sp, heading = true, color = Wren.secondary)
                }
            }
        }
        Words(if (item.kind == "episode") "${item.episodeLabel} · ${item.title}" else item.displayTitle, 34.sp, heading = true, lines = 2)
    } else if (logo != null) {
        AsyncImage(state.api?.imageUrl(logo, "w500"), item.title, Modifier.width(400.dp).height(logoHeight), contentScale = ContentScale.Fit, alignment = Alignment.BottomStart)
    } else Words(item.title, 42.sp, heading = true, lines = 2)
}

/** What's under the title: its details, scores and story. */
@Composable
private fun Hero(item: Item, detail: ItemDetail?, extras: Extras?, versionId: String?) {
    val nav = LocalNavigator.current
    val titled = item.kind == "movie" || item.kind == "show"
    val parts = listOfNotNull(
        item.year?.toString(), item.contentRating?.takeIf { it.isNotEmpty() }, item.runtimeMin?.takeIf { it > 0 }?.let { formatDuration(it * 60.0) },
        item.rating?.takeIf { it > 0 }?.let { "★ %.1f".format(it) },
    )
    val file = detail?.files?.firstOrNull { it.id == versionId } ?: detail?.files?.firstOrNull()
    Column(Modifier.widthIn(max = 720.dp)) {
        Row(Modifier.padding(top = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp)) {
            if (parts.isNotEmpty()) Words(parts.joinToString(" · "), 15.sp, color = Wren.cream.copy(alpha = 0.8f), lines = 1)
            if (titled) item.genres.orEmpty().take(3).forEach { g ->
                Press({ nav.push(Route.GenreItems(g)) }, Modifier.rememberFocus("genre:$g"), ring = false) { focused ->
                    Words(g, 13.5.sp, Modifier.background(if (focused) Wren.cream else Wren.cream.copy(alpha = 0.1f), CircleShape).padding(horizontal = 11.dp, vertical = 4.dp), color = if (focused) Wren.ink else Wren.cream, lines = 1)
                }
            }
            file?.badges.orEmpty().forEach { Badge(it) }
        }
        if (extras != null && titled) RatingsRow(extras.ratings, Modifier.padding(top = 9.dp))
        item.tagline?.takeIf { it.isNotEmpty() }?.let {
            Text(it, style = MaterialTheme.typography.bodyLarge.copy(fontStyle = FontStyle.Italic, fontSize = 16.sp), color = Wren.secondary, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 9.dp))
        }
        item.overview?.takeIf { it.isNotEmpty() }?.let { Words(it, 15.5.sp, Modifier.padding(top = 7.dp), color = Wren.cream.copy(alpha = 0.9f), lines = 3) }
    }
}

/** Rotten Tomatoes, IMDb, Metacritic and TMDB scores. */
@Composable
private fun RatingsRow(r: Ratings, modifier: Modifier = Modifier) {
    val rt = r.rottenTomatoes?.takeIf { it > 0 }
    val imdb = r.imdb?.takeIf { it > 0 }
    val mc = r.metacritic?.takeIf { it > 0 }
    val tmdb = r.tmdb?.takeIf { it > 0 }
    if (rt == null && imdb == null && mc == null && tmdb == null) return
    val shape = RoundedCornerShape(7.dp)
    @Composable fun pill(content: @Composable () -> Unit) = Row(Modifier.background(Color.White.copy(alpha = 0.08f), shape).border(1.dp, Color.White.copy(alpha = 0.12f), shape).padding(horizontal = 9.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) { content() }
    @Composable fun score(t: String) = Words(t, 14.sp, weight = FontWeight.Bold, lines = 1)
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        if (rt != null) pill { Box(Modifier.size(11.dp).background(if (rt >= 60) Wren.ember else Wren.good, CircleShape)); score("$rt%") }
        if (imdb != null) pill {
            Words("IMDb", 10.5.sp, Modifier.background(Color(0xFFF5C518), RoundedCornerShape(3.dp)).padding(horizontal = 4.dp), weight = FontWeight.Black, color = Color.Black)
            score("%.1f".format(imdb))
            r.imdbVotes?.takeIf { it > 0 }?.let { Words(compact(it), 12.5.sp, color = Wren.secondary) }
        }
        if (mc != null) pill { Words("MC", 10.5.sp, weight = FontWeight.Black); score("$mc") }
        if (tmdb != null) pill { Words("TMDB", 10.5.sp, weight = FontWeight.Black, color = Color(0xFF00D1D9)); score("${(tmdb * 10).toInt()}%") }
    }
}

private fun compact(n: Int): String = if (n >= 1_000_000) "%.1fM".format(n / 1e6) else if (n >= 1000) "${n / 1000}K" else "$n"

private fun versionName(f: MediaFileView): String =
    f.label ?: listOfNotNull(f.badges.firstOrNull(), f.size.takeIf { it > 0 }?.let(::formatBytes)).joinToString(" · ")

@Composable
private fun Actions(
    item: Item, detail: ItemDetail?, extras: Extras?, versionId: String?, pick: (String?) -> Unit, look: Look,
    play: (Item, Boolean) -> Unit, collect: (Item) -> Unit, download: (Item) -> Unit,
) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val acts = rememberActs()
    val soon = detail?.coming == true
    // Coming back to the page, the remote returns to where it was instead.
    val route = LocalRouteKey.current
    val fresh = remember { nav.focus[route] == null }
    // Whoever may stream can have this looked for again.
    val canLook = state.canStream && detail?.streaming == true && item.isPlayable
    fun again() {
        if (look.on) return
        look.known = detail?.files.orEmpty().map { it.id }.toSet()
        acts.findVersions(item)
    }
    Row(Modifier.padding(top = 18.dp), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
        val next = detail?.nextEpisode ?: if (item.kind == "season") detail?.children?.firstOrNull { !it.isWatched } else null
        if (soon) PlayButton("", coming = comingDay(detail?.availableOn) ?: "", modifier = Modifier.rememberFocus("act:play", default = true)) {}
        else if (item.isPlayable) {
            PlayButton(if (item.inProgress) "Resume" else "Play", item.progress.takeIf { item.inProgress }, Modifier.rememberFocus("act:play", default = true)) { play(item, false) }
            if (item.inProgress) RoundButton(Icons.Rounded.Replay, "Start over", { play(item, true) }, Modifier.rememberFocus("act:restart"))
        } else if (next != null) {
            PlayButton("${if (next.inProgress) "Resume" else "Play"} ${next.episodeLabel}", next.progress.takeIf { next.inProgress }, Modifier.rememberFocus("act:play", default = true)) { play(next, false) }
            if (next.inProgress) RoundButton(Icons.Rounded.Replay, "Start over", { play(next, true) }, Modifier.rememberFocus("act:restart"))
        }
        extras?.trailer?.let { t -> RoundButton(Icons.Rounded.Theaters, "Trailer", { nav.push(Route.Trailer(t.youtubeKey, item.title)) }, Modifier.rememberFocus("act:trailer")) }
        if (detail?.onWatchlist != null) WatchlistButton(item, detail.onWatchlist == true, start = soon && fresh)
        if (!soon) {
            RoundButton(if (item.isFinished) Icons.Rounded.CheckCircle else Icons.Rounded.Check, if (item.isFinished) "Watched" else "Mark as watched",
                { acts.watched(item, !item.isFinished) }, Modifier.rememberFocus("act:watched"), on = item.isFinished)
            if (item.isPlayable && detail?.canDownload == true && (!detail.files.isNullOrEmpty() || detail.streaming == true)) DownloadButton(item) { download(item) }
        }
        if (state.isAdmin && (item.kind == "movie" || item.kind == "show")) RoundButton(Icons.Rounded.Add, "Add to collection", { collect(item) }, Modifier.rememberFocus("act:collect"))
        if (soon) {
            if (canLook) Capsule(if (look.on) "Checking…" else "Check again", ::again, Modifier.rememberFocus("act:again"), icon = Icons.Rounded.Refresh)
        } else if (item.isPlayable && ((detail?.files?.size ?: 0) > 1 || canLook)) VersionButton(detail?.files.orEmpty(), versionId, pick, look, if (canLook) ::again else null)
    }
}

/** Flips at once; the server catches up behind it. */
@Composable
private fun WatchlistButton(item: Item, listed: Boolean, start: Boolean = false) {
    // A title that isn't out has nothing to play, so the remote starts here.
    val here = remember { FocusRequester() }
    LaunchedEffect(start) {
        if (!start) return@LaunchedEffect
        awaitFrame()
        runCatching { here.requestFocus() }
    }
    val state = LocalAppState.current
    val notices = LocalNotices.current
    var on by remember(item.id, listed) { mutableStateOf(listed) }
    RoundButton(if (on) Icons.Rounded.Bookmark else Icons.Rounded.BookmarkBorder, if (on) "On your watchlist" else "Add to watchlist", {
        val next = !on
        on = next
        state.scope.launch {
            try {
                state.api?.setWatchlist(item.id, next)
                state.refreshTick++
            } catch (e: Exception) {
                on = !next
                notices.show(e.message)
            }
        }
    }, Modifier.focusRequester(here).rememberFocus("act:watchlist"), on = on)
}

@Composable
private fun DownloadButton(item: Item, open: () -> Unit) {
    val x = LocalAppState.current.downloads.item(item.id)
    val here = Modifier.rememberFocus("act:dl")
    when {
        x?.status == OfflineItem.Status.DONE -> RoundButton(Icons.Rounded.DownloadDone, "Downloaded", open, here, on = true)
        x != null && (x.active || x.status == OfflineItem.Status.WAITING) ->
            Capsule(if (x.status == OfflineItem.Status.DOWNLOADING) "${(x.fraction * 100).toInt()}%" else x.message ?: "Preparing…", open, here, icon = Icons.Rounded.Download)
        else -> RoundButton(Icons.Rounded.Download, "Download", open, here)
    }
}

/** Which file plays, and asking for more of them. */
@Composable
private fun VersionButton(files: List<MediaFileView>, picked: String?, pick: (String?) -> Unit, look: Look, again: (() -> Unit)?) {
    val m = rememberMenu()
    Press({ m.open = true }, Modifier.menuAnchor(m).rememberFocus("act:version"), ring = false) { focused ->
        val ink = if (focused) Wren.ink else Wren.cream
        Row(Modifier.height(44.dp).background(if (focused) Color.White else Wren.cream.copy(alpha = 0.11f), CircleShape).then(if (focused) Modifier else Modifier.border(1.dp, Wren.cream.copy(alpha = 0.1f), CircleShape)).padding(start = 20.dp, end = 14.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Words("Version", 15.5.sp, weight = FontWeight.Medium, color = if (focused) Wren.ink.copy(alpha = 0.65f) else Wren.secondary)
            Words(files.firstOrNull { it.id == picked }?.let(::versionName) ?: "Auto", 15.5.sp, Modifier.widthIn(max = 180.dp), weight = FontWeight.SemiBold, color = ink, lines = 1)
            if (look.on) WrenSpinner(size = 16.dp) else Symbol(Icons.Rounded.KeyboardArrowDown, 20.dp, ink.copy(alpha = 0.7f))
        }
    }
    Menu(m, above = true, minWidth = 320.dp) {
        MenuRow("Auto", { m.open = false; pick(null) }, detail = "Picks what plays best on this TV", selected = picked == null)
        files.forEach { f ->
            MenuRow(versionName(f), { m.open = false; pick(f.id) }, detail = if (f.label == null) null else f.badges.joinToString(" · "), selected = picked == f.id, isNew = look.known?.contains(f.id) == false)
        }
        if (again != null) {
            MenuDivider()
            // Stays open, filling in as versions come.
            MenuRow(if (look.on) "Looking…" else "Look for new versions", again, detail = "If none of these is right, or won’t play", icon = Icons.Rounded.Refresh, spinning = look.on)
        }
    }
}

/** Saving to this TV: start, pause, or play and remove a finished copy. */
@Composable
private fun DownloadPanel(item: Item, show: Item?, fileId: String?, close: () -> Unit) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val x = state.downloads.item(item.id)
    Panel(close, if (item.kind == "episode") "${item.episodeLabel} · ${item.title}" else item.title) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            when {
                x?.status == OfflineItem.Status.DONE -> {
                    ListRow("Play Downloaded Copy", {
                        close()
                        state.downloads.localFile(x)?.let { f ->
                            nav.play(PlayTarget(x.id, x.displayTitle, x.subtitle, localFile = f.absolutePath, localPosition = x.position))
                        }
                    }, Modifier.rememberFocus("dl:play", default = true), detail = formatBytes(x.size))
                    ListRow("Remove Download", { close(); state.downloads.remove(x.id) })
                }
                x != null && (x.active || x.status == OfflineItem.Status.WAITING) -> {
                    ListRow("Pause Download", { close(); state.downloads.pause(x.id) }, Modifier.rememberFocus("dl:pause", default = true),
                        detail = if (x.size > 0) "${formatBytes(x.received)} of ${formatBytes(x.size)}" else x.message)
                    ListRow("Cancel Download", { close(); state.downloads.remove(x.id) })
                }
                else -> {
                    ListRow(
                        when (x?.status) { OfflineItem.Status.FAILED -> "Retry Download"; OfflineItem.Status.PAUSED -> "Resume Download"; else -> "Download to This TV" },
                        {
                            close()
                            if (x?.status == OfflineItem.Status.PAUSED) state.downloads.resume(x.id)
                            else state.downloads.add(item, show, fileId, state.server?.name ?: "")
                        },
                        Modifier.rememberFocus("dl:add", default = true),
                        detail = x?.message ?: "Watch without a connection to the server",
                    )
                    if (x != null) ListRow("Remove", { close(); state.downloads.remove(x.id) })
                }
            }
        }
    }
}

// Seasons & episodes

@Composable
private fun Seasons(show: Item, detail: ItemDetail, play: (Item, Boolean) -> Unit, menu: ItemMenuState) {
    val state = LocalAppState.current
    val notices = LocalNotices.current
    val seasons = detail.children.orEmpty()
    // The season of the next episode to watch, else the first regular one.
    val default = remember(seasons, detail.nextEpisode) {
        seasons.firstOrNull { it.id == detail.nextEpisode?.parentId } ?: seasons.firstOrNull { it.seasonNumber > 0 } ?: seasons.first()
    }
    var seasonId by rememberSaveable(show.id) { mutableStateOf<String?>(null) }
    val season = seasons.firstOrNull { it.id == seasonId } ?: default
    val at = seasons.indexOf(season)
    val loaded = rememberLoaded<ItemDetail>("season:${season.id}", state.refreshTick) { state.api?.item(season.id) }
    val episodes = loaded.value?.children
    val m = rememberMenu()
    Column {
        Row(Modifier.padding(start = PageGutter - 9.dp, end = PageGutter), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (seasons.size > 1) {
                SeasonName(season.displayTitle, { m.open = true }, Modifier.menuAnchor(m).rememberFocus("season:name"))
                Menu(m) { seasons.forEach { s -> MenuRow(s.displayTitle, { m.open = false; seasonId = s.id }, selected = s.id == season.id, trailing = s.childCount?.toString()) } }
            } else Words(season.displayTitle, 21.sp, Modifier.padding(start = 9.dp), heading = true)
            if (episodes != null) Words("${episodes.size} episode${if (episodes.size == 1) "" else "s"}", 14.sp, color = Wren.secondary)
            Spacer(Modifier.weight(1f))
            if (seasons.size > 1) {
                SmallRound(Icons.AutoMirrored.Rounded.KeyboardArrowLeft, "Previous season", at > 0, Modifier.rememberFocus("season:prev")) { seasonId = seasons[at - 1].id }
                SmallRound(Icons.AutoMirrored.Rounded.KeyboardArrowRight, "Next season", at < seasons.lastIndex, Modifier.rememberFocus("season:next")) { seasonId = seasons[at + 1].id }
            }
            if (detail.canDownload == true && !episodes.isNullOrEmpty()) {
                val missing = episodes.filter { state.downloads.item(it.id) == null }
                SmallRound(if (missing.isEmpty()) Icons.Rounded.DownloadDone else Icons.Rounded.Download, if (missing.isEmpty()) "Season downloaded" else "Download season", true, Modifier.rememberFocus("season:download")) {
                    if (missing.isEmpty()) return@SmallRound
                    missing.forEach { state.downloads.add(it, show, server = state.server?.name ?: "") }
                    notices.show("Downloading ${missing.size} episode${if (missing.size == 1) "" else "s"}")
                }
            }
        }
        if (episodes == null) Loading(Modifier.height(200.dp))
        else androidx.compose.runtime.key(season.id) { EpisodeStrip(episodes, loaded.value?.upcoming.orEmpty(), detail.nextEpisode?.id, play, menu) }
    }
}

@Composable
private fun SmallRound(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, enabled: Boolean, modifier: Modifier, onClick: () -> Unit) {
    // Still takes the remote at either end, so stepping to the last season doesn't throw it elsewhere.
    Press({ if (enabled) onClick() }, modifier, label = label, ring = false, grow = 1.06f) { focused ->
        Box(Modifier.size(36.dp).background(if (focused) Wren.cream else Wren.cream.copy(alpha = 0.11f), CircleShape), contentAlignment = Alignment.Center) {
            Symbol(icon, 22.dp, (if (focused) Wren.ink else Wren.cream).copy(alpha = if (enabled) 1f else 0.35f))
        }
    }
}

/** A season's episodes in a row, opened at the one that's next. */
@Composable
private fun EpisodeStrip(episodes: List<Item>, upcoming: List<UpcomingEpisode>, next: String?, play: (Item, Boolean) -> Unit, menu: ItemMenuState) {
    val list = rememberLazyListState(initialFirstVisibleItemIndex = episodes.indexOfFirst { it.id == next }.takeIf { it > 0 } ?: 0)
    LazyRow(state = list, contentPadding = PaddingValues(start = PageGutter, end = PageGutter, top = 12.dp, bottom = 14.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
        items(episodes, key = { it.id }) { ep ->
            EpisodeCard(ep, { play(ep, false) }, Modifier.rememberFocus("ep:${ep.id}"), tag = if (ep.id == next) "Next up" else null, onLongClick = { menu.open(ep) })
        }
        itemsIndexed(upcoming, key = { _, e -> "up:${e.seasonNumber}:${e.episodeNumber}" }) { _, e -> UpcomingCard(e, Modifier.rememberFocus("up:${e.seasonNumber}:${e.episodeNumber}")) }
    }
}

// Cast & media

@Composable
private fun CastShelf(cast: List<CastMember>) {
    val api = LocalAppState.current.api
    val nav = LocalNavigator.current
    Shelf("Cast") {
        itemsIndexed(cast) { i, c ->
            var focused by remember { mutableStateOf(false) }
            Column(Modifier.width(112.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                // Opens their page; without a TMDB id it still takes the remote, so the row scrolls.
                ArtCard({ c.id?.let { nav.push(Route.Person(it, c.name)) } }, Modifier.size(96.dp).onFocusChanged { focused = it.hasFocus }.rememberFocus("cast:$i:${c.name}"), shape = CircleShape) {
                    RemoteImage(api?.imageUrl(c.profilePath, "w185"), Modifier.fillMaxSize().clip(CircleShape))
                    if (c.profilePath == null) Words(c.name.split(" ").mapNotNull { it.firstOrNull()?.toString() }.take(2).joinToString(""), 24.sp, Modifier.align(Alignment.Center), heading = true, color = Wren.secondary)
                }
                Words(c.name, 14.5.sp, Modifier.padding(top = 8.dp), weight = FontWeight.Medium, color = if (focused) Wren.emberText else Wren.cream, lines = 1, align = TextAlign.Center)
                c.character?.takeIf { it.isNotEmpty() }?.let { Words(it, 13.sp, color = Wren.secondary, lines = 1, align = TextAlign.Center) }
            }
        }
    }
}

/** The studios that made it, as logos on light tiles; each opens the studio's page. */
@Composable
private fun StudioShelf(studios: List<Studio>) {
    val nav = LocalNavigator.current
    Shelf("Production") {
        items(studios, key = { it.id }) { s ->
            ArtCard({ nav.push(Route.Studio(s.id, s.name)) }, Modifier.size(180.dp, 90.dp).rememberFocus("studio:${s.id}")) { StudioLogo(s, Modifier.fillMaxSize()) }
        }
    }
}

/** A studio's logo on a light tile, or its name where there's no logo. */
@Composable
fun StudioLogo(s: Studio, modifier: Modifier = Modifier) {
    val api = LocalAppState.current.api
    Box(modifier.background(Color(0xFFF2F2F2)).padding(horizontal = 24.dp, vertical = 18.dp), contentAlignment = Alignment.Center) {
        if (s.logoPath != null) AsyncImage(api?.imageUrl(s.logoPath, "w300"), s.name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
        else Words(s.name, 16.sp, weight = FontWeight.SemiBold, color = Color(0xFF1C1C1E), align = TextAlign.Center, lines = 2)
    }
}

@Composable
private fun FileSection(files: List<MediaFileView>) {
    val state = LocalAppState.current
    // Nothing to press, but the remote has to be able to get here to read it.
    Column(Modifier.padding(horizontal = PageGutter).fillMaxWidth().focusable()) {
        Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(9.dp)) {
            SectionTitle("Media")
            files.first().info?.chapters?.size?.takeIf { it > 0 }?.let { Words("$it chapters", 14.sp, color = Wren.secondary) }
        }
        files.forEach { f ->
            Column(Modifier.padding(top = 10.dp)) {
                Words(f.fileName.ifEmpty { f.label ?: "Stream" }, 14.5.sp, weight = FontWeight.Medium, lines = 1)
                val parts = listOfNotNull(
                    f.info?.video?.firstOrNull()?.let { v -> "${v.codec.uppercase()} ${v.width ?: 0}×${v.height ?: 0}${v.hdr?.let { " $it" } ?: ""}" },
                    (f.info?.audio?.firstOrNull { it.default } ?: f.info?.audio?.firstOrNull())?.codecLabel,
                    f.size.takeIf { it > 0 }?.let(::formatBytes),
                    if (f.streamId != null && state.isAdmin) f.release?.let { "Stream · $it" } ?: "Stream" else null,
                )
                if (parts.isNotEmpty()) Words(parts.joinToString("   "), 13.sp, Modifier.padding(top = 2.dp), color = Wren.secondary, lines = 1)
            }
        }
    }
}
