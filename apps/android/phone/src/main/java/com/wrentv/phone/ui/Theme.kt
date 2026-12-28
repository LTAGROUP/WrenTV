package com.wrentv.phone.ui

import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import com.wrentv.tv.ui.Figtree

/** The palette both Android apps share, from design/tokens.json. */
typealias Wren = com.wrentv.tv.ui.Wren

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
            error = Wren.bad,
        ),
        typography = type,
    ) {
        // Text outside a Surface reads light, not Material's black.
        CompositionLocalProvider(LocalContentColor provides Wren.text, content = content)
    }
}
