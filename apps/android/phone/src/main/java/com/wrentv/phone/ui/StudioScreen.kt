package com.wrentv.phone.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.ui.Words
import kotlinx.coroutines.CancellationException
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import com.wrentv.tv.data.Company
import com.wrentv.tv.data.Studio
import com.wrentv.tv.data.StudioRow
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WrenTVApi
import com.wrentv.tv.ui.Press

/** The studios behind a title, as logo tiles that open each studio's page. */
@Composable
fun StudioTiles(studios: List<Studio>) {
    val nav = LocalNavigator.current
    Shelf("Studios") {
        items(studios.distinctBy { it.id }, { it.id }) { s -> Press({ nav.push(Route.Studio(s.id, s.name)) }, shape = RoundedCornerShape(12.dp), label = s.name, ring = false) { StudioLogo(s, 150.dp) } }
    }
}

/** A studio's logo on a light tile, or its name where there's no logo. */
@Composable
fun StudioLogo(studio: Studio, width: Dp, modifier: Modifier = Modifier) {
    val api = LocalAppState.current.api
    Box(modifier.size(width, width / 2).clip(RoundedCornerShape(12.dp)).background(Color(0xFFF1EDE4)), contentAlignment = Alignment.Center) {
        var broken by remember(studio.logoPath) { mutableStateOf(false) }
        if (studio.logoPath != null && !broken) coil3.compose.AsyncImage(api?.imageUrl(studio.logoPath, "w300"), studio.name, Modifier.fillMaxSize().padding(width * 0.14f), contentScale = ContentScale.Fit, onError = { broken = true })
        else Words(studio.name, 14.sp, Modifier.padding(8.dp), color = Wren.ink, weight = FontWeight.SemiBold, align = TextAlign.Center, lines = 2)
    }
}

/** A studio over its artwork, then its movies and shows. Each shelf loads more as it nears its end. */
@Composable
fun StudioScreen(id: Int, name: String) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val m = metrics()
    var company by remember(id) { mutableStateOf(nav.kept["studio:$id"] as? Company) }
    var error by remember(id) { mutableStateOf<String?>(null) }
    LaunchedEffect(id, state.api) {
        if (company != null) return@LaunchedEffect
        try { company = state.api?.company(id)?.also { nav.kept["studio:$id"] = it }; error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message }
    }
    val c = company
    val list = rememberLazyListState()
    ArtworkPage(list)
    Box(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.fillMaxSize(), list, verticalArrangement = Arrangement.spacedBy(28.dp), contentPadding = PaddingValues(bottom = 28.dp)) {
            item("header") {
                HeroBox(c?.backdropPath, small = true) {
                    StudioLogo(Studio(id, c?.name?.ifBlank { null } ?: name, c?.logoPath), 170.dp, Modifier.padding(bottom = 18.dp))
                    Eyebrow("Studio")
                    Words(c?.name ?: name, m.heroTitle.sp, heading = true, lines = 2, align = heroAlign())
                    listOfNotNull(c?.headquarters, c?.originCountry).filter { it.isNotBlank() }.takeIf { it.isNotEmpty() }?.let { Words(it.joinToString(" · "), 14.sp, Modifier.padding(top = 8.dp), color = Wren.cream.copy(alpha = 0.8f), align = heroAlign()) }
                    c?.description?.takeIf { it.isNotBlank() }?.let { Words(it, 15.sp, Modifier.padding(top = 10.dp), color = Wren.cream.copy(alpha = 0.86f), lines = 4, align = heroAlign()) }
                }
            }
            val pad = Modifier.fillMaxWidth().padding(top = 40.dp)
            when {
                c != null -> {
                    items(c.rows, { it.id }) { r -> StudioShelf(id, r) }
                    if (c.rows.isEmpty()) item { EmptyState(Icons.Outlined.Movie, "No movies or shows listed", null, pad) }
                }
                error != null -> item { EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, pad) }
                else -> item { Loading(pad) }
            }
        }
        FloatingBack()
    }
}

/** A shelf's titles so far. */
private class ShelfPages(first: StudioRow) {
    val items = mutableStateListOf<TitleView>().apply { addAll(first.items.distinctBy { it.id }) }
    var page by mutableIntStateOf(1)
    var total by mutableIntStateOf(first.totalPages)
    var loading by mutableStateOf(false)

    suspend fun more(api: WrenTVApi, studio: Int, row: StudioRow) {
        if (loading || page >= total) return
        loading = true
        try {
            val res = api.catalog(row.mediaType, row.sort, null, page + 1, company = studio)
            val have = items.mapTo(HashSet()) { it.id }
            items += res.items.filter { have.add(it.id) }
            page = res.page
            total = res.totalPages
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // Tried again when the shelf next moves.
        } finally {
            loading = false
        }
    }
}

@Composable
private fun StudioShelf(studio: Int, row: StudioRow) {
    val api = LocalAppState.current.api
    val nav = LocalNavigator.current
    val m = metrics()
    val key = "studio:$studio:${row.id}"
    val pages = remember(key) { (nav.kept[key] as? ShelfPages) ?: ShelfPages(row).also { nav.kept[key] = it } }
    val shelf = rememberLazyListState()
    // A couple of screenfuls before the end, the next page comes in.
    LaunchedEffect(pages) {
        snapshotFlow { (shelf.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) to pages.items.size }
            .collect { (last, size) -> if (api != null && last >= size - 12) pages.more(api, studio, row) }
    }
    Shelf(row.title, state = shelf) {
        items(pages.items, { it.id }) { TitleCard(it, width = m.poster) }
    }
}
