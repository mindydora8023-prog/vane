package dev.vane.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.font.FontWeight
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
 * Craft Playbook §1.3: ONLY leaf components in this file subscribe to 1Hz `tickFlow`.
 * Page roots (`VaneAppShell`, `ProxyScreen`, `ConnectionsScreen`, `ConfigScreen`)
 * NEVER collect `tickFlow`, eliminating whole-screen 1Hz recompositions.
 */
@Composable
fun SpeedTickerLeaf(
    tickFlow: StateFlow<TickDto>,
    compact: Boolean = false,
) {
    val tick by tickFlow.collectAsStateWithLifecycle()
    val colors = VaneTheme.colors

    Row(
        modifier = Modifier
            .height(VaneCompactHeight)
            .widthIn(min = if (compact) 128.dp else 156.dp)
            .clip(VaneControlShape)
            .background(colors.raised)
            .border(1.dp, colors.borderStrong, VaneControlShape)
            .padding(horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = "↓ ${VaneFormatters.formatRate(tick.downBps)}",
            style = VaneTypo.tabular(size = 11.sp, weight = FontWeight.Medium, color = colors.textPrimary),
            maxLines = 1,
        )
        Spacer(Modifier.width(8.dp))
        Text(
            text = "↑ ${VaneFormatters.formatRate(tick.upBps)}",
            style = VaneTypo.tabular(size = 11.sp, weight = FontWeight.Normal, color = colors.textSecondary),
            maxLines = 1,
        )
    }
}

@Composable
fun ActiveConnCountLeaf(
    tickFlow: StateFlow<TickDto>,
) {
    val tick by tickFlow.collectAsStateWithLifecycle()
    val colors = VaneTheme.colors
    if (tick.activeConns <= 0) return
    Text(
        text = "${tick.activeConns}",
        style = VaneTypo.tabular(size = 11.sp, weight = FontWeight.SemiBold, color = colors.textSecondary),
        maxLines = 1,
    )
}

/**
 * 60-second live throughput card + Canvas sparkline for InnerLandscape left column.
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

    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = "下行速率",
                    style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                )
                Text(
                    text = VaneFormatters.formatRate(tick.downBps),
                    style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                )
            }
            Column(horizontalAlignment = Alignment.End) {
                Text(
                    text = "上行速率",
                    style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                )
                Text(
                    text = VaneFormatters.formatRate(tick.upBps),
                    style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                )
            }
        }

        Spacer(Modifier.height(10.dp))

        val downColor = colors.accent
        val upColor = colors.textMuted.copy(alpha = 0.65f)
        val gridColor = colors.border

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(52.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(colors.raised)
                .border(1.dp, colors.border, RoundedCornerShape(8.dp))
                .padding(horizontal = 6.dp, vertical = 6.dp),
        ) {
            Canvas(modifier = Modifier.fillMaxWidth().height(40.dp)) {
                val w = size.width
                val h = size.height
                drawLine(
                    color = gridColor,
                    start = Offset(0f, h * 0.5f),
                    end = Offset(w, h * 0.5f),
                    strokeWidth = 1f,
                )
                val pts = if (samples.size >= 2) samples.toList() else listOf(0L to 0L, 0L to 0L)
                val peak = pts.maxOf { maxOf(it.first, it.second) }.coerceAtLeast(1024L).toFloat()
                val stepX = w / (pts.size - 1).coerceAtLeast(1)

                val downPath = Path()
                val upPath = Path()
                pts.forEachIndexed { i, (dn, up) ->
                    val x = i * stepX
                    val yDn = h - (dn.toFloat() / peak).coerceIn(0f, 1f) * (h - 4f) - 2f
                    val yUp = h - (up.toFloat() / peak).coerceIn(0f, 1f) * (h - 4f) - 2f
                    if (i == 0) {
                        downPath.moveTo(x, yDn)
                        upPath.moveTo(x, yUp)
                    } else {
                        downPath.lineTo(x, yDn)
                        upPath.lineTo(x, yUp)
                    }
                }
                drawPath(upPath, color = upColor, style = Stroke(width = 1.4.dp.toPx(), cap = StrokeCap.Round))
                drawPath(downPath, color = downColor, style = Stroke(width = 2.dp.toPx(), cap = StrokeCap.Round))
            }
        }

        Spacer(Modifier.height(8.dp))

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "今日 ${VaneFormatters.formatBytes(tick.todayDown + tick.todayUp)}",
                style = VaneTypo.tabular(size = 11.sp, color = colors.textSecondary),
                modifier = Modifier.weight(1f),
            )
            Text(
                text = "活动 ${tick.activeConns} 连接",
                style = VaneTypo.tabular(size = 11.sp, color = colors.textSecondary),
            )
        }
    }
}
