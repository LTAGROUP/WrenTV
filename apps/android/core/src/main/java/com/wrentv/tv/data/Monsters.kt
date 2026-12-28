package com.wrentv.tv.data

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.vector.PathParser
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.float
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonPrimitive

/** A profile's face, drawn on a 200 × 200 square. The drawings come from design/monsters.js. */
class Monster(val id: String, val name: String, val line: String, val color: Color, val shapes: List<Shape>, val eyes: List<Offset>) {
    /** [eye] is the eye it's part of, or -1: those close when it blinks. */
    class Shape(val path: Path, val fill: Color?, val stroke: Color?, val width: Float, val eye: Int)
}

object Monsters {
    const val EGG = "egg"

    var all by mutableStateOf<List<Monster>>(emptyList())
        private set
    private var byId = emptyMap<String, Monster>()

    fun named(id: String): Monster? = if (all.isEmpty()) null else byId[id]

    @Serializable
    private data class Drawing(val id: String, val name: String, val line: String, val color: String, val shapes: List<JsonArray>, val eyes: List<List<Float>>)

    /** Reads the drawings, away from the main thread. */
    fun read(context: Context): List<Monster> {
        val text = context.resources.openRawResource(com.wrentv.core.R.raw.monsters).bufferedReader().use { it.readText() }
        return json.decodeFromString<List<Drawing>>(text).map { d ->
            Monster(d.id, d.name, d.line, hexColor(d.color) ?: Color.Gray, d.shapes.map { s ->
                fun str(i: Int) = s[i].jsonPrimitive.content
                Monster.Shape(PathParser().parsePathString(str(0)).toPath(), hexColor(str(1)), hexColor(str(2)), s[3].jsonPrimitive.float, s[4].jsonPrimitive.int)
            }, d.eyes.map { Offset(it[0], it[1]) })
        }
    }

    fun use(list: List<Monster>) {
        byId = list.associateBy { it.id }
        all = list
    }
}

/** "#RRGGBB", or "#RRGGBBAA" where it's see-through. */
fun hexColor(hex: String?): Color? {
    if (hex == null || !hex.startsWith("#") || (hex.length != 7 && hex.length != 9)) return null
    val n = hex.drop(1).toLongOrNull(16) ?: return null
    return if (hex.length == 7) Color(0xFF000000 or n) else Color((n and 0xFF shl 24) or (n shr 8))
}
