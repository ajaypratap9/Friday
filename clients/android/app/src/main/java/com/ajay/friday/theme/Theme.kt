package com.ajay.friday.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

val DeepNavy = Color(0xFF0B132B)
val SlateSurface = Color(0xFF1C2541)
val CardBorder = Color(0xFF3A506B)
val WarmWhite = Color(0xFFF8F9FA)
val MutedWhite = Color(0xFFCBD5E1)
val CyanActive = Color(0xFF00D4FF)
val AmberDecision = Color(0xFFFFB703)
val RedStop = Color(0xFFE63946)

private val FridayColorScheme = darkColorScheme(
    primary = CyanActive,
    onPrimary = DeepNavy,
    secondary = AmberDecision,
    onSecondary = DeepNavy,
    background = DeepNavy,
    onBackground = WarmWhite,
    surface = SlateSurface,
    onSurface = WarmWhite,
    error = RedStop,
    onError = WarmWhite,
)

@Composable
fun FridayTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = FridayColorScheme,
        content = content,
    )
}
