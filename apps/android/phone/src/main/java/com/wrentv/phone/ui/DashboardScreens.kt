package com.wrentv.phone.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.MoreVert
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.wrentv.tv.data.ActivityResponse
import com.wrentv.tv.data.AttemptPage
import com.wrentv.tv.data.HistoryPage
import com.wrentv.tv.data.HistoryRow
import com.wrentv.tv.data.LibraryStats
import com.wrentv.tv.data.NowPlaying
import com.wrentv.tv.data.PeopleAdmin
import com.wrentv.tv.data.SentInvite
import com.wrentv.tv.data.ServerPerson
import com.wrentv.tv.data.StatCount
import com.wrentv.tv.data.StatsResponse
import com.wrentv.tv.data.SystemResponse
import com.wrentv.tv.data.UserLimitsPatch
import com.wrentv.tv.data.ViewerDetail
import com.wrentv.tv.data.ViewerDevice
import com.wrentv.tv.data.ViewerRules
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.util.Locale

// The server's dashboard for its admins: what's playing now, what's been
// played, everyone who can use the server, and the libraries. Looking after
// the server itself is left to its own web console.

@Composable
fun DashboardScreen() {
    var tab by rememberSaveable { mutableStateOf("now") }
    Page("Dashboard") {
        Column(Modifier.fillMaxSize()) {
            ChipRow(Modifier.padding(vertical = 8.dp)) {
                listOf("now" to "Now", "history" to "History", "people" to "People", "libraries" to "Libraries").forEach { (id, label) ->
                    Chip(label, tab == id) { tab = id }
                }
            }
            // Each page keeps its own place while it's open.
            androidx.compose.runtime.key(tab) {
                Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = metrics().gutter, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    when (tab) {
                        "history" -> HistoryPart()
                        "people" -> PeoplePart()
                        "libraries" -> LibrariesPart()
                        else -> NowPart()
                    }
                    Gap(16.dp)
                }
            }
        }
    }
}

// Now

@Composable
private fun NowPart() {
    val state = LocalAppState.current
    val scope = rememberCoroutineScope()
    var act by remember { mutableStateOf<ActivityResponse?>(null) }
    var sys by remember { mutableStateOf<SystemResponse?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var stopping by remember { mutableStateOf<NowPlaying?>(null) }
    LaunchedEffect(Unit) {
        while (true) {
            attempt({ error = it }) { act = state.api?.activity(); error = null }
            delay(3000)
        }
    }
    LaunchedEffect(Unit) {
        while (true) {
            attempt { sys = state.api?.system("1h") }
            delay(30_000)
        }
    }
    val a = act
    if (a == null) { Waiting(error); return }
    // The last answer stays up while the server can't be reached.
    error?.let { Problem(it) }
    Figures(listOf("${a.totals.streams}" to "Watching", "${a.totals.transcode}" to "Converting", (mbps(a.totals.kbps).removeSuffix(" Mbps")) to "Mbps sent"))
    Panel("Now playing") {
        if (a.sessions.isEmpty()) Quiet("Nothing is playing.")
        a.sessions.forEachIndexed { i, s ->
            if (i > 0) Line()
            Playing(s, a.serverTime) { stopping = s }
        }
    }
    val sample = a.system
    val info = a.systemInfo ?: sys?.info
    if (sample != null) Panel("Server") {
        Gauge("Processor", (sample.cpu / 100).toFloat(), percent(sample.cpu / 100))
        if (info != null && info.memTotal > 0) Gauge("Memory", sample.mem.toFloat() / info.memTotal, "${size(sample.mem)} of ${size(info.memTotal)}")
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            Text("Network"); Text("${mbps(a.totals.lanKbps)} at home · ${mbps(a.totals.wanKbps)} away", color = Wren.secondary)
        }
        sys?.disks?.forEach { d ->
            if (d.total > 0) Gauge(d.label.ifEmpty { d.path }, (d.total - d.free).toFloat() / d.total, "${size(d.free)} free of ${size(d.total)}")
        }
    }
    stopping?.let { s ->
        var message by remember(s.sessionId) { mutableStateOf("") }
        AlertDialog(
            { stopping = null },
            confirmButton = { TextButton({
                stopping = null
                scope.launch { attempt({ error = it }) { state.api?.killSession(s.sessionId, message.trim()); act = state.api?.activity() } }
            }) { Text("Stop stream", color = Wren.bad) } },
            dismissButton = { TextButton({ stopping = null }) { Text("Cancel") } },
            title = { Text("Stop ${s.userName.ifEmpty { "this stream" }}?") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text("Their player stops and shows your message.")
                    OutlinedTextField(message, { message = it }, Modifier.fillMaxWidth(), label = { Text("Message (optional)") })
                }
            },
            containerColor = Wren.surface,
        )
    }
}

@Composable
private fun Playing(s: NowPlaying, now: Double, stop: () -> Unit) {
    val api = LocalAppState.current.api
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        RemoteImage(if (s.isLive) s.channelLogo else api?.imageUrl(s.posterPath, "w185"), Modifier.size(56.dp, 84.dp).clip(RoundedCornerShape(6.dp)))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(s.title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            s.subtitle?.takeIf { it.isNotEmpty() }?.let { Small(it) }
            Small(listOf(s.userName, s.client, if (s.local == true) "at home" else if (s.local == false) "away" else "").filter { it.isNotEmpty() }.joinToString(" · "))
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Box(Modifier.size(8.dp).clip(CircleShape).background(methodColor(s.method)))
                Small(listOf(if (s.audioOnly) "Sound converted" else methodName(s.method), s.quality).filter { it.isNotEmpty() }.joinToString(" · "))
            }
            if (s.method == "transcode") s.reasons?.takeIf { it.isNotEmpty() }?.let { Small("Because: ${it.joinToString(", ")}", lines = 2) }
            if (!s.isLive && s.duration > 0) {
                val at = s.positionAt(now)
                Bar((at / s.duration).toFloat())
                Small("${if (s.isPaused) "Paused at " else ""}${formatClock(at)} of ${formatClock(s.duration)}")
            }
            TextButton(stop, contentPadding = androidx.compose.foundation.layout.PaddingValues(0.dp)) { Text("Stop stream", color = Wren.bad) }
        }
    }
}

// History

@Composable
private fun HistoryPart() {
    var part by rememberSaveable { mutableStateOf("plays") }
    Segments(listOf("plays" to "Plays", "failed" to "Failed", "time" to "Over time"), part) { part = it }
    when (part) {
        "failed" -> Failed()
        "time" -> OverTime()
        else -> Plays()
    }
}

@Composable
private fun Plays() {
    val state = LocalAppState.current
    var search by rememberSaveable { mutableStateOf("") }
    var days by rememberSaveable { mutableIntStateOf(0) }
    var kind by rememberSaveable { mutableStateOf("") }
    var method by rememberSaveable { mutableStateOf("") }
    var user by rememberSaveable { mutableStateOf("") }
    var limit by remember { mutableIntStateOf(50) }
    var people by remember { mutableStateOf(listOf("" to "Everyone")) }
    var page by remember { mutableStateOf<HistoryPage?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) { attempt { people = listOf("" to "Everyone") + (state.api?.viewers() ?: emptyList()).map { it.userId to it.name } } }
    LaunchedEffect(search, days, kind, method, user, limit) {
        // Waits out typing in the search box.
        delay(250)
        attempt({ error = it }) { page = state.api?.history(days, user, kind, method, search.trim(), limit); error = null }
    }
    SearchBox(search, "Search titles, players or addresses") { search = it; limit = 50 }
    androidx.compose.foundation.layout.FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Pick(user, people) { user = it }
        Pick(days, listOf(0 to "All time", 1 to "Last 24 hours", 7 to "Last 7 days", 30 to "Last 30 days", 365 to "Last year")) { days = it }
        Pick(kind, listOf("" to "Everything", "movie" to "Movies", "episode" to "TV episodes")) { kind = it }
        Pick(method, listOf("" to "Any playback", "direct" to "Original", "remux" to "Repackaged", "transcode" to "Converted")) { method = it }
    }
    val p = page
    if (p == null) { Waiting(error); return }
    error?.let { Problem(it) }
    Panel("${number(p.total)} ${if (p.total == 1) "play" else "plays"}") {
        if (p.rows.isEmpty()) Quiet("No plays match.")
        PlayRows(p.rows, true)
        if (p.total > p.rows.size && limit < 500) TextButton({ limit += 50 }) { Text("Show more") }
    }
}

@Composable
private fun PlayRows(rows: List<HistoryRow>, names: Boolean) = rows.forEachIndexed { i, h ->
    if (i > 0) Line()
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(if (h.kind == "episode" && h.showTitle != null) "${h.showTitle}: ${h.title}" else h.title, Modifier.weight(1f),
                fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Small(ago(h.startedAt))
        }
        Small(listOf(if (names) h.userName else "", h.client).filter { it.isNotEmpty() }.joinToString(" · "))
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Box(Modifier.size(8.dp).clip(CircleShape).background(methodColor(h.method)))
            Small("${methodName(h.method)} · ${if (h.playedSeconds >= 60) formatDuration(h.playedSeconds) else "under a minute"}${if (h.completed) " · finished" else ""}")
        }
    }
}

@Composable
private fun Failed() {
    val state = LocalAppState.current
    var search by rememberSaveable { mutableStateOf("") }
    var limit by remember { mutableIntStateOf(50) }
    var page by remember { mutableStateOf<AttemptPage?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(search, limit) {
        delay(250)
        attempt({ error = it }) { page = state.api?.attempts(90, "failed", search.trim(), limit); error = null }
    }
    SearchBox(search, "Search titles") { search = it; limit = 50 }
    val p = page
    if (p == null) { Waiting(error); return }
    error?.let { Problem(it) }
    Panel("Failed plays") {
        if (p.rows.isEmpty()) Quiet(if (search.isBlank()) "Nothing has failed in the last 90 days." else "No failed plays match.")
        p.rows.forEachIndexed { i, a ->
            if (i > 0) Line()
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(a.title, Modifier.weight(1f), fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Small(ago(a.startedAt))
                }
                Small(listOf(a.userName, a.client).filter { it.isNotEmpty() }.joinToString(" · "))
                Text(a.error?.ifEmpty { null }?.replaceFirstChar { it.uppercase() } ?: "The player didn't say why.", color = Wren.warn, style = MaterialTheme.typography.bodyMedium)
            }
        }
        if (p.total > p.rows.size && limit < 500) TextButton({ limit += 50 }) { Text("Show more") }
    }
}

@Composable
private fun OverTime() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    var days by rememberSaveable { mutableIntStateOf(30) }
    var d by remember { mutableStateOf<StatsResponse?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(days) { attempt({ error = it }) { d = state.api?.stats(days); error = null } }
    Segments(listOf(7 to "7 days", 30 to "30 days", 90 to "90 days", 365 to "1 year"), days) { days = it }
    val s = d?.stats
    if (s == null) { Waiting(error); return }
    error?.let { Problem(it) }
    Figures(listOf(number(s.plays) to "Plays", hours(s.hours) to "Hours", number(s.users) to "People"))
    Panel("Plays per day") { Bars(s.daily.map { it.plays.toFloat() }, s.daily.firstOrNull()?.date, s.daily.lastOrNull()?.date) { "${it.toInt()} plays" } }
    Panel("Hours per day") { Bars(s.daily.map { it.hours.toFloat() }, s.daily.firstOrNull()?.date, s.daily.lastOrNull()?.date) { "${hours(it.toDouble())} hours" } }
    Panel("How it was sent") { Shares(s.byMethod?.map { it.copy(name = methodName(it.name)) }) }
    listOf("Most watched movies" to s.topMovies, "Most watched shows" to s.topShows).forEach { (title, list) ->
        if (!list.isNullOrEmpty()) Panel(title) { Shares(list.take(8).map { StatCount(it.title, it.plays) }) }
    }
    s.topUsers?.takeIf { it.isNotEmpty() }?.let { top ->
        Panel("Who watched most") {
            top.forEach { u ->
                Row(Modifier.fillMaxWidth().clickable { nav.push(Route.DashboardPerson(u.userId)) }.padding(vertical = 4.dp), horizontalArrangement = Arrangement.SpaceBetween) {
                    Text(u.name); Text("${hours(u.hours)} h", color = Wren.secondary)
                }
            }
        }
    }
}

// People

@Composable
private fun PeoplePart() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val scope = rememberCoroutineScope()
    val admin = remember { PeopleAdmin(state) }
    var all by remember { mutableStateOf<PeopleAdmin.Everyone?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var tick by remember { mutableIntStateOf(0) }
    var inviting by remember { mutableStateOf(false) }
    var cancelling by remember { mutableStateOf<SentInvite?>(null) }
    var editing by remember { mutableStateOf<ServerPerson?>(null) }
    LaunchedEffect(tick) { attempt({ error = it }) { all = admin.load(); error = null } }
    val e = all
    if (e == null) { Waiting(error); return }
    error?.let { Problem(it) }
    if (admin.isOwner) Row { Chip("Invite someone", false, Icons.Rounded.PersonAdd) { inviting = true } }
    else if (state.server?.usesAccounts == true) Quiet("Only the server's owner can invite people or remove them.")
    e.sharingError?.let { Problem(it) }
    if (e.invites.isNotEmpty()) Panel("Waiting for an answer") {
        e.invites.forEachIndexed { i, x ->
            if (i > 0) Line()
            var menu by remember(x.id) { mutableStateOf(false) }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(x.email, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
                    Small(libraryNames(x.library_ids, e))
                }
                Box {
                    IconButton({ menu = true }) { Icon(Icons.Rounded.MoreVert, "Invite options") }
                    DropdownMenu(menu, { menu = false }) {
                        DropdownMenuItem({ Text("Send it again") }, { menu = false; scope.launch { attempt({ notice = it }) { admin.resend(x); notice = "Invite sent to ${x.email}." } } })
                        DropdownMenuItem({ Text("Cancel invite", color = Wren.bad) }, { menu = false; cancelling = x })
                    }
                }
            }
        }
    }
    Panel("People") {
        if (e.people.isEmpty()) Quiet("Nobody has access yet.")
        e.people.forEachIndexed { i, p ->
            if (i > 0) Line()
            Row(Modifier.fillMaxWidth().clickable { if (p.user != null) nav.push(Route.DashboardPerson(p.id)) else editing = p },
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Initial(p.name, 38)
                Column(Modifier.weight(1f)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text(p.name, Modifier.weight(1f, false), fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        personTag(p, e, admin, state.user?.id)?.let { Badge(it) }
                    }
                    Small(p.stats?.lastPlayed?.ifEmpty { null } ?: p.email.ifEmpty { "Nothing watched yet" })
                }
                p.stats?.let { v ->
                    Column(horizontalAlignment = Alignment.End) {
                        Text("${hours(v.hours)} h", style = MaterialTheme.typography.bodyMedium)
                        Small(v.lastSeen?.takeIf { it > 0 }?.let { ago(it) } ?: "never")
                    }
                }
                Icon(Icons.Rounded.ChevronRight, null, tint = Wren.secondary)
            }
        }
    }
    if (inviting) InviteDialog(e, { inviting = false }) { email, ids ->
        val problem = admin.invite(email, ids)
        inviting = false
        notice = problem ?: "Invite sent to $email."
        tick++
    }
    editing?.let { p -> AccessDialog(p, e, admin, { editing = null }) { editing = null; tick++ } }
    cancelling?.let { x ->
        Confirm("Cancel this invite?", "${x.email} won't be able to accept it.", "Cancel invite", "Keep it", { cancelling = null }) {
            cancelling = null
            scope.launch { attempt({ notice = it }) { admin.cancel(x) }; tick++ }
        }
    }
    notice?.let { n ->
        AlertDialog({ notice = null }, confirmButton = { TextButton({ notice = null }) { Text("OK") } }, text = { Text(n) }, containerColor = Wren.surface)
    }
}

private fun personTag(p: ServerPerson, e: PeopleAdmin.Everyone, admin: PeopleAdmin, me: String?): String? = when {
    p.user == null -> "Not signed in yet"
    p.user?.isAdmin == true -> if (p.id == me && admin.isOwner) "Owner" else "Admin"
    e.sharingKnown && p.user?.externalId != null && p.share == null && p.id != me -> "No access"
    else -> null
}

private fun libraryNames(ids: List<String>?, e: PeopleAdmin.Everyone): String =
    if (ids == null) "All libraries" else ids.mapNotNull { id -> e.libraries.firstOrNull { it.id == id }?.name }.joinToString(", ").ifEmpty { "No libraries" }

/** One person: what they watch, on which devices, and the way to change what they may do. */
@Composable
fun DashboardPersonScreen(id: String) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val admin = remember { PeopleAdmin(state) }
    var v by remember { mutableStateOf<ViewerDetail?>(null) }
    var devices by remember { mutableStateOf<List<ViewerDevice>>(emptyList()) }
    var all by remember { mutableStateOf<PeopleAdmin.Everyone?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var tick by remember { mutableIntStateOf(0) }
    var editing by remember { mutableStateOf(false) }
    LaunchedEffect(tick) {
        attempt({ error = it }) { v = state.api?.viewer(id); error = null }
        attempt { devices = state.api?.devices(id) ?: emptyList() }
    }
    LaunchedEffect(tick) { attempt({ error = it }) { all = admin.load() } }
    val person = all?.people?.firstOrNull { it.id == id }
    Page(v?.name ?: "") {
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = metrics().gutter, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            val d = v
            if (d == null) { Waiting(error); return@Column }
            error?.let { Problem(it) }
            Small(listOfNotNull(person?.email?.ifEmpty { null }, d.lastSeen?.takeIf { it > 0 }?.let { "Last seen ${ago(it)}" }).joinToString(" · "))
            if (person != null) Row { Chip("Access and limits", false) { editing = true } }
            Figures(d.totals.map { number(it.plays) to it.label })
            if (devices.isNotEmpty()) Panel("Devices") {
                devices.forEachIndexed { i, x ->
                    if (i > 0) Line()
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Column(Modifier.weight(1f)) {
                            Text(x.name.ifEmpty { x.client }, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Small(listOfNotNull(x.client, x.version).filter { it.isNotEmpty() }.joinToString(" "))
                        }
                        Small(ago(x.lastSeen))
                    }
                }
            }
            if (d.topTitles.isNotEmpty()) Panel("Most watched") { Shares(d.topTitles.take(8).map { StatCount(it.title, it.plays) }) }
            Panel("Recent plays") { if (d.recent.isEmpty()) Quiet("Nothing watched yet.") else PlayRows(d.recent, false) }
            Gap(16.dp)
        }
    }
    val e = all
    if (editing && person != null && e != null) AccessDialog(person, e, admin, { editing = false }) { removed ->
        editing = false
        if (removed) nav.back() else tick++
    }
}

@Composable
private fun InviteDialog(e: PeopleAdmin.Everyone, close: () -> Unit, send: suspend (String, List<String>?) -> Unit) {
    val scope = rememberCoroutineScope()
    var email by remember { mutableStateOf("") }
    var ids by remember { mutableStateOf<List<String>?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val address = email.trim().lowercase(Locale.ROOT)
    AlertDialog(
        { if (!busy) close() },
        confirmButton = {
            TextButton({ busy = true; scope.launch { attempt({ error = it }) { send(address, ids) }; busy = false } },
                enabled = !busy && Regex("[^\\s@]+@[^\\s@]+\\.[^\\s@]+").matches(address) && ids?.isEmpty() != true) { Text("Send") }
        },
        dismissButton = { TextButton(close, enabled = !busy) { Text("Cancel") } },
        title = { Text("Invite someone") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(email, { email = it }, Modifier.fillMaxWidth(), label = { Text("Email address") }, singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email, autoCorrectEnabled = false))
                Small("They get an email, and accept by signing in to Wren TV with this address.", lines = 3)
                Heading("Libraries they can see")
                LibraryChoice(e, ids, true) { ids = it }
                error?.let { Problem(it) }
            }
        },
        containerColor = Wren.surface,
    )
}

/** All libraries (null, including ones added later), or the ones picked. */
@Composable
private fun LibraryChoice(e: PeopleAdmin.Everyone, ids: List<String>?, allowsAll: Boolean, change: (List<String>?) -> Unit) {
    if (allowsAll) Toggle("All libraries", ids == null) { change(if (it) null else e.libraries.map { l -> l.id }) }
    if (ids != null) e.libraries.forEach { l -> Toggle(l.name, l.id in ids) { change(if (it) ids + l.id else ids - l.id) } }
}

private val ratings = listOf("" to "No limit", "G" to "G, everyone", "6" to "6 and up", "PG" to "PG, 8 and up", "12" to "12 and up",
    "PG-13" to "PG-13, 13 and up", "15" to "15 and up", "16" to "16 and up", "R" to "R, 17 and up")
private val heights = listOf(0 to "No limit", 2160 to "4K", 1080 to "1080p", 720 to "720p", 480 to "480p")

/** What one person can watch, how much, and their way in. [done] says whether their access was removed. */
@Composable
private fun AccessDialog(p: ServerPerson, e: PeopleAdmin.Everyone, admin: PeopleAdmin, close: () -> Unit, done: (Boolean) -> Unit) {
    val state = LocalAppState.current
    val scope = rememberCoroutineScope()
    val user = p.user
    val self = user != null && user.id == state.user?.id
    val local = user != null && user.externalId == null
    val canSetLibraries = user?.isAdmin != true && (local || (p.share != null && admin.isOwner))
    val canRemove = !self && ((p.share != null && admin.isOwner) || (local && user?.isAdmin == false))
    val startIds = if (p.share != null) p.share?.library_ids else user?.libraryIds ?: emptyList()
    val startLimits = user?.let { UserLimitsPatch(it.allowStreaming, it.allowDownloads, it.maxStreams, it.maxDownloads) }
    var ids by remember { mutableStateOf(startIds) }
    var limits by remember { mutableStateOf(startLimits) }
    var saved by remember { mutableStateOf<ViewerRules?>(null) }
    var rules by remember { mutableStateOf(ViewerRules()) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var confirming by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(p.id) {
        if (user != null && !user.isAdmin) attempt({ error = it }) { val r = state.api!!.rules(user.id).rules; rules = r; saved = r }
    }
    fun act(removed: Boolean, work: suspend () -> Unit) {
        busy = true
        error = null
        scope.launch {
            var ok = false
            attempt({ error = it }) { work(); ok = true }
            busy = false
            if (ok) done(removed)
        }
    }
    fun counts(now: Int, standard: Int) = listOf(-1 to "Server default (${if (standard > 0) "$standard" else "no limit"})", 0 to "No limit") +
        (listOf(1, 2, 3, 4, 5, 6, 8, 10) + now).filter { it > 0 }.distinct().sorted().map { it to "$it" }
    AlertDialog(
        { if (!busy) close() },
        confirmButton = {
            TextButton({
                act(false) {
                    // Only what changed.
                    if (canSetLibraries && ids != startIds) admin.setLibraries(p, ids)
                    val api = state.api
                    if (user != null && api != null) {
                        limits?.takeIf { it != startLimits }?.let { api.setUserLimits(user.id, it) }
                        if (saved != null && rules != saved) api.setRules(user.id, rules)
                    }
                }
            }, enabled = !busy && !(p.share != null && canSetLibraries && ids?.isEmpty() == true)) { Text("Save") }
        },
        dismissButton = { TextButton(close, enabled = !busy) { Text("Cancel") } },
        title = { Text(p.name) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                error?.let { Problem(it) }
                Heading("Libraries")
                when {
                    user?.isAdmin == true -> Quiet("Admins see every library.")
                    canSetLibraries -> LibraryChoice(e, ids, p.share != null) { ids = it }
                    p.share != null -> Quiet(libraryNames(p.share?.library_ids, e))
                    else -> Quiet("Only the server's owner can see and change this.")
                }
                limits?.let { l ->
                    Heading("Permissions and limits")
                    if (state.server?.streaming == true) Toggle("Can stream titles that aren't in a library", l.allowStreaming) { limits = l.copy(allowStreaming = it) }
                    Choice("Streams at once", l.maxStreams, counts(l.maxStreams, e.defaults.maxStreams)) { limits = l.copy(maxStreams = it) }
                    Choice("Downloads to devices", l.allowDownloads,
                        listOf(-1 to "Server default (${if (e.defaults.deviceDownloads) "allowed" else "off"})", 1 to "Allowed", 0 to "Not allowed")) { limits = l.copy(allowDownloads = it) }
                    if (l.allowDownloads != 0) Choice("Downloads at once", l.maxDownloads, counts(l.maxDownloads, e.defaults.maxDownloads)) { limits = l.copy(maxDownloads = it) }
                }
                if (saved != null) {
                    Heading("What they can watch")
                    val rating = rules.maxRating ?: ""
                    Choice("Highest rating", rating, if (ratings.any { it.first == rating }) ratings else ratings + (rating to rating)) { rules = rules.copy(maxRating = it) }
                    if (rating.isNotEmpty()) Toggle("Show titles with no rating", rules.unrated == "allow") { rules = rules.copy(unrated = if (it) "allow" else "block") }
                    val height = rules.maxHeight ?: 0
                    Choice("Highest quality", height, if (heights.any { it.first == height }) heights else heights + (height to "${height}p")) { rules = rules.copy(maxHeight = it) }
                    Toggle("Only on the home network", rules.localOnly == true) { rules = rules.copy(localOnly = it) }
                    Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), horizontalArrangement = Arrangement.SpaceBetween) {
                        Text("Allowed hours"); Text(if (rules.allowedHours.isNullOrEmpty()) "Any time" else "Limited", color = Wren.secondary)
                    }
                    Small("Titles above the rating are hidden from them. Ratings and quality don't apply to Live TV. Allowed hours are set in the server console.", lines = 5)
                }
                if (user != null && !self) TextButton({ confirming = "signout" }, enabled = !busy) { Text("Sign out everywhere", color = Wren.bad) }
                if (canRemove) TextButton({ confirming = "remove" }, enabled = !busy) { Text(if (local) "Delete account" else "Remove access", color = Wren.bad) }
            }
        },
        containerColor = Wren.surface,
    )
    when (confirming) {
        "signout" -> Confirm("Sign ${p.name} out everywhere?", "Anything they're watching stops, and they have to sign in again on every device.", "Sign out", "Cancel", { confirming = null }) {
            confirming = null
            act(false) { state.api?.signOutUser(p.id) }
        }
        "remove" -> Confirm(if (local) "Delete ${p.name}'s account?" else "Remove ${p.name}?",
            if (local) "They're signed out, and their watch history is deleted. This can't be undone."
            else "They're signed out and can't use this server any more. Anything they're watching stops. You can invite them again later.",
            if (local) "Delete" else "Remove", "Cancel", { confirming = null }) {
            confirming = null
            act(true) { admin.remove(p) }
        }
    }
}

@Composable
private fun Confirm(title: String, text: String, yes: String, no: String, close: () -> Unit, go: () -> Unit) = AlertDialog(
    close,
    confirmButton = { TextButton(go) { Text(yes, color = Wren.bad) } },
    dismissButton = { TextButton(close) { Text(no) } },
    title = { Text(title) }, text = { Text(text) }, containerColor = Wren.surfaceHigh,
)

// Libraries

@Composable
private fun LibrariesPart() {
    val state = LocalAppState.current
    var lib by remember { mutableStateOf<LibraryStats?>(null) }
    var scanned by remember { mutableStateOf<Map<String, Long>>(emptyMap()) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) {
        attempt { scanned = state.api?.libraries()?.associate { it.id to (it.lastScanAt ?: 0L) } ?: emptyMap() }
        attempt({ error = it }) { lib = state.api?.stats(30)?.library }
    }
    val l = lib
    if (l == null) { Waiting(error); return }
    Figures(listOf(number(l.movies) to "Movies", number(l.shows) to "Shows", number(l.episodes) to "Episodes"))
    Figures(listOf(size(l.bytes) to "On disk", number(l.files) to "Files", hours(l.hours) to "Hours"))
    Panel("Libraries") {
        if (l.libraries.isNullOrEmpty()) Quiet("No libraries yet.")
        l.libraries?.forEachIndexed { i, x ->
            if (i > 0) Line()
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Column(Modifier.weight(1f)) {
                    Text(x.name, fontWeight = FontWeight.SemiBold)
                    Small(listOfNotNull("${number(x.items)} ${if (x.type == "shows") "shows" else "movies"}", x.episodes?.takeIf { x.type == "shows" }?.let { "${number(it)} episodes" },
                        x.bytes.takeIf { it > 0 }?.let { size(it) }, scanned[x.id]?.takeIf { it > 0 }?.let { "scanned ${ago(it)}" }).joinToString(" · "), lines = 2)
                }
                Small("${number(x.plays ?: 0)} plays")
            }
        }
    }
    listOf("Resolution" to l.resolutions, "Dynamic range" to l.hdr, "Video format" to l.videoCodecs, "File type" to l.containers).forEach { (title, rows) ->
        if (!rows.isNullOrEmpty()) Panel(title) { Shares(rows) }
    }
}

// Pieces

/** Runs a call and says what went wrong. A page that closes meanwhile isn't an error. */
private suspend fun attempt(failed: (String) -> Unit = {}, work: suspend () -> Unit) {
    try {
        work()
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        failed(e.message ?: "Couldn't reach the server.")
    }
}

@Composable
private fun Waiting(error: String?) = if (error != null) Problem(error) else Loading(Modifier.fillMaxWidth().padding(vertical = 48.dp))

@Composable
private fun Problem(text: String) = Text(text, color = Wren.bad, style = MaterialTheme.typography.bodyMedium)

@Composable
private fun Quiet(text: String) = Text(text, color = Wren.secondary)

@Composable
private fun Small(text: String, lines: Int = 1) = Text(text, color = Wren.secondary, style = MaterialTheme.typography.bodySmall, maxLines = lines, overflow = TextOverflow.Ellipsis)

@Composable
private fun Heading(text: String) = Text(text, Modifier.padding(top = 12.dp), fontWeight = FontWeight.SemiBold, color = Wren.text)

@Composable
private fun Line() = Box(Modifier.fillMaxWidth().height(1.dp).background(Wren.line))

@Composable
private fun Panel(title: String, content: @Composable ColumnScope.() -> Unit) = Column(
    Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp)).background(Wren.surface).padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp),
) {
    Text(title, style = MaterialTheme.typography.titleLarge.copy(fontSize = MaterialTheme.typography.titleMedium.fontSize))
    content()
}

/** The headline numbers: up to three side by side, four in two rows. */
@Composable
private fun Figures(items: List<Pair<String, String>>) = Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
    items.chunked(if (items.size == 4) 2 else 3).forEach { row ->
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            row.forEach { (value, label) ->
                Column(Modifier.weight(1f).clip(RoundedCornerShape(14.dp)).background(Wren.surface).padding(12.dp)) {
                    Text(value, style = MaterialTheme.typography.titleLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Small(label)
                }
            }
        }
    }
}

@Composable
private fun Initial(name: String, size: Int) = Box(Modifier.size(size.dp).clip(CircleShape).background(Wren.surfaceHigh), contentAlignment = Alignment.Center) {
    Text(name.take(1).uppercase(), fontWeight = FontWeight.SemiBold)
}

@Composable
private fun Bar(fraction: Float, color: Color = Wren.ember) = Box(Modifier.fillMaxWidth().height(4.dp).clip(CircleShape).background(Wren.line)) {
    Box(Modifier.fillMaxWidth(fraction.coerceIn(0f, 1f)).height(4.dp).clip(CircleShape).background(color))
}

@Composable
private fun Gauge(label: String, fraction: Float, text: String) = Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(label, Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis); Text(text, color = Wren.secondary)
    }
    Bar(fraction, if (fraction > 0.9f) Wren.bad else Wren.ember)
}

@Composable
private fun Shares(rows: List<StatCount>?) {
    if (rows.isNullOrEmpty()) { Quiet("Nothing yet."); return }
    val top = rows.maxOf { it.count }.coerceAtLeast(1)
    rows.forEach { Gauge2(it.name, it.count, it.count.toFloat() / top) }
}

@Composable
private fun Gauge2(label: String, count: Int, fraction: Float) = Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(label, Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis); Text(number(count), color = Wren.secondary)
    }
    Bar(fraction)
}

/** A bar for each day, with the busiest day's figure and the first and last dates. */
@Composable
private fun Bars(values: List<Float>, from: String?, to: String?, label: (Float) -> String) {
    val top = values.maxOrNull() ?: 0f
    if (top <= 0f) { Quiet("No plays in this period yet."); return }
    Small("Busiest day: ${label(top)}")
    Canvas(Modifier.fillMaxWidth().height(120.dp).semantics { contentDescription = "Chart from $from to $to. Busiest day: ${label(top)}" }) {
        val step = size.width / values.size
        val gap = if (step > 4.dp.toPx()) 2.dp.toPx() else 0f
        values.forEachIndexed { i, v ->
            val h = size.height * v / top
            if (v > 0) drawRoundRect(Wren.ember, Offset(i * step, size.height - h), Size((step - gap).coerceAtLeast(1f), h), CornerRadius(gap))
        }
    }
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) { Small(shortDay(from)); Small(shortDay(to)) }
}

@Composable
private fun SearchBox(value: String, hint: String, change: (String) -> Unit) =
    OutlinedTextField(value, change, Modifier.fillMaxWidth(), placeholder = { Text(hint) }, singleLine = true, shape = RoundedCornerShape(12.dp))

/** Views of one page, quieter than the chips that pick the page. */
@Composable
private fun <T> Segments(options: List<Pair<T, String>>, selected: T, pick: (T) -> Unit) = Row(
    Modifier.fillMaxWidth().clip(CircleShape).background(Color.White.copy(alpha = 0.07f)).padding(3.dp),
) {
    options.forEach { (v, label) ->
        val on = v == selected
        Box(Modifier.weight(1f).height(32.dp).clip(CircleShape).background(if (on) Color.White.copy(alpha = 0.18f) else Color.Transparent).clickable { pick(v) },
            contentAlignment = Alignment.Center) {
            Text(label, color = if (on) Wren.text else Wren.secondary, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium, maxLines = 1)
        }
    }
}

/** A filter showing its choice, which opens the others. */
@Composable
private fun <T> Pick(value: T, options: List<Pair<T, String>>, pick: (T) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        Chip(options.firstOrNull { it.first == value }?.second ?: "", value != options.first().first) { open = true }
        Options(open, value, options, { open = false }, pick)
    }
}

@Composable
private fun <T> Choice(title: String, value: T, options: List<Pair<T, String>>, pick: (T) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        Column(Modifier.fillMaxWidth().clickable { open = true }.padding(vertical = 8.dp)) {
            Text(title)
            Text(options.firstOrNull { it.first == value }?.second ?: "", color = Wren.secondary, style = MaterialTheme.typography.bodyMedium)
        }
        Options(open, value, options, { open = false }, pick)
    }
}

@Composable
private fun <T> Options(open: Boolean, value: T, options: List<Pair<T, String>>, close: () -> Unit, pick: (T) -> Unit) = DropdownMenu(open, close) {
    options.forEach { (v, label) -> DropdownMenuItem({ Text(label) }, { close(); pick(v) }, trailingIcon = { if (v == value) Icon(Icons.Rounded.Check, null) }) }
}

@Composable
private fun Toggle(title: String, on: Boolean, change: (Boolean) -> Unit) = Row(
    Modifier.fillMaxWidth().clickable { change(!on) }.padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
) {
    Text(title, Modifier.weight(1f)); Switch(on, change)
}

private fun number(n: Int) = String.format(Locale.getDefault(), "%,d", n)
private fun hours(h: Double) = if (h < 0.05) "0" else if (h >= 100) number(h.toInt()) else String.format(Locale.getDefault(), "%.1f", h)
private fun percent(f: Double) = "${(f * 100).toInt()}%"
private fun mbps(kbps: Int) = if (kbps <= 0) "0 Mbps" else String.format(Locale.getDefault(), "%.1f Mbps", kbps / 1000.0)
private fun size(bytes: Long): String {
    val units = listOf("B", "KB", "MB", "GB", "TB")
    var v = bytes.toDouble()
    var i = 0
    while (v >= 1000 && i < units.lastIndex) { v /= 1000; i++ }
    return String.format(Locale.getDefault(), if (i > 2 && v < 100) "%.1f %s" else "%.0f %s", v, units[i])
}
private fun ago(at: Long): String {
    val s = System.currentTimeMillis() / 1000 - at
    return when {
        s < 60 -> "just now"
        s < 3600 -> "${s / 60} min ago"
        s < 86_400 -> "${s / 3600} h ago"
        s < 2 * 86_400 -> "yesterday"
        s < 60 * 86_400 -> "${s / 86_400} days ago"
        else -> java.text.DateFormat.getDateInstance(java.text.DateFormat.MEDIUM).format(java.util.Date(at * 1000))
    }
}
private fun shortDay(d: String?): String = runCatching { java.time.LocalDate.parse(d).format(java.time.format.DateTimeFormatter.ofPattern("MMM d")) }.getOrDefault("")
private fun methodName(m: String) = when (m) {
    "direct" -> "Original"
    "remux" -> "Repackaged"
    "transcode" -> "Converted"
    "audio transcode" -> "Sound converted"
    else -> m.replaceFirstChar { it.uppercase() }
}
private fun methodColor(m: String): Color = when (m) { "direct" -> Wren.good; "remux" -> Wren.star; else -> Wren.warn }
