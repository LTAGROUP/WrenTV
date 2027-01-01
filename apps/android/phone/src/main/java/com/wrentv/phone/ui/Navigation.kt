package com.wrentv.phone.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.LayoutPage
import com.wrentv.tv.data.Library
import com.wrentv.tv.ui.PlayTarget

/** A page pushed onto a tab. */
sealed interface Route {
    data class Detail(val id: String, val seed: Item? = null) : Route
    /** A TMDB title the server doesn't have yet: added to the streaming library, then shown. */
    data class StreamTitle(val tmdbId: Int, val mediaType: String, val title: String) : Route
    data class LibraryItems(val library: Library) : Route
    data class Collection(val id: String, val name: String) : Route
    data class Genre(val genre: String, val libraryId: String? = null) : Route
    /** A library's layout page; its Browse All is [LibraryItems]. */
    data class LibraryPage(val library: Library) : Route
    /** Movies' or TV Shows' whole catalog. */
    data class Catalog(val type: String) : Route
    data class Hub(val id: String, val name: String) : Route
    data class Person(val id: Int, val name: String) : Route
    data class Studio(val id: Int, val name: String) : Route
    data object Layouts : Route
    data object MyCatalogs : Route
    data class LayoutEditor(val scope: String, val title: String) : Route
    data class DashboardPerson(val id: String) : Route
    data object LinkTv : Route
    /** The whole watchlist of one kind, as a grid. */
    data class WatchlistGrid(val shows: Boolean) : Route
    /** One of the menu's pages, opened from More on a phone. */
    data class Page(val tab: Tab) : Route
}

/** The pages of the menu, in every app's order. A phone's bar holds five, the rest under More; a tablet's menu has them all. */
enum class Tab(val label: String) {
    Home("Home"), Movies("Movies"), Shows("TV Shows"), Library("Library"), Live("Live TV"), Collections("Collections"), Calendar("Calendar"),
    Watchlist("Watchlist"), Downloads("Downloads"), Dashboard("Dashboard"), Settings("Settings"), More("More");

    /** Under More on a phone. */
    val underMore: Boolean get() = this in setOf(Collections, Calendar, Watchlist, Downloads, Dashboard, Settings)
}

/** Which channel the live player opens on, and the channels channel up and down step through. */
data class LiveTarget(val channelId: String, val group: String?, val ids: List<String>? = null)

/** A page that's open, told apart from the same page opened again. */
class Entry(val id: Int, val route: Route)

/** A stack of pages per tab, like the iPhone app, plus what's playing full screen. */
class Navigator {
    var tab by mutableStateOf(Tab.Home)
    private val stacks = mutableStateMapOf<Tab, List<Entry>>()
    private var last = 0
    var playing by mutableStateOf<PlayTarget?>(null)
    var live by mutableStateOf<LiveTarget?>(null)
    /** A title being put into collections. */
    var collecting by mutableStateOf<Item?>(null)
    /** Counts taps on the tab already open, which also close its search. */
    var reselected by mutableIntStateOf(0)
        private set
    /** A phone's bottom tabs, not a tablet's menu along the top. */
    var tabs by mutableStateOf(true)
        private set
    /** What's typed in a tablet's search. */
    var search by mutableStateOf("")

    /** The rows each layout page last showed, by scope. */
    val pages = HashMap<String, LayoutPage>()
    /** What other pages had loaded, so Back returns to them as they were. */
    val kept = HashMap<String, Any>()

    fun entries(t: Tab = tab): List<Entry> = stacks[t].orEmpty()
    fun stack(t: Tab = tab): List<Route> = entries(t).map { it.route }

    fun push(r: Route) {
        search = ""
        stacks[tab] = entries() + Entry(++last, r)
    }

    /** Pops the current tab's top page; false when already at its root. */
    fun back(): Boolean {
        val s = entries()
        if (s.isEmpty()) return false
        stacks[tab] = s.dropLast(1)
        return true
    }

    /** Tapping the selected tab again goes back to its root. */
    fun select(t: Tab) {
        search = ""
        if (t == tab) {
            stacks[t] = emptyList()
            reselected++
        } else tab = t
    }

    /** Opens a page of the menu's from its start, wherever it is at this width. */
    fun open(t: Tab) {
        search = ""
        if (tabs && t.underMore) {
            stacks[Tab.More] = listOf(Entry(++last, Route.Page(t)))
            tab = Tab.More
        } else {
            stacks[t] = emptyList()
            tab = t
        }
    }

    /**
     * Unfolding a phone, or resizing a window, swaps More for tabs of its
     * pages or back. The open page moves to where it is now.
     */
    fun fit(tabs: Boolean) {
        if (tabs == this.tabs) return
        this.tabs = tabs
        search = ""
        if (tabs) {
            if (!tab.underMore) return
            stacks[Tab.More] = listOf(Entry(++last, Route.Page(tab))) + entries()
            stacks[tab] = emptyList()
            tab = Tab.More
        } else if (tab == Tab.More) {
            val open = entries()
            stacks[Tab.More] = emptyList()
            val first = open.firstOrNull()?.route
            if (first is Route.Page) {
                stacks[first.tab] = open.drop(1)
                tab = first.tab
            } else if (first != null) {
                stacks[Tab.Settings] = open
                tab = Tab.Settings
            } else tab = Tab.Home
        }
    }

    fun play(t: PlayTarget) { live = null; playing = t }
}

val LocalAppState = staticCompositionLocalOf<AppState> { error("no AppState") }
val LocalNavigator = staticCompositionLocalOf<Navigator> { error("no Navigator") }
