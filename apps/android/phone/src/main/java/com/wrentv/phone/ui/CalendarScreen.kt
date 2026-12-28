package com.wrentv.phone.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.CalendarMonth
import androidx.compose.material.icons.rounded.ChevronLeft
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.ExpandMore
import androidx.compose.material.icons.rounded.Warning
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.rounded.KeyboardArrowRight
import androidx.compose.material.icons.rounded.FilterList
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import com.wrentv.tv.ui.Words
import com.wrentv.tv.data.CalendarEntry
import com.wrentv.tv.data.CalendarKinds
import com.wrentv.tv.data.CalendarResponse
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.temporal.TemporalAdjusters
import java.time.temporal.WeekFields
import java.util.Locale
import kotlin.math.abs
import kotlinx.coroutines.CancellationException

/** How far ahead the agenda looks. */
private const val AgendaDays = 35L

/**
 * What's coming out: an agenda first, or a month with a dot for each
 * release and the picked day's list under it. Tablets also get a week, and
 * the next two weeks down the side.
 */
@Composable
fun CalendarScreen() {
    val state = LocalAppState.current
    val m = metrics()
    val today = remember { LocalDate.now() }
    var view by rememberSaveable { mutableStateOf(state.store.string("calendarView", "month")) }
    var atText by rememberSaveable { mutableStateOf(today.toString()) }
    val at = LocalDate.parse(atText)
    var types by rememberSaveable { mutableStateOf("all") }
    var mine by rememberSaveable { mutableStateOf(false) }
    var cal by remember { mutableStateOf<CalendarResponse?>(null) }
    var soon by remember { mutableStateOf<List<CalendarEntry>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }

    // A phone has no room for a week's columns.
    val shown = if (m.compact && view == "week") "agenda" else view
    val from = when (shown) {
        "month" -> weekStart(at.withDayOfMonth(1))
        "week" -> weekStart(at)
        else -> at
    }
    val to = from.plusDays(when (shown) { "month" -> 41L; "week" -> 6L; else -> AgendaDays - 1 })
    LaunchedEffect(from, to, types, state.refreshTick, state.api) {
        try {
            cal = state.api?.calendar(from.toString(), to.toString(), types)
            error = null
        } catch (e: CancellationException) { throw e } catch (e: Exception) { if (cal == null) error = e.message }
    }
    LaunchedEffect(m.compact, types, state.refreshTick, state.api) {
        if (!m.compact) runCatching { state.api?.calendar(today.toString(), today.plusDays(14).toString(), types) }.getOrNull()?.let { soon = it.all }
    }
    // While the next stretch loads, the last one isn't shown as if it were it.
    val c = cal?.takeIf { it.from == from.toString() }
    val days = c?.all.orEmpty().filter { !mine || it.isMine }.groupBy { it.date }
    fun move(n: Long) {
        atText = when (shown) {
            "month" -> at.withDayOfMonth(1).plusMonths(n)
            "week" -> at.plusWeeks(n)
            else -> at.plusWeeks(2 * n)
        }.toString()
    }

    Page("Calendar") {
        Row(Modifier.fillMaxSize()) {
            Column(Modifier.weight(1f)) {
                ChipRow(Modifier.padding(bottom = 8.dp)) {
                    listOfNotNull("month" to "Month", ("week" to "Week").takeIf { !m.compact }, "agenda" to "Agenda").forEach { (k, name) ->
                        Chip(name, shown == k) { view = k; state.store.setString("calendarView", k) }
                    }
                    Box(Modifier.padding(horizontal = 4.dp).width(1.dp).height(22.dp).background(Wren.line))
                    Chip("Everything", !mine) { mine = false }
                    Chip("My shows", mine) { mine = true }
                    ChipMenu(Icons.Rounded.FilterList, CalendarKinds, types) { types = it }
                }
                Row(Modifier.fillMaxWidth().padding(horizontal = m.gutter).padding(top = 4.dp, bottom = 12.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Words(
                        if (shown == "month") at.format(DateTimeFormatter.ofPattern("MMMM yyyy"))
                        else "${from.format(DateTimeFormatter.ofPattern("MMM d"))} – ${to.format(DateTimeFormatter.ofPattern("MMM d"))}",
                        20.sp, Modifier.weight(1f), heading = true, lines = 1,
                    )
                    if (at != today) Chip("Today", false) { atText = today.toString() }
                    RoundButton(Icons.AutoMirrored.Rounded.KeyboardArrowLeft, "Earlier", { move(-1) }, size = 38.dp)
                    RoundButton(Icons.AutoMirrored.Rounded.KeyboardArrowRight, "Later", { move(1) }, size = 38.dp)
                }
                when {
                    c == null && error != null -> EmptyState(Icons.Rounded.WifiOff, "Couldn’t load", error)
                    c == null -> Loading()
                    shown == "month" -> Month(from, at, today, days, ::move) { atText = it.toString() }
                    shown == "week" -> Week(from, today, days)
                    else -> LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = m.gutter, end = m.gutter, bottom = 32.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        days.forEach { (date, list) ->
                            item(date) { DayHeader(LocalDate.parse(date), today) }
                            items(list, { it.id }) { EntryRow(it) }
                        }
                        if (days.isEmpty()) item { NothingOut() }
                    }
                }
            }
            if (!m.compact) UpNext(soon.filter { !it.watched && (!mine || it.isMine) }.take(14), today)
        }
    }
}

@Composable
private fun NothingOut() = EmptyState(Icons.Rounded.CalendarMonth, "Nothing coming up here", "Try a later date, or show more kinds of release.", Modifier.fillMaxWidth().padding(top = 48.dp))

/** The first day of date's week, by the locale's first weekday. */
private fun weekStart(date: LocalDate): LocalDate =
    date.with(TemporalAdjusters.previousOrSame(WeekFields.of(Locale.getDefault()).firstDayOfWeek))

private fun dayName(d: LocalDate, today: LocalDate): String = when (d) {
    today -> "Today"
    today.plusDays(1) -> "Tomorrow"
    today.minusDays(1) -> "Yesterday"
    else -> d.format(DateTimeFormatter.ofPattern("EEEE"))
}

@Composable
private fun DayHeader(d: LocalDate, today: LocalDate) {
    Row(Modifier.padding(top = 14.dp, bottom = 2.dp).semantics { heading() }, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        Words(dayName(d, today), 20.sp, heading = true, color = if (d == today) Wren.emberText else Wren.cream)
        Words(d.format(DateTimeFormatter.ofPattern("MMMM d")), 15.sp, Modifier.padding(top = 2.dp), color = Wren.secondary)
    }
}

/** Opens what the entry is about: the title itself, its show, or TMDB's page for it when the server streams. */
@Composable
private fun rememberOpen(e: CalendarEntry): () -> Unit {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    return {
        val id = e.itemId ?: e.show?.id
        when {
            id != null -> nav.push(Route.Detail(id, if (e.itemId == null) e.show else null))
            state.canStream && e.tmdbId > 0 -> nav.push(Route.StreamTitle(e.tmdbId, if (e.isMovie) "movie" else "show", e.name))
        }
    }
}

@Composable
private fun Dot(e: CalendarEntry, size: Int = 8) = Box(Modifier.size(size.dp).clip(CircleShape).background(Color(e.stateColor)))

@Composable
private fun EntryRow(e: CalendarEntry) {
    val api = LocalAppState.current.api
    val shape = RoundedCornerShape(12.dp)
    Row(
        Modifier.fillMaxWidth().widthIn(max = 900.dp).alpha(if (e.watched) 0.55f else 1f).clip(shape).background(Wren.surface).clickable(onClick = rememberOpen(e)).padding(8.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        RemoteImage(api?.imageUrl(e.art, "w300"), Modifier.width(124.dp).aspectRatio(16f / 9f).clip(RoundedCornerShape(8.dp)))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Words(e.name, 16.sp, weight = FontWeight.SemiBold, lines = 1)
            Words(e.detail, 13.sp, color = Wren.secondary, lines = 1)
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Dot(e)
                Words(e.stateLabel, 13.sp, Modifier.weight(1f, fill = false), color = Wren.secondary, lines = 1)
                e.badgeLabels.forEach { Badge(it) }
            }
        }
    }
}

/** Six weeks of days. Phones show dots, with the picked day's releases below; tablets have room for names. */
@Composable
private fun Month(first: LocalDate, at: LocalDate, today: LocalDate, days: Map<String, List<CalendarEntry>>, move: (Long) -> Unit, pick: (LocalDate) -> Unit) {
    val m = metrics()
    var drag by remember { mutableStateOf(0f) }
    var all by remember { mutableStateOf<LocalDate?>(null) }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = m.gutter, end = m.gutter, bottom = 32.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        item("grid") {
            Column(
                Modifier.pointerInput(first) {
                    detectHorizontalDragGestures(onDragEnd = { if (abs(drag) > 80) move(if (drag < 0) 1 else -1); drag = 0f }) { _, d -> drag += d }
                },
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    for (i in 0L until 7L) Words(first.plusDays(i).format(DateTimeFormatter.ofPattern("EEE")), 12.sp, Modifier.weight(1f), color = Wren.secondary, align = if (m.compact) TextAlign.Center else TextAlign.Start)
                }
                for (w in 0L until 6L) Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    for (i in 0L until 7L) {
                        val d = first.plusDays(w * 7 + i)
                        DayCell(d, d.month == at.month, d == at, d == today, days[d.toString()].orEmpty(), Modifier.weight(1f)) { if (m.compact) pick(d) else all = d }
                    }
                }
            }
        }
        // With room, a day's own cell names what's out.
        if (!m.compact) return@LazyColumn
        val list = days[at.toString()].orEmpty()
        item("day") { DayHeader(at, today) }
        items(list, { it.id }) { EntryRow(it) }
        if (list.isEmpty()) item("none") { Words("Nothing out", 15.sp, color = Wren.secondary) }
    }
    all?.let { d ->
        Sheet({ all = null }) {
            Column(Modifier.padding(horizontal = 6.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                DayHeader(d, today)
                days[d.toString()].orEmpty().forEach { EntryRow(it) }
            }
        }
    }
}

@Composable
private fun DayCell(d: LocalDate, inMonth: Boolean, picked: Boolean, today: Boolean, list: List<CalendarEntry>, modifier: Modifier, pick: () -> Unit) {
    val compact = metrics().compact
    val api = LocalAppState.current.api
    val shape = RoundedCornerShape(10.dp)
    val word: @Composable () -> Unit = { Words(if (!compact && d.dayOfMonth == 1) d.format(DateTimeFormatter.ofPattern("MMM d")) else "${d.dayOfMonth}", 15.sp, weight = FontWeight.SemiBold, color = if (today) Wren.emberText else Wren.cream, lines = 1) }
    if (compact) return Column(
        modifier.height(48.dp).alpha(if (inMonth) 1f else 0.45f).clip(shape).background(if (picked) Wren.raisedHigh else Color.Transparent).clickable(onClickLabel = "${list.size} releases", onClick = pick),
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(4.dp, Alignment.CenterVertically),
    ) {
        word()
        Row(Modifier.height(5.dp), horizontalArrangement = Arrangement.spacedBy(3.dp)) { list.take(4).forEach { Dot(it, 5) } }
    }
    // The first release's art, with everything out over it.
    Box(modifier.height(112.dp).alpha(if (inMonth) 1f else 0.45f).clip(shape).background(Wren.cream.copy(alpha = 0.04f)).border(1.dp, if (today) Wren.ember else Color.Transparent, shape).clickable(enabled = list.isNotEmpty(), onClick = pick)) {
        list.firstNotNullOfOrNull { it.art }?.let { art ->
            RemoteImage(api?.imageUrl(art, "w300"), Modifier.fillMaxSize().alpha(0.55f))
            Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Wren.background.copy(alpha = 0.25f), 0.75f to Wren.background.copy(alpha = 0.95f))))
        }
        Column(Modifier.fillMaxSize().padding(8.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            word()
            Spacer(Modifier.weight(1f))
            val show = if (list.size > 3) 2 else list.size
            list.take(show).forEach { e ->
                Row(Modifier.clickable(onClick = rememberOpen(e)), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Dot(e, 7)
                    Words(e.name, 12.sp, Modifier.weight(1f), lines = 1)
                }
            }
            if (list.size > show) Words("+${list.size - show} more", 11.sp, Modifier.padding(start = 13.dp), color = Wren.secondary)
        }
    }
}

/** A tablet's week: a column a day. */
@Composable
private fun Week(first: LocalDate, today: LocalDate, days: Map<String, List<CalendarEntry>>) {
    val api = LocalAppState.current.api
    val m = metrics()
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = m.gutter, end = m.gutter, bottom = 32.dp)) {
        item {
            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                for (i in 0L until 7L) {
                    val d = first.plusDays(i)
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Words(d.format(DateTimeFormatter.ofPattern("EEE")), 12.sp, color = Wren.secondary)
                        Words("${d.dayOfMonth}", 22.sp, heading = true, color = if (d == today) Wren.emberText else Wren.cream)
                        val list = days[d.toString()].orEmpty()
                        list.forEach { e ->
                            Column(Modifier.alpha(if (e.watched) 0.55f else 1f).clip(RoundedCornerShape(10.dp)).background(Wren.surface).clickable(onClick = rememberOpen(e)).padding(6.dp),
                                verticalArrangement = Arrangement.spacedBy(3.dp)) {
                                RemoteImage(api?.imageUrl(e.art, "w300"), Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(7.dp)))
                                Words(e.name, 12.sp, weight = FontWeight.SemiBold, lines = 2)
                                Words(e.detail, 11.sp, color = Wren.secondary, lines = 1)
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) { Dot(e, 6); Words(e.stateLabel, 11.sp, color = Wren.secondary, lines = 1) }
                            }
                        }
                        if (list.isEmpty()) Words("Nothing out", 12.sp, color = Wren.tertiary)
                    }
                }
            }
        }
    }
}

/** The next two weeks, down the side of a tablet: one card, a line a release. */
@Composable
private fun UpNext(list: List<CalendarEntry>, today: LocalDate) {
    val api = LocalAppState.current.api
    LazyColumn(Modifier.width(306.dp).fillMaxHeight(), contentPadding = PaddingValues(end = 28.dp, bottom = 32.dp)) {
        item {
            Column(Modifier.fillMaxWidth().background(Wren.surface, RoundedCornerShape(14.dp)).padding(16.dp)) {
                Words("Up next", 20.sp, Modifier.padding(bottom = 8.dp), heading = true)
                list.forEachIndexed { i, e ->
                    val d = LocalDate.parse(e.date)
                    if (i > 0) RowLine(0.dp)
                    Row(Modifier.fillMaxWidth().clickable(onClick = rememberOpen(e)).padding(vertical = 9.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        RemoteImage(api?.imageUrl(e.art, "w300"), Modifier.size(96.dp, 54.dp).clip(RoundedCornerShape(8.dp)))
                        Column(Modifier.weight(1f)) {
                            Words(if (d <= today.plusDays(1)) dayName(d, today) else d.format(DateTimeFormatter.ofPattern("EEE, MMM d")), 12.sp, weight = FontWeight.SemiBold, color = if (d == today) Wren.emberText else Wren.secondary)
                            Words(e.name, 15.sp, weight = FontWeight.SemiBold, lines = 1)
                            Words(e.detail, 12.sp, color = Wren.secondary, lines = 1)
                        }
                    }
                }
                if (list.isEmpty()) Words("Nothing in the next two weeks.", 15.sp, color = Wren.secondary)
            }
        }
    }
}
