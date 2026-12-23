package com.wrentv.phone.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.clickable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.Alignment
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.material.icons.rounded.Bookmark
import androidx.compose.material.icons.rounded.CalendarMonth
import androidx.compose.material.icons.rounded.Collections
import androidx.compose.material.icons.rounded.Dashboard
import androidx.compose.material.icons.rounded.Settings
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.ArrowCircleDown
import androidx.compose.material.icons.rounded.Home
import androidx.compose.material.icons.rounded.LiveTv
import androidx.compose.material.icons.rounded.Menu
import androidx.compose.material.icons.rounded.Movie
import androidx.compose.material.icons.rounded.Tv
import androidx.compose.material.icons.rounded.VideoLibrary
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import com.wrentv.phone.player.LivePlayerScreen
import com.wrentv.phone.player.PlayerScreen
import com.wrentv.tv.data.AppState

@Composable
fun WrenApp(state: AppState) {
    val nav = remember { Navigator() }
    WrenTheme {
        CompositionLocalProvider(LocalAppState provides state, LocalNavigator provides nav) {
            Box(Modifier.fillMaxSize().background(Wren.background)) {
                when {
                    state.restoring -> Loading()
                    state.user == null -> ConnectScreen()
                    else -> MainScreen()
                }
                nav.playing?.let { PlayerScreen(it) }
                nav.live?.let { LivePlayerScreen(it) }
            }
            // Signing out or switching servers starts over at Home.
            LaunchedEffect(state.user?.id, state.server?.machineId) { if (state.user == null) nav.reset() }
        }
    }
}

/** The menu this user gets: servers that stream have movies and shows, others their libraries. */
private fun tabs(state: AppState, wide: Boolean): List<Tab> = buildList {
    add(Tab.Home)
    if (state.canStream) { add(Tab.Movies); add(Tab.Shows) } else add(Tab.Library)
    if (state.liveTv) add(Tab.Live)
    if (!wide) { add(Tab.More); return@buildList }
    addAll(listOf(Tab.Collections, Tab.Calendar, Tab.Watchlist, Tab.Downloads))
    if (state.isAdmin) add(Tab.Dashboard)
    add(Tab.Settings)
}

fun icon(t: Tab): ImageVector = when (t) {
    Tab.Home -> Icons.Rounded.Home
    Tab.Movies -> Icons.Rounded.Movie
    Tab.Shows -> Icons.Rounded.Tv
    Tab.Library -> Icons.Rounded.VideoLibrary
    Tab.Live -> Icons.Rounded.LiveTv
    Tab.Collections -> Icons.Rounded.Collections
    Tab.Calendar -> Icons.Rounded.CalendarMonth
    Tab.Watchlist -> Icons.Rounded.Bookmark
    Tab.Downloads -> Icons.Rounded.ArrowCircleDown
    Tab.Dashboard -> Icons.Rounded.Dashboard
    Tab.Settings -> Icons.Rounded.Settings
    Tab.More -> Icons.Rounded.Menu
}

/** A tablet's menu, down the side. */
@Composable
private fun Sidebar(tabs: List<Tab>, selected: Tab, pick: (Tab) -> Unit) {
    Column(
        Modifier.width(208.dp).fillMaxHeight().background(Wren.surface).verticalScroll(rememberScrollState()).statusBarsPadding().navigationBarsPadding().padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        Text("Wren TV", Modifier.padding(start = 12.dp, top = 12.dp, bottom = 16.dp), style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
        tabs.forEach { t ->
            val on = t == selected
            if (t == Tab.Downloads) Spacer(Modifier.height(16.dp))
            Row(
                Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(if (on) Wren.ember.copy(alpha = 0.22f) else Color.Transparent)
                    .clickable { pick(t) }.padding(horizontal = 12.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Icon(icon(t), null, tint = if (on) Color.White else Wren.secondary)
                Text(t.label, color = if (on) Color.White else Wren.secondary, fontWeight = if (on) FontWeight.SemiBold else FontWeight.Normal)
            }
        }
    }
}

@Composable
private fun MainScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val wide = LocalConfiguration.current.screenWidthDp >= 840
    val tabs = tabs(state, wide)
    LaunchedEffect(tabs) { if (nav.tab !in tabs) nav.tab = Tab.Home }
    val saver = rememberSaveableStateHolder()

    BackHandler(nav.playing == null && nav.live == null && (nav.stack().isNotEmpty() || nav.tab != Tab.Home)) {
        if (!nav.back()) nav.tab = Tab.Home
    }

    Row(Modifier.fillMaxSize()) {
    if (wide) Sidebar(tabs, nav.tab, nav::select)
    Scaffold(
        Modifier.weight(1f),
        containerColor = Wren.background,
        bottomBar = {
            if (!wide)
            NavigationBar(containerColor = Wren.surface) {
                tabs.forEach { t ->
                    NavigationBarItem(
                        selected = nav.tab == t,
                        onClick = { nav.select(t) },
                        icon = { Icon(icon(t), null) },
                        label = { Text(t.label, maxLines = 1) },
                        colors = NavigationBarItemDefaults.colors(
                            selectedIconColor = Color.White, selectedTextColor = Color.White,
                            indicatorColor = Wren.ember.copy(alpha = 0.35f),
                            unselectedIconColor = Wren.secondary, unselectedTextColor = Wren.secondary,
                        ),
                    )
                }
            }
        },
    ) { pad ->
        Box(Modifier.fillMaxSize().padding(bottom = pad.calculateBottomPadding())) {
            val top = nav.stack().lastOrNull()
            val key = "${nav.tab}/${nav.stack().size}"
            saver.SaveableStateProvider(key) {
                if (top != null) RouteScreen(top) else TabRoot(nav.tab)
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
fun RouteScreen(r: Route) {
    when (r) {
        is Route.Detail -> DetailScreen(r.id, r.seed)
        is Route.StreamTitle -> StreamTitleScreen(r)
        is Route.LibraryItems -> LibraryScreen(r.library)
        is Route.Collection -> CollectionScreen(r.id, r.name)
        is Route.Genre -> GenreScreen(r.genre, r.libraryId)
        Route.Collections -> CollectionsScreen()
        Route.Calendar -> CalendarScreen()
        is Route.Genres -> GenresScreen(r.libraryId)
        Route.Watchlist -> WatchlistScreen()
        Route.Downloads -> DownloadsScreen()
        Route.Dashboard -> DashboardScreen()
        is Route.DashboardPerson -> DashboardPersonScreen(r.id)
        Route.Preferences -> PreferencesScreen()
        Route.LinkTv -> LinkTvScreen()
        is Route.LibraryPage -> LayoutPageScreen("library:${r.library.id}", r.library.name, root = false, browseAll = Route.LibraryItems(r.library)) { LibraryScreen(r.library) }
        is Route.Catalog -> CatalogScreen(r.type)
        is Route.Hub -> HubScreen(r.id, r.name)
        is Route.Person -> PersonScreen(r.id, r.name)
        is Route.Studio -> StudioScreen(r.id, r.name)
        Route.Layouts -> LayoutsScreen()
        is Route.LayoutEditor -> LayoutEditorScreen(r.scope, r.title)
    }
}
