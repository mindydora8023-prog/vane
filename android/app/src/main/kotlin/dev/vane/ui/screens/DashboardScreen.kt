package dev.vane.ui.screens

// Dashboard: calm Scheme A Bento overview mirroring desktop/src/pages/DashboardPage.tsx.
// Tailored to Xiaomi 18 Fold's three postures:
//   - ExpandedLandscape (~860x608): top control bar + 1f:1f Bento rows + full-width routes overview
//   - CompactPortrait (~425x623) & ExpandedPortrait (~608x860): single-column fluid flow
//
// 1Hz tick subscriptions are strictly isolated inside ThroughputCard, TodayCountersCard,
// and RouteOverviewLiveRow.

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.Alert
import dev.vane.data.ExitProbeResult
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
import dev.vane.ui.theme.VaneEmptyState
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneRule
import dev.vane.ui.theme.VaneSegmentedControl
import dev.vane.ui.theme.VaneSubtitle
import dev.vane.ui.theme.VaneSwitch
import dev.vane.ui.theme.VaneTnumCaption
import dev.vane.ui.theme.VaneTnumLabel
import dev.vane.ui.theme.cleanNodeDisplayName
import dev.vane.ui.theme.formatBytes
import dev.vane.ui.theme.formatExpiry
import dev.vane.ui.theme.formatRate
import dev.vane.ui.theme.formatRelativeTime
import dev.vane.ui.theme.resolveCountryCode
import kotlinx.coroutines.flow.StateFlow

private fun dashboardPolicyLabel(policy: String): String = when (policy) {
    "auto" -> "自动优选"
    "fallback" -> "故障转移"
    "fixed" -> "固定节点"
    else -> policy.ifEmpty { "代理" }
}

private fun dashboardActionLabel(action: String): String = when (action) {
    "direct" -> "直连"
    "reject" -> "拦截"
    else -> action.uppercase()
}

@Composable
fun DashboardScreen(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    layoutMode: FoldLayoutMode,
    onToggleTunnel: () -> Unit,
    onSetMode: (String) -> Unit,
    onOpenProxyGroup: (String) -> Unit,
    onSelectTab: (VaneTab) -> Unit,
    onHandleAlert: (Alert) -> Unit,
    modifier: Modifier = Modifier,
) {
    val snapshot = state.snapshot
    val landscape = layoutMode == FoldLayoutMode.ExpandedLandscape

    LazyColumn(
        modifier = modifier.fillMaxSize(),
        contentPadding = PaddingValues(14.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (layoutMode != FoldLayoutMode.CompactPortrait) {
            item(key = "ctrl_row") {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    CompactTunnelControl(
                        tunnelActive = state.tunnelActive,
                        health = snapshot.health,
                        busy = state.busy == "切换接管",
                        onToggle = onToggleTunnel,
                        modifier = Modifier.weight(1f),
                    )
                    ModeSegmentedBar(
                        mode = snapshot.mode,
                        onSetMode = onSetMode,
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        } else {
            item(key = "tunnel_card") {
                TunnelStatusCard(
                    snapshot = snapshot,
                    tunnelActive = state.tunnelActive,
                    coreReady = state.coreReady,
                    coreError = state.coreError,
                    busy = state.busy == "切换接管",
                    onToggle = onToggleTunnel,
                )
            }
            item(key = "mode_bar") {
                ModeSegmentedBar(mode = snapshot.mode, onSetMode = onSetMode)
            }
        }

        if (snapshot.alerts.isNotEmpty()) {
            items(snapshot.alerts, key = { "${it.code}_${it.groupId}" }) { alert ->
                AlertRow(alert, onAction = { onHandleAlert(alert) })
            }
        }

        if (landscape) {
            item(key = "bento_row_1") {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .height(IntrinsicSize.Min),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    ThroughputCard(
                        tickFlow = tickFlow,
                        tunnelActive = state.tunnelActive,
                        chartHeightDp = 72,
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                    TodayCountersCard(
                        tickFlow = tickFlow,
                        onOpenActivity = { onSelectTab(VaneTab.Activity) },
                        fillHeight = true,
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                }
            }

            item(key = "bento_row_2") {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .height(IntrinsicSize.Min),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    ProviderQuotaCard(
                        providers = snapshot.providers,
                        onManageProviders = { onSelectTab(VaneTab.Providers) },
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                    CoreHealthCard(
                        snapshot = snapshot,
                        modifier = Modifier.weight(1f).fillMaxHeight(),
                    )
                }
            }
        } else {
            item(key = "throughput") {
                ThroughputCard(
                    tickFlow = tickFlow,
                    tunnelActive = state.tunnelActive,
                    chartHeightDp = if (layoutMode == FoldLayoutMode.CompactPortrait) 54 else 64,
                )
            }
            item(key = "counters") {
                TodayCountersCard(
                    tickFlow = tickFlow,
                    onOpenActivity = { onSelectTab(VaneTab.Activity) },
                    fillHeight = false,
                )
            }
            item(key = "providers_quota") {
                ProviderQuotaCard(
                    providers = snapshot.providers,
                    onManageProviders = { onSelectTab(VaneTab.Providers) },
                )
            }
            item(key = "core_health") {
                CoreHealthCard(snapshot = snapshot)
            }
        }

        item(key = "routes_overview") {
            RoutePolicyOverviewCard(
                routes = snapshot.routes,
                tickFlow = tickFlow,
                exitProbes = state.exitProbes,
                onOpenProxyGroup = onOpenProxyGroup,
                onOpenProxies = { onSelectTab(VaneTab.Proxies) },
                onOpenRoutes = { onSelectTab(VaneTab.Routes) },
                onOpenProviders = { onSelectTab(VaneTab.Providers) },
            )
        }
    }
}

@Composable
private fun CompactTunnelControl(
    tunnelActive: Boolean,
    health: String,
    busy: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    VaneCard(modifier = modifier.fillMaxWidth()) {
        Row(
            Modifier
                .fillMaxWidth()
                .height(38.dp)
                .clickable(enabled = !busy, onClick = onToggle)
                .padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            StatusDot(health = if (tunnelActive) health.ifEmpty { "ok" } else "untaken", size = 7.dp)
            Text(
                if (tunnelActive) "VPN 已接管" else "VPN 未接管",
                style = VaneLabel.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                color = colors.text,
                maxLines = 1,
                modifier = Modifier.weight(1f),
            )
            VaneSwitch(
                checked = tunnelActive,
                onCheckedChange = { onToggle() },
                enabled = !busy,
            )
        }
    }
}

@Composable
private fun TunnelStatusCard(
    snapshot: VaneSnapshot,
    tunnelActive: Boolean,
    coreReady: Boolean,
    coreError: String?,
    busy: Boolean,
    onToggle: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val up = tunnelActive
    val modeLabel = when (snapshot.mode) {
        "global" -> "全局代理"
        "direct" -> "直接连接"
        else -> "规则分流"
    }

    VaneCard(modifier = modifier.fillMaxWidth()) {
        Row(
            Modifier
                .fillMaxWidth()
                .clickable(enabled = !busy, onClick = onToggle)
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            StatusDot(health = if (up) snapshot.health.ifEmpty { "ok" } else "untaken", size = 8.dp)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(
                    if (up) "VPN 已接管" else "VPN 未接管",
                    style = VaneSubtitle,
                    color = colors.text,
                    maxLines = 1,
                )
                Spacer(Modifier.height(2.dp))
                Text(
                    when {
                        up -> "$modeLabel · 本地直连防环路已开启"
                        !coreReady -> coreError ?: "正在连接核心服务…"
                        else -> "核心已就绪，开启右侧开关启动隧道"
                    },
                    style = VaneCaption,
                    color = if (!up && coreError != null) colors.danger else colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(10.dp))
            VaneSwitch(
                checked = up,
                onCheckedChange = { onToggle() },
                enabled = !busy,
            )
        }
    }
}

@Composable
private fun ModeSegmentedBar(
    mode: String,
    onSetMode: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    VaneSegmentedControl(
        selected = mode,
        options = listOf("rule" to "规则", "global" to "全局", "direct" to "直连"),
        onSelect = onSetMode,
        modifier = modifier.fillMaxWidth(),
    )
}

/** Isolated 1Hz leaf: live throughput sparkline card. */
@Composable
private fun ThroughputCard(
    tickFlow: StateFlow<VaneTickState>,
    tunnelActive: Boolean,
    chartHeightDp: Int,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val last = tick.speed.lastOrNull()

    VaneCard(modifier.fillMaxWidth()) {
        Column(
            Modifier
                .fillMaxSize()
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.SpaceBetween,
        ) {
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Column(Modifier.weight(1f)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Icon(VaneIcons.Activity, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(14.dp))
                        Text("实时吞吐", style = VaneBody.copy(fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold), color = colors.text)
                    }
                    Spacer(Modifier.height(2.dp))
                    Text("最近 60 秒下行与上行速率", style = VaneCaption, color = colors.textFaint)
                }
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                        Icon(VaneIcons.ArrowDown, contentDescription = null, tint = colors.ok, modifier = Modifier.size(12.dp))
                        Text(
                            formatRate(last?.downBps ?: 0),
                            style = VaneMono.copy(fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold),
                            color = colors.ok,
                            maxLines = 1,
                        )
                    }
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                        Icon(VaneIcons.ArrowUp, contentDescription = null, tint = colors.info, modifier = Modifier.size(12.dp))
                        Text(
                            formatRate(last?.upBps ?: 0),
                            style = VaneMono.copy(fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold),
                            color = colors.info,
                            maxLines = 1,
                        )
                    }
                }
            }
            Spacer(Modifier.height(10.dp))
            if (tunnelActive || tick.speed.any { it.downBps > 0 || it.upBps > 0 }) {
                Sparkline(samples = tick.speed, height = chartHeightDp.dp)
            } else {
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(chartHeightDp.dp)
                        .background(colors.raised, RoundedCornerShape(8.dp)),
                    contentAlignment = Alignment.Center,
                ) {
                    Text("开启接管后显示实时流量曲线", style = VaneCaption, color = colors.textFaint)
                }
            }
        }
    }
}

/** Isolated 1Hz leaf: symmetrical 2x2 crosshair grid matching Desktop TodayCountersCard. */
@Composable
private fun TodayCountersCard(
    tickFlow: StateFlow<VaneTickState>,
    onOpenActivity: () -> Unit,
    fillHeight: Boolean = false,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val c = tick.counters
    val runTotal = c.downRun + c.upRun

    VaneCard(modifier.fillMaxWidth()) {
        Column(if (fillHeight) Modifier.fillMaxSize() else Modifier.fillMaxWidth()) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .then(if (fillHeight) Modifier.weight(1f) else Modifier)
                    .height(IntrinsicSize.Min),
            ) {
                CounterCell(
                    label = "今日下行",
                    value = formatBytes(c.downToday),
                    icon = VaneIcons.ArrowDown,
                    iconTint = colors.ok,
                    modifier = Modifier.weight(1f).fillMaxHeight(),
                )
                Box(Modifier.width(1.dp).fillMaxHeight().background(colors.border))
                CounterCell(
                    label = "今日上行",
                    value = formatBytes(c.upToday),
                    icon = VaneIcons.ArrowUp,
                    iconTint = colors.info,
                    modifier = Modifier.weight(1f).fillMaxHeight(),
                )
            }
            VaneRule()
            Row(
                Modifier
                    .fillMaxWidth()
                    .then(if (fillHeight) Modifier.weight(1f) else Modifier)
                    .height(IntrinsicSize.Min),
            ) {
                Column(
                    Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clickable(onClick = onOpenActivity)
                        .padding(horizontal = 16.dp, vertical = 13.dp),
                    verticalArrangement = Arrangement.SpaceBetween,
                ) {
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text("活动连接", style = VaneLabel, color = colors.textMuted)
                        Icon(VaneIcons.Activity, contentDescription = null, tint = colors.ok, modifier = Modifier.size(13.dp))
                    }
                    Spacer(Modifier.height(8.dp))
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.Bottom,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(
                            "${c.activeConns}",
                            style = VaneMono.copy(fontSize = 18.sp, lineHeight = 22.sp, fontWeight = FontWeight.SemiBold),
                            color = colors.text,
                            maxLines = 1,
                        )
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text("查看", style = VaneCaption.copy(fontWeight = FontWeight.Medium), color = colors.ok)
                            Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.ok, modifier = Modifier.size(12.dp))
                        }
                    }
                }
                Box(Modifier.width(1.dp).fillMaxHeight().background(colors.border))
                CounterCell(
                    label = "本次运行",
                    value = formatBytes(runTotal),
                    icon = VaneIcons.ArrowDownUp,
                    iconTint = colors.textMuted,
                    modifier = Modifier.weight(1f).fillMaxHeight(),
                )
            }
        }
    }
}

@Composable
private fun CounterCell(
    label: String,
    value: String,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    iconTint: Color,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    Column(
        modifier = modifier.padding(horizontal = 16.dp, vertical = 13.dp),
        verticalArrangement = Arrangement.SpaceBetween,
    ) {
        Row(
            Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(label, style = VaneLabel, color = colors.textMuted)
            Icon(icon, contentDescription = null, tint = iconTint, modifier = Modifier.size(13.dp))
        }
        Spacer(Modifier.height(8.dp))
        Text(
            value,
            style = VaneMono.copy(fontSize = 18.sp, lineHeight = 22.sp, fontWeight = FontWeight.SemiBold),
            color = colors.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

@Composable
private fun ProviderQuotaCard(
    providers: List<Provider>,
    onManageProviders: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val enabled = providers.filter { it.enabled }

    VaneCard(modifier.fillMaxWidth()) {
        Column(Modifier.fillMaxSize().padding(horizontal = 16.dp, vertical = 14.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Icon(VaneIcons.Providers, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(14.dp))
                Spacer(Modifier.width(7.dp))
                Text(
                    "订阅源配额",
                    style = VaneBody.copy(fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                    modifier = Modifier.weight(1f),
                )
                Row(
                    Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .clickable(onClick = onManageProviders)
                        .padding(start = 6.dp, top = 2.dp, bottom = 2.dp, end = 0.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("管理订阅", style = VaneCaption.copy(fontWeight = FontWeight.Medium), color = colors.textMuted)
                    Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(13.dp))
                }
            }

            Spacer(Modifier.height(11.dp))

            if (enabled.isEmpty()) {
                Text(
                    "尚未启用任何订阅源，添加订阅或本地节点文件后即可使用。",
                    style = VaneCaption,
                    color = colors.textFaint,
                )
                Spacer(Modifier.height(10.dp))
                VaneButton(
                    text = "添加订阅源",
                    variant = VaneButtonVariant.Primary,
                    onClick = onManageProviders,
                )
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    enabled.take(3).forEach { provider ->
                        val frac = provider.quotaFraction
                        val barColor = when {
                            frac >= 0.9f -> colors.danger
                            frac >= 0.75f -> colors.warn
                            else -> colors.ok
                        }
                        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Row(
                                Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Text(
                                    provider.name,
                                    style = VaneLabel.copy(fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold),
                                    color = colors.text,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                if (provider.lastError.isNotEmpty()) {
                                    VaneBadge("拉取失败", colors.danger, colors.dangerSoft)
                                }
                                Text(
                                    "${provider.nodeCount} 节点",
                                    style = VaneTnumCaption,
                                    color = colors.textFaint,
                                )
                            }
                            Box(
                                Modifier
                                    .fillMaxWidth()
                                    .height(4.dp)
                                    .background(colors.raised, RoundedCornerShape(999.dp)),
                            ) {
                                Box(
                                    Modifier
                                        .fillMaxWidth(frac)
                                        .fillMaxHeight()
                                        .background(barColor, RoundedCornerShape(999.dp)),
                                )
                            }
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                                Text(
                                    if (provider.total > 0) "${formatBytes(provider.used)} / ${formatBytes(provider.total)}" else "未报告流量配额",
                                    style = VaneTnumCaption,
                                    color = colors.textFaint,
                                )
                                Text(
                                    if (provider.expireAt > 0) formatExpiry(provider.expireAt) else "长期",
                                    style = VaneTnumCaption,
                                    color = colors.textFaint,
                                )
                            }
                        }
                    }
                    if (enabled.size > 3) {
                        Text("另有 ${enabled.size - 3} 个已启用订阅源…", style = VaneCaption, color = colors.textFaint)
                    }
                }
            }
        }
    }
}

@Composable
private fun CoreHealthCard(
    snapshot: VaneSnapshot,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current

    VaneCard(modifier.fillMaxWidth()) {
        Column(Modifier.fillMaxSize().padding(horizontal = 16.dp, vertical = 14.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Icon(VaneIcons.Shield, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(14.dp))
                Spacer(Modifier.width(7.dp))
                Text(
                    "接管与内核健康",
                    style = VaneBody.copy(fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                    modifier = Modifier.weight(1f),
                )
                VaneBadge(
                    snapshot.takeover.method.ifEmpty { "VPN" }.uppercase(),
                    colors.textMuted,
                    colors.raised,
                )
            }

            Spacer(Modifier.height(10.dp))

            snapshot.entries.forEachIndexed { idx, entry ->
                if (idx > 0) VaneRule()
                val ok = entry.status == "active"
                val warn = entry.status == "tampered" || entry.status == "degraded"
                val err = entry.status == "error"
                HealthStatusRow(
                    icon = {
                        when {
                            ok -> Icon(VaneIcons.CheckCircle, contentDescription = null, tint = colors.ok, modifier = Modifier.size(13.dp))
                            warn || err -> Icon(VaneIcons.Warning, contentDescription = null, tint = if (err) colors.danger else colors.warn, modifier = Modifier.size(13.dp))
                            else -> Box(Modifier.size(7.dp).background(colors.textFaint, CircleShape))
                        }
                    },
                    label = entry.label,
                    detail = entry.detail.trimEnd('。', '.'),
                    detailColor = when {
                        err -> colors.danger
                        warn -> colors.warn
                        else -> colors.textFaint
                    },
                )
            }

            if (snapshot.entries.isNotEmpty()) VaneRule()
            HealthStatusRow(
                icon = {
                    Icon(VaneIcons.Refresh, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(13.dp))
                },
                label = "内置规则库（${snapshot.ruleAssets.totalCount} 项）",
                detail = when {
                    snapshot.ruleAssets.updating -> "更新中…"
                    snapshot.ruleAssets.lastUpdatedAt > 0 -> "同步于 ${formatRelativeTime(snapshot.ruleAssets.lastUpdatedAt)}"
                    else -> "内置就绪"
                },
                detailColor = if (snapshot.ruleAssets.lastError.isNotEmpty()) colors.warn else colors.textFaint,
            )

            VaneRule()
            HealthStatusRow(
                icon = {
                    Icon(VaneIcons.CheckCircle, contentDescription = null, tint = colors.ok, modifier = Modifier.size(13.dp))
                },
                label = "核心版本",
                detail = listOfNotNull(
                    snapshot.version.ifEmpty { null },
                    snapshot.instanceId.take(8).ifEmpty { null },
                ).joinToString(" · ").ifEmpty { "—" },
                detailColor = colors.textFaint,
                monoDetail = true,
            )
        }
    }
}

@Composable
private fun HealthStatusRow(
    icon: @Composable () -> Unit,
    label: String,
    detail: String,
    detailColor: Color,
    monoDetail: Boolean = false,
) {
    val colors = LocalVaneColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .padding(vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(Modifier.width(14.dp), contentAlignment = Alignment.Center) {
            icon()
        }
        Text(
            label,
            style = VaneLabel.copy(fontSize = 12.sp),
            color = colors.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
        Text(
            detail,
            style = if (monoDetail) VaneMono.copy(fontSize = 11.sp) else VaneTnumCaption,
            color = detailColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            textAlign = androidx.compose.ui.text.style.TextAlign.End,
            modifier = Modifier.weight(1f),
        )
    }
}

@Composable
private fun RoutePolicyOverviewCard(
    routes: List<Route>,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    onOpenProxyGroup: (String) -> Unit,
    onOpenProxies: () -> Unit,
    onOpenRoutes: () -> Unit,
    onOpenProviders: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val proxyRoutes = routes.filter { it.isProxy }
    val otherRoutes = routes.filter { !it.isProxy }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.fillMaxWidth()) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(VaneIcons.Routes, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(14.dp))
                Spacer(Modifier.width(7.dp))
                Text(
                    "路由策略组速览",
                    style = VaneBody.copy(fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                )
                Spacer(Modifier.width(7.dp))
                Text(
                    "${proxyRoutes.size} 组",
                    style = VaneTnumCaption,
                    color = colors.textFaint,
                )
                Spacer(Modifier.weight(1f))
                Row(
                    Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .clickable(onClick = onOpenProxies)
                        .padding(start = 6.dp, top = 2.dp, bottom = 2.dp, end = 0.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("前往节点页", style = VaneCaption.copy(fontWeight = FontWeight.Medium), color = colors.textMuted)
                    Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(13.dp))
                }
            }
            VaneRule()

            if (proxyRoutes.isEmpty()) {
                VaneEmptyState(
                    icon = VaneIcons.Routes,
                    title = "还没有代理路由组",
                    subtitle = "请先前往「订阅」添加订阅源或本地节点文件",
                ) {
                    VaneButton(
                        text = "前往订阅源",
                        variant = VaneButtonVariant.Primary,
                        onClick = onOpenProviders,
                    )
                }
            } else {
                proxyRoutes.forEachIndexed { idx, route ->
                    if (idx > 0) VaneRule()
                    RouteOverviewLiveRow(
                        route = route,
                        tickFlow = tickFlow,
                        exitProbes = exitProbes,
                        onClick = { onOpenProxyGroup(route.id) },
                    )
                }
            }

            if (otherRoutes.isNotEmpty()) {
                VaneRule()
                Row(
                    Modifier
                        .fillMaxWidth()
                        .background(colors.raised.copy(alpha = 0.55f))
                        .clickable(onClick = onOpenRoutes)
                        .padding(horizontal = 16.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        otherRoutes.joinToString("  ·  ") { r ->
                            val act = dashboardActionLabel(r.action)
                            val label = if (r.name == act) r.name else "${r.name} $act"
                            "$label ${r.ruleCount}"
                        },
                        style = VaneTnumCaption,
                        color = colors.textMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(13.dp))
                }
            }
        }
    }
}

/** Isolated 1Hz leaf row for one proxy route group in the Dashboard overview table. */
@Composable
private fun RouteOverviewLiveRow(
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
    val matched = route.nodes.firstOrNull { it.name == liveNode || (liveNode.isEmpty() && it.selected) }
    val eff = matched?.let { effectiveExitOf(it, exitProbes) }
    val flagCode = eff?.flagCode ?: if (liveNode.isNotEmpty()) resolveCountryCode(liveNode, "") else ""

    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            Modifier.widthIn(min = 68.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            Text(
                route.name,
                style = VaneBody.copy(fontSize = 13.sp, fontWeight = FontWeight.SemiBold),
                color = colors.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (route.locked) {
                Icon(
                    VaneIcons.Lock,
                    contentDescription = "已锁定",
                    tint = if (route.lockEffective) colors.ok else colors.warn,
                    modifier = Modifier.size(11.dp),
                )
            }
        }

        Text(
            dashboardPolicyLabel(route.policy),
            style = VaneCaption.copy(fontSize = 10.5.sp, fontWeight = FontWeight.Medium),
            color = colors.textMuted,
            maxLines = 1,
            modifier = Modifier
                .background(colors.raised, RoundedCornerShape(6.dp))
                .padding(horizontal = 7.dp, vertical = 2.dp),
        )

        Row(
            Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.End,
        ) {
            if (flagCode.isNotEmpty()) {
                RegionFlag(code = flagCode, width = 17.dp)
                Spacer(Modifier.width(6.dp))
            }
            Text(
                if (liveNode.isNotEmpty()) cleanNodeDisplayName(liveNode) else "待选择",
                style = VaneBody.copy(fontSize = 12.5.sp),
                color = if (liveNode.isNotEmpty()) colors.textMuted else colors.textFaint,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
        }

        Box(Modifier.widthIn(min = 64.dp), contentAlignment = Alignment.CenterEnd) {
            DelayBadge(delay = liveDelay)
        }

        Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(14.dp))
    }
}

@Composable
internal fun AlertRow(alert: Alert, onAction: () -> Unit) {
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
