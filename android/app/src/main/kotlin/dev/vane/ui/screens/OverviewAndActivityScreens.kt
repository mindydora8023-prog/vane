package dev.vane.ui.screens

// Overview and Activity screens for Xiaomi 18 Fold's three postures:
//   - ExpandedLandscape (~860x608): 2-column balanced Overview cockpit
//   - CompactPortrait (~425x623) & ExpandedPortrait (~608x860): single-column fluid flow
//   - NodePickerBottomSheet: vector RegionFlags, batch exit verify, CN/spoof/WARP filters
//   - ActivityScreen: 4-tab view (实时 | 历史 | 按应用 | 日志) with full Inspector sheet

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.Alert
import dev.vane.data.BandwidthProbeStatus
import dev.vane.data.Connection
import dev.vane.data.ConnectionHistoryItem
import dev.vane.data.ExitProbeResult
import dev.vane.data.LogLine
import dev.vane.data.Node
import dev.vane.data.Provider
import dev.vane.data.Route
import dev.vane.data.VaneSnapshot
import dev.vane.data.VaneTickState
import dev.vane.state.VaneTab
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.DelayBadge
import dev.vane.ui.theme.FoldLayoutMode
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.RegionFlag
import dev.vane.ui.theme.Sparkline
import dev.vane.ui.theme.StatusDot
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneButton
import dev.vane.ui.theme.VaneButtonVariant
import dev.vane.ui.theme.VaneCaption
import dev.vane.ui.theme.VaneCard
import dev.vane.ui.theme.VaneConfirmDialog
import dev.vane.ui.theme.VaneEmptyState
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneKeyValue
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneRule
import dev.vane.ui.theme.VaneSearchBar
import dev.vane.ui.theme.VaneSegmentedControl
import dev.vane.ui.theme.VaneSubtitle
import dev.vane.ui.theme.cleanNodeDisplayName
import dev.vane.ui.theme.countryName
import dev.vane.ui.theme.formatBytes
import dev.vane.ui.theme.formatDurationMs
import dev.vane.ui.theme.formatRate
import dev.vane.ui.theme.formatRelativeTime
import dev.vane.ui.theme.formatTimeOfDay
import dev.vane.ui.theme.middleTruncate
import dev.vane.ui.theme.resolveCountryCode
import kotlinx.coroutines.flow.StateFlow

data class EffectiveExitInfo(
    val country: String,
    val colo: String,
    val ip: String,
    val warp: Boolean,
    val source: String,
    val isCn: Boolean,
    val isSpoof: Boolean,
    val flagCode: String,
)

fun effectiveExitOf(node: Node, cache: Map<String, ExitProbeResult>): EffectiveExitInfo {
    val cached = cache[node.name]
    val country = (cached?.country ?: node.exitCountry).trim().uppercase()
    val colo = (cached?.colo ?: node.exitColo).trim()
    val ip = (cached?.ip ?: node.exitIp).trim()
    val warp = cached?.warp ?: node.exitWarp
    val source = (cached?.source ?: node.exitSource).trim()
    val nameGuessed = resolveCountryCode(node.name, "")
    val isCn = country == "CN"
    val isSpoof = source == "probe" &&
        country.isNotEmpty() &&
        nameGuessed.isNotEmpty() &&
        country != nameGuessed
    val flagCode = if (country.length == 2) {
        if (country == "UK") "GB" else country
    } else {
        nameGuessed
    }
    return EffectiveExitInfo(country, colo, ip, warp, source, isCn, isSpoof, flagCode)
}

@Composable
fun OverviewScreen(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    layoutMode: FoldLayoutMode,
    onToggleTunnel: () -> Unit,
    onSetMode: (String) -> Unit,
    onSelectNode: (String, String) -> Unit,
    onSetPolicy: (String, String) -> Unit,
    onSetLock: (String, Boolean) -> Unit,
    onProbeSpeed: (String?) -> Unit,
    onProbeExit: (String) -> Unit,
    onProbeExitBatch: (String?, Boolean) -> Unit,
    onProbeBandwidthNode: (String) -> Unit,
    onProbeBandwidthGroup: (String) -> Unit,
    onCancelBandwidthProbe: () -> Unit,
    onOpenRoute: (String) -> Unit,
    onSelectTab: (VaneTab) -> Unit,
    onHandleAlert: (Alert) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val snapshot = state.snapshot
    val clipboard = LocalClipboardManager.current
    var pickingRouteId by remember { mutableStateOf<String?>(null) }

    val pickingRoute = remember(snapshot.routes, pickingRouteId) {
        snapshot.routes.firstOrNull { it.id == pickingRouteId }
    }

    if (layoutMode == FoldLayoutMode.ExpandedLandscape) {
        Row(modifier.fillMaxSize()) {
            LazyColumn(
                modifier = Modifier.weight(0.46f).fillMaxHeight(),
                contentPadding = PaddingValues(14.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                item {
                    TunnelCard(
                        snapshot = snapshot,
                        tunnelActive = state.tunnelActive,
                        busy = state.busy == "切换接管",
                        onToggle = onToggleTunnel,
                    )
                }
                item { ModeCard(mode = snapshot.mode, onSetMode = onSetMode) }
                item {
                    TelemetryCard(
                        tickFlow = tickFlow,
                        tunnelActive = state.tunnelActive,
                        compactHeight = true,
                        onOpenActivity = { onSelectTab(VaneTab.Activity) },
                    )
                }
                if (snapshot.providers.isNotEmpty()) {
                    item {
                        ProviderSummaryCard(
                            providers = snapshot.providers,
                            onClick = { onSelectTab(VaneTab.Providers) },
                        )
                    }
                }
                item { EntriesCard(snapshot = snapshot) }
            }

            Box(Modifier.width(1.dp).fillMaxHeight().background(colors.border))

            LazyColumn(
                modifier = Modifier.weight(0.54f).fillMaxHeight(),
                contentPadding = PaddingValues(14.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                items(snapshot.alerts) { alert ->
                    AlertRow(alert, onAction = { onHandleAlert(alert) })
                }
                item {
                    RoutesHeaderRow(
                        count = snapshot.routes.size,
                        speedBusy = state.busy == "测速",
                        batchBusy = state.batchProbing,
                        onProbeAll = { onProbeSpeed(null) },
                        onVerifyBatch = { onProbeExitBatch(null, false) },
                    )
                }
                if (snapshot.routes.isEmpty()) {
                    item {
                        VaneCard(Modifier.fillMaxWidth()) {
                            VaneEmptyState(
                                icon = VaneIcons.Routes,
                                title = "暂无路由组",
                                subtitle = "添加订阅源后即可自动生成或切换出口节点",
                            )
                        }
                    }
                } else {
                    items(snapshot.routes, key = { it.id }) { route ->
                        RouteSummary(
                            route = route,
                            tickFlow = tickFlow,
                            exitProbes = state.exitProbes,
                            onClick = {
                                if (route.isProxy) pickingRouteId = route.id else onOpenRoute(route.id)
                            },
                        )
                    }
                }
                item {
                    Text(
                        "核心 ${snapshot.version.ifEmpty { "—" }} · 实例 ${snapshot.instanceId.take(8)}",
                        style = VaneMono.copy(fontSize = 10.sp),
                        color = colors.textFaint,
                    )
                }
            }
        }
    } else {
        val compact = layoutMode == FoldLayoutMode.CompactPortrait
        LazyColumn(
            modifier = modifier.fillMaxSize(),
            contentPadding = PaddingValues(14.dp),
            verticalArrangement = Arrangement.spacedBy(11.dp),
        ) {
            item {
                TunnelCard(
                    snapshot = snapshot,
                    tunnelActive = state.tunnelActive,
                    busy = state.busy == "切换接管",
                    onToggle = onToggleTunnel,
                )
            }

            items(snapshot.alerts) { alert ->
                AlertRow(alert, onAction = { onHandleAlert(alert) })
            }

            item { ModeCard(mode = snapshot.mode, onSetMode = onSetMode) }

            item {
                TelemetryCard(
                    tickFlow = tickFlow,
                    tunnelActive = state.tunnelActive,
                    compactHeight = compact,
                    onOpenActivity = { onSelectTab(VaneTab.Activity) },
                )
            }

            if (snapshot.providers.isNotEmpty()) {
                item {
                    ProviderSummaryCard(
                        providers = snapshot.providers,
                        onClick = { onSelectTab(VaneTab.Providers) },
                    )
                }
            }

            item { EntriesCard(snapshot = snapshot) }

            if (snapshot.routes.isNotEmpty()) {
                item {
                    RoutesHeaderRow(
                        count = snapshot.routes.size,
                        speedBusy = state.busy == "测速",
                        batchBusy = state.batchProbing,
                        onProbeAll = { onProbeSpeed(null) },
                        onVerifyBatch = { onProbeExitBatch(null, false) },
                    )
                }
                items(snapshot.routes, key = { it.id }) { route ->
                    RouteSummary(
                        route = route,
                        tickFlow = tickFlow,
                        exitProbes = state.exitProbes,
                        onClick = {
                            if (route.isProxy) pickingRouteId = route.id else onOpenRoute(route.id)
                        },
                    )
                }
            }

            item {
                Text(
                    "核心 ${snapshot.version.ifEmpty { "—" }} · 实例 ${snapshot.instanceId.take(8)}",
                    style = VaneMono.copy(fontSize = 10.sp),
                    color = colors.textFaint,
                    modifier = Modifier.padding(top = 2.dp),
                )
            }
        }
    }

    if (pickingRoute != null) {
        NodePickerBottomSheet(
            route = pickingRoute,
            tickFlow = tickFlow,
            exitProbes = state.exitProbes,
            probingNodes = state.probingNodes,
            batchProbing = state.batchProbing,
            bandwidthProbe = state.snapshot.bandwidthProbe,
            busy = state.busy,
            onDismiss = { pickingRouteId = null },
            onSelectNode = { node -> onSelectNode(pickingRoute.id, node) },
            onSetPolicy = { policy -> onSetPolicy(pickingRoute.id, policy) },
            onSetLock = { locked -> onSetLock(pickingRoute.id, locked) },
            onProbeSpeed = { onProbeSpeed(pickingRoute.id) },
            onProbeExit = onProbeExit,
            onProbeExitBatch = { onProbeExitBatch(pickingRoute.id, true) },
            onProbeBandwidthNode = onProbeBandwidthNode,
            onProbeBandwidthGroup = { onProbeBandwidthGroup(pickingRoute.id) },
            onCancelBandwidthProbe = onCancelBandwidthProbe,
            onCopyIp = { ip -> clipboard.setText(AnnotatedString(ip)) },
            onManageRules = {
                val id = pickingRoute.id
                pickingRouteId = null
                onOpenRoute(id)
            },
        )
    }
}

@Composable
private fun TunnelCard(
    snapshot: VaneSnapshot,
    tunnelActive: Boolean,
    busy: Boolean,
    onToggle: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val up = tunnelActive

    VaneCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = if (up) colors.heroOkBg else colors.surface,
        borderColor = if (up) colors.heroOkBorder else colors.border,
    ) {
        Column {
            if (up) {
                Box(Modifier.fillMaxWidth().height(2.dp).background(colors.ok))
            }
            Row(
                Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    Modifier
                        .size(42.dp)
                        .clip(RoundedCornerShape(11.dp))
                        .background(if (up) colors.ok else colors.raised)
                        .clickable(enabled = !busy, onClick = onToggle),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        VaneIcons.Power,
                        contentDescription = null,
                        tint = if (up) Color.White else colors.textMuted,
                        modifier = Modifier.size(20.dp),
                    )
                }
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                        Text(
                            if (up) "VPN 已接管" else "VPN 未接管",
                            style = VaneSubtitle,
                            color = colors.text,
                        )
                        val modeLabel = when (snapshot.mode) {
                            "global" -> "全局"
                            "direct" -> "直连"
                            else -> "规则"
                        }
                        VaneBadge(
                            modeLabel,
                            if (up) colors.ok else colors.textMuted,
                            if (up) colors.okSoft else colors.raised,
                        )
                    }
                    Spacer(Modifier.height(2.dp))
                    Text(
                        if (up) {
                            "流量经 Vane 处理 · 本地直连防环路已开启"
                        } else {
                            "核心已就绪，点击右侧开关启动隧道"
                        },
                        style = VaneCaption,
                        color = colors.textMuted,
                    )
                }
                Switch(
                    checked = up,
                    onCheckedChange = { onToggle() },
                    enabled = !busy,
                    colors = SwitchDefaults.colors(
                        checkedThumbColor = Color.White,
                        checkedTrackColor = colors.ok,
                        uncheckedThumbColor = colors.textFaint,
                        uncheckedTrackColor = colors.raised,
                    ),
                )
            }
        }
    }
}

@Composable
private fun ModeCard(mode: String, onSetMode: (String) -> Unit) {
    VaneSegmentedControl(
        selected = mode,
        options = listOf("rule" to "规则分流", "global" to "全局代理", "direct" to "直接连接"),
        onSelect = onSetMode,
        modifier = Modifier.fillMaxWidth(),
    )
}

@Composable
private fun TelemetryCard(
    tickFlow: StateFlow<VaneTickState>,
    tunnelActive: Boolean,
    compactHeight: Boolean,
    onOpenActivity: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val last = tick.speed.lastOrNull()

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("实时吞吐", style = VaneLabel, color = colors.textMuted)
                Spacer(Modifier.weight(1f))
                Text(
                    "↓ ${formatRate(last?.downBps ?: 0)}",
                    style = VaneMono.copy(fontSize = 12.sp, fontWeight = FontWeight.Medium),
                    color = colors.accent,
                )
                Spacer(Modifier.width(10.dp))
                Text(
                    "↑ ${formatRate(last?.upBps ?: 0)}",
                    style = VaneMono.copy(fontSize = 12.sp, fontWeight = FontWeight.Medium),
                    color = colors.ok,
                )
            }
            Spacer(Modifier.height(10.dp))
            val chartHeight = if (compactHeight) 38.dp else 48.dp
            if (tunnelActive || tick.speed.any { it.downBps > 0 || it.upBps > 0 }) {
                Sparkline(samples = tick.speed, height = chartHeight)
            } else {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(chartHeight)
                        .background(colors.bg, RoundedCornerShape(8.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    Text("开启接管后显示流量曲线", style = VaneCaption, color = colors.textFaint)
                }
            }
            Spacer(Modifier.height(10.dp))
            VaneRule()
            Spacer(Modifier.height(8.dp))
            Row {
                Column(Modifier.weight(1f)) {
                    Text("今日下行", style = VaneCaption, color = colors.textFaint)
                    Spacer(Modifier.height(2.dp))
                    Text(
                        formatBytes(tick.counters.downToday),
                        style = VaneMono.copy(fontWeight = FontWeight.SemiBold),
                        color = colors.text,
                    )
                }
                Column(Modifier.weight(1f)) {
                    Text("今日上行", style = VaneCaption, color = colors.textFaint)
                    Spacer(Modifier.height(2.dp))
                    Text(
                        formatBytes(tick.counters.upToday),
                        style = VaneMono.copy(fontWeight = FontWeight.SemiBold),
                        color = colors.text,
                    )
                }
                Column(
                    Modifier
                        .weight(1f)
                        .clip(RoundedCornerShape(6.dp))
                        .clickable(onClick = onOpenActivity),
                ) {
                    Text("活动连接 →", style = VaneCaption, color = colors.accent)
                    Spacer(Modifier.height(2.dp))
                    Text(
                        "${tick.counters.activeConns}",
                        style = VaneMono.copy(fontWeight = FontWeight.SemiBold),
                        color = colors.text,
                    )
                }
            }
        }
    }
}

@Composable
private fun ProviderSummaryCard(providers: List<Provider>, onClick: () -> Unit) {
    val colors = LocalVaneColors.current
    val enabledCount = providers.count { it.enabled }
    val totalNodes = providers.filter { it.enabled }.sumOf { it.nodeCount }
    val metered = providers.firstOrNull { it.enabled && it.total > 0 }
    VaneCard(Modifier.fillMaxWidth()) {
        Column(
            Modifier
                .fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 14.dp, vertical = 11.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("订阅与节点池", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
                Text(
                    "$enabledCount/${providers.size} 启用 · $totalNodes 节点",
                    style = VaneMono.copy(fontSize = 11.sp),
                    color = colors.text,
                )
                Spacer(Modifier.width(4.dp))
                Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(14.dp))
            }
            if (metered != null) {
                Spacer(Modifier.height(7.dp))
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(4.dp)
                        .background(colors.raised, RoundedCornerShape(999.dp)),
                ) {
                    Box(
                        Modifier
                            .fillMaxWidth(metered.quotaFraction)
                            .fillMaxHeight()
                            .background(colors.accent, RoundedCornerShape(999.dp)),
                    )
                }
                Spacer(Modifier.height(4.dp))
                Row {
                    Text(metered.name, style = VaneCaption, color = colors.textFaint, modifier = Modifier.weight(1f))
                    Text(
                        "${formatBytes(metered.used)} / ${formatBytes(metered.total)}",
                        style = VaneMono.copy(fontSize = 10.sp),
                        color = colors.textMuted,
                    )
                }
            }
        }
    }
}

@Composable
private fun EntriesCard(snapshot: VaneSnapshot) {
    val colors = LocalVaneColors.current
    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("接管入口", style = VaneLabel, color = colors.textMuted)
                Spacer(Modifier.weight(1f))
                VaneBadge(snapshot.takeover.method.uppercase(), colors.accent, colors.accentSoft)
            }
            Spacer(Modifier.height(8.dp))
            snapshot.entries.forEach { entry ->
                Row(
                    Modifier.fillMaxWidth().padding(vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    StatusDot(health = entry.status, size = 6.dp)
                    Spacer(Modifier.width(8.dp))
                    Text(entry.label, style = VaneBody.copy(fontSize = 13.sp), color = colors.text)
                    Spacer(Modifier.weight(1f))
                    Text(
                        entry.detail,
                        style = VaneMono.copy(fontSize = 11.sp),
                        color = colors.textMuted,
                    )
                }
            }
        }
    }
}

@Composable
private fun RoutesHeaderRow(
    count: Int,
    speedBusy: Boolean,
    batchBusy: Boolean,
    onProbeAll: () -> Unit,
    onVerifyBatch: () -> Unit,
) {
    val colors = LocalVaneColors.current
    Row(
        Modifier.fillMaxWidth().padding(top = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text("路由组 ($count)", style = VaneLabel, color = colors.textMuted)
        Spacer(Modifier.weight(1f))
        VaneButton(
            text = if (batchBusy) "验真中…" else "批量验真",
            icon = VaneIcons.Globe,
            variant = VaneButtonVariant.Ghost,
            enabled = !batchBusy && count > 0,
            onClick = onVerifyBatch,
        )
        VaneButton(
            text = if (speedBusy) "测速中…" else "全部测速",
            icon = VaneIcons.Refresh,
            variant = VaneButtonVariant.Ghost,
            enabled = !speedBusy && count > 0,
            onClick = onProbeAll,
        )
    }
}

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
            .clip(RoundedCornerShape(10.dp))
            .background(soft)
            .border(1.dp, colour.copy(alpha = 0.28f), RoundedCornerShape(10.dp))
            .clickable(enabled = alert.action.isNotEmpty(), onClick = onAction)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(VaneIcons.Warning, contentDescription = null, tint = colour, modifier = Modifier.size(16.dp))
        Spacer(Modifier.width(9.dp))
        Text(
            alert.message,
            style = VaneLabel,
            color = colors.text,
            modifier = Modifier.weight(1f),
        )
        if (alert.action.isNotEmpty()) {
            Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colour, modifier = Modifier.size(15.dp))
        }
    }
}

@Composable
private fun RouteSummary(
    route: Route,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    onClick: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val live = tick.routeNodes[route.id]
    val liveNode = live?.node?.takeIf { it.isNotEmpty() } ?: route.currentNode
    val liveDelay = live?.delay ?: route.currentDelay
    val currentNodeObj = route.nodes.firstOrNull { it.name == liveNode || (liveNode.isEmpty() && it.selected) }
    val eff = currentNodeObj?.let { effectiveExitOf(it, exitProbes) }
    val flagCode = eff?.flagCode ?: if (liveNode.isNotEmpty()) resolveCountryCode(liveNode, "") else ""

    VaneCard(Modifier.fillMaxWidth()) {
        Row(
            Modifier
                .fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (route.isProxy && flagCode.isNotEmpty()) {
                RegionFlag(code = flagCode, width = 20.dp)
                Spacer(Modifier.width(10.dp))
            }
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    Text(
                        route.name,
                        style = VaneBody.copy(fontWeight = FontWeight.SemiBold),
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (route.locked) {
                        Icon(
                            VaneIcons.Lock,
                            contentDescription = "已锁定",
                            tint = if (route.lockEffective) colors.ok else colors.warn,
                            modifier = Modifier.size(12.dp),
                        )
                    }
                    if (eff != null) {
                        if (eff.isCn) {
                            VaneBadge("送中 CN", colors.danger, colors.dangerSoft)
                        } else if (eff.isSpoof) {
                            VaneBadge("伪装→${eff.country}", colors.warn, colors.warnSoft)
                        }
                        if (eff.warp) {
                            VaneBadge("WARP", colors.accent, colors.accentSoft)
                        }
                    }
                    if (currentNodeObj?.exitProbing == true) {
                        VaneBadge("验真中…", colors.accent, colors.accentSoft)
                    }
                }
                Spacer(Modifier.height(2.dp))
                Text(
                    if (route.isProxy) {
                        val policyName = when (route.policy) {
                            "auto" -> "自动"
                            "fallback" -> "故障转移"
                            "fixed" -> "固定"
                            else -> route.policy
                        }
                        val displayNode = if (liveNode.isNotEmpty()) {
                            cleanNodeDisplayName(liveNode)
                        } else {
                            "未选择节点"
                        }
                        listOfNotNull(policyName.ifEmpty { null }, displayNode).joinToString(" · ")
                    } else {
                        when (route.action) {
                            "direct" -> "直连 · ${route.ruleCount} 规则"
                            "reject" -> "拒绝 · ${route.ruleCount} 规则"
                            else -> route.action.uppercase()
                        }
                    },
                    style = VaneMono.copy(fontSize = 11.sp),
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (route.isProxy) {
                Spacer(Modifier.width(6.dp))
                DelayBadge(delay = liveDelay)
                Spacer(Modifier.width(6.dp))
            }
            Icon(
                VaneIcons.ChevronRight,
                contentDescription = null,
                tint = colors.textFaint,
                modifier = Modifier.size(16.dp),
            )
        }
    }
}

private fun formatBandwidthText(bps: Long): String {
    if (bps <= 0L) return ""
    val mb = bps.toDouble() / (1024.0 * 1024.0)
    return if (mb >= 1.0) "%.1f MB/s".format(mb) else "${bps / 1024} KB/s"
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
private fun NodePickerBottomSheet(
    route: Route,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    probingNodes: Set<String>,
    batchProbing: Boolean,
    bandwidthProbe: BandwidthProbeStatus,
    busy: String?,
    onDismiss: () -> Unit,
    onSelectNode: (String) -> Unit,
    onSetPolicy: (String) -> Unit,
    onSetLock: (Boolean) -> Unit,
    onProbeSpeed: () -> Unit,
    onProbeExit: (String) -> Unit,
    onProbeExitBatch: () -> Unit,
    onProbeBandwidthNode: (String) -> Unit,
    onProbeBandwidthGroup: () -> Unit,
    onCancelBandwidthProbe: () -> Unit,
    onCopyIp: (String) -> Unit,
    onManageRules: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val liveNode = tick.routeNodes[route.id]?.node?.takeIf { it.isNotEmpty() } ?: route.currentNode
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var search by remember(route.id) { mutableStateOf("") }
    var sortByDelay by remember(route.id) { mutableStateOf(false) }
    var hideFailed by remember(route.id) { mutableStateOf(false) }
    var nonCnOnly by remember(route.id) { mutableStateOf(false) }
    var regionFilter by remember(route.id) { mutableStateOf("ALL") }

    val regions = remember(route.nodes, exitProbes) {
        val counts = linkedMapOf<String, Int>()
        route.nodes.forEach { n ->
            val code = effectiveExitOf(n, exitProbes).flagCode.ifEmpty { "OTHER" }
            counts[code] = (counts[code] ?: 0) + 1
        }
        counts.entries.sortedByDescending { it.value }
    }

    val nodes = remember(route.nodes, exitProbes, search, sortByDelay, hideFailed, nonCnOnly, regionFilter) {
        var list = route.nodes
        if (hideFailed) list = list.filter { !it.failed }
        if (nonCnOnly) {
            list = list.filter {
                val eff = effectiveExitOf(it, exitProbes)
                !eff.isCn && !eff.isSpoof
            }
        }
        if (regionFilter != "ALL") {
            list = list.filter {
                val code = effectiveExitOf(it, exitProbes).flagCode.ifEmpty { "OTHER" }
                code == regionFilter
            }
        }
        if (search.isNotBlank()) {
            val needle = search.trim()
            list = list.filter { it.name.contains(needle, ignoreCase = true) }
        }
        if (sortByDelay) {
            list = list.sortedWith(
                compareBy<Node>(
                    { if (it.failed) 2 else if (it.delay > 0) 0 else 1 },
                    { if (it.delay > 0) it.delay else Int.MAX_VALUE },
                    { it.name },
                ),
            )
        }
        list
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = colors.surface,
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .imePadding()
                .padding(horizontal = 16.dp)
                .padding(bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(9.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(route.name, style = VaneSubtitle, color = colors.text)
                    Text(
                        cleanNodeDisplayName(liveNode.ifEmpty { "未选择节点" }),
                        style = VaneMono.copy(fontSize = 11.sp),
                        color = colors.textMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                VaneButton(
                    text = "规则",
                    variant = VaneButtonVariant.Ghost,
                    onClick = onManageRules,
                )
            }
            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                VaneButton(
                    text = if (busy == "测速") "测速中" else "测速",
                    icon = VaneIcons.Refresh,
                    enabled = busy != "测速",
                    onClick = onProbeSpeed,
                )
                VaneButton(
                    text = if (batchProbing) "验真中" else "批量验真",
                    icon = VaneIcons.Globe,
                    enabled = !batchProbing && route.nodes.isNotEmpty(),
                    onClick = onProbeExitBatch,
                )
                if (bandwidthProbe.running) {
                    VaneButton(
                        text = "停止 ${bandwidthProbe.completed}/${bandwidthProbe.total}",
                        icon = VaneIcons.Close,
                        variant = VaneButtonVariant.Danger,
                        onClick = onCancelBandwidthProbe,
                    )
                } else {
                    VaneButton(
                        text = "测带宽",
                        icon = VaneIcons.Gauge,
                        enabled = route.nodes.isNotEmpty(),
                        onClick = onProbeBandwidthGroup,
                    )
                }
            }

            VaneSearchBar(
                value = search,
                onValueChange = { search = it },
                placeholder = "搜索节点名…",
            )

            val keyedNodes = remember(nodes) { nodes.withStableKeys("picker") { it.name } }
            LazyColumn(
                Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false),
                verticalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                item(key = "picker_policy") {
                    VaneSegmentedControl(
                        selected = route.policy,
                        options = listOf("auto" to "自动", "fallback" to "故障转移", "fixed" to "固定"),
                        onSelect = onSetPolicy,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                item(key = "picker_lock") {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Icon(VaneIcons.Lock, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(14.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("锁定出口", style = VaneLabel, color = colors.text, modifier = Modifier.weight(1f))
                        if (route.locked) {
                            VaneBadge(
                                if (route.lockEffective) "生效中" else "未生效",
                                if (route.lockEffective) colors.ok else colors.warn,
                                if (route.lockEffective) colors.okSoft else colors.warnSoft,
                            )
                            Spacer(Modifier.width(8.dp))
                        }
                        Switch(
                            checked = route.locked,
                            onCheckedChange = onSetLock,
                            colors = SwitchDefaults.colors(
                                checkedThumbColor = Color.White,
                                checkedTrackColor = colors.accent,
                                uncheckedThumbColor = colors.textFaint,
                                uncheckedTrackColor = colors.raised,
                            ),
                        )
                    }
                }

                item(key = "picker_regions") {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        item {
                            val active = regionFilter == "ALL"
                            val shape = RoundedCornerShape(999.dp)
                            Text(
                                "全部 (${route.nodes.size})",
                                style = VaneCaption.copy(fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium),
                                color = if (active) colors.accent else colors.textMuted,
                                modifier = Modifier
                                    .clip(shape)
                                    .background(if (active) colors.accentSoft else colors.raised, shape)
                                    .border(1.dp, if (active) colors.accent.copy(alpha = 0.35f) else colors.border, shape)
                                    .clickable { regionFilter = "ALL" }
                                    .padding(horizontal = 9.dp, vertical = 4.dp),
                            )
                        }
                        items(regions, key = { it.key }) { (code, cnt) ->
                            val active = regionFilter == code
                            val shape = RoundedCornerShape(999.dp)
                            Row(
                                Modifier
                                    .clip(shape)
                                    .background(if (active) colors.accentSoft else colors.raised, shape)
                                    .border(1.dp, if (active) colors.accent.copy(alpha = 0.35f) else colors.border, shape)
                                    .clickable { regionFilter = if (active) "ALL" else code }
                                    .padding(horizontal = 8.dp, vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                if (code != "OTHER") {
                                    RegionFlag(code = code, width = 14.dp)
                                }
                                Text(
                                    "${if (code == "OTHER") "其他" else countryName(code)} $cnt",
                                    style = VaneCaption.copy(fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium),
                                    color = if (active) colors.accent else colors.textMuted,
                                )
                            }
                        }
                    }
                }

                item(key = "picker_filters") {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                        LazyRow(
                            Modifier.weight(1f),
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            item(key = "f_sort") {
                                VaneButton(
                                    text = if (sortByDelay) "延迟↑ ✓" else "延迟排序",
                                    icon = VaneIcons.Sort,
                                    variant = if (sortByDelay) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                    onClick = { sortByDelay = !sortByDelay },
                                )
                            }
                            item(key = "f_avail") {
                                VaneButton(
                                    text = if (hideFailed) "仅可用 ✓" else "滤超时",
                                    variant = if (hideFailed) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                    onClick = { hideFailed = !hideFailed },
                                )
                            }
                            item(key = "f_noncn") {
                                VaneButton(
                                    text = if (nonCnOnly) "非送中 ✓" else "非送中",
                                    variant = if (nonCnOnly) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                    onClick = { nonCnOnly = !nonCnOnly },
                                )
                            }
                        }
                        Text("${nodes.size}/${route.nodes.size}", style = VaneMono.copy(fontSize = 11.sp), color = colors.textFaint)
                    }
                }

                if (nodes.isEmpty()) {
                    item(key = "picker_empty") {
                        VaneEmptyState(
                            icon = VaneIcons.Search,
                            title = if (route.nodes.isEmpty()) "暂无可用节点" else "没有匹配的节点",
                        )
                    }
                } else {
                    items(keyedNodes, key = { it.first }) { (_, node) ->
                        val active = if (liveNode.isNotEmpty()) node.name == liveNode else node.selected
                        val eff = effectiveExitOf(node, exitProbes)
                        val probing = node.exitProbing || node.name in probingNodes
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(8.dp))
                                .background(if (active) colors.accentSoft else colors.bg)
                                .border(1.dp, if (active) colors.accent.copy(alpha = 0.35f) else colors.border, RoundedCornerShape(8.dp))
                                .clickable { onSelectNode(node.name) }
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            RegionFlag(code = eff.flagCode, width = 18.dp)
                            Spacer(Modifier.width(9.dp))
                            Column(Modifier.weight(1f)) {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                                    Text(
                                        cleanNodeDisplayName(node.name),
                                        style = VaneBody.copy(
                                            fontSize = 13.sp,
                                            fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                                        ),
                                        color = if (active) colors.accent else if (node.failed) colors.textFaint else colors.text,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f, fill = false),
                                    )
                                    if (eff.isCn) {
                                        VaneBadge("送中 CN", colors.danger, colors.dangerSoft)
                                    } else if (eff.isSpoof) {
                                        VaneBadge("伪装→${eff.country}", colors.warn, colors.warnSoft)
                                    }
                                    if (eff.warp) {
                                        VaneBadge("WARP", colors.accent, colors.accentSoft)
                                    }
                                }
                                val subParts = listOfNotNull(
                                    eff.country.ifEmpty { null },
                                    eff.colo.ifEmpty { null },
                                    eff.ip.ifEmpty { null },
                                )
                                if (subParts.isNotEmpty()) {
                                    Row(
                                        Modifier
                                            .then(
                                                if (eff.ip.isNotEmpty()) {
                                                    Modifier.clickable { onCopyIp(eff.ip) }
                                                } else {
                                                    Modifier
                                                },
                                            ),
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Text(
                                            subParts.joinToString(" · "),
                                            style = VaneMono.copy(fontSize = 10.sp),
                                            color = if (eff.source == "probe") colors.ok else colors.textFaint,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                }
                            }
                            Spacer(Modifier.width(6.dp))
                            if (node.bandwidthProbing) {
                                Text("测速中", style = VaneMono.copy(fontSize = 10.sp), color = colors.accent)
                                Spacer(Modifier.width(4.dp))
                            } else if (node.bandwidthBps > 0) {
                                val mb = node.bandwidthBps.toDouble() / (1024.0 * 1024.0)
                                val bwColor = when {
                                    mb >= 10.0 -> colors.ok
                                    mb >= 2.0 -> colors.warn
                                    else -> colors.danger
                                }
                                Text(
                                    formatBandwidthText(node.bandwidthBps),
                                    style = VaneMono.copy(fontSize = 10.sp),
                                    color = bwColor,
                                )
                                Spacer(Modifier.width(4.dp))
                            }
                            DelayBadge(node.delay, node.failed, node.refused, node.httpStatus)
                            Spacer(Modifier.width(4.dp))
                            Box(
                                Modifier
                                    .clip(CircleShape)
                                    .clickable(enabled = !bandwidthProbe.running) { onProbeBandwidthNode(node.name) }
                                    .padding(5.dp),
                            ) {
                                Icon(
                                    VaneIcons.Gauge,
                                    contentDescription = "测带宽",
                                    tint = if (node.bandwidthProbing) colors.accent else colors.textMuted,
                                    modifier = Modifier.size(15.dp),
                                )
                            }
                            Box(
                                Modifier
                                    .clip(CircleShape)
                                    .clickable(enabled = !probing) { onProbeExit(node.name) }
                                    .padding(5.dp),
                            ) {
                                Icon(
                                    VaneIcons.Globe,
                                    contentDescription = "实测出口",
                                    tint = if (probing) colors.accent else colors.textMuted,
                                    modifier = Modifier.size(15.dp),
                                )
                            }
                        }
                        VaneRule()
                    }
                }
            }
        }
    }
}

// --- Activity ----------------------------------------------------------------

private sealed interface InspectTarget {
    val host: String
    val network: String
    val process: String
    val rule: String
    val rulePayload: String
    val chain: String
    val routeGroup: String
    val destIp: String
    val destPort: String
    val sourceIp: String
    val up: Long
    val down: Long
    val liveId: String?
    val durationMs: Long?
    val error: String?
}

private data class LiveInspect(val c: Connection) : InspectTarget {
    override val host get() = c.host
    override val network get() = c.network
    override val process get() = c.process
    override val rule get() = c.rule
    override val rulePayload get() = c.rulePayload
    override val chain get() = c.chain
    override val routeGroup get() = c.routeGroup
    override val destIp get() = c.destIp
    override val destPort get() = c.destPort
    override val sourceIp get() = c.sourceIp
    override val up get() = c.up
    override val down get() = c.down
    override val liveId get() = c.id
    override val durationMs: Long? get() = null
    override val error: String? get() = null
}

private data class HistoryInspect(val h: ConnectionHistoryItem) : InspectTarget {
    override val host get() = h.host
    override val network get() = h.network
    override val process get() = h.process
    override val rule get() = h.rule
    override val rulePayload get() = h.rulePayload
    override val chain get() = h.chain
    override val routeGroup get() = h.routeGroup
    override val destIp get() = h.destIp
    override val destPort get() = h.destPort
    override val sourceIp get() = h.sourceIp
    override val up get() = h.upload
    override val down get() = h.download
    override val liveId get() = if (h.active) h.id else null
    override val durationMs get() = h.durationMs
    override val error get() = h.error.ifEmpty { null }
}

private data class AppTrafficSummary(
    val process: String,
    val count: Int,
    val down: Long,
    val up: Long,
    val assignedGroupId: String?,
)

private val IPV4_RE = Regex("^\\d{1,3}(\\.\\d{1,3}){3}$")
private fun isIpHost(host: String): Boolean = IPV4_RE.matches(host) || host.contains(':')

private fun suggestDomainSuffix(host: String): String? {
    if (host.isBlank() || isIpHost(host)) return null
    val parts = host.trim('.').split('.')
    return if (parts.size >= 2) parts.takeLast(2).joinToString(".") else null
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ActivityScreen(
    state: VaneUiState,
    onCloseConnection: (String) -> Unit,
    onCloseAll: () -> Unit,
    onClearHistory: () -> Unit,
    onAddRule: (String, String) -> Unit,
    onAddAppRule: (String, String) -> Unit,
    onCopied: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    var subTab by remember { mutableStateOf(0) } // 0: live, 1: history, 2: by-app, 3: logs
    var query by remember { mutableStateOf("") }
    var connFilter by remember { mutableStateOf("all") }
    var historyFilter by remember { mutableStateOf("all") }
    var logFilter by remember { mutableStateOf("all") }
    var sortByBytes by remember { mutableStateOf(false) }
    var paused by remember { mutableStateOf(false) }
    var pausedSnapshot by remember { mutableStateOf(state.connections.items) }
    var inspected by remember { mutableStateOf<InspectTarget?>(null) }
    var assigningApp by remember { mutableStateOf<String?>(null) }
    var confirmCloseAll by remember { mutableStateOf(false) }

    val liveSource = if (paused) pausedSnapshot else state.connections.items
    val colors = LocalVaneColors.current
    val clipboard = LocalClipboardManager.current

    Column(modifier.fillMaxSize()) {
        Column(
            Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            VaneSegmentedControl(
                selected = subTab,
                options = listOf(
                    0 to "实时 (${liveSource.size})",
                    1 to "历史 (${state.history.size})",
                    2 to "按应用",
                    3 to "日志 (${state.logs.size})",
                ),
                onSelect = { subTab = it },
                modifier = Modifier.fillMaxWidth(),
            )

            VaneSearchBar(
                value = query,
                onValueChange = { query = it },
                placeholder = when (subTab) {
                    2 -> "搜索应用或进程名…"
                    3 -> "筛选日志关键字…"
                    else -> "筛选主机、进程、规则或链路…"
                },
            )

            when (subTab) {
                0 -> {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        LazyRow(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(listOf("all" to "全部", "proxy" to "代理", "direct" to "直连", "reject" to "拒绝")) { (key, label) ->
                                FilterChipPill(label = label, active = connFilter == key) { connFilter = key }
                            }
                        }
                        FilterChipPill(
                            label = if (sortByBytes) "流量↓" else "默认序",
                            active = sortByBytes,
                        ) { sortByBytes = !sortByBytes }
                        FilterChipPill(
                            label = if (paused) "已暂停" else "暂停",
                            active = paused,
                        ) {
                            if (!paused) pausedSnapshot = state.connections.items
                            paused = !paused
                        }
                        if (liveSource.isNotEmpty()) {
                            VaneButton(
                                text = "断开",
                                variant = VaneButtonVariant.Danger,
                                onClick = { confirmCloseAll = true },
                            )
                        }
                    }
                }
                1 -> {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        LazyRow(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(
                                listOf(
                                    "all" to "全部",
                                    "proxy" to "代理",
                                    "direct" to "直连",
                                    "reject" to "拒绝",
                                    "error" to "失败",
                                ),
                            ) { (key, label) ->
                                FilterChipPill(label = label, active = historyFilter == key) { historyFilter = key }
                            }
                        }
                        if (state.history.isNotEmpty()) {
                            VaneButton(
                                text = "清空",
                                variant = VaneButtonVariant.Danger,
                                onClick = onClearHistory,
                            )
                        }
                    }
                }
                3 -> {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        items(listOf("all" to "全部", "error" to "Error", "warning" to "Warn", "info" to "Info", "debug" to "Debug")) { (key, label) ->
                            FilterChipPill(label = label, active = logFilter == key) { logFilter = key }
                        }
                    }
                }
            }
        }
        VaneRule()

        when (subTab) {
            0 -> {
                var rows = liveSource
                    .filter { row ->
                        when (connFilter) {
                            "direct" -> row.chain.contains("DIRECT", ignoreCase = true)
                            "reject" -> row.chain.contains("REJECT", ignoreCase = true)
                            "proxy" -> !row.chain.contains("DIRECT", ignoreCase = true) && !row.chain.contains("REJECT", ignoreCase = true)
                            else -> true
                        }
                    }
                    .filter { row ->
                        query.isBlank() ||
                            row.host.contains(query, ignoreCase = true) ||
                            row.rule.contains(query, ignoreCase = true) ||
                            row.process.contains(query, ignoreCase = true) ||
                            row.chain.contains(query, ignoreCase = true)
                    }
                if (sortByBytes) {
                    rows = rows.sortedByDescending { it.down + it.up }
                }

                if (rows.isEmpty()) {
                    VaneEmptyState(
                        icon = VaneIcons.Activity,
                        title = if (state.tunnelActive) "没有匹配的实时连接" else "未接管，连接列表为空",
                        subtitle = "短连接与已结束连接可在「历史」标签页中追踪",
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    val keyedLive = remember(rows) { rows.withStableKeys("live") { it.id } }
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(14.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        items(keyedLive, key = { it.first }) { (_, row) ->
                            ConnectionRow(row, onClick = { inspected = LiveInspect(row) })
                        }
                    }
                }
            }

            1 -> {
                val rows = state.history
                    .filter { row ->
                        when (historyFilter) {
                            "direct" -> row.chain.contains("DIRECT", ignoreCase = true)
                            "reject" -> row.chain.contains("REJECT", ignoreCase = true)
                            "error" -> row.error.isNotEmpty()
                            "proxy" -> !row.chain.contains("DIRECT", ignoreCase = true) && !row.chain.contains("REJECT", ignoreCase = true)
                            else -> true
                        }
                    }
                    .filter { row ->
                        query.isBlank() ||
                            row.host.contains(query, ignoreCase = true) ||
                            row.rule.contains(query, ignoreCase = true) ||
                            row.process.contains(query, ignoreCase = true) ||
                            row.chain.contains(query, ignoreCase = true) ||
                            row.error.contains(query, ignoreCase = true)
                    }

                if (rows.isEmpty()) {
                    VaneEmptyState(
                        icon = VaneIcons.Activity,
                        title = "暂无连接历史记录",
                        subtitle = "所有短连接、直连/拒绝与已关闭连接都会在此保留最近 500 条",
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    val keyedHist = remember(rows) { rows.withStableKeys("hist") { "${it.id}_${it.started}" } }
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(14.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        items(keyedHist, key = { it.first }) { (_, row) ->
                            HistoryRow(row, onClick = { inspected = HistoryInspect(row) })
                        }
                    }
                }
            }

            2 -> {
                val appRuleMap = remember(state.settings.local.appRules) {
                    state.settings.local.appRules.associateBy { it.process.lowercase() }
                }
                val summaries = remember(liveSource, state.history, appRuleMap, query) {
                    val map = linkedMapOf<String, AppTrafficSummary>()
                    fun accumulate(proc: String, down: Long, up: Long) {
                        val key = proc.trim()
                        if (key.isEmpty()) return
                        val prev = map[key]
                        if (prev == null) {
                            map[key] = AppTrafficSummary(
                                process = key,
                                count = 1,
                                down = down,
                                up = up,
                                assignedGroupId = appRuleMap[key.lowercase()]?.groupId,
                            )
                        } else {
                            map[key] = prev.copy(count = prev.count + 1, down = prev.down + down, up = prev.up + up)
                        }
                    }
                    liveSource.forEach { accumulate(it.process, it.down, it.up) }
                    state.history.forEach { if (!it.active) accumulate(it.process, it.download, it.upload) }
                    map.values
                        .filter { query.isBlank() || it.process.contains(query, ignoreCase = true) }
                        .sortedByDescending { it.down + it.up }
                }

                if (summaries.isEmpty()) {
                    VaneEmptyState(
                        icon = VaneIcons.Apps,
                        title = "暂无带进程名的流量记录",
                        subtitle = "连接产生后可一键将应用分流至指定路由组",
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    val groupNames = remember(state.snapshot.routes) {
                        state.snapshot.routes.associate { it.id to it.name }
                    }
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(14.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        items(summaries, key = { it.process }) { item ->
                            VaneCard(Modifier.fillMaxWidth()) {
                                Row(
                                    Modifier
                                        .fillMaxWidth()
                                        .clickable { assigningApp = item.process }
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Column(Modifier.weight(1f)) {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                            Text(
                                                item.process,
                                                style = VaneMono.copy(fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold),
                                                color = colors.text,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                            item.assignedGroupId?.let { gid ->
                                                VaneBadge(groupNames[gid] ?: gid, colors.accent, colors.accentSoft)
                                            }
                                        }
                                        Spacer(Modifier.height(2.dp))
                                        Text(
                                            "${item.count} 次连接 · ↓${formatBytes(item.down)} ↑${formatBytes(item.up)}",
                                            style = VaneMono.copy(fontSize = 10.5.sp),
                                            color = colors.textFaint,
                                        )
                                    }
                                    VaneBadge("分流", colors.textMuted, colors.raised)
                                }
                            }
                        }
                    }
                }
            }

            else -> {
                val rows = state.logs
                    .filter { logFilter == "all" || it.level.lowercase().startsWith(logFilter.take(4)) }
                    .filter { query.isBlank() || it.payload.contains(query, ignoreCase = true) }

                if (rows.isEmpty()) {
                    VaneEmptyState(
                        icon = VaneIcons.Activity,
                        title = "暂无内核日志",
                        subtitle = "开启隧道产生流量后实时日志会在此呈现",
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(14.dp),
                        verticalArrangement = Arrangement.spacedBy(5.dp),
                    ) {
                        items(rows) { line ->
                            LogRow(line) {
                                clipboard.setText(AnnotatedString(line.render()))
                                onCopied("日志行")
                            }
                        }
                    }
                }
            }
        }
    }

    inspected?.let { conn ->
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        ModalBottomSheet(
            onDismissRequest = { inspected = null },
            sheetState = sheetState,
            containerColor = colors.surface,
        ) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp)
                    .padding(bottom = 22.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Text(
                    conn.host.ifEmpty { conn.destIp.ifEmpty { "未知目标" } },
                    style = VaneSubtitle,
                    color = colors.text,
                    maxLines = 2,
                )
                VaneCard(Modifier.fillMaxWidth(), containerColor = colors.bg) {
                    Column(Modifier.padding(12.dp)) {
                        VaneKeyValue("网络协议", conn.network.uppercase().ifEmpty { "—" })
                        VaneKeyValue("来源应用", conn.process.ifEmpty { "未知进程" })
                        VaneKeyValue("命中规则", listOf(conn.rule, conn.rulePayload).filter { it.isNotEmpty() }.joinToString(", ").ifEmpty { "—" })
                        VaneKeyValue("出站链路", conn.chain.ifEmpty { "—" })
                        if (conn.routeGroup.isNotEmpty()) {
                            VaneKeyValue("路由组", conn.routeGroup)
                        }
                        if (conn.destIp.isNotEmpty()) {
                            val dst = if (conn.destPort.isNotEmpty()) "${conn.destIp}:${conn.destPort}" else conn.destIp
                            VaneKeyValue("目标地址", dst)
                        }
                        conn.durationMs?.let { dur ->
                            VaneKeyValue("持续时长", formatDurationMs(dur))
                        }
                        VaneKeyValue("流量统计", "↑ ${formatBytes(conn.up)}  ·  ↓ ${formatBytes(conn.down)}")
                        conn.error?.let { err ->
                            VaneKeyValue("失败原因", err, valueColor = colors.danger)
                        }
                    }
                }

                val targetHost = conn.host.ifEmpty { conn.destIp }
                if (state.snapshot.routes.isNotEmpty() && targetHost.isNotBlank()) {
                    val ruleText = if (isIpHost(targetHost)) {
                        val prefix = if (targetHost.contains(':')) 128 else 32
                        "IP-CIDR,$targetHost/$prefix"
                    } else {
                        "DOMAIN,$targetHost"
                    }
                    val suffixHost = suggestDomainSuffix(targetHost)
                    Text("一键添加分流规则 ($ruleText)", style = VaneLabel, color = colors.textMuted)
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        items(state.snapshot.routes, key = { it.id }) { route ->
                            VaneButton(
                                text = route.name,
                                variant = VaneButtonVariant.Secondary,
                                onClick = {
                                    onAddRule(route.id, ruleText)
                                    inspected = null
                                },
                            )
                        }
                    }
                    if (suffixHost != null) {
                        Text("按根域名 (DOMAIN-SUFFIX,$suffixHost)", style = VaneCaption, color = colors.textFaint)
                        LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(state.snapshot.routes, key = { "sfx_${it.id}" }) { route ->
                                VaneButton(
                                    text = route.name,
                                    variant = VaneButtonVariant.Ghost,
                                    onClick = {
                                        onAddRule(route.id, "DOMAIN-SUFFIX,$suffixHost")
                                        inspected = null
                                    },
                                )
                            }
                        }
                    }
                }

                if (state.snapshot.routes.isNotEmpty() && conn.process.isNotBlank()) {
                    Text("按应用分流 (${conn.process})", style = VaneLabel, color = colors.textMuted)
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        items(state.snapshot.routes, key = { "app_${it.id}" }) { route ->
                            VaneButton(
                                text = route.name,
                                variant = VaneButtonVariant.Secondary,
                                onClick = {
                                    onAddAppRule(route.id, conn.process)
                                    inspected = null
                                },
                            )
                        }
                    }
                }

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (targetHost.isNotBlank()) {
                        VaneButton(
                            text = "复制地址",
                            icon = VaneIcons.Copy,
                            modifier = Modifier.weight(1f),
                            onClick = {
                                clipboard.setText(AnnotatedString(targetHost))
                                onCopied(targetHost)
                            },
                        )
                    }
                    conn.liveId?.let { liveId ->
                        VaneButton(
                            text = "断开此连接",
                            icon = VaneIcons.Close,
                            variant = VaneButtonVariant.Danger,
                            modifier = Modifier.weight(1f),
                            onClick = {
                                onCloseConnection(liveId)
                                inspected = null
                            },
                        )
                    }
                }
            }
        }
    }

    assigningApp?.let { proc ->
        androidx.compose.material3.AlertDialog(
            onDismissRequest = { assigningApp = null },
            containerColor = colors.surface,
            title = { Text("设置应用分流", style = VaneSubtitle, color = colors.text) },
            text = {
                Column(
                    Modifier.verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(proc, style = VaneMono, color = colors.textMuted)
                    state.snapshot.routes.forEach { route ->
                        VaneButton(
                            text = "转发至「${route.name}」",
                            variant = VaneButtonVariant.Secondary,
                            modifier = Modifier.fillMaxWidth(),
                            onClick = {
                                onAddAppRule(route.id, proc)
                                assigningApp = null
                            },
                        )
                    }
                }
            },
            confirmButton = {
                androidx.compose.material3.TextButton(onClick = { assigningApp = null }) {
                    Text("关闭", style = VaneLabel, color = colors.textMuted)
                }
            },
        )
    }

    if (confirmCloseAll) {
        VaneConfirmDialog(
            title = "断开全部连接",
            message = "确定要断开当前全部 ${liveSource.size} 条活动连接吗？",
            confirmLabel = "全部断开",
            onConfirm = {
                confirmCloseAll = false
                onCloseAll()
            },
            onDismiss = { confirmCloseAll = false },
        )
    }
}

@Composable
private fun FilterChipPill(label: String, active: Boolean, onClick: () -> Unit) {
    val colors = LocalVaneColors.current
    val shape = RoundedCornerShape(999.dp)
    Text(
        label,
        style = VaneCaption.copy(fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium),
        color = if (active) colors.accent else colors.textMuted,
        modifier = Modifier
            .clip(shape)
            .background(if (active) colors.accentSoft else colors.raised, shape)
            .border(1.dp, if (active) colors.accent.copy(alpha = 0.35f) else colors.border, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 4.dp),
    )
}

@Composable
private fun ConnectionRow(row: Connection, onClick: () -> Unit) {
    val colors = LocalVaneColors.current
    VaneCard(Modifier.fillMaxWidth()) {
        Row(
            Modifier
                .fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                val hostDisplay = row.host.ifEmpty { row.destIp.ifEmpty { "—" } }
                Text(
                    middleTruncate(hostDisplay, maxChars = 34, tailChars = 12),
                    style = VaneMono.copy(fontSize = 12.5.sp, fontWeight = FontWeight.Medium),
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Spacer(Modifier.height(2.dp))
                Text(
                    listOfNotNull(
                        row.process.ifEmpty { null },
                        row.rule.ifEmpty { null },
                        row.chain.ifEmpty { null },
                        if (row.started > 0L) formatRelativeTime(row.started) else null,
                    ).joinToString(" · "),
                    style = VaneMono.copy(fontSize = 10.5.sp),
                    color = colors.textFaint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(8.dp))
            Column(horizontalAlignment = Alignment.End) {
                Text("↓ ${formatBytes(row.down)}", style = VaneMono.copy(fontSize = 11.sp), color = colors.accent)
                Text("↑ ${formatBytes(row.up)}", style = VaneMono.copy(fontSize = 10.sp), color = colors.textFaint)
            }
        }
    }
}

@Composable
private fun HistoryRow(row: ConnectionHistoryItem, onClick: () -> Unit) {
    val colors = LocalVaneColors.current
    val isShortLived = !row.active && row.durationMs in 1..1999
    VaneCard(Modifier.fillMaxWidth()) {
        Row(
            Modifier
                .fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                    val hostDisplay = row.host.ifEmpty { row.destIp.ifEmpty { "—" } }
                    Text(
                        middleTruncate(hostDisplay, maxChars = 32, tailChars = 12),
                        style = VaneMono.copy(fontSize = 12.5.sp, fontWeight = FontWeight.Medium),
                        color = if (row.error.isNotEmpty()) colors.danger else colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (row.active) {
                        VaneBadge("活跃", colors.ok, colors.okSoft)
                    } else if (row.error.isNotEmpty()) {
                        VaneBadge("失败", colors.danger, colors.dangerSoft)
                    } else if (isShortLived) {
                        VaneBadge("短连接", colors.warn, colors.warnSoft)
                    }
                }
                Spacer(Modifier.height(2.dp))
                Text(
                    listOfNotNull(
                        row.process.ifEmpty { null },
                        row.rule.ifEmpty { null },
                        row.chain.ifEmpty { null },
                        if (row.started > 0L) formatRelativeTime(row.started) else null,
                    ).joinToString(" · "),
                    style = VaneMono.copy(fontSize = 10.5.sp),
                    color = colors.textFaint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(8.dp))
            Column(horizontalAlignment = Alignment.End) {
                Text(
                    if (row.durationMs > 0) formatDurationMs(row.durationMs) else if (row.active) "进行中" else "—",
                    style = VaneMono.copy(fontSize = 11.sp, fontWeight = FontWeight.Medium),
                    color = colors.textMuted,
                )
                Text(
                    "↓${formatBytes(row.download)} ↑${formatBytes(row.upload)}",
                    style = VaneMono.copy(fontSize = 10.sp),
                    color = colors.textFaint,
                )
            }
        }
    }
}

@Composable
private fun LogRow(line: LogLine, onClick: () -> Unit) {
    val colors = LocalVaneColors.current
    val colour = when (line.level.lowercase()) {
        "error" -> colors.danger
        "warning", "warn" -> colors.warn
        "debug" -> colors.textFaint
        else -> colors.textMuted
    }
    val time = formatTimeOfDay(line.ts)
    val prefix = if (time.isNotEmpty()) "$time " else ""
    Text(
        "$prefix${line.render()}",
        style = VaneMono.copy(fontSize = 11.sp),
        color = colour,
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(4.dp))
            .clickable(onClick = onClick)
            .padding(vertical = 2.dp),
    )
}

internal fun <T> List<T>.withStableKeys(prefix: String, idOf: (T) -> String): List<Pair<String, T>> {
    val counts = HashMap<String, Int>(size)
    return map { item ->
        val id = idOf(item)
        val occ = (counts[id] ?: 0) + 1
        counts[id] = occ
        "${prefix}_${id}#${occ}" to item
    }
}
