package com.wrentv.phone.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowForward
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.Tv
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.DragHandle
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.KeyboardArrowUp
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.Replay
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.VerticalAlignTop
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.zIndex
import com.wrentv.tv.data.HubCard
import com.wrentv.tv.data.HubPage
import com.wrentv.tv.data.LayoutConfig
import com.wrentv.tv.data.LayoutEntry
import com.wrentv.tv.data.LayoutPage
import com.wrentv.tv.data.LayoutRow
import com.wrentv.tv.data.WrenTVException
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.EmberSwitch
import com.wrentv.tv.ui.LinkWords
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.ServiceFace
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

/*
 * Home, Movies, TV Shows, libraries and hubs are built from the server's
 * layout rows, the same rows every Wren TV shows, under a hero of the
 * page's first titles.
 */

/** How many of a page's rows load at a time. */
private const val PageRows = 6

/** A page made of the server's layout rows. Servers from before layouts answer 404 and get [fallback]. */
@Composable
fun LayoutPageScreen(scope: String, title: String, root: Boolean, browseAll: Route? = null, fallback: @Composable () -> Unit) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    // Starts from the rows it had, so coming back lands where it was scrolled to.
    var page by remember(scope) { mutableStateOf(nav.pages[scope]) }
    LaunchedEffect(page) {
        val p = page ?: return@LaunchedEffect
        nav.pages[scope] = p
        // The wall behind the sign-in page is made of what's been seen here.
        val seen = p.rows.flatMap { r -> r.titles.orEmpty().mapNotNull { it.posterPath } + r.items.orEmpty().mapNotNull { it.posterPath } }.distinct().take(24).mapNotNull { state.api?.imageUrl(it) }
        if (seen.size >= 8) state.store.setString("posterWall", seen.joinToString("\n"))
    }
    var error by remember(scope) { mutableStateOf<String?>(null) }
    var unsupported by remember(scope) { mutableStateOf(false) }
    val list = rememberLazyListState()
    LaunchedEffect(scope, state.refreshTick, state.api) {
        try {
            // Rows come a few at a time as the page scrolls; a reload keeps as many as were showing.
            page = state.api?.layout(scope, 0, maxOf(PageRows, page?.rows?.size ?: 0))
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: WrenTVException) {
            if (e.status == 404) unsupported = true else if (page == null) error = e.message
        } catch (e: Exception) {
            if (page == null) error = e.message
        }
    }
    // Near the last row loaded, the next few.
    LaunchedEffect(scope, page?.nextOffset) {
        val next = page?.nextOffset ?: return@LaunchedEffect
        snapshotFlow { list.layoutInfo.let { it.totalItemsCount > 0 && (it.visibleItemsInfo.lastOrNull()?.index ?: 0) >= it.totalItemsCount - 3 } }.first { it }
        val more = runCatching { state.api?.layout(scope, next, PageRows) }.getOrNull() ?: return@LaunchedEffect
        val cur = page ?: return@LaunchedEffect
        val have = cur.rows.map { it.id }.toHashSet()
        page = cur.copy(rows = cur.rows + more.rows.filter { it.id !in have }, nextOffset = more.nextOffset)
    }
    if (unsupported) return fallback()
    ArtworkPage(list)
    LaunchedEffect(nav.reselected) { if (root && nav.reselected > 0) list.animateScrollToItem(0) }
    val p = page
    Box(Modifier.fillMaxSize()) {
        PullDown({ state.refreshTick++ }) {
            LazyColumn(Modifier.fillMaxSize(), list, contentPadding = PaddingValues(bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(28.dp)) {
                if (p == null) {
                    item { if (error != null) EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, Modifier.fillMaxWidth().padding(top = 200.dp)) else Loading(Modifier.fillMaxWidth().padding(top = 300.dp)) }
                    return@LazyColumn
                }
                item("hero") {
                    val slides = remember(p) { heroSlides(scope, p) }
                    if (slides.isEmpty()) Spacer(Modifier.height(if (LocalTopMenu.current) 90.dp else 100.dp)) else RotatingHero(slides, titled(p)?.title ?: title)
                }
                val genres = if (browseAll == null) null else p.rows.firstOrNull { it.id.startsWith("category:genres:") }
                val shown = p.rows.filter { it.id != genres?.id }
                val start = if (shown.firstOrNull()?.id == "continue") 1 else 0
                layoutRows(shown.take(start))
                if (browseAll != null) item("browse") { BrowseRow("All $title", browseAll, genres?.hubs.orEmpty(), posters(p)) }
                layoutRows(shown.drop(start))
                if (p.nextOffset != null) item("more") { Loading(Modifier.fillMaxWidth().padding(vertical = 20.dp)) }
                else if (p.rows.isNotEmpty()) item("edit") {
                    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) { Capsule("Edit $title", { nav.push(Route.LayoutEditor(scope, title)) }, icon = Icons.Rounded.Tune, height = 38.dp) }
                }
                if (p.rows.isEmpty()) item("empty") { EmptyState(Icons.Outlined.Movie, "Nothing here yet", if (state.isAdmin) "Add a library in the server’s web console." else "Ask the server owner to share a library.") }
            }
        }
        if (root) HomeSearchBar() else FloatingBack()
    }
}

/** Home opens on what's being watched, then what's trending. */
private fun heroSlides(scope: String, p: LayoutPage): List<HeroEntry> {
    val out = mutableListOf<HeroEntry>()
    if (scope == "home") p.rows.firstOrNull { it.id == "continue" }?.items?.firstOrNull { it.backdropPath != null }?.let { out += it.heroEntry() }
    var picks = titled(p)?.titles.orEmpty().filter { it.backdropPath != null }.map { it.heroEntry() }
    if (picks.isEmpty()) picks = p.rows.filter { it.kind == "items" || it.kind == "collection" }.flatMap { it.items.orEmpty() }.filter { it.backdropPath != null && it.kind != "episode" }.map { it.heroEntry() }
    for (e in picks) if (out.size < 6 && out.none { it.title == e.title }) out += e
    return out
}

private fun titled(p: LayoutPage): LayoutRow? = p.rows.firstOrNull { it.id == "trending" } ?: p.rows.firstOrNull { it.kind == "titles" && (it.titles?.size ?: 0) > 2 }

/** A few posters from the page, for the tile that opens everything. */
private fun posters(p: LayoutPage): List<String> =
    p.rows.filter { it.id != "continue" }.flatMap { r -> r.titles.orEmpty().mapNotNull { it.posterPath } + r.items.orEmpty().mapNotNull { it.posterPath } }.distinct().take(5)

/** Everything, then each genre. */
@Composable
private fun BrowseRow(title: String, browse: Route, genres: List<HubCard>, posters: List<String>) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val m = metrics()
    Shelf("Browse") {
        item("all") {
            HubTileBox(title, { nav.push(browse) }) {
                Row(Modifier.requiredSize(m.hubWidth * 1.15f, m.hubHeight * 1.5f).rotate(-8f), horizontalArrangement = Arrangement.spacedBy(5.dp), verticalAlignment = Alignment.CenterVertically) {
                    posters.forEachIndexed { i, p -> RemoteImage(state.api?.imageUrl(p, "w185"), Modifier.weight(1f).aspectRatio(2f / 3f).offset(y = if (i % 2 == 1) 14.dp else 0.dp).clip(RoundedCornerShape(5.dp))) }
                }
                Box(Modifier.fillMaxSize().background(Wren.background.copy(alpha = 0.62f)))
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Words(title, 15.5.sp, heading = true, lines = 1)
                    Symbol(Icons.Rounded.ChevronRight, 19.dp)
                }
            }
        }
        items(genres.distinctBy { it.id }, { it.id }) { HubTile(it, false) }
    }
}

/** The server's rows, each drawn the way its kind asks. */
fun LazyListScope.layoutRows(rows: List<LayoutRow>) = rows.forEach { row ->
    item("row:" + row.id) {
        val m = metrics()
        val nav = LocalNavigator.current
        val c = row.collection
        Shelf(row.title, row.subtitle, onOpen = c?.let { { nav.push(Route.Collection(it.id, it.name)) } }) {
            when (row.kind) {
                "landscape" -> items(row.items.orEmpty().distinctBy { it.id }, { it.id }) { LandscapeCard(it, m.landscape, continuing = row.id == "continue") }
                "hubs" -> items(row.hubs.orEmpty().distinctBy { it.id }, { it.id }) { HubTile(it, row.style == "logos") }
                "titles" -> itemsIndexed(row.titles.orEmpty().distinctBy { it.id }, { _, t -> t.id }) { i, t -> TitleCard(t, width = m.poster, rank = if (row.ranked && i < 10) i + 1 else null) }
                else -> {
                    items(row.items.orEmpty().distinctBy { it.id }, { it.id }) { PosterCard(it, width = m.poster, onWatchlist = row.id == "watchlist") }
                    items(row.missing.orEmpty().distinctBy { it.id }, { "m" + it.id }) { TitleCard(it, width = m.poster) }
                }
            }
            // A collection's or hub's row leads to the rest of it.
            if (c != null) { if (row.more) item("more") { MoreCard("View all", Route.Collection(c.id, c.name)) } }
            else row.hubId?.let { h -> item("more") { MoreCard("Open ${row.title}", Route.Hub(h, row.title)) } }
        }
    }
}

/** The card at the end of a row that opens the whole of it. */
@Composable
private fun MoreCard(label: String, route: Route) {
    val nav = LocalNavigator.current
    Press({ nav.push(route) }, shape = RoundedCornerShape(10.dp), ring = false) {
        Column(Modifier.width(metrics().poster).aspectRatio(2f / 3f).background(Color.White.copy(alpha = 0.08f)).padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp, Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally) {
            Symbol(Icons.AutoMirrored.Rounded.ArrowForward, 26.dp)
            Words(label, 15.sp, weight = FontWeight.Medium, lines = 2, align = TextAlign.Center)
        }
    }
}

@Composable
private fun HubTileBox(name: String, onClick: () -> Unit, content: @Composable () -> Unit) {
    val m = metrics()
    val shape = RoundedCornerShape(12.dp)
    Press(onClick, shape = shape, label = name, ring = false) {
        Box(Modifier.size(m.hubWidth, m.hubHeight).clip(shape).background(Wren.surfaceHigh), contentAlignment = Alignment.Center) {
            content()
            Box(Modifier.fillMaxSize().border(1.dp, Color.White.copy(alpha = 0.1f), shape))
        }
    }
}

/** A hub's tile: its artwork with the name over it, or a service's own artwork. */
@Composable
fun HubTile(hub: HubCard, logos: Boolean) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    HubTileBox(hub.name, { nav.push(Route.Hub(hub.id, hub.name)) }) {
        if (logos && hub.logoPath != null) ServiceFace(hub.name, hub.color, state.api?.imageUrl(hub.logoPath, "w500"), metrics().hubHeight)
        else {
            RemoteImage(state.api?.imageUrl(hub.backdropPath, "w500"), Modifier.fillMaxSize())
            Box(Modifier.fillMaxSize().background(Wren.background.copy(alpha = 0.5f)))
            Words(hub.name, 15.5.sp, Modifier.padding(horizontal = 8.dp), heading = true, lines = 2, align = TextAlign.Center)
        }
    }
}

private val HubCard.kindLabel: String get() = when (kind) {
    "genre" -> "Genre"
    "service" -> "Streaming service"
    "channel" -> "TV channel"
    else -> "Hub"
}

/** A hub: a genre, a streaming service or an admin's own, as shelves. */
@Composable
fun HubScreen(id: String, name: String) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val m = metrics()
    var page by remember(id) { mutableStateOf(nav.kept["hub:$id"] as? HubPage) }
    var error by remember(id) { mutableStateOf<String?>(null) }
    LaunchedEffect(id, state.refreshTick, state.api) {
        try { page = state.api?.hub(id)?.also { nav.kept["hub:$id"] = it }; error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { if (page == null) error = e.message }
    }
    val p = page
    val list = rememberLazyListState()
    ArtworkPage(list)
    Box(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.fillMaxSize(), list, contentPadding = PaddingValues(bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(28.dp)) {
            item("hero") {
                HeroBox(p?.hub?.backdropPath, small = true) {
                    p?.hub?.let { Eyebrow(it.kindLabel) }
                    Words(name, m.heroTitle.sp, heading = true, align = heroAlign())
                    p?.hub?.tagline?.takeIf { it.isNotEmpty() }?.let { Words(it, 15.sp, Modifier.padding(top = 8.dp), color = Wren.cream.copy(alpha = 0.86f), lines = 3, align = heroAlign()) }
                }
            }
            val pad = Modifier.fillMaxWidth().padding(top = 40.dp)
            when {
                p != null -> { layoutRows(p.rows); if (p.rows.isEmpty()) item { EmptyState(Icons.Outlined.Movie, "Nothing here yet", "None of this hub’s shelves found any titles.", pad) } }
                error != null -> item { EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, pad) }
                else -> item { Loading(pad) }
            }
        }
        FloatingBack()
    }
}

// Layout editor

/** The pages whose rows can be chosen. */
@Composable
fun LayoutsScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    fun edit(scope: String, title: String) = nav.push(Route.LayoutEditor(scope, title))
    Page("Page layouts") {
        SettingsList {
            item {
                RowCard(note = "Choose which rows each page shows, and in what order.") {
                    LinkRow("Home", Icons.Outlined.Home) { edit("home", "Home") }
                    if (state.canStream) {
                        LinkRow("Movies", Icons.Outlined.Movie, line = true) { edit("movies", "Movies") }
                        LinkRow("TV Shows", Icons.Outlined.Tv, line = true) { edit("shows", "TV Shows") }
                    }
                }
            }
            if (!state.canStream && state.libraries.isNotEmpty()) item {
                RowCard(title = "Libraries") { state.libraries.forEachIndexed { i, lib -> LinkRow(lib.name, Icons.Outlined.Folder, line = i > 0) { edit("library:${lib.id}", lib.name) } } }
            }
        }
    }
}

/** One page's rows: hold the handle and drag to reorder, switch off or remove, add more. The viewer's own layout only. */
@Composable
fun LayoutEditorScreen(scope: String, title: String) {
    val state = LocalAppState.current
    val co = rememberCoroutineScope()
    val haptic = LocalHapticFeedback.current
    var config by remember { mutableStateOf<LayoutConfig?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var reload by remember { mutableIntStateOf(0) }
    val list = rememberLazyListState()
    // The row being dragged, and how far it is from where it now belongs.
    var dragging by remember { mutableStateOf<String?>(null) }
    var by by remember { mutableFloatStateOf(0f) }
    LaunchedEffect(scope, reload) {
        try { config = state.api?.layoutConfig(scope, false); error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message }
    }
    fun save(entries: List<LayoutEntry>) {
        config = config?.copy(entries = entries, custom = true)
        state.scope.launch {
            try {
                state.api?.setLayout(scope, false, entries)
                state.refreshTick++
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.message
                reload++
            }
        }
    }
    fun move(i: Int, to: Int) = config?.let { save(it.entries.toMutableList().apply { add(to, removeAt(i)) }) }
    Page("Edit $title") {
        val c = config
        LazyColumn(Modifier.fillMaxSize(), list, contentPadding = PaddingValues(start = metrics().gutter, end = metrics().gutter, top = 6.dp, bottom = 32.dp)) {
            error?.let { e -> item { Words(e, 14.sp, Modifier.padding(4.dp, 0.dp, 4.dp, 10.dp), color = Wren.bad) } }
            if (c == null) { if (error == null) item { Loading(Modifier.fillMaxWidth().padding(top = 120.dp)) }; return@LazyColumn }
            itemsIndexed(c.entries, { _, e -> e.key }) { i, e ->
                val held = dragging == e.key
                val shape = RoundedCornerShape(topStart = if (i == 0) 16.dp else 0.dp, topEnd = if (i == 0) 16.dp else 0.dp, bottomStart = if (i == c.entries.lastIndex) 16.dp else 0.dp, bottomEnd = if (i == c.entries.lastIndex) 16.dp else 0.dp)
                Column(
                    (if (held) Modifier else Modifier.animateItem()).zIndex(if (held) 1f else 0f).graphicsLayer { translationY = if (held) by else 0f }.fillMaxWidth()
                        .clip(if (held) RoundedCornerShape(14.dp) else shape).background(if (held) Wren.raisedHigh else Wren.surface),
                ) {
                    if (i > 0 && !held) RowLine(52.dp)
                    Row(Modifier.fillMaxWidth().clickable { save(c.entries.toMutableList().apply { set(i, e.copy(hidden = !e.hidden)) }) }.padding(start = 4.dp, end = 4.dp, top = 6.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Box(Modifier.size(46.dp).semantics { contentDescription = "Move ${e.title}" }.pointerInput(e.key) {
                            detectDragGesturesAfterLongPress(
                                onDragStart = { dragging = e.key; by = 0f; haptic.performHapticFeedback(HapticFeedbackType.LongPress) },
                                onDragEnd = { dragging = null; by = 0f; config?.let { save(it.entries) } },
                                onDragCancel = { dragging = null; by = 0f; reload++ },
                            ) { change, drag ->
                                change.consume()
                                by += drag.y
                                val now = config?.entries ?: return@detectDragGesturesAfterLongPress
                                val from = now.indexOfFirst { it.key == e.key }
                                val seen = list.layoutInfo.visibleItemsInfo
                                val me = seen.firstOrNull { it.key == e.key } ?: return@detectDragGesturesAfterLongPress
                                val other = seen.firstOrNull { it.key == now.getOrNull(if (by > 0) from + 1 else from - 1)?.key } ?: return@detectDragGesturesAfterLongPress
                                if (kotlin.math.abs(by) < other.size / 2f + 4) return@detectDragGesturesAfterLongPress
                                // The list would otherwise follow the row at its top to its new place.
                                if (me.index == list.firstVisibleItemIndex || other.index == list.firstVisibleItemIndex) list.requestScrollToItem(list.firstVisibleItemIndex, list.firstVisibleItemScrollOffset)
                                config = config?.copy(entries = now.toMutableList().apply { add(if (by > 0) from + 1 else from - 1, removeAt(from)) })
                                by += (if (by > 0) -1 else 1) * other.size.toFloat()
                            }
                        }, contentAlignment = Alignment.Center) { Symbol(Icons.Rounded.DragHandle, 24.dp, Wren.tertiary) }
                        Column(Modifier.weight(1f).alpha(if (e.hidden) 0.5f else 1f)) {
                            Words(e.title.ifEmpty { e.ref }, 16.sp, weight = FontWeight.Medium, lines = 1)
                            e.detail?.takeIf { it.isNotEmpty() }?.let { Words(it, 13.sp, color = Wren.secondary, lines = 1) }
                        }
                        EmberSwitch(!e.hidden, Modifier.padding(start = 10.dp))
                        MenuButton(230.dp, menu = {
                            if (i > 0) MenuRow("Move to top", { move(i, 0) }, icon = Icons.Rounded.VerticalAlignTop)
                            if (i > 0) MenuRow("Move up", { move(i, i - 1) }, icon = Icons.Rounded.KeyboardArrowUp)
                            if (i < c.entries.lastIndex) MenuRow("Move down", { move(i, i + 1) }, icon = Icons.Rounded.KeyboardArrowDown)
                            MenuRow("Remove", { save(c.entries.toMutableList().apply { removeAt(i) }) }, icon = Icons.Rounded.DeleteOutline, danger = true)
                        }) { open -> RoundButton(Icons.Rounded.MoreVert, "More for ${e.title}", open, filled = false) }
                    }
                }
            }
            item("foot") {
                Words(if (c.custom) "Only you see these changes." else if (c.hasDefault) "Showing the server’s default. Changing anything makes it your own." else "Showing Wren TV’s built-in layout.",
                    13.sp, Modifier.padding(start = 6.dp, end = 6.dp, top = 10.dp, bottom = 18.dp), color = Wren.secondary)
                val have = c.entries.map { it.key }.toSet()
                val options = c.options.filter { it.key !in have }
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (options.isNotEmpty()) MenuButton(320.dp, menu = { options.forEach { o -> MenuRow(o.title.ifEmpty { o.ref }, { save(c.entries + o) }, detail = o.detail) } }) { open -> Capsule("Add a row", open, icon = Icons.Rounded.Add) }
                    if (c.custom) LinkWords(if (c.hasDefault) "Use the default layout" else "Back to the built-in layout", {
                        co.launch { try { state.api?.resetLayout(scope, false); state.refreshTick++; reload++ } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message } }
                    })
                }
            }
        }
    }
}
