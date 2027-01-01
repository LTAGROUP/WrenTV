package com.wrentv.tv.ui

import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.os.SystemClock
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.foundation.focusGroup
import kotlinx.coroutines.android.awaitFrame
import kotlinx.coroutines.delay
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.PlainHttp
import com.wrentv.tv.data.WatchNext
import com.wrentv.tv.data.isKids
import com.wrentv.tv.update.Updater
import kotlinx.coroutines.launch
import com.wrentv.tv.player.LivePlayerScreen
import com.wrentv.tv.player.PlayerScreen
import com.wrentv.tv.ui.screens.CollectionDetailScreen
import com.wrentv.tv.ui.screens.WatchlistGridScreen
import com.wrentv.tv.ui.screens.WatchlistScreen
import com.wrentv.tv.ui.screens.CalendarScreen
import com.wrentv.tv.ui.screens.CatalogScreen
import com.wrentv.tv.ui.screens.LibraryTitlesScreen
import com.wrentv.tv.ui.screens.CollectionsScreen
import com.wrentv.tv.ui.screens.ConnectScreen
import com.wrentv.tv.ui.screens.DetailScreen
import com.wrentv.tv.ui.screens.DownloadsScreen
import com.wrentv.tv.ui.screens.GenreItemsScreen
import com.wrentv.tv.ui.screens.HomeScreen
import com.wrentv.tv.ui.screens.HubScreen
import com.wrentv.tv.ui.screens.PersonScreen
import com.wrentv.tv.ui.screens.StudioScreen
import com.wrentv.tv.ui.screens.KindScreen
import com.wrentv.tv.ui.screens.LayoutEditorScreen
import com.wrentv.tv.ui.screens.LayoutsScreen
import com.wrentv.tv.ui.screens.MyCatalogsScreen
import com.wrentv.tv.ui.screens.LibraryScreen
import com.wrentv.tv.ui.screens.LiveTvScreen
import com.wrentv.tv.ui.screens.SearchScreen
import com.wrentv.tv.ui.screens.SettingsScreen
import com.wrentv.tv.ui.screens.StreamTitleScreen
import com.wrentv.tv.ui.screens.TrailerScreen

/** Whether the top bar shows: pages hide it once scrolled down. */
class TopBarState {
    var atTop by mutableStateOf(true)
    /** Focus is in the bar; pages scroll back to the top to meet it. */
    var focused by mutableStateOf(false)
}

val LocalTopBar = compositionLocalOf { TopBarState() }

/** Pages report their list's scroll so the top bar can step aside. */
@Composable
fun ReportScroll(list: LazyListState) {
    val bar = LocalTopBar.current
    LaunchedEffect(list) {
        snapshotFlow { list.firstVisibleItemIndex == 0 && list.firstVisibleItemScrollOffset < 40 }.collect { bar.atTop = it }
    }
    LaunchedEffect(list) { snapshotFlow { bar.focused }.collect { if (it) list.animateScrollToItem(0) } }
}

@Composable
fun ReportScroll(grid: LazyGridState) {
    val bar = LocalTopBar.current
    LaunchedEffect(grid) {
        snapshotFlow { grid.firstVisibleItemIndex == 0 && grid.firstVisibleItemScrollOffset < 40 }.collect { bar.atTop = it }
    }
    LaunchedEffect(grid) { snapshotFlow { bar.focused }.collect { if (it) grid.animateScrollToItem(0) } }
}

/** Room at the top of a page for the floating bar. */
val TopBarSpace = 84.dp

@Composable
fun WrenApp(state: AppState) {
    // Someone else's pages start afresh.
    val nav = remember(state.user?.id) { Navigator() }
    val notices = remember { Notices() }
    val context = LocalContext.current.applicationContext
    LaunchedEffect(state) {
        state.onForgetViewer = {
            PageCache.values.clear()
            state.scope.launch { runCatching { WatchNext.clear(context) } }
        }
    }
    WrenTheme {
        CompositionLocalProvider(LocalAppState provides state, LocalNavigator provides nav, LocalNotices provides notices) {
            Box(Modifier.fillMaxSize().background(Wren.background)) {
                when {
                    state.restoring -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { Spinner() }
                    // Asking who's watching: there's nothing behind it.
                    state.profiles.waiting != null -> {}
                    state.user == null -> SignedOut(nav)
                    else -> Main(state, nav)
                }
                ProfileLayer(state, notices::show)
                notices.Host()
                state.plainHttp.question?.let { q ->
                    ConfirmPanel(PlainHttp.TITLE, q.message, "Connect anyway", { state.plainHttp.answer(false) }, destructive = true) { state.plainHttp.answer(true) }
                }
            }
        }
    }
}

/** Before signing in, downloads still play. */
@Composable
private fun SignedOut(nav: Navigator) {
    val route = nav.stack.lastOrNull()
    BackHandler(enabled = route != null) { nav.back() }
    CompositionLocalProvider(LocalRouteKey provides (route?.key ?: "connect")) {
        when (route) {
            is Route.Player -> PlayerScreen(route.target)
            Route.Downloads -> DownloadsScreen()
            else -> ConnectScreen()
        }
    }
    // An app too old to sign in can still be updated.
    AskToUpdate(route == null)
}

/**
 * wrentv://play/<id> plays (the Play Next row), wrentv://item/<id> opens the
 * details page (system search), wrentv://search?q=… searches (voice).
 * Back from any of them lands on Home.
 */
@Composable
private fun OpenLinks(state: AppState, nav: Navigator) {
    val notices = LocalNotices.current
    LaunchedEffect(state.link) {
        val link = state.link ?: return@LaunchedEffect
        state.link = null
        val id = link.lastPathSegment
        when (link.host) {
            "play" -> {
                val d = runCatching { state.api?.item(id ?: return@LaunchedEffect) }.getOrNull()
                if (d == null) { notices.show("Couldn't open that title."); return@LaunchedEffect }
                nav.select(Route.Home)
                nav.push(Route.Detail(d.item.id, d.item))
                nav.play(d.item.playTarget(d.show?.title))
            }
            "item" -> if (id != null) { nav.select(Route.Home); nav.push(Route.Detail(id)) }
            "search" -> { state.searchSeed = link.getQueryParameter("q"); nav.select(Route.Search) }
        }
    }
}

/**
 * On Home with nowhere left to go back to, Back twice within two seconds
 * asks whether to leave the app. Everywhere else Back goes back as usual.
 */
@Composable
private fun ExitOnDoubleBack(nav: Navigator) {
    val notices = LocalNotices.current
    val context = LocalContext.current
    var last by remember { mutableLongStateOf(0L) }
    var asking by remember { mutableStateOf(false) }
    BackHandler(enabled = nav.atTop && nav.tab == Route.Home && !asking) {
        val now = SystemClock.uptimeMillis()
        if (now - last < 2000) {
            last = 0L
            asking = true
        } else {
            last = now
            notices.show("Press Back again to exit")
        }
    }
    if (asking) {
        Panel({ asking = false }, "Do you want to exit Wren TV?", width = 520.dp) {
            val no = remember { FocusRequester() }
            LaunchedEffect(Unit) { awaitFrame(); runCatching { no.requestFocus() } }
            Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                PillButton("No", { asking = false }, Modifier.focusRequester(no))
                PillButton("Yes", { asking = false; context.findActivity()?.finish() }, primary = true)
            }
        }
    }
}

/** Offers a new version of the app, on Home only: it never comes up over a title or while something plays. */
@Composable
private fun AskToUpdate(quietMoment: Boolean) {
    val u = Updater.offer
    if (u == null || !quietMoment || !Updater.asks) return
    val p = Updater.progress
    Panel({ if (p == null) Updater.putOff() }, "Wren TV ${u.version} is ready", width = 600.dp) {
        val first = remember { FocusRequester() }
        LaunchedEffect(Unit) { awaitFrame(); runCatching { first.requestFocus() } }
        Words(
            Updater.problem ?: if (Updater.needsAllowing) "Android will ask you to let Wren TV install apps. Turn that on once, then choose Update. You stay signed in."
            else "This TV has ${Updater.version}. Updating takes a moment, and you stay signed in.",
            16.sp, Modifier.padding(bottom = 22.dp), color = Wren.secondary,
        )
        Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            // Stays put while it downloads, so the remote keeps its place.
            PillButton(if (p != null) "Downloading… ${(p * 100).toInt()}%" else if (Updater.problem != null) "Try again" else "Update", { Updater.install() }, Modifier.focusRequester(first), primary = true)
            if (p == null) PillButton("Later", { Updater.putOff() })
        }
    }
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

@Composable
private fun Main(state: AppState, nav: Navigator) {
    val holder = rememberSaveableStateHolder()
    val bar = remember { TopBarState() }
    val ambient = remember { AmbientState() }
    val route = nav.current
    ambient.quiet = route is Route.Catalog || route is Route.LibraryTitles || route is Route.WatchlistGrid || route is Route.GenreItems || route == Route.Search
    BackHandler(enabled = nav.stack.isNotEmpty() || nav.tab != Route.Home) { nav.back() }
    ExitOnDoubleBack(nav)
    OpenLinks(state, nav)
    AskToUpdate(nav.atTop && nav.tab == Route.Home && state.link == null && state.profiles.page == null && !state.isKids)
    // A new page starts with the bar showing.
    LaunchedEffect(route) { bar.atTop = true }
    // Pages without a default focus (or still loading) would leave the first
    // remote press to land on the top bar; move focus into the page instead.
    val page = remember { FocusRequester() }
    var anyFocus by remember { mutableStateOf(false) }
    LaunchedEffect(route, anyFocus) {
        while (!anyFocus) {
            delay(400)
            nav.placing = true
            runCatching { page.requestFocus() }
            nav.placing = false
        }
    }
    CompositionLocalProvider(LocalTopBar provides bar, LocalRouteKey provides route.key, LocalAmbient provides ambient) {
        Box(Modifier.fillMaxSize().onFocusChanged { anyFocus = it.hasFocus }) {
            // Browsing pages take on the focused title's artwork.
            if (route == Route.Home || route == Route.Collections || route == Route.Calendar || route == Route.Movies || route == Route.Shows || route is Route.Library ||
                route is Route.Catalog || route is Route.LibraryTitles || route is Route.GenreItems || route == Route.Search ||
                route is Route.Hub || route is Route.Collection || route is Route.Watchlist || route is Route.WatchlistGrid || route is Route.Person || route is Route.Studio) {
                AmbientBackdrop(route.key)
            }
            Box(Modifier.fillMaxSize().focusRequester(page).focusGroup()) {
                holder.SaveableStateProvider(route.key) { Page(route) }
            }
            if (nav.atTop && route !is Route.Player && route !is Route.LivePlayer) {
                // Scrolled pages fade the bar out but keep it focusable, so Up
                // from the first row still reaches it (and brings it back).
                val shown by animateFloatAsState(if (bar.atTop || bar.focused) 1f else 0f, label = "topbar")
                Box(
                    Modifier.onFocusChanged { bar.focused = it.hasFocus }
                        .graphicsLayer { alpha = shown; translationY = -(1 - shown) * size.height / 2 },
                ) { TopMenu(state, nav, page) }
            }
            Screensaver(allowed = state.screensaverOn && route !is Route.Player && route !is Route.LivePlayer && route !is Route.Trailer)
        }
    }
}

@Composable
private fun Page(route: Route) {
    when (route) {
        Route.Home -> HomeScreen()
        is Route.Catalog -> CatalogScreen(route.type)
        is Route.LibraryTitles -> LibraryTitlesScreen(route.id)
        Route.Movies -> KindScreen("movie")
        Route.Shows -> KindScreen("show")
        Route.Collections -> CollectionsScreen()
        Route.Calendar -> CalendarScreen()
        Route.Search -> SearchScreen()
        Route.LiveTv -> LiveTvScreen()
        Route.Downloads -> DownloadsScreen()
        Route.Settings -> SettingsScreen()
        is Route.Library -> LibraryScreen(route.id)
        Route.Layouts -> LayoutsScreen()
        Route.MyCatalogs -> MyCatalogsScreen()
        is Route.LayoutEditor -> LayoutEditorScreen(route.scope, route.title)
        is Route.Detail -> DetailScreen(route.itemId, route.seed)
        is Route.Collection -> CollectionDetailScreen(route.collection)
        Route.Watchlist -> WatchlistScreen()
        is Route.WatchlistGrid -> WatchlistGridScreen(route.shows)
        is Route.Hub -> HubScreen(route.id, route.name)
        is Route.Person -> PersonScreen(route.id, route.name)
        is Route.Studio -> StudioScreen(route.id, route.name)
        is Route.GenreItems -> GenreItemsScreen(route.genre, route.libraryId)
        is Route.StreamTitle -> StreamTitleScreen(route)
        is Route.Trailer -> TrailerScreen(route.youtubeKey, route.title)
        is Route.Player -> PlayerScreen(route.target)
        is Route.LivePlayer -> LivePlayerScreen(route.channelId, route.group, route.ids)
    }
}
