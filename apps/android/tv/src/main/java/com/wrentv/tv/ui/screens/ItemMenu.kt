package com.wrentv.tv.ui.screens

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.BookmarkRemove
import androidx.compose.material.icons.rounded.CheckCircleOutline
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.DownloadForOffline
import androidx.compose.material.icons.rounded.HighlightOff
import androidx.compose.material.icons.rounded.LiveTv
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.RadioButtonUnchecked
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Replay
import androidx.compose.material.icons.rounded.VideoLibrary
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WrenCollection
import com.wrentv.tv.ui.Acts
import com.wrentv.tv.ui.FocusedCard
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.LocalNotices
import com.wrentv.tv.ui.Menu
import com.wrentv.tv.ui.MenuDivider
import com.wrentv.tv.ui.MenuRow
import com.wrentv.tv.ui.MenuState
import com.wrentv.tv.ui.Panel
import com.wrentv.tv.ui.Route
import com.wrentv.tv.ui.Spinner
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.formatClock
import com.wrentv.tv.ui.playTarget
import kotlinx.coroutines.launch

@Composable
fun rememberActs(): Acts {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val notices = LocalNotices.current
    return remember(state, nav, notices) { Acts(state, nav, notices::show) }
}

/** Holds what a long press opened the menu for. */
class ItemMenuState {
    internal val menu = MenuState()
    internal var item by mutableStateOf<Item?>(null)
    internal var title by mutableStateOf<TitleView?>(null)
    /** Opened from the watchlist, so the menu can take it off. */
    internal var onWatchlist by mutableStateOf(false)
    /** Opened from Continue Watching, so the menu can take it off there. */
    internal var continuing by mutableStateOf(false)
    internal var collecting by mutableStateOf<Item?>(null)

    fun open(item: Item, onWatchlist: Boolean = false, continuing: Boolean = false) {
        this.item = item
        title = null
        this.onWatchlist = onWatchlist
        this.continuing = continuing
        show()
    }

    /** The same for a title the server doesn't have yet, which streaming adds. */
    fun open(t: TitleView) {
        val i = t.item
        if (i != null) return open(i)
        item = null
        title = t
        show()
    }

    fun collect(item: Item) { collecting = item }

    private fun show() {
        menu.anchor = FocusedCard.bounds
        menu.open = true
    }
}

@Composable
fun rememberItemMenu(): ItemMenuState {
    val m = remember { ItemMenuState() }
    Menu(m.menu, beside = true, minWidth = 270.dp) {
        m.item?.let { ItemRows(it, m) }
        m.title?.let { TitleRows(it, m) }
    }
    m.collecting?.let { CollectPanel(it) { m.collecting = null } }
    return m
}

@Composable
private fun MenuTitle(title: String, detail: String? = null) {
    Column(Modifier.padding(start = 10.dp, end = 10.dp, top = 6.dp, bottom = 6.dp)) {
        Words(title, 16.sp, heading = true, lines = 1)
        if (!detail.isNullOrEmpty()) Words(detail, 13.sp, color = Wren.secondary, lines = 1)
    }
    MenuDivider()
}

/** What a long press offers on any movie, show or episode. */
@Composable
private fun ItemRows(item: Item, m: ItemMenuState) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val acts = rememberActs()
    // Whether it's on the watchlist, once the server has said.
    var listed by remember(item.id) { mutableStateOf<Boolean?>(null) }
    LaunchedEffect(item.id) {
        if (!m.onWatchlist && (item.kind == "movie" || item.kind == "show")) listed = runCatching { state.api?.item(item.id)?.onWatchlist }.getOrNull()
    }
    fun then(act: () -> Unit): () -> Unit = { m.menu.open = false; act() }

    MenuTitle(item.displayTitle, if (item.kind == "episode") listOfNotNull(item.showTitle, item.episodeLabel).joinToString(" · ") else null)
    val at = item.progress?.position?.takeIf { item.inProgress }
    if (item.isPlayable) {
        MenuRow(if (at != null) "Resume from ${formatClock(at)}" else "Play", then { nav.play(item.playTarget()) }, icon = Icons.Rounded.PlayArrow, first = true)
        if (at != null) MenuRow("Start over", then { nav.play(item.playTarget(fromStart = true)) }, icon = Icons.Rounded.Replay)
        MenuDivider()
    }
    MenuRow("Open details", then { acts.open(item) }, icon = Icons.Outlined.Info, first = !item.isPlayable)
    if (item.kind == "episode") {
        item.showId?.let { id -> MenuRow("Go to show", then { nav.push(Route.Detail(id)) }, icon = Icons.Rounded.LiveTv) }
        item.parentId?.let { id -> MenuRow("Go to season", then { nav.push(Route.Detail(id)) }, icon = Icons.Rounded.VideoLibrary) }
    }
    MenuDivider()
    if (!item.isFinished) MenuRow("Mark as watched", then { acts.watched(item, true) }, icon = Icons.Rounded.CheckCircleOutline)
    // Part way through counts too: unwatching clears where it left off.
    if (item.isWatched || (item.progress?.position ?: 0.0) > 0) MenuRow("Mark as unwatched", then { acts.watched(item, false) }, icon = Icons.Rounded.RadioButtonUnchecked)
    if (item.kind == "movie" || item.kind == "show") {
        val on = listed ?: m.onWatchlist
        MenuRow(if (on) "Remove from watchlist" else "Add to watchlist", then { acts.watchlist(item, !on) }, icon = if (on) Icons.Rounded.BookmarkRemove else Icons.Rounded.BookmarkBorder)
        if (state.isAdmin) MenuRow("Add to collection…", then { m.collecting = item }, icon = Icons.Rounded.Add)
    }
    if (item.isPlayable && state.limits?.canDownload == true) {
        val x = state.downloads.item(item.id)
        if (x != null) MenuRow("Remove download", then { state.downloads.remove(x.id) }, icon = Icons.Rounded.DeleteOutline)
        else MenuRow("Download", then { acts.download(item) }, icon = Icons.Rounded.DownloadForOffline)
    }
    if (state.canStream && item.kind != "season") {
        MenuDivider()
        MenuRow(if (item.kind == "show") "Look for new episodes and versions" else "Look for new versions", then { acts.findVersions(item) }, icon = Icons.Rounded.Refresh)
    }
    if (m.continuing) {
        MenuDivider()
        MenuRow("Remove from Continue Watching", then { acts.stopContinuing(item) }, icon = Icons.Rounded.HighlightOff, danger = true)
    }
}

@Composable
private fun TitleRows(t: TitleView, m: ItemMenuState) {
    val acts = rememberActs()
    MenuTitle(t.title)
    MenuRow("Open details", { m.menu.open = false; acts.open(t) }, icon = Icons.Outlined.Info, first = true)
    MenuRow("Add to watchlist", { m.menu.open = false; acts.watchlist(t) }, icon = Icons.Rounded.BookmarkBorder)
}

/** Puts a movie or show in one of the hand-picked collections, or takes it out. */
@Composable
fun CollectPanel(item: Item, onDismiss: () -> Unit) {
    val state = LocalAppState.current
    var collections by remember { mutableStateOf<List<WrenCollection>?>(null) }
    var inside by remember { mutableStateOf<Set<String>>(emptySet()) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(item.id) {
        try {
            inside = state.api?.itemCollections(item.id).orEmpty().toSet()
            collections = state.api?.collections().orEmpty().filter { it.kind == "manual" }
        } catch (e: kotlinx.coroutines.CancellationException) {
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
    Panel(onDismiss, "Add to collection", width = 420.dp) {
        Column {
            Words(item.title, 14.sp, Modifier.padding(bottom = 10.dp), color = Wren.secondary, lines = 1)
            val all = collections
            when {
                all == null -> Box(Modifier.fillMaxWidth().padding(vertical = 40.dp), contentAlignment = Alignment.Center) { Spinner() }
                all.isEmpty() -> {
                    Words("No hand-picked collections", 16.sp, heading = true)
                    Words("Make one in the server’s web console, then add to it here.", 14.sp, Modifier.padding(top = 4.dp, bottom = 14.dp), color = Wren.secondary)
                    MenuRow("Done", onDismiss, first = true)
                }
                else -> Column(Modifier.heightIn(max = 340.dp).verticalScroll(rememberScrollState())) {
                    all.forEachIndexed { i, c -> MenuRow(c.name, { toggle(c) }, detail = "${c.itemCount ?: 0} title${if (c.itemCount == 1) "" else "s"}", selected = c.id in inside, first = i == 0) }
                }
            }
            error?.let { Words(it, 13.sp, Modifier.padding(top = 8.dp), color = Wren.bad) }
        }
    }
}
