package dev.vane.ui.theme

// Vane's flagship visual language on Android, aligned value-for-value with desktop/src/styles/theme.css.
// Supports the three Xiaomi 18 Fold postures (425x623, 860x608, 608x860) with crisp 1dp borders,
// layered neutral surfaces, tabular figures, dual-series Bezier sparklines, and shared primitives.

import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import android.graphics.Bitmap
import android.graphics.Canvas as AndroidCanvas
import androidx.compose.foundation.Image
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.util.concurrent.ConcurrentHashMap
import dev.vane.data.SpeedSample
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

data class VaneColors(
    val bg: Color,
    val sidebar: Color,
    val surface: Color,
    val raised: Color,
    val hover: Color,
    val surfaceActive: Color,
    val border: Color,
    val borderStrong: Color,
    val text: Color,
    val textMuted: Color,
    val textFaint: Color,
    val ok: Color,
    val info: Color,
    val warn: Color,
    val danger: Color,
    val accent: Color,
    val okSoft: Color,
    val infoSoft: Color,
    val warnSoft: Color,
    val dangerSoft: Color,
    val accentSoft: Color,
    val nodeActiveBg: Color,
    val nodeActiveBorder: Color,
    val heroOkBg: Color,
    val heroOkBorder: Color,
    val isDark: Boolean,
)

private val Dark = VaneColors(
    bg = Color(0xFF0D0F13),
    sidebar = Color(0xFF11141B),
    surface = Color(0xFF161920),
    raised = Color(0xFF1E222D),
    hover = Color(0xFF252A37),
    surfaceActive = Color(0xFF2C3242),
    border = Color(0x10FFFFFF),
    borderStrong = Color(0x1FFFFFFF),
    text = Color(0xFFF3F5F8),
    textMuted = Color(0xFF949EB0),
    textFaint = Color(0xFF606A7C),
    ok = Color(0xFF10B981),
    info = Color(0xFF5294FF),
    warn = Color(0xFFF59E0B),
    danger = Color(0xFFF43F5E),
    accent = Color(0xFFFF5722),
    okSoft = Color(0x2110B981),
    infoSoft = Color(0x215294FF),
    warnSoft = Color(0x21F59E0B),
    dangerSoft = Color(0x21F43F5E),
    accentSoft = Color(0x24FF5722),
    nodeActiveBg = Color(0xFF231814),
    nodeActiveBorder = Color(0x75FF5722),
    heroOkBg = Color(0xFF101F1B),
    heroOkBorder = Color(0x5C10B981),
    isDark = true,
)

private val Light = VaneColors(
    bg = Color(0xFFF3F4F7),
    sidebar = Color(0xFFECEEF2),
    surface = Color(0xFFFFFFFF),
    raised = Color(0xFFF5F6F9),
    hover = Color(0xFFECEEF3),
    surfaceActive = Color(0xFFE4E7EE),
    border = Color(0x110F172A),
    borderStrong = Color(0x200F172A),
    text = Color(0xFF0F172A),
    textMuted = Color(0xFF526071),
    textFaint = Color(0xFF8894A6),
    ok = Color(0xFF059669),
    info = Color(0xFF2563EB),
    warn = Color(0xFFD97706),
    danger = Color(0xFFE11D48),
    accent = Color(0xFFE83800),
    okSoft = Color(0x17059669),
    infoSoft = Color(0x172563EB),
    warnSoft = Color(0x17D97706),
    dangerSoft = Color(0x17E11D48),
    accentSoft = Color(0x16FF3D00),
    nodeActiveBg = Color(0xFFFFF6F3),
    nodeActiveBorder = Color(0x6BFF3D00),
    heroOkBg = Color(0xFFF1FBF6),
    heroOkBorder = Color(0x52059669),
    isDark = false,
)

val LocalVaneColors = staticCompositionLocalOf { Dark }

/**
 * Bottom system gesture-bar inset for inner screens where TabBar is absent.
 * Pages use this for scroll bottom contentPadding and sticky footer bottom extension so
 * backgrounds run seamlessly behind the gesture pill (小白条) with zero grey gap.
 */
val LocalBottomInset = staticCompositionLocalOf { 0.dp }

enum class FoldLayoutMode {
    /** Outer screen: ~425 x 623 dp. */
    CompactPortrait,

    /** Inner screen, landscape: ~860 x 608 dp. */
    ExpandedLandscape,

    /** Inner screen, portrait: ~608 x 860 dp. */
    ExpandedPortrait,
}

fun foldLayoutMode(width: Dp, height: Dp): FoldLayoutMode = when {
    width < 560.dp -> FoldLayoutMode.CompactPortrait
    width >= 680.dp && width > height -> FoldLayoutMode.ExpandedLandscape
    else -> FoldLayoutMode.ExpandedPortrait
}

val VaneTitle = TextStyle(
    fontSize = 17.sp,
    lineHeight = 22.sp,
    fontWeight = FontWeight.SemiBold,
)

val VaneSubtitle = TextStyle(
    fontSize = 15.sp,
    lineHeight = 20.sp,
    fontWeight = FontWeight.SemiBold,
)

val VaneBody = TextStyle(
    fontSize = 14.sp,
    lineHeight = 19.sp,
    fontWeight = FontWeight.Normal,
)

val VaneLabel = TextStyle(
    fontSize = 12.sp,
    lineHeight = 16.sp,
    fontWeight = FontWeight.Medium,
)

val VaneTnumLabel = TextStyle(
    fontSize = 12.sp,
    lineHeight = 16.sp,
    fontWeight = FontWeight.Medium,
    fontFeatureSettings = "tnum",
)

val VaneTnumCaption = TextStyle(
    fontSize = 11.sp,
    lineHeight = 15.sp,
    fontWeight = FontWeight.Normal,
    fontFeatureSettings = "tnum",
)

val VaneMono = TextStyle(
    fontFamily = FontFamily.Monospace,
    fontSize = 12.sp,
    lineHeight = 16.sp,
    fontWeight = FontWeight.Normal,
    letterSpacing = (-0.01).sp,
    fontFeatureSettings = "tnum",
)

val VaneCaption = TextStyle(
    fontSize = 11.sp,
    lineHeight = 14.sp,
    fontWeight = FontWeight.Normal,
)

@Composable
fun VaneTheme(dark: Boolean, content: @Composable () -> Unit) {
    val colors = if (dark) Dark else Light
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

fun Modifier.hairline(colors: VaneColors, strong: Boolean = false): Modifier =
    border(1.dp, if (strong) colors.borderStrong else colors.border, RoundedCornerShape(10.dp))

@Composable
fun VaneCard(
    modifier: Modifier = Modifier,
    strong: Boolean = false,
    containerColor: Color? = null,
    borderColor: Color? = null,
    content: @Composable () -> Unit,
) {
    val colors = LocalVaneColors.current
    val shape = RoundedCornerShape(14.dp)
    Box(
        modifier = modifier
            .clip(shape)
            .background(containerColor ?: colors.surface, shape)
            .border(
                1.dp,
                borderColor ?: if (strong) colors.borderStrong else colors.border,
                shape,
            ),
    ) {
        content()
    }
}

/** Stash/Surge-style calm section eyebrow aligned with grouped card margins. */
@Composable
fun VaneSectionHeader(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String = "",
    action: (@Composable () -> Unit)? = null,
) {
    val colors = LocalVaneColors.current
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = title,
                style = VaneLabel.copy(fontSize = 12.sp, fontWeight = FontWeight.SemiBold),
                color = colors.textMuted,
                maxLines = 1,
            )
            if (subtitle.isNotEmpty()) {
                Text(
                    text = subtitle,
                    style = VaneTnumCaption,
                    color = colors.textFaint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        action?.invoke()
    }
}

@Composable
fun StatusDot(health: String, size: Dp = 7.dp) {
    val colors = LocalVaneColors.current
    val colour = when (health.lowercase()) {
        "ok", "active" -> colors.ok
        "degraded", "warning", "tampered" -> colors.warn
        "error", "critical" -> colors.danger
        else -> colors.textFaint
    }
    Box(
        Modifier
            .size(size)
            .background(colour, CircleShape),
    )
}

@Composable
fun VaneBadge(text: String, colour: Color, soft: Color, modifier: Modifier = Modifier) {
    Text(
        text = text,
        style = VaneTnumCaption.copy(fontSize = 10.5.sp, lineHeight = 14.sp, fontWeight = FontWeight.Medium),
        color = colour,
        maxLines = 1,
        modifier = modifier
            .background(soft, RoundedCornerShape(999.dp))
            .padding(horizontal = 7.dp, vertical = 2.dp),
    )
}

@Composable
fun DelayBadge(
    delay: Int,
    failed: Boolean = false,
    refused: Boolean = false,
    httpStatus: Int = 0,
    large: Boolean = false,
) {
    val colors = LocalVaneColors.current
    val textSize = if (large) 13.sp else 11.5.sp
    val statusSize = if (large) 12.sp else 11.sp
    val dotSize = if (large) 6.dp else 5.dp
    val weight = if (large) FontWeight.SemiBold else FontWeight.Medium
    when {
        refused -> Text(
            text = "${if (httpStatus > 0) httpStatus else 403} 拒绝",
            style = VaneTnumLabel.copy(fontSize = statusSize, fontWeight = weight),
            color = colors.warn,
            maxLines = 1,
        )
        failed -> Text(
            text = "超时",
            style = VaneTnumLabel.copy(fontSize = statusSize, fontWeight = weight),
            color = colors.danger,
            maxLines = 1,
        )
        delay <= 0 -> Text("—", style = VaneTnumLabel.copy(fontSize = statusSize), color = colors.textFaint)
        else -> {
            val fg = when {
                delay < 150 -> colors.ok
                delay < 350 -> colors.warn
                else -> colors.danger
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                Box(Modifier.size(dotSize).background(fg, CircleShape))
                Text(
                    "$delay ms",
                    style = VaneMono.copy(fontSize = textSize, fontWeight = weight),
                    color = fg,
                    maxLines = 1,
                )
            }
        }
    }
}

enum class VaneButtonVariant { Primary, Secondary, Danger, Ghost }

/** Sleek Stash/Surge 38x22dp pill switch (17dp white thumb, 2.5dp inset) for all settings & cards. */
@Composable
fun VaneSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val colors = LocalVaneColors.current
    val thumbOffset by animateDpAsState(targetValue = if (checked) 16.dp else 0.dp, label = "vaneSwitch")
    val shape = RoundedCornerShape(999.dp)
    val uncheckedTrack = if (colors.isDark) Color(0xFF2D3340) else Color(0xFFD5DAE3)
    Box(
        modifier = modifier
            .size(width = 38.dp, height = 22.dp)
            .alpha(if (enabled) 1f else 0.5f)
            .clip(shape)
            .background(if (checked) colors.ok else uncheckedTrack, shape)
            .border(
                1.dp,
                if (checked) colors.ok else colors.border,
                shape,
            )
            .clickable(enabled = enabled) { onCheckedChange(!checked) }
            .padding(2.5.dp),
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(
            Modifier
                .offset(x = thumbOffset)
                .size(17.dp)
                .background(Color.White, CircleShape),
        )
    }
}

@Composable
fun VaneButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    variant: VaneButtonVariant = VaneButtonVariant.Secondary,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    compact: Boolean = false,
) {
    val colors = LocalVaneColors.current
    val (baseBg, baseFg, baseBorder) = when (variant) {
        VaneButtonVariant.Primary -> Triple(colors.accent, Color.White, Color.Transparent)
        VaneButtonVariant.Secondary -> Triple(
            colors.raised,
            colors.text,
            if (colors.isDark) colors.border else colors.borderStrong,
        )
        VaneButtonVariant.Danger -> Triple(colors.dangerSoft, colors.danger, colors.danger.copy(alpha = 0.3f))
        VaneButtonVariant.Ghost -> Triple(Color.Transparent, colors.textMuted, Color.Transparent)
    }
    val bg = if (enabled) baseBg else if (variant == VaneButtonVariant.Ghost) Color.Transparent else colors.bg
    val fg = if (enabled) baseFg else colors.textFaint.copy(alpha = 0.65f)
    val border = if (enabled) baseBorder else if (variant == VaneButtonVariant.Ghost) Color.Transparent else colors.border.copy(alpha = 0.65f)
    val shape = RoundedCornerShape(8.dp)
    Row(
        modifier = modifier
            .height(if (compact) 30.dp else 38.dp)
            .clip(shape)
            .background(bg, shape)
            .then(
                if (border != Color.Transparent) Modifier.border(1.dp, border, shape) else Modifier,
            )
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = if (compact) 10.dp else 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center,
    ) {
        if (icon != null) {
            Icon(
                icon,
                contentDescription = null,
                tint = fg,
                modifier = Modifier.size(if (compact) 13.dp else 14.dp),
            )
            Spacer(Modifier.width(5.dp))
        }
        Text(
            text = text,
            style = VaneLabel.copy(
                fontSize = if (compact) 11.5.sp else 12.5.sp,
                fontWeight = FontWeight.SemiBold,
            ),
            color = fg,
            maxLines = 1,
        )
    }
}

/** Icon button preserving a visual crisp icon inside a >=40dp touch target. */
@Composable
fun VaneIconTouchButton(
    icon: ImageVector,
    contentDescription: String,
    tint: Color,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    iconSize: Dp = 15.dp,
) {
    Box(
        modifier = modifier
            .sizeIn(minWidth = 40.dp, minHeight = 40.dp)
            .clip(CircleShape)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, contentDescription = contentDescription, tint = tint, modifier = Modifier.size(iconSize))
    }
}

/** Scheme A flat 38dp text input with optional top label, prefix, suffix, and supporting text. */
@Composable
fun VaneTextField(
    value: String,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    label: String = "",
    placeholder: String = "",
    prefix: String = "",
    suffix: String = "",
    isError: Boolean = false,
    supportingText: String = "",
    mono: Boolean = true,
    keyboardOptions: KeyboardOptions = KeyboardOptions.Default,
    keyboardActions: KeyboardActions = KeyboardActions.Default,
    visualTransformation: VisualTransformation = VisualTransformation.None,
    trailingContent: (@Composable () -> Unit)? = null,
) {
    val colors = LocalVaneColors.current
    val shape = RoundedCornerShape(8.dp)
    val textStyle = if (mono) {
        VaneMono.copy(fontSize = 13.sp, color = colors.text)
    } else {
        VaneBody.copy(fontSize = 13.sp, color = colors.text)
    }

    Column(modifier = modifier) {
        if (label.isNotEmpty()) {
            Text(
                text = label,
                style = VaneLabel,
                color = colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(5.dp))
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(38.dp)
                .background(colors.raised, shape)
                .border(1.dp, if (isError) colors.danger else colors.borderStrong, shape)
                .padding(horizontal = 11.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (prefix.isNotEmpty()) {
                Text(prefix, style = textStyle.copy(color = colors.textFaint), maxLines = 1)
            }
            Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                if (value.isEmpty() && placeholder.isNotEmpty()) {
                    Text(
                        placeholder,
                        style = textStyle.copy(color = colors.textFaint),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                BasicTextField(
                    value = value,
                    onValueChange = onValueChange,
                    singleLine = true,
                    textStyle = textStyle,
                    cursorBrush = SolidColor(colors.accent),
                    keyboardOptions = keyboardOptions,
                    keyboardActions = keyboardActions,
                    visualTransformation = visualTransformation,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (suffix.isNotEmpty()) {
                Spacer(Modifier.width(6.dp))
                Text(suffix, style = VaneCaption, color = colors.textFaint, maxLines = 1)
            }
            if (trailingContent != null) {
                Spacer(Modifier.width(4.dp))
                trailingContent()
            }
        }
        if (supportingText.isNotEmpty()) {
            Spacer(Modifier.height(3.dp))
            Text(
                supportingText,
                style = VaneCaption,
                color = if (isError) colors.danger else colors.textFaint,
                maxLines = 2,
            )
        }
    }
}

/** Masked secret input matching Scheme A 38dp VaneTextField with inline reveal toggle when non-empty. */
@Composable
fun VaneSecretField(
    value: String,
    onValueChange: (String) -> Unit,
    label: String,
    placeholder: String = "",
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    var revealed by remember { mutableStateOf(false) }
    VaneTextField(
        value = value,
        onValueChange = {
            if (it.isEmpty()) revealed = false
            onValueChange(it)
        },
        label = label,
        placeholder = placeholder,
        visualTransformation = if (revealed) VisualTransformation.None else PasswordVisualTransformation(),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        trailingContent = if (value.isNotEmpty()) {
            {
                Box(
                    modifier = Modifier
                        .size(28.dp)
                        .clip(CircleShape)
                        .clickable { revealed = !revealed },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        if (revealed) VaneIcons.EyeOff else VaneIcons.Eye,
                        contentDescription = if (revealed) "隐藏内容" else "显示内容",
                        tint = colors.textMuted,
                        modifier = Modifier.size(15.dp),
                    )
                }
            }
        } else {
            null
        },
        modifier = modifier,
    )
}

@Composable
fun <T> VaneSegmentedControl(
    selected: T,
    options: List<Pair<T, String>>,
    onSelect: (T) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val outerShape = RoundedCornerShape(9.dp)
    val innerShape = RoundedCornerShape(6.dp)
    val thumbBg = if (colors.isDark) colors.surfaceActive else colors.surface
    Row(
        modifier = modifier
            .height(38.dp)
            .background(colors.raised, outerShape)
            .border(1.dp, colors.borderStrong, outerShape)
            .padding(3.dp),
        horizontalArrangement = Arrangement.spacedBy(2.dp),
    ) {
        options.forEach { (value, label) ->
            val active = selected == value
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    .clip(innerShape)
                    .background(if (active) thumbBg else Color.Transparent, innerShape)
                    .then(
                        if (active) Modifier.border(1.dp, colors.borderStrong, innerShape) else Modifier,
                    )
                    .clickable { onSelect(value) }
                    .padding(horizontal = 4.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = label,
                    style = VaneTnumLabel,
                    color = if (active) colors.text else colors.textMuted,
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
fun VaneSearchBar(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val shape = RoundedCornerShape(8.dp)
    Row(
        modifier = modifier
            .fillMaxWidth()
            .height(38.dp)
            .background(colors.raised, shape)
            .border(1.dp, colors.borderStrong, shape)
            .padding(horizontal = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(
            VaneIcons.Search,
            contentDescription = null,
            tint = colors.textFaint,
            modifier = Modifier.size(15.dp),
        )
        Spacer(Modifier.width(8.dp))
        Box(Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
            if (value.isEmpty()) {
                Text(placeholder, style = VaneLabel, color = colors.textFaint, maxLines = 1)
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                singleLine = true,
                textStyle = VaneBody.copy(color = colors.text, fontSize = 13.sp),
                cursorBrush = SolidColor(colors.accent),
                modifier = Modifier.fillMaxWidth(),
            )
        }
        if (value.isNotEmpty()) {
            Spacer(Modifier.width(4.dp))
            Box(
                modifier = Modifier
                    .sizeIn(minWidth = 36.dp, minHeight = 36.dp)
                    .clip(CircleShape)
                    .clickable { onValueChange("") },
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    VaneIcons.Close,
                    contentDescription = "清空",
                    tint = colors.textFaint,
                    modifier = Modifier.size(14.dp),
                )
            }
        }
    }
}

@Composable
fun VaneEmptyState(
    icon: ImageVector,
    title: String,
    subtitle: String = "",
    modifier: Modifier = Modifier,
    action: (@Composable () -> Unit)? = null,
) {
    val colors = LocalVaneColors.current
    Column(
        modifier = modifier.fillMaxWidth().padding(28.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Box(
            Modifier
                .size(44.dp)
                .background(colors.raised, RoundedCornerShape(11.dp))
                .border(1.dp, colors.border, RoundedCornerShape(11.dp)),
            contentAlignment = Alignment.Center,
        ) {
            Icon(icon, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(20.dp))
        }
        Spacer(Modifier.height(10.dp))
        Text(title, style = VaneSubtitle, color = colors.text)
        if (subtitle.isNotEmpty()) {
            Spacer(Modifier.height(4.dp))
            Text(subtitle, style = VaneLabel, color = colors.textFaint)
        }
        if (action != null) {
            Spacer(Modifier.height(14.dp))
            action()
        }
    }
}

@Composable
fun VaneConfirmDialog(
    title: String,
    message: String,
    confirmLabel: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
    danger: Boolean = true,
) {
    val colors = LocalVaneColors.current
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
        title = { Text(title, style = VaneSubtitle, color = colors.text) },
        text = { Text(message, style = VaneBody, color = colors.textMuted) },
        confirmButton = {
            TextButton(onClick = onConfirm) {
                Text(
                    confirmLabel,
                    style = VaneLabel.copy(fontWeight = FontWeight.SemiBold),
                    color = if (danger) colors.danger else colors.accent,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("取消", style = VaneLabel, color = colors.textMuted)
            }
        },
    )
}

/** Dual-series (download + upload) smooth Bezier sparkline matching Desktop flagship telemetry. */
@Composable
fun Sparkline(samples: List<SpeedSample>, modifier: Modifier = Modifier, height: Dp = 44.dp) {
    val colors = LocalVaneColors.current
    if (samples.isEmpty()) {
        Box(modifier.fillMaxWidth().height(height))
        return
    }
    val peak = samples.maxOfOrNull { maxOf(it.downBps, it.upBps) }?.coerceAtLeast(1024L) ?: 1024L
    Canvas(modifier = modifier.fillMaxWidth().height(height)) {
        val padBottom = 2.dp.toPx()
        val usableH = (size.height - 5.dp.toPx()).coerceAtLeast(4f)
        val stepX = if (samples.size <= 1) size.width else size.width / (samples.size - 1)

        fun pointAt(index: Int, value: Long): Offset {
            val ratio = (value.toFloat() / peak.toFloat()).coerceIn(0f, 1f)
            return Offset(
                x = index * stepX,
                y = size.height - padBottom - ratio * usableH,
            )
        }

        fun buildSmoothPath(points: List<Offset>): Path {
            val path = Path()
            if (points.isEmpty()) return path
            path.moveTo(points.first().x, points.first().y)
            for (i in 1 until points.size) {
                val prev = points[i - 1]
                val curr = points[i]
                val midX = (prev.x + curr.x) * 0.5f
                path.cubicTo(midX, prev.y, midX, curr.y, curr.x, curr.y)
            }
            return path
        }

        val upPoints = samples.mapIndexed { idx, s -> pointAt(idx, s.upBps) }
        val downPoints = samples.mapIndexed { idx, s -> pointAt(idx, s.downBps) }

        val downLine = buildSmoothPath(downPoints)
        val downFill = Path().apply {
            addPath(downLine)
            lineTo(downPoints.last().x, size.height)
            lineTo(downPoints.first().x, size.height)
            close()
        }

        // Baseline rule
        drawLine(
            color = colors.border.copy(alpha = 0.6f),
            start = Offset(0f, size.height - padBottom),
            end = Offset(size.width, size.height - padBottom),
            strokeWidth = 0.8.dp.toPx(),
        )

        drawPath(
            downFill,
            brush = Brush.verticalGradient(
                colors = listOf(colors.ok.copy(alpha = 0.24f), colors.ok.copy(alpha = 0.01f)),
            ),
        )

        // Upload dashed secondary line (info blue)
        val upLine = buildSmoothPath(upPoints)
        drawPath(
            upLine,
            color = colors.info.copy(alpha = 0.72f),
            style = Stroke(
                width = 1.2.dp.toPx(),
                cap = StrokeCap.Round,
                join = StrokeJoin.Round,
                pathEffect = PathEffect.dashPathEffect(floatArrayOf(4.dp.toPx(), 3.dp.toPx()), 0f),
            ),
        )

        // Download primary smooth stroke (emerald)
        drawPath(
            downLine,
            color = colors.ok,
            style = Stroke(width = 1.8.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
        )

        val endPt = downPoints.last()
        drawCircle(color = colors.ok.copy(alpha = 0.28f), radius = 4.5.dp.toPx(), center = endPt)
        drawCircle(color = colors.ok, radius = 2.2.dp.toPx(), center = endPt)
    }
}

@Composable
fun VaneRule(modifier: Modifier = Modifier) {
    val colors = LocalVaneColors.current
    Box(modifier.fillMaxWidth().height(1.dp).background(colors.border))
}

@Composable
fun VaneKeyValue(
    label: String,
    value: String,
    modifier: Modifier = Modifier,
    valueColor: Color? = null,
    monoValue: Boolean = false,
) {
    val colors = LocalVaneColors.current
    Row(
        modifier = modifier.fillMaxWidth().padding(vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            label,
            style = VaneLabel,
            color = colors.textMuted,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            value,
            style = if (monoValue) VaneMono else VaneTnumLabel,
            color = valueColor ?: colors.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            textAlign = TextAlign.End,
            modifier = Modifier.weight(1f),
        )
    }
}

fun healthLabel(health: String): String = when (health) {
    "ok" -> "已接管"
    "degraded" -> "降级"
    "error" -> "异常"
    else -> "未接管"
}

fun formatRate(bytesPerSecond: Long): String {
    val value = bytesPerSecond.coerceAtLeast(0)
    return when {
        value < 1024 -> "$value B/s"
        value < 1024L * 1024L -> String.format(Locale.US, "%.1f KB/s", value / 1024.0)
        else -> String.format(Locale.US, "%.2f MB/s", value / (1024.0 * 1024.0))
    }
}

fun formatBytes(bytes: Long): String {
    val value = bytes.coerceAtLeast(0)
    return when {
        value < 1024 -> "$value B"
        value < 1024L * 1024L -> String.format(Locale.US, "%.1f KB", value / 1024.0)
        value < 1024L * 1024L * 1024L -> String.format(Locale.US, "%.1f MB", value / (1024.0 * 1024.0))
        else -> String.format(Locale.US, "%.2f GB", value / (1024.0 * 1024.0 * 1024.0))
    }
}

fun formatDelay(ms: Int): String = if (ms <= 0) "—" else "$ms ms"

fun formatDurationMs(ms: Long): String {
    val v = ms.coerceAtLeast(0)
    return when {
        v < 1000L -> "${v}ms"
        v < 60_000L -> String.format(Locale.US, "%.1fs", v / 1000.0)
        v < 3_600_000L -> "${v / 60_000L}m${(v % 60_000L) / 1000L}s"
        else -> "${v / 3_600_000L}h${(v % 3_600_000L) / 60_000L}m"
    }
}

fun formatTimeOfDay(epochMillis: Long): String {
    if (epochMillis <= 0L) return ""
    val fmt = SimpleDateFormat("HH:mm:ss", Locale.getDefault())
    return fmt.format(Date(epochMillis))
}

fun middleTruncate(text: String, maxChars: Int = 34, tailChars: Int = 12): String {
    if (text.length <= maxChars || maxChars <= tailChars + 2) return text
    val headLen = (maxChars - tailChars - 1).coerceAtLeast(1)
    return "${text.take(headLen)}…${text.takeLast(tailChars)}"
}

fun formatRelativeTime(epochMillis: Long, nowMillis: Long = System.currentTimeMillis()): String {
    if (epochMillis <= 0L) return "—"
    val sec = ((nowMillis - epochMillis) / 1000L).coerceAtLeast(0L)
    return when {
        sec < 10L -> "刚刚"
        sec < 60L -> "$sec 秒前"
        sec < 3_600L -> "${sec / 60L} 分钟前"
        sec < 86_400L -> "${sec / 3_600L} 小时前"
        sec < 30L * 86_400L -> "${sec / 86_400L} 天前"
        else -> SimpleDateFormat("MM-dd HH:mm", Locale.getDefault()).format(Date(epochMillis))
    }
}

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

/** Show only the host portion of a subscription URL so paths and tokens stay hidden on screen. */
fun formatMaskedHost(rawUrl: String): String {
    val trimmed = rawUrl.trim()
    if (trimmed.isEmpty()) return ""
    return runCatching {
        val host = java.net.URI(trimmed).host
        if (!host.isNullOrBlank()) host else ""
    }.getOrDefault("").ifEmpty {
        trimmed.replace(Regex("^[a-z]+://", RegexOption.IGNORE_CASE), "")
            .replace(Regex("[/?#].*$"), "")
            .ifEmpty { trimmed }
    }
}

private val appIconCache = ConcurrentHashMap<String, ImageBitmap>()

/** Lazily loads and caches an installed app icon without blocking UI composition. */
@Composable
fun VaneAppIcon(
    packageName: String,
    size: Dp = 28.dp,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val context = LocalContext.current
    var bitmap by remember(packageName) { mutableStateOf(appIconCache[packageName]) }

    LaunchedEffect(packageName) {
        if (bitmap != null || packageName.isBlank()) return@LaunchedEffect
        val loaded = withContext(Dispatchers.IO) {
            runCatching {
                val drawable = context.packageManager.getApplicationIcon(packageName)
                val px = 72
                val bmp = Bitmap.createBitmap(px, px, Bitmap.Config.ARGB_8888)
                val canvas = AndroidCanvas(bmp)
                drawable.setBounds(0, 0, px, px)
                drawable.draw(canvas)
                bmp.asImageBitmap()
            }.getOrNull()
        }
        if (loaded != null) {
            appIconCache[packageName] = loaded
            bitmap = loaded
        }
    }

    val shape = RoundedCornerShape(7.dp)
    if (bitmap != null) {
        Image(
            bitmap = bitmap!!,
            contentDescription = null,
            modifier = modifier
                .size(size)
                .clip(shape),
        )
    } else {
        Box(
            modifier = modifier
                .size(size)
                .clip(shape)
                .background(colors.raised, shape)
                .border(1.dp, colors.border, shape),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                VaneIcons.Apps,
                contentDescription = null,
                tint = colors.textFaint,
                modifier = Modifier.size(size * 0.55f),
            )
        }
    }
}

@Composable
fun VaneColumn(
    modifier: Modifier = Modifier,
    spacing: Dp = 10.dp,
    content: @Composable () -> Unit,
) {
    Column(modifier = modifier, verticalArrangement = Arrangement.spacedBy(spacing)) {
        content()
    }
}
