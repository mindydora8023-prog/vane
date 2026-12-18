package dev.vane.ui.screens

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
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
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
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
import dev.vane.data.RouteInspectDto
import dev.vane.data.RouteProbeDto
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
import dev.vane.ui.components.vaneSpringOverscroll
import dev.vane.ui.postureHorizontalPadding
import dev.vane.ui.postureMaxWidth
import dev.vane.ui.theme.RegionOrSemanticLead
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

private sealed interface OutboundSheetContext {
    data class Selector(val groupId: String) : OutboundSheetContext
    data class RouteRule(val route: RouteViewDto) : OutboundSheetContext
}

private data class StrategyRowItem(
    val id: String,
    val label: String,
    val subtitle: String? = null,
    val editableGroup: GroupViewDto? = null,
    val leadCodeOrId: String = id,
    val leadFallbackName: String = label,
)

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
    onInspectRoute: suspend (index: Int, query: String, limit: Int) -> RouteInspectDto?,
    onUpdateRouteRules: (
        index: Int,
        matchTokens: List<String>,
        excludeTokens: List<String>,
        toastMessage: String?,
        onDone: (() -> Unit)?,
    ) -> Unit,
    onRemoveRoute: (index: Int) -> Unit,
    onUpsertOutboundGroup: (id: String, name: String, type: String, mode: String, nodes: List<String>, onDone: (() -> Unit)?) -> Unit,
    onRemoveOutboundGroup: (id: String, onDone: (() -> Unit)?) -> Unit,
) {
    var sheetContext by remember { mutableStateOf<OutboundSheetContext?>(null) }
    var inspectingRouteIndex by remember { mutableStateOf<Int?>(null) }
    var showAddRouteSheet by remember { mutableStateOf(false) }
    var addRouteGroup by remember { mutableStateOf("block") }
    var showCreateGroupSheet by remember { mutableStateOf(false) }
    var editingGroup by remember { mutableStateOf<GroupViewDto?>(null) }

    val effectiveMode = optimistic.effectiveMode(snapshot)
    val selectorGroups = remember(snapshot.groups) {
        snapshot.groups.filter { it.isSelector }
    }
    val mainProxyGroup = remember(selectorGroups) {
        selectorGroups.firstOrNull { it.id.equals("proxy", ignoreCase = true) }
            ?: selectorGroups.firstOrNull()
    }
    val extraSelectorGroups = remember(selectorGroups, mainProxyGroup) {
        selectorGroups.filter { grp ->
            grp.id != mainProxyGroup?.id && !UiHumanizers.isPinnedSingleNodeGroup(grp)
        }
    }
    val activeMainTarget = remember(mainProxyGroup, optimistic, snapshot) {
        mainProxyGroup?.let { optimistic.effectiveSelection(it, snapshot) }
            ?: snapshot.activeProxyTarget()
    }

    val hPad = postureHorizontalPadding(posture)
    val maxW = postureMaxWidth(posture)

    if (posture == FoldPosture.INNER_LANDSCAPE) {
        // Inner Landscape (~860x608dp): centered 2-column layout (0.44f Hero + Sparkline | 0.56f Routes)
        val leftListState = rememberLazyListState()
        val rightListState = rememberLazyListState()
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
                    state = leftListState,
                    modifier = Modifier
                        .weight(0.44f)
                        .fillMaxHeight()
                        .vaneSpringOverscroll(leftListState),
                    contentPadding = PaddingValues(top = 6.dp, bottom = 24.dp),
                    verticalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    if (snapshot.warnings.isNotEmpty()) {
                        item(key = "warnings", contentType = "warnings") {
                            WarningsBanner(snapshot.warnings)
                        }
                    }
                    item(key = "hero", contentType = "hero") {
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
                    item(key = "sparkline", contentType = "sparkline") {
                        TrafficSparklineCard(
                            tickFlow = tickFlow,
                            initialHistory = snapshot.traffic.history,
                        )
                    }
                }

                LazyColumn(
                    state = rightListState,
                    modifier = Modifier
                        .weight(0.56f)
                        .fillMaxHeight()
                        .vaneSpringOverscroll(rightListState),
                    contentPadding = PaddingValues(top = 6.dp, bottom = 24.dp),
                ) {
                    item(key = "routes_section", contentType = "routes") {
                        RouteAssignmentsSection(
                            snapshot = snapshot,
                            onRemoveRoute = onRemoveRoute,
                            onInspectRoute = { route ->
                                sheetContext = null
                                inspectingRouteIndex = route.index
                            },
                            onPickRouteTarget = { route ->
                                inspectingRouteIndex = null
                                sheetContext = OutboundSheetContext.RouteRule(route)
                            },
                            onOpenAddRoute = { group -> addRouteGroup = group; showAddRouteSheet = true },
                        )
                    }
                }
            }
        }
    } else {
        // Outer Portrait (<560dp) & Inner Portrait (~608x860dp): centered flowing single column (maxWidth = 540.dp)
        val mainListState = rememberLazyListState()
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = hPad),
            contentAlignment = Alignment.TopCenter,
        ) {
            LazyColumn(
                state = mainListState,
                modifier = Modifier
                    .widthIn(max = maxW)
                    .fillMaxSize()
                    .vaneSpringOverscroll(mainListState),
                contentPadding = PaddingValues(top = 6.dp, bottom = 28.dp),
                verticalArrangement = Arrangement.spacedBy(18.dp),
            ) {
                if (snapshot.warnings.isNotEmpty()) {
                    item(key = "warnings", contentType = "warnings") {
                        WarningsBanner(snapshot.warnings)
                    }
                }
                item(key = "hero", contentType = "hero") {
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
                item(key = "sparkline", contentType = "sparkline") {
                    TrafficSparklineCard(
                        tickFlow = tickFlow,
                        initialHistory = snapshot.traffic.history,
                    )
                }
                item(key = "routes_section", contentType = "routes") {
                        RouteAssignmentsSection(
                            snapshot = snapshot,
                            onRemoveRoute = onRemoveRoute,
                        onInspectRoute = { route ->
                            sheetContext = null
                            inspectingRouteIndex = route.index
                        },
                        onPickRouteTarget = { route ->
                            inspectingRouteIndex = null
                            sheetContext = OutboundSheetContext.RouteRule(route)
                        },
                            onOpenAddRoute = { group -> addRouteGroup = group; showAddRouteSheet = true },
                    )
                }
            }
        }
    }

    val activeCtx = sheetContext
    val currentEditingGroup = editingGroup
    val activeInspectRoute = inspectingRouteIndex?.let { idx -> snapshot.routes.getOrNull(idx) }

    if (showCreateGroupSheet || currentEditingGroup != null) {
        OutboundGroupEditorSheet(
            initialGroup = currentEditingGroup,
            snapshot = snapshot,
            onDismiss = {
                showCreateGroupSheet = false
                editingGroup = null
            },
            onSave = { id, name, type, mode, nodes ->
                onUpsertOutboundGroup(id, name, type, mode, nodes) {
                    showCreateGroupSheet = false
                    editingGroup = null
                }
            },
            onDelete = { id ->
                onRemoveOutboundGroup(id) {
                    showCreateGroupSheet = false
                    editingGroup = null
                }
            },
        )
    } else if (activeInspectRoute != null) {
        RuleInspectorSheet(
            route = activeInspectRoute,
            snapshot = snapshot,
            onDismiss = { inspectingRouteIndex = null },
            onSwitchToTargetPicker = {
                val targetRoute = activeInspectRoute
                inspectingRouteIndex = null
                sheetContext = OutboundSheetContext.RouteRule(targetRoute)
            },
            onInspectRoute = onInspectRoute,
            onUpdateRouteRules = onUpdateRouteRules,
            onDeleteRoute = { routeIndex ->
                onRemoveRoute(routeIndex)
                inspectingRouteIndex = null
            },
        )
    } else if (activeCtx != null) {
        OutboundSelectionSheet(
            context = activeCtx,
            snapshot = snapshot,
            optimistic = optimistic,
            uiState = uiState,
            onDismiss = { sheetContext = null },
            onOpenRuleInspector = { route ->
                sheetContext = null
                inspectingRouteIndex = route.index
            },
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
            onCreateGroup = {
                editingGroup = null
                showCreateGroupSheet = true
            },
            onEditGroup = { group ->
                showCreateGroupSheet = false
                editingGroup = group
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
            initialGroup = addRouteGroup,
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
            val statusColor by animateColorAsState(
                targetValue = when {
                    vpnTransitioning -> colors.textSecondary
                    snapshot.tunEnabled -> colors.connectedGreen
                    else -> colors.textPrimary
                },
                animationSpec = tween(200),
                label = "heroStatusTitleColor",
            )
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
                        color = statusColor,
                    ),
                    maxLines = 1,
                )
                Spacer(Modifier.height(4.dp))
                if (snapshot.tunEnabled) {
                    HeroSpeedSubtitleLeaf(tickFlow = tickFlow)
                } else {
                    Text(
                        text = "轻触右侧开关启动网络接管",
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
    onRemoveRoute: (Int) -> Unit,
    onInspectRoute: (RouteViewDto) -> Unit,
    onPickRouteTarget: (RouteViewDto) -> Unit,
    onOpenAddRoute: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    val isCompactPolicyView = snapshot.routes.isNotEmpty() && snapshot.routes.all { it.group.isEmpty() }

    Column(modifier = Modifier.fillMaxWidth()) {
        if (!isCompactPolicyView) {
            VaneSectionHeader(
                title = "分流指派",
                actionText = "+ 添加",
                onAction = { onOpenAddRoute("block") },
            )
        }

        val displayGroups = remember(snapshot.routes) {
            val grouped = snapshot.routes.filter { it.group.isNotEmpty() }
            if (grouped.isEmpty()) snapshot.routes.map { "" to listOf(it) }
            else listOf("block", "direct").map { g ->
                g to grouped.filter { it.group == g }
            }
        }
        var expandedGroups by remember { mutableStateOf(setOf<String>()) }
        VaneGroupedCard {
            if (displayGroups.isEmpty()) {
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
                displayGroups.forEachIndexed { index, (group, groupRoutes) ->
                    if (group.isNotEmpty()) {
                        val isBlock = group == "block"
                        val expanded = group in expandedGroups
                        Row(
                            modifier = Modifier.fillMaxWidth().heightIn(min = 50.dp)
                                .clickable(role = Role.Button) {
                                    if (groupRoutes.isEmpty()) onOpenAddRoute(group)
                                    else expandedGroups = if (expanded) expandedGroups - group else expandedGroups + group
                                }
                                .padding(horizontal = 16.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = if (isBlock) "拦截" else "直连",
                                style = VaneTypo.tabular(size = 15.sp, color = colors.textPrimary),
                            )
                            Spacer(Modifier.width(6.dp))
                            Text(
                                text = if (groupRoutes.isEmpty()) "未添加规则 · 点按添加" else "${groupRoutes.size} 条原子规则",
                                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                modifier = Modifier.weight(1f),
                            )
                            Text(
                                text = if (groupRoutes.isEmpty()) "＋" else if (isBlock) "拦截" else "直连",
                                style = VaneTypo.tabular(size = 13.sp, color = if (isBlock && groupRoutes.isNotEmpty()) colors.danger else colors.textSecondary),
                            )
                            if (groupRoutes.isNotEmpty()) {
                                Spacer(Modifier.width(4.dp))
                                Icon(
                                    imageVector = VaneIcons.ChevronRight,
                                    contentDescription = null,
                                    tint = colors.chevron,
                                    modifier = Modifier.size(15.dp),
                                )
                            }
                        }
                        if (expanded && groupRoutes.isNotEmpty()) {
                            Column(
                                modifier = Modifier.fillMaxWidth().padding(start = 30.dp, end = 16.dp, bottom = 10.dp),
                            ) {
                                groupRoutes.forEach { item ->
                                    val tokens = item.match + item.exclude.map { "排除 $it" }
                                    Row(
                                        modifier = Modifier.fillMaxWidth().padding(vertical = 3.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Text(
                                            text = item.match.joinToString(", "),
                                            style = VaneTypo.tabular(size = 13.sp, color = colors.textSecondary),
                                            modifier = Modifier.weight(1f),
                                        )
                                        Text(
                                            text = "移除",
                                            style = VaneTypo.tabular(size = 13.sp, color = colors.danger),
                                            modifier = Modifier.clickable(role = Role.Button) { onRemoveRoute(item.index) },
                                        )
                                    }
                                }
                            }
                        }
                        if (index < displayGroups.lastIndex) VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
                        return@forEachIndexed
                    }
                    val route = groupRoutes.first()
                    val humanized = remember(route.match, route.exclude) {
                        UiHumanizers.humanizeRouteMatch(route.match, route.exclude)
                    }
                    val groupTitle = when (group) {
                        "block" -> "拦截"
                        "direct" -> "直连"
                        "proxy" -> "代理"
                        else -> humanized.title
                    }
                    val displayTargetId = remember(
                        route.action,
                        route.effectiveTarget,
                        route.configuredTarget,
                        route.degraded,
                    ) {
                        when {
                            route.action.equals("reject", ignoreCase = true) -> "block"
                            route.degraded -> route.effectiveTarget.ifBlank { route.configuredTarget }
                            else -> route.configuredTarget.ifBlank { route.effectiveTarget }
                        }
                    }
                    val targetLabel = remember(snapshot, displayTargetId) {
                        UiHumanizers.displayOutboundName(snapshot, displayTargetId)
                    }
                    val targetColor = when (displayTargetId.lowercase()) {
                        "block", "reject" -> colors.danger
                        "direct" -> colors.textSecondary
                        else -> colors.textPrimary
                    }

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .heightIn(min = 50.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        // Left touch zone: tap rule title / ruleset label to inspect & add/exempt rules
                        Row(
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 50.dp)
                                .clickable(role = Role.Button) { onInspectRoute(route) }
                                .padding(start = 16.dp, end = 8.dp, top = 10.dp, bottom = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = if (isCompactPolicyView) {
                                    when (displayTargetId.lowercase()) { "block", "reject" -> "拦截"; "direct" -> "直连"; else -> "住宅专属" }
                                } else groupTitle,
                                style = VaneTypo.tabular(
                                    size = 15.sp,
                                    weight = FontWeight.Normal,
                                    color = if (route.skipped) colors.textMuted else colors.textPrimary,
                                ),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            val kindLabel = if (isCompactPolicyView) "${route.ruleCount} 条规则" else if (group.isNotEmpty()) "${groupRoutes.size} 条规则" else humanized.kindLabel
                            if (kindLabel.isNotEmpty()) {
                                Spacer(Modifier.width(6.dp))
                                Text(
                                    text = kindLabel,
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

                        // Right touch zone: tap outbound target + chevron to switch flow/group/node
                        Row(
                            modifier = Modifier
                                .heightIn(min = 50.dp)
                                .clickable(role = Role.Button) { if (isCompactPolicyView) onInspectRoute(route) else onPickRouteTarget(route) }
                                .padding(start = 10.dp, end = 16.dp, top = 10.dp, bottom = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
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
                    }

                    if (index < displayGroups.lastIndex) {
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
    onOpenRuleInspector: ((RouteViewDto) -> Unit)? = null,
    onSelectGroupTarget: (groupId: String, targetId: String) -> Unit,
    onSelectRouteTarget: (routeIndex: Int, targetId: String) -> Unit,
    onDeleteRoute: (routeIndex: Int) -> Unit,
    onCreateGroup: () -> Unit,
    onEditGroup: (GroupViewDto) -> Unit,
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

    val routeHumanized = remember(context) {
        (context as? OutboundSheetContext.RouteRule)?.let {
            UiHumanizers.humanizeRouteMatch(it.route.match, it.route.exclude)
        }
    }

    val sheetTitle = remember(context, selectorGroup) {
        when (context) {
            is OutboundSheetContext.Selector -> {
                val gName = selectorGroup?.name ?: "主出口"
                if (gName.startsWith("选择")) gName else "选择$gName"
            }
            is OutboundSheetContext.RouteRule -> "选择分流目标"
        }
    }

    val primaryFlowHeader = if (context is OutboundSheetContext.RouteRule) "基础流向" else "选点方式"

    val customGroupOptions = remember(context, snapshot, selectorGroup) {
        val members = (context as? OutboundSheetContext.Selector)
            ?.let { selectorGroup?.members?.toHashSet() }
            .orEmpty()
        val restrict = context is OutboundSheetContext.Selector && members.isNotEmpty()
        snapshot.groups
            .filter { g ->
                !g.builtin &&
                    !g.id.equals(selectorGroup?.id.orEmpty(), ignoreCase = true) &&
                    !g.id.equals("proxy", ignoreCase = true) &&
                    !g.id.equals("auto", ignoreCase = true) &&
                    (!restrict || members.contains(g.id) || selectorGroup?.id.equals("proxy", ignoreCase = true))
            }
            .map { g ->
                val pinnedTag = if (UiHumanizers.isPinnedSingleNodeGroup(g)) {
                    g.members.firstOrNull()?.takeIf { it.isNotBlank() }
                        ?: g.configuredNodes.firstOrNull().orEmpty()
                } else {
                    ""
                }
                val pinnedMemberNode = if (pinnedTag.isNotEmpty()) {
                    snapshot.nodes.firstOrNull {
                        it.tag.equals(pinnedTag, ignoreCase = true) ||
                            it.id.equals(pinnedTag, ignoreCase = true)
                    }
                } else {
                    null
                }
                val pinnedProvName = pinnedMemberNode?.let { pn ->
                    snapshot.providers.firstOrNull { it.id == pn.sourceId }?.name.orEmpty()
                }.orEmpty()
                StrategyRowItem(
                    id = g.id,
                    label = g.name,
                    subtitle = UiHumanizers.formatCustomGroupSubtitle(g, snapshot),
                    editableGroup = g,
                    leadCodeOrId = pinnedMemberNode?.let { UiHumanizers.effectiveNodeRegion(it) } ?: g.id,
                    leadFallbackName = pinnedMemberNode?.let { "${it.name} ${it.sourceBadge} $pinnedProvName" } ?: g.name,
                )
            }
            .distinctBy { it.id }
    }

    val isAutoSelected = currentSelectedId.equals("auto", ignoreCase = true)
    val isCustomGroupSelected = remember(currentSelectedId, customGroupOptions) {
        customGroupOptions.any { it.id.equals(currentSelectedId, ignoreCase = true) }
    }
    val pinnedSingleNode = remember(context, currentSelectedId, isAutoSelected, isCustomGroupSelected, snapshot.nodes) {
        if (context !is OutboundSheetContext.Selector || isAutoSelected || isCustomGroupSelected) {
            null
        } else {
            snapshot.nodes.firstOrNull {
                it.tag.equals(currentSelectedId, ignoreCase = true) ||
                    it.id.equals(currentSelectedId, ignoreCase = true)
            }
        }
    }

    val primaryFlowOptions = remember(context, selectorGroup, snapshot, pinnedSingleNode) {
        when (context) {
            is OutboundSheetContext.Selector -> {
                val members = selectorGroup?.members?.toHashSet().orEmpty()
                val restrict = members.isNotEmpty()
                buildList {
                    if (!restrict || members.contains("auto")) {
                        val autoWinTag = snapshot.groups
                            .firstOrNull { it.id.equals("auto", ignoreCase = true) }
                            ?.selected
                            .orEmpty()
                        val autoWinLabel = if (autoWinTag.isNotEmpty()) {
                            UiHumanizers.displayOutboundName(snapshot, autoWinTag)
                        } else {
                            ""
                        }
                        add(
                            StrategyRowItem(
                                id = "auto",
                                label = "自动选择",
                                subtitle = if (autoWinLabel.isNotBlank() && autoWinLabel != "自动选择") {
                                    "按延迟自动切换 · 当前 $autoWinLabel"
                                } else {
                                    "按延迟在可用节点间自动切换"
                                },
                            ),
                        )
                    }
                    val pinned = pinnedSingleNode
                    val pinnedProviderName = pinned?.let { pn ->
                        snapshot.providers.firstOrNull { it.id == pn.sourceId }?.name.orEmpty()
                    }.orEmpty()
                    val pinSubtitle = if (pinned != null) {
                        val cleanName = VaneFormatters.stripLeadingFlagEmoji(pinned.name)
                        val latSuffix = if (pinned.latencyMs > 0) " · ${pinned.latencyMs} ms" else ""
                        "当前锁定：$cleanName$latSuffix"
                    } else {
                        "在下方列表点选任意节点即可锁定"
                    }
                    add(
                        StrategyRowItem(
                            id = "pin",
                            label = "固定单节点",
                            subtitle = pinSubtitle,
                            leadCodeOrId = pinned?.let { UiHumanizers.effectiveNodeRegion(it) } ?: "pin",
                            leadFallbackName = pinned?.let { "${it.name} ${it.sourceBadge} $pinnedProviderName" } ?: "",
                        ),
                    )
                }
            }
            is OutboundSheetContext.RouteRule -> listOf(
                StrategyRowItem(id = "proxy", label = "主出口"),
                StrategyRowItem(id = "direct", label = "直连"),
                StrategyRowItem(id = "block", label = "拦截"),
            )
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
                            .heightIn(min = 38.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(
                                enabled = !uiState.probingLatency,
                                role = Role.Button,
                            ) { onProbeLatency(selectorGroup?.id.orEmpty()) }
                            .padding(horizontal = 8.dp, vertical = 6.dp),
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

                if (routeHumanized != null && context is OutboundSheetContext.RouteRule) {
                    Row(
                        modifier = Modifier
                            .padding(top = 2.dp)
                            .clip(RoundedCornerShape(6.dp))
                            .clickable(
                                enabled = onOpenRuleInspector != null,
                                role = Role.Button,
                            ) { onOpenRuleInspector?.invoke(context.route) }
                            .padding(vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = routeHumanized.title,
                            style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        Spacer(Modifier.width(6.dp))
                        Text(
                            text = "规则明细与增减 ›",
                            style = VaneTypo.tabular(
                                size = 12.sp,
                                weight = FontWeight.Medium,
                                color = colors.accent,
                            ),
                            maxLines = 1,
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

            val listState = rememberLazyListState()
            val sheetScope = rememberCoroutineScope()
            val preNodesItemCount = if (uiState.nodeSearchQuery.isBlank()) {
                (if (primaryFlowOptions.isNotEmpty()) 2 else 0) + 2
            } else {
                0
            }

            LazyColumn(
                state = listState,
                modifier = Modifier
                    .weight(1f, fill = false)
                    .fillMaxWidth()
                    .vaneSpringOverscroll(listState, inBottomSheet = true),
                contentPadding = PaddingValues(start = 18.dp, end = 18.dp, top = 2.dp, bottom = 20.dp),
            ) {
                if (uiState.nodeSearchQuery.isBlank()) {
                    if (primaryFlowOptions.isNotEmpty()) {
                        item(key = "primary_flow_header", contentType = "header") {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 16.dp)
                                    .padding(bottom = 6.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = primaryFlowHeader,
                                    style = VaneTypo.tabular(
                                        size = 12.sp,
                                        weight = FontWeight.Medium,
                                        color = colors.textSecondary,
                                    ),
                                )
                            }
                        }
                        item(key = "primary_flow_card", contentType = "primary_flow_card") {
                            VaneGroupedCard(inSheet = true) {
                                primaryFlowOptions.forEachIndexed { idx, item ->
                                    val selected = when {
                                        item.id.equals("pin", ignoreCase = true) -> pinnedSingleNode != null
                                        item.id.equals("block", ignoreCase = true) ->
                                            currentSelectedId.equals("block", ignoreCase = true) ||
                                                currentSelectedId.equals("reject", ignoreCase = true)
                                        else -> currentSelectedId.equals(item.id, ignoreCase = true)
                                    }
                                    StrategySheetRow(
                                        targetId = item.id,
                                        label = item.label,
                                        subtitle = item.subtitle,
                                        selected = selected,
                                        leadCodeOrId = item.leadCodeOrId,
                                        leadFallbackName = item.leadFallbackName,
                                        onClick = {
                                            if (item.id.equals("pin", ignoreCase = true)) {
                                                sheetScope.launch {
                                                    val pinnedIdx = pinnedSingleNode?.let { pn ->
                                                        filteredNodes.indexOfFirst { it.tag == pn.tag }
                                                    } ?: -1
                                                    val targetIdx = if (pinnedIdx >= 0) {
                                                        preNodesItemCount + 1 + pinnedIdx
                                                    } else {
                                                        preNodesItemCount
                                                    }
                                                    listState.animateScrollToItem(targetIdx.coerceAtLeast(0))
                                                }
                                            } else {
                                                onPickTarget(item.id)
                                            }
                                        },
                                    )
                                    if (idx < primaryFlowOptions.lastIndex) {
                                        VaneInsetDivider(startIndent = 46.dp, endIndent = 16.dp)
                                    }
                                }
                            }
                            Spacer(Modifier.height(14.dp))
                        }
                    }

                    item(key = "strategy_header", contentType = "header") {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = 16.dp, end = 10.dp, bottom = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = "策略组",
                                style = VaneTypo.tabular(
                                    size = 12.sp,
                                    weight = FontWeight.Medium,
                                    color = colors.textSecondary,
                                ),
                                modifier = Modifier.weight(1f),
                            )
                            Box(
                                modifier = Modifier
                                    .heightIn(min = 34.dp)
                                    .clip(RoundedCornerShape(8.dp))
                                    .clickable(role = Role.Button, onClick = onCreateGroup)
                                    .padding(horizontal = 8.dp, vertical = 4.dp),
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = "+ 新建策略组",
                                    style = VaneTypo.tabular(
                                        size = 13.sp,
                                        weight = FontWeight.Medium,
                                        color = colors.accent,
                                    ),
                                    maxLines = 1,
                                )
                            }
                        }
                    }
                    item(key = "strategy_card", contentType = "strategy_card") {
                        VaneGroupedCard(inSheet = true) {
                            if (customGroupOptions.isEmpty()) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 16.dp, vertical = 14.dp),
                                ) {
                                    Text(
                                        text = "暂未创建自定义策略组，点右上角新建",
                                        style = VaneTypo.tabular(size = 13.sp, color = colors.textMuted),
                                    )
                                }
                            } else {
                                customGroupOptions.forEachIndexed { idx, item ->
                                    val selected = currentSelectedId.equals(item.id, ignoreCase = true)
                                    val editable = item.editableGroup
                                    StrategySheetRow(
                                        targetId = item.id,
                                        label = item.label,
                                        subtitle = item.subtitle,
                                        selected = selected,
                                        leadCodeOrId = item.leadCodeOrId,
                                        leadFallbackName = item.leadFallbackName,
                                        onClick = {
                                            if (editable != null && editable.members.isEmpty()) {
                                                onEditGroup(editable)
                                            } else {
                                                onPickTarget(item.id)
                                            }
                                        },
                                        onEdit = editable?.let { grp -> { onEditGroup(grp) } },
                                    )
                                    if (idx < customGroupOptions.lastIndex) {
                                        VaneInsetDivider(startIndent = 46.dp, endIndent = 16.dp)
                                    }
                                }
                            }
                        }
                        Spacer(Modifier.height(14.dp))
                    }
                }

                item(key = "nodes_header", contentType = "header") {
                    val nodesHeaderTitle = "固定单节点 (${filteredNodes.size})"
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 16.dp)
                            .padding(bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = nodesHeaderTitle,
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
                    item(key = "empty_nodes", contentType = "empty") {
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
                        contentType = { _, _ -> "node_row" },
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
    subtitle: String? = null,
    leadCodeOrId: String = targetId,
    leadFallbackName: String = label,
    onEdit: (() -> Unit)? = null,
) {
    val colors = VaneTheme.colors
    val titleColor = if (targetId.equals("block", ignoreCase = true)) colors.danger else colors.textPrimary
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = if (subtitle.isNullOrBlank()) 48.dp else 54.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(start = 16.dp, end = if (onEdit != null) 10.dp else 16.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RegionOrSemanticLead(
            codeOrId = leadCodeOrId,
            fallbackName = leadFallbackName,
            tint = if (targetId.equals("block", ignoreCase = true)) colors.danger else colors.textSecondary,
        )
        Spacer(Modifier.width(12.dp))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = label,
                style = VaneTypo.tabular(
                    size = 15.sp,
                    weight = if (selected) FontWeight.Medium else FontWeight.Normal,
                    color = titleColor,
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (!subtitle.isNullOrBlank()) {
                Spacer(Modifier.height(2.dp))
                Text(
                    text = subtitle,
                    style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (selected) {
            Spacer(Modifier.width(8.dp))
            Icon(
                imageVector = VaneIcons.Check,
                contentDescription = "已选中",
                tint = colors.accent,
                modifier = Modifier.size(17.dp),
            )
        }
        if (onEdit != null) {
            Spacer(Modifier.width(6.dp))
            Box(
                modifier = Modifier
                    .size(38.dp)
                    .clip(CircleShape)
                    .clickable(role = Role.Button, onClick = onEdit),
                contentAlignment = Alignment.Center,
            ) {
                Icon(
                    imageVector = VaneIcons.Edit,
                    contentDescription = "编辑策略组",
                    tint = colors.textSecondary,
                    modifier = Modifier.size(15.dp),
                )
            }
        }
    }
}

/**
 * Pure Borderless Apple Settings Strategy Group Editor Sheet (`新建策略组` / `编辑策略组`):
 * - Zero stroke outlines, zero regex or exclude-keyword text inputs.
 * - Card 1: group name field + inset hairline + spring segmented groove (`仅选定节点 | 排除选定节点`) + 12.sp hint.
 * - Section 2: `选择节点 (已选 N 个)` (+ optional source filter groove when >=2 sources) + pure node checklist card.
 * - Edit mode footer: borderless red `删除此策略组` card row.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun OutboundGroupEditorSheet(
    initialGroup: GroupViewDto?,
    snapshot: SnapshotDto,
    onDismiss: () -> Unit,
    onSave: (id: String, name: String, type: String, mode: String, nodes: List<String>) -> Unit,
    onDelete: (id: String) -> Unit,
) {
    val colors = VaneTheme.colors
    val screenHeightDp = LocalConfiguration.current.screenHeightDp.dp
    val maxSheetHeight = (screenHeightDp * 0.86f).coerceAtLeast(380.dp)

    var groupName by remember(initialGroup) { mutableStateOf(initialGroup?.name.orEmpty()) }
    var groupMode by remember(initialGroup) {
        val initMode = when {
            initialGroup != null && UiHumanizers.isPinnedSingleNodeGroup(initialGroup) -> "pin"
            initialGroup?.mode.equals("exclude", ignoreCase = true) -> "exclude"
            else -> "include"
        }
        mutableStateOf(initMode)
    }
    var selectedTags by remember(initialGroup, snapshot.nodes) {
        val refs = if (initialGroup != null) {
            initialGroup.configuredNodes.ifEmpty { initialGroup.members }
        } else {
            emptyList()
        }
        val matched = if (initialGroup != null) {
            UiHumanizers.resolveMatchedNodeTags(snapshot.nodes, refs)
        } else {
            emptySet()
        }
        val initialTags = if (initialGroup != null && UiHumanizers.isPinnedSingleNodeGroup(initialGroup) && matched.size > 1) {
            setOf(matched.first())
        } else {
            matched
        }
        mutableStateOf(initialTags)
    }
    var editorSourceBadge by remember { mutableStateOf<String?>(null) }

    val sources = snapshot.activeSourceBadges
    val editorNodes = remember(snapshot.nodes, editorSourceBadge) {
        val badge = editorSourceBadge
        if (badge == null) {
            snapshot.nodes
        } else {
            snapshot.nodes.filter { it.sourceBadge.equals(badge, ignoreCase = true) }
        }
    }

    val cleanName = groupName.trim()
    val excludesAllNodes = groupMode == "exclude" &&
        snapshot.nodes.isNotEmpty() &&
        snapshot.nodes.all { selectedTags.contains(it.tag) }
    val canSave = cleanName.isNotEmpty() && selectedTags.isNotEmpty() && !excludesAllNodes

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
            // Top Header: Cancel | Title | Save
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 18.dp, vertical = 4.dp),
            ) {
                Text(
                    text = "取消",
                    style = VaneTypo.tabular(
                        size = 15.sp,
                        weight = FontWeight.Normal,
                        color = colors.textSecondary,
                    ),
                    modifier = Modifier
                        .align(Alignment.CenterStart)
                        .clip(RoundedCornerShape(8.dp))
                        .clickable(role = Role.Button, onClick = onDismiss)
                        .padding(horizontal = 6.dp, vertical = 6.dp),
                )

                Text(
                    text = if (initialGroup == null) "新建策略组" else "编辑策略组",
                    style = VaneTypo.tabular(
                        size = 17.sp,
                        weight = FontWeight.SemiBold,
                        color = colors.textPrimary,
                    ),
                    maxLines = 1,
                    modifier = Modifier.align(Alignment.Center),
                )

                Text(
                    text = "保存",
                    style = VaneTypo.tabular(
                        size = 15.sp,
                        weight = FontWeight.SemiBold,
                        color = if (canSave) colors.accent else colors.textMuted,
                    ),
                    modifier = Modifier
                        .align(Alignment.CenterEnd)
                        .clip(RoundedCornerShape(8.dp))
                        .clickable(enabled = canSave, role = Role.Button) {
                            val orderedNodes = snapshot.nodes
                                .filter { selectedTags.contains(it.tag) }
                                .map { it.tag }
                            if (groupMode == "pin") {
                                onSave(
                                    initialGroup?.id.orEmpty(),
                                    cleanName,
                                    "select",
                                    "include",
                                    orderedNodes.take(1),
                                )
                            } else {
                                onSave(
                                    initialGroup?.id.orEmpty(),
                                    cleanName,
                                    "auto",
                                    groupMode,
                                    orderedNodes,
                                )
                            }
                        }
                        .padding(horizontal = 6.dp, vertical = 6.dp),
                )
            }

            val editorListState = rememberLazyListState()
            LazyColumn(
                state = editorListState,
                modifier = Modifier
                    .weight(1f, fill = false)
                    .fillMaxWidth()
                    .vaneSpringOverscroll(editorListState, inBottomSheet = true),
                contentPadding = PaddingValues(start = 18.dp, end = 18.dp, top = 8.dp, bottom = 24.dp),
            ) {
                item(key = "editor_meta_card", contentType = "meta_card") {
                    VaneGroupedCard(inSheet = true) {
                        VaneTextField(
                            value = groupName,
                            onValueChange = { groupName = it },
                            placeholder = "策略组名称，如 AI 服务",
                            height = 48.dp,
                            horizontalPadding = 16.dp,
                        )
                        VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 16.dp, vertical = 12.dp),
                        ) {
                            VaneSegmentedControl(
                                options = listOf(
                                    "include" to "仅选定节点",
                                    "exclude" to "排除选定节点",
                                    "pin" to "固定单节点",
                                ),
                                selected = groupMode,
                                onSelect = { nextMode ->
                                    groupMode = nextMode
                                    if (nextMode == "pin" && selectedTags.size > 1) {
                                        val firstOrdered = snapshot.nodes.firstOrNull { selectedTags.contains(it.tag) }?.tag
                                            ?: selectedTags.first()
                                        selectedTags = setOf(firstOrdered)
                                    }
                                },
                                height = 34.dp,
                                onCard = true,
                                modifier = Modifier.fillMaxWidth(),
                            )
                            Spacer(Modifier.height(8.dp))
                            Text(
                                text = when {
                                    groupMode == "pin" -> "固定锁定下方所选的 1 个节点，不自动切换"
                                    excludesAllNodes -> "不能排除全部节点，请至少保留 1 个可用节点"
                                    groupMode == "exclude" -> "排除下方勾选节点后，在其余节点间自动选择"
                                    else -> "仅在下方勾选的节点之间自动选择"
                                },
                                style = VaneTypo.tabular(
                                    size = 12.sp,
                                    color = if (excludesAllNodes) colors.warning else colors.textMuted,
                                ),
                            )
                        }
                    }
                    Spacer(Modifier.height(16.dp))
                }

                item(key = "editor_nodes_header", contentType = "header") {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 16.dp, end = 10.dp, bottom = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = if (groupMode == "pin") {
                                "选择要固定的节点"
                            } else {
                                "选择节点 (已选 ${selectedTags.size} 个)"
                            },
                            style = VaneTypo.tabular(
                                size = 12.sp,
                                weight = FontWeight.Medium,
                                color = colors.textSecondary,
                            ),
                            modifier = Modifier.weight(1f),
                        )
                        if (selectedTags.isNotEmpty()) {
                            Text(
                                text = "清空",
                                style = VaneTypo.tabular(
                                    size = 12.sp,
                                    weight = FontWeight.Medium,
                                    color = colors.accent,
                                ),
                                modifier = Modifier
                                    .clip(RoundedCornerShape(6.dp))
                                    .clickable(role = Role.Button) { selectedTags = emptySet() }
                                    .padding(horizontal = 6.dp, vertical = 2.dp),
                            )
                        }
                    }

                    if (sources.size >= 2) {
                        val sourceOptions = remember(sources) {
                            buildList<Pair<String?, String>> {
                                add(null to "全部")
                                sources.forEach { badge -> add(badge to badge) }
                            }
                        }
                        val currentSource = sources.firstOrNull {
                            it.equals(editorSourceBadge, ignoreCase = true)
                        }
                        VaneSegmentedControl(
                            options = sourceOptions,
                            selected = currentSource,
                            onSelect = { editorSourceBadge = it },
                            height = 32.dp,
                            onCard = false,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(bottom = 10.dp),
                        )
                    }
                }

                if (editorNodes.isEmpty()) {
                    item(key = "editor_empty_nodes", contentType = "empty") {
                        VaneGroupedCard(inSheet = true) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(18.dp),
                            ) {
                                Text(
                                    text = "暂无可选节点，请先在「配置」中添加并更新订阅源",
                                    style = VaneTypo.tabular(size = 13.sp, color = colors.textSecondary),
                                )
                            }
                        }
                    }
                } else {
                    itemsIndexed(
                        items = editorNodes,
                        key = { _, node -> node.tag },
                        contentType = { _, _ -> "editor_node_row" },
                    ) { index, node ->
                        val shape = groupedItemShape(index, editorNodes.size)
                        val checked = selectedTags.contains(node.tag)
                        val providerName = remember(snapshot.providers, node.sourceId) {
                            snapshot.providers.firstOrNull { it.id == node.sourceId }?.name.orEmpty()
                        }
                        val cleanNodeName = remember(node.name) {
                            VaneFormatters.stripLeadingFlagEmoji(node.name)
                        }

                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(shape)
                                .background(colors.sheetSurface),
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(48.dp)
                                    .clickable(role = if (groupMode == "pin") Role.RadioButton else Role.Checkbox) {
                                        selectedTags = if (groupMode == "pin") {
                                            setOf(node.tag)
                                        } else {
                                            LinkedHashSet(selectedTags).apply {
                                                if (checked) remove(node.tag) else add(node.tag)
                                            }
                                        }
                                    }
                                    .padding(horizontal = 16.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                RegionOrSemanticLead(
                                    codeOrId = UiHumanizers.effectiveNodeRegion(node),
                                    fallbackName = "${node.name} ${node.sourceBadge} $providerName",
                                )
                                Spacer(Modifier.width(12.dp))
                                Row(
                                    modifier = Modifier.weight(1f),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text(
                                        text = cleanNodeName,
                                        style = VaneTypo.tabular(
                                            size = 15.sp,
                                            weight = if (checked) FontWeight.Medium else FontWeight.Normal,
                                            color = if (checked && groupMode == "exclude") {
                                                colors.textSecondary
                                            } else {
                                                colors.textPrimary
                                            },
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

                                if (checked) {
                                    Spacer(Modifier.width(8.dp))
                                    Icon(
                                        imageVector = if (groupMode == "exclude") {
                                            VaneIcons.MinusCircle
                                        } else {
                                            VaneIcons.Check
                                        },
                                        contentDescription = if (groupMode == "exclude") "已排除" else "已勾选",
                                        tint = if (groupMode == "exclude") colors.danger else colors.accent,
                                        modifier = Modifier.size(16.dp),
                                    )
                                }
                            }
                            if (index < editorNodes.lastIndex) {
                                VaneInsetDivider(startIndent = 46.dp, endIndent = 16.dp)
                            }
                        }
                    }
                }

                if (initialGroup != null) {
                    item(key = "editor_delete_card", contentType = "delete_card") {
                        Spacer(Modifier.height(18.dp))
                        VaneGroupedCard(inSheet = true) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(48.dp)
                                    .clickable(role = Role.Button) { onDelete(initialGroup.id) },
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = "删除此策略组",
                                    style = VaneTypo.tabular(
                                        size = 15.sp,
                                        weight = FontWeight.Medium,
                                        color = colors.danger,
                                    ),
                                )
                            }
                        }
                    }
                }
            }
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
            codeOrId = UiHumanizers.effectiveNodeRegion(node),
            fallbackName = "${node.name} ${node.sourceBadge} $providerHint",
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
        // These are end-to-end proxy probes, not local LAN pings. Chained
        // residential exits commonly take 500–1500 ms and are still healthy.
        latencyMs <= 800 -> colors.latencyGood
        latencyMs <= 1500 -> colors.warning
        else -> colors.danger
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AddRouteBottomSheet(
    snapshot: SnapshotDto,
    initialGroup: String,
    onDismiss: () -> Unit,
    onSubmit: (List<String>, String) -> Unit,
) {
    val colors = VaneTheme.colors
    var selectedKind by remember { mutableStateOf("suffix") }
    var ruleValue by remember { mutableStateOf("") }
    var targetId by remember { mutableStateOf(initialGroup) }

    val kindOptions = listOf(
        "suffix" to "后缀",
        "domain" to "域名",
        "keyword" to "关键词",
        "app" to "应用",
        "cidr" to "网段",
    )

    val basicFlowChoices = remember {
        listOf(
            "direct" to "直连",
            "block" to "拦截",
        )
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
                "keyword" -> "例如 tracking"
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
                    text = "归属出口组",
                    style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                    modifier = Modifier.padding(start = 16.dp, bottom = 6.dp),
                )
                VaneGroupedCard(inSheet = true) {
                    basicFlowChoices.forEachIndexed { idx, (id, label) ->
                        StrategySheetRow(
                            targetId = id,
                            label = label,
                            selected = targetId.equals(id, ignoreCase = true),
                            onClick = { targetId = id },
                        )
                        if (idx < basicFlowChoices.lastIndex) {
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

/**
 * White-Box Rule Inspector & In-Place Override Sheet (`规则明细`):
 * - Unpacks binary `.srs` rule-sets + built-in supplements into browsable, searchable rules.
 * - Real-time search & probe verdict card: type any domain / IP / package name to test whether
 *   it matches this rule, see the exact matching sub-rule, and 1-tap `+ 补充` or `豁免` / `恢复`.
 * - In-place custom overrides (`+ 补充进本组` / `- 从本组豁免`) persist into the same route entry in
 *   `vane.yaml` without splitting new rows onto the home screen.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun RuleInspectorSheet(
    route: RouteViewDto,
    snapshot: SnapshotDto,
    onDismiss: () -> Unit,
    onSwitchToTargetPicker: () -> Unit,
    onInspectRoute: suspend (index: Int, query: String, limit: Int) -> RouteInspectDto?,
    onUpdateRouteRules: (
        index: Int,
        matchTokens: List<String>,
        excludeTokens: List<String>,
        toastMessage: String?,
        onDone: (() -> Unit)?,
    ) -> Unit,
    onDeleteRoute: (routeIndex: Int) -> Unit,
) {
    val colors = VaneTheme.colors
    val isCompactPolicyView = snapshot.routes.isNotEmpty() && snapshot.routes.all { it.group.isEmpty() }
    val screenHeightDp = LocalConfiguration.current.screenHeightDp.dp
    val maxSheetHeight = (screenHeightDp * 0.86f).coerceAtLeast(380.dp)

    var searchQuery by remember(route.index) { mutableStateOf("") }
    var inspectState by remember(route.index) { mutableStateOf<RouteInspectDto?>(null) }
    var loading by remember(route.index) { mutableStateOf(true) }
    var showManualAdd by remember(route.index) { mutableStateOf(false) }
    var manualMode by remember(route.index) { mutableStateOf("add") }
    var manualKind by remember(route.index) { mutableStateOf("suffix") }
    var manualInput by remember(route.index) { mutableStateOf("") }

    LaunchedEffect(route.index, route.match, route.exclude, searchQuery) {
        val trimmed = searchQuery.trim()
        if (trimmed.isNotEmpty() && inspectState != null) {
            delay(110L)
        }
        loading = inspectState == null
        val loaded = onInspectRoute(route.index, trimmed, 80)
        if (loaded != null) {
            inspectState = loaded
        }
        loading = false
    }

    val humanized = remember(route.match, route.exclude) {
        UiHumanizers.humanizeRouteMatch(route.match, route.exclude)
    }
    val displayTargetId = remember(
        route.action,
        route.effectiveTarget,
        route.configuredTarget,
        route.degraded,
    ) {
        when {
            route.action.equals("reject", ignoreCase = true) -> "block"
            route.degraded -> route.effectiveTarget.ifBlank { route.configuredTarget }
            else -> route.configuredTarget.ifBlank { route.effectiveTarget }
        }
    }
    val targetLabel = remember(snapshot, displayTargetId) {
        UiHumanizers.displayOutboundName(snapshot, displayTargetId)
    }
    val targetColor = when (displayTargetId.lowercase()) {
        "block", "reject" -> colors.danger
        "direct" -> colors.textSecondary
        else -> colors.accent
    }

    val inspect = inspectState
    val addedRules = remember(route.match) {
        route.match.filter { raw ->
            val k = raw.substringBefore(':', "").trim().lowercase()
            k != "ruleset" && k != "geosite" && k != "geoip"
        }
    }
    val excludedRules = route.exclude

    fun addSupplementToken(rawTok: String) {
        val tok = rawTok.trim()
        if (tok.isEmpty()) return
        val nextMatch = if (route.match.any { it.equals(tok, ignoreCase = true) }) {
            route.match
        } else {
            route.match + tok
        }
        val nextExclude = route.exclude.filterNot { it.equals(tok, ignoreCase = true) }
        val friendly = UiHumanizers.humanizeSingleToken(tok).first
        onUpdateRouteRules(route.index, nextMatch, nextExclude, "已补充 $friendly", null)
    }

    fun removeSupplementToken(rawTok: String) {
        if (route.match.size <= 1) return
        val nextMatch = route.match.filterNot { it.equals(rawTok, ignoreCase = true) }
        if (nextMatch.isEmpty()) return
        val friendly = UiHumanizers.humanizeSingleToken(rawTok).first
        onUpdateRouteRules(route.index, nextMatch, route.exclude, "已移除补充项 $friendly", null)
    }

    fun exemptRuleToken(rawTok: String) {
        val tok = rawTok.trim()
        if (tok.isEmpty()) return
        // If this token was manually added by the user and other match tokens remain, remove it cleanly.
        if (addedRules.any { it.equals(tok, ignoreCase = true) } && route.match.size > 1) {
            removeSupplementToken(tok)
            return
        }
        if (route.exclude.any { it.equals(tok, ignoreCase = true) }) return
        val nextExclude = route.exclude + tok
        val friendly = UiHumanizers.humanizeSingleToken(tok).first
        onUpdateRouteRules(route.index, route.match, nextExclude, "已删除 $friendly", null)
    }

    fun restoreExemptToken(rawTok: String) {
        val tok = rawTok.trim()
        val nextExclude = route.exclude.filterNot { ex ->
            ex.equals(tok, ignoreCase = true) ||
                (tok.contains(" (") && ex.equals(tok.substringBefore(" (").trim(), ignoreCase = true))
        }
        if (nextExclude.size == route.exclude.size) return
        val friendly = UiHumanizers.humanizeSingleToken(tok.substringBefore(" (").trim()).first
        onUpdateRouteRules(route.index, route.match, nextExclude, "已重新添加 $friendly", null)
    }

    val headerSubtitle = remember(inspect?.builtinTotal, addedRules.size, excludedRules.size, loading) {
        buildList {
            val total = inspect?.builtinTotal ?: 0
            if (total > 0) {
                val effective = (total + addedRules.size - excludedRules.size).coerceAtLeast(0)
                add("$effective 条规则")
            } else if (!loading) {
                add("${route.match.size} 条规则")
            }
        }.joinToString(" · ")
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.sheetBg,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        dragHandle = { VaneSheetDragHandle() },
    ) {
        val minInspectorHeight = (screenHeightDp * 0.58f).coerceAtLeast(320.dp).coerceAtMost(maxSheetHeight)
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = minInspectorHeight, max = maxSheetHeight)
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
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                    text = when {
                        route.configuredTarget.lowercase() in listOf("block", "reject") -> "拦截"
                        route.configuredTarget.equals("direct", ignoreCase = true) -> "直连"
                        isCompactPolicyView -> "住宅专属"
                        else -> humanized.title
                    },
                            style = VaneTypo.tabular(
                                size = 18.sp,
                                weight = FontWeight.SemiBold,
                                color = colors.textPrimary,
                            ),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (headerSubtitle.isNotEmpty()) {
                            Spacer(Modifier.height(2.dp))
                            Text(
                                text = headerSubtitle,
                                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }

                    Spacer(Modifier.width(10.dp))

                    Row(
                        modifier = Modifier
                            .height(30.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .background(colors.groove)
                            .clickable(role = Role.Button, onClick = onSwitchToTargetPicker)
                            .padding(horizontal = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = targetLabel,
                            style = VaneTypo.tabular(
                                size = 13.sp,
                                weight = FontWeight.Medium,
                                color = targetColor,
                            ),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.widthIn(max = 132.dp),
                        )
                        Spacer(Modifier.width(4.dp))
                        Icon(
                            imageVector = VaneIcons.ChevronRight,
                            contentDescription = "切换分流目标",
                            tint = colors.chevron,
                            modifier = Modifier.size(13.dp),
                        )
                    }
                }

                Spacer(Modifier.height(10.dp))

                VaneSearchBar(
                    query = searchQuery,
                    onQueryChange = { searchQuery = it },
                    placeholder = "搜索规则，或输入域名 / IP 测试与增减",
                    height = 38.dp,
                    asciiUriKeyboard = true,
                )

                Spacer(Modifier.height(10.dp))
            }

            val inspectorListState = rememberLazyListState()
            LazyColumn(
                state = inspectorListState,
                modifier = Modifier
                    .weight(1f, fill = false)
                    .fillMaxWidth()
                    .vaneSpringOverscroll(inspectorListState, inBottomSheet = true),
                contentPadding = PaddingValues(start = 18.dp, end = 18.dp, top = 2.dp, bottom = 24.dp),
            ) {
                val probe = inspect?.probe
                if (searchQuery.isNotBlank() && probe != null) {
                    item(key = "probe_verdict", contentType = "probe") {
                        ProbeVerdictCard(
                            probe = probe,
                            canRemoveLastMatch = route.match.size > 1,
                            addedRules = addedRules,
                            onAddSupplement = { tok -> addSupplementToken(tok) },
                            onExempt = { tok -> exemptRuleToken(tok) },
                            onRestore = { tok -> restoreExemptToken(tok) },
                        )
                        Spacer(Modifier.height(14.dp))
                    }
                }

                val builtinTotal = inspect?.builtinTotal ?: 0
                val showCustomSection = (searchQuery.isBlank() || addedRules.isNotEmpty() || showManualAdd) &&
                    (addedRules.isNotEmpty() || showManualAdd || builtinTotal == 0)
                if (showCustomSection) {
                    item(key = "custom_overrides_header", contentType = "header") {
                        val customTotal = addedRules.size
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = 16.dp, end = 10.dp, bottom = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = if (customTotal > 0) "我添加的规则 ($customTotal)" else "自定义规则",
                                style = VaneTypo.tabular(
                                    size = 12.sp,
                                    weight = FontWeight.Medium,
                                    color = colors.textSecondary,
                                ),
                                modifier = Modifier.weight(1f),
                            )
                            Text(
                                text = if (showManualAdd) "收起" else "+ 添加规则",
                                style = VaneTypo.tabular(
                                    size = 13.sp,
                                    weight = FontWeight.Medium,
                                    color = colors.accent,
                                ),
                                modifier = Modifier
                                    .clip(RoundedCornerShape(6.dp))
                                    .clickable(role = Role.Button) { showManualAdd = !showManualAdd }
                                    .padding(horizontal = 6.dp, vertical = 2.dp),
                            )
                        }
                    }

                    if (showManualAdd) {
                        item(key = "manual_override_editor", contentType = "manual_editor") {
                            ManualOverrideEditorCard(
                                mode = manualMode,
                                onModeChange = { manualMode = it },
                                kind = manualKind,
                                onKindChange = { manualKind = it },
                                input = manualInput,
                                onInputChange = { manualInput = it },
                                onConfirm = {
                                    val rawVal = manualInput.trim()
                                    if (rawVal.isNotEmpty()) {
                                        val tokens = rawVal
                                            .split(',', '，', ' ')
                                            .map { it.trim() }
                                            .filter { it.isNotEmpty() }
                                            .map { item -> if (item.contains(':')) item else "$manualKind:$item" }
                                        if (manualMode == "add") {
                                            val mergedMatch = (route.match + tokens).distinctBy { it.lowercase() }
                                            val tokenSet = tokens.map { it.lowercase() }.toHashSet()
                                            val cleanedExcl = route.exclude.filterNot { tokenSet.contains(it.lowercase()) }
                                            onUpdateRouteRules(route.index, mergedMatch, cleanedExcl, "已补充进本组", null)
                                        } else {
                                            val mergedExcl = (route.exclude + tokens).distinctBy { it.lowercase() }
                                onUpdateRouteRules(route.index, route.match, mergedExcl, "已删除规则", null)
                                        }
                                        manualInput = ""
                                        showManualAdd = false
                                    }
                                },
                            )
                            Spacer(Modifier.height(10.dp))
                        }
                    }

                    if (addedRules.isNotEmpty()) {
                        item(key = "custom_overrides_list", contentType = "custom_list") {
                            val combined = remember(addedRules, excludedRules) {
                                addedRules.map { true to it }
                            }
                            VaneGroupedCard(inSheet = true) {
                                combined.forEachIndexed { idx, (isAdded, tok) ->
                                    val (itemTitle, itemKind) = remember(tok) {
                                        UiHumanizers.humanizeSingleToken(tok)
                                    }
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height(48.dp)
                                            .padding(start = 16.dp, end = 12.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                    ) {
                                        Box(
                                            modifier = Modifier
                                                .height(22.dp)
                                                .clip(RoundedCornerShape(6.dp))
                                                .background(
                                                    if (isAdded) colors.accent.copy(alpha = 0.12f) else colors.warningSoft,
                                                )
                                                .padding(horizontal = 6.dp),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            Text(
                                            text = if (isAdded) "我添加的" else "已删除",
                                                style = VaneTypo.tabular(
                                                    size = 11.sp,
                                                    weight = FontWeight.Medium,
                                                    color = if (isAdded) colors.accent else colors.warning,
                                                ),
                                            )
                                        }
                                        Spacer(Modifier.width(10.dp))
                                        Row(
                                            modifier = Modifier.weight(1f),
                                            verticalAlignment = Alignment.CenterVertically,
                                        ) {
                                            Text(
                                                text = itemTitle,
                                                style = VaneTypo.tabular(size = 14.sp, color = colors.textPrimary),
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.weight(1f, fill = false),
                                            )
                                            Spacer(Modifier.width(6.dp))
                                            Text(
                                                text = itemKind,
                                                style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                                                maxLines = 1,
                                            )
                                        }

                                        val canMutate = !isAdded || route.match.size > 1
                                        if (canMutate) {
                                            Spacer(Modifier.width(8.dp))
                                            InspectorCompactActionChip(
                                        text = if (isAdded) "删除" else "重新添加",
                                                tint = if (isAdded) colors.danger else colors.accent,
                                                onClick = {
                                                    if (isAdded) removeSupplementToken(tok) else restoreExemptToken(tok)
                                                },
                                            )
                                        }
                                    }
                                    if (idx < combined.lastIndex) {
                                        VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
                                    }
                                }
                            }
                            Spacer(Modifier.height(14.dp))
                        }
                    }
                }

                if (builtinTotal > 0 && inspect != null) {
                    item(key = "builtin_header", contentType = "header") {
                        val shown = inspect.builtinItems.count { !it.excluded }
                        val matchedCount = inspect.filteredTotal
                        val effectiveTotal = (builtinTotal - excludedRules.size).coerceAtLeast(0)
                        val countDesc = if (searchQuery.isBlank()) {
                            if (effectiveTotal > shown) "前 $shown / 共 $effectiveTotal 条" else "$effectiveTotal 条"
                        } else {
                            if (matchedCount > shown) "前 $shown / 匹配 $matchedCount 条" else "匹配 $matchedCount 条"
                        }
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 16.dp)
                                .padding(bottom = 6.dp),
                            verticalAlignment = Alignment.Top,
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = if (searchQuery.isBlank()) "规则明细 ($countDesc)" else "匹配的规则 ($countDesc)",
                                    style = VaneTypo.tabular(
                                        size = 12.sp,
                                        weight = FontWeight.Medium,
                                        color = colors.textSecondary,
                                    ),
                                )
                                if (inspect.sources.size >= 2 && searchQuery.isBlank()) {
                                    Spacer(Modifier.height(2.dp))
                                    Text(
                                        text = inspect.sources.joinToString(" · ") { "${it.name} ${it.count}" },
                                        style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                            }
                            if (searchQuery.isBlank() && addedRules.isEmpty() && !showManualAdd) {
                                Spacer(Modifier.width(10.dp))
                                Text(
                                    text = "+ 添加规则",
                                    style = VaneTypo.tabular(
                                        size = 13.sp,
                                        weight = FontWeight.Medium,
                                        color = colors.accent,
                                    ),
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(6.dp))
                                        .clickable(role = Role.Button) { showManualAdd = true }
                                        .padding(horizontal = 6.dp, vertical = 2.dp),
                                )
                            }
                        }
                    }

                    val visibleItems = inspect.builtinItems.filterNot { it.excluded }
                    if (visibleItems.isEmpty()) {
                        item(key = "builtin_empty_filter", contentType = "empty") {
                            VaneGroupedCard(inSheet = true) {
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 16.dp, vertical = 14.dp),
                                ) {
                                    Text(
                                        text = "没有包含该词的规则",
                                        style = VaneTypo.tabular(size = 13.sp, color = colors.textMuted),
                                    )
                                }
                            }
                        }
                    } else {
                        val showSourceSub = inspect.sources.size >= 2
                        itemsIndexed(
                            items = visibleItems,
                            key = { _, item -> item.token },
                            contentType = { _, _ -> "builtin_rule" },
                        ) { index, item ->
                            val shape = groupedItemShape(index, visibleItems.size)
                            val (ruleTitle, ruleKind) = remember(item.token) {
                                UiHumanizers.humanizeSingleToken(item.token)
                            }
                            val directlyExcluded = remember(route.exclude, item.token) {
                                route.exclude.any { it.equals(item.token, ignoreCase = true) }
                            }

                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(shape)
                                    .background(colors.sheetSurface),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .heightIn(min = if (showSourceSub) 50.dp else 46.dp)
                                        .padding(start = 16.dp, end = 12.dp, top = 7.dp, bottom = 7.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Column(modifier = Modifier.weight(1f)) {
                                        Row(verticalAlignment = Alignment.CenterVertically) {
                                            Text(
                                                text = ruleTitle,
                                                style = VaneTypo.tabular(
                                                    size = 14.sp,
                                                    color = if (item.excluded) colors.textMuted else colors.textPrimary,
                                                ),
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.weight(1f, fill = false),
                                            )
                                            Spacer(Modifier.width(6.dp))
                                            Text(
                                                text = ruleKind,
                                                style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                                                maxLines = 1,
                                            )
                                        }
                                        if (showSourceSub && item.source.isNotBlank()) {
                                            Text(
                                                text = item.source,
                                                style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                                                maxLines = 1,
                                            )
                                        }
                                    }

                                    Spacer(Modifier.width(8.dp))

                                    if (item.excluded) {
                                        InspectorCompactActionChip(
                                            text = if (directlyExcluded) "重新添加" else "已删除",
                                            tint = if (directlyExcluded) colors.accent else colors.textMuted,
                                            enabled = directlyExcluded,
                                            onClick = { restoreExemptToken(item.token) },
                                        )
                                    } else {
                                        InspectorCompactActionChip(
                                            text = "删除",
                                            tint = colors.textSecondary,
                                            onClick = { exemptRuleToken(item.token) },
                                        )
                                    }
                                }
                                if (index < inspect.builtinItems.lastIndex) {
                                    VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
                                }
                            }
                        }
                    }
                }

                if (searchQuery.isBlank()) {
                    item(key = "delete_route_footer", contentType = "delete_card") {
                        Spacer(Modifier.height(18.dp))
                        VaneGroupedCard(inSheet = true) {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(48.dp)
                                    .clickable(role = Role.Button) { onDeleteRoute(route.index) },
                                contentAlignment = Alignment.Center,
                            ) {
                                Text(
                                    text = "删除此分流规则",
                                    style = VaneTypo.tabular(
                                        size = 15.sp,
                                        weight = FontWeight.Medium,
                                        color = colors.danger,
                                    ),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ProbeVerdictCard(
    probe: RouteProbeDto,
    canRemoveLastMatch: Boolean,
    addedRules: List<String>,
    onAddSupplement: (String) -> Unit,
    onExempt: (String) -> Unit,
    onRestore: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    val rawMatched = probe.matchedToken.substringBefore(" (").trim()
    val sourceTag = probe.matchedToken.substringAfter(" (", "").removeSuffix(")").trim()
    val matchedLabel = remember(rawMatched, sourceTag) {
        if (rawMatched.contains(':')) {
            val (t, k) = UiHumanizers.humanizeSingleToken(rawMatched)
            if (sourceTag.isNotEmpty()) "$t ($k · $sourceTag)" else "$t ($k)"
        } else {
            probe.matchedToken
        }
    }
    val suggestedLabel = remember(probe.suggestedToken) {
        if (probe.suggestedToken.contains(':')) {
            val (t, k) = UiHumanizers.humanizeSingleToken(probe.suggestedToken)
            "$t ($k)"
        } else {
            probe.suggestedToken
        }
    }

    VaneGroupedCard(inSheet = true) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(min = 54.dp)
                .padding(start = 16.dp, end = 12.dp, top = 10.dp, bottom = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                when (probe.status) {
                    "matched" -> {
                        Text(
                            text = "已包含在本规则内",
                            style = VaneTypo.tabular(
                                size = 14.sp,
                                weight = FontWeight.Medium,
                                color = colors.connectedGreen,
                            ),
                        )
                        if (matchedLabel.isNotEmpty()) {
                            Spacer(Modifier.height(2.dp))
                            Text(
                                text = "命中 $matchedLabel",
                                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    "excluded" -> {
                        Text(
                            text = "已从本规则豁免",
                            style = VaneTypo.tabular(
                                size = 14.sp,
                                weight = FontWeight.Medium,
                                color = colors.warning,
                            ),
                        )
                        if (matchedLabel.isNotEmpty()) {
                            Spacer(Modifier.height(2.dp))
                            Text(
                                text = "豁免项 $matchedLabel",
                                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    else -> {
                        Text(
                            text = "未包含在本规则内",
                            style = VaneTypo.tabular(
                                size = 14.sp,
                                weight = FontWeight.Medium,
                                color = colors.textPrimary,
                            ),
                        )
                        Spacer(Modifier.height(2.dp))
                        Text(
                            text = if (suggestedLabel.isNotEmpty()) {
                                "可按 $suggestedLabel 补充进本组"
                            } else {
                                "输入完整域名、网段或包名即可补充"
                            },
                            style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                }
            }

            Spacer(Modifier.width(10.dp))

            when (probe.status) {
                "matched" -> {
                    val targetTok = probe.suggestedToken.ifBlank { rawMatched }
                    val isOnlyCustomMatch = !canRemoveLastMatch &&
                        addedRules.any { it.equals(targetTok, ignoreCase = true) }
                    if (targetTok.isNotEmpty() && !isOnlyCustomMatch) {
                        InspectorCompactActionChip(
                            text = "豁免",
                            tint = colors.warning,
                            onClick = { onExempt(targetTok) },
                        )
                    }
                }
                "excluded" -> {
                    val targetTok = rawMatched.ifBlank { probe.suggestedToken }
                    if (targetTok.isNotEmpty()) {
                        InspectorCompactActionChip(
                            text = "恢复",
                            tint = colors.accent,
                            onClick = { onRestore(targetTok) },
                        )
                    }
                }
                else -> {
                    if (probe.suggestedToken.isNotEmpty()) {
                        InspectorCompactActionChip(
                            text = "+ 补充",
                            tint = colors.accent,
                            filledAccent = true,
                            onClick = { onAddSupplement(probe.suggestedToken) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ManualOverrideEditorCard(
    mode: String,
    onModeChange: (String) -> Unit,
    kind: String,
    onKindChange: (String) -> Unit,
    input: String,
    onInputChange: (String) -> Unit,
    onConfirm: () -> Unit,
) {
    val colors = VaneTheme.colors
    val placeholder = when (kind) {
        "suffix" -> "例如 new-ai.com"
        "domain" -> "例如 api.example.com"
        "app" -> "例如 com.openai.chatgpt"
        else -> "例如 160.79.104.0/21"
    }
    val canSubmit = input.trim().isNotEmpty()

    VaneGroupedCard(inSheet = true) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            VaneSegmentedControl(
                options = listOf(
                    "add" to "+ 补充进本组",
                    "exclude" to "- 从本组豁免",
                ),
                selected = mode,
                onSelect = onModeChange,
                height = 32.dp,
                onCard = true,
                modifier = Modifier.fillMaxWidth(),
            )
            VaneSegmentedControl(
                options = listOf(
                    "suffix" to "后缀",
                    "domain" to "域名",
                    "app" to "应用",
                    "cidr" to "网段",
                ),
                selected = kind,
                onSelect = onKindChange,
                height = 32.dp,
                onCard = true,
                modifier = Modifier.fillMaxWidth(),
            )
        }
        VaneInsetDivider(startIndent = 14.dp, endIndent = 14.dp)
        VaneTextField(
            value = input,
            onValueChange = onInputChange,
            placeholder = placeholder,
            height = 44.dp,
            horizontalPadding = 16.dp,
            asciiMono = true,
        )
        VaneInsetDivider(startIndent = 14.dp, endIndent = 14.dp)
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(44.dp)
                .clickable(enabled = canSubmit, role = Role.Button, onClick = onConfirm),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = if (mode == "add") "确认补充" else "确认豁免",
                style = VaneTypo.tabular(
                    size = 14.sp,
                    weight = FontWeight.SemiBold,
                    color = if (canSubmit) colors.accent else colors.textMuted,
                ),
            )
        }
    }
}

@Composable
private fun InspectorCompactActionChip(
    text: String,
    tint: Color,
    enabled: Boolean = true,
    filledAccent: Boolean = false,
    onClick: () -> Unit,
) {
    val colors = VaneTheme.colors
    val bg = if (filledAccent) colors.accent else colors.cardGroove
    val fg = if (filledAccent) Color.White else tint
    Box(
        modifier = Modifier
            .height(30.dp)
            .clip(RoundedCornerShape(8.dp))
            .background(bg)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = text,
            style = VaneTypo.tabular(
                size = 12.sp,
                weight = FontWeight.Medium,
                color = fg,
            ),
            maxLines = 1,
        )
    }
}
