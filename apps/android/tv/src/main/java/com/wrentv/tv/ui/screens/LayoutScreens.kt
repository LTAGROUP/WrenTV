package com.wrentv.tv.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Movie
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.HubCard
import com.wrentv.tv.data.HubPage
import com.wrentv.tv.data.LayoutPage
import com.wrentv.tv.data.LayoutRow
import com.wrentv.tv.data.WrenTVException
import com.wrentv.tv.ui.ArtCard
import com.wrentv.tv.ui.CinematicBrowse
import com.wrentv.tv.ui.CinematicLandscape
import com.wrentv.tv.ui.CinematicPoster
import com.wrentv.tv.ui.CinematicScope
import com.wrentv.tv.ui.EmptyState
import com.wrentv.tv.ui.LandscapeCard
import com.wrentv.tv.ui.MoreCard
import com.wrentv.tv.ui.ServiceFace
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.platform.LocalContext
import com.wrentv.tv.ui.Loading
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.PageCache
import com.wrentv.tv.ui.PosterCard
import com.wrentv.tv.ui.RemoteImage
import com.wrentv.tv.ui.Route
import com.wrentv.tv.ui.Shelf
import com.wrentv.tv.ui.Spinner
import com.wrentv.tv.ui.TitleCard
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.ambient
import com.wrentv.tv.ui.playTarget
import com.wrentv.tv.ui.rememberFocus
import com.wrentv.tv.ui.rememberLoaded
import kotlinx.coroutines.flow.first

/** How many of a page's rows load at a time. */
private const val PageRows = 6

/** Everything behind a page's rows, which the first tile of its Browse row opens. */
class Browse(val label: String, val route: Route)

/**
 * A page made of the server's layout rows: Home, Movies, TV Shows or a
 * library. Servers from before layouts answer 404, and get [fallback].
 */
@Composable
fun LayoutPageScreen(scope: String, label: String? = null, browse: Browse? = null, fallback: @Composable () -> Unit) {
    val state = LocalAppState.current
    var unsupported by remember(scope) { mutableStateOf(false) }
    if (unsupported) {
        fallback()
        return
    }
    val key = "layout:$scope"
    val page = rememberLoaded<LayoutPage>(key, state.refreshTick) {
        try {
            // Rows come a few at a time as the page scrolls; a reload keeps as many as were showing.
            val showing = (PageCache.values[key] as? LayoutPage)?.rows?.size ?: 0
            state.api?.layout(scope, 0, maxOf(PageRows, showing))
        } catch (e: WrenTVException) {
            if (e.status == 404) unsupported = true
            throw e
        }
    }
    val menu = rememberItemMenu()
    val list = rememberLazyListState()
    val p = page.value
    // Near the last row loaded, the next few.
    LaunchedEffect(key, p?.nextOffset) {
        val next = p?.nextOffset ?: return@LaunchedEffect
        snapshotFlow { list.layoutInfo.let { it.totalItemsCount > 0 && (it.visibleItemsInfo.lastOrNull()?.index ?: 0) >= it.totalItemsCount - 3 } }
            .first { it }
        val more = runCatching { state.api?.layout(scope, next, PageRows) }.getOrNull() ?: return@LaunchedEffect
        val cur = page.value ?: return@LaunchedEffect
        val have = cur.rows.map { it.id }.toHashSet()
        val merged = cur.copy(rows = cur.rows + more.rows.filter { it.id !in have }, nextOffset = more.nextOffset)
        page.value = merged
        PageCache.values[key] = merged
    }
    val home = scope == "home"
    if (home) PlayNextRow(p?.rows?.firstOrNull { it.id == "continue" }?.items ?: if (p != null) emptyList() else null)
    val slides = remember(p?.rows?.firstOrNull()?.id, p?.rows?.map { it.id to (it.titles?.firstOrNull()?.id ?: it.items?.firstOrNull()?.id) }) { if (home && p != null) heroSlides(p) else emptyList() }
    // Until a title takes focus, the hero shows the first.
    val first = p?.rows?.filter { it.id != "continue" }?.firstNotNullOfOrNull { r ->
        r.titles?.firstOrNull { it.backdropPath != null }?.heroEntry() ?: r.items?.firstOrNull { it.backdropPath != null }?.heroEntry()
    } ?: p?.rows?.firstOrNull()?.items?.firstOrNull()?.heroEntry()
    CinematicBrowse(list, fallback = if (home) slides.firstOrNull() ?: first else first, label = if (home) null else label,
        top = if (slides.isNotEmpty()) ({ HomeHero(slides) }) else null) {
        when {
            p != null -> {
                // A page's genres sit beside the tile that opens everything.
                val genres = if (browse == null) null else p.rows.firstOrNull { it.id.startsWith("category:genres:") }
                val shown = p.rows.filter { it.id != genres?.id }
                val start = if (shown.firstOrNull()?.id == "continue") 1 else 0
                layoutRows(scope, shown.take(start), menu)
                if (browse != null) row("browse") { BrowseRow(scope, browse, genres?.hubs.orEmpty(), posters(p)) }
                layoutRows(scope, shown.drop(start), menu)
                if (p.nextOffset != null) extra("more") {
                    Box(Modifier.fillMaxWidth().padding(vertical = 32.dp), contentAlignment = Alignment.Center) { Spinner() }
                }
                if (p.rows.isEmpty()) extra("empty") {
                    EmptyState("Nothing here yet",
                        if (state.isAdmin) "Add a library in the server's web console." else "Ask the server owner to share a library.",
                        icon = Icons.Rounded.Movie)
                }
            }
            page.error != null -> extra("error") { EmptyState("Couldn't load", page.error, icon = Icons.Rounded.WifiOff) }
            else -> extra("loading") { Loading() }
        }
    }
}

/** Movies or TV Shows when the server streams: its layout rows. */
@Composable
fun KindScreen(type: String) = LayoutPageScreen(if (type == "show") "shows" else "movies", if (type == "show") "TV Shows" else "Movies",
    Browse(if (type == "show") "All TV Shows" else "All Movies", Route.Catalog(type))) { CatalogScreen(type) }

/** Home opens on what's being watched, then what's trending. */
private fun heroSlides(p: LayoutPage): List<HeroEntry> {
    val out = mutableListOf<HeroEntry>()
    p.rows.firstOrNull { it.id == "continue" }?.items?.firstOrNull { it.backdropPath != null }?.let { out += it.heroEntry() }
    val titled = p.rows.firstOrNull { it.id == "trending" } ?: p.rows.firstOrNull { (it.titles?.size ?: 0) > 2 }
    val picks = titled?.titles.orEmpty().filter { it.backdropPath != null }.map { it.heroEntry() }.ifEmpty {
        p.rows.filter { it.id != "continue" }.flatMap { it.items.orEmpty() }.filter { it.backdropPath != null }.map { it.heroEntry() }
    }
    for (e in picks) if (out.size < 6 && out.none { it.title == e.title }) out += e
    return out
}

/** A few posters from the page, for the tile that opens everything. */
private fun posters(p: LayoutPage): List<String> = p.rows.filter { it.id != "continue" }
    .flatMap { r -> r.titles.orEmpty().mapNotNull { it.posterPath } + r.items.orEmpty().mapNotNull { it.posterPath } }.distinct().take(5)

/** Everything, then each genre. */
@Composable
private fun BrowseRow(page: String, browse: Browse, genres: List<HubCard>, posters: List<String>) {
    val nav = LocalNavigator.current
    val api = LocalAppState.current.api
    Shelf("Browse") {
        item("all") {
            ArtCard({ nav.push(browse.route) }, Modifier.rememberFocus("$page:browse:all").width(260.dp).height(HubHeight), shape = RoundedCornerShape(12.dp)) {
                Box(Modifier.fillMaxSize().background(Wren.surfaceHigh))
                Row(Modifier.align(Alignment.Center).requiredSize(330.dp, 200.dp).rotate(-8f), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    posters.forEachIndexed { i, path -> RemoteImage(api?.imageUrl(path), Modifier.padding(top = if (i % 2 == 1) 22.dp else 0.dp).size(58.dp, 178.dp).clip(RoundedCornerShape(6.dp))) }
                }
                Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Wren.background.copy(alpha = 0.25f), Wren.background.copy(alpha = 0.9f)))))
                Row(Modifier.align(Alignment.BottomStart).fillMaxWidth().padding(start = 14.dp, end = 12.dp, bottom = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                    Words(browse.label, 17.sp, Modifier.weight(1f), heading = true, lines = 1)
                    Symbol(Icons.AutoMirrored.Rounded.KeyboardArrowRight, 22.dp)
                }
            }
        }
        items(genres, key = { it.id }) { hub -> HubTile(hub, modifier = Modifier.rememberFocus("$page:genre:${hub.id}")) { nav.push(Route.Hub(hub.id, hub.name)) } }
    }
}

/** Mirrors Continue Watching onto the TV's own Play Next row. */
@Composable
fun PlayNextRow(items: List<com.wrentv.tv.data.Item>?) {
    val state = LocalAppState.current
    val context = LocalContext.current
    LaunchedEffect(items) {
        val api = state.api ?: return@LaunchedEffect
        if (items != null) com.wrentv.tv.data.WatchNext.sync(context, api, items)
    }
}

private val HubHeight = 112.dp

/** A hub: a genre, a streaming service or an admin's own, as shelves. */
@Composable
fun HubScreen(id: String, name: String) {
    val state = LocalAppState.current
    val page = rememberLoaded<HubPage>("hub:$id", state.refreshTick) { state.api?.hub(id) }
    val menu = rememberItemMenu()
    val list = rememberLazyListState()
    val p = page.value
    val seed = p?.hub ?: HubCard(id = id, name = name)
    CinematicBrowse(list, fallback = seed.heroEntry(), label = hubLabel(seed.kind), owner = seed.name) {
        when {
            p != null -> {
                layoutRows("hub:$id", p.rows, menu)
                if (p.rows.isEmpty()) extra("empty") { EmptyState("Nothing here yet", "None of this hub's shelves found any titles.") }
            }
            page.error != null -> extra("error") { EmptyState("Couldn't load", page.error, icon = Icons.Rounded.WifiOff) }
            else -> extra("loading") { Loading() }
        }
    }
}

private fun hubLabel(kind: String) = when (kind) {
    "genre" -> "Genre"
    "service" -> "Streaming service"
    "channel" -> "TV channel"
    else -> "Hub"
}

fun HubCard.heroEntry() = HeroEntry(
    id = "hub:$id", title = name, backdrop = backdropPath, logo = null,
    meta = listOf(hubLabel(kind)), overview = tagline, item = null,
)

/** The server's rows, each drawn the way its kind asks. */
fun CinematicScope.layoutRows(page: String, rows: List<LayoutRow>, menu: ItemMenuState) {
    rows.forEach { row ->
        val key = "$page:${row.id}"
        row(row.id) {
            val nav = LocalNavigator.current
            Shelf(row.title, subtitle = row.subtitle) {
                when (row.kind) {
                    "landscape" -> items(row.items.orEmpty(), key = { it.id }) { item ->
                        LandscapeCard(item, { nav.play(item.playTarget()) }, Modifier.rememberFocus("$key:${item.id}"), width = CinematicLandscape,
                            onLongClick = { menu.open(item, continuing = row.id == "continue") })
                    }
                    "hubs" -> items(row.hubs.orEmpty(), key = { it.id }) { hub ->
                        HubTile(hub, logos = row.style == "logos", modifier = Modifier.rememberFocus("$key:${hub.id}")) {
                            nav.push(Route.Hub(hub.id, hub.name))
                        }
                    }
                    "titles" -> itemsIndexed(row.titles.orEmpty(), key = { _, t -> t.id }) { i, t ->
                        TitleCard(t, Modifier.rememberFocus("$key:${t.id}"), rank = if (row.ranked && i < 10) i + 1 else null, width = CinematicPoster, onLongClick = { menu.open(t) })
                    }
                    else -> {
                        items(row.items.orEmpty(), key = { it.id }) { item ->
                            PosterCard(item, { nav.push(Route.Detail(item.id, item)) }, Modifier.rememberFocus("$key:${item.id}"), width = CinematicPoster,
                                onLongClick = { menu.open(item, onWatchlist = row.id == "watchlist") })
                        }
                        items(row.missing.orEmpty(), key = { "m:${it.id}" }) { t -> TitleCard(t, Modifier.rememberFocus("$key:m:${t.id}"), width = CinematicPoster, onLongClick = { menu.open(t) }) }
                    }
                }
                // A collection's or hub's row leads to the rest of it: all of
                // it when the row is cut short, otherwise the collection's page.
                val c = row.collection
                val hub = row.hubId
                if (c != null) item("more") {
                    MoreCard(if (row.more) "View all" else "Open collection", { nav.push(Route.Collection(c)) }, Modifier.rememberFocus("$key:more"), CinematicPoster)
                }
                else if (hub != null) item("more") { MoreCard("Open ${row.title}", { nav.push(Route.Hub(hub, row.title)) }, Modifier.rememberFocus("$key:more"), CinematicPoster) }
            }
        }
    }
}

/** A hub's tile: its artwork with the name over it, or a service in its own colour. */
@Composable
fun HubTile(hub: HubCard, logos: Boolean = false, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val api = LocalAppState.current.api
    ArtCard(onClick, modifier.width(200.dp).height(HubHeight).ambient(hub.backdropPath) { hub.heroEntry() }, shape = RoundedCornerShape(12.dp)) {
        if (logos && hub.logoPath != null) ServiceFace(hub.name, hub.color, api?.imageUrl(hub.logoPath, "w500"), HubHeight, Modifier.fillMaxSize())
        else {
            RemoteImage(api?.imageUrl(hub.backdropPath, "w500"), Modifier.fillMaxSize())
            Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Wren.background.copy(alpha = 0.1f), Wren.background.copy(alpha = 0.82f)))))
            Words(hub.name, 17.sp, Modifier.align(Alignment.BottomStart).padding(horizontal = 14.dp, vertical = 10.dp), heading = true, lines = 2)
        }
    }
}
