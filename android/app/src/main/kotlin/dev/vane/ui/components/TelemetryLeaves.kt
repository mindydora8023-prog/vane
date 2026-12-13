package dev.vane.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Row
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

internal const val SPARKLINE_WINDOW_SECONDS = 300
internal const val SPARKLINE_MAX_RENDER_POINTS = 60

internal fun downsampleSparklinePoints(
    raw: List<Long>,
    maxPoints: Int = SPARKLINE_MAX_RENDER_POINTS,
): List<Long> {
    if (raw.size <= maxPoints || maxPoints <= 1) return raw
    return List(maxPoints) { bucketIdx ->
        val start = (bucketIdx * raw.size) / maxPoints
        val end = (((bucketIdx + 1) * raw.size) / maxPoints)
            .coerceAtLeast(start + 1)
            .coerceAtMost(raw.size)
        var sum = 0L
        var maxInBucket = 0L
        for (i in start until end) {
            val v = raw[i].coerceAtLeast(0L)
            sum += v
            if (v > maxInBucket) maxInBucket = v
        }
        val avg = sum / (end - start)
        (avg * 7L + maxInBucket * 3L) / 10L
    }
}

/**
 * Borderless 18.dp 5-minute (300s) smooth cubic Bezier throughput sparkline card across all postures.
 * Curve left/right endpoints align strictly on the 20.dp text axis of Header and Footer.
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
            initialHistory.takeLast(SPARKLINE_WINDOW_SECONDS).forEach { s ->
                samples.add(s.downBps to s.upBps)
            }
        }
    }

    LaunchedEffect(tick.timestamp) {
        if (tick.timestamp > 0L) {
            samples.add(tick.downBps to tick.upBps)
            while (samples.size > SPARKLINE_WINDOW_SECONDS) {
                samples.removeAt(0)
            }
        }
    }

    val todayTotal = (tick.todayDown + tick.todayUp).coerceAtLeast(0L)
    val sessionTotal = (tick.sessionDown + tick.sessionUp).coerceAtLeast(0L)
    val peakDownBps = maxOf(
        tick.downBps,
        samples.maxOfOrNull { it.first } ?: 0L,
    ).coerceAtLeast(0L)
    val lineColor = colors.accent

    VaneGroupedCard(modifier = Modifier.clearAndSetSemantics {}) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 20.dp, end = 20.dp, top = 16.dp, bottom = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "实时吞吐",
                style = VaneTypo.tabular(
                    size = 13.sp,
                    weight = FontWeight.Medium,
                    color = colors.textSecondary,
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Text(
                text = "今日 ${VaneFormatters.formatBytes(todayTotal)} · 会话 ${VaneFormatters.formatBytes(sessionTotal)}",
                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                maxLines = 1,
            )
        }

        Canvas(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .height(56.dp),
        ) {
            val w = size.width
            val h = size.height
            if (w <= 0f || h <= 0f) return@Canvas

            val rawDown = if (samples.size >= 2) {
                samples.map { it.first.coerceAtLeast(0L) }
            } else {
                val cur = tick.downBps.coerceAtLeast(0L)
                listOf(cur, cur)
            }
            val downValues = downsampleSparklinePoints(rawDown, SPARKLINE_MAX_RENDER_POINTS)
            val scalePeak = downValues.maxOrNull()?.coerceAtLeast(64L * 1024L)?.toFloat() ?: (64f * 1024f)
            val strokePx = 1.75.dp.toPx()
            val halfStroke = strokePx * 0.5f
            val topPad = 4f
            val botPad = 3f
            val usableH = (h - topPad - botPad).coerceAtLeast(1f)
            val usableW = (w - strokePx).coerceAtLeast(1f)
            val stepX = usableW / (downValues.size - 1).coerceAtLeast(1)
            val maxY = (h - 2f).coerceAtLeast(2f)

            val coords = downValues.mapIndexed { idx, v ->
                val x = halfStroke + idx * stepX
                val norm = (v.toFloat() / scalePeak).coerceIn(0f, 1f)
                val y = (topPad + usableH * (1f - norm)).coerceIn(2f, maxY)
                x to y
            }

            val strokePath = Path()
            val fillPath = Path()
            val (x0, y0) = coords.first()
            strokePath.moveTo(x0, y0)
            fillPath.moveTo(x0, h)
            fillPath.lineTo(x0, y0)

            for (i in 0 until coords.size - 1) {
                val (px0, py0) = coords[i]
                val (px1, py1) = coords[i + 1]
                val midX = (px0 + px1) * 0.5f
                val cy0 = py0.coerceIn(2f, maxY)
                val cy1 = py1.coerceIn(2f, maxY)
                strokePath.cubicTo(midX, cy0, midX, cy1, px1, py1)
                fillPath.cubicTo(midX, cy0, midX, cy1, px1, py1)
            }

            fillPath.lineTo(coords.last().first, h)
            fillPath.close()

            drawPath(
                path = fillPath,
                brush = Brush.verticalGradient(
                    colorStops = arrayOf(
                        0.0f to lineColor.copy(alpha = 0.20f),
                        0.62f to lineColor.copy(alpha = 0.05f),
                        1.0f to Color.Transparent,
                    ),
                    startY = 0f,
                    endY = h,
                ),
            )
            drawPath(
                path = strokePath,
                color = lineColor,
                style = Stroke(
                    width = strokePx,
                    cap = StrokeCap.Round,
                    join = StrokeJoin.Round,
                ),
            )
        }

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 20.dp, end = 20.dp, top = 8.dp, bottom = 16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "近 5 分钟",
                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                maxLines = 1,
                modifier = Modifier.weight(1f),
            )
            Text(
                text = "峰值 ${VaneFormatters.formatRate(peakDownBps)}",
                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                maxLines = 1,
            )
        }
    }
}