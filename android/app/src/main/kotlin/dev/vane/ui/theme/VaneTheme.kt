package dev.vane.ui.theme

// Vane's visual language on the phone, in one place.
//
// The tokens are the desktop's, value for value: cooling neutral greys, 1px hairlines,
// tabular numerals, one dark and one light palette with no skin system. A phone that looked
// like a different product would make the shared snapshot feel like two applications. The
// differences are the ones the device forces - dp instead of px, and a type scale that
// accounts for a hand rather than a mouse.
//
// Density is the other half. This is a tool for reading numbers: a row is 30-36dp rather
// than Material's 48-56dp, and hairlines are 1dp rather than an elevation. Vertical space is
// the scarcest thing on the unfolded 608dp screen, so it is spent on rows, not on padding.

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** The tokens, as data rather than as a Material scheme the components would have to mine. */
data class VaneColors(
    val bg: Color,
    val surface: Color,
    val raised: Color,
    val hover: Color,
    val border: Color,
    val borderStrong: Color,
    val text: Color,
    val textMuted: Color,
    val textFaint: Color,
    val ok: Color,
    val warn: Color,
    val danger: Color,
    val accent: Color,
    val okSoft: Color,
    val warnSoft: Color,
    val dangerSoft: Color,
    val accentSoft: Color,
    val isDark: Boolean,
)

private val Dark = VaneColors(
    bg = Color(0xFF0B0C0E),
    surface = Color(0xFF121417),
    raised = Color(0xFF181B20),
    hover = Color(0xFF1C2027),
    border = Color(0xFF23272F),
    borderStrong = Color(0xFF2E333D),
    text = Color(0xFFECEEF2),
    textMuted = Color(0xFF8B94A3),
    textFaint = Color(0xFF5C6472),
    ok = Color(0xFF10B981),
    warn = Color(0xFFF59E0B),
    danger = Color(0xFFEF4444),
    accent = Color(0xFF3B82F6),
    okSoft = Color(0x1F10B981),
    warnSoft = Color(0x1FF59E0B),
    dangerSoft = Color(0x1FEF4444),
    accentSoft = Color(0x1F3B82F6),
    isDark = true,
)

private val Light = VaneColors(
    bg = Color(0xFFF7F8FA),
    surface = Color(0xFFFFFFFF),
    raised = Color(0xFFF1F3F6),
    hover = Color(0xFFE9ECF1),
    border = Color(0xFFE2E5EC),
    borderStrong = Color(0xFFCDD2DB),
    text = Color(0xFF111318),
    textMuted = Color(0xFF5B6474),
    textFaint = Color(0xFF8A93A3),
    ok = Color(0xFF059669),
    warn = Color(0xFFB45309),
    danger = Color(0xFFDC2626),
    accent = Color(0xFF2563EB),
    okSoft = Color(0x1A059669),
    warnSoft = Color(0x1AB45309),
    dangerSoft = Color(0x1ADC2626),
    accentSoft = Color(0x1A2563EB),
    isDark = false,
)

/** The current palette, readable from any composable without prop-drilling it. */
val LocalVaneColors = staticCompositionLocalOf { Dark }

/** Which of the three postures the window is in. */
enum class FoldLayoutMode {
    /** Outer screen: 425 x 623. One column, bottom navigation, everything scrolls. */
    CompactPortrait,

    /** Inner screen, held sideways: 860 x 608. The vertical budget is the tight one. */
    ExpandedLandscape,

    /** Inner screen, held upright: 608 x 860. Rail plus list-detail. */
    ExpandedPortrait,
}

/**
 * Classifies the window from its size.
 *
 * The threshold is the unfolded width: 608dp portrait and 860dp landscape are both wider
 * than 560, and the outer screen is 425. A single width test therefore separates "folded"
 * from "unfolded" without asking how the device is held, and the aspect ratio then picks
 * between the two unfolded layouts - which is a different question, because 608dp of height
 * cannot afford the same chrome that 860dp can.
 */
fun foldLayoutMode(width: Dp, height: Dp): FoldLayoutMode = when {
    width < 560.dp -> FoldLayoutMode.CompactPortrait
    width >= 560.dp && height < 680.dp -> FoldLayoutMode.ExpandedLandscape
    else -> FoldLayoutMode.ExpandedPortrait
}

/** Numbers that line up: every figure a reader compares lives in this style. */
val VaneMono = TextStyle(
    fontFamily = FontFamily.Monospace,
    fontSize = 12.sp,
    lineHeight = 15.sp,
    fontWeight = FontWeight.Normal,
    letterSpacing = (-0.01).sp,
)

/** A label: the small caps-ish text that names a section or a field. */
val VaneLabel = TextStyle(
    fontSize = 11.sp,
    lineHeight = 14.sp,
    fontWeight = FontWeight.Medium,
    letterSpacing = 0.02.sp,
)

/** Body text at the size a 440dpi phone actually reads comfortably. */
val VaneBody = TextStyle(
    fontSize = 13.sp,
    lineHeight = 17.sp,
    fontWeight = FontWeight.Normal,
)

/** The theme, wrapping Material but not depending on its type scale. */
@Composable
fun VaneTheme(dark: Boolean, content: @Composable () -> Unit) {
    val colors = if (dark) Dark else Light
    // Material still backs the few components used as-is (Dialog, TextField): mapping the
    // tokens into its scheme is what keeps a dialog from arriving in purple.
    val scheme = if (dark) {
        darkColorScheme(
            primary = colors.accent,
            background = colors.bg,
            surface = colors.surface,
            surfaceVariant = colors.raised,
            onBackground = colors.text,
            onSurface = colors.text,
            error = colors.danger,
            outline = colors.border,
        )
    } else {
        lightColorScheme(
            primary = colors.accent,
            background = colors.bg,
            surface = colors.surface,
            surfaceVariant = colors.raised,
            onBackground = colors.text,
            onSurface = colors.text,
            error = colors.danger,
            outline = colors.border,
        )
    }

    CompositionLocalProvider(LocalVaneColors provides colors) {
        MaterialTheme(colorScheme = scheme, content = content)
    }
}

/** The one border style: a 1dp hairline in the border token. */
fun Modifier.hairline(colors: VaneColors, strong: Boolean = false): Modifier =
    border(1.dp, if (strong) colors.borderStrong else colors.border, RoundedCornerShape(4.dp))

/** A card: the surface, a hairline, and nothing else. */
@Composable
fun VaneCard(
    modifier: Modifier = Modifier,
    strong: Boolean = false,
    content: @Composable () -> Unit,
) {
    val colors = LocalVaneColors.current
    Box(
        modifier = modifier
            .background(colors.surface, RoundedCornerShape(4.dp))
            .border(
                1.dp,
                if (strong) colors.borderStrong else colors.border,
                RoundedCornerShape(4.dp),
            ),
    ) {
        content()
    }
}

/** A status light: the one place health is colour rather than words. */
@Composable
fun StatusDot(health: String, size: Dp = 7.dp) {
    val colors = LocalVaneColors.current
    val colour = when (health) {
        "ok" -> colors.ok
        "degraded" -> colors.warn
        "error" -> colors.danger
        else -> colors.textFaint
    }
    Box(
        Modifier
            .size(size)
            .background(colour, CircleShape),
    )
}

/** A word-sized badge: "403 拒绝", "TUN", a delay. */
@Composable
fun VaneBadge(text: String, colour: Color, soft: Color) {
    Text(
        text = text,
        style = VaneMono.copy(fontSize = 10.sp, lineHeight = 12.sp),
        color = colour,
        maxLines = 1,
        modifier = Modifier
            .background(soft, RoundedCornerShape(3.dp))
            .padding(horizontal = 5.dp, vertical = 1.dp),
    )
}

/**
 * The throughput sparkline.
 *
 * Drawn rather than charted: sixty samples of one number do not justify a charting library,
 * and a Canvas that draws a polyline is both smaller and easier to keep at the hairline
 * weight the rest of the UI uses. The line is the download rate; the fill under it is the
 * same colour at low alpha, which reads as a rate rather than as a graph of one.
 */
@Composable
fun Sparkline(samples: List<Long>, modifier: Modifier = Modifier, height: Dp = 34.dp) {
    val colors = LocalVaneColors.current
    if (samples.isEmpty()) {
        Box(modifier.fillMaxWidth().height(height))
        return
    }
    val peak = samples.maxOrNull()?.coerceAtLeast(1L) ?: 1L
    Canvas(modifier = modifier.fillMaxWidth().height(height)) {
        val stepX = if (samples.size <= 1) size.width else size.width / (samples.size - 1)
        val line = Path()
        val fill = Path()
        fill.moveTo(0f, size.height)
        samples.forEachIndexed { index, value ->
            val ratio = (value.toFloat() / peak.toFloat()).coerceIn(0f, 1f)
            val x = index * stepX
            // A floor of 1dp keeps a flat zero visibly flat rather than pinned to the axis.
            val y = size.height - 1.dp.toPx() - ratio * (size.height - 2.dp.toPx())
            if (index == 0) {
                line.moveTo(x, y)
                fill.lineTo(x, y)
            } else {
                line.lineTo(x, y)
                fill.lineTo(x, y)
            }
        }
        fill.lineTo(size.width, size.height)
        fill.close()
        drawPath(fill, colors.accent.copy(alpha = 0.12f))
        drawPath(line, colors.accent, style = Stroke(width = 1.2.dp.toPx(), cap = StrokeCap.Round))
        // The latest sample, marked: without it the eye cannot tell which end is now.
        val lastIndex = samples.size - 1
        val lastRatio = (samples[lastIndex].toFloat() / peak.toFloat()).coerceIn(0f, 1f)
        drawCircle(
            color = colors.accent,
            radius = 1.8.dp.toPx(),
            center = Offset(
                x = lastIndex * stepX,
                y = size.height - 1.dp.toPx() - lastRatio * (size.height - 2.dp.toPx()),
            ),
        )
    }
}

/** A horizontal rule, hairline weight, which is how sections are separated here. */
@Composable
fun VaneRule(modifier: Modifier = Modifier) {
    val colors = LocalVaneColors.current
    Box(modifier.fillMaxWidth().height(1.dp).background(colors.border))
}

/** A labelled value on one line, with the value in tabular figures. */
@Composable
fun VaneKeyValue(
    label: String,
    value: String,
    modifier: Modifier = Modifier,
    valueColor: Color? = null,
) {
    val colors = LocalVaneColors.current
    Row(
        modifier = modifier.fillMaxWidth().padding(vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, style = VaneLabel, color = colors.textFaint, modifier = Modifier.width(96.dp))
        Text(
            value,
            style = VaneMono,
            color = valueColor ?: colors.text,
            modifier = Modifier.weight(1f),
        )
    }
}

/** A health word, for a header that needs one. */
fun healthLabel(health: String): String = when (health) {
    "ok" -> "已接管"
    "degraded" -> "降级"
    "error" -> "异常"
    else -> "未接管"
}

/** A rate, at the precision a person reads: B/s, KB/s, MB/s. */
fun formatRate(bytesPerSecond: Long): String {
    val value = bytesPerSecond.coerceAtLeast(0)
    return when {
        value < 1024 -> "$value B/s"
        value < 1024L * 1024L -> String.format("%.1f KB/s", value / 1024.0)
        else -> String.format("%.2f MB/s", value / (1024.0 * 1024.0))
    }
}

/** A byte total, at the precision a quota bar needs. */
fun formatBytes(bytes: Long): String {
    val value = bytes.coerceAtLeast(0)
    return when {
        value < 1024 -> "$value B"
        value < 1024L * 1024L -> String.format("%.1f KB", value / 1024.0)
        value < 1024L * 1024L * 1024L -> String.format("%.1f MB", value / (1024.0 * 1024.0))
        else -> String.format("%.2f GB", value / (1024.0 * 1024.0 * 1024.0))
    }
}

/** A delay, or a mark for one that never answered. */
fun formatDelay(ms: Int): String = if (ms <= 0) "—" else "${ms}ms"

/** A byte count as the engine reports it, in seconds since the epoch. */
fun formatExpiry(atMillis: Long): String {
    if (atMillis <= 0) return "未提供"
    val days = ((atMillis - System.currentTimeMillis()) / 86_400_000L)
    return when {
        days < 0 -> "已过期"
        days == 0L -> "今天到期"
        days < 30 -> "$days 天后到期"
        else -> "${days / 30} 个月后到期"
    }
}

/** A column of labelled rows, at the density this UI uses. */
@Composable
fun VaneColumn(
    modifier: Modifier = Modifier,
    spacing: Dp = 8.dp,
    content: @Composable () -> Unit,
) {
    Column(modifier = modifier, verticalArrangement = Arrangement.spacedBy(spacing)) {
        content()
    }
}
