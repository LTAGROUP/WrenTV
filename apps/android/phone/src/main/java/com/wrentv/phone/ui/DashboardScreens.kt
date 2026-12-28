package com.wrentv.phone.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Movie
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.PlayCircle
import androidx.compose.material.icons.outlined.Tv
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material.icons.rounded.CheckCircle
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.MoreHoriz
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PersonAdd
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Stop
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableDoubleStateOf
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
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.*
import com.wrentv.tv.ui.Capsule
import com.wrentv.tv.ui.LinkWords
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.util.Locale
import kotlin.math.roundToInt

// The server's dashboard for its admins: what's playing now and the machine's
// load, what's been played, everyone who can use the server, and the
// libraries. Looking after the server itself is left to its own web console.

@Composable
fun DashboardScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    var tab by rememberSaveable { mutableStateOf(state.store.string("statsTab", "now")) }
    // Whose plays History shows, set when a person's "Full history" is followed.
    var user by rememberSaveable { mutableStateOf("") }
    LaunchedEffect(Unit) { (nav.kept.remove("stats:user") as? String)?.let { user = it; tab = "plays" } }
    LaunchedEffect(tab) { state.store.setString("statsTab", tab) }
    Page("Dashboard") {
        PullDown({ state.refreshTick++ }) {
            // Each page keeps its own place while it's open.
            Column(Modifier.fillMaxSize()) {
                ChipRow(Modifier.padding(top = 4.dp, bottom = 10.dp)) {
                    val history = tab == "plays" || tab == "failed" || tab == "time"
                    Chip("Now", tab == "now") { tab = "now" }
                    Chip("History", history) { if (!history) tab = "time" }
                    Chip("People", tab == "people") { tab = "people" }
                    Chip("Libraries", tab == "libraries") { tab = "libraries" }
                }
                androidx.compose.runtime.key(tab) {
                    Column(Modifier.fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(horizontal = metrics().gutter).padding(top = 6.dp, bottom = 32.dp), verticalArrangement = Arrangement.spacedBy(20.dp)) {
                        when (tab) {
                            "time", "plays", "failed" -> HistoryPart(tab, { tab = it }, user) { user = it }
                            "people" -> PeoplePart()
                            "libraries" -> LibrariesPart()
                            else -> NowPart()
                        }
                    }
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
    val notices = LocalNotices.current
    var act by remember { mutableStateOf<ActivityResponse?>(null) }
    var sys by remember { mutableStateOf<SystemResponse?>(null) }
    var sysFailed by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var range by rememberSaveable { mutableStateOf("1h") }
    var stopping by remember { mutableStateOf<NowPlaying?>(null) }
    // The server's clock less this one, so positions move on from its reports.
    var skew by remember { mutableDoubleStateOf(0.0) }
    LaunchedEffect(state.refreshTick) {
        while (true) {
            attempt({ error = it }) { act = state.api?.activity()?.also { skew = it.serverTime - System.currentTimeMillis() / 1000.0 }; error = null }
            delay(3000)
        }
    }
    LaunchedEffect(range, state.refreshTick) {
        while (true) {
            attempt({ sysFailed = sys == null }) { sys = state.api?.system(range); sysFailed = false }
            delay(if (range == "1h") 12_000 else 60_000)
        }
    }
    val a = act
    if (a == null) return Waiting(error)
    // The last answer stays up while the server can't be reached.
    error?.let { Problem(it) }
    if (a.sessions.isEmpty()) Panel("Now playing") { Quiet("Nobody is watching right now.") }
    else Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Heading("Now playing") { Quiet("${a.sessions.size} watching · ${rate(a.totals.kbps)}", 13) }
        Panels { a.sessions.forEach { s -> cell { NowCard(s, skew) { stopping = s } } } }
    }
    if (a.sessions.size > 1) {
        val t = a.totals
        val split = listOfNotNull(t.direct.takeIf { it > 0 }?.let { "$it original" }, t.remux.takeIf { it > 0 }?.let { "$it repackaged" }, t.transcode.takeIf { it > 0 }?.let { "$it converting" }).joinToString(" · ")
        Figures(listOf(Figure(number(t.streams), "Streams", split), Figure(rate(t.kbps), "Bandwidth", "${rate(t.lanKbps)} local · ${rate(t.wanKbps)} remote"),
            Figure(number(t.transcode), "Converting", if (t.transcode > 0) "Using the server’s CPU or GPU" else "None running")))
    }
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Words("Server", 19.sp, heading = true)
        Words(sys?.uptime?.let { "Up ${uptime(it)}" }.orEmpty(), 13.sp, Modifier.weight(1f), color = Wren.secondary, lines = 1)
        Segments(listOf("1h" to "1h", "6h" to "6h", "24h" to "24h"), range, Modifier.width(150.dp)) { range = it }
    }
    val s = sys
    if (s == null) { if (sysFailed) Quiet("System figures are unavailable.") else Loading(Modifier.fillMaxWidth().height(120.dp)) } else ServerPart(s)
    stopping?.let { x ->
        var message by remember(x.sessionId) { mutableStateOf("") }
        Sheet({ stopping = null }, "Stop ${x.userName.ifEmpty { "this stream" }}?", whole = true) {
            Words("${x.title}${x.subtitle?.let { " ($it)" } ?: ""} stops, and they see your message.", 15.sp, Modifier.padding(horizontal = 10.dp).padding(bottom = 14.dp), color = Wren.secondary)
            Box(Modifier.imePadding().fillMaxWidth().height(50.dp).background(Wren.background, RoundedCornerShape(12.dp)).padding(horizontal = 14.dp), contentAlignment = Alignment.CenterStart) {
                PlainField(message, { message = it }, "Message to them (optional)", Modifier.fillMaxWidth(), ImeAction.Done) {}
            }
            Capsule("Stop stream", {
                stopping = null
                scope.launch { attempt({ notices.show("Couldn’t stop it: $it") }) { state.api?.killSession(x.sessionId, message.trim()); act = state.api?.activity() } }
            }, Modifier.fillMaxWidth().padding(top = 16.dp), danger = true, wide = true)
        }
    }
}

@Composable
private fun NowCard(n: NowPlaying, skew: Double, stop: () -> Unit) {
    val api = LocalAppState.current.api
    val nav = LocalNavigator.current
    var open by remember { mutableStateOf(false) }
    var now by remember { mutableDoubleStateOf(System.currentTimeMillis() / 1000.0 + skew) }
    LaunchedEffect(skew) { while (true) { now = System.currentTimeMillis() / 1000.0 + skew; delay(1000) } }
    val page: (() -> Unit)? = if (n.isLive || n.itemId.isEmpty()) null else { { nav.push(Route.Detail(n.itemId)) } }
    Column(Modifier.fillMaxWidth().card()) {
        if (n.backdropPath != null) RemoteImage(api?.imageUrl(n.backdropPath, "w780"), Modifier.fillMaxWidth().aspectRatio(21f / 9f))
        Column(Modifier.padding(horizontal = 16.dp, vertical = 14.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                if (n.isLive) ChannelLogo(n.channelLogo, n.title, Modifier.size(60.dp)) else if (n.backdropPath == null) RemoteImage(api?.imageUrl(n.posterPath, "w185"), Modifier.size(60.dp, 90.dp).clip(RoundedCornerShape(6.dp)))
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    Words(n.title, 17.sp, if (page != null) Modifier.clickable(onClick = page) else Modifier, heading = true, lines = 2)
                    (n.subtitle?.takeIf { it.isNotEmpty() } ?: n.year?.toString())?.let { Quiet(it, 13) }
                    Row(Modifier.padding(top = 4.dp)) {
                        Words(n.userName, 13.sp, weight = FontWeight.Bold, lines = 1)
                        Words(" · ${n.client.ifEmpty { "Unknown player" }}", 13.sp, color = Wren.secondary, lines = 1)
                    }
                    n.ip?.takeIf { it.isNotEmpty() }?.let { Quiet("$it · ${if (n.local == true) "Local" else "Remote"}", 13) }
                    Row(Modifier.padding(top = 4.dp).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                        Tag(methodName(if (n.audioOnly) "audio transcode" else n.method), methodColor(n.method))
                        n.stream?.takeIf { !n.isLive }?.let { resolution(it.width, it.height) }?.takeIf { it.isNotEmpty() }?.let { Tag(it) }
                        if (n.method == "transcode" && n.videoCopy != true) n.hw?.takeIf { it.isNotEmpty() }?.let { Tag(hardware(it)) }
                        n.library?.takeIf { it.isNotEmpty() }?.let { Tag(it) }
                    }
                }
            }
            val at = n.positionAt(now)
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Meter(if (n.isLive) 1f else if (n.duration > 0) (at / n.duration).toFloat() else 0f, Wren.ember, 4.dp)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Symbol(if (n.isPaused) Icons.Rounded.Pause else Icons.Rounded.PlayArrow, 16.dp, if (n.isPaused) Wren.secondary else Wren.cream)
                    Words(if (n.isLive) "Watching for ${formatClock(at)}" else "${if (n.isPaused) "Paused  " else ""}${formatClock(at)} / ${formatClock(n.duration)}", 13.sp, lines = 1)
                    if (!n.isLive && n.duration > 0 && !n.isPaused) Quiet("ends ${clock((System.currentTimeMillis() / 1000.0 + n.duration - at).toLong())}", 13)
                }
            }
            if (open) Column(verticalArrangement = Arrangement.spacedBy(6.dp)) { details(n).forEach { (k, v) -> Fact(k, v) } }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Capsule("Stop", stop, icon = Icons.Rounded.Stop, height = 40.dp)
                Capsule(if (open) "Hide details" else "Details", { open = !open }, icon = Icons.Outlined.Info, height = 40.dp)
            }
        }
    }
}

/** Everything about how a stream is sent, for whoever wants to know why. */
private fun details(n: NowPlaying): List<Pair<String, String>> = buildList {
    val reasons = n.reasons.orEmpty().joinToString("; ")
    add("Stream" to methodName(if (n.audioOnly) "audio transcode" else n.method) + if (reasons.isNotEmpty()) "\n$reasons" else "")
    val s = n.source ?: TrackInfo()
    val o = n.stream ?: TrackInfo()
    if (!n.isLive) {
        s.container?.let { add("Container" to if (o.container != null && o.container != it) "${it.uppercase()} → ${o.container?.uppercase()}" else it.uppercase()) }
        s.videoCodec?.let { codec ->
            val src = listOfNotNull(codecName(codec), resolution(s.width, s.height), s.hdr?.takeIf { it.isNotEmpty() } ?: "SDR", s.frameRate?.let { "${(it * 100).roundToInt() / 100.0} fps".replace(".0 ", " ") }).filter { it.isNotEmpty() }.joinToString(" · ")
            add("Video" to if (o.video == "transcode") "$src\n→ " + listOfNotNull(o.videoCodec?.let(::codecName), resolution(o.width, o.height), o.kbps?.let(::rate), if (n.tonemap == true) "tone-mapped to SDR" else null).filter { it.isNotEmpty() }.joinToString(" · ")
                else "$src · ${if (o.video == "copy") (if (n.stripDolbyVision == true) "Copied, Dolby Vision removed" else "Copied") else "Direct"}")
        }
        s.audioCodec?.let { codec ->
            val src = listOfNotNull(codecName(codec), channels(s.audioChannels, s.audioLayout), s.audioLanguage?.let { languageName(it) ?: it }).filter { it.isNotEmpty() }.joinToString(" · ")
            add("Audio" to if (o.audio == "transcode") "$src\n→ " + listOfNotNull(o.audioCodec?.let(::codecName), channels(o.audioChannels, o.audioLayout)).filter { it.isNotEmpty() }.joinToString(" · ") else "$src · ${if (o.audio == "copy") "Copied" else "Direct"}")
        }
        if (n.quality.isNotEmpty()) add("Version" to n.quality)
    }
    val rate = o.kbps ?: n.delivery?.kbps
    add("Bitrate" to rate(rate ?: 0) + (s.kbps?.takeIf { it != rate }?.let { " · file ${rate(it)}" } ?: ""))
    n.delivery?.let { d ->
        d.bytes?.takeIf { it > 0 }?.let { b -> add("Sent" to size(b) + (d.kbps?.let { " · ${rate(it)} now" } ?: "")) }
        if (n.method == "transcode") add("Converter" to listOfNotNull(
            d.speed?.takeIf { it > 0 }?.let { String.format(Locale.getDefault(), "%.1f× speed", it) + if (it < 1) ", slower than it plays" else "" },
            if (d.encodeDone == true) "Finished" else d.bufferSeconds?.takeIf { it > 0 }?.let { "${it.roundToInt()} s ahead" },
            if (n.videoCopy == true) "Audio only" else n.hw?.takeIf { it.isNotEmpty() }?.let { hardware(it) + if (n.hwDecode == true) " decode + encode" else " encode" },
        ).joinToString(" · ").ifEmpty { "Starting" })
    }
}

@Composable
private fun ServerPart(s: SystemResponse) {
    val info = s.info
    val samples = s.samples.orEmpty()
    val proc = info?.procLabel ?: "Wren TV"
    val host = if (info?.host == false) "Machine" else "Host"
    val last = samples.lastOrNull()
    if (last != null) Figures(buildList {
        add(Figure("${last.cpu.roundToInt()}%", "Processor", line = samples.map { it.cpu }, top = 100.0, color = Wren.emberText))
        add(Figure("${size(last.mem)} of ${size(info?.memTotal ?: 0)}", "Memory", line = samples.map { it.mem.toDouble() }, top = info?.memTotal?.toDouble() ?: 0.0, color = Color(0xFF6BA8F0)))
        val down = last.netDown
        val up = last.netUp
        if (down != null && up != null) {
            add(Figure(rate((down * 8 / 1000).toInt()), "Download", line = samples.map { it.netDown ?: 0.0 }, color = Wren.good))
            add(Figure(rate((up * 8 / 1000).toInt()), "Upload", line = samples.map { it.netUp ?: 0.0 }, color = Color(0xFFE3A83B)))
        }
    })
    Panels {
        cell { Panel("Storage") {
            if (s.disks.isNullOrEmpty()) Quiet("No disks found.")
            s.disks?.forEach { d ->
                val used = if (d.total > 0) (d.total - d.free).toFloat() / d.total else 0f
                Column(verticalArrangement = Arrangement.spacedBy(5.dp)) {
                    Between(d.label.ifEmpty { d.path }, "${size(d.free)} free of ${size(d.total)}")
                    Meter(used, if (used > 0.9f) Wren.bad else Wren.ember)
                    Quiet("${d.path} · ${(used * 100).roundToInt()}% used", 12)
                }
            }
        } }
        val times = samples.map { it.t }
        cell { Panel("Processor over time") {
            LineChart(times, listOfNotNull(Line(host, ColorA, samples.map { it.cpu }), if (info?.procCpuAvailable != false) Line(proc, ColorB, samples.map { it.procCpu }) else null), 100.0) { if (it < 10 && it > 0) String.format(Locale.getDefault(), "%.1f%%", it) else "${it.roundToInt()}%" }
        } }
        cell { Panel("Memory over time") {
            LineChart(times, listOf(Line(host, ColorA, samples.map { it.mem.toDouble() }), Line(proc, ColorB, samples.map { it.procMem.toDouble() })), info?.memTotal?.toDouble() ?: 0.0) { if (it <= 0) "0" else size(it.toLong()) }
        } }
        cell { Panel("About this server") {
            val hw = s.hardware
            Fact("Wren TV", s.version ?: "—")
            Fact("System", listOfNotNull(info?.os?.let { when (it) { "darwin" -> "macOS"; "linux" -> "Linux"; "windows" -> "Windows"; else -> it } }, info?.arch).filter { it.isNotEmpty() }.joinToString(" · ").ifEmpty { "—" })
            Fact("Processor", info?.let { "${it.cpus} core${if (it.cpus == 1) "" else "s"}" + (it.cpuLimit?.let { l -> " · ${proc.lowercase()} limited to $l" } ?: "") } ?: "—")
            Fact("Memory", info?.let { size(it.memTotal) + (it.memLimit?.takeIf { l -> l in 1 until it.memTotal }?.let { l -> " · ${proc.lowercase()} limited to ${size(l)}" } ?: "") } ?: "—")
            Fact("Converts with", hw?.kind?.let { listOfNotNull(hardware(it), hw.h264Encoder, if (hw.hwDecode == true) "hardware decode" else null).filter { x -> x.isNotEmpty() }.joinToString(" · ") } ?: "—")
            Fact("Tone mapping", hw?.tonemap?.takeIf { it.isNotEmpty() && it != "none" }?.let { it + if (hw.dovi == true) " · Dolby Vision aware" else "" } ?: "Not available")
            Fact("Up for", s.uptime?.let(::uptime) ?: "—")
        } }
    }
}

// History

@Composable
private fun HistoryPart(page: String, open: (String) -> Unit, user: String, setUser: (String) -> Unit) {
    val state = LocalAppState.current
    var days by rememberSaveable { mutableIntStateOf(30) }
    Scroller {
        Chip("Totals", page == "time") { open("time") }
        Chip("Every play", page == "plays") { open("plays") }
        Chip("Failed", page == "failed") { open("failed") }
        if (page == "time") ChipMenu(Icons.Outlined.CalendarMonth, listOf(7 to "7 days", 30 to "30 days", 90 to "90 days", 365 to "1 year"), days) { days = it }
    }
    when (page) {
        "failed" -> Failed()
        "plays" -> Plays(user, setUser)
        else -> Totals(days) { open("plays") }
    }
}

/** A row of chips that runs off the edge of a page that already has its margins. */
@Composable
private fun Scroller(content: @Composable RowScope.() -> Unit) = Row(Modifier.wide(metrics().gutter).horizontalScroll(rememberScrollState()).padding(horizontal = metrics().gutter), horizontalArrangement = Arrangement.spacedBy(8.dp), content = content)

@Composable
private fun Plays(user: String, setUser: (String) -> Unit) {
    val state = LocalAppState.current
    var search by rememberSaveable { mutableStateOf("") }
    var days by rememberSaveable { mutableIntStateOf(0) }
    var kind by rememberSaveable { mutableStateOf("") }
    var method by rememberSaveable { mutableStateOf("") }
    var limit by remember { mutableIntStateOf(50) }
    var people by remember { mutableStateOf(listOf("" to "All viewers")) }
    var page by remember { mutableStateOf<HistoryPage?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) { attempt { people = listOf("" to "All viewers") + (state.api?.viewers() ?: emptyList()).map { it.userId to it.name } } }
    LaunchedEffect(search, days, kind, method, user, limit, state.refreshTick) {
        // Waits out typing in the search box.
        delay(250)
        attempt({ error = it }) { page = state.api?.history(days, user, kind, method, search.trim(), limit); error = null }
    }
    FindField("Search titles, players or addresses", search, { search = it; limit = 50 })
    Scroller {
        ChipMenu(Icons.Outlined.CalendarMonth, listOf(0 to "All time", 1 to "Last 24 hours", 7 to "Last 7 days", 30 to "Last 30 days", 90 to "Last 90 days", 365 to "Last year"), days) { days = it }
        ChipMenu(Icons.Outlined.Person, people, user, pick = setUser)
        ChipMenu(Icons.Outlined.Movie, listOf("" to "Everything", "movie" to "Movies", "episode" to "TV episodes"), kind) { kind = it }
        ChipMenu(Icons.Outlined.PlayCircle, listOf("" to "Any playback", "direct" to "Original", "remux" to "Repackaged", "transcode" to "Converted"), method) { method = it }
    }
    val p = page ?: return Waiting(error)
    error?.let { Problem(it) }
    Panel("Every play", { Quiet("${number(p.total)} ${if (p.total == 1) "play" else "plays"}", 13) }) {
        if (p.rows.isEmpty()) Quiet("No plays match.") else PlayRows(p.rows, true)
        if (p.total > p.rows.size && limit < 500) LinkWords("Show more", { limit += 50 })
    }
}

@Composable
private fun PlayRows(rows: List<HistoryRow>, names: Boolean) {
    val api = LocalAppState.current.api
    val nav = LocalNavigator.current
    rows.forEachIndexed { i, h ->
        if (i > 0) Rule()
        Row(Modifier.fillMaxWidth().then(if (!h.itemId.isNullOrEmpty()) Modifier.clickable { nav.push(Route.Detail(h.itemId!!)) } else Modifier), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            RemoteImage(api?.imageUrl(h.posterPath, "w92"), Modifier.size(38.dp, 57.dp).clip(RoundedCornerShape(5.dp)))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    Words(if (h.kind == "episode" && h.showTitle != null) "${h.showTitle}: ${h.title}" else h.title, 15.sp, Modifier.weight(1f, false), weight = FontWeight.SemiBold, lines = 1)
                    if (h.completed) Symbol(Icons.Rounded.CheckCircle, 15.dp, Direct)
                }
                Words(listOf(if (names) h.userName else "", h.client).filter { it.isNotEmpty() }.joinToString(" · "), 13.sp, lines = 1)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Box(Modifier.size(7.dp).background(methodColor(h.method), CircleShape))
                    val res = h.height?.takeIf { it > 0 }?.let { r -> resolution(0, r) + (h.streamHeight?.takeIf { it > 0 && it != r }?.let { " → ${resolution(0, it)}" } ?: "") }
                    Quiet(listOfNotNull(methodName(if (h.method == "transcode" && h.videoCopy == true) "audio transcode" else h.method), res, if (h.playedSeconds >= 60) formatDuration(h.playedSeconds) else "<1 min", ago(h.startedAt)).joinToString(" · "), 13)
                }
            }
        }
    }
}

/** Plays that didn't work, and why. */
@Composable
private fun Failed() {
    val state = LocalAppState.current
    var search by rememberSaveable { mutableStateOf("") }
    var limit by remember { mutableIntStateOf(50) }
    var page by remember { mutableStateOf<AttemptPage?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(search, limit, state.refreshTick) {
        delay(250)
        attempt({ error = it }) { page = state.api?.attempts(90, "failed", search.trim(), limit); error = null }
    }
    FindField("Search titles", search, { search = it; limit = 50 })
    val p = page ?: return Waiting(error)
    error?.let { Problem(it) }
    Panel("Failed plays") {
        if (p.rows.isEmpty()) Quiet(if (search.isBlank()) "Nothing has failed in the last 90 days." else "No failed plays match.")
        p.rows.forEachIndexed { i, a ->
            if (i > 0) Rule()
            Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Between(a.title, ago(a.startedAt))
                Quiet(listOf(a.userName, a.client).filter { it.isNotEmpty() }.joinToString(" · "), 13)
                Words(a.error?.ifEmpty { null }?.replaceFirstChar { it.uppercase() } ?: "The player didn’t say why.", 14.sp, color = Wren.warn)
            }
        }
        if (p.total > p.rows.size && limit < 500) LinkWords("Show more", { limit += 50 })
    }
}

@Composable
private fun Totals(days: Int, history: () -> Unit) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    var d by remember(days) { mutableStateOf(nav.kept["stats:$days"] as? StatsResponse) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(days, state.refreshTick) { attempt({ error = it }) { state.api?.stats(days)?.let { d = it; nav.kept["stats:$days"] = it }; error = null } }
    val r = d ?: return Waiting(error)
    error?.let { Problem(it) }
    val s = r.stats
    val converted = s.byMethod.orEmpty().filter { it.name == "transcode" || it.name == "audio transcode" }.sumOf { it.count }
    Figures(listOf(
        Figure(number(s.plays), "Plays"),
        Figure(hours(s.hours), "Hours watched", if (s.hours > 0) "${hours(s.movieHours ?: 0.0)} h movies · ${hours(s.episodeHours ?: 0.0)} h TV" else ""),
        Figure(number(s.users), "Active viewers"), Figure(number(s.titles), "Titles"),
        Figure(number(s.peakStreams ?: 0), "Most at once", s.peakAt?.takeIf { it > 0 }?.let { java.text.SimpleDateFormat("MMM d, ", Locale.getDefault()).format(java.util.Date(it * 1000)) + clock(it) }.orEmpty()),
        Figure(if (s.plays > 0) "${(converted * 100.0 / s.plays).roundToInt()}%" else "—", "Converted", if (s.plays > 0) "${number(converted)} of ${number(s.plays)} plays" else ""),
    ))
    Panels {
        cell { Panel("Most watched shows") { TopTitles(s.topShows) } }
        cell { Panel("Most watched movies") { TopTitles(s.topMovies) } }
        cell { Panel("Apps") { Shares(s.byClient?.map { it.copy(name = it.name.removePrefix("Wren TV for ")) }) } }
        cell { Panel("Most popular shows") { TopTitles(s.popularShows, people = true) } }
        cell { Panel("Most popular movies") { TopTitles(s.popularMovies, people = true) } }
        cell { Panel("Top viewers") { TopViewers(s.topUsers) } }
        cell { Panel("Libraries") { Shares(s.byLibrary?.filter { it.plays > 0 }?.map { StatCount(it.name, it.plays) }) } }
    }
    r.recentlyAdded?.takeIf { it.isNotEmpty() }?.let { Added(it) }
    Panel("Recent plays", { LinkWords("Full history", history) }) { if (r.recent.isNullOrEmpty()) Quiet("Plays show up here as people watch.") else PlayRows(r.recent!!.take(15), true) }

    val every = if (days <= 7) 1 else if (days <= 30) 7 else if (days <= 90) 21 else 90
    val daily = s.daily
    val none = s.plays == 0
    val kinds = listOf(Series("Movies", ColorA), Series("TV", ColorB))
    val ways = listOf(Series("Original", Direct), Series("Repackaged", Remux), Series("Converted", Transcode))
    fun DayStat.point(vararg v: Int?, note: String? = null) = Point(shortDay(date), longDay(date), v.map { it ?: 0 }, note)
    Panels {
        cell { Panel("Plays per day by type") { Bars(daily.map { it.point(it.movies, it.episodes, note = "${hours(it.hours)} h watched") }, kinds, every, none) } }
        cell { Panel("Plays per day by stream type") { Bars(daily.map { it.point(it.direct, it.remux, it.transcode) }, ways, every, none) } }
        cell { Panel("Most streams at once, per day") { Bars(daily.map { it.point(it.peak) }, listOf(Series("At once", ColorA)), every, none, 150.dp) } }
        val monthly = s.monthly.orEmpty()
        cell { Panel("Plays per month") { Bars(monthly.map { Point(month(it.month, "MMM"), month(it.month, "MMMM yyyy"), listOf(it.movies, it.episodes), "${hours(it.hours)} h watched") }, kinds, 3, monthly.none { it.plays > 0 }, 150.dp) } }
        cell { Panel("By time of day") { Bars(s.byHour.mapIndexed { h, v -> Point(hour(h), "${hour(h)} to ${hour((h + 1) % 24)}", listOf(v)) }, listOf(Series("Plays", ColorA)), 6, none, 140.dp) } }
        cell { Panel("By day of week") { Bars(s.byWeekday.mapIndexed { i, v -> java.time.DayOfWeek.of(if (i == 0) 7 else i).let { d -> Point(d.getDisplayName(java.time.format.TextStyle.SHORT, Locale.getDefault()), d.getDisplayName(java.time.format.TextStyle.FULL, Locale.getDefault()), listOf(v)) } }, listOf(Series("Plays", ColorA)), 1, none, 140.dp) } }
        cell { Panel("Source resolution") { Shares(s.sourceResolutions) } }
        cell { Panel("Stream resolution") { Shares(s.streamResolutions) } }
        cell { Panel("Players by stream type") { Splits(s.clientMethods, ways) } }
        cell { Panel("Viewers by stream type") { Splits(s.userMethods, ways) } }
    }
}

@Composable
private fun TopTitles(rows: List<TopTitle>?, people: Boolean = false, own: Boolean = false) {
    val api = LocalAppState.current.api
    val nav = LocalNavigator.current
    if (rows.isNullOrEmpty()) return Quiet("Nothing in this period yet.")
    rows.take(10).forEachIndexed { i, t ->
        Row(Modifier.fillMaxWidth().then(if (t.itemId.isNotEmpty()) Modifier.clickable { nav.push(Route.Detail(t.itemId)) } else Modifier), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Words("${i + 1}", 15.sp, Modifier.width(20.dp), heading = true, color = Wren.tertiary, align = TextAlign.Center)
            RemoteImage(api?.imageUrl(t.posterPath, "w185"), Modifier.size(38.dp, 57.dp).clip(RoundedCornerShape(5.dp)))
            Column(Modifier.weight(1f)) {
                Words(t.title, 15.sp, weight = FontWeight.SemiBold, lines = 1)
                val plays = plural(t.plays, "play")
                val who = plural(t.users, "viewer")
                Quiet((if (own) listOf(plays) else if (people) listOf(who, plays) else listOf(plays, who)).joinToString(" · ") + " · ${hours(t.hours)} h", 13)
            }
        }
    }
}

@Composable
private fun TopViewers(rows: List<TopUser>?) {
    val nav = LocalNavigator.current
    if (rows.isNullOrEmpty()) return Quiet("Nothing in this period yet.")
    rows.take(10).forEachIndexed { i, u ->
        Row(Modifier.fillMaxWidth().clickable { nav.push(Route.DashboardPerson(u.userId)) }, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Words("${i + 1}", 15.sp, Modifier.width(20.dp), heading = true, color = Wren.tertiary, align = TextAlign.Center)
            Initial(u.name, u.userId, 36.dp)
            Column(Modifier.weight(1f)) {
                Words(u.name, 15.sp, weight = FontWeight.SemiBold, lines = 1)
                Quiet(u.lastPlayed, 13)
            }
            Column(horizontalAlignment = Alignment.End) {
                Words(plural(u.plays, "play"), 14.sp, lines = 1)
                Quiet("${hours(u.hours)} h", 13)
            }
        }
    }
}

/** What's new on the server. A season that arrives together is one card, not one for each episode. */
@Composable
private fun Added(items: List<RecentlyAdded>) {
    val api = LocalAppState.current.api
    val nav = LocalNavigator.current
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Words("Recently added", 19.sp, heading = true)
        Scroller {
            items.groupBy { if (it.kind == "episode") it.showId ?: it.itemId else it.itemId }.forEach { (id, list) ->
                val a = list.first()
                val episode = a.kind == "episode"
                Column(Modifier.width(112.dp).clickable { nav.push(Route.Detail(id)) }) {
                    RemoteImage(api?.imageUrl(a.posterPath, "w342"), Modifier.size(112.dp, 168.dp).clip(RoundedCornerShape(10.dp)))
                    Words(if (episode) a.showTitle ?: a.title else a.title, 13.5.sp, Modifier.padding(top = 7.dp), weight = FontWeight.SemiBold, lines = 1)
                    Quiet(if (!episode) a.year?.toString().orEmpty() else if (list.size > 1) "${list.size} new episodes" else "S${a.season ?: 0} · E${a.episode ?: 0}", 12)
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
    val notices = LocalNotices.current
    val admin = remember { PeopleAdmin(state) }
    var all by remember { mutableStateOf<PeopleAdmin.Everyone?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var tick by remember { mutableIntStateOf(0) }
    var inviting by remember { mutableStateOf(false) }
    var cancelling by remember { mutableStateOf<SentInvite?>(null) }
    var editing by remember { mutableStateOf<ServerPerson?>(null) }
    LaunchedEffect(tick, state.refreshTick) { attempt({ error = it }) { all = admin.load(); error = null } }
    val e = all ?: return Waiting(error)
    error?.let { Problem(it) }
    e.sharingError?.let { Problem(it) }
    if (e.invites.isNotEmpty()) RowCard(title = "Waiting for an answer") {
        e.invites.forEachIndexed { i, x ->
            if (i > 0) RowLine()
            Row(Modifier.padding(start = 16.dp, end = 6.dp, top = 10.dp, bottom = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Words(x.email, 16.sp, weight = FontWeight.Medium, lines = 1)
                    Quiet(libraryNames(x.library_ids, e), 13)
                }
                MenuButton(220.dp, menu = {
                    MenuRow("Send it again", { scope.launch { attempt({ notices.show(it) }) { admin.resend(x); notices.show("Invite sent to ${x.email}") } } }, Icons.Rounded.Refresh)
                    MenuRow("Cancel invite", { cancelling = x }, Icons.Rounded.Close, danger = true)
                }) { open -> RoundButton(Icons.Rounded.MoreHoriz, "Invite options", open, size = 40.dp, filled = false) }
            }
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Heading("People") { if (admin.isOwner) Capsule("Invite someone", { inviting = true }, icon = Icons.Rounded.PersonAdd, height = 38.dp) }
        RowCard(note = if (!admin.isOwner && state.server?.usesAccounts == true) "Only the server’s owner can invite people or remove them." else null) {
            if (e.people.isEmpty()) Words("Nobody has access yet.", 15.sp, Modifier.padding(16.dp), color = Wren.secondary)
            e.people.forEachIndexed { i, p ->
                if (i > 0) RowLine(68.dp)
                Row(Modifier.fillMaxWidth().clickable { if (p.user != null) nav.push(Route.DashboardPerson(p.id)) else editing = p }.padding(horizontal = 16.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    Initial(p.name, p.id, 40.dp)
                    Column(Modifier.weight(1f)) {
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                            Words(p.name, 16.sp, Modifier.weight(1f, false), weight = FontWeight.Medium, lines = 1)
                            personTag(p, e, admin, state.user?.id)?.let { Tag(it) }
                        }
                        Quiet(p.stats?.lastPlayed?.ifEmpty { null } ?: p.email.ifEmpty { "Nothing watched yet" }, 13)
                    }
                    p.stats?.let { v ->
                        Column(horizontalAlignment = Alignment.End) {
                            Words("${hours(v.hours)} h", 14.sp, lines = 1)
                            Quiet(v.lastSeen?.takeIf { it > 0 }?.let { ago(it) } ?: "never", 13)
                        }
                    }
                    Symbol(Icons.Rounded.ChevronRight, 21.dp, Wren.tertiary)
                }
            }
        }
    }
    if (inviting) InviteSheet(e, { inviting = false }) { email, ids ->
        val problem = admin.invite(email, ids)
        inviting = false
        notices.show(problem ?: "Invite sent to $email")
        tick++
    }
    editing?.let { p -> AccessSheet(p, e, admin, { editing = null }) { editing = null; tick++ } }
    cancelling?.let { x ->
        AskSheet("Cancel this invite?", "${x.email} won’t be able to accept it.", "Cancel invite", { cancelling = null }) { scope.launch { attempt({ notices.show(it) }) { admin.cancel(x) }; tick++ } }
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
    LaunchedEffect(tick, state.refreshTick) {
        attempt({ error = it }) { v = state.api?.viewer(id); error = null }
        attempt { devices = state.api?.devices(id) ?: emptyList() }
    }
    LaunchedEffect(tick) { attempt({ error = it }) { all = admin.load() } }
    val person = all?.people?.firstOrNull { it.id == id }
    Page("") {
        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = metrics().gutter).padding(top = 4.dp, bottom = 32.dp), verticalArrangement = Arrangement.spacedBy(20.dp)) {
            val d = v ?: return@Column Waiting(error)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Initial(d.name, id, 54.dp)
                Column(Modifier.weight(1f)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Words(d.name, 23.sp, Modifier.weight(1f, false), heading = true, lines = 1)
                        if (d.admin) Tag("Admin")
                    }
                    Words(listOfNotNull(person?.email?.ifEmpty { null }, d.joined.takeIf { it > 0 }?.let { "Joined ${date(it)}" }, d.lastSeen?.takeIf { it > 0 }?.let { "Last seen ${ago(it)}" }).joinToString(" · "), 14.sp, color = Wren.secondary, lines = 2)
                }
            }
            error?.let { Problem(it) }
            if (person != null) Capsule("Access and limits", { editing = true })
            Figures(d.totals.map { Figure(number(it.plays), it.label, "${hours(it.hours)} h") })
            Panels {
                cell { Panel("Most watched") { TopTitles(d.topTitles, own = true) } }
                cell { Panel("Stream types") {
                    Shares(listOf(StatCount("Original", d.methods.direct), StatCount("Repackaged", d.methods.remux), StatCount("Converted", d.methods.transcode)).filter { it.count > 0 })
                    if (d.players.isNotEmpty()) Words("Players", 16.sp, Modifier.padding(top = 8.dp), heading = true)
                    d.players.forEach { Used(it, false) }
                } }
                if (devices.isNotEmpty()) cell { Panel("Devices") {
                    devices.forEachIndexed { i, x ->
                        if (i > 0) Rule()
                        Column {
                            Between(x.name.ifEmpty { x.client }, ago(x.lastSeen))
                            Quiet(listOfNotNull(x.client, x.version).filter { it.isNotEmpty() }.joinToString(" "), 13)
                        }
                    }
                } }
                if (d.addresses.isNotEmpty()) cell { Panel("Addresses") { d.addresses.forEachIndexed { i, a -> if (i > 0) Rule(); Used(a, true) } } }
            }
            Panel("Recent plays", { LinkWords("Full history", { nav.kept["stats:user"] = id; if (nav.stack().any { (it as? Route.Page)?.tab == Tab.Dashboard } || nav.tab == Tab.Dashboard) nav.back() else nav.open(Tab.Dashboard) }) }) {
                if (d.recent.isEmpty()) Quiet("Nothing watched yet.") else PlayRows(d.recent, false)
            }
        }
    }
    val e = all
    if (editing && person != null && e != null) AccessSheet(person, e, admin, { editing = false }) { removed ->
        editing = false
        if (removed) nav.back() else tick++
    }
}

@Composable
private fun Used(u: ViewerDetail.UsedFrom, address: Boolean) = Column {
    Between(u.name + if (address) (if (isLocal(u.name)) " · Local" else " · Remote") else "", ago(u.lastSeen))
    Quiet(listOfNotNull(u.detail?.takeIf { address && it.isNotEmpty() }, plural(u.plays, "play"), "${hours(u.hours)} h").joinToString(" · "), 13)
}

@Composable
private fun InviteSheet(e: PeopleAdmin.Everyone, close: () -> Unit, send: suspend (String, List<String>?) -> Unit) = Sheet(close, "Invite someone", whole = true) {
    val scope = LocalAppState.current.scope
    var email by remember { mutableStateOf("") }
    var ids by remember { mutableStateOf<List<String>?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val address = email.trim().lowercase(Locale.ROOT)
    Column(Modifier.imePadding(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(Modifier.fillMaxWidth().height(50.dp).background(Wren.background, RoundedCornerShape(12.dp)).padding(horizontal = 14.dp), contentAlignment = Alignment.CenterStart) {
            PlainField(email, { email = it }, "Email address", Modifier.fillMaxWidth(), ImeAction.Done, KeyboardType.Email) {}
        }
        Quiet("They get an email, and accept by signing in to Wren TV with this address.", 13, 3)
        RowCard(title = "Libraries they can see") { LibraryChoice(e, ids, true) { ids = it } }
        error?.let { Problem(it) }
        Capsule(if (busy) "Sending…" else "Send invite", { busy = true; scope.launch { attempt({ error = it }) { send(address, ids) }; busy = false } }, Modifier.fillMaxWidth().padding(top = 4.dp),
            primary = true, enabled = !busy && Regex("[^\\s@]+@[^\\s@]+\\.[^\\s@]+").matches(address) && ids?.isEmpty() != true, wide = true)
    }
}

/** All libraries (null, including ones added later), or the ones picked. */
@Composable
private fun LibraryChoice(e: PeopleAdmin.Everyone, ids: List<String>?, allowsAll: Boolean, change: (List<String>?) -> Unit) {
    if (allowsAll) SwitchRow("All libraries", ids == null) { change(if (it) null else e.libraries.map { l -> l.id }) }
    if (ids != null) e.libraries.forEachIndexed { i, l -> SwitchRow(l.name, l.id in ids, line = allowsAll || i > 0) { change(if (it) ids + l.id else ids - l.id) } }
}

private val ratings = listOf("" to "No limit", "G" to "G, everyone", "6" to "6 and up", "PG" to "PG, 8 and up", "12" to "12 and up",
    "PG-13" to "PG-13, 13 and up", "15" to "15 and up", "16" to "16 and up", "R" to "R, 17 and up")
private val heights = listOf(0 to "No limit", 2160 to "4K", 1080 to "1080p", 720 to "720p", 480 to "480p")

/** What one person can watch, how much, and their way in. [done] says whether their access was removed. */
@Composable
private fun AccessSheet(p: ServerPerson, e: PeopleAdmin.Everyone, admin: PeopleAdmin, close: () -> Unit, done: (Boolean) -> Unit) {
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
    fun counts(now: Int, standard: Int) = listOf(-1 to "Default (${if (standard > 0) "$standard" else "no limit"})", 0 to "No limit") +
        (listOf(1, 2, 3, 4, 5, 6, 8, 10) + now).filter { it > 0 }.distinct().sorted().map { it to "$it" }
    Sheet(close, p.name, whole = true) {
        Column(verticalArrangement = Arrangement.spacedBy(20.dp)) {
            error?.let { Problem(it) }
            RowCard(title = "Libraries") {
                when {
                    user?.isAdmin == true -> Words("Admins see every library.", 15.sp, Modifier.padding(16.dp), color = Wren.secondary)
                    canSetLibraries -> LibraryChoice(e, ids, p.share != null) { ids = it }
                    p.share != null -> Words(libraryNames(p.share?.library_ids, e), 15.sp, Modifier.padding(16.dp), color = Wren.secondary)
                    else -> Words("Only the server’s owner can see and change this.", 15.sp, Modifier.padding(16.dp), color = Wren.secondary)
                }
            }
            limits?.let { l ->
                RowCard(title = "Permissions and limits") {
                    val streams = state.server?.streaming == true
                    if (streams) SwitchRow("Stream titles that aren’t in a library", l.allowStreaming) { limits = l.copy(allowStreaming = it) }
                    ChoiceRow("Streams at once", counts(l.maxStreams, e.defaults.maxStreams), l.maxStreams, line = streams) { limits = l.copy(maxStreams = it) }
                    ChoiceRow("Downloads to devices", listOf(-1 to "Default (${if (e.defaults.deviceDownloads) "allowed" else "off"})", 1 to "Allowed", 0 to "Not allowed"), l.allowDownloads, line = true) { limits = l.copy(allowDownloads = it) }
                    if (l.allowDownloads != 0) ChoiceRow("Downloads at once", counts(l.maxDownloads, e.defaults.maxDownloads), l.maxDownloads, line = true) { limits = l.copy(maxDownloads = it) }
                }
            }
            if (saved != null) RowCard(title = "What they can watch", note = "Titles above the rating are hidden from them. Ratings and quality don’t apply to Live TV. Allowed hours are set in the server console.") {
                val rating = rules.maxRating ?: ""
                ChoiceRow("Highest rating", if (ratings.any { it.first == rating }) ratings else ratings + (rating to rating), rating) { rules = rules.copy(maxRating = it) }
                if (rating.isNotEmpty()) SwitchRow("Show titles with no rating", rules.unrated == "allow", line = true) { rules = rules.copy(unrated = if (it) "allow" else "block") }
                val height = rules.maxHeight ?: 0
                ChoiceRow("Highest quality", if (heights.any { it.first == height }) heights else heights + (height to "${height}p"), height, line = true) { rules = rules.copy(maxHeight = it) }
                SwitchRow("Only on the home network", rules.localOnly == true, line = true) { rules = rules.copy(localOnly = it) }
                CardRow("Allowed hours", line = true) { Words(if (rules.allowedHours.isNullOrEmpty()) "Any time" else "Limited", 15.sp, color = Wren.secondary) }
            }
            if (user != null && !self || canRemove) RowCard {
                val both = user != null && !self
                if (both) CardRow("Sign out everywhere", onClick = { confirming = "signout" }, danger = true, enabled = !busy)
                if (canRemove) CardRow(if (local) "Delete account" else "Remove access", onClick = { confirming = "remove" }, danger = true, enabled = !busy, line = both)
            }
            Capsule(if (busy) "Saving…" else "Save", {
                act(false) {
                    // Only what changed.
                    if (canSetLibraries && ids != startIds) admin.setLibraries(p, ids)
                    val api = state.api
                    if (user != null && api != null) {
                        limits?.takeIf { it != startLimits }?.let { api.setUserLimits(user.id, it) }
                        if (saved != null && rules != saved) api.setRules(user.id, rules)
                    }
                }
            }, Modifier.fillMaxWidth(), primary = true, enabled = !busy && !(p.share != null && canSetLibraries && ids?.isEmpty() == true), wide = true)
        }
    }
    when (confirming) {
        "signout" -> AskSheet("Sign ${p.name} out everywhere?", "Anything they’re watching stops, and they have to sign in again on every device.", "Sign out", { confirming = null }) { act(false) { state.api?.signOutUser(p.id) } }
        "remove" -> AskSheet(if (local) "Delete ${p.name}’s account?" else "Remove ${p.name}?",
            if (local) "They’re signed out, and their watch history is deleted. This can’t be undone."
            else "They’re signed out and can’t use this server any more. Anything they’re watching stops. You can invite them again later.",
            if (local) "Delete" else "Remove", { confirming = null }) { act(true) { admin.remove(p) } }
    }
}

// Libraries

@Composable
private fun LibrariesPart() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    var stats by remember { mutableStateOf(nav.kept["stats:30"] as? StatsResponse) }
    var pages by remember { mutableStateOf<Map<String, Library>>(emptyMap()) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(state.refreshTick) {
        attempt { pages = state.api?.libraries()?.associateBy { it.id } ?: emptyMap() }
        attempt({ error = it }) { state.api?.stats(30)?.let { stats = it; nav.kept["stats:30"] = it } }
    }
    val r = stats ?: return Waiting(error)
    val l = r.library
    r.recentlyAdded?.takeIf { it.isNotEmpty() }?.let { Added(it) }
    RowCard(title = "Libraries") {
        if (l.libraries.isNullOrEmpty()) Words("No libraries yet.", 15.sp, Modifier.padding(16.dp), color = Wren.secondary)
        l.libraries?.forEachIndexed { i, x ->
            if (i > 0) RowLine(52.dp)
            val page = pages[x.id]
            Row(Modifier.fillMaxWidth().then(if (page != null) Modifier.clickable { nav.push(Route.LibraryPage(page)) } else Modifier).padding(horizontal = 16.dp, vertical = 11.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
                Symbol(if (x.type == "shows") Icons.Outlined.Tv else Icons.Outlined.Movie, 22.dp, Wren.secondary)
                Column(Modifier.weight(1f)) {
                    Words(x.name, 16.sp, weight = FontWeight.Medium, lines = 1)
                    Quiet(listOfNotNull("${number(x.items)} ${if (x.type == "shows") "shows" else "movies"}", x.episodes?.takeIf { x.type == "shows" }?.let { "${number(it)} episodes" },
                        x.bytes.takeIf { it > 0 }?.let { size(it) }, page?.lastScanAt?.takeIf { it > 0 }?.let { "scanned ${ago(it)}" }).joinToString(" · "), 13, 2)
                    Quiet("${number(x.plays ?: 0)} plays · ${hours(x.hours ?: 0.0)} hours", 13)
                }
                if (page != null) Symbol(Icons.Rounded.ChevronRight, 21.dp, Wren.tertiary)
            }
        }
    }
    Figures(listOf(Figure(number(l.movies), "Movies"), Figure(number(l.shows), "Shows"), Figure(number(l.episodes), "Episodes"), Figure(size(l.bytes), "On disk", "${number(l.files)} files"), Figure(hours(l.hours), "Hours of media")))
    Panels {
        cell { Panel("Resolution") { Shares(l.resolutions) } }
        cell { Panel("Dynamic range") { Shares(l.hdr) } }
        cell { Panel("Video codec") { Shares(l.videoCodecs) } }
        cell { Panel("Container") { Shares(l.containers) } }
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
        failed(e.message ?: "Couldn’t reach the server.")
    }
}

// Told apart by people who see colour differently, on this ground.
private val Direct = Color(0xFF199E70)
private val Remux = Color(0xFF3987E5)
private val Transcode = Color(0xFFD95926)
private val ColorA = Remux
private val ColorB = Transcode

@Composable
private fun Waiting(error: String?) = if (error != null) EmptyState(Icons.Outlined.WarningAmber, "Couldn’t load stats", error, Modifier.fillMaxWidth().padding(top = 40.dp)) else Loading(Modifier.fillMaxWidth().height(160.dp))

@Composable
private fun Problem(text: String) = Words(text, 14.sp, color = Wren.bad)

@Composable
private fun Quiet(text: String, size: Int = 15, lines: Int = 1) = Words(text, size.sp, color = Wren.secondary, lines = if (size == 15) 4 else lines)

@Composable
private fun Rule() = Box(Modifier.fillMaxWidth().height(1.dp).background(Color.White.copy(alpha = 0.07f)))

private fun Modifier.card() = clip(RoundedCornerShape(16.dp)).background(Wren.surface)

@Composable
private fun Heading(title: String, end: @Composable () -> Unit) = Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
    Words(title, 19.sp, Modifier.weight(1f), heading = true, lines = 1)
    end()
}

/** A card with its title over it. */
@Composable
private fun Panel(title: String, end: @Composable () -> Unit = {}, content: @Composable ColumnScope.() -> Unit) = Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
    Heading(title, end)
    Column(Modifier.fillMaxWidth().card().padding(horizontal = 16.dp, vertical = 14.dp), verticalArrangement = Arrangement.spacedBy(12.dp), content = content)
}

private class Cells { val list = mutableListOf<@Composable () -> Unit>(); fun cell(c: @Composable () -> Unit) { list += c } }

/** Cards side by side when there's room. */
@Composable
private fun Panels(build: Cells.() -> Unit) {
    val cells = Cells().apply(build).list
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val across = (maxWidth / 360.dp).toInt().coerceIn(1, 3).coerceAtMost(cells.size.coerceAtLeast(1))
        Row(horizontalArrangement = Arrangement.spacedBy(18.dp)) {
            repeat(across) { c -> Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(20.dp)) { cells.filterIndexed { i, _ -> i % across == c }.forEach { it() } } }
        }
    }
}

/** A headline number, with how it's been going drawn small under it. */
private class Figure(val value: String, val label: String, val sub: String = "", val line: List<Double> = emptyList(), val top: Double = 0.0, val color: Color = Wren.ember)

/** Two to a line on a phone, where an odd one out takes the whole line. */
@Composable
private fun Figures(items: List<Figure>) = Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
    items.chunked(if (metrics().compact) 2 else items.size.coerceIn(1, 6)).forEach { row ->
        Row(Modifier.height(IntrinsicSize.Min), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            row.forEach { f ->
                Column(Modifier.weight(1f).fillMaxHeight().card().padding(horizontal = 14.dp, vertical = 12.dp).semantics(mergeDescendants = true) {}, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Quiet(f.label, 13)
                    Words(f.value, if (f.value.length > 14) 17.sp else 21.sp, heading = true, lines = 1)
                    if (f.sub.isNotEmpty()) Quiet(f.sub, 12, 2)
                    if (f.line.size > 1) Canvas(Modifier.padding(top = 2.dp).fillMaxWidth().height(34.dp)) { trace(f.line, maxOf(f.top, f.line.max()), f.color) }
                }
            }
        }
    }
}

/** A line through [values]; more than there's room for are averaged down. */
private fun DrawScope.trace(values: List<Double>, top: Double, color: Color, most: Int = 48) {
    val v = values.chunked(maxOf(1, values.size / most)) { it.average() }
    if (v.size < 2) return
    val path = Path()
    v.forEachIndexed { i, x ->
        val at = Offset(size.width * i / (v.size - 1), size.height - 1.dp.toPx() - (size.height - 2.dp.toPx()) * (if (top > 0) (x / top).coerceIn(0.0, 1.0).toFloat() else 0f))
        if (i == 0) path.moveTo(at.x, at.y) else path.lineTo(at.x, at.y)
    }
    drawPath(path, color, style = Stroke(2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
}

/** Someone's initials on a colour of their own. */
@Composable
private fun Initial(name: String, id: String, size: Dp) = Box(Modifier.size(size).background(Color.hsl((id.hashCode().mod(360)).toFloat(), 0.32f, 0.34f), CircleShape), contentAlignment = Alignment.Center) {
    Words(name.split(' ').filter { it.isNotEmpty() }.take(2).joinToString("") { it.take(1) }.uppercase(), (size.value * 0.36f).sp, heading = true, lines = 1)
}

@Composable
private fun Tag(text: String, color: Color? = null) = Words(text, 11.5.sp, Modifier.background(color?.copy(alpha = 0.85f) ?: Color.White.copy(alpha = 0.12f), CircleShape).padding(horizontal = 8.dp, vertical = 2.dp), weight = FontWeight.SemiBold, color = if (color != null) Color.White else Wren.secondary, lines = 1)

@Composable
private fun Between(left: String, right: String) = Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
    Words(left, 15.sp, Modifier.weight(1f), weight = FontWeight.SemiBold, lines = 1)
    Quiet(right, 13)
}

@Composable
private fun Fact(k: String, v: String) = Row {
    Words(k, 14.sp, Modifier.width(112.dp), color = Wren.secondary)
    Words(v, 14.sp, Modifier.weight(1f))
}

@Composable
private fun Meter(fraction: Float, color: Color, height: Dp = 8.dp) = Box(Modifier.fillMaxWidth().height(height).background(Color.White.copy(alpha = 0.09f), CircleShape)) {
    Box(Modifier.fillMaxWidth(fraction.coerceIn(0f, 1f)).height(height).background(color, CircleShape))
}

/** Bars in one colour, each with its count. */
@Composable
private fun Shares(rows: List<StatCount>?) {
    if (rows.isNullOrEmpty()) return Quiet("Nothing in this period yet.")
    val top = rows.maxOf { it.count }.coerceAtLeast(1)
    rows.forEach { r ->
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Words(methodName(r.name), 14.sp, Modifier.width(118.dp), lines = 1)
            Box(Modifier.weight(1f)) { Meter(r.count.toFloat() / top, Wren.ember) }
            Words(number(r.count), 14.sp, Modifier.widthIn(min = 40.dp), color = Wren.secondary, lines = 1, align = TextAlign.End)
        }
    }
}

/** One bar for each player or viewer, split by how it was sent. */
@Composable
private fun Splits(rows: List<MethodSplit>?, ways: List<Series>) {
    if (rows.isNullOrEmpty()) return Quiet("Nothing in this period yet.")
    Legend(ways)
    val top = rows.maxOf { it.total }.coerceAtLeast(1)
    rows.forEach { r ->
        Row(Modifier.semantics(mergeDescendants = true) { contentDescription = "${r.name}: ${r.direct} original, ${r.remux} repackaged, ${r.transcode} converted" }, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Words(r.name.removePrefix("Wren TV for "), 14.sp, Modifier.width(118.dp), lines = 1)
            Box(Modifier.weight(1f).height(8.dp).clip(CircleShape).background(Color.White.copy(alpha = 0.06f))) {
                Row(Modifier.fillMaxWidth(r.total.toFloat() / top).fillMaxHeight().clip(CircleShape), horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                    listOf(r.direct, r.remux, r.transcode).forEachIndexed { i, n -> if (n > 0) Box(Modifier.weight(n.toFloat()).fillMaxHeight().background(ways[i].color)) }
                }
            }
            Words(number(r.total), 14.sp, Modifier.widthIn(min = 32.dp), color = Wren.secondary, lines = 1, align = TextAlign.End)
        }
    }
}

// Charts

private class Series(val name: String, val color: Color)

/** A column of a chart: its label under it, its [title] when it's tapped, and a value for each series. */
private class Point(val label: String, val title: String, val values: List<Int>, val note: String? = null)

private class Line(val name: String, val color: Color, val values: List<Double>)

@Composable
private fun Legend(items: List<Series>) {
    if (items.size > 1) Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        items.forEach { s ->
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                Box(Modifier.size(10.dp).background(s.color, RoundedCornerShape(2.dp)))
                Quiet(s.name, 12)
            }
        }
    }
}

/** What a chart says where it's touched. */
@Composable
private fun Reading(title: String, rows: List<Triple<String, Color, String>>, note: String? = null) = Row(Modifier.fillMaxWidth().height(20.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
    Words(title, 12.5.sp, weight = FontWeight.SemiBold, lines = 1)
    rows.forEach { (_, color, value) ->
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            Box(Modifier.size(8.dp).background(color, RoundedCornerShape(2.dp)))
            Words(value, 12.5.sp, weight = FontWeight.SemiBold, lines = 1)
        }
    }
    if (note != null) Quiet(note, 12)
}

/** Columns stacked by series; tapping one says what it stands for. */
@Composable
private fun Bars(points: List<Point>, series: List<Series>, every: Int, empty: Boolean, height: Dp = 190.dp) {
    if (empty || points.isEmpty()) return Quiet("No plays in this period yet.")
    var picked by remember(points.size) { mutableStateOf<Int?>(null) }
    val top = points.maxOf { it.values.sum() }.coerceAtLeast(1)
    val busiest = points.indexOfFirst { it.values.sum() == top }
    Legend(series)
    val at = points[picked ?: busiest]
    Reading(if (picked == null) "Most: ${at.title}" else at.title, series.mapIndexed { i, s -> Triple(s.name, s.color, number(at.values.getOrElse(i) { 0 })) }, at.note)
    Canvas(Modifier.fillMaxWidth().height(height).pointerInput(points) { detectTapGestures { o -> picked = (o.x / size.width * points.size).toInt().coerceIn(points.indices).takeIf { it != picked } } }
        .semantics { contentDescription = "Chart from ${points.first().title} to ${points.last().title}. Most: ${points[busiest].title}, $top" }) {
        for (i in 0..2) drawLine(Color.White.copy(alpha = 0.07f), Offset(0f, size.height * i / 2), Offset(size.width, size.height * i / 2), 1.dp.toPx())
        val step = size.width / points.size
        val gap = (step * 0.24f).coerceAtMost(8.dp.toPx())
        points.forEachIndexed { i, p ->
            var y = size.height
            val dim = picked != null && picked != i
            p.values.forEachIndexed { k, v ->
                if (v <= 0) return@forEachIndexed
                val h = size.height * v / top
                drawRoundRect(series[k].color.copy(alpha = if (dim) 0.45f else 1f), Offset(i * step + gap / 2, y - h), Size((step - gap).coerceAtLeast(1f), (h - if (y < size.height) 1.dp.toPx() else 0f).coerceAtLeast(1f)), CornerRadius(2.dp.toPx().coerceAtMost(step / 4)))
                y -= h
            }
        }
    }
    BoxWithConstraints(Modifier.fillMaxWidth().height(16.dp)) {
        points.forEachIndexed { i, p ->
            if (i % every == 0 && (points.size - i) * maxWidth.value / points.size > 26) Words(p.label, 11.5.sp, Modifier.offset(x = maxWidth * (i.toFloat() / points.size)), color = Wren.secondary, lines = 1)
        }
    }
}

/** Lines over time on one axis; touching them says the values there. */
@Composable
private fun LineChart(times: List<Long>, lines: List<Line>, most: Double, say: (Double) -> String) {
    if (times.size < 2) return Box(Modifier.fillMaxWidth().height(120.dp), contentAlignment = Alignment.Center) { Quiet("Collecting samples…") }
    var picked by remember { mutableStateOf<Int?>(null) }
    val top = maxOf(most, lines.maxOf { l -> l.values.maxOrNull() ?: 0.0 }, 1.0)
    val at = picked?.coerceAtMost(times.lastIndex)
    Legend(lines.map { Series(it.name, it.color) })
    Reading(if (at == null) "Now" else clock(times[at]), lines.map { Triple(it.name, it.color, say(it.values[at ?: times.lastIndex])) })
    Canvas(Modifier.fillMaxWidth().height(160.dp).pointerInput(times.size) { detectTapGestures { o -> picked = (o.x / size.width * (times.size - 1)).roundToInt().coerceIn(times.indices).takeIf { it != picked } } }
        .semantics { contentDescription = lines.joinToString { "${it.name} ${say(it.values.last())} now" } }) {
        for (i in 0..3) drawLine(Color.White.copy(alpha = 0.07f), Offset(0f, size.height * i / 3), Offset(size.width, size.height * i / 3), 1.dp.toPx())
        lines.forEach { trace(it.values, top, it.color, 120) }
        if (at != null) {
            val x = size.width * at / (times.size - 1)
            drawLine(Color.White.copy(alpha = 0.3f), Offset(x, 0f), Offset(x, size.height), 1.dp.toPx())
            lines.forEach { drawCircle(it.color, 4.dp.toPx(), Offset(x, size.height * (1 - (it.values[at] / top).coerceIn(0.0, 1.0).toFloat()))) }
        }
    }
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) { Quiet(clock(times.first()), 12); Quiet("Up to ${say(top)}", 12); Quiet(clock(times.last()), 12) }
}

// Words

private fun number(n: Int) = String.format(Locale.getDefault(), "%,d", n)
private fun plural(n: Int, what: String) = "${number(n)} $what${if (n == 1) "" else "s"}"
private fun hours(h: Double) = if (h >= 10) number(h.roundToInt()) else String.format(Locale.getDefault(), "%.1f", h)
private fun rate(kbps: Int) = if (kbps <= 0) "0 Mbps" else if (kbps < 1000) "$kbps kbps" else String.format(Locale.getDefault(), if (kbps >= 10_000) "%.0f Mbps" else "%.1f Mbps", kbps / 1000.0)
private fun size(bytes: Long) = if (bytes <= 0) "0 B" else com.wrentv.tv.ui.formatBytes(bytes)
private fun uptime(s: Long): String = if (s >= 86_400) "${s / 86_400} d ${s % 86_400 / 3600} h" else if (s >= 3600) "${s / 3600} h ${s % 3600 / 60} min" else "${s / 60} min"
private fun date(at: Long) = java.text.DateFormat.getDateInstance(java.text.DateFormat.MEDIUM).format(java.util.Date(at * 1000))
private fun ago(at: Long): String {
    val s = System.currentTimeMillis() / 1000 - at
    return when {
        s < 60 -> "just now"
        s < 3600 -> "${s / 60} min ago"
        s < 86_400 -> "${s / 3600} h ago"
        s < 2 * 86_400 -> "yesterday"
        s < 60 * 86_400 -> "${s / 86_400} days ago"
        else -> date(at)
    }
}
private fun dayAs(d: String, pattern: String) = runCatching { java.time.LocalDate.parse(d).format(java.time.format.DateTimeFormatter.ofPattern(pattern)) }.getOrDefault(d)
private fun shortDay(d: String) = dayAs(d, "MMM d")
private fun longDay(d: String) = dayAs(d, "EEE, MMM d")
private fun month(m: String, pattern: String) = dayAs("$m-01", pattern)
private fun hour(h: Int) = clock(java.time.LocalDate.now().atTime(h, 0).atZone(java.time.ZoneId.systemDefault()).toEpochSecond())
private fun isLocal(ip: String) = ip == "::1" || ip.startsWith("127.") || ip.startsWith("10.") || ip.startsWith("192.168.") || ip.startsWith("fe80") || ip.startsWith("fd") || Regex("^172\\.(1[6-9]|2\\d|3[01])\\.").containsMatchIn(ip)
private fun resolution(w: Int?, h: Int?): String { val x = maxOf(h ?: 0, ((w ?: 0) * 9 / 16.0).roundToInt()); return if (x <= 0) "" else if (x > 1440) "4K" else if (x > 1080) "1440p" else if (x > 720) "1080p" else if (x > 576) "720p" else if (x > 480) "576p" else "${x}p" }
private fun codecName(c: String) = when (c.lowercase()) { "h264" -> "H.264"; "hevc", "h265" -> "HEVC"; "av1" -> "AV1"; "eac3" -> "Dolby Digital+"; "ac3" -> "Dolby Digital"; "truehd" -> "TrueHD"; "aac" -> "AAC"; "dts" -> "DTS"; "opus" -> "Opus"; else -> c.uppercase() }
private fun channels(n: Int?, layout: String?) = when (n) { null, 0 -> layout.orEmpty(); 1 -> "Mono"; 2 -> "Stereo"; 6 -> "5.1"; 8 -> "7.1"; else -> "$n channels" }
private fun hardware(h: String) = when (h) { "videotoolbox" -> "VideoToolbox"; "nvenc" -> "NVIDIA NVENC"; "qsv" -> "Intel Quick Sync"; "vaapi" -> "VA-API"; "amf" -> "AMD AMF"; "software", "" -> "Software"; else -> h }
private fun methodName(m: String) = when (m) {
    "direct" -> "Original"
    "remux" -> "Repackaged"
    "transcode" -> "Converted"
    "audio transcode" -> "Sound converted"
    else -> m
}
private fun methodColor(m: String): Color = when (m) { "transcode" -> Transcode; "remux" -> Remux; else -> Direct }
