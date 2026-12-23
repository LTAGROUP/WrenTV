package com.wrentv.phone.ui

import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import com.wrentv.tv.ui.Tokens

/** The Wren palette, from design/tokens.json. */
object Wren {
    val ember = Color(Tokens.ember)
    val background = Color(Tokens.background)
    val surface = Color(Tokens.panel)
    val surfaceHigh = Color(Tokens.raised)
    val line = Color(Tokens.line)
    val cream = Color(Tokens.text)
    val ink = Color(Tokens.ink)
    val text = Color(Tokens.text)
    val secondary = Color(Tokens.muted)
    val good = Color(Tokens.good)
    val warn = Color(Tokens.warn)
    val bad = Color(Tokens.bad)
    val live = Color(Tokens.live)
    val star = Color(Tokens.star)
}

/** Figtree, for titles and headings; body text keeps the system's font. */
val Figtree = FontFamily(
    Font(com.wrentv.core.R.font.figtree_semibold, FontWeight.SemiBold),
    Font(com.wrentv.core.R.font.figtree_bold, FontWeight.Bold),
)

private val type = Typography().run {
    fun TextStyle.heading() = copy(fontFamily = Figtree, fontWeight = FontWeight.Bold)
    copy(
        displayLarge = displayLarge.heading(), displayMedium = displayMedium.heading(), displaySmall = displaySmall.heading(),
        headlineLarge = headlineLarge.heading(), headlineMedium = headlineMedium.heading(), headlineSmall = headlineSmall.heading(),
        titleLarge = titleLarge.heading(),
    )
}

@Composable
fun WrenTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = darkColorScheme(
            primary = Wren.ember,
            onPrimary = Color.White,
            secondary = Wren.cream,
            background = Wren.background,
            onBackground = Wren.text,
            surface = Wren.background,
            onSurface = Wren.text,
            surfaceVariant = Wren.surfaceHigh,
            onSurfaceVariant = Wren.secondary,
            surfaceContainer = Wren.surface,
            surfaceContainerLow = Wren.surface,
            surfaceContainerHigh = Wren.surfaceHigh,
            surfaceContainerHighest = Wren.surfaceHigh,
            secondaryContainer = Wren.ember.copy(alpha = 0.22f),
            onSecondaryContainer = Color.White,
        ),
        typography = type,
    ) {
        // Text outside a Surface reads light, not Material's black.
        CompositionLocalProvider(LocalContentColor provides Wren.text, content = content)
    }
}
