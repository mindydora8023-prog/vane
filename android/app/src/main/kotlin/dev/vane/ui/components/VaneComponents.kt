package dev.vane.ui.components

import android.os.Build
import android.view.Display
import android.view.View
import android.view.ViewGroup
import android.view.Window
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.ScrollableState
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.math.roundToInt
import androidx.compose.ui.window.DialogWindowProvider
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo

/**
 * Tailscale / Apple Inset-Grouped Zero-Border Surface System:
 * - Grouped panel radius: 18.dp, 0.dp border
 * - Recessed groove height: 34.dp (concentric 10.dp outer -> 3.dp inset -> 7.dp floating thumb)
 * - Search slot height: 38.dp (10.dp radius, soft gray groove, 0.dp border)
 * - Hero VPN switch: 48 x 28.dp (24.dp circle thumb with soft 1.5.dp elevation)
 * - Setting row switch: 44 x 26.dp (22.dp circle thumb with soft 1.5.dp elevation)
 */
val VaneGroupedRadius = 18.dp
val VaneGroupedShape = RoundedCornerShape(VaneGroupedRadius)
val VaneSlotShape = RoundedCornerShape(10.dp)

fun groupedItemShape(index: Int, totalCount: Int): Shape = when {
    totalCount <= 1 -> VaneGroupedShape
    index == 0 -> RoundedCornerShape(topStart = VaneGroupedRadius, topEnd = VaneGroupedRadius)
    index == totalCount - 1 -> RoundedCornerShape(bottomStart = VaneGroupedRadius, bottomEnd = VaneGroupedRadius)
    else -> RectangleShape
}

@Composable
fun VaneGroupedCard(
    modifier: Modifier = Modifier,
    inSheet: Boolean = false,
    content: @Composable ColumnScope.() -> Unit,
) {
    val colors = VaneTheme.colors
    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(VaneGroupedShape)
            .background(if (inSheet) colors.sheetSurface else colors.surface),
        content = content,
    )
}

/**
 * Section header strictly aligned to the 16.dp left/right vertical baseline of card row content.
 */
@Composable
fun VaneSectionHeader(
    title: String,
    modifier: Modifier = Modifier,
    actionText: String? = null,
    onAction: (() -> Unit)? = null,
) {
    val colors = VaneTheme.colors
    val hasAction = !actionText.isNullOrBlank() && onAction != null
    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(
                start = 16.dp,
                end = if (hasAction) 10.dp else 16.dp,
                top = 4.dp,
                bottom = 7.dp,
            ),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = title,
            style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.textSecondary),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (!actionText.isNullOrBlank() && onAction != null) {
            Box(
                modifier = Modifier
                    .heightIn(min = 34.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .clickable(role = Role.Button, onClick = onAction)
                    .padding(horizontal = 8.dp, vertical = 4.dp),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = actionText,
                    style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.accent),
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
fun VaneInsetDivider(
    startIndent: Dp = 16.dp,
    endIndent: Dp = 16.dp,
) {
    val colors = VaneTheme.colors
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .padding(start = startIndent, end = endIndent)
            .height(0.5.dp)
            .background(colors.hairline),
    )
}

/**
 * 48 x 28.dp smooth borderless Hero VPN Switch (24.dp tactile thumb, #34C759 active track).
 */
@Composable
fun VaneHeroSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val colors = VaneTheme.colors
    val trackColor by animateColorAsState(
        targetValue = when {
            !enabled -> colors.switchOffTrack.copy(alpha = 0.65f)
            checked -> colors.connectedGreen
            else -> colors.switchOffTrack
        },
        animationSpec = tween(180),
        label = "heroSwitchTrack",
    )
    val thumbOffset by animateDpAsState(
        targetValue = if (checked) 22.dp else 2.dp,
        animationSpec = spring(
            dampingRatio = Spring.DampingRatioNoBouncy,
            stiffness = Spring.StiffnessMedium,
        ),
        label = "heroSwitchThumb",
    )
    Box(
        modifier = modifier
            .size(width = 48.dp, height = 28.dp)
            .clip(RoundedCornerShape(14.dp))
            .background(trackColor)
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
                .size(24.dp)
                .shadow(
                    elevation = 1.5.dp,
                    shape = CircleShape,
                    ambientColor = Color.Black.copy(alpha = 0.18f),
                    spotColor = Color.Black.copy(alpha = 0.22f),
                )
                .clip(CircleShape)
                .background(if (enabled) Color.White else Color.White.copy(alpha = 0.8f)),
        )
    }
}

/**
 * 44 x 26.dp smooth borderless setting row switch (22.dp tactile thumb, #34C759 active track).
 */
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
            !enabled -> colors.switchOffTrack.copy(alpha = 0.65f)
            checked -> colors.connectedGreen
            else -> colors.switchOffTrack
        },
        animationSpec = tween(180),
        label = "rowSwitchTrack",
    )
    val thumbOffset by animateDpAsState(
        targetValue = if (checked) 20.dp else 2.dp,
        animationSpec = spring(
            dampingRatio = Spring.DampingRatioNoBouncy,
            stiffness = Spring.StiffnessMedium,
        ),
        label = "rowSwitchThumb",
    )
    Box(
        modifier = modifier
            .size(width = 44.dp, height = 26.dp)
            .clip(RoundedCornerShape(13.dp))
            .background(trackColor)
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
                .size(22.dp)
                .shadow(
                    elevation = 1.5.dp,
                    shape = CircleShape,
                    ambientColor = Color.Black.copy(alpha = 0.18f),
                    spotColor = Color.Black.copy(alpha = 0.22f),
                )
                .clip(CircleShape)
                .background(if (enabled) Color.White else Color.White.copy(alpha = 0.8f)),
        )
    }
}

/**
 * Borderless recessed groove segmented control (34.dp default, concentric 10.dp -> 7.dp radii,
 * soft 1.5.dp floating slider elevation, zero border).
 */
/**
 * 120Hz HyperOS / iOS physical rubber-band overscroll + 1-swipe bottom-sheet top dismiss handoff:
 *
 * - Executes purely in the draw phase (`graphicsLayer { translationY }`) for zero recompositions.
 * - Inside `ModalBottomSheet` (`inBottomSheet = true`):
 *   - When the finger touches down while the list is ALREADY at the top (`!canScrollBackward`) and
 *     swipes downward (`dy > 0`), it hands off immediately on that FIRST swipe to `ModalBottomSheet`
 *     so the sheet drags and dismisses with zero dead swipes.
 *   - When scrolling or flinging UP from deeper in the list and hitting the top boundary in the same
 *     gesture, it cushions into an elastic top bounce without accidentally yanking the sheet closed;
 *     as soon as the finger lifts at the top, the very next downward swipe immediately dismisses.
 *   - Pulling up or flinging into the bottom boundary renders a responsive elastic pull-up & rebound.
 * - On main screens (`inBottomSheet = false`): renders smooth top & bottom rubber-band overscroll even
 *   when cards fit completely within the viewport height.
 */
fun Modifier.vaneSpringOverscroll(
    scrollableState: ScrollableState,
    inBottomSheet: Boolean = false,
): Modifier = composed {
    val density = LocalDensity.current
    val maxOverscrollPx = remember(density) { with(density) { 88.dp.toPx() } }
    val overscrollPx = remember { Animatable(0f) }
    val scope = rememberCoroutineScope()

    val gestureState = remember {
        object {
            var startedAtTop: Boolean = true
            var scrolledListDuringGesture: Boolean = false
            var handedOffToSheetDismiss: Boolean = false
        }
    }

    val reboundSpec = remember {
        spring<Float>(
            dampingRatio = Spring.DampingRatioNoBouncy,
            stiffness = 520f,
        )
    }

    val connection = remember(scrollableState, inBottomSheet, maxOverscrollPx) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (source != NestedScrollSource.UserInput) return Offset.Zero
                val cur = overscrollPx.value
                if (abs(cur) < 0.5f) return Offset.Zero

                if ((cur > 0f && available.y < 0f) || (cur < 0f && available.y > 0f)) {
                    val next = if (cur > 0f) {
                        (cur + available.y).coerceAtLeast(0f)
                    } else {
                        (cur + available.y).coerceAtMost(0f)
                    }
                    val consumedY = next - cur
                    scope.launch(start = CoroutineStart.UNDISPATCHED) {
                        overscrollPx.snapTo(next)
                    }
                    return Offset(0f, consumedY)
                }
                return Offset.Zero
            }

            override fun onPostScroll(
                consumed: Offset,
                available: Offset,
                source: NestedScrollSource,
            ): Offset {
                if (abs(consumed.y) > 0.5f) {
                    gestureState.scrolledListDuringGesture = true
                    gestureState.handedOffToSheetDismiss = false
                }
                val dy = available.y
                if (abs(dy) < 0.1f) return Offset.Zero

                if (source == NestedScrollSource.UserInput) {
                    if (inBottomSheet &&
                        dy > 0f &&
                        gestureState.startedAtTop &&
                        !gestureState.scrolledListDuringGesture &&
                        overscrollPx.value <= 0.5f
                    ) {
                        gestureState.handedOffToSheetDismiss = true
                        return Offset.Zero
                    }

                    if (dy < 0f) {
                        gestureState.handedOffToSheetDismiss = false
                    }

                    val cur = overscrollPx.value
                    val progress = (abs(cur) / maxOverscrollPx).coerceIn(0f, 1f)
                    val resistance = 0.52f * (1f - progress) * (1f - progress)
                    val next = (cur + dy * resistance).coerceIn(-maxOverscrollPx, maxOverscrollPx)
                    scope.launch(start = CoroutineStart.UNDISPATCHED) {
                        overscrollPx.snapTo(next)
                    }
                    return Offset(0f, dy)
                }

                // Never consume NestedScrollSource.SideEffect: returning Offset.Zero ensures
                // DefaultFlingBehavior aborts immediately on the first out-of-bounds frame and
                // forwards 100% of remaining velocity into onPostFling (preventing mid-air sheet
                // pauses and preserving full edge-bounce fling momentum).
                return Offset.Zero
            }

            override suspend fun onPreFling(available: Velocity): Velocity {
                if (abs(overscrollPx.value) >= 0.5f) {
                    scope.launch {
                        overscrollPx.animateTo(0f, reboundSpec)
                    }
                    return Velocity(0f, available.y)
                }
                return Velocity.Zero
            }

            override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
                if (inBottomSheet && gestureState.handedOffToSheetDismiss) {
                    return Velocity.Zero
                }
                val vy = available.y
                if (abs(vy) > 140f && abs(overscrollPx.value) < 2f) {
                    val impulse = (vy * 0.30f).coerceIn(-2400f, 2400f)
                    scope.launch {
                        overscrollPx.animateTo(
                            targetValue = 0f,
                            animationSpec = reboundSpec,
                            initialVelocity = impulse,
                        )
                    }
                } else if (abs(overscrollPx.value) >= 0.5f) {
                    scope.launch {
                        overscrollPx.animateTo(0f, reboundSpec)
                    }
                }
                return Velocity(0f, vy)
            }
        }
    }

    this
        .clipToBounds()
        .pointerInput(scrollableState, inBottomSheet) {
            awaitPointerEventScope {
                var wasAnyPressed = false
                while (true) {
                    val event = awaitPointerEvent(PointerEventPass.Initial)
                    val anyPressed = event.changes.any { it.pressed }
                    if (anyPressed && !wasAnyPressed) {
                        gestureState.startedAtTop = !scrollableState.canScrollBackward
                        gestureState.scrolledListDuringGesture = false
                        gestureState.handedOffToSheetDismiss = false
                        if (inBottomSheet && gestureState.startedAtTop && abs(overscrollPx.value) > 0f) {
                            scope.launch(start = CoroutineStart.UNDISPATCHED) {
                                overscrollPx.snapTo(0f)
                            }
                        }
                    } else if (!anyPressed && wasAnyPressed) {
                        if (abs(overscrollPx.value) >= 0.5f) {
                            scope.launch {
                                withFrameNanos {}
                                if (!overscrollPx.isRunning && abs(overscrollPx.value) >= 0.5f) {
                                    overscrollPx.animateTo(0f, reboundSpec)
                                }
                            }
                        }
                    }
                    wasAnyPressed = anyPressed
                }
            }
        }
        .nestedScroll(connection)
        .graphicsLayer {
            translationY = overscrollPx.value
        }
}

@Composable
fun <T> VaneSegmentedControl(
    options: List<Pair<T, String>>,
    selected: T,
    onSelect: (T) -> Unit,
    modifier: Modifier = Modifier,
    height: Dp = 34.dp,
    onCard: Boolean = false,
) {
    val colors = VaneTheme.colors
    val density = LocalDensity.current
    val outerShape = RoundedCornerShape(10.dp)
    val innerShape = RoundedCornerShape(7.dp)
    val trackBg = if (onCard) colors.cardGroove else colors.groove
    val count = options.size.coerceAtLeast(1)
    val selectedIndex = options.indexOfFirst { it.first == selected }.let { if (it >= 0) it else 0 }

    var innerWidthPx by remember { mutableIntStateOf(0) }
    val segmentWidthPx = innerWidthPx.toFloat() / count.toFloat()
    val segmentWidthDp = with(density) { (segmentWidthPx.coerceAtLeast(0f)).toDp() }
    val thumbOffsetPx by animateFloatAsState(
        targetValue = segmentWidthPx * selectedIndex,
        animationSpec = spring(
            dampingRatio = Spring.DampingRatioNoBouncy,
            stiffness = Spring.StiffnessMediumLow,
        ),
        label = "segmentedThumbOffsetPx",
    )

    Box(
        modifier = modifier
            .height(height)
            .clip(outerShape)
            .background(trackBg)
            .padding(3.dp)
            .onSizeChanged { innerWidthPx = it.width },
    ) {
        if (options.isNotEmpty() && innerWidthPx > 0) {
            Box(
                modifier = Modifier
                    .offset { IntOffset(thumbOffsetPx.roundToInt(), 0) }
                    .width(segmentWidthDp)
                    .fillMaxHeight()
                    .shadow(
                        elevation = 1.5.dp,
                        shape = innerShape,
                        ambientColor = Color.Black.copy(alpha = 0.14f),
                        spotColor = Color.Black.copy(alpha = 0.18f),
                    )
                    .clip(innerShape)
                    .background(colors.grooveThumb),
            )
        }

        Row(
            modifier = Modifier.fillMaxSize(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            options.forEach { (value, title) ->
                val isSelected = value == selected
                val labelColor by animateColorAsState(
                    targetValue = if (isSelected) colors.textPrimary else colors.textSecondary,
                    animationSpec = tween(160),
                    label = "segmentedLabelColor",
                )
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(innerShape)
                        .clickable(
                            role = Role.Tab,
                            interactionSource = remember { MutableInteractionSource() },
                            indication = null,
                        ) { onSelect(value) }
                        .padding(horizontal = 8.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = title,
                        style = VaneTypo.tabular(
                            size = if (height <= 32.dp) 12.sp else 13.sp,
                            weight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                            color = labelColor,
                        ),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

/**
 * 38.dp borderless soft gray search slot (10.dp radius, 0.dp border).
 */
@Composable
fun VaneSearchBar(
    query: String,
    onQueryChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    height: Dp = 38.dp,
    asciiUriKeyboard: Boolean = false,
) {
    val colors = VaneTheme.colors

    BasicTextField(
        value = query,
        onValueChange = onQueryChange,
        singleLine = true,
        keyboardOptions = if (asciiUriKeyboard) {
            KeyboardOptions(keyboardType = KeyboardType.Uri)
        } else {
            KeyboardOptions.Default
        },
        textStyle = VaneTypo.tabular(size = 14.sp, color = colors.textPrimary),
        cursorBrush = SolidColor(colors.accent),
        modifier = modifier,
        decorationBox = { innerTextField ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(height)
                    .clip(VaneSlotShape)
                    .background(colors.groove)
                    .padding(horizontal = 12.dp),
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
                            style = VaneTypo.tabular(size = 14.sp, color = colors.textMuted),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    innerTextField()
                }
                if (query.isNotEmpty()) {
                    Box(
                        modifier = Modifier
                            .size(34.dp)
                            .clip(CircleShape)
                            .clickable(role = Role.Button) { onQueryChange("") },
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

enum class VaneButtonStyle { PRIMARY, SECONDARY, DANGER }

/**
 * Borderless action button used inside bottom sheets and modals.
 */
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
        VaneButtonStyle.PRIMARY -> if (enabled) colors.accent else colors.groove
        VaneButtonStyle.SECONDARY -> colors.groove
        VaneButtonStyle.DANGER -> colors.dangerSoft
    }
    val fgColor = when (style) {
        VaneButtonStyle.PRIMARY -> if (enabled) Color.White else colors.textMuted
        VaneButtonStyle.SECONDARY -> if (enabled) colors.textPrimary else colors.textMuted
        VaneButtonStyle.DANGER -> if (enabled) colors.danger else colors.textMuted
    }

    Row(
        modifier = modifier
            .height(42.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(bgColor)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp),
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
                style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.SemiBold, color = fgColor),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/**
 * Borderless 40.dp input field for bottom sheet forms.
 * Strictly guards [VaneTypo.asciiMono] so non-ASCII placeholders always use sans-serif [VaneTypo.tabular].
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
    height: Dp = 40.dp,
    horizontalPadding: Dp = 12.dp,
) {
    val colors = VaneTheme.colors

    Column(modifier = modifier) {
        if (!label.isNullOrBlank()) {
            Text(
                text = label,
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(start = 4.dp, bottom = 5.dp),
            )
        }
        val useMonoInput = asciiMono && (value.isEmpty() || UiHumanizers.isPureAscii(value))
        val textStyle = if (useMonoInput) {
            VaneTypo.asciiMono(size = 13.sp, color = colors.textPrimary)
        } else {
            VaneTypo.tabular(size = 14.sp, color = colors.textPrimary)
        }
        val useMonoPlaceholder = asciiMono && UiHumanizers.isPureAscii(placeholder)
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            textStyle = textStyle,
            cursorBrush = SolidColor(colors.accent),
            keyboardOptions = KeyboardOptions(keyboardType = keyboardType),
            decorationBox = { innerTextField ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(height)
                        .clip(VaneSlotShape)
                        .background(colors.sheetSurface)
                        .padding(horizontal = horizontalPadding),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                        if (value.isEmpty() && placeholder.isNotEmpty()) {
                            Text(
                                text = placeholder,
                                style = if (useMonoPlaceholder) {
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
 * Borderless 40.dp secret field for bottom sheet forms, matching [VaneTextField] height.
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
    var visible by remember { mutableStateOf(false) }

    Column(modifier = modifier) {
        if (!label.isNullOrBlank()) {
            Text(
                text = label,
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(start = 4.dp, bottom = 5.dp),
            )
        }
        val useMonoPlaceholder = UiHumanizers.isPureAscii(placeholder)
        BasicTextField(
            value = value,
            onValueChange = onValueChange,
            singleLine = true,
            textStyle = VaneTypo.asciiMono(size = 13.sp, color = colors.textPrimary),
            cursorBrush = SolidColor(colors.accent),
            visualTransformation = if (visible) VisualTransformation.None else PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
            decorationBox = { innerTextField ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(40.dp)
                        .clip(VaneSlotShape)
                        .background(colors.sheetSurface)
                        .padding(start = 12.dp, end = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(modifier = Modifier.weight(1f), contentAlignment = Alignment.CenterStart) {
                        if (value.isEmpty() && placeholder.isNotEmpty()) {
                            Text(
                                text = placeholder,
                                style = if (useMonoPlaceholder) {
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
                    Box(
                        modifier = Modifier
                            .size(36.dp)
                            .clip(CircleShape)
                            .clickable(role = Role.Button) { visible = !visible },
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
fun VaneSheetDragHandle() {
    val view = LocalView.current
    LaunchedEffect(view) {
        val dialogWindow = (view.parent as? DialogWindowProvider)?.window
        if (dialogWindow != null) {
            applyWindowHighRefreshRate(window = dialogWindow, rootView = view)
        } else if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.VANILLA_ICE_CREAM) {
            requestHighFrameRateRecursive(view, 120f)
        }
    }
    val colors = VaneTheme.colors
    Box(
        modifier = Modifier
            .fillMaxWidth()
            .padding(top = 10.dp, bottom = 6.dp),
        contentAlignment = Alignment.Center,
    ) {
        Box(
            modifier = Modifier
                .size(width = 36.dp, height = 4.dp)
                .clip(CircleShape)
                .background(colors.chevron.copy(alpha = 0.55f)),
        )
    }
}

/**
 * Explicitly locks the highest refresh rate Display.Mode (120Hz on Xiaomi 18 Fold HyperOS)
 * matching current physical resolution, and overrides Android 15+ (API 35+) ARR power-saving /
 * 60Hz-normal frame rate category throttling on Compose host views.
 */
fun applyWindowHighRefreshRate(
    window: Window,
    rootView: View,
    fallbackDisplay: Display? = null,
) {
    @Suppress("DEPRECATION")
    val currentDisplay = fallbackDisplay
        ?: (if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) runCatching { rootView.display }.getOrNull() else null)
        ?: window.windowManager?.defaultDisplay

    var targetHz = 120f
    if (currentDisplay != null) {
        val activeMode = currentDisplay.mode
        val sameResModes = currentDisplay.supportedModes.filter {
            it.physicalWidth == activeMode.physicalWidth &&
                it.physicalHeight == activeMode.physicalHeight
        }
        val candidates = sameResModes.ifEmpty { currentDisplay.supportedModes.toList() }
        val maxFps = candidates.maxOfOrNull { it.refreshRate }
        if (maxFps != null) {
            val bestMode = candidates.firstOrNull {
                it.modeId == activeMode.modeId && it.refreshRate >= maxFps - 0.05f
            } ?: candidates.maxByOrNull { it.refreshRate }
            if (bestMode != null) {
                targetHz = bestMode.refreshRate
                val lp = window.attributes
                if (lp.preferredDisplayModeId != bestMode.modeId || lp.preferredRefreshRate != bestMode.refreshRate) {
                    lp.preferredDisplayModeId = bestMode.modeId
                    lp.preferredRefreshRate = bestMode.refreshRate
                    window.attributes = lp
                }
            }
        }
    }

    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.VANILLA_ICE_CREAM) {
        runCatching {
            window.setFrameRatePowerSavingsBalanced(false)
            requestHighFrameRateRecursive(rootView, targetHz)
            rootView.post { requestHighFrameRateRecursive(rootView, targetHz) }
        }
    }
}

private fun requestHighFrameRateRecursive(view: View, targetHz: Float) {
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.VANILLA_ICE_CREAM) {
        runCatching { view.setRequestedFrameRate(targetHz) }
        if (view is ViewGroup) {
            for (i in 0 until view.childCount) {
                view.getChildAt(i)?.let { child ->
                    requestHighFrameRateRecursive(child, targetHz)
                }
            }
        }
    }
}
