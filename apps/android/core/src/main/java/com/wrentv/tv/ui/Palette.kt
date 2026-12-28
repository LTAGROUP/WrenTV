package com.wrentv.tv.ui

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight

/** The Wren palette, from design/tokens.json. */
object Wren {
    val ember = Color(Tokens.ember)
    val ink = Color(Tokens.ink)
    val cream = Color(Tokens.text)
    val background = Color(Tokens.background)
    val surface = Color(Tokens.panel)
    val surfaceHigh = Color(Tokens.raised)
    val raisedHigh = Color(Tokens.raisedHigh)
    val emberText = Color(Tokens.emberText)
    val warn = Color(Tokens.warn)
    val line = Color(0x1FFFFFFF)
    val text = Color(Tokens.text)
    val secondary = Color(Tokens.muted)
    val tertiary = Color(Tokens.faint)
    val glass = Color(0x33FFFFFF)
    val good = Color(Tokens.good)
    val bad = Color(Tokens.bad)
    val live = Color(Tokens.live)
    val star = Color(Tokens.star)
}

/** Figtree, for titles and headings; body text keeps the system's font. */
val Figtree = FontFamily(
    Font(com.wrentv.core.R.font.figtree_semibold, FontWeight.SemiBold),
    Font(com.wrentv.core.R.font.figtree_bold, FontWeight.Bold),
)
