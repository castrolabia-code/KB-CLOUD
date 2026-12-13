package com.castrolabs.kbcloud.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

// Colours from packages/design-system/tokens.css (graphite and gold of the logo).
private val Light = lightColorScheme(
    primary = Color(0xFF7A5F3E),
    onPrimary = Color.White,
    secondary = Color(0xFF333841),
    background = Color(0xFFF7F6F3),
    surface = Color(0xFFFFFFFF),
    error = Color(0xFFB3261E),
)

private val Dark = darkColorScheme(
    primary = Color(0xFFB49A78),
    onPrimary = Color(0xFF131318),
    secondary = Color(0xFFE6E9EE),
    background = Color(0xFF131318),
    surface = Color(0xFF1C1D23),
    error = Color(0xFFF2B8B5),
)

@Composable
fun KbTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = if (isSystemInDarkTheme()) Dark else Light, content = content)
}
