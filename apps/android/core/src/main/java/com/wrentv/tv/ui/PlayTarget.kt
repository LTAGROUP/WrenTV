package com.wrentv.tv.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.setValue
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.ItemDetail

/** What the player opens. */
data class PlayTarget(
    val itemId: String,
    val title: String,
    val subtitle: String? = null,
    val fromStart: Boolean = false,
    /** A specific version (file) to play; null lets the server choose, going on with the one it remembers. "auto" has it choose afresh. */
    val fileId: String? = null,
    /** A downloaded copy on this TV, played without the server. */
    val localFile: String? = null,
    val localPosition: Double? = null,
)

fun Item.playTarget(showTitle: String? = null, fromStart: Boolean = false, fileId: String? = null) = PlayTarget(
    itemId = id,
    title = if (kind == "episode") showTitle ?: this.showTitle ?: title else title,
    subtitle = if (kind == "episode") "$episodeLabel — $title" else null,
    fromStart = fromStart,
    fileId = fileId,
)

/** Which version a title's page has picked: the one it was last watched with here, until the viewer picks. */
class VersionPick(chosen: String? = null, private var byHand: Boolean = false) {
    /** Null lets the server pick the best fit. */
    var id by mutableStateOf(chosen)
        private set

    fun pick(v: String?) {
        id = v
        byHand = true
    }

    /** The page's title, loaded or loaded again. */
    fun loaded(d: ItemDetail?) {
        if (d == null) return
        if (!byHand) id = d.pickedFileId
        if (id != null && d.files.orEmpty().none { it.id == id }) id = null
    }

    /** The file to ask for. Going back to Auto says so, or the server would go on with the one it remembers. */
    fun toPlay(d: ItemDetail?): String? {
        val f = id ?: if (byHand && d?.pickedFileId != null) "auto" else null
        // The server remembers it from here.
        byHand = false
        return f
    }

    companion object {
        val Saver = listSaver<VersionPick, Any?>({ listOf(it.id, it.byHand) }, { VersionPick(it[0] as String?, it[1] as Boolean) })
    }
}
