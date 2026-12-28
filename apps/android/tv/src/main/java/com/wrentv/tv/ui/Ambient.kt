package com.wrentv.tv.ui

import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.blur
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.unit.dp
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import coil3.SingletonImageLoader
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import com.wrentv.tv.ui.screens.HeroEntry

/**
 * The focused title's artwork, shown behind Home, Collections and library
 * pages like Plex's cinematic backdrop. Cards report their backdrop when
 * they take focus; the page shows it for the route it came from.
 */
class AmbientState {
    var route by mutableStateOf<String?>(null)
        private set
    var path by mutableStateOf<String?>(null)
        private set

    /** The focused title, for a cinematic page's hero. Unlike the art, it changes at once. */
    var entry by mutableStateOf<HeroEntry?>(null)
        private set

    /** An image the page takes only its colour from, while no title's art is showing. */
    var wash by mutableStateOf<String?>(null)
        private set

    /** A page of posters keeps its faint wash: bright art behind it would drown the names under them. */
    var quiet = false

    fun show(route: String, backdrop: String?, entry: HeroEntry? = null) {
        if (quiet) return
        if (route != this.route) wash = null
        if (entry != null) {
            this.route = route
            this.entry = entry
        }
        if (backdrop.isNullOrEmpty()) return
        this.route = route
        path = backdrop
    }

    /** No artwork: just a soft colour taken from [wash], for a page's own top. */
    fun clear(route: String, entry: HeroEntry?, wash: String?) {
        this.route = route
        this.entry = entry
        this.wash = wash
        path = null
    }
}

val LocalAmbient = staticCompositionLocalOf { AmbientState() }

/** Makes a card's backdrop the page's while it has focus. */
@Composable
fun Modifier.ambient(backdrop: String?, entry: (() -> HeroEntry)? = null): Modifier {
    val ambient = LocalAmbient.current
    val route = LocalRouteKey.current
    return onFocusChanged { if (it.hasFocus) ambient.show(route, backdrop, entry?.invoke()) }
}

/**
 * The artwork behind a page: edge to edge along the top, fading into the
 * page below and behind the words on the left. A page without a hero has a
 * faint blurred wash instead.
 */
@Composable
fun AmbientBackdrop(routeKey: String) {
    val ambient = LocalAmbient.current
    val api = LocalAppState.current.api
    val context = LocalContext.current
    var shown by remember(routeKey) { mutableStateOf<String?>(null) }
    // Skimming along a row shouldn't flash every poster's art.
    LaunchedEffect(routeKey) {
        snapshotFlow { if (ambient.route == routeKey) ambient.path else null }.collectLatest {
            if (it != null) {
                // Start fetching now, so the art is ready when the pause ends.
                api?.imageUrl(it, "w1280")?.let { u -> SingletonImageLoader.get(context).enqueue(ImageRequest.Builder(context).data(u).build()) }
                if (shown != null) delay(260)
            }
            shown = it
        }
    }
    val url = shown?.let { api?.imageUrl(it, "w1280") }
    val wash = ambient.wash.takeIf { ambient.route == routeKey && url == null }?.let { api?.imageUrl(it, "w300") }
    Box(Modifier.fillMaxSize()) {
        Crossfade(url, animationSpec = tween(700), label = "backdrop") { u ->
            if (u == null) return@Crossfade
            Box(Modifier.fillMaxWidth().fillMaxHeight(0.8f)) {
                AsyncImage(model = u, contentDescription = null, contentScale = ContentScale.Crop, alignment = Alignment.TopCenter, modifier = Modifier.fillMaxSize())
                HeroScrim(Modifier.fillMaxSize())
            }
        }
        Crossfade(wash, animationSpec = tween(400), label = "wash") { u ->
            if (u == null) return@Crossfade
            AsyncImage(
                model = u, contentDescription = null, contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxWidth().fillMaxHeight(0.62f).alpha(0.3f).blur(26.dp)
                    .graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }
                    .drawWithContent {
                        drawContent()
                        drawRect(Brush.verticalGradient(listOf(Color.Black, Color.Transparent)), blendMode = BlendMode.DstIn)
                    },
            )
        }
    }
}

/** The faint wash behind a page that has no hero, from a title on it. */
@Composable
fun HeaderArt(path: String?) {
    val ambient = LocalAmbient.current
    val route = LocalRouteKey.current
    LaunchedEffect(path) { ambient.clear(route, null, path) }
}

/** Fades artwork into the page: below, and behind the words on the left. */
@Composable
fun HeroScrim(modifier: Modifier = Modifier) {
    val bg = Wren.background
    Box(modifier
        .background(Brush.verticalGradient(0.3f to bg.copy(alpha = 0f), 0.55f to bg.copy(alpha = 0.35f), 0.8f to bg.copy(alpha = 0.78f), 0.985f to bg))
        .background(Brush.horizontalGradient(0f to bg.copy(alpha = 0.8f), 0.28f to bg.copy(alpha = 0.5f), 0.58f to bg.copy(alpha = 0f))))
}
