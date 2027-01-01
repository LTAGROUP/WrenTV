package com.wrentv.phone.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Sort
import androidx.compose.material.icons.outlined.CollectionsBookmark
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.Tv
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.Casino
import androidx.compose.material.icons.rounded.Category
import androidx.compose.material.icons.rounded.FilterList
import androidx.compose.material.icons.rounded.Schedule
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Shuffle
import androidx.compose.material.icons.rounded.VisibilityOff
import androidx.compose.material.icons.rounded.WarningAmber
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.CatalogPage
import com.wrentv.tv.data.GenreCount
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.Library
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WatchlistChoices
import com.wrentv.tv.data.WrenCollection
import com.wrentv.tv.data.ofWatchlist
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.data.CollectionPager
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private val Failed: Modifier = Modifier.fillMaxWidth().padding(top = 80.dp)

/** Everything on TMDB, loading more as you scroll. */
@Composable
fun CatalogScreen(type: String) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val label = if (type == "show") "TV Shows" else "Movies"
    var sort by rememberSaveable { mutableStateOf(state.store.string("catalogSort", "popular")) }
    var genre by rememberSaveable(type) { mutableStateOf<Int?>(null) }
    // What it had loaded, so coming back is where it was.
    val key = "catalog:$type:$sort:$genre"
    @Suppress("UNCHECKED_CAST")
    val had = remember(key) { nav.kept[key] as? Triple<List<TitleView>, Int, Int> }
    @Suppress("UNCHECKED_CAST")
    var genres by remember(type) { mutableStateOf(nav.kept["genres:$type"] as? List<CatalogPage.Genre> ?: emptyList()) }
    var titles by remember(key) { mutableStateOf(had?.first ?: emptyList()) }
    var page by remember(key) { mutableIntStateOf(had?.second ?: 0) }
    var total by remember(key) { mutableIntStateOf(had?.third ?: 1) }
    var want by remember(key) { mutableIntStateOf(maxOf(page, 1)) }
    var loading by remember { mutableStateOf(false) }
    var enabled by remember { mutableStateOf(true) }
    var error by remember(key) { mutableStateOf<String?>(null) }
    LaunchedEffect(key, want, state.api) {
        val api = state.api ?: return@LaunchedEffect
        if (page >= total || page >= want) return@LaunchedEffect
        loading = true
        try {
            val res = api.catalog(type, sort, genre, page + 1)
            enabled = res.enabled
            if (res.genres.isNotEmpty()) { genres = res.genres; nav.kept["genres:$type"] = res.genres }
            val seen = titles.map { it.id }.toHashSet()
            titles = titles + res.items.filter { seen.add(it.id) }
            page = res.page
            total = res.totalPages
            nav.kept[key] = Triple(titles, page, total)
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message
        }
        loading = false
    }
    val grid = androidx.compose.runtime.key(sort, genre) { rememberLazyGridState() }
    NearEnd(grid, titles.size) { if (!loading) want = page + 1 }
    Page("All $label") {
        CardGrid(grid) {
            fullWidth("chips") {
                ChipRow(Modifier.wide(metrics().gutter)) {
                    ChipMenu(Icons.Rounded.Category, listOf<Pair<Int?, String>>(null to "All genres") + genres.map { it.id to it.name }, genre) { genre = it }
                    ChipMenu(Icons.AutoMirrored.Rounded.Sort, listOf("popular" to "Popular", "top_rated" to "Top rated", "new" to "Newest"), sort) { sort = it; state.store.setString("catalogSort", it) }
                }
            }
            items(titles, { it.id }) { TitleCard(it) }
            when {
                loading || (titles.isEmpty() && page == 0 && error == null) -> fullWidth { Loading(Modifier.fillMaxWidth().padding(vertical = if (titles.isEmpty()) 160.dp else 24.dp)) }
                !enabled -> fullWidth { EmptyState(Icons.Rounded.AutoAwesome, "$label need TMDB", if (state.isAdmin) "Add a TMDB API key in the server’s web console." else "The server owner hasn’t set up TMDB yet.", Failed) }
                error != null && titles.isEmpty() -> fullWidth { EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, Failed) }
                titles.isEmpty() -> fullWidth { EmptyState(Icons.Outlined.Movie, "Nothing matches", null, Failed) }
            }
        }
    }
}

/** The Library tab on servers without streaming. */
@Composable
fun LibrariesScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    Page("Library") {
        if (state.libraries.isEmpty()) EmptyState(Icons.Outlined.Folder, "No libraries", "Ask the server owner to share a library.")
        else SettingsList {
            item { RowCard { state.libraries.forEachIndexed { i, lib -> LinkRow(lib.name, if (lib.type == "shows") Icons.Outlined.Tv else Icons.Outlined.Movie, lib.itemCount?.toString(), line = i > 0) { nav.push(Route.LibraryPage(lib)) } } } }
        }
    }
}

private val SortOptions = listOf("title" to "Title", "added" to "Recently added", "year" to "Newest", "year_asc" to "Oldest", "rating" to "Top rated")

/** What a title files under: "The Matrix" is an M. */
private val Item.letter: Char get() {
    val t = title.trim().replace(Regex("^(the|a|an)\\s+", RegexOption.IGNORE_CASE), "")
    return t.firstOrNull()?.uppercaseChar()?.takeIf { it in 'A'..'Z' } ?: '#'
}

/** One library: its titles, its collections or its genres. */
@Composable
fun LibraryScreen(library: Library) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val scope = rememberCoroutineScope()
    val m = metrics()
    val word = if (library.type == "shows") "shows" else "movies"
    var part by rememberSaveable { mutableStateOf("titles") }
    var sort by rememberSaveable { mutableStateOf(state.store.string("librarySort", "title")) }
    var genre by rememberSaveable { mutableStateOf<String?>(null) }
    var unwatched by rememberSaveable { mutableStateOf(false) }
    var find by rememberSaveable { mutableStateOf("") }
    var genres by remember { mutableStateOf<List<GenreCount>?>(null) }
    var collections by remember { mutableStateOf<List<WrenCollection>?>(null) }
    val key = "library:${library.id}"
    @Suppress("UNCHECKED_CAST")
    var items by remember { mutableStateOf(nav.kept[key] as? List<Item>) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(library.id, state.api) { genres = runCatching { state.api?.genres(library.id) }.getOrNull().orEmpty() }
    LaunchedEffect(library.id, state.refreshTick, state.api) { collections = runCatching { state.api?.collections(library.id) }.getOrNull().orEmpty() }
    LaunchedEffect(library.id, sort, genre, unwatched, state.refreshTick, state.api) {
        try { items = state.api?.items(library.id, sort, genre, unwatched)?.items; items?.let { nav.kept[key] = it }; error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { if (items == null) error = e.message }
    }
    val list = items?.filter { find.isBlank() || it.title.contains(find.trim(), true) }
    val grid = rememberLazyGridState()
    val letters = part == "titles" && sort == "title" && find.isBlank() && (list?.size ?: 0) > 30
    Page(library.name) {
        val parts = listOfNotNull("titles" to if (library.type == "shows") "TV Shows" else "Movies", ("collections" to "Collections").takeIf { !collections.isNullOrEmpty() }, ("genres" to "Genres").takeIf { !genres.isNullOrEmpty() })
        CardGrid(grid, min = when (part) { "titles" -> m.gridMin; "collections" -> CollectionMin; else -> 150.dp }) {
            if (parts.size > 1) fullWidth("parts") { Box(Modifier.fillMaxWidth(), contentAlignment = if (m.compact) Alignment.Center else Alignment.CenterStart) { Segments(parts, part) { part = it } } }
            if (part == "titles") {
                fullWidth("find") { FindField("Find in ${items?.size ?: ""} $word".replace("  ", " "), find, { find = it }, if (m.compact) Modifier.fillMaxWidth() else Modifier.width(420.dp)) }
                fullWidth("chips") {
                    ChipRow(Modifier.wide(m.gutter)) {
                        ChipMenu(Icons.Rounded.Category, listOf<Pair<String?, String>>(null to "All genres") + genres.orEmpty().map { it.genre to "${it.genre} (${it.count})" }, genre) { genre = it }
                        ChipMenu(Icons.AutoMirrored.Rounded.Sort, SortOptions, sort) { sort = it; state.store.setString("librarySort", it) }
                        Chip("Hide watched", unwatched, Icons.Rounded.VisibilityOff) { unwatched = !unwatched }
                    }
                }
                when {
                    list == null && error != null -> fullWidth { EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, Failed) }
                    list == null -> fullWidth { Loading(Modifier.fillMaxWidth().padding(top = 120.dp)) }
                    list.isEmpty() -> fullWidth {
                        EmptyState(if (find.isNotBlank()) Icons.Rounded.Search else Icons.Outlined.Movie, if (find.isNotBlank()) "Nothing called “${find.trim()}”" else "Nothing here", if (unwatched) "Everything here has been watched." else null, Failed)
                    }
                    else -> items(list, { it.id }) { PosterCard(it) }
                }
            } else if (part == "collections") items(collections.orEmpty(), { it.id }) { CollectionTile(it) }
            else items(genres.orEmpty(), { it.genre }) { GenreTile(it, library.id) }
        }
        if (letters && list != null) LetterBar(list) { i -> scope.launch { grid.scrollToItem(i + if (parts.size > 1) 3 else 2) } }
    }
}

/** The alphabet down the side: sliding over it jumps through the titles. */
@Composable
private fun BoxScope.LetterBar(list: List<Item>, go: (Int) -> Unit) {
    val starts = remember(list) { list.withIndex().groupBy { it.value.letter }.mapValues { it.value.first().index }.toSortedMap(compareBy { if (it == '#') '0' else it }) }
    val letters = starts.keys.toList()
    var at by remember { mutableStateOf<Char?>(null) }
    fun pick(y: Float, height: Int) {
        val c = letters[(y / height * letters.size).toInt().coerceIn(0, letters.lastIndex)]
        if (c != at) { at = c; go(starts.getValue(c)) }
    }
    Column(
        Modifier.align(Alignment.CenterEnd).width(18.dp).semantics { contentDescription = "Jump to a letter" }
            .pointerInput(letters) { detectVerticalDragGestures(onDragStart = { pick(it.y, size.height) }, onDragEnd = { at = null }, onDragCancel = { at = null }) { c, _ -> pick(c.position.y, size.height) } },
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        letters.forEach { c -> Box(Modifier.clickable(null, null, onClickLabel = "Go to $c") { go(starts.getValue(c)) }.fillMaxWidth().padding(vertical = 1.5.dp), contentAlignment = Alignment.Center) { Words("$c", 10.5.sp, weight = FontWeight.Bold, color = Wren.emberText) } }
    }
    at?.let { Box(Modifier.align(Alignment.Center).background(MenuGround, RoundedCornerShape(18.dp)).padding(horizontal = 26.dp, vertical = 14.dp)) { Words("$it", 44.sp, heading = true) } }
}

private val WatchlistSorts = listOf("added" to "Recently added", "title" to "Title", "year" to "Year")

/** The movies and shows saved for later. */
@Composable
fun WatchlistScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val m = metrics()
    @Suppress("UNCHECKED_CAST")
    var items by remember { mutableStateOf(nav.kept["watchlist"] as? List<Item>) }
    var error by remember { mutableStateOf<String?>(null) }
    var sort by remember { mutableStateOf(state.store.string("watchlistSort", "added")) }
    // Saved to the account; what this device last knew shows until the server answers.
    var hideWatched by remember { mutableStateOf(state.store.bool("watchlistHideWatched", true)) }
    LaunchedEffect(state.user?.id) { runCatching { state.api?.prefs() }.getOrNull()?.let { hideWatched = it.hideWatched; state.store.setBool("watchlistHideWatched", it.hideWatched) } }
    LaunchedEffect(state.refreshTick, state.api) {
        try { items = state.api?.watchlist().orEmpty().also { nav.kept["watchlist"] = it }; error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { if (items == null) error = e.message }
    }
    val shown = items?.filter { !hideWatched || !it.isWatched }?.let { l -> when (sort) { "title" -> l.sortedBy { it.title.lowercase() }; "year" -> l.sortedByDescending { it.year ?: 0 }; else -> l } }
    Page("Watchlist", shown?.takeIf { it.isNotEmpty() }?.let { "${it.size} title${if (it.size == 1) "" else "s"}" }) {
        PullDown({ state.refreshTick++ }) {
            LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(26.dp), contentPadding = PaddingValues(top = 4.dp, bottom = 32.dp)) {
                item("chips") {
                    ChipRow {
                        Chip("Hide watched", hideWatched, Icons.Rounded.VisibilityOff) {
                            val v = !hideWatched
                            hideWatched = v
                            state.store.setBool("watchlistHideWatched", v)
                            state.scope.launch { runCatching { state.api?.setHideWatched(v) } }
                        }
                        ChipMenu(Icons.AutoMirrored.Rounded.Sort, WatchlistSorts, sort) { sort = it; state.store.setString("watchlistSort", it) }
                    }
                }
                when {
                    shown == null && error != null -> item { EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, Failed) }
                    shown == null -> item { Loading(Failed) }
                    items.isNullOrEmpty() -> item { EmptyState(Icons.Rounded.BookmarkBorder, "Your watchlist is empty", "Add movies and shows from their pages to find them here.", Failed) }
                    shown.isEmpty() -> item { EmptyState(Icons.Rounded.BookmarkBorder, "You’ve watched everything", "Turn off Hide watched to see it all.", Failed) }
                    else -> listOf("Movies" to false, "TV Shows" to true).forEach { (title, shows) ->
                        val list = shown.ofWatchlist(shows)
                        // A long row starts with the way to all of it.
                        val all = if (WatchlistChoices.leadsToGrid(list.size)) ({ nav.push(Route.WatchlistGrid(shows)) }) else null
                        if (list.isNotEmpty()) item(title) {
                            Shelf(title, "${list.size}", onOpen = all) {
                                if (all != null) item("all") { MoreCard("All $title", "${list.size}", WatchlistChoices.cardPosters(list), m.poster, all) }
                                items(if (all != null) list.take(WatchlistChoices.RowLimit) else list, { it.id }) { PosterCard(it, width = m.poster, onWatchlist = true) }
                            }
                        }
                    }
                }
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
    val scope = rememberCoroutineScope()
    val m = metrics()
    @Suppress("UNCHECKED_CAST")
    var items by remember { mutableStateOf((nav.kept["watchlist"] as? List<Item>)?.ofWatchlist(shows)) }
    var error by remember { mutableStateOf<String?>(null) }
    var genre by rememberSaveable { mutableStateOf<String?>(null) }
    var length by rememberSaveable { mutableStateOf(WatchlistChoices.Length.Any) }
    var sort by rememberSaveable { mutableStateOf(WatchlistChoices.Sort.Newest) }
    var find by rememberSaveable { mutableStateOf("") }
    var picked by rememberSaveable { mutableStateOf<String?>(null) }
    // The same choice as on the watchlist page.
    var hideWatched by remember { mutableStateOf(state.store.bool("watchlistHideWatched", true)) }
    LaunchedEffect(state.refreshTick, state.api) {
        try { items = state.api?.watchlist().orEmpty().also { nav.kept["watchlist"] = it }.ofWatchlist(shows); error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { if (items == null) error = e.message }
    }
    val title = WatchlistChoices.gridTitle(shows)
    val all = items.orEmpty()
    val choices = WatchlistChoices(genre, length, sort, hideWatched, find)
    val shown = remember(all, choices) { choices.shown(all) }
    val grid = rememberLazyGridState()
    Page(title, items?.let { choices.count(shown.size, all, shows) }) {
        PullDown({ state.refreshTick++ }) {
            CardGrid(grid) {
                fullWidth("find") { FindField("Find in $title", find, { find = it }, if (m.compact) Modifier.fillMaxWidth() else Modifier.width(420.dp)) }
                fullWidth("chips") {
                    ChipRow(Modifier.wide(m.gutter)) {
                        Chip("Pick for me", false, Icons.Rounded.Casino) {
                            val it = WatchlistChoices.pick(shown, picked)
                            if (it == null) notices.show("Nothing to pick from") else { picked = it.id; nav.push(Route.Detail(it.id, it)) }
                        }
                        ChipMenu(Icons.Rounded.Category, listOf<Pair<String?, String>>(null to "All genres") + choices.genres(all).map { it.genre to "${it.genre} (${it.count})" }, genre) { genre = it }
                        if (!shows) ChipMenu(Icons.Rounded.Schedule, WatchlistChoices.lengths, length) { length = it }
                        ChipMenu(Icons.AutoMirrored.Rounded.Sort, WatchlistChoices.sorts(shows), sort) { sort = it }
                        if (all.any { it.isWatched }) Chip("Hide watched", hideWatched, Icons.Rounded.VisibilityOff) {
                            val v = !hideWatched
                            hideWatched = v
                            state.store.setBool("watchlistHideWatched", v)
                            state.scope.launch { runCatching { state.api?.setHideWatched(v) } }
                        }
                    }
                }
                when {
                    items == null && error != null -> fullWidth { EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, Failed) }
                    items == null -> fullWidth { Loading(Modifier.fillMaxWidth().padding(top = 120.dp)) }
                    all.isEmpty() -> fullWidth { EmptyState(Icons.Rounded.BookmarkBorder, "No ${if (shows) "shows" else "movies"} on your watchlist", "Add them from their pages to find them here.", Failed) }
                    choices.open(all).isEmpty() -> fullWidth { EmptyState(Icons.Rounded.BookmarkBorder, "You’ve watched everything", "Turn off Hide watched to see it all.", Failed) }
                    shown.isEmpty() -> fullWidth { EmptyState(Icons.Rounded.FilterList, "Nothing matches", "Try fewer filters.", Failed) }
                    else -> items(shown, { it.id }) { PosterCard(it, onWatchlist = true) }
                }
            }
            if (sort == WatchlistChoices.Sort.Title && shown.size > 30) LetterBar(shown) { i -> scope.launch { grid.scrollToItem(i + 2) } }
        }
    }
}

private val CollectionMin: Dp @Composable get() = if (metrics().compact) 280.dp else 230.dp

/** Every collection: lists and charts, then franchises. */
@Composable
fun CollectionsScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    @Suppress("UNCHECKED_CAST")
    var list by remember { mutableStateOf(nav.kept["collections"] as? List<WrenCollection>) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(state.refreshTick, state.api) {
        try { list = state.api?.collections()?.also { nav.kept["collections"] = it }; error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { if (list == null) error = e.message }
    }
    Page("Collections") {
        val l = list
        if (l == null) { if (error != null) EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error) else Loading() }
        else if (l.isEmpty()) EmptyState(Icons.Outlined.CollectionsBookmark, "No collections yet")
        else CardGrid(min = CollectionMin) {
            val (films, lists) = l.partition { it.group == "Franchises" }
            listOf("Lists and charts" to lists, "Franchises" to films).forEach { (name, cs) ->
                if (cs.isEmpty()) return@forEach
                if (lists.isNotEmpty() && films.isNotEmpty()) fullWidth(name) { Words(name, 20.sp, Modifier.padding(top = 6.dp), heading = true) }
                items(cs, { it.id }) { CollectionTile(it) }
            }
        }
    }
}

/** A collection's wide tile: three of its posters fanned over its artwork. */
@Composable
fun CollectionTile(c: WrenCollection, width: Dp? = null) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val shape = RoundedCornerShape(12.dp)
    Press({ nav.push(Route.Collection(c.id, c.name)) }, if (width != null) Modifier.width(width) else Modifier.fillMaxWidth(), shape, label = c.name, ring = false) {
        Column(Modifier.fillMaxWidth()) {
            Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(shape).background(Wren.surfaceHigh).border(1.dp, Color.White.copy(alpha = 0.08f), shape), contentAlignment = Alignment.Center) {
                (c.backdropPath ?: c.posterPath)?.let { RemoteImage(state.api?.imageUrl(it, "w500"), Modifier.fillMaxSize()) }
                Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Wren.background.copy(alpha = 0.35f), Wren.background.copy(alpha = 0.7f)))))
                val posters = c.posters.orEmpty().take(3)
                // The first in the middle, over the other two.
                posters.withIndex().reversed().forEach { (i, p) ->
                    val side = if (posters.size == 1) 0 else intArrayOf(0, -1, 1)[i]
                    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                        androidx.compose.foundation.layout.BoxWithConstraints(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                            RemoteImage(state.api?.imageUrl(p, "w300"), Modifier.offset(x = maxWidth * 0.19f * side, y = if (side == 0) 0.dp else 6.dp).rotate(7f * side)
                                .width(maxWidth * if (side == 0) 0.25f else 0.22f).aspectRatio(2f / 3f).shadow(8.dp, RoundedCornerShape(6.dp)).clip(RoundedCornerShape(6.dp)), ground = Wren.surfaceHigh)
                        }
                    }
                }
                if (c.active == false) CardTag("Out of season", Modifier.align(Alignment.TopStart).padding(9.dp), quiet = true)
            }
            Words(c.name, 15.sp, Modifier.padding(top = 7.dp), weight = FontWeight.Medium, lines = 1)
            c.itemCount?.takeIf { it > 0 }?.let { Words("$it title${if (it == 1) "" else "s"}", 13.sp, color = Wren.secondary) }
        }
    }
}

private val CollectionSorts = listOf("" to "Collection order", "title" to "Title", "year" to "Newest", "year_asc" to "Oldest", "rating" to "Top rated", "added" to "Recently added")

/** A collection under its artwork, loaded a page at a time as it scrolls. */
@Composable
fun CollectionScreen(id: String, name: String) {
    val state = LocalAppState.current
    val m = metrics()
    val acts = rememberActs()
    val scope = rememberCoroutineScope()
    var sort by rememberSaveable { mutableStateOf("") }
    var opening by remember { mutableStateOf(false) }
    val pager = remember(id, sort) { CollectionPager.of(id, sort) }
    val api = state.api
    LaunchedEffect(pager, state.refreshTick, api) { api?.let { pager.start(it, state.scope, state.refreshTick) } }
    val grid = rememberLazyGridState()
    LaunchedEffect(pager, api) {
        snapshotFlow { grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1 }.collect { last -> if (last >= 0 && api != null) pager.near(last, api, state.scope) }
    }
    val c = pager.collection
    val entries = pager.entries
    val playable = entries.filter { !it.coming && (it.item != null || state.canStream) }
    GridArtwork(grid)
    fun start(t: TitleView) { scope.launch { opening = true; acts.play(t); opening = false } }
    Box(Modifier.fillMaxSize()) {
        CardGrid(grid, top = 0.dp) {
            fullWidth("hero") {
                HeroBox(c?.backdropPath ?: entries.firstOrNull { it.backdropPath != null }?.backdropPath, Modifier.wide(m.gutter), small = true) {
                    Eyebrow(c?.group?.removeSuffix("s") ?: "Collection")
                    Words(c?.name ?: name, m.heroTitle.sp, heading = true, lines = 3, align = heroAlign())
                    listOfNotNull(pager.countLabel.ifEmpty { null }, c?.kindLabel).joinToString(" · ").takeIf { it.isNotEmpty() }?.let { Words(it, 15.sp, Modifier.padding(top = 10.dp), color = Wren.cream.copy(alpha = 0.8f), align = heroAlign()) }
                    c?.description?.takeIf { it.isNotEmpty() }?.let { Words(it, 15.sp, Modifier.padding(top = 8.dp), color = Wren.cream.copy(alpha = 0.86f), lines = 3, align = heroAlign()) }
                    c?.syncError?.takeIf { it.isNotEmpty() && state.isAdmin }?.let { Words(it, 13.sp, Modifier.padding(top = 8.dp), color = Wren.warn, lines = 3, align = heroAlign()) }
                    if (playable.isNotEmpty()) Row(Modifier.padding(top = 16.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        PlayButton("Play first", { start(playable.first()) }, busy = opening)
                        GlassButton("Shuffle", { start(playable.random()) }, Icons.Rounded.Shuffle)
                    }
                }
            }
            if (entries.size > 1 || sort.isNotEmpty()) fullWidth("sort") { Row { ChipMenu(Icons.AutoMirrored.Rounded.Sort, CollectionSorts, sort) { sort = it } } }
            items(entries.size, { entries[it].id }) { i -> TitleCard(entries[i]) }
            when {
                entries.isEmpty() && pager.error != null -> fullWidth { EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", pager.error, Failed) }
                pager.error != null && api != null -> fullWidth { Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) { Capsule("Load the rest", { pager.retry(api, state.scope) }) } }
                !pager.done -> fullWidth { Loading(Modifier.fillMaxWidth().padding(top = if (entries.isEmpty()) 60.dp else 0.dp, bottom = 24.dp)) }
                entries.isEmpty() -> fullWidth { EmptyState(Icons.Outlined.CollectionsBookmark, "Nothing in this collection yet", null, Failed) }
            }
        }
        FloatingBack()
    }
}

/** Lets the menu stay clear over the artwork at the top of a grid. */
@Composable
private fun GridArtwork(grid: LazyGridState) {
    val scroll = LocalPageScroll.current
    val far = with(androidx.compose.ui.platform.LocalDensity.current) { 220.dp.toPx() }
    val solid = remember(grid) { androidx.compose.runtime.derivedStateOf { grid.firstVisibleItemIndex > 0 || grid.firstVisibleItemScrollOffset > far } }
    androidx.compose.runtime.DisposableEffect(solid) { scroll.pages += solid; onDispose { scroll.pages -= solid } }
}

/** A genre's artwork with its name over it. */
@Composable
private fun GenreTile(g: GenreCount, libraryId: String?) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val shape = RoundedCornerShape(12.dp)
    Press({ nav.push(Route.Genre(g.genre, libraryId)) }, Modifier.fillMaxWidth(), shape, label = g.genre, ring = false) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(shape).background(Wren.surfaceHigh), contentAlignment = Alignment.Center) {
            RemoteImage(state.api?.imageUrl(g.backdropPath, "w500"), Modifier.fillMaxSize())
            Box(Modifier.fillMaxSize().background(Wren.background.copy(alpha = 0.5f)))
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Words(g.genre, 16.sp, heading = true, lines = 1)
                Words("${g.count} title${if (g.count == 1) "" else "s"}", 12.5.sp, color = Wren.cream.copy(alpha = 0.75f))
            }
        }
    }
}

@Composable
fun GenreScreen(genre: String, libraryId: String?) {
    val state = LocalAppState.current
    var sort by rememberSaveable { mutableStateOf("title") }
    var items by remember { mutableStateOf<List<Item>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(genre, libraryId, sort, state.refreshTick, state.api) {
        try { items = state.api?.genreItems(genre, libraryId, sort = sort)?.items; error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { if (items == null) error = e.message }
    }
    val l = items
    Page(genre, l?.let { "${it.size} title${if (it.size == 1) "" else "s"}" }) {
        if (l == null) { if (error != null) EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error) else Loading() }
        else CardGrid {
            fullWidth("sort") { Row { ChipMenu(Icons.AutoMirrored.Rounded.Sort, SortOptions, sort) { sort = it } } }
            items(l, { it.id }) { PosterCard(it) }
            if (l.isEmpty()) fullWidth { EmptyState(Icons.Outlined.Movie, "Nothing here", null, Failed) }
        }
    }
}

/** Opens a title the server doesn't have yet: adds it to the streaming library, then shows it. */
@Composable
fun StreamTitleScreen(r: Route.StreamTitle) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val key = "stream:${r.mediaType}:${r.tmdbId}"
    var item by remember { mutableStateOf(nav.kept[key] as? Item) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(r) {
        if (item != null) return@LaunchedEffect
        try {
            item = state.api?.addStreamTitle(r.tmdbId, r.mediaType)?.also { nav.kept[key] = it }
            state.reloadLibraries()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message
        }
    }
    val i = item
    if (i != null) return DetailScreen(i.id, i)
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        if (error != null) EmptyState(Icons.Rounded.WarningAmber, "Couldn’t open ${r.title}", error, Modifier.fillMaxWidth())
        else Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(16.dp)) {
            com.wrentv.tv.ui.WrenSpinner()
            Words("Opening ${r.title}…", 15.sp, color = Wren.secondary)
        }
        FloatingBack()
    }
}
