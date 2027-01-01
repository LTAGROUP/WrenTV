package com.wrentv.phone.ui

import androidx.compose.ui.semantics.clearAndSetSemantics
import com.wrentv.tv.ui.formatBytes
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Bookmark
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.DownloadDone
import androidx.compose.material.icons.rounded.DownloadForOffline
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Layers
import androidx.compose.material.icons.rounded.MoreHoriz
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Replay
import androidx.compose.material.icons.rounded.Theaters
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.wrentv.tv.data.CastMember
import com.wrentv.tv.data.Extras
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.ItemDetail
import com.wrentv.tv.data.MediaFileView
import com.wrentv.tv.data.OfflineItem
import com.wrentv.tv.data.Ratings
import com.wrentv.tv.data.Trailer
import com.wrentv.tv.data.UpcomingEpisode
import com.wrentv.tv.data.WrenTVException
import com.wrentv.tv.data.comingDay
import com.wrentv.tv.player.TrailerWebView
import com.wrentv.tv.ui.PlayTarget
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.VersionPick
import com.wrentv.tv.ui.playTarget
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** A movie, show, season or episode. */
@Composable
fun DetailScreen(id: String, seed: Item?) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val notices = LocalNotices.current
    val m = metrics()
    var detail by remember(id) { mutableStateOf(nav.kept["item:$id"] as? ItemDetail) }
    var extras by remember(id) { mutableStateOf(nav.kept["extras:$id"] as? Extras) }
    var extrasLoaded by remember(id) { mutableStateOf(extras != null) }
    var error by remember(id) { mutableStateOf<String?>(null) }
    var trailer by remember { mutableStateOf<Trailer?>(null) }
    var showVersions by remember { mutableStateOf(false) }
    var showFiles by remember { mutableStateOf(false) }
    // The file to play; null lets the server pick the best fit.
    val version = rememberSaveable(id, saver = VersionPick.Saver) { VersionPick().apply { loaded(detail) } }
    val versionId = version.id
    // The versions there were before the last look, so new ones say so.
    var known by remember(id) { mutableStateOf<Set<String>?>(null) }
    var looking by remember(id) { mutableStateOf(false) }
    var lookNote by remember(id) { mutableStateOf<String?>(null) }

    suspend fun load() {
        try {
            val d = state.api?.item(id) ?: return
            detail = d
            nav.kept["item:$id"] = d
            error = null
            version.loaded(d)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (detail == null) error = e.message
        }
    }
    LaunchedEffect(id, state.refreshTick, state.api) { load() }
    LaunchedEffect(id, state.api) {
        if (extras == null) extras = runCatching { state.api?.extras(id) }.getOrNull()?.also { nav.kept["extras:$id"] = it }
        extrasLoaded = true
    }

    val d = detail
    val item = d?.item ?: seed
    val list = rememberLazyListState()
    ArtworkPage(list)
    if (item == null) {
        Box(Modifier.fillMaxSize()) {
            if (error != null) EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error, Modifier.fillMaxWidth().padding(top = 200.dp)) else Loading()
            FloatingBack()
        }
        return
    }
    val coming = d?.coming == true
    // Whoever may stream can have this looked for again.
    val canLook = state.canStream && d?.streaming == true && item.isPlayable

    // Follows a look until it's over, showing what it finds as it comes.
    LaunchedEffect(d?.looking) {
        val api = state.api
        if (detail?.looking != true || api == null) return@LaunchedEffect
        // The server looks by itself the first time a title is opened, which nobody asked to hear about.
        val asked = known != null
        looking = true
        if (asked) lookNote = if (coming) "Checking…" else "Looking for new versions…"
        var misses = 0
        while (true) {
            delay(2000)
            val v = try { api.versions(id) } catch (e: CancellationException) { throw e } catch (_: Exception) { if (++misses > 5) break else continue }
            misses = 0
            if (v.versions.size != detail?.files.orEmpty().size) runCatching { api.item(id) }.getOrNull()?.let { detail = it.copy(looking = true) }
            if (!v.looking) break
        }
        val new = detail?.files.orEmpty().count { it.id !in known.orEmpty() }
        looking = false
        if (asked) {
            lookNote = if (new > 0) "Found $new new version${if (new == 1) "" else "s"}." else if (coming) "It isn’t out to watch at home yet." else "Nothing new was found. You have the best there is right now."
            // In the app's scope, as the page having what it asked for ends this.
            state.scope.launch { delay(8000); lookNote = null }
        }
        state.scope.launch { load() }
    }
    fun look() {
        if (looking) return
        known = d?.files.orEmpty().map { it.id }.toSet()
        looking = true
        lookNote = if (coming) "Checking…" else "Looking for new versions…"
        state.scope.launch {
            try {
                state.api?.findVersions(id)
                detail = detail?.copy(looking = true)
            } catch (e: Exception) {
                looking = false
                lookNote = if ((e as? WrenTVException)?.status == 404) "Your Wren TV server needs an update for this" else e.message
            }
        }
    }
    fun play(i: Item, fromStart: Boolean = false) = nav.play(i.playTarget(if (i.kind == "episode") d?.show?.title ?: item.title.takeIf { item.kind == "show" } else null, fromStart, if (i.id == id) version.toPlay(d) else null))

    val picked = d?.files?.firstOrNull { it.id == versionId }
    val hasVersions = !coming && item.isPlayable && ((d?.files?.size ?: 0) > 1 || canLook)
    val titled = item.kind == "movie" || item.kind == "show"

    val versionMenu: @Composable () -> Unit = {
        MenuRow("Auto", { version.pick(null) }, detail = "Picks what plays best on this device", selected = versionId == null)
        MenuDivider()
        d?.files.orEmpty().forEach { f -> MenuRow(f.shortName, { version.pick(f.id) }, detail = f.shortDetail, selected = versionId == f.id, isNew = known?.contains(f.id) == false) }
        if (canLook) {
            MenuDivider()
            // Stays open, filling in as versions come.
            MenuRow(if (looking) "Looking…" else "Look for new versions", ::look, detail = "If none of these is right, or won’t play", icon = Icons.Rounded.Refresh, busy = looking, keepsOpen = true)
        }
    }

    val main: @Composable (Modifier) -> Unit = { mod ->
        val next = d?.nextEpisode ?: if (item.kind == "season") d?.children?.firstOrNull { !it.isWatched } else null
        if (coming) ComingPill(comingDay(d?.availableOn).orEmpty(), mod, wide = m.compact)
        else if (item.isPlayable) PlayButton(if (item.inProgress) "Resume" else "Play", { play(item) }, mod, item.progress.takeIf { item.inProgress }, wide = m.compact)
        else if (next != null) PlayButton("${if (next.inProgress) "Resume" else "Play"} ${next.episodeLabel}", { play(next) }, mod, next.progress.takeIf { next.inProgress }, wide = m.compact)
    }
    val acts = rememberActs()
    val actions: @Composable () -> Unit = {
        Row(if (m.compact) Modifier.fillMaxWidth() else Modifier, horizontalArrangement = Arrangement.spacedBy(if (m.compact) 0.dp else 10.dp)) {
            if (d?.onWatchlist != null) WatchlistButton(item, d.onWatchlist == true)
            if (!coming && d != null) ActionButton(Icons.Rounded.Check, if (item.isFinished) "Mark as unwatched" else "Mark as watched", "Watched", on = item.isFinished) { acts.watched(item, !item.isFinished) }
            extras?.trailer?.let { t -> ActionButton(Icons.Rounded.Theaters, "Trailer", "Trailer") { trailer = t } }
            if (!coming && item.isPlayable && d?.canDownload == true && (!d.files.isNullOrEmpty() || d.streaming == true)) DownloadButton(item, d.show, versionId)
            // A show's Play is for its next episode.
            val from = if (item.isPlayable) item else d?.nextEpisode
            val restart = !coming && from?.inProgress == true
            val collect = state.isAdmin && titled
            val files = !d?.files.isNullOrEmpty()
            if (restart || collect || canLook || files) ActionCell("More") {
                MenuButton(270.dp, menu = {
                    if (restart) MenuRow("Start over", { play(from!!, true) }, icon = Icons.Rounded.Replay)
                    if (collect) MenuRow("Add to collection…", { nav.collecting = item }, icon = Icons.Rounded.Add)
                    if (canLook) MenuRow(if (looking) "Looking for versions…" else "Look for new versions", ::look, icon = Icons.Rounded.Refresh, busy = looking)
                    if (files) MenuRow("File details", { showFiles = true }, icon = Icons.Outlined.Description)
                }) { open -> RoundButton(Icons.Rounded.MoreHoriz, "More", open, size = 46.dp) }
            }
        }
    }

    Box(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.fillMaxSize(), list, contentPadding = PaddingValues(bottom = 32.dp), verticalArrangement = Arrangement.spacedBy(28.dp)) {
            item("hero") {
                HeroBox(item.backdropPath ?: d?.show?.backdropPath ?: item.stillPath, tall = true) {
                    TitleBlock(item, d) { nav.push(Route.Detail(it.id, it)) }
                    val seasons = d?.children.orEmpty().count { it.seasonNumber > 0 }
                    val parts = if (item.kind == "show") listOfNotNull(item.year?.toString(), item.contentRating?.takeIf { it.isNotEmpty() }, if (seasons > 0) "$seasons season${if (seasons == 1) "" else "s"}" else null,
                        item.rating?.takeIf { it > 0 }?.let { "★ %.1f".format(it) }) else item.metaParts()
                    if (parts.isNotEmpty()) Words(parts.joinToString(" · "), 15.sp, Modifier.padding(top = 12.dp), color = Wren.cream.copy(alpha = 0.88f), align = heroAlign(), lines = 1)
                    val note = lookNote ?: if (coming && !looking) "This isn’t out to watch at home yet. Add it to your watchlist to find it when it is." else null
                    if (m.compact) {
                        main(Modifier.padding(top = 14.dp))
                        Box(Modifier.padding(top = 14.dp)) { actions() }
                        Overview(item)
                        if (titled) extras?.ratings?.let { RatingsRow(it, Modifier.padding(top = 14.dp)) }
                        if (titled) Genres(item, Modifier.padding(top = 14.dp))
                    } else {
                        if (titled) Genres(item, Modifier.padding(top = 12.dp))
                        item.tagline?.takeIf { it.isNotEmpty() }?.let { Words(it, 16.sp, Modifier.padding(top = 12.dp), color = Wren.secondary) }
                        Overview(item)
                        @OptIn(ExperimentalLayoutApi::class)
                        FlowRow(Modifier.padding(top = 18.dp), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                            main(Modifier)
                            actions()
                            if (coming && canLook) GlassButton(if (looking) "Checking…" else "Check again", ::look, Icons.Rounded.Refresh)
                            else if (hasVersions) MenuButton(340.dp, menu = { versionMenu() }) { open -> VersionPill(picked?.shortName ?: "Auto", looking, open) }
                        }
                        if (titled) extras?.ratings?.let { RatingsRow(it, Modifier.padding(top = 14.dp)) }
                    }
                    if (note != null) Words(note, 13.sp, Modifier.padding(top = 12.dp), color = Wren.secondary, align = heroAlign())
                }
            }
            if (m.compact && coming && canLook) item("again") { InfoRow(Icons.Rounded.Refresh, if (looking) "Checking…" else "Check again", "See if it’s out to watch at home", looking, false, ::look) }
            else if (m.compact && hasVersions) item("version") { InfoRow(Icons.Rounded.Layers, "Version", picked?.shortName ?: "Auto · picks what plays best on this device", looking, true) { showVersions = true } }
            when {
                item.kind == "show" && !d?.children.isNullOrEmpty() -> item("seasons") { Seasons(item, d!!, ::play) }
                item.kind == "season" && d != null -> item("episodes") { Episodes(d.children, d.upcoming.orEmpty(), d.nextEpisode?.id, ::play) }
            }
            val ex = extras
            if (titled && ex != null) {
                if (ex.cast.isNotEmpty()) item("cast") { CastShelf(ex.cast) }
                ex.franchise?.takeIf { it.titles.isNotEmpty() }?.let { f ->
                    item("franchise") { Shelf(f.name, "${f.titles.size} films") { items(f.titles.distinctBy { it.id }, { it.id }) { TitleCard(it, width = m.poster) } } }
                }
                val shown = ex.franchise?.titles.orEmpty().map { it.id }.toSet()
                val like = ex.moreLikeThis.distinctBy { it.id }.filter { it.id !in shown }
                if (like.isNotEmpty()) item("more") { Shelf("More like this") { items(like, { it.id }) { TitleCard(it, width = m.poster) } } }
                if (ex.studios.isNotEmpty()) item("studios") { StudioTiles(ex.studios) }
            } else if (titled && !extrasLoaded) item("wait") { SkeletonShelf("More like this") }
        }
        FloatingBack()
    }
    trailer?.let { TrailerPlayer(it, item.title) { trailer = null } }
    if (showVersions) Sheet({ showVersions = false }, "Version") { versionMenu() }
    if (showFiles) FileSheet(d?.files.orEmpty()) { showFiles = false }
}

@Composable
private fun TitleBlock(item: Item, detail: ItemDetail?, open: (Item) -> Unit) {
    val logo = item.logoPath ?: detail?.show?.logoPath
    if (item.kind != "episode" && item.kind != "season") return TitleMark(item.title, logo)
    detail?.show?.let { show -> Press({ open(show) }, Modifier.padding(bottom = 10.dp), RoundedCornerShape(8.dp), label = show.title, ring = false) { TitleMark(show.title, logo, small = true) } }
    Words(if (item.kind == "episode") "${item.episodeLabel} · ${item.title}" else item.displayTitle, if (metrics().compact) 27.sp else 34.sp, Modifier.semantics { heading() }, heading = true, lines = 3, align = heroAlign())
}

/** The story, a few lines of it until it's tapped. */
@Composable
private fun Overview(item: Item) {
    val text = item.overview?.takeIf { it.isNotEmpty() } ?: return
    var whole by rememberSaveable(item.id) { mutableStateOf(false) }
    Words(text, 15.sp, Modifier.padding(top = 14.dp).clickable(null, null, onClickLabel = if (whole) "Show less" else "Show it all") { whole = !whole }.animateContentSize(),
        color = Wren.cream.copy(alpha = 0.88f), lines = if (whole) Int.MAX_VALUE else if (metrics().compact) 3 else 4, align = heroAlign())
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Genres(item: Item, modifier: Modifier = Modifier) {
    val nav = LocalNavigator.current
    val list = item.genres.orEmpty().take(3)
    if (list.isEmpty()) return
    FlowRow(modifier, horizontalArrangement = Arrangement.spacedBy(7.dp, if (metrics().compact) Alignment.CenterHorizontally else Alignment.Start), verticalArrangement = Arrangement.spacedBy(7.dp)) {
        list.forEach { g ->
            Press({ nav.push(Route.Genre(g)) }, ring = false) {
                Box(Modifier.height(32.dp).background(Wren.cream.copy(alpha = 0.11f), CircleShape).padding(horizontal = 12.dp), contentAlignment = Alignment.Center) { Words(g, 13.5.sp, weight = FontWeight.Medium, lines = 1) }
            }
        }
    }
}

/** Rotten Tomatoes, IMDb, Metacritic and TMDB scores. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun RatingsRow(r: Ratings, modifier: Modifier = Modifier) {
    val rt = r.rottenTomatoes?.takeIf { it > 0 }
    val imdb = r.imdb?.takeIf { it > 0 }
    val mc = r.metacritic?.takeIf { it > 0 }
    val tmdb = r.tmdb?.takeIf { it > 0 }
    if (rt == null && imdb == null && mc == null && tmdb == null) return
    val shape = RoundedCornerShape(7.dp)
    @Composable fun pill(content: @Composable () -> Unit) = Row(Modifier.background(Color.White.copy(alpha = 0.08f), shape).border(1.dp, Color.White.copy(alpha = 0.12f), shape).padding(horizontal = 8.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) { content() }
    @Composable fun score(t: String) = Words(t, 13.5.sp, weight = FontWeight.Bold, lines = 1)
    FlowRow(modifier, horizontalArrangement = Arrangement.spacedBy(8.dp, if (metrics().compact) Alignment.CenterHorizontally else Alignment.Start), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (rt != null) pill { Box(Modifier.size(11.dp).background(if (rt >= 60) Wren.ember else Wren.good, CircleShape)); score("$rt%") }
        if (imdb != null) pill {
            Words("IMDb", 10.5.sp, Modifier.background(Color(0xFFF5C518), RoundedCornerShape(3.dp)).padding(horizontal = 4.dp), weight = FontWeight.Black, color = Color.Black)
            score("%.1f".format(imdb))
        }
        if (mc != null) pill { Words("MC", 10.5.sp, weight = FontWeight.Black); score("$mc") }
        if (tmdb != null) pill { Words("TMDB", 10.5.sp, weight = FontWeight.Black, color = Color(0xFF00D1D9)); score("${(tmdb * 10).toInt()}%") }
    }
}

// Buttons

/** An even share of the row on a phone, with its name under it. */
@Composable
private fun RowScope.ActionCell(caption: String, tap: (() -> Unit)? = null, button: @Composable () -> Unit) {
    val compact = metrics().compact
    Column(if (compact) Modifier.weight(1f) else Modifier, horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(5.dp)) {
        button()
        if (compact) Words(caption, 11.5.sp, if (tap != null) Modifier.clearAndSetSemantics {}.clickable(null, null, onClick = tap) else Modifier, color = Wren.secondary, lines = 1)
    }
}

@Composable
private fun RowScope.ActionButton(icon: ImageVector, name: String, caption: String, on: Boolean = false, onClick: () -> Unit) = ActionCell(caption, onClick) { RoundButton(icon, name, onClick, size = 46.dp, on = on) }

/** Flips at once; the server catches up behind it. */
@Composable
private fun RowScope.WatchlistButton(item: Item, listed: Boolean) {
    val state = LocalAppState.current
    val notices = LocalNotices.current
    val haptic = LocalHapticFeedback.current
    var on by remember(item.id, listed) { mutableStateOf(listed) }
    ActionButton(if (on) Icons.Rounded.Bookmark else Icons.Rounded.BookmarkBorder, if (on) "Remove from watchlist" else "Add to watchlist", "Watchlist", on = on) {
        val next = !on
        on = next
        haptic.performHapticFeedback(HapticFeedbackType.ContextClick)
        state.scope.launch {
            try {
                state.api?.setWatchlist(item.id, next)
                notices.show(if (next) "Added to your watchlist" else "Removed from your watchlist")
                state.refreshTick++
            } catch (e: Exception) {
                on = !next
                notices.show(e.message)
            }
        }
    }
}

@Composable
private fun RowScope.DownloadButton(item: Item, show: Item?, fileId: String?) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val acts = rememberActs()
    val x = state.downloads.item(item.id)
    var removing by remember { mutableStateOf<OfflineItem?>(null) }
    when {
        x?.status == OfflineItem.Status.DONE -> ActionCell("Downloaded") {
            MenuButton(260.dp, menu = {
                MenuRow("Play the download", { nav.playDownload(state.downloads.localFile(x), x) }, icon = Icons.Rounded.PlayArrow)
                MenuRow("Remove download", { removing = x }, icon = Icons.Rounded.DeleteOutline, danger = true)
            }) { open -> RoundButton(Icons.Rounded.DownloadDone, "Downloaded", open, size = 46.dp, on = true) }
        }
        x != null && (x.active || x.status == OfflineItem.Status.WAITING) -> {
            val at = if (x.status == OfflineItem.Status.DOWNLOADING) x.fraction else 0f
            ActionCell(if (x.status == OfflineItem.Status.DOWNLOADING) "${(at * 100).toInt()}%" else "Preparing") {
                RoundButton(Icons.Rounded.Pause, "Downloading. Pause", { state.downloads.pause(x.id) }, Modifier.drawBehind {
                    drawArc(Wren.ember, -90f, 360 * at, false, style = Stroke(3.dp.toPx(), cap = StrokeCap.Round))
                }, size = 46.dp)
            }
        }
        x?.status == OfflineItem.Status.PAUSED -> ActionButton(Icons.Rounded.Download, "Resume download", "Paused") { state.downloads.resume(x.id) }
        else -> ActionButton(if (x != null) Icons.Rounded.Refresh else Icons.Rounded.Download, if (x != null) "Try the download again" else "Download", "Download") { acts.download(item, show, fileId) }
    }
    removing?.let { r -> RemoveDownload(r) { removing = null } }
}

fun Navigator.playDownload(file: java.io.File?, x: OfflineItem, fromStart: Boolean = false) {
    if (file != null) play(PlayTarget(x.id, x.displayTitle, x.subtitle, fromStart = fromStart, localFile = file.absolutePath, localPosition = x.position))
}

@Composable
fun RemoveDownload(x: OfflineItem, close: () -> Unit) {
    val state = LocalAppState.current
    AskSheet("Remove this download?", "${listOfNotNull(x.displayTitle, x.subtitle).joinToString(", ")} is deleted from this device. It stays on the server.", "Remove", close) { state.downloads.remove(x.id) }
}

/** A line on a card that opens or does something. */
@Composable
private fun InfoRow(icon: ImageVector, title: String, detail: String, busy: Boolean, more: Boolean, onClick: () -> Unit) {
    val shape = RoundedCornerShape(14.dp)
    Row(
        Modifier.padding(horizontal = metrics().gutter).fillMaxWidth().clip(shape).background(Wren.surface).border(1.dp, Color.White.copy(alpha = 0.06f), shape).clickable(enabled = more || !busy, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(13.dp),
    ) {
        Box(Modifier.size(24.dp), contentAlignment = Alignment.Center) { if (busy) WrenSpinner(size = 20.dp) else Symbol(icon, 23.dp) }
        Column(Modifier.weight(1f)) {
            Words(title, 15.sp, weight = FontWeight.SemiBold)
            Words(detail, 13.sp, color = Wren.secondary, lines = 1)
        }
        if (more) Symbol(Icons.Rounded.KeyboardArrowDown, 22.dp, Wren.secondary)
    }
}

@Composable
private fun VersionPill(name: String, busy: Boolean, onClick: () -> Unit) {
    Press(onClick, ring = false) {
        Row(Modifier.height(48.dp).background(Wren.background.copy(alpha = 0.34f), CircleShape).background(Wren.cream.copy(alpha = 0.11f), CircleShape).border(1.dp, Wren.cream.copy(alpha = 0.1f), CircleShape).padding(start = 20.dp, end = 13.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Words("Version", 15.5.sp, weight = FontWeight.SemiBold)
            Words(name, 13.5.sp, Modifier.widthIn(max = 180.dp), color = Wren.secondary, lines = 1)
            if (busy) WrenSpinner(size = 16.dp) else Symbol(Icons.Rounded.KeyboardArrowDown, 20.dp, Wren.secondary)
        }
    }
}

private val MediaFileView.parts: List<String> get() {
    val l = label ?: return badges + listOfNotNull(size.takeIf { it > 0 }?.let(::formatBytes))
    // What the label leaves out: Dolby Vision, Atmos.
    return l.split(" · ") + badges.filter { !l.contains(it, ignoreCase = true) }
}

/** "4K · HEVC", with the rest as its detail. */
val MediaFileView.shortName: String get() = parts.take(2).joinToString(" · ")
val MediaFileView.shortDetail: String get() = parts.drop(2).joinToString(" · ")

// Seasons and episodes

@Composable
private fun Seasons(show: Item, detail: ItemDetail, play: (Item) -> Unit) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val notices = LocalNotices.current
    val seasons = detail.children.orEmpty()
    // The season of the next episode to watch, else the first regular one.
    val first = remember(seasons, detail.nextEpisode) { seasons.firstOrNull { it.id == detail.nextEpisode?.parentId } ?: seasons.firstOrNull { it.seasonNumber > 0 } ?: seasons.first() }
    var seasonId by rememberSaveable(show.id) { mutableStateOf<String?>(null) }
    val season = seasons.firstOrNull { it.id == seasonId } ?: first
    val at = seasons.indexOf(season)
    var loaded by remember(season.id) { mutableStateOf(nav.kept["item:${season.id}"] as? ItemDetail) }
    LaunchedEffect(season.id, state.refreshTick, state.api) { runCatching { state.api?.item(season.id) }.getOrNull()?.let { loaded = it; nav.kept["item:${season.id}"] = it } }
    val episodes = loaded?.children
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Row(Modifier.fillMaxWidth().padding(horizontal = metrics().gutter), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (seasons.size > 1) MenuButton(260.dp, menu = { seasons.forEach { s -> MenuRow(s.displayTitle, { seasonId = s.id }, selected = s.id == season.id, trailing = s.childCount?.toString()) } }) { open ->
                Press(open, shape = RoundedCornerShape(8.dp), ring = false) {
                    Row(Modifier.heightIn(min = 42.dp), verticalAlignment = Alignment.CenterVertically) {
                        Words(season.displayTitle, 21.sp, heading = true, lines = 1)
                        Symbol(Icons.Rounded.KeyboardArrowDown, 24.dp, Wren.secondary)
                    }
                }
            } else Words(season.displayTitle, 21.sp, Modifier.padding(vertical = 8.dp), heading = true, lines = 1)
            Words(if (episodes != null) "${episodes.size} episode${if (episodes.size == 1) "" else "s"}" else "", 13.sp, Modifier.weight(1f), color = Wren.secondary, lines = 1)
            if (seasons.size > 1) {
                RoundButton(Icons.AutoMirrored.Rounded.KeyboardArrowLeft, "Previous season", { seasonId = seasons[at - 1].id }, size = 38.dp, enabled = at > 0)
                RoundButton(Icons.AutoMirrored.Rounded.KeyboardArrowRight, "Next season", { seasonId = seasons[at + 1].id }, size = 38.dp, enabled = at < seasons.lastIndex)
            }
            if (detail.canDownload == true && !episodes.isNullOrEmpty()) {
                val missing = episodes.filter { state.downloads.item(it.id) == null }
                RoundButton(if (missing.isEmpty()) Icons.Rounded.DownloadDone else Icons.Rounded.Download, if (missing.isEmpty()) "Season downloaded" else "Download season", {
                    missing.forEach { state.downloads.add(it, show, server = state.server?.name.orEmpty()) }
                    notices.show("Downloading ${missing.size} episode${if (missing.size == 1) "" else "s"}")
                }, size = 38.dp, enabled = missing.isNotEmpty())
            }
        }
        androidx.compose.runtime.key(season.id) { Episodes(episodes, loaded?.upcoming.orEmpty(), detail.nextEpisode?.id, play) }
    }
}

/** A season's episodes: down the page on a phone, a row on a tablet opened at the one that's next. */
@Composable
private fun Episodes(episodes: List<Item>?, upcoming: List<UpcomingEpisode>, next: String?, play: (Item) -> Unit) {
    val m = metrics()
    val nav = LocalNavigator.current
    val blank = Modifier.clip(RoundedCornerShape(10.dp)).background(Wren.cream.copy(alpha = 0.06f))
    val menu: @Composable (Item) -> Unit = { ItemMenu(it) }
    if (m.compact) Column(Modifier.padding(horizontal = m.gutter)) {
        episodes?.forEach { e -> EpisodeRow(e, if (e.id == next) "Next up" else null, { play(e) }, { nav.push(Route.Detail(e.id, e)) }) { menu(e) } }
        upcoming.forEach { UpcomingRow(it) }
        if (episodes == null) repeat(4) { Box(Modifier.padding(vertical = 7.dp).size(138.dp, 78.dp).then(blank)) }
        else if (episodes.isEmpty() && upcoming.isEmpty()) Words("No episodes yet", 15.sp, Modifier.padding(vertical = 20.dp), color = Wren.secondary)
    } else if (episodes == null) Row(Modifier.padding(horizontal = m.gutter), horizontalArrangement = Arrangement.spacedBy(16.dp)) { repeat(4) { Box(Modifier.size(250.dp, 141.dp).then(blank)) } }
    else LazyRow(state = rememberLazyListState(episodes.indexOfFirst { it.id == next }.coerceAtLeast(0)), contentPadding = PaddingValues(horizontal = m.gutter), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
        items(episodes, { it.id }) { e -> EpisodeCard(e, { play(e) }, tag = if (e.id == next) "Next up" else null, menu = { menu(e) }) }
        items(upcoming, { "up:${it.seasonNumber}:${it.episodeNumber}" }) { UpcomingCard(it, 250.dp) }
    }
}

private val EpisodeWidth = 138.dp

@Composable
private fun EpisodeArt(e: Item, tag: String?, width: Dp) {
    val state = LocalAppState.current
    val shape = RoundedCornerShape(10.dp)
    Box(Modifier.width(width).aspectRatio(16f / 9f).clip(shape).border(if (tag != null) 2.dp else 1.dp, if (tag != null) Wren.ember else Color.White.copy(alpha = 0.08f), shape)) {
        RemoteImage(state.api?.imageUrl(e.stillPath ?: e.backdropPath, "w500"), Modifier.fillMaxSize().alpha(if (e.isWatched && tag == null) 0.6f else 1f))
        // Over the picture, which would otherwise cover it.
        if (tag != null) Box(Modifier.fillMaxSize().border(2.dp, Wren.ember, shape))
        if (tag != null) CardTag(tag, Modifier.padding(7.dp))
        if (e.isWatched) WatchedTick(Modifier.align(Alignment.TopEnd).padding(7.dp))
        e.progress?.takeIf { it.position > 0 }?.let { ProgressStrip(it.fraction) }
    }
}

@Composable
private fun EpisodeFacts(e: Item) {
    val saved = LocalAppState.current.downloads.item(e.id)
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
        (e.progress?.takeIf { e.inProgress }?.let(::timeLeft) ?: e.runtimeMin?.takeIf { it > 0 }?.let { "$it min" })?.let { Words(it, 13.sp, color = Wren.secondary, lines = 1) }
        if (saved != null) Symbol(if (saved.status == OfflineItem.Status.DONE) Icons.Rounded.DownloadDone else Icons.Rounded.DownloadForOffline, 15.dp, Wren.secondary)
    }
}

/** An episode across a phone's page. */
@Composable
private fun EpisodeRow(e: Item, tag: String?, play: () -> Unit, details: () -> Unit, menu: @Composable () -> Unit) {
    Tappable(play, "${e.episodeNumber}. ${e.title}", Modifier.fillMaxWidth(), { menu() }) {
        Row(Modifier.fillMaxWidth().padding(vertical = 7.dp), horizontalArrangement = Arrangement.spacedBy(13.dp)) {
            EpisodeArt(e, tag, EpisodeWidth)
            Column(Modifier.weight(1f)) {
                Words("${e.episodeNumber}. ${e.title}", 15.sp, weight = FontWeight.SemiBold, lines = 2)
                EpisodeFacts(e)
                e.overview?.takeIf { it.isNotEmpty() }?.let { Words(it, 13.sp, Modifier.padding(top = 2.dp), color = Wren.secondary, lines = 2) }
            }
        }
    }
}

/** An episode in a row. [compact] goes without its description, for the player. */
@Composable
fun EpisodeCard(e: Item, play: () -> Unit, width: Dp = 250.dp, tag: String? = null, compact: Boolean = false, menu: (@Composable () -> Unit)? = null) {
    Tappable(play, "${e.episodeNumber}. ${e.title}", Modifier.width(width), if (menu != null) { { menu() } } else null) {
        Column {
            EpisodeArt(e, tag, width)
            Words("${e.episodeNumber}. ${e.title}", 14.5.sp, Modifier.padding(top = 7.dp), weight = FontWeight.Medium, lines = 1)
            if (!compact) {
                EpisodeFacts(e)
                e.overview?.takeIf { it.isNotEmpty() }?.let { Words(it, 13.sp, Modifier.padding(top = 4.dp), color = Wren.secondary, lines = 2) }
            }
        }
    }
}

private val UpcomingEpisode.name: String get() = "$episodeNumber. ${title.ifEmpty { "Episode $episodeNumber" }}"

@Composable
private fun UpcomingRow(e: UpcomingEpisode) {
    val state = LocalAppState.current
    Row(Modifier.fillMaxWidth().padding(vertical = 7.dp).alpha(0.7f), horizontalArrangement = Arrangement.spacedBy(13.dp)) {
        RemoteImage(state.api?.imageUrl(e.stillPath, "w300"), Modifier.width(EpisodeWidth).aspectRatio(16f / 9f).clip(RoundedCornerShape(10.dp)))
        Column(Modifier.weight(1f)) {
            Words(e.name, 15.sp, weight = FontWeight.SemiBold, lines = 2)
            Words(comingDay(e.airDate) ?: "Coming soon", 13.sp, color = Wren.warn)
        }
    }
}

@Composable
fun UpcomingCard(e: UpcomingEpisode, width: Dp) {
    val state = LocalAppState.current
    Column(Modifier.width(width).alpha(0.65f)) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(10.dp))) {
            RemoteImage(state.api?.imageUrl(e.stillPath, "w500"), Modifier.fillMaxSize())
            CardTag(comingDay(e.airDate) ?: "Coming soon", Modifier.padding(7.dp), quiet = true)
        }
        Words(e.name, 14.5.sp, Modifier.padding(top = 7.dp), weight = FontWeight.Medium, lines = 1)
        Words("Coming soon", 13.sp, color = Wren.emberText)
    }
}

// Cast, trailer and files

@Composable
private fun CastShelf(cast: List<CastMember>) {
    val api = LocalAppState.current.api
    val nav = LocalNavigator.current
    Shelf("Cast") {
        itemsIndexed(cast) { _, c ->
            Column(Modifier.width(100.dp).clickable(null, null, enabled = c.id != null) { nav.push(Route.Person(c.id!!, c.name)) }, horizontalAlignment = Alignment.CenterHorizontally) {
                Face(api?.imageUrl(c.profilePath, "w185"), c.name, 96.dp)
                Words(c.name, 14.sp, Modifier.padding(top = 8.dp), weight = FontWeight.Medium, lines = 1, align = TextAlign.Center)
                c.character?.takeIf { it.isNotEmpty() }?.let { Words(it, 12.5.sp, color = Wren.secondary, lines = 1, align = TextAlign.Center) }
            }
        }
    }
}

/** Someone's photo in a circle, or their initials. */
@Composable
fun Face(url: String?, name: String, size: Dp) {
    Box(Modifier.size(size).clip(CircleShape).background(Wren.surfaceHigh), contentAlignment = Alignment.Center) {
        if (url != null) RemoteImage(url, Modifier.fillMaxSize())
        else Words(name.split(" ").mapNotNull { it.firstOrNull()?.toString() }.take(2).joinToString(""), (size.value * 0.27f).sp, heading = true, color = Wren.secondary)
    }
}

/** Plays a title's trailer over its page. */
@Composable
private fun TrailerPlayer(trailer: Trailer, title: String, close: () -> Unit) {
    val api = LocalAppState.current.api
    Dialog(close, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Box(Modifier.fillMaxSize().background(Color.Black), contentAlignment = Alignment.Center) {
            AndroidView({ TrailerWebView(it, trailer.youtubeKey, api?.baseUrl).also { v -> v.contentDescription = "$title trailer" } }, Modifier.fillMaxWidth().widthIn(max = 1200.dp).aspectRatio(16f / 9f), onRelease = { it.destroy() })
            RoundButton(Icons.AutoMirrored.Rounded.KeyboardArrowLeft, "Close trailer", close, Modifier.align(Alignment.TopStart).padding(start = 14.dp, top = 40.dp))
        }
    }
}

/** What a title's files are made of. */
@Composable
private fun FileSheet(files: List<MediaFileView>, close: () -> Unit) = Sheet(close, "File details") {
    val state = LocalAppState.current
    files.forEach { f ->
        Column(Modifier.padding(horizontal = 10.dp).padding(bottom = 18.dp).fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Color.White.copy(alpha = 0.05f)).padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (f.fileName.isNotEmpty()) androidx.compose.foundation.text.selection.SelectionContainer {
                androidx.compose.material3.Text(f.fileName, fontSize = 13.sp, lineHeight = 18.sp, fontFamily = FontFamily.Monospace, color = Wren.cream)
            }
            @Composable fun line(name: String, value: String) = Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                Words(name, 14.sp, color = Wren.secondary)
                Words(value, 14.sp, Modifier.weight(1f), align = TextAlign.End)
            }
            f.info?.video?.firstOrNull()?.let { v -> line("Video", "${v.codec.uppercase()} ${v.width ?: 0}×${v.height ?: 0}${v.hdr?.let { " $it" } ?: ""}${v.dvProfile?.let { " P$it" } ?: ""}") }
            (f.info?.audio?.firstOrNull { it.default } ?: f.info?.audio?.firstOrNull())?.let { line("Audio", it.codecLabel) }
            if (f.size > 0) line("Size", formatBytes(f.size))
            f.info?.chapters?.size?.takeIf { it > 0 }?.let { line("Chapters", "$it") }
            if (f.streamId != null && state.isAdmin) f.release?.let { line("Stream", it) }
        }
    }
}
