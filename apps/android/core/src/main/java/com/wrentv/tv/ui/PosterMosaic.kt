package com.wrentv.tv.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.layout.ContentScale
import coil3.compose.AsyncImage

/** Four posters from a list, dimmed, behind the words on the card that opens it. */
@Composable
fun PosterMosaic(urls: List<String>, modifier: Modifier = Modifier) {
    if (urls.isEmpty()) return
    Box(modifier) {
        if (urls.size < 4) AsyncImage(urls.first(), null, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
        else Column(Modifier.fillMaxSize()) {
            urls.take(4).chunked(2).forEach { two ->
                Row(Modifier.fillMaxWidth().weight(1f)) { two.forEach { AsyncImage(it, null, Modifier.weight(1f).fillMaxHeight(), contentScale = ContentScale.Crop) } }
            }
        }
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(listOf(Wren.background.copy(alpha = 0.58f), Wren.background.copy(alpha = 0.8f)))))
    }
}
