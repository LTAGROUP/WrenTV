package com.wrentv.phone.ui

import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.outlined.LiveTv
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.Tv
import androidx.compose.material.icons.outlined.VideoLibrary
import androidx.compose.material.icons.rounded.Home
import androidx.compose.material.icons.rounded.LiveTv
import androidx.compose.material.icons.rounded.MoreHoriz
import androidx.compose.material.icons.rounded.Movie
import androidx.compose.material.icons.rounded.Tv
import androidx.compose.material.icons.rounded.VideoLibrary
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.phone.player.LivePlayerScreen
import com.wrentv.phone.player.PlayerScreen
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.PlainHttp
import com.wrentv.tv.data.CollectionPager
import com.wrentv.tv.data.isKids
import com.wrentv.tv.ui.ProfileLayer
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenEasing
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.update.Updater

@Composable
fun WrenApp(state: AppState) {
    // Someone else's pages start afresh.
    val nav = remember(state.user?.id, state.profiles.waiting == null) { Navigator() }
    val scope = rememberCoroutineScope()
    val notices = remember { Notices(scope) }
    LaunchedEffect(state) { state.onForgetViewer = { CollectionPager.forgetAll() } }
    WrenTheme {
        CompositionLocalProvider(LocalAppState provides state, LocalNavigator provides nav, LocalNotices provides notices) {
            Box(Modifier.fillMaxSize().background(Wren.background)) {
                when {
                    state.restoring -> Loading()
                    // Asking who's watching: there's nothing behind it.
                    state.profiles.waiting != null -> {}
                    state.user == null -> ConnectScreen()
                    else -> MainScreen()
                }
                MenuDim()
                nav.playing?.let { key(it) { PlayerScreen(it) } }
                nav.live?.let { LivePlayerScreen(it) }
                nav.collecting?.let { CollectSheet(it) { nav.collecting = null } }
                // On Home or signing in, with nothing playing. An app too old to sign in can still be updated.
                AskToUpdate(!state.restoring && state.profiles.waiting == null && state.profiles.page == null && !state.isKids && nav.playing == null && nav.live == null && nav.collecting == null &&
                    (state.user == null || nav.tab == Tab.Home && nav.stack().isEmpty() && nav.search.isEmpty()))
                ProfileLayer(state, notices::show)
                notices.Host()
                AskAboutPlainHttp(state.plainHttp)
            }
        }
    }
}

/** Asks before signing in over a connection that isn't encrypted. Closing it is a no. */
@Composable
private fun AskAboutPlainHttp(plain: PlainHttp) {
    val q = plain.question ?: return
    Sheet({ plain.answer(false) }, PlainHttp.TITLE, whole = true) {
        Words(q.message, 15.sp, Modifier.padding(start = 10.dp, end = 10.dp, bottom = 18.dp), color = Wren.secondary)
        Capsule("Connect anyway", { plain.answer(true) }, danger = true, wide = true)
        Capsule("Cancel", { plain.answer(false) }, Modifier.padding(top = 10.dp), wide = true)
    }
}

/** Offers a new version of the app. */
@Composable
private fun AskToUpdate(quietMoment: Boolean) {
    val u = Updater.offer
    if (u == null || !quietMoment || !Updater.asks) return
    val p = Updater.progress
    Sheet({ if (p == null) Updater.putOff() }, "Wren TV ${u.version} is ready", whole = true) {
        Words(
            Updater.problem ?: if (Updater.needsAllowing) "Android will ask you to let Wren TV install apps. Turn that on once, then choose Update. You stay signed in."
            else "You have ${Updater.version}. Updating takes a moment, and you stay signed in.",
            15.sp, Modifier.padding(start = 10.dp, end = 10.dp, bottom = 18.dp), color = Wren.secondary,
        )
        Capsule(if (p != null) "Downloading… ${(p * 100).toInt()}%" else if (Updater.problem != null) "Try again" else "Update", { Updater.install() }, primary = true, wide = true)
        Capsule("Later", { Updater.putOff() }, Modifier.padding(top = 10.dp), enabled = p == null, wide = true)
    }
}

/** The server has live TV channels, and this isn't a kids' profile. */
val AppState.hasLiveTv: Boolean get() = liveTv && !isKids

/** The menu this viewer gets: servers that stream have movies and shows, others their libraries. */
private fun tabs(state: AppState, wide: Boolean): List<Tab> = buildList {
    add(Tab.Home)
    if (state.canStream) { add(Tab.Movies); add(Tab.Shows) } else add(Tab.Library)
    if (state.hasLiveTv) add(Tab.Live)
    if (wide) { add(Tab.Collections); add(Tab.Calendar); add(Tab.Watchlist) } else add(Tab.More)
}

private fun icon(t: Tab, on: Boolean): ImageVector = when (t) {
    Tab.Home -> if (on) Icons.Rounded.Home else Icons.Outlined.Home
    Tab.Movies -> if (on) Icons.Rounded.Movie else Icons.Outlined.Movie
    Tab.Shows -> if (on) Icons.Rounded.Tv else Icons.Outlined.Tv
    Tab.Library -> if (on) Icons.Rounded.VideoLibrary else Icons.Outlined.VideoLibrary
    Tab.Live -> if (on) Icons.Rounded.LiveTv else Icons.Outlined.LiveTv
    else -> Icons.Rounded.MoreHoriz
}

/** Five tabs on a phone, with the rest under More; on a tablet a menu along the top. */
@Composable
private fun MainScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val config = LocalConfiguration.current
    // A phone held sideways is wide but short, and keeps its tabs.
    val wide = config.screenWidthDp >= 600 && config.screenHeightDp >= 480
    LaunchedEffect(wide) { nav.fit(!wide) }
    val tabs = tabs(state, wide)
    LaunchedEffect(tabs, nav.tabs) { if (nav.tabs == !wide && nav.tab !in tabs && !(wide && nav.tab.underMore)) nav.open(Tab.Home) }
    val saver = rememberSaveableStateHolder()
    val scroll = remember { PageScroll() }

    BackHandler(nav.playing == null && nav.live == null && (nav.search.isNotEmpty() || nav.stack().isNotEmpty() || nav.tab != Tab.Home)) {
        if (nav.search.isNotEmpty()) nav.search = "" else if (!nav.back()) nav.select(Tab.Home)
    }

    CompositionLocalProvider(LocalTopMenu provides wide, LocalPageScroll provides scroll) {
        Column(Modifier.fillMaxSize()) {
            Box(Modifier.weight(1f).fillMaxWidth()) {
                val top = nav.entries().lastOrNull()
                AnimatedContent(Spot(nav.tab, nav.entries().size, top), contentKey = { it.key }, label = "page", transitionSpec = {
                    val forward = targetState.depth > initialState.depth
                    if (targetState.tab != initialState.tab || targetState.depth == initialState.depth) fadeIn(tween(180)) togetherWith fadeOut(tween(120))
                    else (fadeIn(tween(220)) + slideInHorizontally(tween(300, easing = WrenEasing)) { if (forward) it / 5 else -it / 8 }) togetherWith
                        (fadeOut(tween(140)) + slideOutHorizontally(tween(300, easing = WrenEasing)) { if (forward) -it / 8 else it / 5 })
                }) { spot ->
                    Box(Modifier.fillMaxSize().background(Wren.background).then(if (wide) Modifier else Modifier.consumeWindowInsets(WindowInsets.navigationBars))) {
                        saver.SaveableStateProvider(spot.key) { if (spot.top != null) RouteScreen(spot.top.route) else TabRoot(spot.tab) }
                    }
                }
                if (wide) {
                    val q = nav.search.trim()
                    androidx.compose.animation.AnimatedVisibility(q.isNotEmpty(), enter = fadeIn(tween(180)), exit = fadeOut(tween(180))) {
                        Box(Modifier.fillMaxSize().background(Wren.background)) { SearchResults(q, Modifier.pageTop()) }
                    }
                    TopMenu(tabs, scroll)
                }
            }
            if (!wide) TabBar(tabs)
        }
    }
}

/** Where the app is: a tab, and what's open in it. */
private class Spot(val tab: Tab, val depth: Int, val top: Entry?) { val key: Any get() = top?.id ?: tab.name }

@Composable
private fun TabBar(tabs: List<Tab>) {
    val nav = LocalNavigator.current
    Column(Modifier.fillMaxWidth().background(Wren.surface)) {
        Box(Modifier.fillMaxWidth().height(1.dp).background(Color.White.copy(alpha = 0.06f)))
        Row(Modifier.fillMaxWidth().navigationBarsPadding().height(58.dp)) {
            tabs.forEach { t ->
                val on = t == nav.tab
                val ink = if (on) Wren.emberText else Wren.secondary
                Column(
                    Modifier.weight(1f).height(58.dp).clickable(null, androidx.compose.material3.ripple(bounded = false), role = Role.Tab) { nav.select(t) }.semantics { selected = on }.padding(top = 8.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Symbol(icon(t, on), 25.dp, ink)
                    Words(t.label, 11.sp, Modifier.padding(top = 2.dp), weight = if (on) FontWeight.SemiBold else FontWeight.Medium, color = ink, lines = 1)
                }
            }
        }
    }
}

@Composable
private fun TabRoot(t: Tab) {
    when (t) {
        Tab.Home -> LayoutPageScreen("home", "Home", root = true) { HomeScreen() }
        Tab.Movies -> LayoutPageScreen("movies", "Movies", root = true, browseAll = Route.Catalog("movie")) { CatalogScreen("movie") }
        Tab.Shows -> LayoutPageScreen("shows", "TV Shows", root = true, browseAll = Route.Catalog("show")) { CatalogScreen("show") }
        Tab.Library -> LibrariesScreen()
        Tab.Live -> LiveTvScreen()
        Tab.Collections -> CollectionsScreen()
        Tab.Calendar -> CalendarScreen()
        Tab.Watchlist -> WatchlistScreen()
        Tab.Downloads -> DownloadsScreen()
        Tab.Dashboard -> DashboardScreen()
        Tab.Settings -> PreferencesScreen()
        Tab.More -> MoreScreen()
    }
}

@Composable
private fun RouteScreen(r: Route) {
    when (r) {
        is Route.Detail -> DetailScreen(r.id, r.seed)
        is Route.StreamTitle -> StreamTitleScreen(r)
        is Route.LibraryItems -> LibraryScreen(r.library)
        is Route.Collection -> CollectionScreen(r.id, r.name)
        is Route.Genre -> GenreScreen(r.genre, r.libraryId)
        is Route.DashboardPerson -> DashboardPersonScreen(r.id)
        Route.LinkTv -> LinkTvScreen()
        is Route.WatchlistGrid -> WatchlistGridScreen(r.shows)
        is Route.LibraryPage -> LayoutPageScreen("library:${r.library.id}", r.library.name, root = false, browseAll = Route.LibraryItems(r.library)) { LibraryScreen(r.library) }
        is Route.Catalog -> CatalogScreen(r.type)
        is Route.Hub -> HubScreen(r.id, r.name)
        is Route.Person -> PersonScreen(r.id, r.name)
        is Route.Studio -> StudioScreen(r.id, r.name)
        Route.Layouts -> LayoutsScreen()
        Route.MyCatalogs -> MyCatalogsScreen()
        is Route.LayoutEditor -> LayoutEditorScreen(r.scope, r.title)
        is Route.Page -> TabRoot(r.tab)
    }
}
