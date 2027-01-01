package com.wrentv.phone.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.BookmarkRemove
import androidx.compose.material.icons.rounded.CheckCircleOutline
import androidx.compose.material.icons.rounded.CollectionsBookmark
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.DownloadForOffline
import androidx.compose.material.icons.rounded.HighlightOff
import androidx.compose.material.icons.rounded.LiveTv
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.RadioButtonUnchecked
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Replay
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WrenCollection
import com.wrentv.tv.data.WrenTVException
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.playTarget
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/** What the pages, menus and heroes can all do to a title. */
class Acts(private val state: AppState, private val nav: Navigator, private val say: (String?) -> Unit) {
    private fun act(block: suspend () -> Unit) {
        // In the app's scope: the menu that asked is gone by now.
        state.scope.launch {
            try { block() } catch (e: CancellationException) { throw e } catch (e: Exception) { say(e.message) }
        }
    }

    fun open(i: Item) = nav.push(Route.Detail(i.id, i))
    fun open(t: TitleView) {
        val i = t.item
        when {
            i != null -> open(i)
            state.canStream -> nav.push(Route.StreamTitle(t.tmdbId, t.mediaType, t.title))
            else -> say("${t.title} isn’t on this server")
        }
    }

    /** Plays a title whatever it is: a movie, a show's next episode, or one the server only has the listing of, which is added first. */
    suspend fun play(t: TitleView) {
        t.item?.let { return play(it) }
        if (!state.canStream) return
        try {
            state.api?.addStreamTitle(t.tmdbId, t.mediaType)?.let { play(it) }
        } catch (e: CancellationException) { throw e } catch (e: Exception) { say(e.message) }
    }

    suspend fun play(i: Item) {
        if (i.isPlayable) return nav.play(i.playTarget())
        try {
            val next = state.api?.item(i.id)?.nextEpisode ?: return say("There’s no episode to play yet")
            nav.play(next.playTarget(i.title))
        } catch (e: CancellationException) { throw e } catch (e: Exception) { say(e.message) }
    }

    fun watched(i: Item, on: Boolean) = act {
        state.api?.setWatched(i.id, on)
        say(if (on) "Marked as watched" else "Marked as unwatched")
        state.refreshTick++
    }

    fun watchlist(i: Item, on: Boolean) = act {
        state.api?.setWatchlist(i.id, on)
        say(if (on) "Added to your watchlist" else "Removed from your watchlist")
        state.refreshTick++
    }

    fun watchlist(t: TitleView) = act {
        val api = state.api ?: return@act
        val i = t.item ?: api.addStreamTitle(t.tmdbId, t.mediaType)
        api.setWatchlist(i.id, true)
        say("Added to your watchlist")
        state.refreshTick++
    }

    fun download(i: Item, show: Item? = null, fileId: String? = null) {
        state.downloads.add(i, show, fileId, state.server?.name.orEmpty())
        say("Downloading ${if (i.kind == "episode") i.episodeLabel else i.title}")
    }

    /** Asks the server to look for more versions. The title's page shows them as they come. */
    fun findVersions(i: Item) = act {
        state.api?.findVersions(i.id)
        say("Looking for new versions of ${i.showTitle ?: i.title}…")
        state.refreshTick++
    }

    fun stopContinuing(i: Item) = act {
        try {
            state.api?.hideFromContinue(i.id)
            say("Removed from Continue Watching")
            state.refreshTick++
        } catch (e: WrenTVException) {
            if (e.status == 404 || e.status == 405) say("Your Wren TV server needs an update for this") else throw e
        }
    }
}

@Composable
fun rememberActs(): Acts {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val notices = LocalNotices.current
    return remember(state, nav, notices) { Acts(state, nav, notices::show) }
}

/** What holding a finger on any movie, show or episode offers. */
@Composable
fun ItemMenu(item: Item, onWatchlist: Boolean = false, continuing: Boolean = false) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val acts = rememberActs()
    // Whether it's on the watchlist, once the server has said.
    var listed by remember(item.id) { mutableStateOf(onWatchlist) }
    LaunchedEffect(item.id) {
        if (!onWatchlist && (item.kind == "movie" || item.kind == "show")) runCatching { state.api?.item(item.id)?.onWatchlist }.getOrNull()?.let { listed = it }
    }
    MenuHeading(if (item.kind == "episode") listOfNotNull(item.showTitle, item.episodeLabel).joinToString(" · ") else item.displayTitle)
    val at = item.progress?.position?.takeIf { item.inProgress }
    if (item.isPlayable) {
        MenuRow(if (at != null) "Resume from ${formatClock(at)}" else "Play", { nav.play(item.playTarget()) }, icon = Icons.Rounded.PlayArrow)
        if (at != null) MenuRow("Start over", { nav.play(item.playTarget(fromStart = true)) }, icon = Icons.Rounded.Replay)
        MenuDivider()
    }
    MenuRow("Open details", { acts.open(item) }, icon = Icons.Outlined.Info)
    if (item.kind == "episode") item.showId?.let { id -> MenuRow("Go to show", { nav.push(Route.Detail(id)) }, icon = Icons.Rounded.LiveTv) }
    MenuDivider()
    if (!item.isFinished) MenuRow("Mark as watched", { acts.watched(item, true) }, icon = Icons.Rounded.CheckCircleOutline)
    // Part way through counts too: unwatching clears where it left off.
    if (item.isWatched || (item.progress?.position ?: 0.0) > 0) MenuRow("Mark as unwatched", { acts.watched(item, false) }, icon = Icons.Rounded.RadioButtonUnchecked)
    if (item.kind == "movie" || item.kind == "show") {
        MenuRow(if (listed) "Remove from watchlist" else "Add to watchlist", { acts.watchlist(item, !listed) }, icon = if (listed) Icons.Rounded.BookmarkRemove else Icons.Rounded.BookmarkBorder)
        if (state.isAdmin) MenuRow("Add to collection…", { nav.collecting = item }, icon = Icons.Rounded.Add)
    }
    if (item.isPlayable && state.limits?.canDownload == true) {
        val x = state.downloads.item(item.id)
        if (x != null) MenuRow("Remove download", { state.downloads.remove(x.id) }, icon = Icons.Rounded.DeleteOutline)
        else MenuRow("Download", { acts.download(item) }, icon = Icons.Rounded.DownloadForOffline)
    }
    if (state.canStream && item.kind != "season") {
        MenuDivider()
        MenuRow(if (item.kind == "show") "Look for new episodes and versions" else "Look for new versions", { acts.findVersions(item) }, icon = Icons.Rounded.Refresh)
    }
    if (continuing) {
        MenuDivider()
        MenuRow("Remove from Continue Watching", { acts.stopContinuing(item) }, icon = Icons.Rounded.HighlightOff, danger = true)
    }
}

/** The same for a title the server doesn't have yet, which streaming adds. */
@Composable
fun TitleMenu(t: TitleView) {
    val state = LocalAppState.current
    val acts = rememberActs()
    MenuHeading(t.title)
    MenuRow("Open details", { acts.open(t) }, icon = Icons.Outlined.Info)
    if (state.canStream) MenuRow("Add to watchlist", { acts.watchlist(t) }, icon = Icons.Rounded.BookmarkBorder)
}

/** Puts a movie or show in one of the hand-picked collections, or takes it out. */
@Composable
fun CollectSheet(item: Item, close: () -> Unit) = Sheet(close, "Add to collection") {
    val state = LocalAppState.current
    var collections by remember { mutableStateOf<List<WrenCollection>?>(null) }
    var inside by remember { mutableStateOf<Set<String>>(emptySet()) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(item.id) {
        try {
            inside = state.api?.itemCollections(item.id).orEmpty().toSet()
            collections = state.api?.collections().orEmpty().filter { it.kind == "manual" }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e.message
            collections = collections ?: emptyList()
        }
    }
    fun toggle(c: WrenCollection) {
        val on = c.id !in inside
        inside = if (on) inside + c.id else inside - c.id
        state.scope.launch {
            try {
                if (on) state.api?.addToCollection(c.id, listOf(item.id)) else state.api?.removeFromCollection(c.id, item.id)
                error = null
                state.refreshTick++
            } catch (e: Exception) {
                inside = if (on) inside - c.id else inside + c.id
                error = e.message
            }
        }
    }
    Words(item.title, 15.sp, Modifier.padding(start = 10.dp, end = 10.dp, bottom = 8.dp), weight = FontWeight.Medium, color = Wren.secondary, lines = 1)
    error?.let { Words(it, 13.sp, Modifier.padding(horizontal = 10.dp, vertical = 6.dp), color = Wren.bad) }
    val all = collections
    if (all == null) Box(Modifier.fillMaxWidth().padding(vertical = 50.dp), contentAlignment = Alignment.Center) { WrenSpinner() }
    else if (all.isEmpty()) EmptyState(Icons.Rounded.CollectionsBookmark, "No hand-picked collections", "Make one in the server’s web console, then add to it here.", Modifier.fillMaxWidth().padding(vertical = 30.dp))
    else all.forEach { c -> MenuRow(c.name, { toggle(c) }, detail = "${c.itemCount ?: 0} title${if (c.itemCount == 1) "" else "s"}", selected = c.id in inside, keepsOpen = true) }
}
