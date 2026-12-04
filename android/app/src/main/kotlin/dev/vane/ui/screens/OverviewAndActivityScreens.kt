package dev.vane.ui.screens

// Overview and Activity.
//
// Overview is the only page that answers "is it working": one switch, the tunnel's own
// numbers, and the alerts that say why something is not. It is deliberately not a dashboard -
// a phone glance is two seconds, and the things worth a two-second read are the state, the
// rate and the one warning.
//
// Activity is the page that answers "what is happening": live connections, and the core's
// log. It is the only page that polls, and only while it is on screen.
//
// Both hide what the platform cannot do, keyed on the snapshot's capability block rather than
// on a build flag: a Windows-only row drawn on a phone would be a switch that silently does
// nothing.

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.Alert
import dev.vane.data.Connection
import dev.vane.data.LogLine
import dev.vane.data.Route
import dev.vane.data.VaneSnapshot
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.Sparkline
import dev.vane.ui.theme.StatusDot
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneCard
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneRule
import dev.vane.ui.theme.formatBytes
import dev.vane.ui.theme.formatDelay
import dev.vane.ui.theme.formatRate

/** Overview: the switch, the tunnel's numbers, the rates, and the warnings. */
@Composable
fun OverviewScreen(
    state: VaneUiState,
    compact: Boolean,
    onToggleTunnel: () -> Unit,
    onSetMode: (String) -> Unit,
    onOpenRoute: (String) -> Unit,
    onSelectTab: (dev.vane.state.VaneTab) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val snapshot = state.snapshot

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = androidx.compose.foundation.layout.PaddingValues(12.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item {
            TunnelCard(
                snapshot = snapshot,
                busy = state.busy == "切换接管",
                onToggle = onToggleTunnel,
            )
        }

        // Alerts come before the breakdown: a warning the user has to scroll past a chart to
        // find is a warning that was not shown.
        items(snapshot.alerts) { alert ->
            AlertRow(alert, onAction = { onSelectTab(dev.vane.state.VaneTab.Providers) })
        }

        item {
            VaneCard(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(12.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("接管方式", style = VaneLabel, color = colors.textFaint)
                        Spacer(Modifier.weight(1f))
                        Text(
                            snapshot.takeover.method.uppercase(),
                            style = VaneMono.copy(fontSize = 10.sp),
                            color = colors.textMuted,
                        )
                    }
                    Spacer(Modifier.height(6.dp))
                    // Only the entries the platform actually has. On Android that is the
                    // tunnel and the local port; a system-proxy row would have nothing to
                    // measure.
                    snapshot.entries.forEach { entry ->
                        Row(
                            Modifier.fillMaxWidth().padding(vertical = 3.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            StatusDot(
                                health = if (entry.status == "active") "ok" else "warning",
                                size = 5.dp,
                            )
                            Spacer(Modifier.width(7.dp))
                            Text(entry.label, style = VaneLabel, color = colors.text)
                            Spacer(Modifier.weight(1f))
                            Text(
                                entry.detail,
                                style = VaneMono.copy(fontSize = 10.sp),
                                color = colors.textMuted,
                            )
                        }
                    }
                }
            }
        }

        item {
            ModeCard(mode = snapshot.mode, onSetMode = onSetMode)
        }

        item {
            VaneCard(Modifier.fillMaxWidth()) {
                Column(Modifier.padding(12.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("吞吐", style = VaneLabel, color = colors.textFaint)
                        Spacer(Modifier.weight(1f))
                        Text(
                            "↓ ${formatRate(snapshot.speed.lastOrNull()?.downBps ?: 0)}" +
                                "  ↑ ${formatRate(snapshot.speed.lastOrNull()?.upBps ?: 0)}",
                            style = VaneMono.copy(fontSize = 11.sp),
                            color = colors.text,
                        )
                    }
                    Spacer(Modifier.height(8.dp))
                    if (snapshot.takeover.enabled) {
                        Sparkline(state.speedRing, height = if (compact) 30.dp else 42.dp)
                    } else {
                        Box(
                            Modifier.fillMaxWidth().height(if (compact) 30.dp else 42.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text("未接管，没有流量", style = VaneMono, color = colors.textFaint)
                        }
                    }
                    Spacer(Modifier.height(8.dp))
                    VaneRule()
                    Spacer(Modifier.height(6.dp))
                    Row {
                        Column(Modifier.weight(1f)) {
                            Text("今日下行", style = VaneLabel, color = colors.textFaint)
                            Text(formatBytes(snapshot.counters.downToday), style = VaneMono, color = colors.text)
                        }
                        Column(Modifier.weight(1f)) {
                            Text("今日上行", style = VaneLabel, color = colors.textFaint)
                            Text(formatBytes(snapshot.counters.upToday), style = VaneMono, color = colors.text)
                        }
                        Column(Modifier.weight(1f)) {
                            Text("连接数", style = VaneLabel, color = colors.textFaint)
                            Text("${snapshot.counters.activeConns}", style = VaneMono, color = colors.text)
                        }
                    }
                }
            }
        }

        if (snapshot.routes.isNotEmpty()) {
            item {
                Text(
                    "路由组",
                    style = VaneLabel,
                    color = colors.textFaint,
                    modifier = Modifier.padding(top = 2.dp),
                )
            }
            items(snapshot.routes) { route ->
                RouteSummary(route, onClick = { onOpenRoute(route.id) })
            }
        }

        item {
            Text(
                "核心 ${snapshot.version.ifEmpty { "—" }}  ·  实例 ${snapshot.instanceId.take(8)}",
                style = VaneMono.copy(fontSize = 10.sp),
                color = colors.textFaint,
                modifier = Modifier.padding(top = 2.dp),
            )
        }
    }
}

/** The switch, and the one sentence that says what it is doing. */
@Composable
private fun TunnelCard(snapshot: VaneSnapshot, busy: Boolean, onToggle: () -> Unit) {
    val colors = LocalVaneColors.current
    val up = snapshot.takeover.enabled

    VaneCard(Modifier.fillMaxWidth(), strong = up) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                Modifier.size(9.dp).background(
                    if (up) colors.ok else colors.textFaint,
                    CircleShape,
                ),
            )
            Spacer(Modifier.width(9.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    if (up) "VPN 已接管" else "VPN 未接管",
                    style = VaneBody.copy(fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                )
                Text(
                    if (up) {
                        "全部流量经 Vane；Vane 自身直连，不会成环。"
                    } else {
                        "核心已就绪，隧道未开启。"
                    },
                    style = VaneLabel,
                    color = colors.textMuted,
                )
            }
            Switch(
                checked = up,
                onCheckedChange = { onToggle() },
                enabled = !busy,
                colors = SwitchDefaults.colors(
                    checkedThumbColor = colors.bg,
                    checkedTrackColor = colors.ok,
                    uncheckedThumbColor = colors.textFaint,
                    uncheckedTrackColor = colors.raised,
                ),
            )
        }
    }
}

/** Rule / Global / Direct, as one row of three. */
@Composable
private fun ModeCard(mode: String, onSetMode: (String) -> Unit) {
    val colors = LocalVaneColors.current
    val options = listOf("rule" to "规则", "global" to "全局", "direct" to "直连")

    VaneCard(Modifier.fillMaxWidth()) {
        Row(Modifier.padding(3.dp).fillMaxWidth()) {
            options.forEach { (value, label) ->
                val active = mode == value
                Box(
                    Modifier
                        .weight(1f)
                        .background(
                            if (active) colors.accentSoft else Color.Transparent,
                            RoundedCornerShape(3.dp),
                        )
                        .clickable { onSetMode(value) }
                        .padding(vertical = 7.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        label,
                        style = VaneLabel,
                        color = if (active) colors.accent else colors.textMuted,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                    )
                }
            }
        }
    }
}

/** One alert: severity colour, the sentence, and no button that opens a page for nothing. */
@Composable
private fun AlertRow(alert: Alert, onAction: () -> Unit) {
    val colors = LocalVaneColors.current
    val (colour, soft) = when (alert.severity) {
        "critical" -> colors.danger to colors.dangerSoft
        "warning" -> colors.warn to colors.warnSoft
        else -> colors.accent to colors.accentSoft
    }

    Row(
        Modifier
            .fillMaxWidth()
            .background(soft, RoundedCornerShape(4.dp))
            .clickable(enabled = alert.action.isNotEmpty(), onClick = onAction)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(6.dp).background(colour, CircleShape))
        Spacer(Modifier.width(8.dp))
        Text(
            alert.message,
            style = VaneLabel,
            color = colors.text,
            modifier = Modifier.weight(1f),
        )
    }
}

/** A route group, compressed to the two facts worth a glance. */
@Composable
private fun RouteSummary(route: Route, onClick: () -> Unit) {
    val colors = LocalVaneColors.current
    VaneCard(Modifier.fillMaxWidth()) {
        Row(
            Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text(route.name, style = VaneBody, color = colors.text, maxLines = 1)
                Text(
                    if (route.isProxy) {
                        listOfNotNull(
                            route.policy.ifEmpty { null },
                            route.currentNode.ifEmpty { "未选择节点" },
                        ).joinToString(" · ")
                    } else {
                        route.action.uppercase()
                    },
                    style = VaneMono.copy(fontSize = 10.sp),
                    color = colors.textFaint,
                    maxLines = 1,
                )
            }
            if (route.isProxy) {
                Text(
                    formatDelay(route.currentDelay),
                    style = VaneMono,
                    color = if (route.currentDelay > 0) colors.ok else colors.textFaint,
                )
            }
            if (route.locked) {
                Spacer(Modifier.width(6.dp))
                VaneBadge(
                    "锁定",
                    if (route.lockEffective) colors.warn else colors.textFaint,
                    if (route.lockEffective) colors.warnSoft else colors.raised,
                )
            }
        }
    }
}

// --- Activity ----------------------------------------------------------------

/** Connections and the log, one at a time. */
@Composable
fun ActivityScreen(
    state: VaneUiState,
    onCloseConnection: (String) -> Unit,
    onCloseAll: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var subTab by remember { mutableStateOf(0) }
    var query by remember { mutableStateOf("") }
    val colors = LocalVaneColors.current

    Column(modifier.fillMaxSize()) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            listOf("连接", "日志").forEachIndexed { index, label ->
                val active = subTab == index
                Text(
                    label,
                    style = VaneLabel,
                    color = if (active) colors.accent else colors.textMuted,
                    modifier = Modifier
                        .background(
                            if (active) colors.accentSoft else Color.Transparent,
                            RoundedCornerShape(3.dp),
                        )
                        .clickable { subTab = index }
                        .padding(horizontal = 10.dp, vertical = 5.dp),
                )
                Spacer(Modifier.width(4.dp))
            }
            Spacer(Modifier.weight(1f))
            if (subTab == 0 && state.connections.items.isNotEmpty()) {
                Text(
                    "全部断开",
                    style = VaneLabel,
                    color = colors.danger,
                    modifier = Modifier
                        .clickable { onCloseAll() }
                        .padding(horizontal = 8.dp, vertical = 5.dp),
                )
            }
        }

        OutlinedTextField(
            value = query,
            onValueChange = { query = it },
            singleLine = true,
            placeholder = { Text("筛选主机、规则或应用", style = VaneLabel, color = colors.textFaint) },
            textStyle = VaneMono,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 2.dp),
        )

        if (subTab == 0) {
            val rows = state.connections.items.filter { row ->
                query.isBlank() ||
                    row.host.contains(query, ignoreCase = true) ||
                    row.rule.contains(query, ignoreCase = true) ||
                    row.process.contains(query, ignoreCase = true)
            }
            if (rows.isEmpty()) {
                EmptyHint(if (state.tunnelActive) "没有匹配的连接" else "未接管，连接列表为空")
            } else {
                LazyColumn(
                    Modifier.fillMaxSize(),
                    contentPadding = androidx.compose.foundation.layout.PaddingValues(12.dp),
                    verticalArrangement = Arrangement.spacedBy(1.dp),
                ) {
                    items(rows, key = { it.id }) { row ->
                        ConnectionRow(row, onClose = { onCloseConnection(row.id) })
                    }
                }
            }
        } else {
            val rows = state.logs.filter { query.isBlank() || it.message.contains(query, ignoreCase = true) }
            if (rows.isEmpty()) {
                EmptyHint("日志为空")
            } else {
                LazyColumn(
                    Modifier.fillMaxSize(),
                    contentPadding = androidx.compose.foundation.layout.PaddingValues(12.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    items(rows) { line -> LogRow(line) }
                }
            }
        }
    }
}

@Composable
private fun ConnectionRow(row: Connection, onClose: () -> Unit) {
    val colors = LocalVaneColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClose)
            .padding(vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(row.host, style = VaneMono, color = colors.text, maxLines = 1)
            Text(
                listOfNotNull(
                    row.process.ifEmpty { null },
                    row.rule.ifEmpty { null },
                    row.chain.ifEmpty { null },
                ).joinToString("  "),
                style = VaneMono.copy(fontSize = 10.sp),
                color = colors.textFaint,
                maxLines = 1,
            )
        }
        Text(
            "↑${formatBytes(row.up)} ↓${formatBytes(row.down)}",
            style = VaneMono.copy(fontSize = 10.sp),
            color = colors.textMuted,
        )
    }
}

@Composable
private fun LogRow(line: LogLine) {
    val colors = LocalVaneColors.current
    val colour = when (line.level.lowercase()) {
        "error" -> colors.danger
        "warning", "warn" -> colors.warn
        "debug" -> colors.textFaint
        else -> colors.textMuted
    }
    Text(line.render(), style = VaneMono.copy(fontSize = 10.sp), color = colour)
}

@Composable
private fun EmptyHint(text: String) {
    val colors = LocalVaneColors.current
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        Text(text, style = VaneMono, color = colors.textFaint)
    }
}
