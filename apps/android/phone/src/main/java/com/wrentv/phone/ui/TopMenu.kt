package com.wrentv.phone.ui

import android.content.Intent
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.rounded.Logout
import androidx.compose.material.icons.automirrored.rounded.OpenInNew
import androidx.compose.material.icons.rounded.BarChart
import androidx.compose.material.icons.rounded.BookmarkBorder
import androidx.compose.material.icons.rounded.Cancel
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ClosedCaptionOff
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.DownloadForOffline
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.GridView
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.material.icons.rounded.Lock
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.ProfilePage
import com.wrentv.tv.data.UserPrefs
import com.wrentv.tv.data.isKids
import com.wrentv.tv.data.languageName
import com.wrentv.tv.data.profile
import com.wrentv.tv.data.refreshProfiles
import com.wrentv.tv.data.switchTo
import com.wrentv.tv.data.viewerName
import com.wrentv.tv.ui.AddFace
import com.wrentv.tv.ui.FaceBadge
import com.wrentv.tv.ui.Lockup
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.ProfileFace
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.ViewerFace
import com.wrentv.tv.ui.Words
import kotlinx.coroutines.launch

/** The menu along the top of every page on a tablet. */
@Composable
fun TopMenu(tabs: List<Tab>, scroll: PageScroll) {
    val nav = LocalNavigator.current
    val searching = nav.search.isNotBlank()
    val solid by animateFloatAsState(if (scroll.solid || searching) 1f else 0f, tween(200), label = "solid")
    Box(
        Modifier.fillMaxWidth().drawBehind {
            drawRect(Brush.verticalGradient(0f to Wren.background.copy(alpha = 0.85f), 0.6f to Wren.background.copy(alpha = 0.5f), 1f to Color.Transparent, endY = size.height + 30.dp.toPx()),
                size = size.copy(height = size.height + 30.dp.toPx()), alpha = 1 - solid)
            drawRect(Wren.background, alpha = solid)
            drawRect(Color.White.copy(alpha = 0.07f), topLeft = androidx.compose.ui.geometry.Offset(0f, size.height - 1.dp.toPx()), size = size.copy(height = 1.dp.toPx()), alpha = solid)
        }.statusBarsPadding().height(TopMenuHeight).padding(horizontal = metrics().gutter),
    ) {
        Row(Modifier.fillMaxWidth().height(TopMenuHeight), verticalAlignment = Alignment.CenterVertically) {
            Press({ nav.open(Tab.Home) }, RectClip, label = "Wren TV, Home", ring = false, shape = RoundedCornerShape(8.dp)) { Lockup(26.dp, Modifier.padding(vertical = 6.dp)) }
            BoxWithConstraints(Modifier.weight(1f).padding(horizontal = 14.dp)) {
                // As many pages as fit, the rest under More.
                var room = maxWidth
                fun width(t: String) = (t.length * 8.4f + 24).dp
                val all = tabs.fold(0.dp) { w, t -> w + width(t.label) } <= room
                if (!all) room -= width("More") + 18.dp
                var shown = 0
                for (t in tabs) { room -= width(t.label); if (room < 0.dp && shown >= 2) break; shown++ }
                val n = if (all) tabs.size else shown.coerceAtMost(tabs.size - 1)
                Row(verticalAlignment = Alignment.CenterVertically) {
                    tabs.take(n).forEach { t -> MenuTab(t.label, !searching && t == nav.tab) { nav.open(t) } }
                    val rest = tabs.drop(n)
                    if (rest.isNotEmpty()) MenuButton(230.dp, menu = { rest.forEach { t -> MenuRow(t.label, { nav.open(t) }, selected = t == nav.tab) } }) { open ->
                        MenuTab("More", !searching && nav.tab in rest, chevron = true, onClick = open)
                    }
                }
            }
            MenuSearchField(nav.search) { nav.search = it }
            Box(Modifier.width(12.dp))
            AccountButton(40.dp, dashboard = true)
        }
    }
}

private val RectClip = Modifier

@Composable
private fun MenuTab(title: String, on: Boolean, chevron: Boolean = false, onClick: () -> Unit) {
    val at by animateFloatAsState(if (on) 1f else 0f, tween(250), label = "tab")
    Row(
        Modifier.height(44.dp).clip(RoundedCornerShape(8.dp)).clickable(onClick = onClick).semantics { selected = on }.padding(horizontal = 11.dp).drawBehind {
            val h = 2.5.dp.toPx()
            drawRoundRect(Wren.ember, androidx.compose.ui.geometry.Offset(0f, size.height - 4.dp.toPx() - h), size.copy(height = h), androidx.compose.ui.geometry.CornerRadius(h), alpha = at)
        },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        val ink = Wren.cream.copy(alpha = if (on) 1f else 0.74f)
        // Sized as if chosen, so choosing doesn't nudge the others.
        Box {
            Words(title, 15.sp, Modifier.alpha(0f), weight = FontWeight.SemiBold, lines = 1)
            Words(title, 15.sp, weight = if (on) FontWeight.SemiBold else FontWeight.Medium, color = ink, lines = 1)
        }
        if (chevron) Symbol(Icons.Rounded.KeyboardArrowDown, 18.dp, ink)
    }
}

/** Search, at the end of the menu. */
@Composable
private fun MenuSearchField(text: String, onText: (String) -> Unit) {
    val focus = LocalFocusManager.current
    Row(
        Modifier.size(210.dp, 40.dp).background(Wren.background.copy(alpha = 0.72f), CircleShape).border(1.dp, Color.White.copy(alpha = 0.14f), CircleShape).padding(start = 13.dp, end = 3.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Symbol(Icons.Rounded.Search, 19.dp, Wren.secondary)
        PlainField(text, onText, "Search", Modifier.weight(1f)) { focus.clearFocus() }
        if (text.isNotEmpty()) RoundButton(Icons.Rounded.Cancel, "Clear", { onText("") }, size = 34.dp, filled = false)
    }
}

/** Whoever is watching, which opens everything about them. */
@Composable
fun AccountButton(size: Dp = 44.dp, dashboard: Boolean = false) {
    val state = LocalAppState.current
    var open by remember { mutableStateOf(false) }
    Box {
        Press({ open = true }, label = "Account", ring = false) {
            ViewerFace(state, size)
            // Something is downloading.
            if (state.downloads.items.any { it.active }) Box(Modifier.align(Alignment.TopEnd).size(12.dp).background(Wren.background, CircleShape).padding(2.dp).background(Wren.cream, CircleShape))
        }
        PopMenu(open, { open = false }, 300.dp) { AccountMenu(state, dashboard) }
    }
}

@Composable
private fun AccountMenu(state: AppState, dashboard: Boolean) {
    val nav = LocalNavigator.current
    var part by remember { mutableStateOf("") }
    var prefs by remember { mutableStateOf<UserPrefs?>(null) }
    LaunchedEffect(Unit) { prefs = runCatching { state.api?.prefs() }.getOrNull() }
    LaunchedEffect(Unit) { state.refreshProfiles() }
    if (part.isNotEmpty()) BackHandler { part = "" }
    when (part) {
        "size" -> {
            MenuRow("Poster size", { part = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft, keepsOpen = true)
            MenuDivider()
            PosterSizes.forEach { (v, name) -> MenuRow(name, { state.posterSize = v }, selected = state.posterSize == v) }
        }
        "subs" -> {
            MenuRow("Subtitles", { part = "" }, icon = Icons.AutoMirrored.Rounded.KeyboardArrowLeft, keepsOpen = true)
            MenuDivider()
            val now = prefs?.subtitleLanguage.orEmpty()
            (listOf("" to "Off") + ViewerLanguages).forEach { (code, name) ->
                MenuRow(name, { prefs?.copy(subtitleLanguage = code)?.let { p -> state.scope.launch { runCatching { state.api?.setPrefs(p) } } } }, selected = code == now)
            }
        }
        else -> AccountMain(state, nav, prefs, dashboard) { part = it }
    }
}

@Composable
private fun AccountMain(state: AppState, nav: Navigator, prefs: UserPrefs?, dashboard: Boolean, show: (String) -> Unit) {
    val me = state.profile
    val context = LocalContext.current
    Row(Modifier.padding(start = 10.dp, end = 10.dp, top = 8.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        ViewerFace(state, 50.dp)
        Column {
            Words(state.viewerName, 18.sp, heading = true, lines = 1)
            Words(role(state), 13.sp, color = Wren.secondary, lines = 1)
        }
    }
    MenuDivider()
    if (state.profiles.list.isNotEmpty()) {
        ProfileSwitchRow(state)
        MenuDivider()
        if (me != null && !me.kids) {
            MenuRow(if (me.main) "Manage profiles" else "Edit my profile", { state.profiles.page = if (me.main) ProfilePage.Manage else ProfilePage.Edit(me.id) }, icon = Icons.Rounded.Edit)
            MenuDivider()
        }
    }
    if (dashboard && state.isAdmin) MenuRow("Dashboard", { nav.open(Tab.Dashboard) }, icon = Icons.Rounded.BarChart)
    MenuRow("Watchlist", { nav.open(Tab.Watchlist) }, icon = Icons.Rounded.BookmarkBorder)
    if (state.downloads.items.isNotEmpty() || state.limits?.canDownload == true) {
        val n = state.downloads.items.count { it.active }
        MenuRow("Downloads", { nav.open(Tab.Downloads) }, icon = Icons.Rounded.DownloadForOffline, trailing = if (n > 0) "$n now" else null)
    }
    // What a kids' profile goes without.
    if (state.isKids) return
    MenuRow("Settings", { nav.open(Tab.Settings) }, icon = Icons.Rounded.Settings)
    MenuDivider()
    MenuRow("Poster size", { show("size") }, icon = Icons.Rounded.GridView, trailing = "${PosterSizes.firstOrNull { it.first == state.posterSize }?.second ?: "Medium"}  ›", keepsOpen = true)
    MenuRow("Subtitles", { show("subs") }, icon = Icons.Rounded.ClosedCaptionOff, keepsOpen = true,
        trailing = prefs?.let { p -> (p.subtitleLanguage?.takeIf { it.isNotEmpty() }?.let { languageName(it) } ?: "Off") + "  ›" })
    MenuDivider()
    MenuHeading("Server")
    Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Words(state.server?.name.orEmpty(), 15.sp, weight = FontWeight.Medium, lines = 1)
            Words("Connected", 13.sp, color = Wren.secondary)
        }
        Symbol(Icons.Rounded.Check, 18.dp, Wren.ember)
    }
    if (state.account != null) MenuRow("Switch server", { state.switchServer() }, icon = Icons.Rounded.Dns)
    if (state.isAdmin) state.api?.let { api -> MenuRow("Manage server", { context.startActivity(Intent(Intent.ACTION_VIEW, api.baseUrl.toString().toUri())) }, icon = Icons.AutoMirrored.Rounded.OpenInNew) }
    MenuDivider()
    MenuRow("Sign out", { state.signOut() }, icon = Icons.AutoMirrored.Rounded.Logout)
}

fun role(state: AppState): String {
    val role = if (state.user?.role == "owner") "Owner" else if (state.isAdmin) "Admin" else null
    val p = state.profile ?: return role ?: "Member"
    if (p.kids) return "Kids’ profile"
    return listOfNotNull(if (p.main) "Main profile" else "Profile", role).joinToString(" · ")
}

/** The other people here, one tap away. */
@Composable
private fun ProfileSwitchRow(state: AppState) {
    val notices = LocalNotices.current
    val close = LocalCloseMenu.current
    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(vertical = 2.dp)) {
        state.profiles.list.filter { it.id != state.profile?.id }.forEach { p ->
            FaceCell(p.name, "Switch to ${p.name}", { close(); state.switchTo(p, notices::show) }) {
                Box {
                    ProfileFace(p, 50.dp)
                    if (p.hasPin) FaceBadge(Icons.Rounded.Lock, 19.dp, Modifier.align(Alignment.BottomEnd).offset(3.dp, 3.dp), MenuGround)
                }
            }
        }
        if (state.profiles.canManage) FaceCell("Add", "Add profile", { close(); state.profiles.page = ProfilePage.Add }) { AddFace(50.dp) }
    }
}

@Composable
private fun FaceCell(name: String, label: String, onClick: () -> Unit, face: @Composable () -> Unit) {
    val source = remember { MutableInteractionSource() }
    Column(Modifier.width(72.dp).clip(RoundedCornerShape(12.dp)).clickable(source, androidx.compose.material3.ripple(), onClick = onClick).semantics { contentDescription = label }.padding(vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(7.dp)) {
        face()
        Words(name, 13.sp, Modifier.padding(horizontal = 3.dp), weight = FontWeight.Medium, lines = 1, align = TextAlign.Center)
    }
}

val PosterSizes = listOf("small" to "Small", "medium" to "Medium", "large" to "Large")

/** The languages the server understands, by their names here. */
val ViewerLanguages: List<Pair<String, String>> by lazy {
    listOf("en", "es", "fr", "de", "it", "pt", "ja", "ko", "zh", "hi", "ru", "ar", "nl", "sv", "no", "da", "fi", "pl", "tr", "el", "he", "th", "vi", "id", "cs", "hu", "ro", "uk", "ta", "te", "tl", "fa")
        .map { it to (languageName(it) ?: it) }.sortedBy { it.second.lowercase() }
}
