package com.wrentv.tv.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.focusable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Check
import androidx.compose.material.icons.rounded.DownloadForOffline
import androidx.compose.material.icons.rounded.KeyboardArrowDown
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.Item
import com.wrentv.tv.data.UpcomingEpisode
import com.wrentv.tv.data.comingDay

/** The season showing: pressing its name opens the list. */
@Composable
fun SeasonName(title: String, onClick: () -> Unit, modifier: Modifier = Modifier) {
    Press(onClick, modifier, RoundedCornerShape(10.dp), ring = false) { focused ->
        Row(Modifier.background(if (focused) Wren.cream else Color.Transparent, RoundedCornerShape(10.dp)).padding(start = 9.dp, end = 5.dp, top = 3.dp, bottom = 3.dp), verticalAlignment = Alignment.CenterVertically) {
            Words(title, 21.sp, heading = true, color = if (focused) Wren.ink else Wren.cream, lines = 1)
            Symbol(Icons.Rounded.KeyboardArrowDown, 24.dp, if (focused) Wren.ink else Wren.secondary)
        }
    }
}

/** An episode; [tag] names the one that's next or playing. [compact] goes without its description, for the player. */
@Composable
fun EpisodeCard(e: Item, onClick: () -> Unit, modifier: Modifier = Modifier, width: Dp = 236.dp, tag: String? = null, compact: Boolean = false, onLongClick: (() -> Unit)? = null) {
    val state = LocalAppState.current
    var focused by remember { mutableStateOf(false) }
    Column(Modifier.width(width)) {
        ArtCard(onClick, modifier.width(width).aspectRatio(16f / 9f).onFocusChanged { focused = it.hasFocus }, onLongClick) {
            RemoteImage(state.api?.imageUrl(e.stillPath ?: e.backdropPath, "w500"), Modifier.fillMaxSize().alpha(if (e.isWatched && tag == null) 0.6f else 1f))
            if (tag != null) {
                if (!focused) Box(Modifier.fillMaxSize().border(BorderStroke(2.dp, Wren.ember), RoundedCornerShape(10.dp)))
                CardTag(tag, Modifier.padding(8.dp))
            }
            if (e.isWatched) WatchedTick(Modifier.align(Alignment.TopEnd).padding(8.dp))
            e.progress?.takeIf { it.position > 0 && !it.watched }?.let { ProgressStrip(it.fraction, Modifier.align(Alignment.BottomCenter)) }
        }
        Column(Modifier.padding(top = 8.dp).alpha(if (focused) 1f else 0.85f)) {
            Words("${e.episodeNumber}. ${e.title}", 14.5.sp, weight = FontWeight.Medium, lines = 1)
            Row(horizontalArrangement = Arrangement.spacedBy(5.dp), verticalAlignment = Alignment.CenterVertically) {
                val left = e.progress?.takeIf { e.inProgress }?.let(::timeLeft)
                (left ?: e.runtimeMin?.takeIf { it > 0 }?.let { "$it min" })?.let { Words(it, 13.sp, color = Wren.secondary, lines = 1) }
                if (state.downloads.item(e.id) != null) Symbol(Icons.Rounded.DownloadForOffline, 15.dp, Wren.secondary)
            }
            if (!compact) e.overview?.takeIf { it.isNotEmpty() }?.let { Words(it, 13.sp, Modifier.padding(top = 4.dp), color = Wren.secondary, lines = 2) }
        }
    }
}

/** An episode that hasn't aired. It can be moved onto, but there's nothing to play. */
@Composable
fun UpcomingCard(e: UpcomingEpisode, modifier: Modifier = Modifier, width: Dp = 236.dp) {
    val state = LocalAppState.current
    var focused by remember { mutableStateOf(false) }
    Column(modifier.width(width).onFocusChanged { focused = it.isFocused }.focusable().alpha(if (focused) 0.95f else 0.65f)) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(RoundedCornerShape(10.dp)).then(if (focused) Modifier.border(3.dp, Wren.cream, RoundedCornerShape(10.dp)) else Modifier)) {
            RemoteImage(state.api?.imageUrl(e.stillPath, "w500"), Modifier.fillMaxSize())
            CardTag(comingDay(e.airDate) ?: "Coming soon", Modifier.padding(8.dp), quiet = true)
        }
        Words("${e.episodeNumber}. ${e.title.ifEmpty { "Episode ${e.episodeNumber}" }}", 14.5.sp, Modifier.padding(top = 8.dp), weight = FontWeight.Medium, lines = 1)
        Words("Coming soon", 13.sp, color = Wren.emberText)
    }
}

/** A word on a card's artwork. */
@Composable
fun CardTag(text: String, modifier: Modifier = Modifier, quiet: Boolean = false) {
    Words(text, 11.5.sp, modifier.background(if (quiet) Wren.background.copy(alpha = 0.8f) else Wren.ember, RoundedCornerShape(6.dp)).padding(horizontal = 7.dp, vertical = 2.dp), weight = FontWeight.Bold, color = Color.White, lines = 1)
}

@Composable
fun WatchedTick(modifier: Modifier = Modifier) {
    Box(modifier.size(22.dp).background(Wren.ember, CircleShape), contentAlignment = Alignment.Center) { Symbol(Icons.Rounded.Check, 15.dp, Color.White) }
}
