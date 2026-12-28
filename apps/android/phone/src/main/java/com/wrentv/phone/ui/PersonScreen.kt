package com.wrentv.phone.ui

import com.wrentv.tv.data.roleLine
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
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
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.Person
import com.wrentv.tv.ui.LinkWords
import com.wrentv.tv.ui.Words
import kotlinx.coroutines.CancellationException

/** An actor or crew member: photo, details and biography, then rows of what they're in with the role under each title. */
@Composable
fun PersonScreen(id: Int, name: String) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val m = metrics()
    val uri = LocalUriHandler.current
    var person by remember(id) { mutableStateOf(nav.kept["person:$id"] as? Person) }
    var error by remember(id) { mutableStateOf<String?>(null) }
    var bioOpen by rememberSaveable(id) { mutableStateOf(false) }
    LaunchedEffect(id, state.api) {
        try { person = state.api?.person(id)?.also { nav.kept["person:$id"] = it }; error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { if (person == null) error = e.message }
    }
    val p = person
    val list = rememberLazyListState()
    ArtworkPage(list)
    Box(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.fillMaxSize(), list, verticalArrangement = Arrangement.spacedBy(28.dp), contentPadding = PaddingValues(bottom = 28.dp)) {
            item("header") {
                HeroBox(p?.backdropPath, small = true) {
                    Face(state.api?.imageUrl(p?.profilePath, "w500"), p?.name ?: name, 116.dp)
                    p?.knownFor?.takeIf { it.isNotEmpty() }?.let { Box(Modifier.padding(top = 18.dp)) { Eyebrow(it) } }
                    Words(p?.name ?: name, m.heroTitle.sp, Modifier.padding(top = if (p?.knownFor.isNullOrEmpty()) 16.dp else 0.dp), heading = true, lines = 2, align = heroAlign())
                    p?.facts?.forEachIndexed { i, f -> Words(f, 14.sp, Modifier.padding(top = if (i == 0) 8.dp else 2.dp), color = Wren.cream.copy(alpha = 0.8f), align = heroAlign()) }
                    p?.biography?.takeIf { it.isNotBlank() }?.let { bio ->
                        Words(bio, 15.sp, Modifier.padding(top = 12.dp).clickable(null, null) { bioOpen = !bioOpen }, color = Wren.cream.copy(alpha = 0.86f), lines = if (bioOpen) Int.MAX_VALUE else 4, align = heroAlign())
                    }
                    if (p != null) Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                        if (!p.biography.isNullOrBlank()) LinkWords(if (bioOpen) "Less" else "More", { bioOpen = !bioOpen })
                        p.imdbId?.let { imdb -> LinkWords("IMDb", { runCatching { uri.openUri("https://www.imdb.com/name/$imdb/") } }) }
                        LinkWords("TMDB", { runCatching { uri.openUri("https://www.themoviedb.org/person/$id") } })
                    }
                }
            }
            val pad = Modifier.fillMaxWidth().padding(top = 40.dp)
            when {
                p != null -> {
                    items(p.rows, { it.title }) { r -> Shelf(r.title, "${r.credits.size}") { items(r.credits.distinctBy { it.id }, { it.id }) { TitleCard(it, width = m.poster, detail = it.roleLine) } } }
                    if (p.rows.isEmpty()) item { EmptyState(Icons.Outlined.Movie, "No movies or shows listed", null, pad) }
                }
                error != null -> item { EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, pad) }
                else -> item { Loading(pad) }
            }
        }
        FloatingBack()
    }
}
