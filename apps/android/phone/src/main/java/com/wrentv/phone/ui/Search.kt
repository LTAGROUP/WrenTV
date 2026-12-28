package com.wrentv.phone.ui

import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandHorizontally
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkHorizontally
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Cancel
import androidx.compose.material.icons.rounded.History
import androidx.compose.material.icons.rounded.Search
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WrenCollection
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay

/**
 * The search bar floating over the top of a phone's first pages, with whoever
 * is watching beside it. Typing shows the results over the page, which stays
 * as it was underneath; the arrow goes back to it.
 */
@Composable
fun BoxScope.HomeSearchBar() {
    if (LocalTopMenu.current) return
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val focusManager = LocalFocusManager.current
    // Kept while a result is open, so Back from it shows the results again.
    var query by rememberSaveable { mutableStateOf("") }
    var seen by rememberSaveable { mutableIntStateOf(nav.reselected) }
    var focused by remember { mutableStateOf(false) }
    val focus = remember { FocusRequester() }
    fun close() {
        query = ""
        focusManager.clearFocus()
    }
    LaunchedEffect(nav.reselected) {
        if (nav.reselected != seen) close()
        seen = nav.reselected
    }
    val q = query.trim()
    val open = focused || query.isNotEmpty()
    BackHandler(open && nav.playing == null && nav.live == null) { close() }
    // One letter finds nothing, so the page stays until there are two.
    AnimatedVisibility(q.length >= 2, enter = fadeIn(), exit = fadeOut()) {
        // Takes the touches too, or they'd reach the page underneath.
        Box(Modifier.fillMaxSize().background(Wren.background).pointerInput(Unit) { detectTapGestures { focusManager.clearFocus() } }) {
            SearchResults(q, Modifier.statusBarsPadding().padding(top = 58.dp).imePadding())
        }
    }
    TopShade(118.dp)
    if (open && q.length < 2) Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.5f)).pointerInput(Unit) { detectTapGestures { close() } })
    Column(Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(horizontal = 16.dp, vertical = 6.dp).widthIn(max = 620.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            AnimatedVisibility(open, enter = fadeIn() + expandHorizontally(), exit = fadeOut() + shrinkHorizontally()) {
                RoundButton(Icons.AutoMirrored.Rounded.ArrowBack, "Close search", { close() }, Modifier.padding(end = 10.dp), solid = true)
            }
            Row(
                Modifier.weight(1f).height(44.dp).clip(CircleShape).background(Wren.surfaceHigh.copy(alpha = if (open) 1f else 0.84f)).border(1.dp, Color.White.copy(alpha = 0.09f), CircleShape)
                    .clickable(null, null) { focus.requestFocus() }.padding(start = 14.dp, end = 3.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp),
            ) {
                Symbol(Icons.Rounded.Search, 21.dp, Wren.cream.copy(alpha = 0.8f))
                PlainField(query, { query = it }, "Search movies and shows", Modifier.weight(1f).focusRequester(focus).onFocusChanged { focused = it.isFocused }) { focusManager.clearFocus() }
                if (query.isNotEmpty()) RoundButton(Icons.Rounded.Cancel, "Clear", { query = ""; focus.requestFocus() }, size = 38.dp, filled = false)
            }
            Box(Modifier.padding(start = 10.dp)) { AccountButton() }
        }
        val recent = if (focused && query.isEmpty()) state.recentSearches.take(5) else emptyList()
        if (recent.isNotEmpty()) Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(18.dp)).background(MenuGround).border(1.dp, Color.White.copy(alpha = 0.09f), RoundedCornerShape(18.dp)).padding(8.dp)) {
            recent.forEach { r -> MenuRow(r, { query = r; focusManager.clearFocus() }, icon = Icons.Rounded.History) }
        }
    }
}

/** What a search found: collections, then movies and shows, then episodes. */
@Composable
fun SearchResults(query: String, modifier: Modifier = Modifier) {
    val state = LocalAppState.current
    val m = metrics()
    var results by remember { mutableStateOf<List<Item>>(emptyList()) }
    var more by remember { mutableStateOf<List<TitleView>>(emptyList()) }
    var collections by remember { mutableStateOf<List<WrenCollection>>(emptyList()) }
    var searched by rememberSaveable { mutableStateOf("") }
    LaunchedEffect(query) {
        if (query.length < 2) { results = emptyList(); more = emptyList(); collections = emptyList(); searched = ""; return@LaunchedEffect }
        if (results.isNotEmpty() || searched != query) delay(300)
        val api = state.api ?: return@LaunchedEffect
        coroutineScope {
            val lib = async { runCatching { api.search(query) }.getOrNull().orEmpty() }
            val tmdb = async { runCatching { api.discoverSearch(query) }.getOrNull()?.items.orEmpty() }
            val colls = async { runCatching { api.searchCollections(query) }.getOrNull().orEmpty() }
            val found = lib.await()
            val titles = tmdb.await()
            collections = colls.await()
            // What's on the server that TMDB didn't return (episodes, home videos) stays first.
            val ids = found.map { it.id }.toSet()
            results = found + titles.mapNotNull { it.item }.filter { it.id !in ids }
            more = titles.filter { it.item == null }
        }
        searched = query
        state.rememberSearch(query)
    }
    val titles = results.filter { it.kind != "episode" }
    val episodes = results.filter { it.kind == "episode" }
    Box(modifier.fillMaxSize()) {
        if (searched != query && results.isEmpty() && more.isEmpty()) { if (query.length >= 2) Loading(); return@Box }
        CardGrid(top = 12.dp) {
            if (collections.isNotEmpty()) fullWidth("collections") {
                Heading("Collections")
                Edge { LazyRow(contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = m.gutter), horizontalArrangement = Arrangement.spacedBy(m.cardSpacing)) {
                    items(collections, { it.id }) { CollectionTile(it, if (m.compact) 200.dp else 250.dp) }
                } }
            }
            // When streaming everything plays, so it's one list.
            if (titles.isNotEmpty() || (state.canStream && more.isNotEmpty())) {
                fullWidth("titles") { Heading(if (state.canStream || more.isEmpty()) "Movies and shows" else "On this server") }
                titles.forEach { i -> item(i.id) { PosterCard(i) } }
                if (state.canStream) more.forEach { t -> item(t.id) { TitleCard(t) } }
            }
            if (!state.canStream && more.isNotEmpty()) {
                fullWidth("not here") { Heading("Not on this server") }
                more.forEach { t -> item(t.id) { TitleCard(t) } }
            }
            if (episodes.isNotEmpty()) fullWidth("episodes") {
                Heading("Episodes")
                Edge { LazyRow(contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = m.gutter), horizontalArrangement = Arrangement.spacedBy(m.cardSpacing)) { items(episodes, { it.id }) { EpisodeResult(it) } } }
            }
            if (searched == query && results.isEmpty() && more.isEmpty() && collections.isEmpty()) fullWidth("none") { EmptyState(Icons.Rounded.Search, "No results for “$query”", "Check the spelling or try a new search.") }
        }
    }
}

@Composable
private fun Heading(text: String) = Words(text, 20.sp, Modifier.padding(bottom = 2.dp), heading = true)

/** Out to the sides of the screen, past a grid's margins. */
@Composable
private fun Edge(content: @Composable () -> Unit) {
    val gutter = metrics().gutter
    Box(Modifier.padding(top = 12.dp).then(Modifier.wide(gutter))) { content() }
}
