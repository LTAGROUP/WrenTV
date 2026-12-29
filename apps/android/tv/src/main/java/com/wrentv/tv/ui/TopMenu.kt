package com.wrentv.tv.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.rounded.Logout
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ClosedCaptionOff
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.DownloadForOffline
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.GridView
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.ProfilePage
import com.wrentv.tv.data.UserPrefs
import com.wrentv.tv.data.isKids
import com.wrentv.tv.data.languageName
import com.wrentv.tv.data.profile
import com.wrentv.tv.data.refreshProfiles
import com.wrentv.tv.data.switchTo
import com.wrentv.tv.data.viewerName
import kotlinx.coroutines.launch

/** The app's menu, along the top of every page and part of it, as on the Mac. */
@Composable
fun TopMenu(state: AppState, nav: Navigator, page: FocusRequester) {
    val tabs = buildList {
        add(Route.Home to "Home")
        if (state.canStream) {
            // Everything plays, so there are no libraries to pick from: just movies and shows.
            add(Route.Movies to "Movies")
            add(Route.Shows to "TV Shows")
        } else state.libraries.forEach { add(Route.Library(it.id) to it.name) }
        if (state.liveTv && !state.isKids) add(Route.LiveTv to "Live TV")
        add(Route.Collections to "Collections")
        if (!state.isKids && (state.canStream || state.libraries.any { it.type == "shows" })) add(Route.Calendar to "Calendar")
        add(Route.Watchlist to "Watchlist")
    }
    // Coming up from a page lands on the current tab, not whichever is nearest.
    val current = remember { FocusRequester() }
    val account = nav.tab == Route.Settings || nav.tab == Route.Downloads
    Box(
        Modifier.fillMaxWidth().height(TopBarSpace)
            .background(Brush.verticalGradient(0f to Wren.background.copy(alpha = 0.85f), 0.55f to Wren.background.copy(alpha = 0.5f), 1f to Wren.background.copy(alpha = 0f)))
            .focusProperties { onEnter = { runCatching { current.requestFocus() } } }
            // The page sits behind the bar, so a plain search for something
            // below finds nothing: Down hands focus to the page outright.
            .onPreviewKeyEvent {
                it.type == KeyEventType.KeyDown && it.key == Key.DirectionDown && runCatching { page.requestFocus() }.getOrDefault(false)
            }
            .focusGroup(),
    ) {
        Row(Modifier.fillMaxWidth().padding(start = PageGutter, end = PageGutter, top = 14.dp).height(48.dp), verticalAlignment = Alignment.CenterVertically) {
            Lockup(27.dp, Modifier.padding(end = 14.dp))
            // First, so it's one press from Home, where the app opens.
            Press({ nav.select(Route.Search) }, if (nav.tab == Route.Search) Modifier.focusRequester(current) else Modifier, label = "Search", ring = false, grow = 1.06f) { focused ->
                val on = nav.tab == Route.Search
                Box(Modifier.size(38.dp).background(if (focused) Wren.cream else if (on) Wren.ember.copy(alpha = 0.22f) else Color.Transparent, CircleShape), contentAlignment = Alignment.Center) {
                    Symbol(Icons.Rounded.Search, 23.dp, if (focused) Wren.ink else if (on) Wren.emberText else Wren.cream.copy(alpha = 0.85f))
                }
            }
            // Many libraries don't all fit: the row scrolls to the focused one.
            Row(Modifier.weight(1f).horizontalScroll(rememberScrollState()), verticalAlignment = Alignment.CenterVertically) {
                tabs.forEach { (r, label) -> MenuTab(label, nav.tab == r, { nav.select(r) }, if (nav.tab == r) Modifier.focusRequester(current) else Modifier) }
            }
            AccountButton(state, nav, Modifier.padding(start = 10.dp).then(if (account) Modifier.focusRequester(current) else Modifier))
        }
    }
}

@Composable
private fun MenuTab(title: String, on: Boolean, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Press(onClick, modifier, RoundedCornerShape(10.dp), ring = false, grow = 1f) { focused ->
        Box(Modifier.height(38.dp).background(if (focused) Wren.cream else Color.Transparent, RoundedCornerShape(10.dp)).padding(horizontal = 12.dp), contentAlignment = Alignment.Center) {
            // Sized as if chosen, so choosing doesn't nudge the others.
            Words(title, 15.sp, weight = FontWeight.SemiBold, color = Color.Transparent, lines = 1)
            Words(title, 15.sp, weight = if (on || focused) FontWeight.SemiBold else FontWeight.Medium,
                color = if (focused) Wren.ink else Wren.cream.copy(alpha = if (on) 1f else 0.72f), lines = 1)
            if (on) Box(Modifier.matchParentSize(), contentAlignment = Alignment.BottomCenter) {
                Box(Modifier.fillMaxWidth().padding(bottom = if (focused) 4.dp else 1.dp).height(2.dp).background(Wren.ember, CircleShape))
            }
        }
    }
}

/** Who's watching; pressing it opens everything about them. */
@Composable
private fun AccountButton(state: AppState, nav: Navigator, modifier: Modifier = Modifier) {
    val m = rememberMenu()
    Press({ m.open = true }, modifier.menuAnchor(m), label = "Account", ring = false, grow = 1.05f) { focused ->
        Box(Modifier.size(44.dp).border(2.5.dp, if (focused || m.open) Wren.cream else Color.Transparent, CircleShape), contentAlignment = Alignment.Center) {
            ViewerFace(state, 34.dp)
            // Something is downloading.
            if (state.downloads.items.any { it.active }) Box(Modifier.align(Alignment.TopEnd).offset((-4).dp, 4.dp).size(11.dp).background(Wren.background, CircleShape).padding(2.dp).background(Wren.cream, CircleShape))
        }
    }
    Menu(m, width = 312.dp) { AccountMenu(state, nav) { m.open = false } }
}

@Composable
private fun AccountMenu(state: AppState, nav: Navigator, close: () -> Unit) {
    var part by remember { mutableStateOf("") }
    var prefs by remember { mutableStateOf<UserPrefs?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) { prefs = runCatching { state.api?.prefs() }.getOrNull() }
    LaunchedEffect(Unit) { state.refreshProfiles() }
    fun open(r: Route) { close(); nav.select(r) }
    if (part.isNotEmpty()) BackHandler { part = "" }
    androidx.compose.runtime.key(part) {
        Column {
            when (part) {
                "size" -> {
                    MenuRow("Poster size", { part = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft)
                    MenuDivider()
                    PosterSizes.forEach { (v, name) -> MenuRow(name, { state.posterSize = v; close() }, selected = state.posterSize == v) }
                }
                "subs" -> {
                    MenuRow("Subtitles", { part = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft)
                    MenuDivider()
                    val now = prefs?.subtitleLanguage.orEmpty()
                    (listOf("" to "Off") + ViewerLanguages).forEach { (code, name) ->
                        MenuRow(name, {
                            close()
                            prefs?.copy(subtitleLanguage = code)?.let { p -> state.scope.launch { runCatching { state.api?.setPrefs(p) } } }
                        }, selected = code == now)
                    }
                }
                else -> AccountMain(state, prefs, close, ::open) { part = it }
            }
        }
    }
}

@Composable
private fun AccountMain(state: AppState, prefs: UserPrefs?, close: () -> Unit, open: (Route) -> Unit, show: (String) -> Unit) {
    val notices = LocalNotices.current
    val me = state.profile
    Row(Modifier.padding(start = 10.dp, end = 10.dp, top = 8.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        ViewerFace(state, 50.dp)
        Column {
            Words(state.viewerName, 18.sp, heading = true, lines = 1)
            Words(role(state), 13.sp, color = Wren.secondary, lines = 1)
        }
    }
    MenuDivider()
    if (state.profiles.list.isNotEmpty()) {
        ProfileSwitchRow(state, close)
        MenuDivider()
        if (me != null && !me.kids) {
            MenuRow(if (me.main) "Manage profiles" else "Edit my profile", { close(); state.profiles.page = if (me.main) ProfilePage.Manage else ProfilePage.Edit(me.id) }, icon = Icons.Rounded.Edit)
            MenuDivider()
        }
    }
    MenuRow("Watchlist", { open(Route.Watchlist) }, icon = Icons.Rounded.BookmarkBorder)
    if (state.downloads.items.isNotEmpty() || state.limits?.canDownload == true) {
        val n = state.downloads.items.count { it.active }
        MenuRow("Downloads", { open(Route.Downloads) }, icon = Icons.Rounded.DownloadForOffline, trailing = if (n > 0) "$n now" else null)
    }
    // What a kids' profile goes without.
    if (state.isKids) return
    MenuRow("Settings", { open(Route.Settings) }, icon = Icons.Rounded.Settings)
    MenuDivider()
    MenuRow("Poster size", { show("size") }, icon = Icons.Rounded.GridView, trailing = "${PosterSizes.firstOrNull { it.first == state.posterSize }?.second ?: "Medium"}  ›")
    MenuRow("Subtitles", { show("subs") }, icon = Icons.Rounded.ClosedCaptionOff,
        trailing = prefs?.let { p -> (p.subtitleLanguage?.takeIf { it.isNotEmpty() }?.let { languageName(it) } ?: "Off") + "  ›" })
    MenuDivider()
    MenuHeading("Server")
    Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Words(state.server?.name.orEmpty(), 15.sp, weight = FontWeight.Medium, lines = 1)
            Words("Connected", 12.5.sp, color = Wren.secondary)
        }
        Symbol(Icons.Rounded.Check, 18.dp, Wren.ember)
    }
    if (state.account != null) MenuRow("Switch server", { close(); state.switchServer() }, icon = Icons.Rounded.Dns)
    MenuDivider()
    MenuRow("Sign out", { close(); state.signOut() }, icon = Icons.AutoMirrored.Rounded.Logout)
    Words("Wren TV for Android TV", 12.sp, Modifier.padding(start = 10.dp, top = 8.dp, bottom = 5.dp), color = Wren.tertiary)
}

private fun role(state: AppState): String {
    val role = if (state.user?.role == "owner") "Owner" else if (state.isAdmin) "Admin" else null
    val p = state.profile ?: return role ?: "Member"
    if (p.kids) return "Kids’ profile"
    return listOfNotNull(if (p.main) "Main profile" else "Profile", role).joinToString(" · ")
}

/** The other people here, one press away. */
@Composable
private fun ProfileSwitchRow(state: AppState, close: () -> Unit) {
    val notices = LocalNotices.current
    // Opens on the first of them, as switching is what this menu is mostly for.
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) { androidx.compose.runtime.withFrameNanos { }; androidx.compose.runtime.withFrameNanos { }; runCatching { first.requestFocus() } }
    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(vertical = 4.dp)) {
        val others = state.profiles.list.filter { it.id != state.profile?.id }
        others.forEachIndexed { i, p ->
            FaceCell(p.name, { close(); state.switchTo(p, notices::show) }, if (i == 0) Modifier.focusRequester(first) else Modifier) {
                Box {
                    ProfileFace(p, 50.dp)
                    if (p.hasPin) FaceBadge(Icons.Rounded.Lock, 19.dp, Modifier.align(Alignment.BottomEnd).offset(3.dp, 3.dp), Wren.surfaceHigh)
                }
            }
        }
        if (state.profiles.canManage) FaceCell("Add", { close(); state.profiles.page = ProfilePage.Add }, if (others.isEmpty()) Modifier.focusRequester(first) else Modifier) { AddFace(50.dp) }
    }
}

@Composable
private fun FaceCell(name: String, onClick: () -> Unit, modifier: Modifier = Modifier, face: @Composable () -> Unit) {
    Press(onClick, modifier, RoundedCornerShape(12.dp), label = if (name == "Add") "Add profile" else "Switch to $name", ring = false) { focused ->
        Column(Modifier.width(74.dp).background(if (focused) Wren.cream.copy(alpha = 0.16f) else Color.Transparent, RoundedCornerShape(12.dp)).padding(vertical = 8.dp),
            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(7.dp)) {
            face()
            Words(name, 13.sp, Modifier.padding(horizontal = 3.dp), weight = FontWeight.Medium, color = if (focused) Color.White else Wren.cream, lines = 1, align = TextAlign.Center)
        }
    }
}

val PosterSizes = listOf("small" to "Small", "medium" to "Medium", "large" to "Large")

/** The languages the server understands, by their names here. */
val ViewerLanguages: List<Pair<String, String>> by lazy {
    listOf("en", "es", "fr", "de", "it", "pt", "ja", "ko", "zh", "hi", "ru", "ar", "nl", "sv", "no", "da", "fi", "pl", "tr", "el", "he", "th", "vi", "id", "cs", "hu", "ro", "uk", "ta", "te", "tl", "fa")
        .map { it to (languageName(it) ?: it) }.sortedBy { it.second.lowercase() }
}
