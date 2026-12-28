package com.wrentv.tv.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.CalendarMonth
import androidx.compose.material.icons.rounded.FilterList
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.CalendarEntry
import com.wrentv.tv.data.CalendarKinds
import com.wrentv.tv.data.CalendarResponse
import com.wrentv.tv.ui.Badge
import com.wrentv.tv.ui.Chip
import com.wrentv.tv.ui.EmptyState
import com.wrentv.tv.ui.HeaderArt
import com.wrentv.tv.ui.Loading
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.PageGutter
import com.wrentv.tv.ui.Panel
import com.wrentv.tv.ui.PickChip
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.RemoteImage
import com.wrentv.tv.ui.ReportScroll
import com.wrentv.tv.ui.Route
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.TopBarSpace
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.rememberFocus
import com.wrentv.tv.ui.rememberLoaded
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.temporal.TemporalAdjusters
import java.time.temporal.WeekFields
import java.util.Locale

/** What's coming out: a month, a week or an agenda of episodes and movies. */
@Composable
fun CalendarScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val today = remember { LocalDate.now() }
    var view by rememberSaveable { mutableStateOf(state.store.string("calendarView", "month")) }
    var types by rememberSaveable { mutableStateOf("all") }
    var mine by rememberSaveable { mutableStateOf(false) }
    // The day the page is on: its month, its week, or where the agenda starts.
    var atText by rememberSaveable { mutableStateOf(today.toString()) }
    val at = LocalDate.parse(atText)
    var more by remember { mutableStateOf<String?>(null) }
    val span = remember(view, at) {
        when (view) {
            "month" -> weekStart(at.withDayOfMonth(1)).let { s -> (0L until 42L).map { s.plusDays(it) } }
            "week" -> weekStart(at).let { s -> (0L until 7L).map { s.plusDays(it) } }
            else -> (0L until 35L).map { at.plusDays(it) }
        }
    }
    val cal = rememberLoaded<CalendarResponse>("calendar:${span.first()}:${span.last()}:$types", state.refreshTick) { state.api?.calendar(span.first().toString(), span.last().toString(), types) }
    val entries = cal.value?.all.orEmpty().filter { !mine || it.isMine }
    val days = entries.groupBy { it.date }
    val list = rememberLazyListState()
    ReportScroll(list)
    HeaderArt((entries.firstOrNull { it.date >= today.toString() && it.wide != null } ?: entries.firstOrNull { it.wide != null })?.wide)
    fun step(n: Long) { atText = when (view) { "month" -> at.plusMonths(n); "week" -> at.plusWeeks(n); else -> at.plusDays(14 * n) }.toString() }
    fun open(e: CalendarEntry) {
        val id = e.itemId ?: e.show?.id
        when {
            id != null -> nav.push(Route.Detail(id, if (e.itemId == null) e.show else null))
            state.canStream && e.tmdbId > 0 -> nav.push(Route.StreamTitle(e.tmdbId, if (e.isMovie) "movie" else "show", e.name))
        }
    }
    LazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = PaddingValues(start = PageGutter, end = PageGutter, top = TopBarSpace, bottom = 56.dp)) {
        item("header") {
            Column {
                Words("Calendar", 34.sp, heading = true)
                Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(9.dp), verticalAlignment = Alignment.CenterVertically) {
                    listOf("month" to "Month", "week" to "Week", "agenda" to "Agenda").forEach { (v, name) ->
                        Chip(name, view == v, { view = v; state.store.setString("calendarView", v) }, Modifier.rememberFocus("chip:$v"))
                    }
                    Box(Modifier.padding(horizontal = 4.dp).width(1.dp).height(24.dp).background(Wren.line))
                    Chip("Everything", !mine, { mine = false }, Modifier.rememberFocus("chip:everything"))
                    Chip("My shows", mine, { mine = true }, Modifier.rememberFocus("chip:mine"))
                    PickChip(CalendarKinds, types, { types = it }, Modifier.rememberFocus("chip:types"), icon = Icons.Rounded.FilterList, on = types != "all")
                }
                Row(Modifier.padding(top = 14.dp, bottom = 10.dp).fillMaxWidth().height(40.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Words(if (view == "month") at.say("MMMM yyyy") else "${span.first().say("MMM d")} – ${span.last().say("MMM d")}", 20.sp, heading = true)
                    Spacer(Modifier.weight(1f))
                    if (at != today) Chip("Today", false, { atText = today.toString() }, Modifier.rememberFocus("cal:today"))
                    Arrow(false, Modifier.rememberFocus("cal:prev")) { step(-1) }
                    Arrow(true, Modifier.rememberFocus("cal:next")) { step(1) }
                }
            }
        }
        when {
            cal.value == null && cal.error != null -> item("error") { EmptyState("Couldn’t load", cal.error, icon = Icons.Rounded.WifiOff) }
            cal.value == null -> item("loading") { Loading() }
            view == "month" -> month(span, at, today, days) { d -> days[d].orEmpty().let { if (it.size == 1) open(it[0]) else if (it.isNotEmpty()) more = d } }
            view == "week" -> item("week") { WeekColumns(span, today, days, ::open) }
            else -> agenda(span, today, days, ::open)
        }
    }
    more?.let { d ->
        val date = LocalDate.parse(d)
        Panel({ more = null }, "${dayName(date, today)}, ${date.say("MMMM d")}", width = 520.dp) {
            LazyColumn(Modifier.heightIn(max = 380.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                items(days[d].orEmpty(), key = { it.id }) { e -> EntryRow(e, Modifier.rememberFocus("more:${e.id}", default = e == days[d]?.first())) { more = null; open(e) } }
            }
        }
    }
}

private fun LocalDate.say(pattern: String): String = format(DateTimeFormatter.ofPattern(pattern))

/** The first day of date's week, by the locale's first weekday. */
private fun weekStart(date: LocalDate): LocalDate = date.with(TemporalAdjusters.previousOrSame(WeekFields.of(Locale.getDefault()).firstDayOfWeek))

private fun dayName(d: LocalDate, today: LocalDate): String = when (d) {
    today -> "Today"
    today.plusDays(1) -> "Tomorrow"
    today.minusDays(1) -> "Yesterday"
    else -> d.say("EEEE")
}

@Composable
private fun Arrow(later: Boolean, modifier: Modifier, onClick: () -> Unit) {
    Press(onClick, modifier, label = if (later) "Later" else "Earlier", ring = false, grow = 1.06f) { focused ->
        Box(Modifier.size(36.dp).background(if (focused) Wren.cream else Wren.cream.copy(alpha = 0.11f), CircleShape), contentAlignment = Alignment.Center) {
            Symbol(if (later) Icons.AutoMirrored.Rounded.KeyboardArrowRight else Icons.AutoMirrored.Rounded.KeyboardArrowLeft, 22.dp, if (focused) Wren.ink else Wren.cream)
        }
    }
}

@Composable
private fun Dot(e: CalendarEntry, size: Dp = 8.dp) = Box(Modifier.size(size).background(Color(e.stateColor), CircleShape))

/** Six weeks of days. OK on a day opens what's out, or a list when it's more than one. */
private fun LazyListScope.month(span: List<LocalDate>, at: LocalDate, today: LocalDate, days: Map<String, List<CalendarEntry>>, open: (String) -> Unit) {
    item("weekdays") {
        Row(Modifier.padding(bottom = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) { span.take(7).forEach { Words(it.say("EEE"), 13.sp, Modifier.weight(1f).padding(start = 4.dp), color = Wren.secondary) } }
    }
    span.chunked(7).forEachIndexed { w, week ->
        item("week:$w") {
            Row(Modifier.padding(bottom = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                week.forEach { d -> DayCell(d, d.month == at.month, d == today, days[d.toString()].orEmpty(), Modifier.weight(1f).rememberFocus("day:$d", default = d == today)) { open(d.toString()) } }
            }
        }
    }
}

@Composable
private fun DayCell(d: LocalDate, inMonth: Boolean, today: Boolean, list: List<CalendarEntry>, modifier: Modifier, onClick: () -> Unit) {
    val api = LocalAppState.current.api
    val shape = RoundedCornerShape(10.dp)
    Press(onClick, modifier.alpha(if (inMonth) 1f else 0.45f), shape, label = "${d.say("EEEE, MMMM d")}, ${list.size} release${if (list.size == 1) "" else "s"}", ring = false) { focused ->
        Box(Modifier.fillMaxWidth().height(96.dp).background(Wren.cream.copy(alpha = 0.04f)).border(if (focused) 3.dp else 1.5.dp, if (focused) Wren.cream else if (today) Wren.ember else Color.Transparent, shape)) {
            list.firstOrNull { it.art != null }?.art?.let { art ->
                RemoteImage(api?.imageUrl(art, "w300"), Modifier.matchParentSize().padding(1.5.dp).clip(shape).alpha(0.55f))
                Box(Modifier.matchParentSize().padding(1.5.dp).clip(shape).background(Brush.verticalGradient(0f to Wren.background.copy(alpha = 0.25f), 0.75f to Wren.background.copy(alpha = 0.95f))))
            }
            Words(if (d.dayOfMonth == 1) d.say("MMM d") else "${d.dayOfMonth}", 15.sp, Modifier.padding(horizontal = 9.dp, vertical = 6.dp), weight = FontWeight.SemiBold, color = if (today) Wren.emberText else Wren.cream, lines = 1)
            Column(Modifier.align(Alignment.BottomStart).padding(horizontal = 9.dp, vertical = 7.dp)) {
                val shown = if (list.size > 3) 2 else list.size
                list.take(shown).forEach { e ->
                    Row(Modifier.alpha(if (e.watched) 0.55f else 1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                        Dot(e, 6.dp)
                        Words(e.name, 12.sp, lines = 1)
                    }
                }
                if (list.size > shown) Words("+${list.size - shown} more", 11.5.sp, Modifier.padding(start = 11.dp), color = Wren.secondary, lines = 1)
            }
        }
    }
}

/** A column a day. */
@Composable
private fun WeekColumns(span: List<LocalDate>, today: LocalDate, days: Map<String, List<CalendarEntry>>, open: (CalendarEntry) -> Unit) {
    val api = LocalAppState.current.api
    val shape = RoundedCornerShape(10.dp)
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        span.forEach { d ->
            val list = days[d.toString()].orEmpty()
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                // A day with nothing out still takes the remote, so moving along the week doesn't jump.
                Column(if (list.isEmpty()) Modifier.rememberFocus("w:$d", default = d == today).focusable() else Modifier) {
                    Words(d.say("EEE"), 13.sp, color = Wren.secondary)
                    Words("${d.dayOfMonth}", 22.sp, heading = true, color = if (d == today) Wren.emberText else Wren.cream)
                    if (list.isEmpty()) Words("Nothing out", 13.sp, Modifier.padding(top = 8.dp), color = Wren.tertiary)
                }
                list.forEachIndexed { i, e ->
                    Press({ open(e) }, Modifier.fillMaxWidth().alpha(if (e.watched) 0.55f else 1f).rememberFocus("w:$d:${e.id}", default = d == today && i == 0), shape, label = "${e.name}, ${e.detail}, ${e.stateLabel}", ring = false) { focused ->
                        Column(Modifier.fillMaxWidth().background(Wren.surface, shape).border(2.5.dp, if (focused) Wren.cream else Color.Transparent, shape).padding(6.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            RemoteImage(api?.imageUrl(e.art, "w300"), Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(7.dp)))
                            Words(e.name, 13.sp, Modifier.padding(top = 3.dp), weight = FontWeight.SemiBold, lines = 2)
                            Words(e.detail, 12.sp, color = Wren.secondary, lines = 1)
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) { Dot(e, 6.dp); Words(e.stateLabel, 12.sp, color = Wren.secondary, lines = 1) }
                        }
                    }
                }
            }
        }
    }
}

private fun LazyListScope.agenda(span: List<LocalDate>, today: LocalDate, days: Map<String, List<CalendarEntry>>, open: (CalendarEntry) -> Unit) {
    val shown = span.filter { days[it.toString()].orEmpty().isNotEmpty() }
    if (shown.isEmpty()) item("none") { EmptyState("Nothing coming up here", "Try a later date, or show more kinds of release.", icon = Icons.Rounded.CalendarMonth) }
    shown.forEach { d ->
        item("d:$d") {
            Row(Modifier.padding(top = 14.dp, bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(9.dp), verticalAlignment = Alignment.Bottom) {
                Words(dayName(d, today), 19.sp, heading = true, color = if (d == today) Wren.emberText else Wren.cream)
                Words(d.say("MMMM d"), 15.sp, color = Wren.secondary)
            }
        }
        items(days[d.toString()].orEmpty(), key = { it.id }) { e -> EntryRow(e, Modifier.width(760.dp).padding(bottom = 8.dp).rememberFocus("e:${e.id}")) { open(e) } }
    }
}

@Composable
private fun EntryRow(e: CalendarEntry, modifier: Modifier, onClick: () -> Unit) {
    val api = LocalAppState.current.api
    val shape = RoundedCornerShape(10.dp)
    Press(onClick, modifier.fillMaxWidth().alpha(if (e.watched) 0.55f else 1f), shape, ring = false, grow = 1.01f) { focused ->
        val quiet = if (focused) Wren.ink.copy(alpha = 0.7f) else Wren.secondary
        Row(Modifier.fillMaxWidth().background(if (focused) Wren.cream else Wren.surface, shape).padding(8.dp), horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
            RemoteImage(api?.imageUrl(e.art, "w300"), Modifier.size(124.dp, 70.dp).clip(RoundedCornerShape(7.dp)))
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Words(e.name, 16.sp, weight = FontWeight.SemiBold, color = if (focused) Wren.ink else Wren.cream, lines = 1)
                Words(e.detail, 14.sp, color = quiet, lines = 1)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                    Dot(e)
                    Words(e.stateLabel, 14.sp, color = quiet, lines = 1)
                    if (!focused) e.badgeLabels.forEach { Badge(it) }
                }
            }
        }
    }
}
