package com.wrentv.phone.ui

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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Movie
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import com.wrentv.tv.data.DiscoverHome
import com.wrentv.tv.data.HomeResponse
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.TrendingResponse
import com.wrentv.tv.data.WrenTVException
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.SerializationException

// Home on servers from before layouts: everything on TMDB when the server
// streams, otherwise what's in the libraries.

@Composable
fun HomeScreen() {
    val state = LocalAppState.current
    var unsupported by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxSize()) {
        if (state.canStream && !unsupported) DiscoverHomeScreen { unsupported = true } else LibraryHomeScreen()
        HomeSearchBar()
    }
}

/** A page of rows under artwork, for the first pages. */
@Composable
private fun Rows(refresh: () -> Unit, rows: LazyListScope.() -> Unit) {
    val list = rememberLazyListState()
    ArtworkPage(list)
    PullDown(refresh) { LazyColumn(Modifier.fillMaxSize(), list, verticalArrangement = Arrangement.spacedBy(28.dp), contentPadding = PaddingValues(bottom = 24.dp), content = rows) }
}

@Composable
private fun DiscoverHomeScreen(unsupported: () -> Unit) {
    val state = LocalAppState.current
    val m = metrics()
    var home by remember { mutableStateOf<DiscoverHome?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(state.refreshTick, state.api) {
        try {
            home = state.api?.discoverHome()
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: WrenTVException) {
            if (e.status == 404) unsupported() else if (home == null) error = e.message
        } catch (e: SerializationException) {
            unsupported()
        } catch (e: Exception) {
            if (home == null) error = e.message
        }
    }
    val h = home
    Rows({ state.refreshTick++ }) {
        if (h == null) {
            item { if (error != null) EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, Modifier.fillMaxWidth().padding(top = 200.dp)) else Loading(Modifier.fillMaxWidth().padding(top = 300.dp)) }
            return@Rows
        }
        item { if (h.hero.isNotEmpty()) RotatingHero(h.hero.map { it.heroEntry() }, "Trending this week") else Spacer(Modifier.height(110.dp)) }
        continuing(h.continueWatching)
        watchlist(h.watchlist)
        h.rows.forEachIndexed { i, row ->
            if (i == 1) posters("Recently Watched", h.recentlyWatched)
            item(row.id) { Shelf(row.title) { itemsIndexed(row.items, { _, v -> v.id }) { n, v -> TitleCard(v, width = m.poster, rank = if (row.id == "trending" && n < 10) n + 1 else null) } } }
        }
        if (h.rows.size < 2) posters("Recently Watched", h.recentlyWatched)
        if (!h.enabled) item {
            EmptyState(Icons.Rounded.AutoAwesome, "Discovery needs TMDB", if (state.isAdmin) "Add a TMDB API key in the server’s web console." else "The server owner hasn’t set up TMDB yet.")
        } else if (h.rows.isEmpty()) item { EmptyState(Icons.Rounded.WifiOff, "Nothing to show", "TMDB didn’t answer. Try again in a moment.") }
    }
}

private fun LazyListScope.continuing(items: List<Item>) {
    if (items.isNotEmpty()) item("continue") { val m = metrics(); Shelf("Continue Watching") { items(items, { it.id }) { LandscapeCard(it, m.landscape, continuing = true) } } }
}

private fun LazyListScope.watchlist(items: List<Item>?) {
    if (!items.isNullOrEmpty()) item("watchlist") { val m = metrics(); Shelf("My Watchlist") { items(items, { it.id }) { PosterCard(it, width = m.poster, onWatchlist = true) } } }
}

private fun LazyListScope.posters(title: String, items: List<Item>, key: String = title) {
    if (items.isNotEmpty()) item(key) { val m = metrics(); Shelf(title) { items(items, { it.id }) { PosterCard(it, width = m.poster) } } }
}

@Composable
private fun LibraryHomeScreen() {
    val state = LocalAppState.current
    val m = metrics()
    var home by remember { mutableStateOf<HomeResponse?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var trending by remember { mutableStateOf<TrendingResponse?>(null) }
    LaunchedEffect(state.refreshTick, state.api) {
        try { home = state.api?.home(); error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { if (home == null) error = e.message }
    }
    LaunchedEffect(state.api) { trending = runCatching { state.api?.trending() }.getOrNull() ?: TrendingResponse() }
    val h = home
    Rows({ state.refreshTick++ }) {
        if (h == null) {
            item { if (error != null) EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, Modifier.fillMaxWidth().padding(top = 200.dp)) else Loading(Modifier.fillMaxWidth().padding(top = 300.dp)) }
            return@Rows
        }
        val picks = featured(h)
        item { if (picks.isEmpty()) Spacer(Modifier.height(110.dp)) else RotatingHero(picks.map { it.heroEntry() }, "In your library") }
        continuing(h.continueWatching)
        watchlist(h.watchlist)
        item("trending") {
            val t = trending
            if (t == null) SkeletonShelf("Trending This Week")
            else if (t.enabled && t.items.isNotEmpty()) Shelf("Trending This Week", "${t.items.count { it.item != null }} in your library") { itemsIndexed(t.items, { _, v -> v.id }) { i, v -> TitleCard(v, width = m.poster, rank = i + 1) } }
        }
        h.collections.orEmpty().forEach { posters(it.collection.name, it.items, "c" + it.collection.id) }
        h.recentlyAdded.forEach { posters("Recently Added in ${it.library.name}", it.items, "r" + it.library.id) }
        h.topRated?.takeIf { it.size >= 4 }?.let { posters("Top Rated in Your Library", it) }
        h.genres.orEmpty().forEach { posters(it.genre, it.items, "g" + it.genre) }
        if (h.continueWatching.isEmpty() && h.recentlyAdded.isEmpty() && h.watchlist.isNullOrEmpty()) item {
            EmptyState(Icons.Rounded.Movie, "Nothing here yet", if (state.isAdmin) "Add a library in the server’s web console." else "Ask the server owner to share a library.")
        }
    }
}

/** Well-rated and new titles with artwork, a different set each hour. */
private fun featured(home: HomeResponse): List<Item> {
    val seen = HashSet<String>()
    val pool = (home.topRated.orEmpty() + home.recentlyAdded.flatMap { it.items }).filter { it.backdropPath != null && seen.add(it.id) }
    if (pool.isEmpty()) return emptyList()
    val start = (System.currentTimeMillis() / 3_600_000 % pool.size).toInt()
    return (0 until minOf(6, pool.size)).map { pool[(start + it * 3) % pool.size] }.distinctBy { it.id }
}

/** A row that's still loading. */
@Composable
fun SkeletonShelf(title: String) {
    val m = metrics()
    Column {
        ShelfTitle(title)
        Row(Modifier.padding(horizontal = m.gutter), horizontalArrangement = Arrangement.spacedBy(m.cardSpacing)) {
            repeat(3) { Box(Modifier.width(m.poster).aspectRatio(2f / 3f).clip(RoundedCornerShape(10.dp)).background(Wren.cream.copy(alpha = 0.06f))) }
        }
    }
}
