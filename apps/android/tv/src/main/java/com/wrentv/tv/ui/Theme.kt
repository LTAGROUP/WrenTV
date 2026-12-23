package com.wrentv.tv.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Typography
import androidx.tv.material3.darkColorScheme

/** The Wren palette, from design/tokens.json. */
object Wren {
    val ember = Color(Tokens.ember)
    val ink = Color(Tokens.ink)
    val cream = Color(Tokens.text)
    val background = Color(Tokens.background)
    val surface = Color(Tokens.panel)
    val surfaceHigh = Color(Tokens.raised)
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

private val type = Typography(
    displayLarge = TextStyle(fontFamily = Figtree, fontSize = 54.sp, fontWeight = FontWeight.Bold, lineHeight = 60.sp),
    displayMedium = TextStyle(fontFamily = Figtree, fontSize = 44.sp, fontWeight = FontWeight.Bold, lineHeight = 50.sp),
    displaySmall = TextStyle(fontFamily = Figtree, fontSize = 34.sp, fontWeight = FontWeight.Bold, lineHeight = 40.sp),
    headlineLarge = TextStyle(fontFamily = Figtree, fontSize = 30.sp, fontWeight = FontWeight.SemiBold, lineHeight = 36.sp),
    headlineMedium = TextStyle(fontFamily = Figtree, fontSize = 26.sp, fontWeight = FontWeight.SemiBold, lineHeight = 32.sp),
    headlineSmall = TextStyle(fontFamily = Figtree, fontSize = 22.sp, fontWeight = FontWeight.SemiBold, lineHeight = 28.sp),
    titleLarge = TextStyle(fontFamily = Figtree, fontSize = 20.sp, fontWeight = FontWeight.SemiBold, lineHeight = 26.sp),
    titleMedium = TextStyle(fontSize = 17.sp, fontWeight = FontWeight.Medium, lineHeight = 22.sp),
    titleSmall = TextStyle(fontSize = 15.sp, fontWeight = FontWeight.Medium, lineHeight = 20.sp),
    bodyLarge = TextStyle(fontSize = 17.sp, lineHeight = 25.sp),
    bodyMedium = TextStyle(fontSize = 15.sp, lineHeight = 21.sp),
    bodySmall = TextStyle(fontSize = 13.sp, lineHeight = 18.sp),
    labelLarge = TextStyle(fontSize = 15.sp, fontWeight = FontWeight.SemiBold, lineHeight = 20.sp),
    labelMedium = TextStyle(fontSize = 13.sp, fontWeight = FontWeight.SemiBold, lineHeight = 18.sp),
    labelSmall = TextStyle(fontSize = 11.sp, fontWeight = FontWeight.Bold, lineHeight = 14.sp, letterSpacing = 0.6.sp),
)

@Composable
fun WrenTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = darkColorScheme(
            primary = Wren.cream,
            onPrimary = Color.Black,
            secondary = Wren.ember,
            background = Wren.background,
            surface = Wren.surface,
            onSurface = Wren.text,
            onBackground = Wren.text,
            surfaceVariant = Wren.surfaceHigh,
            onSurfaceVariant = Wren.secondary,
            border = Wren.line,
            error = Wren.bad,
        ),
        typography = type,
    ) {
        // Text outside a Surface would otherwise default to black.
        CompositionLocalProvider(androidx.tv.material3.LocalContentColor provides Wren.text, content = content)
    }
}
