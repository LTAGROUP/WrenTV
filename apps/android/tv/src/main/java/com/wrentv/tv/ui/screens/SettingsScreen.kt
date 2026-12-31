package com.wrentv.tv.ui.screens

import androidx.compose.animation.Crossfade
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.ClosedCaptionOff
import androidx.compose.material.icons.rounded.GridView
import androidx.compose.material.icons.rounded.PersonOutline
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Tv
import androidx.compose.material.icons.rounded.Visibility
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.ContinueAfters
import com.wrentv.tv.data.OfflineItem
import com.wrentv.tv.data.ProfilePage
import com.wrentv.tv.data.TRAKT_CREDIT
import com.wrentv.tv.data.Tracker
import com.wrentv.tv.data.TrackerStatus
import com.wrentv.tv.data.UserPrefs
import com.wrentv.tv.data.WatchedPercents
import com.wrentv.tv.data.WrenCollection
import com.wrentv.tv.data.about
import com.wrentv.tv.data.profile
import com.wrentv.tv.data.viewerName
import com.wrentv.tv.data.TrackerLinks
import com.wrentv.tv.data.isKids
import com.wrentv.tv.data.trackerCancelLink
import com.wrentv.tv.data.trackerImport
import com.wrentv.tv.data.trackerLink
import com.wrentv.tv.data.trackerScrobble
import com.wrentv.tv.data.trackerUnlink
import com.wrentv.tv.data.trackerWatchlist
import com.wrentv.tv.data.watchlistSyncNote
import com.wrentv.tv.player.DeviceCaps
import com.wrentv.tv.ui.AddFace
import com.wrentv.tv.ui.ConfirmPanel
import com.wrentv.tv.ui.FormSection
import com.wrentv.tv.ui.ListRow
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.LocalNotices
import com.wrentv.tv.ui.PageGutter
import com.wrentv.tv.ui.PickRow
import com.wrentv.tv.ui.PosterSizes
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.ProfileFace
import com.wrentv.tv.ui.QrCode
import com.wrentv.tv.ui.RemoteImage
import com.wrentv.tv.ui.ReportScroll
import com.wrentv.tv.ui.Route
import com.wrentv.tv.ui.SubtitlePreview
import com.wrentv.tv.ui.SubtitleStyleRows
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.ToggleRow
import com.wrentv.tv.ui.TopBarSpace
import com.wrentv.tv.ui.ViewerFace
import com.wrentv.tv.ui.ViewerLanguages
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.update.Updater
import com.wrentv.tv.ui.formatBytes
import com.wrentv.tv.ui.rememberFocus
import com.wrentv.tv.ui.rememberLoaded
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private enum class Part(val title: String, val icon: ImageVector) {
    Account("Account", Icons.Rounded.PersonOutline), Playback("Playback", Icons.Rounded.PlayArrow), Subtitles("Subtitles", Icons.Rounded.ClosedCaptionOff),
    Watching("Watching", Icons.Rounded.Visibility), Browsing("Browsing", Icons.Rounded.GridView), ThisTv("This TV", Icons.Rounded.Tv),
}

private val hdrModes = listOf("auto" to "Automatic", "on" to "Always on", "off" to "Off (convert to SDR)")

/** Settings: a list of its parts down the side, and the one the remote is on beside it. */
@Composable
fun SettingsScreen() {
    val state = LocalAppState.current
    val notices = LocalNotices.current
    var part by rememberSaveable { mutableStateOf(Part.Account) }
    var prefs by remember { mutableStateOf<UserPrefs?>(null) }
    LaunchedEffect(state.user?.id) { prefs = runCatching { state.api?.prefs() }.getOrNull() }
    fun save(p: UserPrefs) {
        val before = prefs
        prefs = p
        state.scope.launch {
            try {
                state.api?.setPrefs(p)?.let { prefs = it }
            } catch (e: Exception) {
                prefs = before
                notices.show("Couldn’t save: ${e.message}")
            }
        }
    }
    val lists = Part.entries.associateWith { rememberLazyListState() }
    ReportScroll(lists.getValue(part))
    val tab = remember { FocusRequester() }
    Column(Modifier.fillMaxSize().padding(horizontal = PageGutter)) {
        Words("Settings", 34.sp, Modifier.padding(top = TopBarSpace, bottom = 16.dp), heading = true)
        Row(horizontalArrangement = Arrangement.spacedBy(28.dp)) {
            // Left from anywhere comes back to the part that's showing.
            Column(Modifier.width(186.dp).focusProperties { onEnter = { runCatching { tab.requestFocus() } } }.focusGroup(), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Part.entries.forEach { p ->
                    PartTab(p, part == p, Modifier.then(if (part == p) Modifier.focusRequester(tab) else Modifier).rememberFocus("part:${p.name}", default = p == part)) { part = p }
                }
            }
            Crossfade(part, label = "part", modifier = Modifier.weight(1f)) { p ->
                LazyColumn(Modifier.fillMaxSize().focusGroup(), state = lists.getValue(p), contentPadding = PaddingValues(bottom = 60.dp)) {
                    item {
                        Column {
                            when (p) {
                                Part.Account -> AccountPart()
                                Part.Playback -> PlaybackPart(prefs, ::save)
                                Part.Subtitles -> SubtitlesPart()
                                Part.Watching -> WatchingPart(prefs, ::save)
                                Part.Browsing -> BrowsingPart()
                                Part.ThisTv -> ThisTvPart()
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PartTab(p: Part, on: Boolean, modifier: Modifier, choose: () -> Unit) {
    // Moving onto it shows it; there's nothing to press for.
    Press(choose, modifier.fillMaxWidth().onFocusChanged { if (it.isFocused) choose() }, RoundedCornerShape(10.dp), ring = false, grow = 1f) { focused ->
        val ink = if (focused) Wren.ink else Wren.cream.copy(alpha = if (on) 1f else 0.72f)
        Row(Modifier.fillMaxWidth().height(42.dp).background(if (focused) Wren.cream else if (on) Wren.cream.copy(alpha = 0.11f) else Color.Transparent, RoundedCornerShape(10.dp)).padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(11.dp)) {
            Symbol(p.icon, 20.dp, ink)
            Words(p.title, 16.sp, weight = if (on || focused) FontWeight.SemiBold else FontWeight.Normal, color = ink, lines = 1)
        }
    }
}

@Composable
private fun AccountPart() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    var leaving by remember { mutableStateOf(false) }
    val opens: @Composable (Boolean) -> Unit = { Symbol(Icons.AutoMirrored.Rounded.KeyboardArrowRight, 22.dp, if (it) Wren.ink.copy(alpha = 0.7f) else Wren.secondary) }
    state.profile?.let { me ->
        val manage = state.profiles.canManage
        FormSection("Profiles", if (manage) "Only the main profile sees this list. Everyone else can change their own name, monster and PIN." else null) {
            (if (manage) state.profiles.list else listOf(me)).forEach { p ->
                ListRow(p.name, { state.profiles.page = ProfilePage.Edit(p.id) }, Modifier.rememberFocus("set:p:${p.id}"), detail = p.about(p.id == me.id), leading = { ProfileFace(p, 42.dp) }, trailing = opens)
            }
            if (manage) ListRow("Add profile", { state.profiles.page = ProfilePage.Add }, Modifier.rememberFocus("set:p:add"), leading = { AddFace(42.dp) }, trailing = opens)
        }
    }
    val server = state.server
    FormSection("Account") {
        Row(Modifier.padding(horizontal = 14.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            ViewerFace(state, 50.dp)
            Column {
                Words(state.viewerName, 18.sp, heading = true, lines = 1)
                Words(state.accountEmail ?: state.user?.username ?: "", 13.5.sp, color = Wren.secondary, lines = 1)
            }
        }
        if (state.account != null) ListRow("Server", { state.switchServer() }, Modifier.rememberFocus("set:switch"), detail = listOfNotNull(server?.name, connectionLabel(state.api?.baseUrl?.toString())).joinToString(" · "), value = "Switch server")
        else Column(Modifier.padding(horizontal = 14.dp, vertical = 9.dp)) {
            Words("Server", 16.sp, weight = FontWeight.Medium)
            Words(listOfNotNull(server?.name, connectionLabel(state.api?.baseUrl?.toString())).joinToString(" · "), 13.5.sp, color = Wren.secondary, lines = 1)
        }
        ListRow("Sign out", { leaving = true }, Modifier.rememberFocus("set:signout"), detail = "Downloads stay on this TV")
    }
    // One place asks about them all, and keeps asking while one is waiting.
    val links = remember(state.user?.id) { TrackerLinks() }
    LaunchedEffect(links, links.tick, state.api) { links.watch(state.api) }
    links.shown.forEach { (t, s) -> key(t.id) { TrackerSection(t, s, links::reload) } }
    val saved = state.downloads.items
    if (saved.isNotEmpty() || state.limits?.canDownload == true) FormSection("Downloads") {
        val done = saved.count { it.status == OfflineItem.Status.DONE }
        ListRow("Downloads on this TV", { nav.push(Route.Downloads) }, Modifier.rememberFocus("set:downloads"),
            detail = "$done saved" + (saved.size - done).takeIf { it > 0 }?.let { " · $it in progress" }.orEmpty(),
            value = formatBytes(saved.sumOf { if (it.status == OfflineItem.Status.DONE) it.size else it.received }), trailing = opens)
    }
    if (leaving) ConfirmPanel("Sign out?", "You’ll need to sign in again to watch from ${server?.name ?: "this server"}.", "Sign out", { leaving = false }, destructive = true) { state.signOut() }
}

@Composable
private fun PlaybackPart(p: UserPrefs?, save: (UserPrefs) -> Unit) {
    val state = LocalAppState.current
    val on = p != null
    FormSection("Playback", "${if (state.profile == null) "Saved to your account" else "Saved to your profile"}, so it applies on every device.") {
        PickRow("Audio language", listOf("" to "The file’s own") + ViewerLanguages, p?.audioLanguage ?: "", { p?.copy(audioLanguage = it)?.let(save) }, Modifier.rememberFocus("set:audio"), "Movies and episodes start in it when they have it", on)
        PickRow("Subtitles", listOf("" to "Off") + ViewerLanguages, p?.subtitleLanguage ?: "", { p?.copy(subtitleLanguage = it)?.let(save) }, Modifier.rememberFocus("set:subs"), "Found online when a file has none that fit", on)
        ToggleRow("Forced subtitles", p?.forcedSubtitles ?: true, { p?.copy(forcedSubtitles = it)?.let(save) }, Modifier.rememberFocus("set:forced"), "Foreign-language lines and signs, even with subtitles off", on)
        ToggleRow("Subtitles with foreign audio", p?.foreignAudioSubtitles ?: true, { p?.copy(foreignAudioSubtitles = it)?.let(save) }, Modifier.rememberFocus("set:foreign"), "In your audio language, when a title plays in another", on)
    }
}

@Composable
private fun SubtitlesPart() = FormSection("Subtitle style", "Kept on this TV. Subtitles that are pictures (from Blu-rays and DVDs), and some with a design of their own, only change size and height.") {
    SubtitlePreview(Modifier.padding(8.dp).fillMaxWidth().height(150.dp))
    SubtitleStyleRows()
}

@Composable
private fun WatchingPart(p: UserPrefs?, save: (UserPrefs) -> Unit) = FormSection("Watching") {
    val after = p?.continueAfter ?: 30
    PickRow("Counts as watched at", WatchedPercents.map { it to "$it%" }, p?.watchedPercent ?: 90, { p?.copy(watchedPercent = it)?.let(save) }, Modifier.rememberFocus("set:watched"), "How far in a movie or episode is done", p != null)
    PickRow("Add to Continue Watching after", ContinueAfters + if (ContinueAfters.any { it.first == after }) emptyList() else listOf(after to "$after seconds"), after, { p?.copy(continueAfter = it)?.let(save) },
        Modifier.rememberFocus("set:continue"), "How long you watch before it’s there", p != null)
}

@Composable
private fun BrowsingPart() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    // Real posters to show the sizes with.
    val samples = rememberLoaded<List<String>>("settings:posters") {
        state.api?.layout("home", 0, 6)?.rows?.flatMap { r -> r.titles.orEmpty().mapNotNull { it.posterPath } + r.items.orEmpty().mapNotNull { it.posterPath } }?.distinct()?.take(9)
    }
    FormSection("Browsing", "The poster size is saved to your account, so every app you sign in to uses it.") {
        PickRow("Poster size", PosterSizes, state.posterSize, { state.posterSize = it }, Modifier.rememberFocus("set:posters"), "How big posters and tiles are")
        val w = 74.dp * posterSizeScale(state.posterSize)
        Row(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 8.dp).height(w * 1.5f).clip(RoundedCornerShape(8.dp)), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            samples.value.orEmpty().forEach { RemoteImage(state.api?.imageUrl(it), Modifier.size(w, w * 1.5f).clip(RoundedCornerShape(8.dp))) }
        }
        ListRow("Page layouts", { nav.push(Route.Layouts) }, Modifier.rememberFocus("set:layouts"), "Choose the rows on Home, Movies and TV Shows, and their order", trailing = { Symbol(Icons.AutoMirrored.Rounded.KeyboardArrowRight, 22.dp, if (it) Wren.ink.copy(alpha = 0.7f) else Wren.secondary) })
        if (!state.isKids) ListRow("My catalogs", { nav.push(Route.MyCatalogs) }, Modifier.rememberFocus("set:catalogs"), "Lists and addon catalogs only you see", trailing = { Symbol(Icons.AutoMirrored.Rounded.KeyboardArrowRight, 22.dp, if (it) Wren.ink.copy(alpha = 0.7f) else Wren.secondary) })
    }
}

private fun posterSizeScale(size: String) = when (size) { "small" -> 0.85f; "large" -> 1.25f; else -> 1f }

@Composable
private fun ThisTvPart() {
    val state = LocalAppState.current
    val context = LocalContext.current
    val detected = remember { DeviceCaps.displayHdr(context).first }
    val collections = rememberLoaded<List<WrenCollection>>("collections:null") { state.api?.collections(null) }
    FormSection("Picture") {
        PickRow("HDR", hdrModes, state.hdrMode, { state.hdrMode = it }, Modifier.rememberFocus("set:hdr"),
            if (detected) "This TV reports HDR" else "This TV doesn’t report HDR. Check its HDMI input’s HDR setting (Input Signal Plus on Samsung)")
    }
    FormSection("Sound") {
        ToggleRow("Interface sounds", state.uiSounds, { state.uiSounds = it }, Modifier.rememberFocus("set:sounds"), "A click as you move around")
        ToggleRow("Theme music", state.themeMusic, { state.themeMusic = it }, Modifier.rememberFocus("set:theme"), "Plays a show’s theme on its page")
    }
    FormSection("Screensaver", "Everything here is kept on this TV." + if (Updater.enabled) "" else " Wren TV for Android TV ${Updater.version}") {
        ToggleRow("Screensaver", state.screensaverOn, { state.screensaverOn = it }, Modifier.rememberFocus("set:screensaver-on"), "Starts after a few idle minutes. Your TV’s own screensaver isn’t affected")
        PickRow("Show", screensaverChoices(collections.value), state.screensaver, { state.screensaver = it }, Modifier.rememberFocus("set:screensaver"), "Artwork that drifts past with the time", state.screensaverOn)
    }
    if (Updater.enabled) FormSection("Updates", "Wren TV for Android TV ${Updater.version}") {
        val u = Updater.offer
        val p = Updater.progress
        if (u != null) ListRow("Update to ${u.version}", { Updater.install() }, Modifier.rememberFocus("set:update"),
            Updater.problem ?: if (p != null) "Downloading… ${(p * 100).toInt()}%" else if (Updater.needsAllowing) "Android will ask you to let Wren TV install apps first" else "You stay signed in")
        else ListRow("Check for updates", { Updater.checkNow() }, Modifier.rememberFocus("set:update"),
            Updater.problem ?: if (Updater.checking) "Checking…" else if (Updater.checked) "You have the latest version" else "Looks for a new version each time it opens")
        if (Updater.canBeAutomatic) ToggleRow("Update automatically", Updater.automatic, { Updater.automatic = it }, Modifier.rememberFocus("set:auto-update"), "After the first update, new versions go in by themselves while you’re not using the app")
    }
}

private fun screensaverChoices(collections: List<WrenCollection>?): List<Pair<String, String>> =
    listOf("auto" to "Library highlights") +
        collections.orEmpty().filter { it.active != false }.map { "collection:${it.id}" to it.name } +
        ("clock" to "Clock only")

/** Where the TV reaches the server, in words: the address itself means nothing on the couch. */
private fun connectionLabel(url: String?): String? {
    val host = url?.let { runCatching { java.net.URI(it).host }.getOrNull() } ?: return null
    // Relay-style names carry the LAN address dashed ("192-168-1-5.<id>.wrentv.net").
    val ip = host.substringBefore('.').replace('-', '.').takeIf { host.contains(".wrentv.net") } ?: host
    val local = ip.startsWith("192.168.") || ip.startsWith("10.") || ip == "localhost" ||
        Regex("""^172\.(1[6-9]|2\d|3[01])\.""").containsMatchIn(ip) || host.endsWith(".local")
    return if (local) "Connected on your home network" else "Connected over the internet"
}

/**
 * Linking a tracker: what's watched here is sent there, its history imported,
 * and the watchlists follow each other. The code is entered on a phone.
 */
@Composable
private fun TrackerSection(tracker: Tracker, s: TrackerStatus, reload: () -> Unit) {
    val state = LocalAppState.current
    val notices = LocalNotices.current
    fun act(f: suspend () -> Unit) {
        state.scope.launch { runCatching { f() }.onFailure { notices.show("${tracker.label}: ${it.message}") }; reload() }
    }
    val a = s.account
    val pending = s.pending
    FormSection(tracker.label, s.note(tracker.label) + if (tracker.id == "trakt") "\n$TRAKT_CREDIT" else "") {
        when {
            s.linked && a != null -> {
                ListRow("Linked to ${a.username.ifEmpty { tracker.label }}", {}, Modifier.rememberFocus("set:${tracker.id}"))
                ToggleRow("Send what I watch to ${tracker.label}", a.scrobble, { on -> act { state.api?.trackerScrobble(tracker, on) } }, Modifier.rememberFocus("set:${tracker.id}-scrobble"))
                a.watchlist?.let { w -> ToggleRow("Sync my watchlist", w, { on -> act { state.api?.trackerWatchlist(tracker, on) } }, Modifier.rememberFocus("set:${tracker.id}-watchlist"), watchlistSyncNote(tracker.label)) }
                ListRow("Import history again", { act { state.api?.trackerImport(tracker) } }, Modifier.rememberFocus("set:${tracker.id}-import"), enabled = !s.bringing)
                ListRow("Disconnect", { act { state.api?.trackerUnlink(tracker) } }, Modifier.rememberFocus("set:${tracker.id}-unlink"))
            }
            pending != null && s.waiting -> {
                Row(Modifier.fillMaxWidth().padding(18.dp), horizontalArrangement = Arrangement.spacedBy(28.dp), verticalAlignment = Alignment.CenterVertically) {
                    QrCode(pending.urlComplete ?: pending.url, size = 160.dp)
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Words("On your phone, open ${pending.url.removePrefix("https://").removePrefix("http://")} and enter", 15.sp, color = Wren.secondary)
                        Words(pending.userCode, 34.sp, heading = true)
                    }
                }
                ListRow("Cancel", { act { state.api?.trackerCancelLink(tracker) } }, Modifier.rememberFocus("set:${tracker.id}-cancel"))
            }
            else -> ListRow("Connect ${tracker.label}", { act { state.api?.trackerLink(tracker) } }, Modifier.rememberFocus("set:${tracker.id}-link"))
        }
    }
}
