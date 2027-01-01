package com.wrentv.tv.ui.screens

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.material.icons.rounded.Shuffle
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.graphicsLayer
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.CardTag
import com.wrentv.tv.ui.HeaderArt
import com.wrentv.tv.ui.PickChip
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.RoundButton
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenEasing
import com.wrentv.tv.ui.CinematicPoster
import com.wrentv.tv.ui.CinematicLandscape
import com.wrentv.tv.ui.CinematicBrowse
import com.wrentv.tv.data.DiscoverHome
import androidx.compose.material.icons.rounded.History
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Sort
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.Casino
import androidx.compose.material.icons.rounded.FilterList
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.ViewCarousel
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Surface
import androidx.tv.material3.Text
import com.wrentv.tv.data.CatalogPage
import com.wrentv.tv.data.CollectionPager
import com.wrentv.tv.data.key
import com.wrentv.tv.data.CollectionShelf
import com.wrentv.tv.data.GenreCount
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WrenCollection
import com.wrentv.tv.ui.ArtCard
import com.wrentv.tv.ui.CardCaption
import com.wrentv.tv.ui.Chip
import com.wrentv.tv.data.WatchlistChoices
import com.wrentv.tv.data.ofWatchlist
import com.wrentv.tv.ui.EmptyState
import com.wrentv.tv.ui.LocalNotices
import com.wrentv.tv.ui.MoreCard
import com.wrentv.tv.ui.LandscapeCard
import com.wrentv.tv.ui.Loading
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.Shelf
import com.wrentv.tv.ui.PageGutter
import com.wrentv.tv.ui.PosterCard
import com.wrentv.tv.ui.RemoteImage
import com.wrentv.tv.ui.ReportScroll
import com.wrentv.tv.ui.Route
import com.wrentv.tv.ui.SectionTitle
import com.wrentv.tv.ui.Spinner
import com.wrentv.tv.ui.TitleCard
import com.wrentv.tv.ui.TopBarSpace
import com.wrentv.tv.ui.TvTextField
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.rememberFocus
import com.wrentv.tv.ui.rememberLoaded
import kotlinx.coroutines.android.awaitFrame
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Posters across a grid, and how wide each is: six at the usual size, fewer when they're bigger. */
private val Columns: Int
    @Composable @ReadOnlyComposable get() = when (LocalAppState.current.posterSize) {
        "small" -> 7
        "large" -> 5
        else -> 6
    }
private val GridGap = 16.dp
/** What fills the page's width with [Columns] of them. */
private val CardWidth: Dp @Composable @ReadOnlyComposable get() = (960.dp - PageGutter * 2 - GridGap * (Columns - 1)) / Columns

val SortOptions = listOf("title" to "Title", "added" to "Recently added", "year" to "Year (newest)", "year_asc" to "Year (oldest)", "rating" to "Rating")

/** Settings kept for the session, like the Mac app's remembered sort. */
private object BrowsePrefs {
    var librarySort by mutableStateOf("title")
    var catalogSort by mutableStateOf("popular")
}

/** A grid of posters under a header, with the top bar's space above. */
@Composable
private fun PosterGrid(
    grid: LazyGridState = rememberLazyGridState(),
    modifier: Modifier = Modifier,
    content: LazyGridScope.() -> Unit,
) {
    ReportScroll(grid)
    LazyVerticalGrid(
        columns = GridCells.Fixed(Columns),
        state = grid,
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(start = PageGutter, end = PageGutter, bottom = 48.dp),
        horizontalArrangement = Arrangement.spacedBy(GridGap),
        verticalArrangement = Arrangement.spacedBy(22.dp),
        content = content,
    )
}

private fun LazyGridScope.fullWidth(key: String, content: @Composable () -> Unit) {
    item(key = key, span = { GridItemSpan(maxLineSpan) }) { content() }
}

/** The page's title and how much is on it, then its filter chips, under the top bar. */
private fun LazyGridScope.header(title: String, subtitle: String? = null, chips: @Composable () -> Unit = {}) {
    fullWidth("header") {
        Column(Modifier.padding(top = TopBarSpace)) {
            Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Words(title, 34.sp, heading = true, lines = 1)
                if (!subtitle.isNullOrEmpty()) Words(subtitle, 15.sp, Modifier.padding(bottom = 5.dp), color = Wren.secondary, lines = 1)
            }
            Row(Modifier.padding(top = 14.dp), horizontalArrangement = Arrangement.spacedBy(9.dp), verticalAlignment = Alignment.CenterVertically) { chips() }
        }
    }
}

// Movies & TV Shows (streaming)

/** TMDB's whole catalog when the server streams, loading more as you go. */
@Composable
fun CatalogScreen(type: String) {
    val state = LocalAppState.current
    val label = if (type == "show") "All TV Shows" else "All Movies"
    var genre by rememberSaveable { mutableStateOf<Int?>(null) }
    val sort = BrowsePrefs.catalogSort
    val titles = remember(type, sort, genre) { mutableStateListOf<TitleView>() }
    var genres by remember { mutableStateOf<List<CatalogPage.Genre>>(emptyList()) }
    var page by remember(type, sort, genre) { mutableIntStateOf(0) }
    var total by remember(type, sort, genre) { mutableIntStateOf(1) }
    var loading by remember { mutableStateOf(false) }
    var enabled by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val grid = rememberLazyGridState()
    val menu = rememberItemMenu()

    fun loadMore() {
        if (loading || page >= total) return
        val api = state.api ?: return
        loading = true
        scope.launch {
            try {
                val res = api.catalog(type, sort, genre, page + 1)
                enabled = res.enabled
                if (res.genres.isNotEmpty()) genres = res.genres
                val seen = titles.map { it.id }.toHashSet()
                titles += res.items.filter { seen.add(it.id) }
                page = res.page
                total = res.totalPages
                error = null
            } catch (e: Exception) {
                error = e.message
            } finally {
                loading = false
            }
        }
    }

    LaunchedEffect(type, sort, genre) { loadMore() }
    // Load the next page as the last rows come into view.
    val columns = Columns
    LaunchedEffect(grid, type, sort, genre) {
        snapshotFlow { grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last ->
            if (titles.isNotEmpty() && last >= titles.size - columns * 2) loadMore()
        }
    }

    HeaderArt(titles.firstOrNull { it.backdropPath != null }?.backdropPath)
    PosterGrid(grid) {
        header(label) {
            PickChip(listOf<Pair<Int?, String>>(null to "All genres") + genres.map { it.id to it.name }, genre, { genre = it }, Modifier.rememberFocus("chip:genre"), on = genre != null)
            PickChip(listOf("popular" to "Popular", "top_rated" to "Top rated", "new" to "Newest"), sort, { BrowsePrefs.catalogSort = it }, Modifier.rememberFocus("chip:sort"), icon = Icons.AutoMirrored.Rounded.Sort)
        }
        items(titles, key = { it.id }) { t ->
            TitleCard(t, Modifier.rememberFocus("t:${t.id}", default = t == titles.first()), width = CardWidth, onLongClick = { menu.open(t) })
        }
        when {
            loading -> fullWidth("loading") { Loading(Modifier.padding(vertical = if (titles.isEmpty()) 60.dp else 0.dp)) }
            !enabled -> fullWidth("empty") {
                EmptyState("${label.removePrefix("All ")} need TMDB", if (state.isAdmin) "Add a TMDB API key in the server’s web console." else "The server owner hasn’t set up TMDB yet.", icon = Icons.Rounded.AutoAwesome)
            }
            error != null && titles.isEmpty() -> fullWidth("error") { EmptyState("Couldn’t load", error, icon = Icons.Rounded.WifiOff) }
            titles.isEmpty() -> fullWidth("none") { EmptyState("Nothing matches") }
        }
    }
}

// Libraries

@Composable
fun LibraryScreen(id: String) {
    val state = LocalAppState.current
    val name = state.libraries.firstOrNull { it.id == id }?.name ?: "Library"
    LayoutPageScreen("library:$id", label = name, browse = Browse("All of $name", Route.LibraryTitles(id))) {
        // Older servers: the library's collection rows, or its titles when it has none.
        val rows = rememberLoaded<List<CollectionShelf>>("rows:$id", state.refreshTick) { state.api?.libraryRows(id) }
        if (!rows.value.isNullOrEmpty() || rows.loading) LibraryRows(name, rows.value.orEmpty(), rememberItemMenu()) else LibraryTitlesScreen(id)
    }
}

/** Everything in a library: its titles, its collections or its genres. */
@Composable
fun LibraryTitlesScreen(id: String) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val library = state.libraries.firstOrNull { it.id == id }
    var tab by rememberSaveable { mutableStateOf("titles") }
    var genre by rememberSaveable { mutableStateOf<String?>(null) }
    var unwatched by rememberSaveable { mutableStateOf(false) }
    val sort = BrowsePrefs.librarySort
    val genres = rememberLoaded<List<GenreCount>>("genres:$id") { state.api?.genres(id) }
    val collections = rememberLoaded<List<WrenCollection>>("collections:$id", state.refreshTick) { state.api?.collections(id) }
    val items = rememberLoaded<List<Item>>("library:$id:$sort:$genre:$unwatched", state.refreshTick) { state.api?.items(id, sort, genre, unwatched)?.items }
    val menu = rememberItemMenu()
    val grid = rememberLazyGridState()
    val scope = rememberCoroutineScope()
    val list = items.value
    val noun = if (library?.type == "shows") "TV Shows" else "Movies"
    HeaderArt(list?.firstOrNull { it.backdropPath != null }?.backdropPath)
    Row(Modifier.fillMaxSize()) {
        PosterGrid(grid, Modifier.weight(1f)) {
            header(library?.name ?: "Library", when (tab) {
                "collections" -> collections.value?.let { "${it.size} collection${if (it.size == 1) "" else "s"}" }
                "genres" -> genres.value?.let { "${it.size} genre${if (it.size == 1) "" else "s"}" }
                else -> list?.let { "${it.size} title${if (it.size == 1) "" else "s"}" }
            }) {
                Chip(noun, tab == "titles", { tab = "titles" }, Modifier.rememberFocus("tab:titles"))
                if (!collections.value.isNullOrEmpty()) Chip("Collections", tab == "collections", { tab = "collections" }, Modifier.rememberFocus("tab:collections"))
                if (!genres.value.isNullOrEmpty()) Chip("Genres", tab == "genres", { tab = "genres" }, Modifier.rememberFocus("tab:genres"))
                if (tab == "titles") {
                    Box(Modifier.padding(horizontal = 4.dp).width(1.dp).height(24.dp).background(Wren.line))
                    PickChip(listOf<Pair<String?, String>>(null to "All genres") + genres.value.orEmpty().map { it.genre to it.genre }, genre, { genre = it }, Modifier.rememberFocus("chip:genre"), on = genre != null)
                    Chip("Hide watched", unwatched, { unwatched = !unwatched }, Modifier.rememberFocus("chip:unwatched"))
                    PickChip(SortOptions, sort, { BrowsePrefs.librarySort = it }, Modifier.rememberFocus("chip:sort"), icon = Icons.AutoMirrored.Rounded.Sort)
                }
            }
            when (tab) {
                "collections" -> items(collections.value.orEmpty(), key = { "c:${it.id}" }, span = { GridItemSpan(2) }) { c ->
                    CollectionTile(c, Modifier.rememberFocus("c:${c.id}"), CardWidth * 2 + GridGap) { nav.push(Route.Collection(c)) }
                }
                "genres" -> items(genres.value.orEmpty(), key = { "g:${it.genre}" }, span = { GridItemSpan(2) }) { g ->
                    GenreTile(g, Modifier.rememberFocus("g:${g.genre}")) { nav.push(Route.GenreItems(g.genre, id)) }
                }
                else -> when {
                    list == null && items.error != null -> fullWidth("error") { EmptyState("Couldn’t load", items.error, icon = Icons.Rounded.WifiOff) }
                    list == null -> fullWidth("loading") { Loading() }
                    list.isEmpty() && (genre != null || unwatched) -> fullWidth("none") {
                        EmptyState("Nothing matches", "Try a different genre or show watched titles too.", icon = Icons.Rounded.FilterList)
                    }
                    list.isEmpty() -> fullWidth("none") { EmptyState("Empty library", "New files appear here automatically.") }
                    else -> items(list, key = { it.id }) { item ->
                        PosterCard(item, { nav.push(Route.Detail(item.id, item)) }, Modifier.rememberFocus("i:${item.id}", default = item == list.first()), width = CardWidth, onLongClick = { menu.open(item) })
                    }
                }
            }
        }
        if (tab == "titles" && sort == "title" && (list?.size ?: 0) > 30) LetterRail(list!!) { index -> scope.launch { grid.animateScrollToItem(index + 1) } }
    }
}

@Composable
private fun GenreTile(g: GenreCount, modifier: Modifier, onClick: () -> Unit) {
    Press(onClick, modifier, RoundedCornerShape(12.dp), label = g.genre, ring = false) { focused ->
        Row(Modifier.fillMaxWidth().height(64.dp).background(if (focused) Wren.cream else Wren.cream.copy(alpha = 0.07f), RoundedCornerShape(12.dp)).padding(horizontal = 18.dp), verticalAlignment = Alignment.CenterVertically) {
            Words(g.genre, 17.sp, Modifier.weight(1f), heading = true, color = if (focused) Wren.ink else Wren.cream, lines = 1)
            Words("${g.count}", 14.sp, color = if (focused) Wren.ink.copy(alpha = 0.7f) else Wren.secondary)
        }
    }
}

/** A library's collection rows, each a carousel of posters. */
@Composable
private fun LibraryRows(name: String, rows: List<CollectionShelf>, menu: ItemMenuState) {
    val list = rememberLazyListState()
    ReportScroll(list)
    val nav = LocalNavigator.current
    LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = PaddingValues(bottom = 48.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        item("header") {
            Column(Modifier.padding(start = PageGutter, end = PageGutter, top = TopBarSpace)) {
                Words(name, 34.sp, heading = true, lines = 1)
            }
        }
        rows.forEach { row ->
            item("row:${row.collection.id}") {
                Shelf(row.collection.name) {
                    items(row.items, key = { it.id }) { item ->
                        PosterCard(item, { nav.push(Route.Detail(item.id, item)) },
                            Modifier.rememberFocus("r:${row.collection.id}:${item.id}"), onLongClick = { menu.open(item) })
                    }
                    items(row.missing.orEmpty(), key = { it.id }) { t -> TitleCard(t, Modifier.rememberFocus("r:${row.collection.id}:${t.id}"), onLongClick = { menu.open(t) }) }
                }
            }
        }
    }
}

/** The letter a title files under: "The Bear" under B, digits under #. */
private fun letterOf(title: String): String {
    var t = title.uppercase()
    for (a in listOf("THE ", "A ", "AN ")) if (t.startsWith(a)) { t = t.removePrefix(a); break }
    val c = t.firstOrNull() ?: return "#"
    return if (c in 'A'..'Z') c.toString() else "#"
}

/** A–Z down the right edge of a title-sorted grid; a letter jumps to its first title. */
@Composable
private fun LetterRail(items: List<Item>, jump: (Int) -> Unit) {
    val firsts = remember(items) {
        val out = LinkedHashMap<String, Int>()
        items.forEachIndexed { i, it -> out.putIfAbsent(letterOf(it.title), i) }
        out
    }
    val letters = listOf("#") + ('A'..'Z').map { it.toString() }
    LazyColumn(
        Modifier.padding(top = TopBarSpace, end = 18.dp, bottom = 24.dp).width(34.dp),
        verticalArrangement = Arrangement.spacedBy(1.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        items(letters.filter { firsts.containsKey(it) }) { l ->
            Surface(
                onClick = { firsts[l]?.let(jump) },
                modifier = Modifier.size(28.dp),
                shape = ClickableSurfaceDefaults.shape(CircleShape),
                colors = ClickableSurfaceDefaults.colors(
                    containerColor = Color.Transparent, contentColor = Wren.secondary,
                    focusedContainerColor = Wren.cream, focusedContentColor = Wren.ink,
                ),
            ) {
                Text(l, style = MaterialTheme.typography.labelMedium, modifier = Modifier.align(Alignment.Center))
            }
        }
    }
}

// Collections

/** Every collection: the lists and charts in a row, then the film series in a grid. */
@Composable
fun CollectionsScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val collections = rememberLoaded<List<WrenCollection>>("collections:null", state.refreshTick) { state.api?.collections(null) }
    val all = collections.value
    val lists = all.orEmpty().filter { it.group != "Franchises" }
    val series = all.orEmpty().filter { it.group == "Franchises" }
    HeaderArt(all?.firstOrNull { it.backdropPath != null }?.backdropPath)
    PosterGrid {
        header("Collections", all?.takeIf { it.isNotEmpty() }?.let { "${it.size} collection${if (it.size == 1) "" else "s"}" })
        fun tiles(title: String, list: List<WrenCollection>) {
            if (list.isEmpty()) return
            if (lists.isNotEmpty() && series.isNotEmpty()) fullWidth("h:$title") { SectionTitle(title) }
            items(list, key = { it.id }, span = { GridItemSpan(2) }) { c ->
                CollectionTile(c, Modifier.rememberFocus("c:${c.id}", default = c == all?.first()), CardWidth * 2 + GridGap) { nav.push(Route.Collection(c)) }
            }
        }
        when {
            all == null && collections.error != null -> fullWidth("error") { EmptyState("Couldn’t load", collections.error, icon = Icons.Rounded.WifiOff) }
            all == null -> fullWidth("loading") { Loading() }
            all.isEmpty() -> fullWidth("none") {
                EmptyState("No collections yet",
                    if (state.isAdmin) "Create collections in the server’s web console: hand-picked, smart rules, or synced from TMDB." else "Collections the server owner makes show up here.",
                    icon = Icons.Rounded.ViewCarousel)
            }
            else -> { tiles("Lists and charts", lists); tiles("Franchises", series) }
        }
    }
}

fun WrenCollection.heroEntry() = HeroEntry(
    id = "collection:$id", title = name, backdrop = backdropPath,
    meta = listOfNotNull(itemCount?.let { "$it title${if (it == 1) "" else "s"}" }, if (active == false) "Out of season" else null),
    overview = description.ifEmpty { null },
)

/** A collection's artwork with its name below. With the remote on it, its first posters rise into the picture. */
@Composable
fun CollectionTile(c: WrenCollection, modifier: Modifier = Modifier, width: Dp = CinematicLandscape, onClick: () -> Unit) {
    val api = LocalAppState.current.api
    var focused by remember { mutableStateOf(false) }
    val posters = c.posters.orEmpty().take(3)
    val dim by animateFloatAsState(if (focused && posters.isNotEmpty()) 0.62f else 0f, tween(300), label = "dim")
    Column(modifier.width(width)) {
        ArtCard(onClick, Modifier.width(width).aspectRatio(16f / 9f).onFocusChanged { focused = it.hasFocus }, shape = RoundedCornerShape(12.dp)) {
            RemoteImage(api?.imageUrl(c.backdropPath ?: c.posterPath, "w780"), Modifier.fillMaxSize())
            Box(Modifier.fillMaxSize().drawBehind { drawRect(Wren.background, alpha = dim) })
            Row(Modifier.align(Alignment.Center), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                val high = width * 9 / 16 * 0.78f
                posters.forEachIndexed { i, path ->
                    val up by animateFloatAsState(if (focused) 1f else 0f, tween(340, delayMillis = if (focused) 30 * i else 0, easing = WrenEasing), label = "rise")
                    if (up > 0f) RemoteImage(api?.imageUrl(path, "w185"), Modifier.size(high * 2 / 3, high).graphicsLayer { alpha = up; translationY = (1 - up) * size.height * 0.9f }.clip(RoundedCornerShape(6.dp)))
                    else Spacer(Modifier.size(high * 2 / 3, high))
                }
            }
            if (c.active == false) CardTag("Out of season", Modifier.align(Alignment.TopStart).padding(8.dp), quiet = true)
        }
        CardCaption(c.name.removeSuffix(" Collection"), c.itemCount?.let { "$it title${if (it == 1) "" else "s"}" }, focused, width)
    }
}

@Composable
fun CollectionDetailScreen(seed: WrenCollection) {
    val state = LocalAppState.current
    val acts = rememberActs()
    val menu = rememberItemMenu()
    val scope = rememberCoroutineScope()
    var sort by rememberSaveable { mutableStateOf("") }
    // In the collection's order, a page at a time; the pager outlives the
    // screen, so coming back finds what was loaded.
    val pager = remember(seed.id, sort) { CollectionPager.of(seed.id, sort) }
    val api = state.api
    LaunchedEffect(pager, state.refreshTick) { api?.let { pager.start(it, state.scope, state.refreshTick) } }
    val c = pager.collection ?: seed
    val hero = HeroEntry(
        id = "collection:${c.id}", title = c.name, backdrop = c.backdropPath,
        meta = listOfNotNull(pager.countLabel.ifEmpty { null }, c.visibleFrom.takeIf { it.isNotEmpty() }?.let { "Visible $it – ${c.visibleUntil}" }),
        overview = c.syncError?.takeIf { it.isNotEmpty() && state.isAdmin } ?: c.description.ifEmpty { null },
    )
    val list = rememberLazyListState()
    val entries = pager.entries
    val columns = ((960.dp - PageGutter * 2 + GridGap) / (CinematicPoster + GridGap)).toInt().coerceAtLeast(1)
    // A couple of lines before the end, the next page comes in.
    LaunchedEffect(pager, api, columns) {
        snapshotFlow { list.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1 }.collect { last -> if (last >= 0 && api != null) pager.near((last + 1) * columns, api, state.scope) }
    }
    CinematicBrowse(list, fallback = hero, label = if (c.group == "Franchises") "Franchise" else "Collection", owner = hero.title, pills = {
        val playable = entries.filter { !it.coming && (it.item != null || state.canStream) }
        if (playable.isNotEmpty()) {
            var opening by remember { mutableStateOf(false) }
            fun start(t: TitleView) { if (!opening) scope.launch { opening = true; acts.play(t); opening = false } }
            PlayButton("Play first", modifier = Modifier.rememberFocus("act:play", default = true), opening = opening) { start(playable.first()) }
            if (playable.size > 1) RoundButton(Icons.Rounded.Shuffle, "Shuffle", { start(playable.random()) }, Modifier.rememberFocus("act:shuffle"))
        }
        PickChip(collectionSorts, sort, { sort = it }, Modifier.rememberFocus("chip:sort"), icon = Icons.AutoMirrored.Rounded.Sort)
    }) {
        when {
            entries.isEmpty() && pager.error != null -> extra("error") { EmptyState("Couldn’t load", pager.error, icon = Icons.Rounded.WifiOff) }
            entries.isEmpty() && !pager.done -> extra("loading") { Loading() }
            entries.isEmpty() -> extra("none") { EmptyState("Nothing in this collection yet") }
            else -> {
                grid("titles:$sort", "Titles", pager.total.takeIf { it > 0 }?.toString(), entries, { it.key }) { t ->
                    TitleCard(t, Modifier.rememberFocus("c:${t.key}"), width = CinematicPoster, onLongClick = { menu.open(t) })
                }
                if (pager.error != null && api != null) row("retry") {
                    Capsule("Couldn’t load more. Try again", { pager.retry(api, state.scope) }, Modifier.padding(start = PageGutter).rememberFocus("c:retry"), icon = Icons.Rounded.Refresh)
                }
            }
        }
    }
}

/**
 * The movies and shows saved for later, newest added first: the banner
 * over them, then a row of each. Watched ones are hidden unless asked for,
 * a choice saved to the account.
 */
@Composable
fun WatchlistScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    var hideWatched by remember { mutableStateOf(state.store.bool("watchlistHideWatched", true)) }
    LaunchedEffect(state.user?.id) {
        runCatching { state.api?.prefs() }.getOrNull()?.let { hideWatched = it.hideWatched; state.store.setBool("watchlistHideWatched", it.hideWatched) }
    }
    val all = rememberLoaded<List<Item>>("watchlist", state.refreshTick) { state.api?.watchlist() }
    val menu = rememberItemMenu()
    val items = all.value?.filter { !hideWatched || !it.isWatched }
    val movies = items.orEmpty().ofWatchlist(shows = false)
    val shows = items.orEmpty().ofWatchlist(shows = true)
    val hero = (movies.firstOrNull() ?: shows.firstOrNull())?.heroEntry()
        ?: HeroEntry(id = "watchlist", title = "Watchlist", backdrop = null, overview = "Movies and shows you saved for later.")
    val list = rememberLazyListState()
    val anyWatched = all.value.orEmpty().any { it.isWatched }
    CinematicBrowse(list, fallback = hero, label = "Watchlist", pills = if (!anyWatched) null else ({
        Chip("Hide watched", hideWatched, {
            hideWatched = !hideWatched
            state.store.setBool("watchlistHideWatched", hideWatched)
            val v = hideWatched
            state.scope.launch { runCatching { state.api?.setHideWatched(v) } }
        }, Modifier.rememberFocus("chip:watched"))
    })) {
        val first = (movies.firstOrNull() ?: shows.firstOrNull())?.id
        val shelf = { key: String, title: String, list: List<Item> ->
            // A long row starts with the way to all of it.
            val long = WatchlistChoices.leadsToGrid(list.size)
            if (list.isNotEmpty()) row(key) {
                Shelf(title, subtitle = "${list.size}") {
                    if (long) item("all") {
                        MoreCard("All $title", { nav.push(Route.WatchlistGrid(key == "shows")) }, Modifier.rememberFocus("$key:all"), CinematicPoster, "${list.size}", WatchlistChoices.cardPosters(list))
                    }
                    items(if (long) list.take(WatchlistChoices.RowLimit) else list, key = { it.id }) { item ->
                        PosterCard(item, { nav.push(Route.Detail(item.id, item)) }, Modifier.rememberFocus("$key:${item.id}", default = item.id == first),
                            width = CinematicPoster, onLongClick = { menu.open(item, onWatchlist = true) })
                    }
                }
            }
        }
        when {
            items == null && all.error != null -> extra("error") { EmptyState("Couldn’t load", all.error, icon = Icons.Rounded.WifiOff) }
            items == null -> extra("loading") { Loading() }
            all.value.isNullOrEmpty() -> extra("none") { EmptyState("Your watchlist is empty", "Add movies and shows from their pages to find them here.") }
            items.isEmpty() -> extra("none") { EmptyState("You’ve watched everything", "Turn off Hide watched to see it all.") }
            else -> {
                shelf("movies", "Movies", movies)
                shelf("shows", "TV Shows", shows)
            }
        }
    }
}

/** The whole watchlist of movies or shows as a grid, for lists too long for a row. */
@Composable
fun WatchlistGridScreen(shows: Boolean) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val notices = LocalNotices.current
    val menu = rememberItemMenu()
    val scope = rememberCoroutineScope()
    val grid = rememberLazyGridState()
    var genre by rememberSaveable { mutableStateOf<String?>(null) }
    var length by rememberSaveable { mutableStateOf(WatchlistChoices.Length.Any) }
    var sort by rememberSaveable { mutableStateOf(WatchlistChoices.Sort.Newest) }
    var picked by rememberSaveable { mutableStateOf<String?>(null) }
    // The same choice as on the watchlist page.
    var hideWatched by remember { mutableStateOf(state.store.bool("watchlistHideWatched", true)) }
    val loaded = rememberLoaded<List<Item>>("watchlist", state.refreshTick) { state.api?.watchlist() }
    val items = remember(loaded.value) { loaded.value?.ofWatchlist(shows) }
    val all = items.orEmpty()
    val choices = WatchlistChoices(genre, length, sort, hideWatched)
    val shown = remember(all, choices) { choices.shown(all) }
    HeaderArt(shown.firstOrNull { it.backdropPath != null }?.backdropPath)
    Row(Modifier.fillMaxSize()) {
        PosterGrid(grid, Modifier.weight(1f)) {
            header(WatchlistChoices.gridTitle(shows), items?.let { choices.count(shown.size, all, shows) }) {
                Chip("Pick for me", false, {
                    val it = WatchlistChoices.pick(shown, picked)
                    if (it == null) notices.show("Nothing to pick from") else { picked = it.id; nav.push(Route.Detail(it.id, it)) }
                }, Modifier.rememberFocus("chip:pick", default = true), icon = Icons.Rounded.Casino)
                Box(Modifier.padding(horizontal = 4.dp).width(1.dp).height(24.dp).background(Wren.line))
                PickChip(listOf<Pair<String?, String>>(null to "All genres") + choices.genres(all).map { it.genre to "${it.genre} (${it.count})" }, genre, { genre = it }, Modifier.rememberFocus("chip:genre"), on = genre != null)
                if (!shows) PickChip(WatchlistChoices.lengths, length, { length = it }, Modifier.rememberFocus("chip:length"), icon = Icons.Rounded.Schedule, on = length != WatchlistChoices.Length.Any)
                if (all.any { it.isWatched }) Chip("Hide watched", hideWatched, {
                    val v = !hideWatched
                    hideWatched = v
                    state.store.setBool("watchlistHideWatched", v)
                    state.scope.launch { runCatching { state.api?.setHideWatched(v) } }
                }, Modifier.rememberFocus("chip:watched"))
                PickChip(WatchlistChoices.sorts(shows), sort, { sort = it }, Modifier.rememberFocus("chip:sort"), icon = Icons.AutoMirrored.Rounded.Sort)
            }
            when {
                items == null && loaded.error != null -> fullWidth("error") { EmptyState("Couldn’t load", loaded.error, icon = Icons.Rounded.WifiOff) }
                items == null -> fullWidth("loading") { Loading() }
                all.isEmpty() -> fullWidth("none") { EmptyState("No ${if (shows) "shows" else "movies"} on your watchlist", "Add them from their pages to find them here.", icon = Icons.Rounded.BookmarkBorder) }
                choices.open(all).isEmpty() -> fullWidth("none") { EmptyState("You’ve watched everything", "Turn off Hide watched to see it all.", icon = Icons.Rounded.BookmarkBorder) }
                shown.isEmpty() -> fullWidth("none") { EmptyState("Nothing matches", "Try fewer filters.", icon = Icons.Rounded.FilterList) }
                else -> items(shown, key = { it.id }) { item ->
                    PosterCard(item, { nav.push(Route.Detail(item.id, item)) }, Modifier.rememberFocus("i:${item.id}"), width = CardWidth, onLongClick = { menu.open(item, onWatchlist = true) })
                }
            }
        }
        if (sort == WatchlistChoices.Sort.Title && shown.size > 30) LetterRail(shown) { index -> scope.launch { grid.animateScrollToItem(index + 1) } }
    }
}

private val collectionSorts = listOf(
    "" to "Collection order", "title" to "Title", "year" to "Year (newest)", "year_asc" to "Year (oldest)", "rating" to "Rating", "added" to "Recently added",
)

@Composable
fun GenreItemsScreen(genre: String, libraryId: String?) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    var kind by rememberSaveable { mutableStateOf("") }
    var unwatched by rememberSaveable { mutableStateOf(false) }
    val sort = BrowsePrefs.librarySort
    val items = rememberLoaded<List<Item>>("genre:$genre:$libraryId:$kind:$sort:$unwatched", state.refreshTick) {
        state.api?.genreItems(genre, libraryId, kind.ifEmpty { null }, sort, unwatched)?.items
    }
    val menu = rememberItemMenu()
    HeaderArt(items.value?.firstOrNull { it.backdropPath != null }?.backdropPath)
    PosterGrid {
        header(genre, items.value?.let { "${it.size} title${if (it.size == 1) "" else "s"}" }) {
            Chip("All", kind == "", { kind = "" }, Modifier.rememberFocus("k:all", default = true))
            Chip("Movies", kind == "movie", { kind = "movie" }, Modifier.rememberFocus("k:movie"))
            Chip("TV Shows", kind == "show", { kind = "show" }, Modifier.rememberFocus("k:show"))
            Box(Modifier.padding(horizontal = 4.dp).width(1.dp).height(24.dp).background(Wren.line))
            Chip("Hide watched", unwatched, { unwatched = !unwatched }, Modifier.rememberFocus("chip:unwatched"))
            PickChip(SortOptions, sort, { BrowsePrefs.librarySort = it }, Modifier.rememberFocus("chip:sort"), icon = Icons.AutoMirrored.Rounded.Sort)
        }
        val list = items.value
        when {
            list == null -> fullWidth("loading") { Loading() }
            list.isEmpty() -> fullWidth("none") { EmptyState("Nothing matches", icon = Icons.Rounded.FilterList) }
            else -> items(list, key = { it.id }) { item ->
                PosterCard(item, { nav.push(Route.Detail(item.id, item)) }, Modifier.rememberFocus("i:${item.id}"), width = CardWidth, onLongClick = { menu.open(item) })
            }
        }
    }
}

// Search

@Composable
fun SearchScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    // A voice search arrives with its words already in.
    var query by rememberSaveable { mutableStateOf(state.searchSeed?.also { state.searchSeed = null } ?: "") }
    var results by remember { mutableStateOf<List<Item>>(emptyList()) }
    var more by remember { mutableStateOf<List<TitleView>>(emptyList()) }
    var collections by remember { mutableStateOf<List<WrenCollection>>(emptyList()) }
    var searched by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    val field = remember { FocusRequester() }
    val menu = rememberItemMenu()
    var recent by remember { mutableStateOf(state.recentSearches) }
    // Before anything is typed: recent searches and what's popular, rather than a blank page.
    val popular = if (state.canStream) rememberLoaded<DiscoverHome>("home:discover") { state.api?.discoverHome() }.value
        ?.rows?.firstOrNull()?.items.orEmpty().take(18) else emptyList()
    fun open(push: () -> Unit) { state.rememberSearch(query); recent = state.recentSearches; push() }

    LaunchedEffect(Unit) {
        if (query.isEmpty()) { awaitFrame(); runCatching { field.requestFocus() } }
    }
    LaunchedEffect(state.searchSeed) {
        state.searchSeed?.let { query = it; state.searchSeed = null }
    }
    // Searched again after a change from the menu, so its marks are current.
    LaunchedEffect(query, state.refreshTick) {
        val q = query.trim()
        if (q.length < 2) { results = emptyList(); more = emptyList(); collections = emptyList(); searched = ""; return@LaunchedEffect }
        delay(350)
        val api = state.api ?: return@LaunchedEffect
        busy = true
        val found = runCatching { api.search(q) }.getOrDefault(emptyList())
        val titles = runCatching { api.discoverSearch(q).items }.getOrDefault(emptyList())
        collections = runCatching { api.searchCollections(q) }.getOrDefault(emptyList())
        // Library matches TMDB didn't return (episodes, local-only files) stay first.
        val ids = found.map { it.id }.toHashSet()
        results = found + titles.mapNotNull { it.item }.filter { it.id !in ids }
        more = titles.filter { it.item == null }
        searched = q
        busy = false
    }

    PosterGrid {
        fullWidth("header") {
            Column(Modifier.padding(top = TopBarSpace)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                    Symbol(Icons.Rounded.Search, 30.dp, Wren.secondary)
                    TvTextField(query, { query = it }, "", Modifier.focusRequester(field).rememberFocus("field"),
                        placeholder = "Movies, shows, episodes…", width = 640.dp)
                    if (busy) Spinner(30.dp)
                }
                Spacer(Modifier.height(8.dp))
            }
        }
        if (query.isBlank()) {
            if (recent.isNotEmpty()) {
                fullWidth("recent") {
                    Column {
                        SectionTitle("Recent searches")
                        Row(Modifier.padding(top = 4.dp, bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            recent.take(6).forEach { q -> Chip(q, false, { query = q; runCatching { field.requestFocus() } }, Modifier.rememberFocus("recent:$q"), icon = Icons.Rounded.History) }
                        }
                    }
                }
            }
            if (popular.isNotEmpty()) {
                fullWidth("popular") { SectionTitle("Popular right now") }
                items(popular, key = { "p:${it.id}" }) { t -> TitleCard(t, Modifier.rememberFocus("p:${t.id}"), width = CardWidth, onLongClick = { menu.open(t) }) }
            }
        }
        val episodes = results.filter { it.kind == "episode" }
        val titles = results.filter { it.kind != "episode" }
        if (collections.isNotEmpty() && query.isNotBlank()) {
            fullWidth("colls") {
                Column {
                    SectionTitle("Collections")
                    LazyRow(Modifier.padding(top = 10.dp, bottom = 6.dp), horizontalArrangement = Arrangement.spacedBy(GridGap)) {
                        items(collections, key = { "c:${it.id}" }) { c ->
                            CollectionTile(c, Modifier.rememberFocus("sc:${c.id}"), CardWidth * 2 + GridGap) { open { nav.push(Route.Collection(c)) } }
                        }
                    }
                }
            }
            if (titles.isNotEmpty()) fullWidth("titles") { SectionTitle("Titles") }
        }
        if (titles.isNotEmpty()) {
            if (more.isNotEmpty() && !state.canStream) fullWidth("on") { SectionTitle("On this server") }
            items(titles, key = { it.id }) { item ->
                PosterCard(item, { open { nav.push(Route.Detail(item.id, item)) } }, Modifier.rememberFocus("r:${item.id}"), width = CardWidth,
                    onLongClick = { menu.open(item) })
            }
        }
        if (episodes.isNotEmpty()) {
            fullWidth("eps") { SectionTitle("Episodes", Modifier.padding(top = 8.dp)) }
            items(episodes, key = { it.id }, span = { GridItemSpan(2) }) { item ->
                LandscapeCard(item, { open { nav.push(Route.Detail(item.id, item)) } }, Modifier.rememberFocus("r:${item.id}"), width = CardWidth * 2 + GridGap,
                    onLongClick = { menu.open(item) })
            }
        }
        if (more.isNotEmpty()) {
            // When streaming everything plays, so it's one list.
            if (!state.canStream) fullWidth("off") { SectionTitle("Not on this server", Modifier.padding(top = 8.dp)) }
            items(more, key = { "m:${it.id}" }) { t ->
                TitleCard(t, Modifier.rememberFocus("m:${t.id}").onFocusChanged { if (it.isFocused) { state.rememberSearch(query); recent = state.recentSearches } }, width = CardWidth, onLongClick = { menu.open(t) })
            }
        }
        if (searched.isNotEmpty() && searched == query.trim() && results.isEmpty() && more.isEmpty()) {
            fullWidth("none") { EmptyState("Nothing found for “$searched”", "Check the spelling or try a different title.", icon = Icons.Rounded.Search) }
        }
    }
}
