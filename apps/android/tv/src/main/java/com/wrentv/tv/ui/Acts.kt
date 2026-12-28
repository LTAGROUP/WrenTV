package com.wrentv.tv.ui

import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.TitleView
import com.wrentv.tv.data.WrenTVException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/** What the pages, menus and heroes can all do to a title. */
class Acts(private val state: AppState, private val nav: Navigator, private val say: (String?) -> Unit) {
    private fun act(block: suspend () -> Unit) {
        // In the app's scope: the menu that asked is gone by now.
        state.scope.launch {
            try { block() } catch (e: CancellationException) { throw e } catch (e: Exception) { say(e.message) }
        }
    }

    fun open(i: Item) = nav.push(Route.Detail(i.id, i))
    fun open(t: TitleView) {
        val i = t.item
        when {
            i != null -> open(i)
            state.canStream -> nav.push(Route.StreamTitle(t.tmdbId, t.mediaType, t.title, t))
            else -> say("${t.title} isn’t on this server")
        }
    }

    /** Plays a title whatever it is: a movie, a show's next episode, or one the server only has the listing of, which is added first. */
    suspend fun play(t: TitleView) {
        t.item?.let { return play(it) }
        if (!state.canStream) return
        try {
            state.api?.addStreamTitle(t.tmdbId, t.mediaType)?.let { play(it) }
        } catch (e: CancellationException) { throw e } catch (e: Exception) { say(e.message) }
    }

    fun playNext(i: Item, show: String?) = nav.play(i.playTarget(show))

    suspend fun play(i: Item) {
        if (i.isPlayable) return nav.play(i.playTarget())
        try {
            val next = state.api?.item(i.id)?.nextEpisode ?: return say("There’s no episode to play yet")
            nav.play(next.playTarget(i.title))
        } catch (e: CancellationException) { throw e } catch (e: Exception) { say(e.message) }
    }

    fun watched(i: Item, on: Boolean) = act {
        state.api?.setWatched(i.id, on)
        say(if (on) "Marked as watched" else "Marked as unwatched")
        state.refreshTick++
    }

    fun watchlist(i: Item, on: Boolean) = act {
        state.api?.setWatchlist(i.id, on)
        say(if (on) "Added to your watchlist" else "Removed from your watchlist")
        state.refreshTick++
    }

    fun watchlist(t: TitleView) = act {
        val api = state.api ?: return@act
        val i = t.item ?: api.addStreamTitle(t.tmdbId, t.mediaType)
        api.setWatchlist(i.id, true)
        say("Added to your watchlist")
        state.refreshTick++
    }

    fun download(i: Item, show: Item? = null, fileId: String? = null) {
        state.downloads.add(i, show, fileId, state.server?.name.orEmpty())
        say("Downloading ${if (i.kind == "episode") i.episodeLabel else i.title}")
    }

    /** Asks the server to look for more versions. The title's page shows them as they come. */
    fun findVersions(i: Item) = act {
        state.api?.findVersions(i.id)
        say("Looking for new versions of ${i.showTitle ?: i.title}…")
        state.refreshTick++
    }

    fun stopContinuing(i: Item) = act {
        try {
            state.api?.hideFromContinue(i.id)
            say("Removed from Continue Watching")
            state.refreshTick++
        } catch (e: WrenTVException) {
            if (e.status == 404 || e.status == 405) say("Your Wren TV server needs an update for this") else throw e
        }
    }
}
