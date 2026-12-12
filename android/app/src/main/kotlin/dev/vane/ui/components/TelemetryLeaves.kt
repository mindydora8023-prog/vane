package dev.vane.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.vane.data.SpeedSampleDto
import dev.vane.data.TickDto
import dev.vane.data.VaneFormatters
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo
import kotlinx.coroutines.flow.StateFlow

/**
 * Strict 1Hz `tickFlow` leaf isolation:
 * - ONLY leaf composables in this file collect `tickFlow`, so page trees (`MainActivity`,
 *   `ProxyScreen`, `ConnectionsScreen`, `ConfigScreen`) never recompose every second.
 * - `clearAndSetSemantics {}` suppresses 1Hz `TYPE_WINDOW_CONTENT_CHANGED` accessibility
 *   invalidation bursts so third-party accessibility services (e.g. GKD / remote gesture tools
 *   with `notificationTimeout=0`) never stall the UI main thread dumping 27 KB semantics trees
 *   during touch and scroll gestures.
 */
@Composable
fun HeroSpeedSubtitleLeaf(
    tickFlow: StateFlow<TickDto>,
) {
    val tick by tickFlow.collectAsStateWithLifecycle()
    val colors = VaneTheme.colors
    Text(
        text = "↓ ${VaneFormatters.formatRate(tick.downBps)}  ·  ↑ ${VaneFormatters.formatRate(tick.upBps)}",
        style = VaneTypo.tabular(
            size = 13.sp,
            weight = FontWeight.Medium,
            color = colors.textSecondary,
        ),
        maxLines = 1,
        overflow = TextOverflow.Ellipsis,
        modifier = Modifier.clearAndSetSemantics {},
    )
}

@Composable
fun ActiveConnCountLeaf(
    tickFlow: StateFlow<TickDto>,
    selected: Boolean = false,
) {
    val tick by tickFlow.collectAsStateWithLifecycle()
    val colors = VaneTheme.colors
    if (tick.activeConns <= 0) return
    Text(
        text = "${tick.activeConns}",
        style = VaneTypo.tabular(
            size = 11.sp,
            weight = FontWeight.SemiBold,
            color = if (selected) colors.accent else colors.textMuted,
        ),
        maxLines = 1,
        modifier = Modifier.clearAndSetSemantics {},
    )
}

/**
 * Borderless 18.dp soft throughput micro-curve card for InnerLandscape left column.
 * Collects [tickFlow] strictly inside this leaf card.
 */
@Composable
fun TrafficSparklineCard(
    tickFlow: StateFlow<TickDto>,
    initialHistory: List<SpeedSampleDto>,
) {
    val tick by tickFlow.collectAsStateWithLifecycle()
    val colors = VaneTheme.colors

    val samples = remember { mutableStateListOf<Pair<Long, Long>>() }

    LaunchedEffect(initialHistory) {
        if (samples.isEmpty() && initialHistory.isNotEmpty()) {
            initialHistory.takeLast(60).forEach { s ->
                samples.add(s.downBps to s.upBps)
            }
        }
    }

    LaunchedEffect(tick.timestamp) {
        if (tick.timestamp > 0L) {
            samples.add(tick.downBps to tick.upBps)
            while (samples.size > 60) {
                samples.removeAt(0)
            }
        }
    }

    VaneGroupedCard(modifier = Modifier.clearAndSetSemantics {}) {
        Column(modifier = Modifier.padding(20.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = "实时吞吐",
                        style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = "↓ ${VaneFormatters.formatRate(tick.downBps)}",
                        style = VaneTypo.tabular(size = 17.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    )
                }
                Column(horizontalAlignment = Alignment.End) {
                    Text(
                        text = "上行",
                        style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                    )
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = "↑ ${VaneFormatters.formatRate(tick.upBps)}",
                        style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                    )
                }
            }

            Spacer(Modifier.height(14.dp))

            val lineColor = colors.accent
            val upColor = colors.textMuted.copy(alpha = 0.45f)

            Canvas(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(48.dp),
            ) {
                val w = size.width
                val h = size.height
                val pts = if (samples.size >= 2) samples.toList() else listOf(0L to 0L, 0L to 0L)
                val peak = pts.maxOf { maxOf(it.first, it.second) }.coerceAtLeast(1024L).toFloat()
                val stepX = w / (pts.size - 1).coerceAtLeast(1)

                val downStroke = Path()
                val downFill = Path()
                val upStroke = Path()

                pts.forEachIndexed { i, (dn, up) ->
                    val x = i * stepX
                    val yDn = h - (dn.toFloat() / peak).coerceIn(0f, 1f) * (h - 6f) - 3f
                    val yUp = h - (up.toFloat() / peak).coerceIn(0f, 1f) * (h - 6f) - 3f
                    if (i == 0) {
                        downStroke.moveTo(x, yDn)
                        downFill.moveTo(x, h)
                        downFill.lineTo(x, yDn)
                        upStroke.moveTo(x, yUp)
                    } else {
                        downStroke.lineTo(x, yDn)
                        downFill.lineTo(x, yDn)
                        upStroke.lineTo(x, yUp)
                    }
                }
                downFill.lineTo(w, h)
                downFill.close()

                drawPath(
                    path = downFill,
                    brush = Brush.verticalGradient(
                        colors = listOf(lineColor.copy(alpha = 0.18f), Color.Transparent),
                        startY = 0f,
                        endY = h,
                    ),
                )
                drawPath(
                    path = upStroke,
                    color = upColor,
                    style = Stroke(width = 1.3.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
                )
                drawPath(
                    path = downStroke,
                    color = lineColor,
                    style = Stroke(width = 2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round),
                )
            }

            Spacer(Modifier.height(12.dp))

            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "今日 ${VaneFormatters.formatBytes(tick.todayDown + tick.todayUp)}",
                    style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                    modifier = Modifier.weight(1f),
                )
                Text(
                    text = "${tick.activeConns} 条活动连接",
                    style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                )
            }
        }
    }
}