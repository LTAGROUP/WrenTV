package com.wrentv.phone.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.MoreHoriz
import androidx.compose.material.icons.rounded.Pause
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Replay
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.compose.AsyncImage
import com.wrentv.tv.data.OfflineItem
import com.wrentv.tv.ui.Press
import com.wrentv.tv.ui.Symbol
import com.wrentv.tv.ui.Words
import com.wrentv.tv.ui.formatBytes

/** Movies and episodes saved on this device; they play without a connection. */
@Composable
fun DownloadsScreen() {
    val state = LocalAppState.current
    val dl = state.downloads
    val used = dl.usedBytes
    var removing by remember { mutableStateOf<OfflineItem?>(null) }
    Page("Downloads", if (used > 0) "${formatBytes(used)} on this device" else null) {
        val (shows, films) = dl.items.partition { it.isEpisode }
        if (dl.items.isEmpty()) EmptyState(Icons.Rounded.Download, "No downloads", "Use Download on a movie, episode or season to watch it without a connection.")
        else SettingsList {
            if (films.isNotEmpty()) item("films") { RowCard(title = "Movies") { films.sortedByDescending { it.addedAt }.forEachIndexed { i, x -> DownloadRow(x, i > 0) { removing = x } } } }
            shows.groupBy { it.displayTitle }.toSortedMap(String.CASE_INSENSITIVE_ORDER).forEach { (show, list) ->
                item("show:$show") { RowCard(title = show) { list.sortedWith(compareBy({ it.seasonNumber }, { it.episodeNumber })).forEachIndexed { i, x -> DownloadRow(x, i > 0) { removing = x } } } }
            }
        }
    }
    removing?.let { x -> RemoveDownload(x) { removing = null } }
}

@Composable
private fun DownloadRow(x: OfflineItem, line: Boolean, remove: () -> Unit) {
    val state = LocalAppState.current
    val nav = LocalNavigator.current
    val dl = state.downloads
    val file = dl.localFile(x)
    val wide = x.isEpisode
    if (line) RowLine(if (wide) 134.dp else 76.dp)
    Row(
        Modifier.fillMaxWidth().clickable(enabled = file != null, onClickLabel = "Play") { nav.playDownload(file, x) }.padding(start = 16.dp, end = 6.dp, top = 10.dp, bottom = 10.dp),
        horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(if (wide) 104.dp else 46.dp, if (wide) 59.dp else 69.dp).clip(RoundedCornerShape(7.dp)).background(Wren.surfaceHigh)) {
            val poster = dl.posterFile(x)
            if (poster != null) AsyncImage(poster, null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop) else RemoteImage(state.api?.imageUrl(x.posterPath, "w300"), Modifier.fillMaxSize())
            if (x.duration > 0 && x.position > 0) ProgressStrip(x.position / x.duration)
        }
        Column(Modifier.weight(1f)) {
            Words(if (wide) x.subtitle ?: x.displayTitle else x.displayTitle, 15.5.sp, weight = FontWeight.Medium, lines = 2)
            val size = if (x.size > 0) formatBytes(x.size) else null
            val status = when (x.status) {
                // The label of a version ends in its size already.
                OfflineItem.Status.DONE -> x.label?.takeIf { " MB" in it || " GB" in it } ?: listOfNotNull(size, x.label).joinToString(" · ")
                OfflineItem.Status.WAITING -> "Waiting"
                OfflineItem.Status.PREPARING -> "Preparing…"
                OfflineItem.Status.DOWNLOADING -> if (size != null) "${formatBytes(x.received)} of $size" else "Downloading…"
                OfflineItem.Status.PAUSED -> "Paused"
                OfflineItem.Status.FAILED -> x.message ?: "Failed"
            }
            Words(status.replaceFirstChar { it.uppercase() }, 13.sp, color = if (x.status == OfflineItem.Status.FAILED) Wren.bad else Wren.secondary, lines = 2)
            if (x.status == OfflineItem.Status.DOWNLOADING || x.status == OfflineItem.Status.PAUSED) Box(Modifier.padding(top = 6.dp).fillMaxWidth().height(3.dp).background(Wren.cream.copy(alpha = 0.16f), CircleShape)) {
                Box(Modifier.fillMaxWidth(x.fraction.coerceIn(0f, 1f)).height(3.dp).background(Wren.ember, CircleShape))
            }
        }
        when (x.status) {
            OfflineItem.Status.DONE -> Press({ nav.playDownload(file, x) }, enabled = file != null, label = "Play", ring = false) { Box(Modifier.size(38.dp).background(Wren.cream, CircleShape), contentAlignment = Alignment.Center) { Symbol(Icons.Rounded.PlayArrow, 23.dp, Wren.ink) } }
            OfflineItem.Status.PAUSED -> RoundButton(Icons.Rounded.Download, "Resume", { dl.resume(x.id) }, size = 38.dp)
            OfflineItem.Status.FAILED -> RoundButton(Icons.Rounded.Refresh, "Try again", { dl.resume(x.id) }, size = 38.dp)
            else -> RoundButton(Icons.Rounded.Pause, "Pause", { dl.pause(x.id) }, size = 38.dp)
        }
        MenuButton(230.dp, Modifier.padding(start = 0.dp), menu = {
            if (file != null) {
                MenuRow("Play", { nav.playDownload(file, x) }, icon = Icons.Rounded.PlayArrow)
                if (x.position > 0) MenuRow("Start over", { nav.playDownload(file, x, fromStart = true) }, icon = Icons.Rounded.Replay)
            }
            MenuRow("Remove download", remove, icon = Icons.Rounded.DeleteOutline, danger = true)
        }) { open -> RoundButton(Icons.Rounded.MoreHoriz, "More", open, size = 38.dp, filled = false) }
    }
}
