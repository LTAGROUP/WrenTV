package com.wrentv.tv.player

import kotlin.math.abs
import kotlin.math.roundToInt

/** How far the viewer has moved the subtitles that are on, in seconds: later, or earlier below zero. It lasts until others are turned on. */
object SubtitleShift {
    fun moved(shift: Double, by: Double) = (((shift + by) * 10).roundToInt() / 10.0).coerceIn(-300.0, 300.0)

    fun name(shift: Double) = if (shift == 0.0) "As they are" else "%.1f s %s".format(abs(shift), if (shift < 0) "earlier" else "later")
}
