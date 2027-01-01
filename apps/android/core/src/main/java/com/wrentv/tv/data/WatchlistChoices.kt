package com.wrentv.tv.data

import android.icu.text.Collator
import android.icu.text.RuleBasedCollator

/** The movies, or the shows, of a watchlist. */
fun List<Item>.ofWatchlist(shows: Boolean): List<Item> = filter { (it.kind != "movie") == shows }

/**
 * What a long watchlist is narrowed down to, and its order. The whole list is
 * here already, so nothing is asked of the server.
 */
data class WatchlistChoices(
    val genre: String? = null,
    val length: Length = Length.Any,
    val sort: Sort = Sort.Newest,
    val hideWatched: Boolean = true,
    val find: String = "",
) {
    enum class Sort(val label: String) {
        Newest("Newest added"), Oldest("Oldest added"), Title("Title"), Year("Year"), Rating("Rating"), Shortest("Shortest"),
    }

    enum class Length(val label: String) {
        Any("Any length"), Under90("Under 90 min"), Under120("Under 2 hours"), Long("2 hours or more");

        /** A title whose length isn't known only goes with any. */
        fun fits(minutes: Int?): Boolean {
            if (this == Any) return true
            val m = minutes?.takeIf { it > 0 } ?: return false
            return when (this) { Any -> true; Under90 -> m < 90; Under120 -> m < 120; Long -> m >= 120 }
        }
    }

    /** Everything but the ones hidden for being watched. */
    fun open(items: List<Item>): List<Item> = if (hideWatched) items.filter { !it.isWatched } else items

    /** The titles that match, in order. [items] come newest added first. */
    fun shown(items: List<Item>): List<Item> {
        val words = find.trim()
        val list = open(items).filter {
            length.fits(it.runtimeMin) && (genre == null || it.genres.orEmpty().contains(genre)) && (words.isEmpty() || it.title.contains(words, true))
        }
        return when (sort) {
            Sort.Newest -> list
            Sort.Oldest -> list.reversed()
            Sort.Title -> list.sortedWith(byTitle)
            Sort.Year -> list.sortedWith(compareByDescending<Item> { it.year ?: 0 }.then(byTitle))
            Sort.Rating -> list.sortedWith(compareByDescending<Item> { it.rating ?: 0.0 }.then(byTitle))
            Sort.Shortest -> list.sortedWith(compareBy<Item> { it.runtimeMin?.takeIf { m -> m > 0 } ?: Int.MAX_VALUE }.then(byTitle))
        }
    }

    /** The genres there are, with how many titles of each the other choices leave. */
    fun genres(items: List<Item>): List<GenreCount> {
        val counts = HashMap<String, Int>()
        if (genre != null) counts[genre] = 0
        open(items).filter { length.fits(it.runtimeMin) }.forEach { it.genres.orEmpty().forEach { g -> counts[g] = (counts[g] ?: 0) + 1 } }
        return counts.entries.sortedWith { a, b -> order.compare(a.key, b.key) }.map { GenreCount(genre = it.key, count = it.value) }
    }

    /** "12 of 296 movies". */
    fun count(shown: Int, items: List<Item>, shows: Boolean): String {
        val total = open(items).size
        val words = "$total ${if (shows) "show" else "movie"}${if (total == 1) "" else "s"}"
        return if (shown == total) words else "$shown of $words"
    }

    companion object {
        /** A row on the watchlist page shows this many, and leads to the grid once there are more than a few. */
        const val RowLimit = 20
        fun leadsToGrid(count: Int) = count > 10

        /** The artwork behind the card that opens the grid: from the end of the list, as the first ones are right beside it. */
        fun cardPosters(items: List<Item>): List<String> = items.mapNotNull { it.posterPath }.takeLast(4)

        fun gridTitle(shows: Boolean) = if (shows) "Watchlist TV Shows" else "Watchlist Movies"
        fun sorts(shows: Boolean) = Sort.entries.filter { !shows || it != Sort.Shortest }.map { it to it.label }
        val lengths = Length.entries.map { it to it.label }

        /** One of them by chance, and not the one from last time. */
        fun pick(items: List<Item>, last: String?): Item? = (items.filter { it.id != last }.ifEmpty { items }).randomOrNull()

        private val order: Collator by lazy { Collator.getInstance().also { (it as? RuleBasedCollator)?.numericCollation = true } }
        private val byTitle = Comparator<Item> { a, b -> order.compare(bare(a.title), bare(b.title)) }

        /** The title the way it sorts: "The Bear" is under B. */
        private fun bare(title: String): String {
            for (a in listOf("the ", "a ", "an ")) if (title.startsWith(a, true)) return title.drop(a.length)
            return title
        }
    }
}
