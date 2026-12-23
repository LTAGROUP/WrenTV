package com.wrentv.tv.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.height
import androidx.compose.material.icons.rounded.ChevronLeft
import androidx.compose.material.icons.rounded.ChevronRight
import androidx.compose.material.icons.rounded.Today
import androidx.compose.ui.draw.alpha
import androidx.tv.material3.Border
import androidx.tv.material3.ClickableSurfaceDefaults
import androidx.tv.material3.Icon
import androidx.tv.material3.Surface
import java.time.temporal.TemporalAdjusters
import java.time.temporal.WeekFields
import java.util.Locale
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.CalendarMonth
import androidx.compose.material.icons.rounded.WifiOff
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import com.wrentv.tv.data.CalendarEntry
import com.wrentv.tv.data.CalendarKinds
import com.wrentv.tv.ui.Choice
import com.wrentv.tv.ui.ChoicePanel
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.rounded.FilterList
import com.wrentv.tv.data.CalendarResponse
import com.wrentv.tv.ui.ArtCard
import com.wrentv.tv.ui.CardCaption
import com.wrentv.tv.ui.Chip
import com.wrentv.tv.ui.CinematicBrowse
import com.wrentv.tv.ui.CinematicLandscape
import com.wrentv.tv.ui.EmptyState
import com.wrentv.tv.ui.Loading
import com.wrentv.tv.ui.LocalAppState
import com.wrentv.tv.ui.LocalNavigator
import com.wrentv.tv.ui.RemoteImage
import com.wrentv.tv.ui.Route
import com.wrentv.tv.ui.Shelf
import com.wrentv.tv.ui.Wren
import com.wrentv.tv.ui.ambient
import com.wrentv.tv.ui.rememberFocus
import com.wrentv.tv.ui.rememberLoaded
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/** How far ahead the agenda looks. */
private const val AgendaDays = 35L

/**
 * What's coming out: a week with a strip of its days (select one to see
 * just that day, again for the whole week), or an agenda of the next five
 * weeks, a shelf a day. Episodes of the library's shows and the ones being
 * watched, and movies the server has or people saved.
 */
@Composable
fun CalendarScreen() {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val today = remember { LocalDate.now() }
    val thisWeek = remember { weekStart(today) }
    var weekText by rememberSaveable { mutableStateOf(thisWeek.toString()) }
    val week = LocalDate.parse(weekText)
    var picked by rememberSaveable { mutableStateOf<String?>(null) }
    var view by rememberSaveable { mutableStateOf(state.store.string("calendarView", "week")) }
    var types by rememberSaveable { mutableStateOf("all") }
    var mine by rememberSaveable { mutableStateOf(false) }
    var picking by remember { mutableStateOf(false) }
    val agenda = view == "agenda"
    val from = if (agenda) today else week
    val to = if (agenda) today.plusDays(AgendaDays) else week.plusDays(6)
    val cal = rememberLoaded<CalendarResponse>("calendar:$from:$to:$types", state.refreshTick) { state.api?.calendar(from.toString(), to.toString(), types) }
    val list = rememberLazyListState()
    val entries = cal.value?.all.orEmpty().filter { !mine || it.isMine }
    val days = entries.groupBy { it.date }
    val shown = if (agenda || picked == null) days else days.filterKeys { it == picked }
    val next = entries.firstOrNull { it.date >= today.toString() } ?: entries.lastOrNull()
    fun step(n: Long) { picked = null; weekText = week.plusWeeks(n).toString() }
    fun show(v: String) { view = v; picked = null; state.store.setString("calendarView", v) }
    CinematicBrowse(list, fallback = next?.heroEntry(today), label = "Calendar", pills = {
        Chip("Week", !agenda, { show("week") }, Modifier.rememberFocus("chip:week"))
        Chip("Agenda", agenda, { show("agenda") }, Modifier.rememberFocus("chip:agenda"))
        Box(Modifier.padding(horizontal = 4.dp).width(1.dp).height(26.dp).background(Wren.line))
        Chip("Everything", !mine, { mine = false }, Modifier.rememberFocus("chip:everything"))
        Chip("My shows", mine, { mine = true }, Modifier.rememberFocus("chip:mine"))
        Chip(CalendarKinds.first { it.first == types }.second, types != "all", { picking = true }, Modifier.rememberFocus("chip:types"), icon = Icons.Rounded.FilterList)
        if (!agenda && week != thisWeek) Chip("Today", false, { picked = null; weekText = thisWeek.toString() }, Modifier.rememberFocus("chip:thisweek"), icon = Icons.Rounded.Today)
    }) {
        if (!agenda) row("week") {
            WeekStrip(week, today, picked, days.mapValues { it.value.size }, { d -> picked = if (picked == d) null else d }, ::step)
        }
        val c = cal.value
        when {
            c == null && cal.error != null -> extra("error") { EmptyState("Couldn't load", cal.error, icon = Icons.Rounded.WifiOff) }
            c == null -> extra("loading") { Loading() }
            shown.isEmpty() -> extra("none") {
                EmptyState("Nothing coming up here", "Try a later date, or show more kinds of release.", icon = Icons.Rounded.CalendarMonth)
            }
            else -> shown.forEach { (date, all) ->
                row("day:$date") {
                    Shelf(dayName(date, today), subtitle = "${all.size} release${if (all.size == 1) "" else "s"}") {
                        items(all, key = { it.id }) { e ->
                            CalendarCard(e, today, Modifier.rememberFocus("cal:${e.id}")) {
                                val id = e.itemId ?: e.show?.id
                                when {
                                    id != null -> nav.push(Route.Detail(id, if (e.itemId == null) e.show else null))
                                    state.canStream && e.tmdbId > 0 -> nav.push(Route.StreamTitle(e.tmdbId, if (e.isMovie) "movie" else "show", e.name))
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    if (picking) ChoicePanel("Show", CalendarKinds.map { Choice(it.first, it.second) }, types, { picking = false }) { types = it }
}

/** The first day of date's week, by the locale's first weekday. */
private fun weekStart(date: LocalDate): LocalDate =
    date.with(TemporalAdjusters.previousOrSame(WeekFields.of(Locale.getDefault()).firstDayOfWeek))

/** The seven days of a week with how many episodes air each, between previous and next week buttons. */
@Composable
private fun WeekStrip(week: LocalDate, today: LocalDate, picked: String?, counts: Map<String, Int>, pick: (String) -> Unit, step: (Long) -> Unit) {
    val end = week.plusDays(6)
    Column(Modifier.padding(horizontal = 48.dp, vertical = 8.dp)) {
        Text("${week.format(DateTimeFormatter.ofPattern("MMM d"))} – ${end.format(DateTimeFormatter.ofPattern("MMM d, yyyy"))}",
            style = MaterialTheme.typography.labelLarge, color = Wren.secondary)
        Row(Modifier.padding(top = 10.dp).focusGroup(), horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
            DayCell({ step(-1) }, false, false, Modifier.width(44.dp).rememberFocus("week:prev")) { Icon(Icons.Rounded.ChevronLeft, "Previous week") }
            for (i in 0L until 7L) {
                val d = week.plusDays(i)
                val key = d.toString()
                val n = counts[key] ?: 0
                DayCell({ pick(key) }, picked == key, d == today, Modifier.width(92.dp).rememberFocus("week:$i", default = d == today)) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                        Text(d.format(DateTimeFormatter.ofPattern("EEE")).uppercase(), style = MaterialTheme.typography.labelSmall)
                        Text(d.dayOfMonth.toString(), style = MaterialTheme.typography.titleLarge, modifier = Modifier.alpha(if (n == 0 && picked != key) 0.55f else 1f))
                        Text(if (n > 0) "$n" else " ", style = MaterialTheme.typography.labelSmall)
                    }
                }
            }
            DayCell({ step(1) }, false, false, Modifier.width(44.dp).rememberFocus("week:next")) { Icon(Icons.Rounded.ChevronRight, "Next week") }
        }
    }
}

/** A day in the week strip: ember when picked, outlined when today, white when focused. */
@Composable
private fun DayCell(onClick: () -> Unit, on: Boolean, today: Boolean, modifier: Modifier, content: @Composable () -> Unit) {
    val shape = RoundedCornerShape(12.dp)
    Surface(
        onClick = onClick,
        modifier = modifier.height(76.dp),
        shape = ClickableSurfaceDefaults.shape(shape),
        colors = ClickableSurfaceDefaults.colors(
            containerColor = if (on) Wren.ember.copy(alpha = 0.85f) else Color.White.copy(alpha = 0.07f),
            contentColor = if (on) Color.White else if (today) Wren.ember else Color.White,
            focusedContainerColor = Color.White,
            focusedContentColor = Color.Black,
        ),
        border = ClickableSurfaceDefaults.border(
            border = if (today && !on) Border(BorderStroke(2.dp, Wren.ember), shape = shape) else Border.None,
        ),
        scale = ClickableSurfaceDefaults.scale(focusedScale = 1.08f),
    ) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { content() }
    }
}

/** "Today", "Tomorrow", "Yesterday", or the weekday and date. */
private fun dayName(date: String, today: LocalDate): String {
    val d = runCatching { LocalDate.parse(date) }.getOrNull() ?: return date
    return when (d) {
        today -> "Today"
        today.plusDays(1) -> "Tomorrow"
        today.minusDays(1) -> "Yesterday"
        else -> d.format(DateTimeFormatter.ofPattern("EEEE, MMM d"))
    }
}

private fun comesOut(date: String, today: LocalDate): String {
    val d = runCatching { LocalDate.parse(date) }.getOrNull() ?: return date
    val near = d in today.minusDays(1)..today.plusDays(1)
    return if (near) dayName(date, today) else d.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM))
}

private fun CalendarEntry.heroEntry(today: LocalDate) = HeroEntry(
    id = "cal:$id", title = name, backdrop = wide, logo = show?.logoPath,
    meta = listOfNotNull(detail, comesOut(date, today), stateLabel, if (upNext) "Up next" else if (watched) "Watched" else null),
    badges = badgeLabels, overview = overview?.takeIf { it.isNotEmpty() } ?: show?.overview, item = null,
)

@Composable
private fun CalendarCard(e: CalendarEntry, today: LocalDate, modifier: Modifier = Modifier, onClick: () -> Unit) {
    val api = LocalAppState.current.api
    var focused by remember { mutableStateOf(false) }
    val width = CinematicLandscape
    Column(modifier.width(width).alpha(if (e.watched) 0.55f else 1f)) {
        ArtCard(onClick, Modifier.width(width).aspectRatio(16f / 9f).onFocusChanged { focused = it.hasFocus }.ambient(e.wide) { e.heroEntry(today) }) {
            RemoteImage(api?.imageUrl(e.art, "w780"), Modifier.fillMaxSize())
            val tag = e.badgeLabels.firstOrNull() ?: if (e.upNext) "Up next" else null
            if (tag != null) {
                Box(Modifier.align(Alignment.TopStart).padding(10.dp)
                    .background(if (e.upNext) Wren.ember else Color.Black.copy(alpha = 0.7f), RoundedCornerShape(6.dp))
                    .padding(horizontal = 8.dp, vertical = 3.dp)) {
                    Text(tag, style = MaterialTheme.typography.labelSmall, color = Color.White)
                }
            }
            Box(Modifier.align(Alignment.BottomEnd).padding(10.dp).size(11.dp).background(Color(e.stateColor), CircleShape)
                .border(2.dp, Color.Black.copy(alpha = 0.6f), CircleShape))
        }
        CardCaption(e.name, e.detail, focused, width)
    }
}
