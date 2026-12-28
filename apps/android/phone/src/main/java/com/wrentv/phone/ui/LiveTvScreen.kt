@file:OptIn(UnstableApi::class)

package com.wrentv.phone.ui

import android.text.format.DateFormat
import android.view.LayoutInflater
import androidx.activity.compose.BackHandler
import androidx.annotation.OptIn
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.LiveTv
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Star
import androidx.compose.material.icons.rounded.StarBorder
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.PlayerView
import coil3.compose.AsyncImage
import coil3.compose.SubcomposeAsyncImage
import com.wrentv.tv.data.LiveChannel
import com.wrentv.tv.data.LiveGenres
import com.wrentv.tv.data.LiveMatchup
import com.wrentv.tv.data.LiveProgram
import com.wrentv.tv.data.LiveSearchResult
import com.wrentv.tv.data.LiveShelf
import com.wrentv.tv.data.LiveTeam
import com.wrentv.tv.data.LiveTile
import com.wrentv.tv.data.WrenTVException
import com.wrentv.tv.player.LivePreview
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenSpinner
import com.wrentv.tv.ui.Symbol
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.util.Calendar
import java.util.Date
import java.util.Locale

private const val Half = 1800L
private val RowHeight = 58.dp

private fun halfHour(t: Long) = t - t % Half

/** The channels, their guide and what's on, kept while the app is open so coming back is instant. */
private class LiveGuide(val guide: Map<String, List<LiveProgram>>, val until: Long)

/**
 * Live TV: an overview of games, the viewer's channels and shows, and what's
 * on by kind; and a guide of channels down the side and their programmes
 * across the hours.
 */
@Composable
fun LiveTvScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val m = metrics()
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    var now by remember { mutableLongStateOf(System.currentTimeMillis() / 1000) }
    var loaded by remember { mutableStateOf(state.liveChannels.isNotEmpty()) }
    var error by remember { mutableStateOf<String?>(null) }
    val kept = nav.kept["live:guide"] as? LiveGuide
    var guide by remember { mutableStateOf(kept?.guide.orEmpty()) }
    var until by remember { mutableLongStateOf(kept?.until ?: 0L) }
    @Suppress("UNCHECKED_CAST")
    var shelves by remember { mutableStateOf(nav.kept["live:shelves"] as? List<LiveShelf>) }
    var overviewError by remember { mutableStateOf<String?>(null) }

    suspend fun load() {
        try { state.loadLiveChannels(); error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message ?: "Couldn’t load channels" }
        loaded = true
        runCatching { state.api?.liveGuide(12) }.onFailure { if (it is CancellationException) throw it }.getOrNull()?.let { g ->
            guide = g.associate { it.id to it.programs }
            until = System.currentTimeMillis() / 1000 + 12 * 3600
            nav.kept["live:guide"] = LiveGuide(guide, until)
        }
        now = System.currentTimeMillis() / 1000
    }
    var again by remember { mutableStateOf(0) }
    LaunchedEffect(state.refreshTick, again, state.api) { while (true) { load(); delay(300_000) } }
    LaunchedEffect(state.refreshTick, again, state.liveShows, state.liveFavorites, state.liveRecents.firstOrNull(), state.api) {
        while (true) {
            try { state.api?.liveOverview()?.let { shelves = it; nav.kept["live:shelves"] = it }; overviewError = null } catch (e: CancellationException) { throw e } catch (e: Exception) {
                if (shelves == null) overviewError = if ((e as? WrenTVException)?.status == 404) "Your Wren TV server needs an update for the Live TV overview." else e.message
            }
            delay(120_000)
        }
    }

    // "overview" or "guide", then "all", "favorites", "recent", "genre:<kind>" or "group:<name>".
    var view by rememberSaveable { mutableStateOf(state.store.string("liveView", "overview")) }
    var filter by rememberSaveable { mutableStateOf(state.store.string("liveFilter", "all")) }
    var provider by rememberSaveable { mutableStateOf(state.store.string("liveProvider", "")) }
    LaunchedEffect(view, filter, provider) { state.store.setString("liveView", view); state.store.setString("liveFilter", filter); state.store.setString("liveProvider", provider) }
    var from by remember { mutableLongStateOf(halfHour(now)) }
    LaunchedEffect(Unit) { while (true) { delay(30_000); now = System.currentTimeMillis() / 1000; if (from < halfHour(now)) from = halfHour(now) } }
    var finding by remember { mutableStateOf(false) }
    var query by remember { mutableStateOf("") }
    var results by remember { mutableStateOf<LiveSearchResult?>(null) }
    LaunchedEffect(query) {
        val q = query.trim()
        if (q.isEmpty()) { results = null; return@LaunchedEffect }
        delay(250)
        runCatching { state.api?.liveSearch(q) }.onFailure { if (it is CancellationException) throw it }.getOrNull()?.let { results = it }
    }
    var schedule by remember { mutableStateOf<LiveChannel?>(null) }
    var options by remember { mutableStateOf<LiveTile?>(null) }

    val channels = state.liveChannels
    val byId = remember(channels) { channels.associateBy { it.id } }
    val providers = state.liveProviders
    val chosen = providers.takeIf { it.size > 1 }?.firstOrNull { it.id == provider }
    val mine = remember(channels, chosen) { if (chosen != null) channels.filter { it.source == chosen.id } else channels }
    val groups = remember(mine) { mine.mapNotNull { it.group?.takeIf { g -> g.isNotBlank() } }.distinct() }
    val genres = remember(mine) { mine.mapNotNull { it.genre }.toSet().let { have -> LiveGenres.filter { it.first in have } } }
    val shown = remember(mine, filter, state.liveFavorites, state.liveRecents) {
        when {
            filter == "favorites" -> mine.filter { it.id in state.liveFavorites }
            filter == "recent" -> state.liveRecents.mapNotNull { byId[it] }.filter { chosen == null || it.source == chosen.id }
            filter.startsWith("genre:") -> mine.filter { it.genre == filter.removePrefix("genre:") }
            filter.startsWith("group:") -> mine.filter { it.group == filter.removePrefix("group:") }
            else -> mine
        }
    }
    val overview = view == "overview"
    fun programs(ch: LiveChannel) = guide[ch.id]?.takeIf { it.isNotEmpty() } ?: listOfNotNull(ch.now, ch.next)

    // What the page leads with: the overview's first card that's on now, or the channel last watched.
    val lead = remember(shelves, channels, now, state.liveRecents, overviewError, guide) {
        shelves?.asSequence()?.flatMap { it.tiles }?.firstOrNull { t -> t.channelId in byId && (t.program?.let { it.start <= now } ?: true) }
            ?: if (shelves == null && overviewError == null) null else (state.liveRecents.firstNotNullOfOrNull { byId[it] } ?: channels.firstOrNull())?.let { ch -> LiveTile(ch.id, programs(ch).firstOrNull { it.on(now) }) }
    }
    val preview = remember { LivePreview(context, { state.api }, state.scope) }
    DisposableEffect(preview) { onDispose { preview.release() } }
    // A sheet borrows the picture; the top of the page takes it back.
    val previewing = when {
        nav.live != null || nav.playing != null -> null
        schedule != null -> schedule
        options != null -> options?.takeIf { (it.program?.start ?: 0) <= now }?.let { byId[it.channelId] }
        finding -> null
        else -> lead?.let { byId[it.channelId] }
    }
    LaunchedEffect(previewing?.id) { preview.show(previewing, if (schedule != null || options != null) 300 else 700) }

    fun play(ch: LiveChannel, ids: List<String>? = null) {
        schedule = null
        options = null
        preview.stop()
        state.watchedChannel(ch.id)
        nav.live = LiveTarget(ch.id, null, ids ?: if (finding && query.isNotBlank()) null else shown.map { it.id }.takeIf { ch.id in it })
    }
    fun turn(n: Int) {
        from = maxOf(halfHour(now), from + n * (if (m.compact) Half else 2 * Half))
        if (from + (if (m.compact) 75 else 150) * 60 > until && until > 0) scope.launch {
            // The next few hours, when the guide is turned past what's loaded.
            val more = runCatching { state.api?.liveGuide(6, until) }.getOrNull() ?: return@launch
            guide = guide + more.associate { c -> c.id to (guide[c.id].orEmpty() + c.programs).distinctBy { it.start }.sortedBy { it.start } }
            until += 6 * 3600
        }
    }
    val tileMenu: @Composable (LiveTile, LiveChannel) -> Unit = { t, ch ->
        val fav = ch.id in state.liveFavorites
        MenuRow("Watch ${ch.name}", { play(ch) }, Icons.Rounded.PlayArrow)
        MenuRow(if (fav) "Remove channel from favorites" else "Add channel to favorites", { state.toggleLiveFavorite(ch.id) }, if (fav) Icons.Rounded.Star else Icons.Rounded.StarBorder)
        t.program?.takeIf { t.matchup == null && it.title.isNotBlank() }?.let { p ->
            val on = state.followsShow(p.title)
            MenuRow(if (on) "Stop following “${p.title}”" else "Follow “${p.title}”", { state.toggleLiveShow(p.title) }, if (on) Icons.Rounded.Check else Icons.Rounded.Add)
        }
        MenuRow("Details", { options = t }, Icons.Outlined.Info)
    }

    if (channels.isEmpty()) return Box(Modifier.fillMaxSize().pageTop()) {
        when {
            !loaded -> Loading()
            error != null -> EmptyState(Icons.Outlined.LiveTv, "Couldn’t load", error)
            else -> EmptyState(Icons.Outlined.LiveTv, "No channels", if (state.isAdmin) "Add channels in the server’s web console." else "The server owner hasn’t added any channels yet.")
        }
    }

    val list = rememberLazyListState()
    ArtworkPage(list)
    BackHandler(finding) { finding = false; query = "" }
    val logos = if (m.compact) 62.dp else 92.dp
    val span = (if (m.compact) 75 else 150) * 60L
    val row: @Composable (LiveChannel) -> Unit = { ch ->
        GuideRow(ch, programs(ch), now, from, span, logos, ch.id in state.liveFavorites, { schedule = ch }, { p -> if (p == null || p.on(now)) play(ch) else options = LiveTile(ch.id, p) }, ::turn) { p -> tileMenu(LiveTile(ch.id, p), ch) }
    }
    PullDown({ again++; state.refreshTick++ }) {
        LazyColumn(Modifier.fillMaxSize(), list, contentPadding = PaddingValues(bottom = 32.dp)) {
            item("hero") {
                val ch = lead?.let { byId[it.channelId] }
                // Out of the way while searching: the keyboard takes half the screen.
                if (finding || lead == null || ch == null) Spacer(Modifier.pageTop().height(24.dp))
                else LiveHero(lead, ch, now, preview, ch.id in state.liveFavorites, { play(ch) }, { state.toggleLiveFavorite(ch.id) }) { options = lead }
            }
            item("choices") {
                ChipRow(Modifier.padding(top = 10.dp)) {
                    Chip("Overview", overview) { view = "overview"; finding = false; query = "" }
                    Chip("Guide", !overview) { view = "guide" }
                    if (!overview) {
                        Box(Modifier.padding(horizontal = 3.dp).width(1.dp).height(20.dp).background(Color.White.copy(alpha = 0.16f)))
                        Chip("Search", finding, Icons.Rounded.Search) { finding = !finding; query = "" }
                        // A group belongs to one provider's playlist.
                        if (providers.size > 1) ChipMenu(Icons.Outlined.Dns, listOf("" to "All providers") + providers.map { it.id to it.name }, chosen?.id ?: "") { provider = it; if (filter.startsWith("group:")) filter = "all" }
                        ChipMenu(Icons.Rounded.Tune, listOf("all" to "All channels") + (if (state.liveRecents.isEmpty()) emptyList() else listOf("recent" to "Recent")) + genres.map { "genre:${it.first}" to it.second },
                            if (filter == "favorites" || filter.startsWith("group:")) "all" else filter) { filter = it }
                        Chip("Favorites", filter == "favorites") { filter = if (filter == "favorites") "all" else "favorites" }
                        if (groups.size > 1) ChipMenu(Icons.Outlined.Folder, listOf("" to "Groups") + groups.map { "group:$it" to it }, if (filter.startsWith("group:")) filter else "") { filter = it.ifEmpty { "all" } }
                    }
                }
            }
            if (finding && !overview) item("find") { FindField("Search channels and shows", query, { query = it }, Modifier.padding(horizontal = m.gutter).padding(top = 12.dp).widthIn(max = 520.dp)) }
            item("gap") { Gap(20.dp) }
            when {
                overview -> {
                    val all = shelves?.map { sh -> sh to sh.tiles.filter { it.channelId in byId }.distinctBy { "${it.channelId}:${it.program?.start}" } }?.filter { it.second.isNotEmpty() }
                    if (all == null) item("wait") { if (overviewError != null) EmptyState(Icons.Outlined.LiveTv, "No overview", overviewError, Modifier.fillMaxWidth().padding(top = 40.dp)) else Loading(Modifier.fillMaxWidth().height(160.dp)) }
                    else if (all.isEmpty()) item("none") { EmptyState(Icons.Outlined.LiveTv, "Nothing to show yet", "Once the guide has loaded, games, your shows and what’s on gather here.", Modifier.fillMaxWidth().padding(top = 40.dp)) }
                    else items(all, { "shelf:${it.first.id}" }) { (sh, tiles) ->
                        Shelf(sh.title, modifier = Modifier.padding(bottom = 26.dp)) {
                            items(tiles, { "${it.channelId}:${it.program?.start}" }) { t ->
                                val ch = byId.getValue(t.channelId)
                                Tappable({ if ((t.program?.start ?: 0) > now) options = t else play(ch, tiles.map { it.channelId }.distinct()) }, t.name(ch), Modifier.width(if (m.compact) 220.dp else 256.dp), { tileMenu(t, ch) }) { TileCard(t, ch, now) }
                            }
                        }
                    }
                }
                finding && query.isNotBlank() -> {
                    val r = results
                    val found = r?.channels.orEmpty().mapNotNull { byId[it.id] }
                    val airings = r?.airings.orEmpty().mapNotNull { a -> byId[a.channelId]?.let { it to a.program } }
                    if (r == null) item("wait") { Loading(Modifier.fillMaxWidth().height(120.dp)) }
                    else if (found.isEmpty() && airings.isEmpty()) item("none") { EmptyState(Icons.Rounded.Search, "Nothing matches “${query.trim()}”", null, Modifier.fillMaxWidth().padding(top = 40.dp)) }
                    if (found.isNotEmpty()) {
                        item("h1") { Words("Channels", 17.sp, Modifier.padding(horizontal = m.gutter).padding(bottom = 8.dp), heading = true) }
                        items(found, { "f:${it.id}" }) { row(it) }
                    }
                    if (airings.isNotEmpty()) {
                        item("h2") { Words("Shows", 17.sp, Modifier.padding(horizontal = m.gutter).padding(top = 18.dp, bottom = 6.dp), heading = true) }
                        items(airings) { (ch, p) -> AiringRow(p, ch, now) { if (p.on(now)) play(ch) else options = LiveTile(ch.id, p) } }
                    }
                }
                else -> {
                    item("times") {
                        Row(Modifier.fillMaxWidth().padding(horizontal = m.gutter), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Words(if (sameDay(from, System.currentTimeMillis() / 1000)) "Today" else java.text.SimpleDateFormat("EEEE", Locale.getDefault()).format(Date(from * 1000)), 17.sp, Modifier.weight(1f), heading = true)
                            if (from > halfHour(now)) Capsule("Now", { from = halfHour(now) }, height = 36.dp)
                            RoundButton(Icons.AutoMirrored.Rounded.KeyboardArrowLeft, "Earlier", { turn(-1) }, size = 36.dp, enabled = from > halfHour(now))
                            RoundButton(Icons.AutoMirrored.Rounded.KeyboardArrowRight, "Later", { turn(1) }, size = 36.dp)
                        }
                    }
                    if (shown.isEmpty()) item("none") {
                        if (filter == "favorites") EmptyState(Icons.Rounded.StarBorder, "No favorites yet", "Hold a channel in the guide to add it.", Modifier.fillMaxWidth().padding(top = 40.dp))
                        else EmptyState(Icons.Outlined.LiveTv, "No channels here", null, Modifier.fillMaxWidth().padding(top = 40.dp))
                    } else {
                        item("ruler") { Ruler(from, span, Modifier.padding(start = m.gutter + logos, top = 8.dp, bottom = 6.dp)) }
                        items(shown, { "g:${it.id}" }) { row(it) }
                    }
                }
            }
        }
    }

    schedule?.let { ch -> ScheduleSheet(ch, programs(ch), now, preview, { schedule = null }) { play(ch) } }
    options?.let { t ->
        val ch = byId[t.channelId] ?: return@let
        OptionsSheet(t, ch, now, preview, { options = null }, { options = null; schedule = ch }) { play(ch) }
    }
}

/** The art behind the top of the page, with its channel playing muted over it once there's a picture. */
@Composable
private fun LiveHero(t: LiveTile, ch: LiveChannel, now: Long, preview: LivePreview, fav: Boolean, watch: () -> Unit, star: () -> Unit, details: () -> Unit) {
    val m = metrics()
    HeroBox(null, small = !m.compact, art = {
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val picture = if (m.compact) maxOf(maxHeight * 0.68f, maxWidth * 9f / 16f) else maxHeight
            val match = t.matchup
            if (match != null) MatchupArt(match, if (m.compact) 104.dp else 150.dp, Modifier.fillMaxSize(), maxHeight * (if (m.compact) 0.36f else 0.12f), if (m.compact) 0.dp else maxWidth * 0.4f)
            else LiveTileArt(t, ch, true, Modifier.fillMaxWidth().height(picture), bug = false)
            Box(Modifier.fillMaxWidth().height(picture).clipToBounds()) { LivePicture(preview, ch) }
        }
    }) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
            TileBadges(t, now)
            Words(listOfNotNull(ch.number, ch.name).joinToString(" · "), 13.sp, weight = FontWeight.Medium, lines = 1)
        }
        Words(t.name(ch), m.heroTitle.sp, Modifier.padding(top = 10.dp), heading = true, lines = 2, align = heroAlign())
        t.program?.let { Words(timing(it, now), 15.sp, Modifier.padding(top = 8.dp), color = Wren.cream.copy(alpha = 0.8f), lines = 1) }
        Row(Modifier.padding(top = 16.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Capsule("Watch live", watch, primary = true, icon = Icons.Rounded.PlayArrow)
            RoundButton(if (fav) Icons.Rounded.Star else Icons.Rounded.StarBorder, if (fav) "Remove channel from favorites" else "Add channel to favorites", star, size = 46.dp, on = fav)
            RoundButton(Icons.Outlined.Info, "Details", details, size = 46.dp)
        }
    }
}

/** A channel's muted live picture, faded in once it's moving. */
@Composable
private fun BoxScope.LivePicture(preview: LivePreview, ch: LiveChannel) {
    if (preview.channelId != ch.id) return
    val alpha by animateFloatAsState(if (preview.showing) 1f else 0f, label = "preview")
    AndroidView({ ctx -> (LayoutInflater.from(ctx).inflate(com.wrentv.core.R.layout.live_preview, null) as PlayerView).apply { player = preview.player } }, Modifier.matchParentSize().alpha(alpha), onRelease = { it.player = null })
}

// The guide

/** The half hours across the guide. */
@Composable
private fun Ruler(from: Long, span: Long, modifier: Modifier) {
    BoxWithConstraints(modifier.fillMaxWidth().height(17.dp)) {
        for (i in 0..(span / Half)) {
            val x = maxWidth * (i * Half / span.toFloat())
            if (x < maxWidth - 30.dp) Words(clock(from + i * Half), 12.sp, Modifier.offset(x = x + 2.dp), color = Wren.secondary, lines = 1)
        }
    }
}

@Composable
private fun GuideRow(ch: LiveChannel, programs: List<LiveProgram>, now: Long, from: Long, span: Long, logos: Dp, fav: Boolean, schedule: () -> Unit, open: (LiveProgram?) -> Unit, turn: (Int) -> Unit, menu: @Composable (LiveProgram?) -> Unit) {
    val m = metrics()
    Row(Modifier.padding(start = m.gutter, bottom = 4.dp).height(RowHeight)) {
        Press(schedule, Modifier.width(logos).fillMaxHeight(), RoundedCornerShape(8.dp), label = "${ch.name}, schedule", ring = false) {
            Column(Modifier.align(Alignment.CenterStart).width(logos - 10.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(2.dp)) {
                ChannelLogo(ch.logo, ch.name, Modifier.size(if (m.compact) 42.dp else 56.dp, 28.dp))
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(3.dp)) {
                    if (fav) Symbol(Icons.Rounded.Star, 11.dp, Wren.star)
                    ch.number?.let { Words(it, 11.sp, color = Wren.secondary, lines = 1) }
                }
            }
        }
        BoxWithConstraints(Modifier.weight(1f).fillMaxHeight().clipToBounds()
            .pointerInput(from) {
                var moved = 0f
                detectHorizontalDragGestures({ moved = 0f }, { if (kotlin.math.abs(moved) > 50.dp.toPx()) turn(if (moved < 0) 1 else -1) }) { _, d -> moved += d }
            }
            .drawWithContent {
                drawContent()
                val x = (now - from) / span.toFloat() * size.width
                // Runs on through the gap to the next row, as one line down the guide.
                if (x in 0f..size.width) drawRect(Wren.ember, Offset(x, 0f), Size(1.5.dp.toPx(), size.height))
            }) {
            fun x(t: Long) = maxWidth * ((t - from) / span.toFloat()).coerceIn(0f, 1f)
            val on = programs.filter { it.end > from && it.start < from + span }
            if (on.isEmpty()) GuideBlock(ch, null, now, 0.dp, maxWidth, { open(null) }) { menu(null) }
            on.forEach { p -> androidx.compose.runtime.key(p.start) { GuideBlock(ch, p, now, x(p.start), x(p.end) - x(p.start), { open(p) }) { menu(p) } } }
        }
    }
}

@Composable
private fun GuideBlock(ch: LiveChannel, p: LiveProgram?, now: Long, left: Dp, width: Dp, open: () -> Unit, menu: @Composable () -> Unit) {
    val airing = p == null || p.on(now)
    Box(Modifier.offset(x = left)) {
        Tappable(open, "${p?.title ?: ch.name}, ${ch.name}${if (p != null) ", ${timing(p, now)}" else ""}", Modifier.width((width - 3.dp).coerceAtLeast(0.dp)), { menu() }) {
            Column(Modifier.fillMaxWidth().height(RowHeight).background(Wren.cream.copy(alpha = if (airing) 0.13f else 0.05f), RoundedCornerShape(8.dp)).padding(horizontal = if (width > 40.dp) 9.dp else 0.dp), verticalArrangement = Arrangement.spacedBy(2.dp, Alignment.CenterVertically)) {
                // A sliver has no room for words.
                if (width > 40.dp) {
                    Words(p?.title ?: ch.name, 13.5.sp, weight = if (airing) FontWeight.SemiBold else FontWeight.Medium, lines = 1)
                    Words(if (p == null) "No guide" else if (airing) minutesLeft(p, now) else clock(p.start), 12.sp, color = Wren.secondary, lines = 1)
                }
            }
        }
    }
}

@Composable
private fun AiringRow(p: LiveProgram, ch: LiveChannel, now: Long, open: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = open).padding(horizontal = metrics().gutter, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        LiveTileArt(LiveTile(ch.id, p), ch, false, Modifier.size(96.dp, 54.dp).clip(RoundedCornerShape(6.dp)), bug = false)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Words(p.title, 15.sp, weight = FontWeight.SemiBold, lines = 1)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                if (p.on(now)) LiveBadge("ON NOW", Wren.ember)
                if (p.isNew) LiveBadge("NEW", Color.White.copy(alpha = 0.22f))
                Words(listOfNotNull(p.episode?.takeIf { it.isNotEmpty() }, ch.name, if (p.on(now)) null else startsAt(p.start, now)).joinToString(" · "), 12.5.sp, color = Wren.secondary, lines = 1)
            }
        }
    }
}

// Sheets

/** What a channel is showing over the next hours. */
@Composable
private fun ScheduleSheet(ch: LiveChannel, programs: List<LiveProgram>, now: Long, preview: LivePreview, close: () -> Unit, watch: () -> Unit) = Sheet(close) {
    val state = LocalAppState.current
    val fav = ch.id in state.liveFavorites
    Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp).padding(bottom = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        ChannelLogo(ch.logo, ch.name, Modifier.size(48.dp, 30.dp))
        Words(ch.name, 19.sp, Modifier.weight(1f), heading = true, lines = 1)
        RoundButton(if (fav) Icons.Rounded.Star else Icons.Rounded.StarBorder, if (fav) "Remove from favorites" else "Add to favorites", { state.toggleLiveFavorite(ch.id) }, on = fav)
    }
    Press(watch, Modifier.fillMaxWidth(), RoundedCornerShape(12.dp), label = "Watch ${ch.name}", ring = false) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f)) {
            LiveTileArt(LiveTile(ch.id, programs.firstOrNull { it.on(now) }), ch, true, Modifier.fillMaxSize(), bug = false)
            LivePicture(preview, ch)
            Box(Modifier.align(Alignment.BottomStart).padding(12.dp)) { LiveBadge("LIVE", Wren.live) }
            Box(Modifier.align(Alignment.BottomEnd).padding(10.dp).size(42.dp).background(Color.Black.copy(alpha = 0.5f), CircleShape), contentAlignment = Alignment.Center) { Symbol(Icons.Rounded.PlayArrow, 26.dp, Color.White) }
        }
    }
    if (programs.isEmpty()) Words("This channel has no guide.", 15.sp, Modifier.padding(16.dp), color = Wren.secondary)
    programs.filter { it.end > now }.forEachIndexed { i, p ->
        if (i > 0) RowLine(4.dp)
        Column(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Words(startsAt(p.start, now), 12.5.sp, color = Wren.secondary, lines = 1)
                if (p.on(now)) LiveBadge("ON NOW", Wren.ember)
                if (p.isLive) LiveBadge("LIVE", Wren.live)
                if (p.isNew) LiveBadge("NEW", Color.White.copy(alpha = 0.22f))
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Words(p.title, 16.sp, Modifier.weight(1f), weight = FontWeight.SemiBold, lines = 2)
                val on = state.followsShow(p.title)
                if (p.title.isNotBlank()) Capsule(if (on) "Following" else "Follow", { state.toggleLiveShow(p.title) }, icon = if (on) Icons.Rounded.Check else Icons.Rounded.Add, height = 34.dp)
            }
            p.episode?.takeIf { it.isNotEmpty() }?.let { Words(it, 13.sp, color = Wren.secondary) }
            p.description?.takeIf { it.isNotEmpty() }?.let { Words(it, 14.sp, color = Wren.secondary, lines = 3) }
            if (p.on(now)) Box(Modifier.padding(top = 4.dp).fillMaxWidth().height(3.dp).background(Wren.cream.copy(alpha = 0.16f), CircleShape)) { Box(Modifier.fillMaxWidth(p.progress(now)).height(3.dp).background(Wren.ember, CircleShape)) }
        }
    }
}

/** A card's details and what can be done with it: watch, favorite the channel, follow the show. */
@Composable
private fun OptionsSheet(t: LiveTile, ch: LiveChannel, now: Long, preview: LivePreview, close: () -> Unit, schedule: () -> Unit, watch: () -> Unit) = Sheet(close, whole = true) {
    val state = LocalAppState.current
    val p = t.program
    val upcoming = p != null && p.start > now
    Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(12.dp))) {
        LiveTileArt(t, ch, true, Modifier.fillMaxSize())
        if (!upcoming) LivePicture(preview, ch)
    }
    Column(Modifier.padding(start = 10.dp, end = 10.dp, top = 16.dp, bottom = 14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
            TileBadges(t, now)
            Words(listOfNotNull(ch.number, ch.name).joinToString(" · "), 13.5.sp, color = Wren.secondary, lines = 1)
        }
        Words(t.matchup?.let { "${it.away.name} at ${it.home.name}" } ?: p?.title ?: ch.name, 20.sp, heading = true)
        if (p != null) Words(timing(p, now), 15.sp, color = Wren.secondary)
        p?.description?.takeIf { it.isNotEmpty() }?.let { Words(it, 15.sp, color = Wren.cream.copy(alpha = 0.85f)) }
    }
    Capsule(if (upcoming) "Watch ${ch.name} now" else "Watch live", watch, Modifier.fillMaxWidth().padding(bottom = 8.dp), primary = true, icon = Icons.Rounded.PlayArrow, wide = true)
    if (p != null && t.matchup == null && p.title.isNotBlank()) {
        val on = state.followsShow(p.title)
        MenuRow(if (on) "Stop following this" else "Follow this", { state.toggleLiveShow(p.title) }, if (on) Icons.Rounded.Check else Icons.Rounded.Add, "Its airings, on any channel, gather on the overview", keepsOpen = true)
    }
    val fav = ch.id in state.liveFavorites
    MenuRow(if (fav) "Remove channel from favorites" else "Add channel to favorites", { state.toggleLiveFavorite(ch.id) }, if (fav) Icons.Rounded.Star else Icons.Rounded.StarBorder, keepsOpen = true)
    MenuRow("Channel schedule", schedule, Icons.Outlined.CalendarMonth, keepsOpen = true)
}

// Pieces

private fun LiveProgram.on(now: Long) = start <= now && now < end

private fun LiveTile.name(ch: LiveChannel) = matchup?.let { "${it.away.short ?: it.away.name} at ${it.home.short ?: it.home.name}" } ?: program?.title ?: ch.name

/** "7:00 PM", the way this device writes times. */
fun clock(t: Long): String = java.text.DateFormat.getTimeInstance(java.text.DateFormat.SHORT).format(Date(t * 1000))

private fun day(t: Long) = Calendar.getInstance().apply { timeInMillis = t * 1000 }.let { it.get(Calendar.YEAR) * 1000 + it.get(Calendar.DAY_OF_YEAR) }

private fun sameDay(a: Long, b: Long) = day(a) == day(b)

/** "7:00 PM", "Tomorrow 7:00 PM" or "Sat 7:00 PM". */
private fun startsAt(t: Long, now: Long): String = when {
    sameDay(t, now) -> clock(t)
    sameDay(t, now + 86_400) -> "Tomorrow ${clock(t)}"
    else -> "${DateFormat.format("EEE", t * 1000)} ${clock(t)}"
}

private fun minutesLeft(p: LiveProgram, now: Long) = "${(p.end - now).coerceAtLeast(0) / 60} min left"

/** When a programme is on, said for where it is in time. */
private fun timing(p: LiveProgram, now: Long) = if (p.start > now) "${startsAt(p.start, now)} – ${clock(p.end)}" else "${clock(p.start)} – ${clock(p.end)} · ${minutesLeft(p, now)}"

/** A small filled tag: LIVE, NEW, ON NOW. */
@Composable
private fun LiveBadge(text: String, color: Color) = Words(text, 10.sp, Modifier.background(color, RoundedCornerShape(4.dp)).padding(horizontal = 6.dp, vertical = 1.5.dp), weight = FontWeight.Bold, color = Color.White, lines = 1)

/** A tile's tags: its start time when it's coming up, else LIVE and NEW; and the league. */
@Composable
private fun TileBadges(t: LiveTile, now: Long, modifier: Modifier = Modifier) {
    val p = t.program
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        if (p != null && p.start > now) LiveBadge(startsAt(p.start, now), Color.Black.copy(alpha = 0.75f))
        else if (p != null) {
            if (p.isLive) LiveBadge("LIVE", Wren.live)
            if (p.isNew) LiveBadge("NEW", Color.White.copy(alpha = 0.22f))
        }
        t.matchup?.league?.takeIf { it.isNotEmpty() }?.let { LiveBadge(it.uppercase(), Color.White.copy(alpha = 0.22f)) }
    }
}

/** A card on an overview shelf. */
@Composable
private fun TileCard(t: LiveTile, ch: LiveChannel, now: Long) {
    val p = t.program
    val airing = p?.on(now) == true
    Column {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(10.dp))) {
            LiveTileArt(t, ch, false, Modifier.fillMaxSize())
            TileBadges(t, now, Modifier.padding(8.dp))
            if (airing) Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(3.dp).background(Color.White.copy(alpha = 0.2f))) { Box(Modifier.fillMaxWidth(p.progress(now)).fillMaxHeight().background(Wren.ember)) }
        }
        Words(t.name(ch), 15.sp, Modifier.padding(top = 7.dp), weight = FontWeight.SemiBold, lines = 1)
        Words(if (airing) "${ch.name} · ${minutesLeft(p, now)}" else if (p != null) ch.name else ch.group.orEmpty(), 12.5.sp, color = Wren.secondary, lines = 1)
    }
}

/** A tile's picture: the matchup, the programme's art over its channel's logo, or the logo alone. */
@Composable
private fun LiveTileArt(t: LiveTile, ch: LiveChannel, big: Boolean, modifier: Modifier = Modifier, bug: Boolean = true) {
    val api = LocalAppState.current.api
    val art = (t.art ?: t.program?.icon)?.takeIf { it.isNotEmpty() }?.let { if (it.startsWith("http")) it else api?.absolute(it) }
    val match = t.matchup
    Box(modifier.clipToBounds().drawBehind { drawRect(Brush.radialGradient(listOf(Color(0xFF333333), Color(0xFF0F0F0F)), Offset.Zero, maxOf(size.width, 1f))) }) {
        if (match != null) MatchupArt(match, if (big) 92.dp else 62.dp, Modifier.fillMaxSize())
        else {
            // Under the art, so a picture that doesn't load leaves the channel.
            ChannelLogo(ch.logo, ch.name, Modifier.align(Alignment.Center).fillMaxSize(0.38f))
            if (art != null) AsyncImage(art, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
        }
        // Which channel it's on, like a network's bug.
        if (bug && (match != null || art != null)) Box(Modifier.align(Alignment.BottomEnd).padding(8.dp).background(Color.Black.copy(alpha = 0.6f), RoundedCornerShape(6.dp)).padding(3.dp)) { ChannelLogo(ch.logo, ch.name, Modifier.size(if (big) 60.dp else 44.dp, if (big) 34.dp else 26.dp)) }
    }
}

private fun teamColor(t: LiveTeam): Color? = t.color?.takeIf { it.length == 6 }?.toLongOrNull(16)?.let { Color(0xFF000000 or it) }

/** Two teams, each on its own colour. [lift] is room kept clear under the logos, [push] to the left of them. */
@Composable
private fun MatchupArt(m: LiveMatchup, mark: Dp, modifier: Modifier = Modifier, lift: Dp = 0.dp, push: Dp = 0.dp) {
    val away = teamColor(m.away) ?: Color(0xFF2B2933)
    val home = teamColor(m.home) ?: Color(0xFF3B3542)
    Row(modifier.drawBehind {
        drawRect(home)
        val split = push.toPx() + (size.width - push.toPx()) / 2
        val lean = minOf(size.width, size.height) * 0.16f
        drawPath(Path().apply { moveTo(0f, 0f); lineTo(split + lean, 0f); lineTo(split - lean, size.height); lineTo(0f, size.height); close() }, away)
        drawRect(Color.Black.copy(alpha = 0.14f))
    }.padding(start = push, bottom = lift), verticalAlignment = Alignment.CenterVertically) {
        listOf(m.away, m.home).forEach { t -> Box(Modifier.weight(1f), contentAlignment = Alignment.Center) { TeamMark(t, mark) } }
    }
}

@Composable
private fun TeamMark(t: LiveTeam, size: Dp) {
    val initials = @Composable {
        Box(Modifier.fillMaxSize().background(Color.White.copy(alpha = 0.16f), CircleShape), contentAlignment = Alignment.Center) {
            Words(t.name.split(' ').filter { it.isNotEmpty() }.take(2).joinToString("") { it.take(1) }.uppercase(), (size.value * 0.32f).sp, heading = true, color = Color.White, align = TextAlign.Center)
        }
    }
    val logo = t.logo?.takeIf { it.isNotEmpty() }
    Box(Modifier.size(size)) { if (logo == null) initials() else SubcomposeAsyncImage(logo, t.name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit, error = { initials() }) }
}

/** A channel's logo, or its initials when it has none. */
@Composable
fun ChannelLogo(logo: String?, name: String, modifier: Modifier) {
    val api = LocalAppState.current.api
    val url = logo?.takeIf { it.isNotEmpty() }?.let { if (it.startsWith("http")) it else api?.absolute(it) }
    val initials = @Composable {
        Box(Modifier.fillMaxSize().background(Color.White.copy(alpha = 0.08f), RoundedCornerShape(6.dp)), contentAlignment = Alignment.Center) {
            Words(name.split(' ').filter { it.isNotEmpty() }.take(2).joinToString("") { it.take(1) }.uppercase(), 12.sp, weight = FontWeight.Bold, color = Wren.secondary, lines = 1)
        }
    }
    Box(modifier) { if (url == null) initials() else SubcomposeAsyncImage(url, name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit, error = { initials() }) }
}
