package com.wrentv.phone.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.List
import androidx.compose.material.icons.outlined.BookmarkBorder
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ClosedCaption
import androidx.compose.material.icons.outlined.CollectionsBookmark
import androidx.compose.material.icons.outlined.Dashboard
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.outlined.PersonOutline
import androidx.compose.material.icons.outlined.PlayArrow
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.material.icons.outlined.Tv
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.ContinueAfters
import com.wrentv.tv.data.ProfilePage
import com.wrentv.tv.data.TRAKT_CREDIT
import com.wrentv.tv.data.Tracker
import com.wrentv.tv.data.TrackerLinks
import com.wrentv.tv.data.TrackerStatus
import com.wrentv.tv.data.trackerCancelLink
import com.wrentv.tv.data.trackerImport
import com.wrentv.tv.data.trackerLink
import com.wrentv.tv.data.trackerScrobble
import com.wrentv.tv.data.trackerUnlink
import com.wrentv.tv.data.trackerWatchlist
import com.wrentv.tv.data.watchlistSyncNote
import com.wrentv.tv.data.UserPrefs
import com.wrentv.tv.data.WatchedPercents
import com.wrentv.tv.data.about
import com.wrentv.tv.data.askWhosWatching
import com.wrentv.tv.data.continueAfterLabel
import com.wrentv.tv.data.isKids
import com.wrentv.tv.data.normalizeTvCode
import com.wrentv.tv.data.profile
import com.wrentv.tv.data.viewerName
import com.wrentv.tv.ui.AddFace
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.EmberSwitch
import com.wrentv.tv.ui.ProfileFace
import com.wrentv.tv.ui.SubtitlePreview
import com.wrentv.tv.ui.SubtitleStyleRows
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.ViewerFace
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.WrenField
import com.wrentv.tv.ui.formatBytes
import com.wrentv.tv.update.Updater
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.LocalDate

/** Cards of rows down a page, no wider than reads well. */
@Composable
fun SettingsList(state: LazyListState = rememberLazyListState(), modifier: Modifier = Modifier, content: LazyListScope.() -> Unit) {
    val m = metrics()
    LazyColumn(modifier.fillMaxHeight().widthIn(max = 660.dp + m.gutter * 2).fillMaxWidth().imePadding(), state, contentPadding = PaddingValues(start = m.gutter, end = m.gutter, top = 6.dp, bottom = 32.dp),
        verticalArrangement = Arrangement.spacedBy(26.dp), content = content)
}

/** Everything that isn't a tab. */
@Composable
fun MoreScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    var watching by remember { mutableIntStateOf(0) }
    var today by remember { mutableIntStateOf(nav.kept["more:today"] as? Int ?: 0) }
    var listed by remember { mutableIntStateOf(nav.kept["more:listed"] as? Int ?: 0) }
    // Counted only while the page is open.
    if (state.isAdmin) LaunchedEffect(state.api) {
        while (true) {
            runCatching { state.api?.activity() }.getOrNull()?.let { watching = it.sessions.size }
            delay(15_000)
        }
    }
    LaunchedEffect(state.refreshTick, state.api) {
        val day = LocalDate.now().toString()
        runCatching { state.api?.calendar(day, day) }.getOrNull()?.let { today = it.all.size; nav.kept["more:today"] = today }
        runCatching { state.api?.watchlist() }.getOrNull()?.let { listed = it.size; nav.kept["more:listed"] = listed }
    }
    Page("More") {
        SettingsList {
            if (state.isAdmin) item { RowCard { LinkRow("Dashboard", Icons.Outlined.Dashboard, watching.takeIf { it > 0 }?.let { "$it watching" }) { nav.open(Tab.Dashboard) } } }
            item {
                RowCard {
                    LinkRow("Collections", Icons.Outlined.CollectionsBookmark) { nav.open(Tab.Collections) }
                    LinkRow("Calendar", Icons.Outlined.CalendarMonth, today.takeIf { it > 0 }?.let { "$it today" }, line = true) { nav.open(Tab.Calendar) }
                    LinkRow("Watchlist", Icons.Outlined.BookmarkBorder, listed.takeIf { it > 0 }?.toString(), line = true) { nav.open(Tab.Watchlist) }
                    val now = state.downloads.items.count { it.active }
                    LinkRow("Downloads", Icons.Outlined.Download, if (now > 0) "$now now" else state.downloads.items.size.takeIf { it > 0 }?.toString(), line = true) { nav.open(Tab.Downloads) }
                }
            }
            if (!state.isKids) item {
                RowCard {
                    LinkRow("Settings", Icons.Outlined.Settings) { nav.open(Tab.Settings) }
                    LinkRow("Sign in a TV", Icons.Outlined.Tv, line = true) { nav.push(Route.LinkTv) }
                }
            }
        }
    }
}

private enum class Part(val label: String, val icon: ImageVector) {
    Account("Account", Icons.Outlined.PersonOutline), Playback("Playback", Icons.Outlined.PlayArrow), Subtitles("Subtitle style", Icons.Outlined.ClosedCaption),
    Watching("Watching", Icons.Outlined.Check), Trackers("Trackers", Icons.Outlined.Sync), Browsing("Browsing", Icons.Outlined.GridView), Device("This device", Icons.Outlined.Download),
}

/** The viewer's settings. Most are saved with them, so every device matches. */
@Composable
fun PreferencesScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val notices = LocalNotices.current
    val uri = LocalUriHandler.current
    val scope = rememberCoroutineScope()
    val m = metrics()
    var prefs by remember(state.user?.id) { mutableStateOf<UserPrefs?>(null) }
    var signingOut by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    val links = remember(state.user?.id) { TrackerLinks() }
    LaunchedEffect(state.user?.id, state.api) {
        runCatching { state.api?.prefs() }.onSuccess { prefs = it }.onFailure { if (it is CancellationException) throw it; notices.show(it.message) }
    }
    LaunchedEffect(links, links.tick, state.api) { links.watch(state.api) }
    fun save(change: (UserPrefs) -> UserPrefs) {
        val before = prefs ?: return notices.show("Your settings haven’t loaded yet")
        val next = change(before)
        prefs = next
        state.scope.launch {
            try { state.api?.setPrefs(next) } catch (e: CancellationException) { throw e } catch (e: Exception) { prefs = before; notices.show("Couldn’t save: ${e.message}") }
        }
    }
    val list = rememberLazyListState()
    val me = state.profile
    val shown = links.shown
    val p = prefs ?: UserPrefs()
    // Which row of the page each part starts at, for the tabs down the side of a tablet.
    val at = remember { HashMap<Part, Int>() }

    Page("Settings") {
        Row(Modifier.fillMaxSize()) {
            if (!m.compact) Column(Modifier.padding(start = m.gutter, top = 6.dp).width(200.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                var open by remember { mutableStateOf(Part.Account) }
                Part.entries.filter { it != Part.Trackers || shown.isNotEmpty() }.forEach { part ->
                    val on = open == part
                    Row(Modifier.fillMaxWidth().height(44.dp).clip(RoundedCornerShape(10.dp)).background(Wren.ember.copy(alpha = if (on) 0.2f else 0f)).clickable { open = part; scope.launch { list.animateScrollToItem(at[part] ?: 0) } }.padding(horizontal = 12.dp),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(11.dp)) {
                        Symbol(part.icon, 20.dp, Wren.cream.copy(alpha = if (on) 1f else 0.72f))
                        Words(part.label, 15.sp, weight = if (on) FontWeight.SemiBold else FontWeight.Normal, color = Wren.cream.copy(alpha = if (on) 1f else 0.72f), lines = 1)
                    }
                }
            }
            SettingsList(list, Modifier.weight(1f, fill = false)) {
                var n = 0
                fun part(part: Part?, content: @Composable () -> Unit) { if (part != null && part !in at) at[part] = n; n++; item(content = { content() }) }
                at.clear()
                if (me != null) part(null) {
                    RowCard(title = "Profiles", note = if (state.profiles.canManage) "Only the main profile sees this list. Everyone else can change their own name, monster and PIN." else null) {
                        val faces = if (state.profiles.canManage) state.profiles.list else listOf(me)
                        faces.forEachIndexed { i, who -> FaceRow(who.name, who.about(who.id == me.id), i > 0, { ProfileFace(who, 42.dp) }) { state.profiles.page = ProfilePage.Edit(who.id) } }
                        if (state.profiles.canManage) FaceRow("Add profile", null, true, { AddFace(42.dp) }) { state.profiles.page = ProfilePage.Add }
                        if (state.profiles.list.size > 1 || me.hasPin) {
                            var asks by remember { mutableStateOf(state.askWhosWatching) }
                            SwitchRow("Ask who’s watching", asks, if (asks) "Every time Wren TV opens on this device" else "This device opens on the last profile used", line = true) { asks = it; state.askWhosWatching = it }
                        }
                    }
                }
                part(Part.Account) {
                    RowCard(title = "Account") {
                        Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 13.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                            ViewerFace(state, 50.dp)
                            Column {
                                Words(state.viewerName, 18.sp, heading = true, lines = 1)
                                Words(state.accountEmail ?: state.user?.username.orEmpty(), 13.sp, color = Wren.secondary, lines = 1)
                            }
                        }
                        CardRow("Server", state.server?.let { "${it.name}, connected" }, line = true) { if (state.account != null) Capsule("Switch", { state.switchServer() }, height = 36.dp) }
                        if (state.isAdmin) CardRow("Manage server", "Opens the web console", line = true) { Capsule("Open", { state.serverUrl?.let { u -> runCatching { uri.openUri(u.toString()) } } }, height = 36.dp) }
                        LinkRow("Sign in a TV", detail = "With the code it shows", line = true) { nav.push(Route.LinkTv) }
                    }
                }
                part(Part.Playback) {
                    RowCard(title = "Playback", note = "${if (me == null) "Saved to your account" else "Saved to your profile"}, so it applies on every device.") {
                        ChoiceRow("Audio language", listOf("" to "The file’s own") + ViewerLanguages, p.audioLanguage, "What movies and episodes start in") { v -> save { it.copy(audioLanguage = v) } }
                        ChoiceRow("Subtitles", listOf("" to "Off") + ViewerLanguages, p.subtitleLanguage.orEmpty(), "Found online when a file has none that fit", line = true) { v -> save { it.copy(subtitleLanguage = v) } }
                        SwitchRow("Forced subtitles", p.forcedSubtitles, "Foreign-language lines and signs, even with subtitles off", line = true) { v -> save { it.copy(forcedSubtitles = v) } }
                        SwitchRow("Subtitles with foreign audio", p.foreignAudioSubtitles, "In your audio language, when a title plays in another", line = true) { v -> save { it.copy(foreignAudioSubtitles = v) } }
                    }
                }
                part(Part.Subtitles) {
                    RowCard(title = "Subtitle style", note = "Kept on this device. Subtitles that are pictures, from Blu-rays and DVDs, keep their own look.") {
                        SubtitlePreview(Modifier.padding(start = 14.dp, end = 14.dp, top = 14.dp, bottom = 6.dp))
                        SubtitleStyleRows(Modifier.padding(horizontal = 4.dp).padding(bottom = 6.dp))
                    }
                }
                part(Part.Watching) {
                    RowCard(title = "Watching") {
                        ChoiceRow("Counts as watched at", WatchedPercents.map { it to "$it%" }, p.watchedPercent, "How far in a movie or episode is done", width = 180.dp) { v -> save { it.copy(watchedPercent = v) } }
                        ChoiceRow("Continue Watching after", ContinueAfters + if (ContinueAfters.any { it.first == p.continueAfter }) emptyList() else listOf(p.continueAfter to continueAfterLabel(p.continueAfter)),
                            p.continueAfter, "How long you watch before it’s there", line = true, width = 200.dp) { v -> save { it.copy(continueAfter = v) } }
                    }
                }
                shown.forEach { (t, s) -> part(Part.Trackers) { TrackerCard(t, s, links::reload) } }
                part(Part.Browsing) {
                    RowCard(title = "Browsing") {
                        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            Column {
                                Words("Poster size", 16.sp, weight = FontWeight.Medium)
                                Words("How big posters and tiles are, in every app you sign in to", 13.sp, color = Wren.secondary)
                            }
                            Segments(PosterSizes, state.posterSize) { state.posterSize = it }
                        }
                        LinkRow("Page layouts", detail = "The rows on Home, Movies and TV Shows, and their order", line = true) { nav.push(Route.Layouts) }
                        if (!state.isKids) LinkRow("My catalogs", detail = "Lists and addon catalogs only you see", line = true) { nav.push(Route.MyCatalogs) }
                    }
                }
                part(Part.Device) {
                    RowCard(title = "This device", note = if (state.account != null) "Downloads stay on this device when you sign out. Deleting your account is permanent." else "Downloads stay on this device when you sign out.") {
                        LinkRow("Downloads", detail = state.downloads.usedBytes.let { if (it > 0) formatBytes(it) else "None" }) { nav.open(Tab.Downloads) }
                        CardRow("Sign out", onClick = { signingOut = true }, danger = true, line = true)
                        if (state.account != null) CardRow("Delete account", onClick = { deleting = true }, danger = true, line = true)
                    }
                }
                if (Updater.enabled) part(null) {
                    RowCard(title = "Updates", note = "Wren TV for Android ${Updater.version}") {
                        val u = Updater.offer
                        val down = Updater.progress
                        if (u != null) CardRow("Update to ${u.version}", Updater.problem ?: if (Updater.needsAllowing) "Android will ask you to let Wren TV install apps first" else "You stay signed in") {
                            Capsule(if (down != null) "${(down * 100).toInt()}%" else "Update", { Updater.install() }, primary = true, height = 36.dp)
                        } else CardRow("Check for updates", Updater.problem ?: if (Updater.checking) "Checking…" else if (Updater.checked) "You have the latest version" else "Looks for a new version each time it opens", onClick = { Updater.checkNow() })
                        if (Updater.canBeAutomatic) SwitchRow("Update automatically", Updater.automatic, "After the first update, new versions go in by themselves while you’re not using the app", line = true) { Updater.automatic = it }
                    }
                }
                part(null) {
                    RowCard(title = "About") {
                        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                            androidx.compose.foundation.Image(painterResource(com.wrentv.phone.R.drawable.tmdb), "TMDB", Modifier.height(20.dp))
                            Words("This product uses the TMDB API but is not endorsed or certified by TMDB.", 13.sp, color = Wren.secondary)
                            Words(TRAKT_CREDIT, 13.sp, color = Wren.secondary)
                        }
                    }
                }
            }
        }
    }
    if (signingOut) AskSheet(if (state.account != null) "Sign out of your Wren TV account?" else "Sign out of ${state.server?.name ?: "this server"}?", "Downloads stay on this device.", "Sign out", { signingOut = false }) { state.signOut() }
    if (deleting) DeleteAccountSheet { deleting = false }
}

@Composable
private fun FaceRow(name: String, detail: String?, line: Boolean, face: @Composable () -> Unit, onClick: () -> Unit) {
    if (line) RowLine()
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 9.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(13.dp)) {
        face()
        Column(Modifier.weight(1f)) {
            Words(name, 16.sp, weight = FontWeight.Medium, lines = 1)
            if (!detail.isNullOrEmpty()) Words(detail, 13.sp, color = Wren.secondary, lines = 1)
        }
        if (detail != null) Symbol(Icons.Rounded.ChevronRight, 21.dp, Wren.secondary.copy(alpha = 0.7f))
    }
}

/** Says what deleting does, and asks for the password. */
@Composable
fun DeleteAccountSheet(close: () -> Unit) = Sheet(close, "Delete account", whole = true) {
    val state = LocalAppState.current
    var password by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    Column(Modifier.padding(horizontal = 10.dp).imePadding(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Words("This permanently deletes ${state.accountEmail ?: "your account"} and can’t be undone.", 15.sp)
        Words("Servers you own are removed from Wren TV accounts, and the people you share them with lose access. Your media files aren’t touched.", 14.sp, color = Wren.secondary)
        Words("Servers other people shared with you keep the watch history you have there. Ask their owners to remove it.", 14.sp, color = Wren.secondary)
        Words("Enter your password to confirm", 15.sp, Modifier.padding(top = 8.dp), weight = FontWeight.SemiBold)
        WrenField(password, { password = it }, "Password", Modifier.fillMaxWidth(), secret = true, big = false, align = androidx.compose.ui.text.style.TextAlign.Start)
        Words(error ?: "Forgot it? Reset it at watch.wrentv.com first.", 13.sp, color = if (error != null) Wren.bad else Wren.secondary)
        Capsule(if (busy) "Deleting…" else "Delete account permanently", {
            busy = true
            error = null
            // Signs out too, which takes this page away with the rest.
            state.scope.launch {
                try { state.deleteAccount(password); close() } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message }
                busy = false
            }
        }, Modifier.fillMaxWidth().padding(top = 8.dp), enabled = password.isNotEmpty() && !busy, danger = true, wide = true, height = 50.dp)
    }
}

/** Linking a tracker: what's watched here is sent there, its history imported, and the watchlists follow each other. */
@Composable
private fun TrackerCard(tracker: Tracker, s: TrackerStatus, reload: () -> Unit) {
    val state = LocalAppState.current
    val uri = LocalUriHandler.current
    var error by remember { mutableStateOf<String?>(null) }
    fun act(f: suspend () -> Unit) {
        state.scope.launch {
            error = try { f(); null } catch (e: CancellationException) { throw e } catch (e: Exception) { e.message }
            reload()
        }
    }
    val a = s.account
    val pending = s.pending
    RowCard(title = tracker.label, note = error ?: s.note(tracker.label)) {
        when {
            s.linked && a != null -> {
                CardRow("Linked to") { Words(a.username.ifEmpty { tracker.label }, 15.sp, color = Wren.secondary, lines = 1) }
                SwitchRow("Send what I watch to ${tracker.label}", a.scrobble, line = true) { act { state.api?.trackerScrobble(tracker, it) } }
                a.watchlist?.let { w -> SwitchRow("Sync my watchlist", w, watchlistSyncNote(tracker.label), line = true) { act { state.api?.trackerWatchlist(tracker, it) } } }
                CardRow("Import history again", onClick = { act { state.api?.trackerImport(tracker) } }, enabled = !s.bringing, line = true)
                CardRow("Disconnect", onClick = { act { state.api?.trackerUnlink(tracker) } }, danger = true, line = true)
            }
            pending != null && s.waiting -> {
                CardRow("Code") { SelectionContainer { androidx.compose.material3.Text(pending.userCode, fontSize = 20.sp, fontWeight = FontWeight.Bold, fontFamily = androidx.compose.ui.text.font.FontFamily.Monospace, color = Wren.cream) } }
                CardRow("Open ${pending.url.removePrefix("https://").removePrefix("http://")}", onClick = { runCatching { uri.openUri(pending.urlComplete ?: pending.url) } }, line = true)
                CardRow("Cancel", onClick = { act { state.api?.trackerCancelLink(tracker) } }, line = true)
            }
            else -> CardRow("Connect ${tracker.label}", onClick = { act { state.api?.trackerLink(tracker)?.let { runCatching { uri.openUri(it.urlComplete ?: it.url) } } } })
        }
    }
}

/** Signs in a TV showing a code: to this account, or to this server as you. */
@Composable
fun LinkTvScreen() {
    val state = LocalAppState.current
    var code by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var pending by remember { mutableStateOf<AppState.TvCode?>(null) }
    var linked by remember { mutableStateOf<String?>(null) }
    fun lookUp() {
        if (busy || normalizeTvCode(code).length < 8) return
        busy = true
        state.scope.launch {
            try { pending = state.lookUpTvCode(code); error = null } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message }
            busy = false
        }
    }
    Page("Sign in a TV") {
        SettingsList {
            item {
                RowCard {
                    Column(Modifier.padding(16.dp)) {
                        val done = linked
                        if (done != null) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                Symbol(Icons.Rounded.CheckCircle, 24.dp, Wren.good)
                                Words("$done is signed in as ${state.viewerName}", 16.sp, weight = FontWeight.SemiBold)
                            }
                            Capsule("Sign in another TV", { linked = null; code = "" }, Modifier.padding(top = 14.dp))
                            return@Column
                        }
                        Words("Type the code on your TV", 16.sp, weight = FontWeight.Medium)
                        Words("On the TV, choose Sign in with your phone.", 13.sp, color = Wren.secondary)
                        Row(Modifier.padding(top = 14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            Box(Modifier.weight(1f).height(48.dp).background(Wren.background, RoundedCornerShape(12.dp)).padding(horizontal = 14.dp), contentAlignment = Alignment.CenterStart) {
                                PlainField(code, { code = it.uppercase(); error = null }, "ABCD-EFGH", Modifier.fillMaxWidth(), ImeAction.Go, onDone = ::lookUp)
                            }
                            Capsule("Continue", ::lookUp, primary = true, enabled = !busy && normalizeTvCode(code).length == 8, height = 46.dp)
                        }
                        error?.let { Words(it, 13.sp, Modifier.padding(top = 10.dp), color = Wren.bad) }
                    }
                }
            }
        }
    }
    pending?.let { p ->
        AskSheet("Sign in this TV?", if (p.account) "${p.device} will be signed in to your Wren TV account (${state.accountEmail ?: "this account"}) and open your servers."
            else "${p.device} will be signed in to ${state.server?.name ?: "this server"} as ${state.viewerName}.", "Sign in", { pending = null }, danger = false) {
            state.scope.launch { try { state.approveTvCode(p); linked = p.device; code = "" } catch (e: CancellationException) { throw e } catch (e: Exception) { error = e.message } }
        }
    }
}
