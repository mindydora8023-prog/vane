package dev.vane.ui.theme

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.LocalOverscrollConfiguration
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.sp

@Immutable
data class VaneColors(
    val isDark: Boolean,
    val bg: Color,
    val surface: Color,
    val sheetBg: Color,
    val sheetSurface: Color,
    val groove: Color,
    val cardGroove: Color,
    val switchOffTrack: Color,
    val grooveThumb: Color,
    val hairline: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val textMuted: Color,
    val chevron: Color,
    val accent: Color,
    val accentSoft: Color,
    val connectedGreen: Color,
    val latencyGood: Color,
    val warning: Color,
    val warningSoft: Color,
    val danger: Color,
    val dangerSoft: Color,
)

private val LightVaneColors = VaneColors(
    isDark = false,
    bg = Color(0xFFF2F3F7),
    surface = Color(0xFFFFFFFF),
    sheetBg = Color(0xFFF2F3F7),
    sheetSurface = Color(0xFFFFFFFF),
    groove = Color(0xFFE0E3EB),
    cardGroove = Color(0xFFE3E6EE),
    switchOffTrack = Color(0xFFD8DCE6),
    grooveThumb = Color(0xFFFFFFFF),
    hairline = Color(0xFFE6E8EE),
    textPrimary = Color(0xFF111318),
    textSecondary = Color(0xFF636A78),
    textMuted = Color(0xFF8E95A3),
    chevron = Color(0xFFB8BEC9),
    accent = Color(0xFF007AFF),
    accentSoft = Color(0xFFE8F2FF),
    connectedGreen = Color(0xFF34C759),
    latencyGood = Color(0xFF248A3D),
    warning = Color(0xFFD97706),
    warningSoft = Color(0xFFFEF3C7),
    danger = Color(0xFFDC3545),
    dangerSoft = Color(0xFFFEECEC),
)

private val DarkVaneColors = VaneColors(
    isDark = true,
    bg = Color(0xFF0B0C0F),
    surface = Color(0xFF17191E),
    sheetBg = Color(0xFF121317),
    sheetSurface = Color(0xFF1B1D24),
    groove = Color(0xFF22252C),
    cardGroove = Color(0xFF232630),
    switchOffTrack = Color(0xFF323744),
    grooveThumb = Color(0xFF323642),
    hairline = Color(0xFF262932),
    textPrimary = Color(0xFFF3F4F7),
    textSecondary = Color(0xFF9BA2B0),
    textMuted = Color(0xFF6B7280),
    chevron = Color(0xFF4E5461),
    accent = Color(0xFF3B82F6),
    accentSoft = Color(0xFF17253B),
    connectedGreen = Color(0xFF30D158),
    latencyGood = Color(0xFF32D74B),
    warning = Color(0xFFF59E0B),
    warningSoft = Color(0xFF292011),
    danger = Color(0xFFF87171),
    dangerSoft = Color(0xFF2C1619),
)

val LocalVaneColors = staticCompositionLocalOf { LightVaneColors }

object VaneTheme {
    val colors: VaneColors
        @Composable get() = LocalVaneColors.current
}

/**
 * Typography helpers:
 * - [tabular]: sans-serif body font + `tnum` for Chinese/Latin + number mixed copy.
 * - [asciiMono]: `FontFamily.Monospace` strictly limited to pure ASCII code / YAML / raw endpoints.
 */
object VaneTypo {
    fun body(
        size: TextUnit = 14.sp,
        weight: FontWeight = FontWeight.Normal,
        color: Color = Color.Unspecified,
    ): TextStyle = TextStyle(
        fontFamily = FontFamily.Default,
        fontSize = size,
        fontWeight = weight,
        color = color,
    )

    fun tabular(
        size: TextUnit = 14.sp,
        weight: FontWeight = FontWeight.Normal,
        color: Color = Color.Unspecified,
    ): TextStyle = TextStyle(
        fontFamily = FontFamily.Default,
        fontSize = size,
        fontWeight = weight,
        fontFeatureSettings = "tnum",
        color = color,
    )

    fun asciiMono(
        size: TextUnit = 12.sp,
        weight: FontWeight = FontWeight.Normal,
        color: Color = Color.Unspecified,
    ): TextStyle = TextStyle(
        fontFamily = FontFamily.Monospace,
        fontSize = size,
        fontWeight = weight,
        fontFeatureSettings = "tnum",
        color = color,
    )
}

@Composable
fun VaneAppTheme(
    themePref: String,
    content: @Composable () -> Unit,
) {
    val systemDark = isSystemInDarkTheme()
    val useDark = when (themePref.lowercase()) {
        "dark" -> true
        "light" -> false
        else -> systemDark
    }
    val palette = if (useDark) DarkVaneColors else LightVaneColors
    val m3Scheme = if (useDark) {
        darkColorScheme(
            background = palette.bg,
            surface = palette.surface,
            primary = palette.accent,
            onBackground = palette.textPrimary,
            onSurface = palette.textPrimary,
        )
    } else {
        lightColorScheme(
            background = palette.bg,
            surface = palette.surface,
            primary = palette.accent,
            onBackground = palette.textPrimary,
            onSurface = palette.textPrimary,
        )
    }

    @OptIn(ExperimentalFoundationApi::class)
    @Suppress("DEPRECATION")
    CompositionLocalProvider(
        LocalVaneColors provides palette,
        LocalOverscrollConfiguration provides null,
    ) {
        MaterialTheme(colorScheme = m3Scheme, content = content)
    }
}
