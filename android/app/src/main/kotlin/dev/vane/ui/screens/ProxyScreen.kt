package dev.vane.ui.screens

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.FoldPosture
import dev.vane.data.GroupViewDto
import dev.vane.data.NodeStatusDto
import dev.vane.data.OptimisticOverrides
import dev.vane.data.RouteViewDto
import dev.vane.data.SnapshotDto
import dev.vane.data.TickDto
import dev.vane.data.VaneFormatters
import dev.vane.state.UiTransientState
import dev.vane.ui.components.HeroSpeedSubtitleLeaf
import dev.vane.ui.components.TrafficSparklineCard
import dev.vane.ui.components.UiHumanizers
import dev.vane.ui.components.VaneButton
import dev.vane.ui.components.VaneButtonStyle
import dev.vane.ui.components.VaneGroupedCard
import dev.vane.ui.components.VaneHeroSwitch
import dev.vane.ui.components.VaneInsetDivider
import dev.vane.ui.components.VaneSearchBar
import dev.vane.ui.components.VaneSectionHeader
import dev.vane.ui.components.VaneSegmentedControl
import dev.vane.ui.components.VaneSheetDragHandle
import dev.vane.ui.components.VaneTextField
import dev.vane.ui.components.groupedItemShape
import dev.vane.ui.postureHorizontalPadding
import dev.vane.ui.postureMaxWidth
import dev.vane.ui.theme.RegionOrSemanticLead
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo
import kotlinx.coroutines.flow.StateFlow

private sealed interface OutboundSheetContext {
    data class Selector(val groupId: String) : OutboundSheetContext
    data class RouteRule(val route: RouteViewDto) : OutboundSheetContext
}

@Composable
fun ProxyScreen(
    posture: FoldPosture,
    snapshot: SnapshotDto,
    optimistic: OptimisticOverrides,
    uiState: UiTransientState,
    tickFlow: StateFlow<TickDto>,
    onToggleVpn: (Boolean) -> Unit,
    onSelectMode: (String) -> Unit,
    onSelectGroup: (String) -> Unit,
    onSelectOutbound: (groupId: String, targetId: String) -> Unit,
    onSearchChange: (String) -> Unit,
    onSourceFilterChange: (String?) -> Unit,
    onProbeLatency: (String) -> Unit,
    onProbeExit: (String) -> Unit,
    onSetRouteTarget: (index: Int, to: String) -> Unit,
    onUpsertRoute: (matchTokens: List<String>, to: String) -> Unit,
    onRemoveRoute: (index: Int) -> Unit,
) {
    var sheetContext by remember { mutableStateOf<OutboundSheetContext?>(null) }
    var showAddRouteSheet by remember { mutableStateOf(false) }

    val effectiveMode = optimistic.effectiveMode(snapshot)
    val selectorGroups = remember(snapshot.groups) {
        snapshot.groups.filter { it.isSelector }
    }
    val mainProxyGroup = remember(selectorGroups) {
        selectorGroups.firstOrNull { it.id.equals("proxy", ignoreCase = true) }
            ?: selectorGroups.firstOrNull()
    }
    val extraSelectorGroups = remember(selectorGroups, mainProxyGroup) {
        selectorGroups.filter { it.id != mainProxyGroup?.id }
    }
    val activeMainTarget = remember(mainProxyGroup, optimistic, snapshot) {
        mainProxyGroup?.let { optimistic.effectiveSelection(it, snapshot) }
            ?: snapshot.activeProxyTarget()
    }

    val hPad = postureHorizontalPadding(posture)
    val maxW = postureMaxWidth(posture)

    if (posture == FoldPosture.INNER_LANDSCAPE) {
        // Inner Landscape (~860x608dp): centered 2-column layout (0.44f Hero + Sparkline | 0.56f Routes)
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = hPad),
            contentAlignment = Alignment.TopCenter,
        ) {
            Row(
                modifier = Modifier
                    .widthIn(max = maxW)
                    .fillMaxSize(),
                horizontalArrangement = Arrangement.spacedBy(20.dp),
            ) {
                LazyColumn(
                    modifier = Modifier
                        .weight(0.44f)
                        .fillMaxHeight(),
                    contentPadding = PaddingValues(top = 6.dp, bottom = 24.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    if (snapshot.warnings.isNotEmpty()) {
                        item(key = "warnings") {
                            WarningsBanner(snapshot.warnings)
                        }
                    }
                    item(key = "hero") {
                        HeroConnectionCard(
                            snapshot = snapshot,
                            optimistic = optimistic,
                            vpnTransitioning = uiState.vpnTransitioning,
                            effectiveMode = effectiveMode,
                            activeMainTarget = activeMainTarget,
                            extraSelectorGroups = extraSelectorGroups,
                            tickFlow = tickFlow,
                            onToggleVpn = onToggleVpn,
                            onSelectMode = onSelectMode,
                            onOpenMainPicker = {
                                val gid = mainProxyGroup?.id ?: "proxy"
                                onSelectGroup(gid)
                                sheetContext = OutboundSheetContext.Selector(gid)
                            },
                            onOpenExtraGroupPicker = { grp ->
                                onSelectGroup(grp.id)
                                sheetContext = OutboundSheetContext.Selector(grp.id)
                            },
                        )
                    }
                    item(key = "sparkline") {
                        TrafficSparklineCard(
                            tickFlow = tickFlow,
                            initialHistory = snapshot.traffic.history,
                        )
                    }
                }

                LazyColumn(
                    modifier = Modifier
                        .weight(0.56f)
                        .fillMaxHeight(),
                    contentPadding = PaddingValues(top = 6.dp, bottom = 24.dp),
                ) {
                    item(key = "routes_section") {
                        RouteAssignmentsSection(
                            snapshot = snapshot,
                            onPickRoute = { route ->
                                sheetContext = OutboundSheetContext.RouteRule(route)
                            },
                            onOpenAddRoute = { showAddRouteSheet = true },
                        )
                    }
                }
            }
        }
    } else {
        // Outer Portrait (<560dp) & Inner Portrait (~608x860dp): centered flowing single column (maxWidth = 540.dp)
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = hPad),
            contentAlignment = Alignment.TopCenter,
        ) {
            LazyColumn(
                modifier = Modifier
                    .widthIn(max = maxW)
                    .fillMaxSize(),
                contentPadding = PaddingValues(top = 6.dp, bottom = 28.dp),
                verticalArrangement = Arrangement.spacedBy(18.dp),
            ) {
                if (snapshot.warnings.isNotEmpty()) {
                    item(key = "warnings") {
                        WarningsBanner(snapshot.warnings)
                    }
                }
                item(key = "hero") {
                    HeroConnectionCard(
                        snapshot = snapshot,
                        optimistic = optimistic,
                        vpnTransitioning = uiState.vpnTransitioning,
                        effectiveMode = effectiveMode,
                        activeMainTarget = activeMainTarget,
                        extraSelectorGroups = extraSelectorGroups,
                        tickFlow = tickFlow,
                        onToggleVpn = onToggleVpn,
                        onSelectMode = onSelectMode,
                        onOpenMainPicker = {
                            val gid = mainProxyGroup?.id ?: "proxy"
                            onSelectGroup(gid)
                            sheetContext = OutboundSheetContext.Selector(gid)
                        },
                        onOpenExtraGroupPicker = { grp ->
                            onSelectGroup(grp.id)
                            sheetContext = OutboundSheetContext.Selector(grp.id)
                        },
                    )
                }
                item(key = "routes_section") {
                    RouteAssignmentsSection(
                        snapshot = snapshot,
                        onPickRoute = { route ->
                            sheetContext = OutboundSheetContext.RouteRule(route)
                        },
                        onOpenAddRoute = { showAddRouteSheet = true },
                    )
                }
            }
        }
    }

    val activeCtx = sheetContext
    if (activeCtx != null) {
        OutboundSelectionSheet(
            context = activeCtx,
            snapshot = snapshot,
            optimistic = optimistic,
            uiState = uiState,
            onDismiss = { sheetContext = null },
            onSelectGroupTarget = { groupId, targetId ->
                onSelectOutbound(groupId, targetId)
                sheetContext = null
            },
            onSelectRouteTarget = { routeIndex, targetId ->
                onSetRouteTarget(routeIndex, targetId)
                sheetContext = null
            },
            onDeleteRoute = { routeIndex ->
                onRemoveRoute(routeIndex)
                sheetContext = null
            },
            onSearchChange = onSearchChange,
            onSourceFilterChange = onSourceFilterChange,
            onProbeLatency = onProbeLatency,
            onProbeExit = onProbeExit,
        )
    }

    if (showAddRouteSheet) {
        AddRouteBottomSheet(
            snapshot = snapshot,
            onDismiss = { showAddRouteSheet = false },
            onSubmit = { tokens, to ->
                onUpsertRoute(tokens, to)
                showAddRouteSheet = false
            },
        )
    }
}

@Composable
private fun WarningsBanner(warnings: List<String>) {
    val colors = VaneTheme.colors
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(colors.warningSoft)
            .padding(horizontal = 16.dp, vertical = 11.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        warnings.take(3).forEach { w ->
            Text(
                text = VaneFormatters.cleanBackendDetail(w),
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.warning),
            )
        }
    }
}

/**
 * Hero Connection Visual Card (single borderless 18.dp rounded white card, 20.dp padding):
 * 1. Top status block: 22.sp SemiBold connection status + leaf-isolated live throughput + 48x28.dp switch.
 * 2. Middle 50.dp `主出口` row (separated by 0.5.dp hairline): `[Flag] Current Node · 120 ms  ›`.
 * 3. Bottom embedded 34.dp borderless mode groove: `规则 | 全局 | 直连`.
 */
@Composable
private fun HeroConnectionCard(
    snapshot: SnapshotDto,
    optimistic: OptimisticOverrides,
    vpnTransitioning: Boolean,
    effectiveMode: String,
    activeMainTarget: String,
    extraSelectorGroups: List<GroupViewDto>,
    tickFlow: StateFlow<TickDto>,
    onToggleVpn: (Boolean) -> Unit,
    onSelectMode: (String) -> Unit,
    onOpenMainPicker: () -> Unit,
    onOpenExtraGroupPicker: (GroupViewDto) -> Unit,
) {
    val colors = VaneTheme.colors
    val summary = remember(snapshot, activeMainTarget) {
        UiHumanizers.resolveActiveOutboundSummary(snapshot, activeMainTarget)
    }

    VaneGroupedCard {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 20.dp, end = 20.dp, top = 20.dp, bottom = 16.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = when {
                        vpnTransitioning -> "正在切换…"
                        snapshot.tunEnabled -> "已连接"
                        else -> "未连接"
                    },
                    style = VaneTypo.tabular(
                        size = 22.sp,
                        weight = FontWeight.SemiBold,
                        color = colors.textPrimary,
                    ),
                    maxLines = 1,
                )
                Spacer(Modifier.height(4.dp))
                if (snapshot.tunEnabled) {
                    HeroSpeedSubtitleLeaf(tickFlow = tickFlow)
                } else {
                    Text(
                        text = "轻触右侧开关启动系统 VPN",
                        style = VaneTypo.tabular(size = 13.sp, color = colors.textSecondary),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Spacer(Modifier.width(16.dp))
            VaneHeroSwitch(
                checked = snapshot.tunEnabled,
                enabled = !vpnTransitioning,
                onCheckedChange = onToggleVpn,
            )
        }

        VaneInsetDivider(startIndent = 20.dp, endIndent = 20.dp)

        OutboundSummaryRow(
            title = "主出口",
            flagEmoji = summary.flagEmoji,
            targetLabel = if (snapshot.nodes.isEmpty() && snapshot.groups.isEmpty()) "直连" else summary.label,
            latencyMs = summary.latencyMs,
            onClick = onOpenMainPicker,
        )

        extraSelectorGroups.forEach { grp ->
            val sel = optimistic.effectiveSelection(grp, snapshot)
            val grpSummary = UiHumanizers.resolveActiveOutboundSummary(snapshot, sel)
            VaneInsetDivider(startIndent = 20.dp, endIndent = 20.dp)
            OutboundSummaryRow(
                title = grp.name,
                flagEmoji = grpSummary.flagEmoji,
                targetLabel = grpSummary.label,
                latencyMs = grpSummary.latencyMs,
                onClick = { onOpenExtraGroupPicker(grp) },
            )
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 20.dp, end = 20.dp, top = 6.dp, bottom = 20.dp),
        ) {
            VaneSegmentedControl(
                options = listOf(
                    "rule" to "规则",
                    "global" to "全局",
                    "direct" to "直连",
                ),
                selected = effectiveMode.lowercase(),
                onSelect = onSelectMode,
                height = 34.dp,
                onCard = true,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@Composable
private fun OutboundSummaryRow(
    title: String,
    flagEmoji: String?,
    targetLabel: String,
    latencyMs: Int,
    onClick: () -> Unit,
) {
    val colors = VaneTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(50.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 20.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = title,
            style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.Medium, color = colors.textPrimary),
            maxLines = 1,
        )
        Spacer(Modifier.width(12.dp))
        Row(
            modifier = Modifier.weight(1f),
            horizontalArrangement = Arrangement.End,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (!flagEmoji.isNullOrBlank()) {
                Text(text = flagEmoji, fontSize = 14.sp)
                Spacer(Modifier.width(6.dp))
            }
            Text(
                text = targetLabel,
                style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.Normal, color = colors.textPrimary),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            if (latencyMs > 0) {
                Text(
                    text = " · $latencyMs ms",
                    style = VaneTypo.tabular(
                        size = 13.sp,
                        weight = FontWeight.Normal,
                        color = latencyTextColor(latencyMs),
                    ),
                    maxLines = 1,
                )
            }
            Spacer(Modifier.width(5.dp))
            Icon(
                imageVector = VaneIcons.ChevronRight,
                contentDescription = null,
                tint = colors.chevron,
                modifier = Modifier.size(16.dp),
            )
        }
    }
}

/**
 * Borderless Inset-Grouped `分流指派` List:
 * - Outside header aligned to 16.dp card text baseline: `分流指派` + right borderless `+ 添加`
 * - Single #FFFFFF / #17191E 18.dp rounded card hosting 50.dp rows separated by 0.5.dp inset hairlines
 * - Right target text capped with `widthIn(max = 168.dp)` + `Ellipsis` so long target names never crush left titles.
 */
@Composable
private fun RouteAssignmentsSection(
    snapshot: SnapshotDto,
    onPickRoute: (RouteViewDto) -> Unit,
    onOpenAddRoute: () -> Unit,
) {
    val colors = VaneTheme.colors

    Column(modifier = Modifier.fillMaxWidth()) {
        VaneSectionHeader(
            title = "分流指派",
            actionText = "+ 添加",
            onAction = onOpenAddRoute,
        )

        VaneGroupedCard {
            if (snapshot.routes.isEmpty()) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 20.dp),
                ) {
                    Text(
                        text = "暂无自定义分流指派，轻触右上角「+ 添加」按域名、规则集或应用指派出口",
                        style = VaneTypo.tabular(size = 13.sp, color = colors.textMuted),
                    )
                }
            } else {
                snapshot.routes.forEachIndexed { index, route ->
                    val humanized = remember(route.match) {
                        UiHumanizers.humanizeRouteMatch(route.match)
                    }
                    val targetLabel = remember(snapshot, route.effectiveTarget) {
                        UiHumanizers.displayOutboundName(snapshot, route.effectiveTarget)
                    }
                    val targetColor = when (route.effectiveTarget.lowercase()) {
                        "block", "reject" -> colors.danger
                        "direct" -> colors.textSecondary
                        else -> colors.textPrimary
                    }

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 50.dp)
                            .clickable(role = Role.Button) { onPickRoute(route) }
                            .padding(horizontal = 16.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(
                            modifier = Modifier.weight(1f),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = humanized.title,
                                style = VaneTypo.tabular(
                                    size = 15.sp,
                                    weight = FontWeight.Normal,
                                    color = if (route.skipped) colors.textMuted else colors.textPrimary,
                                ),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            if (humanized.kindLabel.isNotEmpty()) {
                                Spacer(Modifier.width(6.dp))
                                Text(
                                    text = humanized.kindLabel,
                                    style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                    maxLines = 1,
                                )
                            }
                            if (route.degraded) {
                                Spacer(Modifier.width(6.dp))
                                Text(
                                    text = "已降级",
                                    style = VaneTypo.tabular(size = 11.sp, color = colors.warning),
                                    maxLines = 1,
                                )
                            }
                        }

                        Spacer(Modifier.width(12.dp))

                        Text(
                            text = targetLabel,
                            style = VaneTypo.tabular(
                                size = 14.sp,
                                weight = FontWeight.Normal,
                                color = targetColor,
                            ),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.widthIn(max = 168.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                        Icon(
                            imageVector = VaneIcons.ChevronRight,
                            contentDescription = null,
                            tint = colors.chevron,
                            modifier = Modifier.size(15.dp),
                        )
                    }

                    if (index < snapshot.routes.lastIndex) {
                        VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
                    }
                }
            }
        }
    }
}

/**
 * Clean Single-Column Node & Strategy Group Selection Bottom Sheet (`ModalBottomSheet`):
 * - Applies explicit `navigationBarsPadding()` + `imePadding()` + responsive max height so bottom rows
 *   never collide with the system gesture handle across all 3 foldable postures.
 * - Eliminates the unselected right ghost column so latencies hug the 16.dp card right axis cleanly.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun OutboundSelectionSheet(
    context: OutboundSheetContext,
    snapshot: SnapshotDto,
    optimistic: OptimisticOverrides,
    uiState: UiTransientState,
    onDismiss: () -> Unit,
    onSelectGroupTarget: (groupId: String, targetId: String) -> Unit,
    onSelectRouteTarget: (routeIndex: Int, targetId: String) -> Unit,
    onDeleteRoute: (routeIndex: Int) -> Unit,
    onSearchChange: (String) -> Unit,
    onSourceFilterChange: (String?) -> Unit,
    onProbeLatency: (String) -> Unit,
    onProbeExit: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    val screenHeightDp = LocalConfiguration.current.screenHeightDp.dp
    val maxSheetHeight = (screenHeightDp * 0.85f).coerceAtLeast(360.dp)

    val selectorGroup = remember(context, snapshot.groups) {
        when (context) {
            is OutboundSheetContext.Selector -> {
                snapshot.groups.firstOrNull { it.id.equals(context.groupId, ignoreCase = true) }
                    ?: snapshot.groups.firstOrNull { it.id.equals("proxy", ignoreCase = true) }
            }
            is OutboundSheetContext.RouteRule -> null
        }
    }

    val currentSelectedId = remember(context, selectorGroup, optimistic, snapshot) {
        when (context) {
            is OutboundSheetContext.Selector -> {
                selectorGroup?.let { optimistic.effectiveSelection(it, snapshot) }
                    ?: snapshot.activeProxyTarget()
            }
            is OutboundSheetContext.RouteRule -> context.route.configuredTarget
        }
    }

    val sheetTitle = remember(context, selectorGroup) {
        when (context) {
            is OutboundSheetContext.Selector -> {
                val gName = selectorGroup?.name ?: "主出口"
                if (gName.startsWith("选择")) gName else "选择$gName"
            }
            is OutboundSheetContext.RouteRule -> {
                UiHumanizers.humanizeRouteMatch(context.route.match).title
            }
        }
    }

    val strategyOptions = remember(context, snapshot.groups, selectorGroup) {
        when (context) {
            is OutboundSheetContext.Selector -> {
                val members = selectorGroup?.members?.toHashSet().orEmpty()
                val restrict = members.isNotEmpty()
                buildList {
                    if (!restrict || members.contains("auto")) {
                        add("auto" to "自动优选")
                    }
                    snapshot.groups
                        .filter { g ->
                            !g.id.equals(selectorGroup?.id.orEmpty(), ignoreCase = true) &&
                                !g.id.equals("proxy", ignoreCase = true) &&
                                !g.id.equals("auto", ignoreCase = true) &&
                                g.members.isNotEmpty() &&
                                (!restrict || members.contains(g.id))
                        }
                        .forEach { g -> add(g.id to g.name) }
                    if (members.contains("direct")) {
                        add("direct" to "直连")
                    }
                }
            }
            is OutboundSheetContext.RouteRule -> {
                buildList {
                    add("proxy" to "主出口")
                    add("auto" to "自动优选")
                    snapshot.groups
                        .filter { g ->
                            !g.id.equals("proxy", ignoreCase = true) &&
                                !g.id.equals("auto", ignoreCase = true) &&
                                g.members.isNotEmpty()
                        }
                        .forEach { g -> add(g.id to g.name) }
                    add("direct" to "直连")
                    add("block" to "拦截")
                }.distinctBy { it.first }
            }
        }
    }

    val filteredNodes = remember(
        snapshot.nodes,
        selectorGroup,
        uiState.sourceFilterBadge,
        uiState.nodeSearchQuery,
    ) {
        val allowedSet = selectorGroup?.members?.toHashSet()
        val query = uiState.nodeSearchQuery.trim().lowercase()
        val badgeFilter = uiState.sourceFilterBadge
        snapshot.nodes.filter { node ->
            val inGroup = allowedSet == null || allowedSet.isEmpty() || allowedSet.contains(node.tag)
            val matchesSource = badgeFilter == null || node.sourceBadge.equals(badgeFilter, ignoreCase = true)
            val matchesQuery = query.isEmpty() ||
                node.name.lowercase().contains(query) ||
                node.sourceBadge.lowercase().contains(query) ||
                node.region.lowercase().contains(query)
            inGroup && matchesSource && matchesQuery
        }
    }

    val onPickTarget: (String) -> Unit = { targetId ->
        when (context) {
            is OutboundSheetContext.Selector -> {
                onSelectGroupTarget(selectorGroup?.id ?: context.groupId, targetId)
            }
            is OutboundSheetContext.RouteRule -> {
                onSelectRouteTarget(context.route.index, targetId)
            }
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.sheetBg,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        dragHandle = { VaneSheetDragHandle() },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .navigationBarsPadding()
                .imePadding(),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 18.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = sheetTitle,
                        style = VaneTypo.tabular(
                            size = 18.sp,
                            weight = FontWeight.SemiBold,
                            color = colors.textPrimary,
                        ),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )

                    if (context is OutboundSheetContext.RouteRule) {
                        Text(
                            text = "删除此规则",
                            style = VaneTypo.tabular(
                                size = 14.sp,
                                weight = FontWeight.Medium,
                                color = colors.danger,
                            ),
                            modifier = Modifier
                                .clip(RoundedCornerShape(8.dp))
                                .clickable(role = Role.Button) { onDeleteRoute(context.route.index) }
                                .padding(horizontal = 8.dp, vertical = 6.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                    }

                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(
                                enabled = !uiState.probingLatency,
                                role = Role.Button,
                            ) { onProbeLatency(selectorGroup?.id.orEmpty()) }
                            .padding(horizontal = 6.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            imageVector = VaneIcons.Bolt,
                            contentDescription = null,
                            tint = if (uiState.probingLatency) colors.textMuted else colors.accent,
                            modifier = Modifier.size(14.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                        Text(
                            text = if (uiState.probingLatency) "测速中…" else "测延迟",
                            style = VaneTypo.tabular(
                                size = 14.sp,
                                weight = FontWeight.Medium,
                                color = if (uiState.probingLatency) colors.textMuted else colors.accent,
                            ),
                        )
                    }
                }

                if (context is OutboundSheetContext.RouteRule) {
                    val detail = remember(context.route.match) {
                        UiHumanizers.humanizeRouteMatch(context.route.match).detailSubtitle
                    }
                    if (detail.isNotEmpty()) {
                        Text(
                            text = detail,
                            style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(top = 2.dp),
                        )
                    }
                }

                Spacer(Modifier.height(10.dp))

                VaneSearchBar(
                    query = uiState.nodeSearchQuery,
                    onQueryChange = onSearchChange,
                    placeholder = "搜索节点名称或地区",
                    height = 38.dp,
                )

                val sources = snapshot.activeSourceBadges
                if (sources.size >= 2) {
                    Spacer(Modifier.height(10.dp))
                    val sourceOptions = remember(sources) {
                        buildList<Pair<String?, String>> {
                            add(null to "全部")
                            sources.forEach { badge -> add(badge to badge) }
                        }
                    }
                    val currentSource = sources.firstOrNull {
                        it.equals(uiState.sourceFilterBadge, ignoreCase = true)
                    }
                    VaneSegmentedControl(
                        options = sourceOptions,
                        selected = currentSource,
                        onSelect = onSourceFilterChange,
                        height = 32.dp,
                        onCard = false,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }

                Spacer(Modifier.height(10.dp))
            }

            LazyColumn(
                modifier = Modifier
                    .weight(1f, fill = false)
                    .fillMaxWidth(),
                contentPadding = PaddingValues(start = 18.dp, end = 18.dp, top = 2.dp, bottom = 20.dp),
            ) {
                if (strategyOptions.isNotEmpty() && uiState.nodeSearchQuery.isBlank()) {
                    item(key = "strategy_header") {
                        Text(
                            text = "策略组",
                            style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                            modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 6.dp),
                        )
                    }
                    item(key = "strategy_card") {
                        VaneGroupedCard(inSheet = true) {
                            strategyOptions.forEachIndexed { idx, (id, label) ->
                                val selected = currentSelectedId.equals(id, ignoreCase = true)
                                StrategySheetRow(
                                    targetId = id,
                                    label = label,
                                    selected = selected,
                                    onClick = { onPickTarget(id) },
                                )
                                if (idx < strategyOptions.lastIndex) {
                                    VaneInsetDivider(startIndent = 46.dp, endIndent = 16.dp)
                                }
                            }
                        }
                        Spacer(Modifier.height(16.dp))
                    }
                }

                item(key = "nodes_header") {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp)
                            .padding(bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = "全部节点 (${filteredNodes.size})",
                            style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                            modifier = Modifier.weight(1f),
                        )
                        Text(
                            text = "长按查出口 IP",
                            style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                        )
                    }
                }

                if (filteredNodes.isEmpty()) {
                    item(key = "empty_nodes") {
                        VaneGroupedCard(inSheet = true) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(18.dp),
                            ) {
                                Text(
                                    text = if (snapshot.providers.isNotEmpty()) {
                                        "未找到匹配节点，请调整搜索词或源筛选"
                                    } else {
                                        "尚未配置节点源，请前往「配置」添加订阅"
                                    },
                                    style = VaneTypo.tabular(size = 13.sp, color = colors.textSecondary),
                                )
                            }
                        }
                    }
                } else {
                    itemsIndexed(
                        items = filteredNodes,
                        key = { _, node -> node.tag },
                    ) { index, node ->
                        val shape = groupedItemShape(index, filteredNodes.size)
                        val selected = currentSelectedId.equals(node.tag, ignoreCase = true)
                        val providerName = remember(snapshot.providers, node.sourceId) {
                            snapshot.providers.firstOrNull { it.id == node.sourceId }?.name.orEmpty()
                        }
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(shape)
                                .background(colors.sheetSurface),
                        ) {
                            PureNodeSheetRow(
                                node = node,
                                providerHint = providerName,
                                selected = selected,
                                probingExit = uiState.probingExitTag == node.tag,
                                onSelect = { onPickTarget(node.tag) },
                                onProbeExit = { onProbeExit(node.tag) },
                            )
                            if (index < filteredNodes.lastIndex) {
                                VaneInsetDivider(startIndent = 46.dp, endIndent = 16.dp)
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun StrategySheetRow(
    targetId: String,
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val colors = VaneTheme.colors
    val titleColor = if (targetId.equals("block", ignoreCase = true)) colors.danger else colors.textPrimary
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(48.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RegionOrSemanticLead(
            codeOrId = targetId,
            fallbackName = label,
            tint = if (targetId.equals("block", ignoreCase = true)) colors.danger else colors.textSecondary,
        )
        Spacer(Modifier.width(12.dp))
        Text(
            text = label,
            style = VaneTypo.tabular(
                size = 15.sp,
                weight = if (selected) FontWeight.Medium else FontWeight.Normal,
                color = titleColor,
            ),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (selected) {
            Spacer(Modifier.width(10.dp))
            Icon(
                imageVector = VaneIcons.Check,
                contentDescription = "已选中",
                tint = colors.accent,
                modifier = Modifier.size(17.dp),
            )
        }
    }
}

/**
 * Pure 48.dp single-column node row:
 * - Unselected rows anchor latency flush-right at 16.dp (aligning directly under `长按查出口 IP`).
 * - Selected row appends a single crisp accent `✓` right beside latency with zero ghost gap on other rows.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PureNodeSheetRow(
    node: NodeStatusDto,
    providerHint: String,
    selected: Boolean,
    probingExit: Boolean,
    onSelect: () -> Unit,
    onProbeExit: () -> Unit,
) {
    val colors = VaneTheme.colors
    val cleanName = remember(node.name) { VaneFormatters.stripLeadingFlagEmoji(node.name) }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(48.dp)
            .combinedClickable(
                onClick = onSelect,
                onLongClick = onProbeExit,
            )
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RegionOrSemanticLead(
            codeOrId = node.region,
            fallbackName = "$cleanName $providerHint",
        )
        Spacer(Modifier.width(12.dp))

        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = cleanName,
                style = VaneTypo.tabular(
                    size = 15.sp,
                    weight = if (selected) FontWeight.Medium else FontWeight.Normal,
                    color = colors.textPrimary,
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            if (node.sourceBadge.isNotBlank()) {
                Spacer(Modifier.width(6.dp))
                Text(
                    text = node.sourceBadge,
                    style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                    maxLines = 1,
                )
            }
            val exit = node.exit
            if (probingExit) {
                Spacer(Modifier.width(6.dp))
                Text(
                    text = "查询出口…",
                    style = VaneTypo.tabular(size = 11.sp, color = colors.accent),
                    maxLines = 1,
                )
            } else if (exit != null && exit.country.isNotBlank()) {
                Spacer(Modifier.width(6.dp))
                Text(
                    text = exit.country,
                    style = VaneTypo.tabular(size = 11.sp, weight = FontWeight.Medium, color = colors.accent),
                    maxLines = 1,
                )
            }
        }

        Spacer(Modifier.width(10.dp))

        Text(
            text = if (node.latencyMs > 0) "${node.latencyMs} ms" else "—",
            style = VaneTypo.tabular(
                size = 13.sp,
                weight = FontWeight.Normal,
                color = latencyTextColor(node.latencyMs),
            ),
            maxLines = 1,
        )

        if (selected) {
            Spacer(Modifier.width(6.dp))
            Icon(
                imageVector = VaneIcons.Check,
                contentDescription = "已选中",
                tint = colors.accent,
                modifier = Modifier.size(16.dp),
            )
        }
    }
}

@Composable
private fun latencyTextColor(latencyMs: Int): Color {
    val colors = VaneTheme.colors
    return when {
        latencyMs <= 0 -> colors.textMuted.copy(alpha = 0.55f)
        latencyMs < 200 -> colors.latencyGood
        latencyMs < 420 -> colors.warning
        else -> colors.danger
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AddRouteBottomSheet(
    snapshot: SnapshotDto,
    onDismiss: () -> Unit,
    onSubmit: (List<String>, String) -> Unit,
) {
    val colors = VaneTheme.colors
    var selectedKind by remember { mutableStateOf("suffix") }
    var ruleValue by remember { mutableStateOf("") }
    var targetId by remember { mutableStateOf("proxy") }

    val kindOptions = listOf(
        "suffix" to "后缀",
        "domain" to "域名",
        "ruleset" to "规则集",
        "app" to "应用",
        "cidr" to "网段",
    )

    val targetChoices = remember(snapshot.groups) {
        buildList {
            add("proxy" to "主出口")
            add("auto" to "自动优选")
            snapshot.groups
                .filter { !it.id.equals("proxy", ignoreCase = true) && !it.id.equals("auto", ignoreCase = true) && it.members.isNotEmpty() }
                .forEach { add(it.id to it.name) }
            add("direct" to "直连")
            add("block" to "拦截")
        }.distinctBy { it.first }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.sheetBg,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        dragHandle = { VaneSheetDragHandle() },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 18.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Text(
                text = "添加分流指派",
                style = VaneTypo.tabular(size = 18.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )

            VaneSegmentedControl(
                options = kindOptions,
                selected = selectedKind,
                onSelect = { selectedKind = it },
                height = 34.dp,
                modifier = Modifier.fillMaxWidth(),
            )

            val placeholder = when (selectedKind) {
                "suffix" -> "例如 claude.ai"
                "domain" -> "例如 api.anthropic.com"
                "ruleset" -> "例如 ai、telegram、ads、steam"
                "app" -> "例如 org.telegram.messenger"
                else -> "例如 160.79.104.0/21"
            }

            VaneTextField(
                value = ruleValue,
                onValueChange = { ruleValue = it },
                label = "匹配目标",
                placeholder = placeholder,
                asciiMono = true,
            )

            Column {
                Text(
                    text = "指派出口",
                    style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                    modifier = Modifier.padding(start = 16.dp, bottom = 6.dp),
                )
                VaneGroupedCard(inSheet = true) {
                    targetChoices.forEachIndexed { idx, (id, label) ->
                        StrategySheetRow(
                            targetId = id,
                            label = label,
                            selected = targetId.equals(id, ignoreCase = true),
                            onClick = { targetId = id },
                        )
                        if (idx < targetChoices.lastIndex) {
                            VaneInsetDivider(startIndent = 46.dp, endIndent = 16.dp)
                        }
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                VaneButton(
                    text = "取消",
                    onClick = onDismiss,
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = "添加规则",
                    style = VaneButtonStyle.PRIMARY,
                    enabled = ruleValue.trim().isNotEmpty(),
                    onClick = {
                        val tokens = ruleValue
                            .split(',')
                            .map { it.trim() }
                            .filter { it.isNotEmpty() }
                            .map { raw -> if (raw.contains(':')) raw else "$selectedKind:$raw" }
                        onSubmit(tokens, targetId)
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}
