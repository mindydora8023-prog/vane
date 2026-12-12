package dev.vane.ui.theme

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
    val sidebar: Color,
    val surface: Color,
    val raised: Color,
    val border: Color,
    val borderStrong: Color,
    val textPrimary: Color,
    val textSecondary: Color,
    val textMuted: Color,
    val accent: Color,
    val accentSoft: Color,
    val warning: Color,
    val warningSoft: Color,
    val danger: Color,
    val dangerSoft: Color,
)

private val LightVaneColors = VaneColors(
    isDark = false,
    bg = Color(0xFFF5F6F8),
    sidebar = Color(0xFFEDEFF3),
    surface = Color(0xFFFFFFFF),
    raised = Color(0xFFF1F3F7),
    border = Color(0xFFE3E6EC),
    borderStrong = Color(0xFFC7CED9),
    textPrimary = Color(0xFF13161C),
    textSecondary = Color(0xFF4E5664),
    textMuted = Color(0xFF768091),
    accent = Color(0xFF0D9F6E),
    accentSoft = Color(0xFFE6F7F1),
    warning = Color(0xFFD97706),
    warningSoft = Color(0xFFFEF3C7),
    danger = Color(0xFFDC2626),
    dangerSoft = Color(0xFFFEE2E2),
)

private val DarkVaneColors = VaneColors(
    isDark = true,
    bg = Color(0xFF111215),
    sidebar = Color(0xFF15171B),
    surface = Color(0xFF1A1C20),
    raised = Color(0xFF22262C),
    border = Color(0xFF272B33),
    borderStrong = Color(0xFF363C47),
    textPrimary = Color(0xFFF1F3F7),
    textSecondary = Color(0xFFA3ACB9),
    textMuted = Color(0xFF6E7786),
    accent = Color(0xFF10B981),
    accentSoft = Color(0xFF132E26),
    warning = Color(0xFFF59E0B),
    warningSoft = Color(0xFF2F2412),
    danger = Color(0xFFEF4444),
    dangerSoft = Color(0xFF31181B),
)

val LocalVaneColors = staticCompositionLocalOf { LightVaneColors }

object VaneTheme {
    val colors: VaneColors
        @Composable get() = LocalVaneColors.current
}

/**
 * Typography helpers enforcing Craft Playbook §4:
 * - [tabular]: sans-serif body font + `tnum` for ALL Chinese + number mixed copy & badges.
 * - [asciiMono]: `FontFamily.Monospace` strictly limited to pure ASCII identifiers & YAML code.
 */
object VaneTypo {
    fun body(
        size: TextUnit = 13.sp,
        weight: FontWeight = FontWeight.Normal,
        color: Color = Color.Unspecified,
    ): TextStyle = TextStyle(
        fontFamily = FontFamily.Default,
        fontSize = size,
        fontWeight = weight,
        color = color,
    )

    fun tabular(
        size: TextUnit = 13.sp,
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

    CompositionLocalProvider(LocalVaneColors provides palette) {
        MaterialTheme(colorScheme = m3Scheme, content = content)
    }
}
