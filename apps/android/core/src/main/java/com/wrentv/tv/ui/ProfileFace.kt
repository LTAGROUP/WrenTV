package com.wrentv.tv.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.wrentv.tv.data.AppState
import com.wrentv.tv.data.Monster
import com.wrentv.tv.data.Monsters
import com.wrentv.tv.data.Profile
import com.wrentv.tv.data.hexColor
import com.wrentv.tv.data.profile
import com.wrentv.tv.data.viewerName
import kotlinx.coroutines.delay
import kotlin.random.Random

/** The color behind a profile's monster. */
fun faceColor(avatar: String, color: String?): Color = hexColor(color) ?: Monsters.named(avatar)?.color ?: Wren.ember

/** Motion turned off in the system's settings. */
@Composable
fun stillMotion(): Boolean {
    val context = androidx.compose.ui.platform.LocalContext.current
    return remember { android.provider.Settings.Global.getFloat(context.contentResolver, android.provider.Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f }
}

/**
 * A profile's monster in its circle. The first letter of [name] stands in for
 * a monster this app doesn't have. It [blinks] now and then, where it's big
 * enough to see.
 */
@Composable
fun ProfileFace(avatar: String, color: String?, name: String, size: Dp, modifier: Modifier = Modifier, blinks: Boolean = false) {
    val still = stillMotion()
    var closed by remember { mutableStateOf(false) }
    if (blinks && !still) LaunchedEffect(Unit) {
        while (true) {
            delay(Random.nextLong(2_400, 6_000))
            closed = true
            delay(130)
            closed = false
        }
    }
    val monster = Monsters.named(avatar)
    Box(modifier.size(size).clip(CircleShape).background(faceColor(avatar, color)), contentAlignment = Alignment.Center) {
        if (monster != null) Canvas(Modifier.size(size)) { monster(monster, closed) }
        else Words(name.firstOrNull()?.uppercase() ?: "?", (size.value * 0.44f).sp, heading = true, color = Color.White)
    }
}

@Composable
fun ProfileFace(p: Profile, size: Dp, modifier: Modifier = Modifier, blinks: Boolean = false) = ProfileFace(p.avatar, p.color, p.name, size, modifier, blinks)

private fun DrawScope.monster(m: Monster, closed: Boolean) {
    scale(size.width / 200, size.height / 200, Offset.Zero) {
        for (s in m.shapes) {
            val eye = if (closed) m.eyes.getOrNull(s.eye) else null
            scale(1f, if (eye != null) 0.1f else 1f, eye ?: Offset.Zero) {
                s.fill?.let { drawPath(s.path, it) }
                s.stroke?.let { drawPath(s.path, it, style = Stroke(s.width, cap = StrokeCap.Round, join = StrokeJoin.Round)) }
            }
        }
    }
}

/** Whoever is watching: their monster, or their initial on a server that has no profiles. */
@Composable
fun ViewerFace(state: AppState, size: Dp, modifier: Modifier = Modifier) {
    val p = state.profile
    if (p != null) ProfileFace(p, size, modifier) else ProfileFace("", null, state.viewerName, size, modifier)
}

/** Something small on a face's corner: a lock, or a pencil. */
@Composable
fun FaceBadge(icon: ImageVector, size: Dp, modifier: Modifier = Modifier, ground: Color = Wren.background) {
    Box(modifier.size(size * 1.24f).background(ground, CircleShape).padding(size * 0.12f).background(Wren.raisedHigh, CircleShape), contentAlignment = Alignment.Center) {
        Symbol(icon, size * 0.56f)
    }
}

/** The dashed circle that adds someone. */
@Composable
fun AddFace(size: Dp, modifier: Modifier = Modifier) {
    Box(modifier.size(size).background(Color.White.copy(alpha = 0.04f), CircleShape).drawBehind {
        val w = (if (size > 80.dp) 2.5.dp else 2.dp).toPx()
        drawCircle(Color.White.copy(alpha = 0.24f), (this.size.width - w) / 2,
            style = Stroke(w, pathEffect = PathEffect.dashPathEffect(floatArrayOf(this.size.width * 0.07f, this.size.width * 0.055f))))
    }, contentAlignment = Alignment.Center) { Symbol(Icons.Rounded.Add, size * 0.38f, Wren.secondary) }
}
