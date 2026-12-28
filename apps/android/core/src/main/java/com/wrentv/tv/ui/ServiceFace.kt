package com.wrentv.tv.ui

import android.content.Context
import android.graphics.Bitmap
import android.util.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil3.SingletonImageLoader
import coil3.request.ImageRequest
import coil3.request.SuccessResult
import coil3.request.allowHardware
import coil3.toBitmap
import com.wrentv.tv.data.hexColor
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlin.math.abs

/**
 * A streaming service's tile: its own artwork on one solid field of its
 * color, edge to edge. [height] is the tile's, which the artwork is sized from.
 */
@Composable
fun ServiceFace(name: String, color: String?, logo: String?, height: Dp, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    var art by remember(logo) { mutableStateOf(logo?.let { ServiceArt.made.get(it) }) }
    LaunchedEffect(logo) { if (logo != null && art == null) art = ServiceArt.load(context, logo, name) }
    val k = height / 112.dp
    val a = art
    Box(modifier.fillMaxSize().clipToBounds().background(a?.solid ?: hexColor(color) ?: Color(0.23f, 0.21f, 0.25f)), contentAlignment = Alignment.Center) {
        if (a == null) {
            Words(name, (16 * k).sp, Modifier.padding(12.dp * k), heading = true, color = Color.White.copy(alpha = 0.9f), lines = 2, align = TextAlign.Center)
            return@Box
        }
        if (a.edges != null) Row(Modifier.fillMaxSize()) {
            Box(Modifier.weight(1f).fillMaxHeight().background(Brush.verticalGradient(a.edges.first)))
            Box(Modifier.weight(1f).fillMaxHeight().background(Brush.verticalGradient(a.edges.second)))
        }
        val fade = if (a.edges == null) Modifier else Modifier.graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }.drawWithContent {
            drawContent()
            drawRect(Brush.horizontalGradient(0.03f to Color.Transparent, 0.14f to Color.Black, 0.86f to Color.Black, 0.97f to Color.Transparent), blendMode = BlendMode.DstIn)
        }
        Image(a.image, name, Modifier.requiredSize((if (a.edges == null) 136.dp else 128.dp) * k).then(fade))
    }
}

/**
 * A service's logo made ready for its tile. The images are app icons: a mark
 * on white is lifted off to sit on the brand's color, a few others are lifted
 * off their own background, and the rest have their edges carried out to the
 * tile's.
 */
private class ServiceArt(val image: ImageBitmap, val solid: Color?, val edges: Pair<List<Color>, List<Color>>?) {
    /** The tile's color, how the mark is told from its background, and whether it keeps its colors. */
    private class Lift(val field: Color, val floor: Float, val gain: Float, val keep: Boolean)

    companion object {
        val made = LruCache<String, ServiceArt>(60)

        // Icons whose own background wouldn't carry to the tile's edges.
        private val lifted = run {
            val apple = Lift(Color(0.086f, 0.086f, 0.086f), 75f, 2.4f, true)
            val peacock = Lift(Color(0.122f, 0.11f, 0.114f), 75f, 2.4f, true)
            mapOf("Hulu" to Lift(Color(0.071f, 0.604f, 0.341f), 175f, 3.4f, false), "Disney+" to Lift(Color(0.027f, 0.353f, 0.439f), 120f, 2f, false),
                "Apple TV+" to apple, "Apple TV" to apple, "Peacock" to peacock, "Peacock Premium" to peacock)
        }

        suspend fun load(context: Context, url: String, name: String): ServiceArt? {
            val request = ImageRequest.Builder(context).data(url).size(N, N).allowHardware(false).build()
            val image = (SingletonImageLoader.get(context).execute(request) as? SuccessResult)?.image ?: return null
            return withContext(Dispatchers.Default) { runCatching { make(image.toBitmap(), name) }.getOrNull() }?.also { made.put(url, it) }
        }

        private const val N = 300

        private fun make(source: Bitmap, name: String): ServiceArt {
            val flat = Bitmap.createBitmap(N, N, Bitmap.Config.ARGB_8888)
            android.graphics.Canvas(flat).apply {
                drawColor(android.graphics.Color.WHITE)
                drawBitmap(source, null, android.graphics.Rect(0, 0, N, N), android.graphics.Paint(android.graphics.Paint.FILTER_BITMAP_FLAG))
            }
            val px = IntArray(N * N)
            flat.getPixels(px, 0, N, 0, 0, N, N)
            fun r(p: Int) = p shr 16 and 0xFF
            fun g(p: Int) = p shr 8 and 0xFF
            fun b(p: Int) = p and 0xFF
            fun low(p: Int) = minOf(r(p), g(p), b(p))
            fun high(p: Int) = maxOf(r(p), g(p), b(p))
            fun at(x: Float, y: Float) = px[(y * (N - 1)).toInt() * N + (x * (N - 1)).toInt()]
            fun lift(keep: Boolean, alpha: (Int, Int, Int) -> Float): ImageBitmap {
                val out = IntArray(N * N) { i ->
                    val a = alpha(i % N, i / N, px[i]).coerceIn(0f, 255f).toInt()
                    (a shl 24) or (if (keep) px[i] and 0xFFFFFF else 0xFFFFFF)
                }
                return Bitmap.createBitmap(out, N, N, Bitmap.Config.ARGB_8888).asImageBitmap()
            }
            val ys = listOf(0.1f, 0.5f, 0.88f)
            val left = ys.map { at(0.08f, it) }
            val right = ys.map { at(0.92f, it) }
            if (low(left[1]) >= 240 && low(right[1]) >= 240) return ServiceArt(lift(false) { _, _, p -> (248 - low(p)) * 1.7f }, null, null)
            lifted[name]?.let { l ->
                return ServiceArt(lift(l.keep) { x, y, p ->
                    val u = x.toFloat() / N
                    val v = y.toFloat() / N
                    // Past the icon's rounded corners is white, not the mark.
                    if (u !in 0.07f..0.95f || v !in 0.1f..0.9f || abs(2 * u - 1) * abs(2 * v - 1) >= 0.55f) 0f
                    else ((if (l.keep) high(p) else low(p)) - l.floor) * l.gain
                }, l.field, null)
            }
            return ServiceArt(flat.asImageBitmap(), null, left.map { Color(it) } to right.map { Color(it) })
        }
    }
}
