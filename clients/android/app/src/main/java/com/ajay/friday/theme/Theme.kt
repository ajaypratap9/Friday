package com.ajay.friday.theme

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.Typography
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

val MarvelRed = Color(0xFFD91E2A)
val MarvelDarkRed = Color(0xFFA6121C)
val MarvelSoftRed = Color(0xFFFFEBEE)
val PureWhite = Color(0xFFFFFFFF)
val CanvasOffWhite = Color(0xFFF8F6F6)
val HairlineBorder = Color(0xFFE9E0E1)
val InkBlack = Color(0xFF141418)
val InkMuted = Color(0xFF5C5D67)
val EmeraldGreen = Color(0xFF15803D)
val EmeraldSoft = Color(0xFFDCFCE7)
val AmberPending = Color(0xFFB45309)
val AmberBg = Color(0xFFFEF3C7)

private val MarvelLightColorScheme = lightColorScheme(
    primary = MarvelRed,
    onPrimary = PureWhite,
    primaryContainer = MarvelSoftRed,
    onPrimaryContainer = MarvelDarkRed,
    secondary = InkBlack,
    onSecondary = PureWhite,
    secondaryContainer = Color(0xFFF1ECEC),
    onSecondaryContainer = InkBlack,
    background = CanvasOffWhite,
    onBackground = InkBlack,
    surface = PureWhite,
    onSurface = InkBlack,
    surfaceVariant = Color(0xFFF3EEEE),
    onSurfaceVariant = InkMuted,
    outline = HairlineBorder,
    error = MarvelDarkRed,
    onError = PureWhite,
)

private val FridayTypography = Typography(
    titleLarge = TextStyle(fontSize = 20.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.2).sp),
    titleMedium = TextStyle(fontSize = 16.sp, fontWeight = FontWeight.SemiBold),
    titleSmall = TextStyle(fontSize = 14.sp, fontWeight = FontWeight.SemiBold),
    bodyLarge = TextStyle(fontSize = 15.sp, fontWeight = FontWeight.Normal, lineHeight = 22.sp),
    bodyMedium = TextStyle(fontSize = 13.5.sp, fontWeight = FontWeight.Normal, lineHeight = 19.sp),
    labelLarge = TextStyle(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
    labelMedium = TextStyle(fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold, letterSpacing = 0.3.sp),
)

private val FridayShapes = Shapes(
    small = RoundedCornerShape(10.dp),
    medium = RoundedCornerShape(16.dp),
    large = RoundedCornerShape(22.dp),
)

@Composable
fun FridayTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = MarvelLightColorScheme,
        typography = FridayTypography,
        shapes = FridayShapes,
        content = content,
    )
}
