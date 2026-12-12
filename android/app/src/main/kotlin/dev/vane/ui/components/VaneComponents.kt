package dev.vane.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo

/**
 * Strict Two-Tier Even Height Rulers & Flat Self-Drawn Controls (Craft Playbook §3):
 * - Standard tier: 38.dp (TextField / SecretField / SearchBar / SegmentedControl / Button)
 * - Compact tier:  30.dp (FilterChip / CompactButton / TargetCapsule)
 * - Switch:        40x22.dp (18.dp thumb, 2.dp padding)
 */
val VaneStandardHeight = 38.dp
val VaneCompactHeight = 30.dp
val VaneControlShape = RoundedCornerShape(8.dp)
val VaneCardShape = RoundedCornerShape(12.dp)

@Composable
fun VaneCard(
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = VaneTheme.colors
    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(VaneCardShape)
            .background(colors.surface)
            .border(1.dp, colors.border, VaneCardShape)
            .padding(14.dp),
        content = content,
    )
}

@Composable
fun VaneSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val colors = VaneTheme.colors
    val trackColor by animateColorAsState(
        targetValue = when {
            !enabled -> colors.raised
            checked -> colors.accent
            else -> colors.raised
        },
        animationSpec = tween(150),
        label = "switchTrack",
    )
    val thumbOffset by animateDpAsState(
        targetValue = if (checked) 20.dp else 2.dp,
        animationSpec = tween(150),
        label = "switchThumb",
    )
    val trackShape = RoundedCornerShape(11.dp)
    Box(
        modifier = modifier
            .size(width = 40.dp, height = 22.dp)
            .clip(trackShape)
            .background(trackColor)
            .border(
                width = 1.dp,
                color = if (checked && enabled) colors.accent else colors.borderStrong,
                shape = trackShape,
            )
            .clickable(
                enabled = enabled,
                role = Role.Switch,
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
            ) { onCheckedChange(!checked) },
        contentAlignment = Alignment.CenterStart,
    ) {
        Box(
            modifier = Modifier
                .offset(x = thumbOffset)
                .size(18.dp)
                .clip(CircleShape)
                .background(
                    when {
                        !enabled -> colors.textMuted
                        checked -> Color.White
                        colors.isDark -> Color(0xFFD5DAE2)
                        else -> Color.White
                    },
                )
                .border(
                    width = if (checked) 0.dp else 1.dp,
                    color = if (checked) Color.Transparent else colors.borderStrong,
                    shape = CircleShape,
                ),
        )
    }
}

enum class VaneButtonStyle { PRIMARY, SECONDARY, DANGER }

@Composable
fun VaneButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    style: VaneButtonStyle = VaneButtonStyle.SECONDARY,
    enabled: Boolean = true,
    icon: ImageVector? = null,
) {
    val colors = VaneTheme.colors
    val bgColor = when (style) {
        VaneButtonStyle.PRIMARY -> if (enabled) colors.textPrimary else colors.raised
        VaneButtonStyle.SECONDARY -> colors.raised
        VaneButtonStyle.DANGER -> colors.dangerSoft
    }
    val fgColor = when (style) {
        VaneButtonStyle.PRIMARY -> if (enabled) colors.surface else colors.textMuted
        VaneButtonStyle.SECONDARY -> if (enabled) colors.textPrimary else colors.textMuted
        VaneButtonStyle.DANGER -> if (enabled) colors.danger else colors.textMuted
    }
    val borderColor = when (style) {
        VaneButtonStyle.PRIMARY -> if (enabled) colors.textPrimary else colors.borderStrong
        VaneButtonStyle.SECONDARY -> colors.borderStrong
        VaneButtonStyle.DANGER -> colors.danger.copy(alpha = 0.35f)
    }

    Row(
        modifier = modifier
            .height(VaneStandardHeight)
            .clip(VaneControlShape)
            .background(bgColor)
            .border(1.dp, borderColor, VaneControlShape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center,
    ) {
        if (icon != null) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = fgColor,
                modifier = Modifier.size(16.dp),
            )
            if (text.isNotEmpty()) Spacer(Modifier.width(6.dp))
        }
        if (text.isNotEmpty()) {
            Text(
                text = text,
                style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = fgColor),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
fun VaneCompactButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
    danger: Boolean = false,
    icon: ImageVector? = null,
) {
    val colors = VaneTheme.colors
    val bgColor = if (danger) colors.dangerSoft else colors.raised
    val fgColor = when {
        !enabled -> colors.textMuted
        danger -> colors.danger
        else -> colors.textPrimary
    }
    val borderColor = if (danger) colors.danger.copy(alpha = 0.35f) else colors.borderStrong

    Row(
        modifier = modifier
            .height(VaneCompactHeight)
            .clip(VaneControlShape)
            .background(bgColor)
            .border(1.dp, borderColor, VaneControlShape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center,
    ) {
        if (icon != null) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = fgColor,
                modifier = Modifier.size(14.dp),
            )
            if (text.isNotEmpty()) Spacer(Modifier.width(5.dp))
        }
        if (text.isNotEmpty()) {
            Text(
                text = text,
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = fgColor),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
fun VaneFilterChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = VaneTheme.colors
    val bg = if (selected) colors.textPrimary else colors.raised
    val fg = if (selected) colors.surface else colors.textSecondary
    val border = if (selected) colors.textPrimary else colors.borderStrong

    Box(
        modifier = modifier
            .height(VaneCompactHeight)
            .clip(VaneControlShape)
            .background(bg)
            .border(1.dp, border, VaneControlShape)
            .clickable(role = Role.Tab, onClick = onClick)
            .padding(horizontal = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = fg),
            maxLines = 1,
        )
    }
}

/**
 * Concentric 38.dp segmented control: outer radius 9.dp, inner padding 3.dp, segment radius 6.dp.
 */
@Composable
fun <T> VaneSegmentedControl(
    options: List<Pair<T, String>>,
    selected: T,
    onSelect: (T) -> Unit,
    modifier: Modifier = Modifier,
    compact: Boolean = false,
) {
    val colors = VaneTheme.colors
    val outerShape = RoundedCornerShape(9.dp)
    val innerShape = RoundedCornerShape(6.dp)
    val barHeight = if (compact) VaneCompactHeight else VaneStandardHeight

    Row(
        modifier = modifier
            .height(barHeight)
            .clip(outerShape)
            .background(colors.raised)
            .border(1.dp, colors.borderStrong, outerShape)
            .padding(3.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        options.forEach { (value, title) ->
            val isSelected = value == selected
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    .clip(innerShape)
                    .background(if (isSelected) colors.surface else Color.Transparent)
                    .then(
                        if (isSelected) Modifier.border(1.dp, colors.borderStrong, innerShape) else Modifier,
                    )
                    .clickable(role = Role.Tab) { onSelect(value) }
                    .padding(horizontal = 8.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = title,
                    style = VaneTypo.tabular(
                        size = if (compact) 12.sp else 13.sp,
                        weight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                        color = if (isSelected) colors.textPrimary else colors.textSecondary,
                    ),
                    maxLines = 1,
                )
            }
        }
    }
}

/**
 * Self-drawn 38.dp flat input field with optional top single-line label.
 */
@Composable
fun VaneTextField(
    value: String,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    label: String? = null,
    placeholder: String = "",
    asciiMono: Boolean = false,
    keyboardType: KeyboardType = KeyboardType.Text,
) {
    val colors = VaneTheme.colors
    var focused by remember { mutableStateOf(false) }

    Column(modifier = modifier) {
        if (!label.isNullOrBlank()) {
            Text(
                text = label,
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(bottom = 5.dp),
            )
        }
        val textStyle = if (asciiMono) {
            VaneTypo.asciiMono(size = 13.sp, color = colors.textPrimary)
        } else {
            VaneTypo.tabular(size = 13.sp, color = colors.textPrimary)
        }
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            textStyle = textStyle,
            cursorBrush = SolidColor(colors.textPrimary),
            keyboardOptions = KeyboardOptions(keyboardType = keyboardType),
            modifier = Modifier.onFocusChanged { focused = it.isFocused },
            decorationBox = { innerTextField ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(VaneStandardHeight)
                        .clip(VaneControlShape)
                        .background(colors.raised)
                        .border(
                            width = 1.dp,
                            color = if (focused) colors.textPrimary else colors.borderStrong,
                            shape = VaneControlShape,
                        )
                        .padding(horizontal = 11.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                        if (value.isEmpty() && placeholder.isNotEmpty()) {
                            Text(
                                text = placeholder,
                                style = if (asciiMono) {
                                    VaneTypo.asciiMono(size = 12.sp, color = colors.textMuted)
                                } else {
                                    VaneTypo.tabular(size = 13.sp, color = colors.textMuted)
                                },
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        innerTextField()
                    }
                }
            },
        )
    }
}

/**
 * Self-drawn 38.dp flat password/secret field matching [VaneTextField] height pixel-for-pixel.
 */
@Composable
fun VaneSecretField(
    value: String,
    onValueChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    label: String? = null,
    placeholder: String = "",
) {
    val colors = VaneTheme.colors
    var focused by remember { mutableStateOf(false) }
    var visible by remember { mutableStateOf(false) }

    Column(modifier = modifier) {
        if (!label.isNullOrBlank()) {
            Text(
                text = label,
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(bottom = 5.dp),
            )
        }
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            textStyle = VaneTypo.asciiMono(size = 13.sp, color = colors.textPrimary),
            cursorBrush = SolidColor(colors.textPrimary),
            visualTransformation = if (visible) VisualTransformation.None else PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
            modifier = Modifier.onFocusChanged { focused = it.isFocused },
            decorationBox = { innerTextField ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(VaneStandardHeight)
                        .clip(VaneControlShape)
                        .background(colors.raised)
                        .border(
                            width = 1.dp,
                            color = if (focused) colors.textPrimary else colors.borderStrong,
                            shape = VaneControlShape,
                        )
                        .padding(start = 11.dp, end = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                        if (value.isEmpty() && placeholder.isNotEmpty()) {
                            Text(
                                text = placeholder,
                                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        innerTextField()
                    }
                    Box(
                        modifier = Modifier
                            .size(28.dp)
                            .clip(RoundedCornerShape(6.dp))
                            .clickable { visible = !visible },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = if (visible) VaneIcons.EyeOff else VaneIcons.Eye,
                            contentDescription = if (visible) "隐藏密钥" else "显示密钥",
                            tint = colors.textSecondary,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                }
            },
        )
    }
}

@Composable
fun VaneSearchBar(
    query: String,
    onQueryChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
) {
    val colors = VaneTheme.colors
    var focused by remember { mutableStateOf(false) }

    BasicTextField(
        value = query,
        onValueChange = onQueryChange,
        singleLine = true,
        textStyle = VaneTypo.tabular(size = 13.sp, color = colors.textPrimary),
        cursorBrush = SolidColor(colors.textPrimary),
        modifier = modifier.onFocusChanged { focused = it.isFocused },
        decorationBox = { innerTextField ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(VaneStandardHeight)
                    .clip(VaneControlShape)
                    .background(colors.raised)
                    .border(
                        width = 1.dp,
                        color = if (focused) colors.textPrimary else colors.borderStrong,
                        shape = VaneControlShape,
                    )
                    .padding(horizontal = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(
                    imageVector = VaneIcons.Search,
                    contentDescription = null,
                    tint = colors.textMuted,
                    modifier = Modifier.size(16.dp),
                )
                Spacer(Modifier.width(8.dp))
                Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                    if (query.isEmpty()) {
                        Text(
                            text = placeholder,
                            style = VaneTypo.tabular(size = 13.sp, color = colors.textMuted),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    innerTextField()
                }
                if (query.isNotEmpty()) {
                    Box(
                        modifier = Modifier
                            .size(24.dp)
                            .clip(RoundedCornerShape(6.dp))
                            .clickable { onQueryChange("") },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = VaneIcons.Close,
                            contentDescription = "清除搜索",
                            tint = colors.textSecondary,
                            modifier = Modifier.size(14.dp),
                        )
                    }
                }
            }
        },
    )
}

/**
 * Two-end aligned key-value row (Craft Playbook §4): left label gets `weight(1f)`
 * so labels never wrap due to a hardcoded narrow width, while right value stays anchored.
 */
@Composable
fun VaneKeyValueRow(
    label: String,
    value: String,
    asciiValue: Boolean = false,
    showDivider: Boolean = true,
) {
    val colors = VaneTheme.colors
    Column(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = label,
                style = VaneTypo.tabular(size = 13.sp, color = colors.textSecondary),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Spacer(Modifier.width(12.dp))
            Text(
                text = value,
                style = if (asciiValue) {
                    VaneTypo.asciiMono(size = 12.sp, weight = FontWeight.Medium, color = colors.textPrimary)
                } else {
                    VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.textPrimary)
                },
                maxLines = 1,
            )
        }
        if (showDivider) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(1.dp)
                    .background(colors.border),
            )
        }
    }
}
