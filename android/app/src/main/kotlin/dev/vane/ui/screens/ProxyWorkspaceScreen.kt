package dev.vane.ui.screens

// Unified Stash + Surge flagship Proxy Workspace across Xiaomi 18 Fold's three postures:
//   - CompactPortrait (~425x623): Calm Hero control card + Mode bar + equal-height 2-line route list
//     with in-place ModalBottomSheet for 1-thumb speed-test & node picking, plus push-in RouteDetail.
//   - ExpandedPortrait (~608x860): Compact 1-row VPN + Mode bar + wide grouped routes + 2-col picker sheet.
//   - ExpandedLandscape (~860x608): Surge iPad/Mac-style 2-pane cockpit — left route list + right live
//     workspace toggling seamlessly between Node Matrix (2-col) and RouteDetail (rules/services/pool).
//
// 1Hz tick subscriptions are strictly isolated inside tiny leaf composables so node grids never recompose.

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.Alert
import dev.vane.data.ExitProbeResult
import dev.vane.data.Node
import dev.vane.data.Route
import dev.vane.data.RouteFilterPreview
import dev.vane.data.RuleTest
import dev.vane.data.VaneTickState
import dev.vane.state.VaneTab
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.DelayBadge
import dev.vane.ui.theme.FoldLayoutMode
import dev.vane.ui.theme.LocalBottomInset
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.RegionFlag
import dev.vane.ui.theme.StatusDot
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneButton
import dev.vane.ui.theme.VaneButtonVariant
import dev.vane.ui.theme.VaneCaption
import dev.vane.ui.theme.VaneCard
import dev.vane.ui.theme.VaneEmptyState
import dev.vane.ui.theme.VaneIconTouchButton
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneKeyValue
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneRule
import dev.vane.ui.theme.VaneSearchBar
import dev.vane.ui.theme.VaneSectionHeader
import dev.vane.ui.theme.VaneSegmentedControl
import dev.vane.ui.theme.VaneSubtitle
import dev.vane.ui.theme.VaneSwitch
import dev.vane.ui.theme.VaneTnumCaption
import dev.vane.ui.theme.VaneTnumLabel
import dev.vane.ui.theme.cleanNodeDisplayName
import dev.vane.ui.theme.countryName
import dev.vane.ui.theme.formatBytes
import dev.vane.ui.theme.formatRate
import dev.vane.ui.theme.healthLabel
import dev.vane.ui.theme.resolveCountryCode
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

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

internal fun formatBandwidthText(bps: Long): String {
    if (bps <= 0L) return ""
    val mb = bps.toDouble() / (1024.0 * 1024.0)
    return if (mb >= 1.0) "%.1f MB/s".format(mb) else "${bps / 1024} KB/s"
}

private fun shortPolicyLabel(policy: String): String = when (policy) {
    "auto" -> "自动"
    "fallback" -> "备用"
    "fixed" -> "固定"
    else -> policy.ifEmpty { "代理" }
}

private fun fullPolicyLabel(policy: String): String = when (policy) {
    "auto" -> "自动优选"
    "fallback" -> "故障转移"
    "fixed" -> "固定节点"
    else -> policy.ifEmpty { "代理" }
}

private fun nonProxyActionLabel(action: String): String = when (action) {
    "direct" -> "直连"
    "reject" -> "拦截"
    else -> action.uppercase()
}

private fun filterNodesForRoute(
    route: Route,
    query: String,
    region: String,
    sortByDelay: Boolean,
    hideFailed: Boolean,
    onlyNonCn: Boolean,
    exitProbes: Map<String, ExitProbeResult>,
): List<Node> {
    val needle = query.trim()
    var list = route.nodes
    if (region != "all") {
        list = list.filter { node ->
            val code = effectiveExitOf(node, exitProbes).flagCode.ifEmpty { "OTHER" }
            code == region
        }
    }
    if (hideFailed) list = list.filter { !it.failed }
    if (onlyNonCn) {
        list = list.filter { node ->
            val eff = effectiveExitOf(node, exitProbes)
            !eff.isCn && !eff.isSpoof
        }
    }
    if (needle.isNotEmpty()) {
        list = list.filter { node ->
            val eff = effectiveExitOf(node, exitProbes)
            node.name.contains(needle, ignoreCase = true) ||
                node.provider.contains(needle, ignoreCase = true) ||
                eff.country.contains(needle, ignoreCase = true)
        }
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
    return list
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class, ExperimentalFoundationApi::class)
@Composable
fun ProxyWorkspaceScreen(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    layoutMode: FoldLayoutMode,
    onToggleTunnel: () -> Unit,
    onSetMode: (String) -> Unit,
    onSelectRoute: (String?) -> Unit,
    onOpenRouteEditor: (String) -> Unit,
    onCloseRouteEditor: () -> Unit,
    onConsumeFocus: () -> Unit,
    onSelectNode: (String, String) -> Unit,
    onSetPolicy: (String, String) -> Unit,
    onSetLock: (String, Boolean) -> Unit,
    onSetRejectDrop: (String, Boolean) -> Unit,
    onSetServices: (String, List<String>) -> Unit,
    onAddRule: (String, String, Boolean) -> Unit,
    onSetRuleDrop: (String, String, Boolean) -> Unit,
    onDeleteRule: (String, String) -> Unit,
    onAddRuleSet: (String, String, String) -> Unit,
    onDeleteRuleSet: (String) -> Unit,
    onRefreshRuleSet: (String) -> Unit,
    onAddAppRule: (String, String) -> Unit,
    onDeleteAppRule: (String) -> Unit,
    onTestAddress: (String, (RuleTest?) -> Unit) -> Unit,
    onPreviewFilter: (String, String, List<String>, String, String, Boolean, List<String>, (RouteFilterPreview?) -> Unit) -> Unit,
    onSetFilters: (String, String, List<String>, String, String, Boolean, List<String>) -> Unit,
    onReorder: (List<String>) -> Unit,
    onProbeSpeed: (String?) -> Unit,
    onProbeExit: (String) -> Unit,
    onProbeExitBatch: (String?, Boolean) -> Unit,
    onProbeBandwidthNode: (String) -> Unit,
    onProbeBandwidthGroup: (String) -> Unit,
    onCancelBandwidthProbe: () -> Unit,
    onSelectTab: (VaneTab) -> Unit,
    onHandleAlert: (Alert) -> Unit,
    onCopied: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val bottomInset = LocalBottomInset.current
    val snapshot = state.snapshot
    val routes = snapshot.routes
    val proxyRoutes = remember(routes) { routes.filter { it.isProxy } }
    val otherRoutes = remember(routes) { routes.filter { !it.isProxy } }
    val landscape = layoutMode == FoldLayoutMode.ExpandedLandscape

    var pickerRouteId by remember { mutableStateOf<String?>(null) }
    var inspected by remember { mutableStateOf<Pair<Route, Node>?>(null) }
    var reorderMode by remember { mutableStateOf(false) }

    // Open picker sheet automatically when navigated from an Alert ("pick_node") on portrait postures.
    LaunchedEffect(state.focusProxyGroupId, landscape, routes) {
        val targetId = state.focusProxyGroupId ?: return@LaunchedEffect
        if (landscape) {
            onSelectRoute(targetId)
        } else {
            if (routes.any { it.id == targetId && it.isProxy }) {
                pickerRouteId = targetId
            }
        }
        onConsumeFocus()
    }

    // Portrait pushed RouteDetail view when editing a route's rules/services/node-pool.
    if (!landscape && state.editingRouteId != null) {
        val editingRoute = routes.firstOrNull { it.id == state.editingRouteId }
        if (editingRoute != null) {
            RouteDetail(
                route = editingRoute,
                serviceCatalog = snapshot.serviceCatalog,
                tickFlow = tickFlow,
                appRules = state.settings.local.appRules.filter { it.groupId == editingRoute.id },
                exitProbes = state.exitProbes,
                tunnelActive = state.tunnelActive,
                onOpenProxyGroup = {
                    onCloseRouteEditor()
                    if (editingRoute.isProxy) pickerRouteId = editingRoute.id
                },
                onSetPolicy = onSetPolicy,
                onSetLock = onSetLock,
                onSetRejectDrop = onSetRejectDrop,
                onSetServices = onSetServices,
                onAddRule = onAddRule,
                onSetRuleDrop = onSetRuleDrop,
                onDeleteRule = onDeleteRule,
                onAddRuleSet = onAddRuleSet,
                onDeleteRuleSet = onDeleteRuleSet,
                onRefreshRuleSet = onRefreshRuleSet,
                onAddAppRule = onAddAppRule,
                onDeleteAppRule = onDeleteAppRule,
                onTestAddress = onTestAddress,
                onPreviewFilter = onPreviewFilter,
                onSetFilters = onSetFilters,
                onBack = onCloseRouteEditor,
                modifier = modifier.fillMaxSize(),
            )
            return
        }
    }

    if (landscape) {
        // Surge iPad / Mac 2-pane cockpit for Xiaomi 18 Fold Inner Landscape (~860x608)
        val activeRoute = routes.firstOrNull { it.id == state.selectedRouteId }
            ?: proxyRoutes.firstOrNull()
            ?: routes.firstOrNull()
        var rightPaneTab by remember(activeRoute?.id, state.editingRouteId) {
            mutableStateOf(
                if (activeRoute != null && !activeRoute.isProxy) 1
                else if (state.editingRouteId != null && state.editingRouteId == activeRoute?.id) 1
                else 0,
            )
        }

        Row(modifier.fillMaxSize()) {
            // Left column: compact control card + grouped proxy routes on top + static routes below
            LazyColumn(
                modifier = Modifier
                    .weight(0.39f)
                    .fillMaxHeight()
                    .background(colors.bg),
                contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 12.dp, bottom = 20.dp + bottomInset),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                item(key = "hero_landscape") {
                    // TabRail owns the VPN toggle, TopBar owns live throughput, and Diagnostics owns
                    // today's totals — Proxy focuses purely on mode selection & exit policies.
                    InnerProxyModeCard(
                        tunnelActive = state.tunnelActive,
                        coreReady = state.coreReady,
                        coreError = state.coreError,
                        mode = snapshot.mode,
                        onSetMode = onSetMode,
                    )
                }

                if (snapshot.alerts.isNotEmpty()) {
                    items(snapshot.alerts, key = { "alert_${it.code}_${it.groupId}" }) { alert ->
                        CalmAlertRow(alert = alert, onAction = { onHandleAlert(alert) })
                    }
                }

                if (snapshot.importedRouting.isNotEmpty()) {
                    item(key = "imported_banner") {
                        ImportedRoutingNotice(snapshot.importedRouting)
                    }
                }

                if (proxyRoutes.isNotEmpty()) {
                    item(key = "proxy_routes_header_left") {
                        VaneSectionHeader(
                            title = "出口策略",
                            subtitle = "${proxyRoutes.size} 组",
                            action = {
                                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                                    if (routes.size > 1 && snapshot.importedRouting.isEmpty()) {
                                        VaneButton(
                                            text = if (reorderMode) "完成" else "排序",
                                            icon = if (reorderMode) null else VaneIcons.Sort,
                                            variant = if (reorderMode) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                            compact = true,
                                            onClick = { reorderMode = !reorderMode },
                                        )
                                    }
                                    VaneButton(
                                        text = "全测",
                                        icon = VaneIcons.Zap,
                                        variant = VaneButtonVariant.Secondary,
                                        compact = true,
                                        enabled = state.busy == null,
                                        onClick = { onProbeSpeed(null) },
                                    )
                                }
                            },
                        )
                    }

                    item(key = "grouped_proxy_routes_left") {
                        VaneCard(Modifier.fillMaxWidth()) {
                            Column(Modifier.fillMaxWidth()) {
                                proxyRoutes.forEachIndexed { idx, route ->
                                    if (idx > 0) VaneRule()
                                    val globalIdx = routes.indexOfFirst { it.id == route.id }
                                    val selected = activeRoute?.id == route.id
                                    LandscapeRouteMasterRow(
                                        route = route,
                                        selected = selected,
                                        reorderMode = reorderMode,
                                        canMoveUp = globalIdx > 0 && route.id != "default",
                                        canMoveDown = globalIdx in 0 until routes.lastIndex && routes[globalIdx + 1].id != "default" && route.id != "default",
                                        tickFlow = tickFlow,
                                        exitProbes = state.exitProbes,
                                        onClick = {
                                            onSelectRoute(route.id)
                                            if (state.editingRouteId != null) onCloseRouteEditor()
                                        },
                                        onMoveUp = {
                                            if (globalIdx > 0) {
                                                val ids = routes.map { it.id }.toMutableList()
                                                ids.add(globalIdx - 1, ids.removeAt(globalIdx))
                                                onReorder(ids)
                                            }
                                        },
                                        onMoveDown = {
                                            if (globalIdx in 0 until routes.lastIndex) {
                                                val ids = routes.map { it.id }.toMutableList()
                                                ids.add(globalIdx + 1, ids.removeAt(globalIdx))
                                                onReorder(ids)
                                            }
                                        },
                                    )
                                }
                            }
                        }
                    }
                } else if (routes.isEmpty()) {
                    item(key = "empty_routes") {
                        VaneEmptyState(
                            icon = VaneIcons.Providers,
                            title = "尚未配置节点源",
                            subtitle = "添加订阅或导入节点文件后即可选择出口。",
                            action = {
                                VaneButton(
                                    text = "前往订阅",
                                    variant = VaneButtonVariant.Primary,
                                    onClick = { onSelectTab(VaneTab.Providers) },
                                )
                            },
                        )
                    }
                }

                if (otherRoutes.isNotEmpty()) {
                    item(key = "other_routes_header_left") {
                        VaneSectionHeader(
                            title = "直连与拦截",
                            subtitle = "${otherRoutes.size} 组",
                        )
                    }
                    item(key = "grouped_other_routes_left") {
                        VaneCard(Modifier.fillMaxWidth()) {
                            Column(Modifier.fillMaxWidth()) {
                                otherRoutes.forEachIndexed { idx, route ->
                                    if (idx > 0) VaneRule()
                                    val globalIdx = routes.indexOfFirst { it.id == route.id }
                                    val selected = activeRoute?.id == route.id
                                    LandscapeRouteMasterRow(
                                        route = route,
                                        selected = selected,
                                        reorderMode = reorderMode,
                                        canMoveUp = globalIdx > 0 && route.id != "default",
                                        canMoveDown = globalIdx in 0 until routes.lastIndex && routes[globalIdx + 1].id != "default" && route.id != "default",
                                        tickFlow = tickFlow,
                                        exitProbes = state.exitProbes,
                                        onClick = {
                                            onSelectRoute(route.id)
                                            if (state.editingRouteId != null) onCloseRouteEditor()
                                        },
                                        onMoveUp = {
                                            if (globalIdx > 0) {
                                                val ids = routes.map { it.id }.toMutableList()
                                                ids.add(globalIdx - 1, ids.removeAt(globalIdx))
                                                onReorder(ids)
                                            }
                                        },
                                        onMoveDown = {
                                            if (globalIdx in 0 until routes.lastIndex) {
                                                val ids = routes.map { it.id }.toMutableList()
                                                ids.add(globalIdx + 1, ids.removeAt(globalIdx))
                                                onReorder(ids)
                                            }
                                        },
                                    )
                                }
                            }
                        }
                    }
                }

                item(key = "landscape_telemetry_left") {
                    LandscapeTelemetryCard(
                        tickFlow = tickFlow,
                        onOpenInspect = { onSelectTab(VaneTab.Inspect) },
                    )
                }
            }

            Box(Modifier.width(1.dp).fillMaxHeight().background(colors.border))

            // Right column: inline Node Matrix | Rules & Policy editor
            Box(Modifier.weight(0.61f).fillMaxHeight().background(colors.bg)) {
                if (activeRoute == null) {
                    Box(Modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
                        VaneEmptyState(
                            icon = VaneIcons.Globe,
                            title = "选择一条用途路由",
                            subtitle = "在左侧点选路由组即可切换节点或调整分流规则。",
                        )
                    }
                } else {
                    Column(Modifier.fillMaxSize()) {
                        // Right pane clean header
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .background(colors.surface)
                                .padding(horizontal = 16.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    Text(
                                        activeRoute.name,
                                        style = VaneSubtitle.copy(fontSize = 15.sp),
                                        color = colors.text,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    if (activeRoute.isProxy) {
                                        VaneBadge(
                                            shortPolicyLabel(activeRoute.policy),
                                            colors.textMuted,
                                            colors.raised,
                                        )
                                    } else {
                                        VaneBadge(
                                            nonProxyActionLabel(activeRoute.action),
                                            if (activeRoute.action == "reject") colors.danger else colors.textMuted,
                                            if (activeRoute.action == "reject") colors.dangerSoft else colors.raised,
                                        )
                                    }
                                    if (activeRoute.locked) {
                                        Icon(VaneIcons.Lock, contentDescription = "已锁定出口", tint = colors.warn, modifier = Modifier.size(13.dp))
                                    }
                                }
                                if (activeRoute.isProxy) {
                                    InlineRouteActiveSubtitle(activeRoute, tickFlow, state.exitProbes)
                                } else {
                                    Text(
                                        "${activeRoute.ruleCount} 条规则 · ${activeRoute.outbound}",
                                        style = VaneTnumCaption,
                                        color = colors.textFaint,
                                        maxLines = 1,
                                    )
                                }
                            }
                            if (activeRoute.isProxy) {
                                VaneSegmentedControl(
                                    selected = rightPaneTab,
                                    options = listOf(0 to "节点", 1 to "规则"),
                                    onSelect = { rightPaneTab = it },
                                    modifier = Modifier.width(136.dp),
                                )
                            }
                        }
                        VaneRule()

                        if (activeRoute.isProxy && rightPaneTab == 0) {
                            RouteNodeMatrixPane(
                                route = activeRoute,
                                columns = 2,
                                state = state,
                                onSelectNode = { node -> onSelectNode(activeRoute.id, node) },
                                onInspectNode = { node -> inspected = activeRoute to node },
                                onProbeSpeed = { onProbeSpeed(activeRoute.id) },
                                onSetPolicy = { p -> onSetPolicy(activeRoute.id, p) },
                                onToggleLock = { onSetLock(activeRoute.id, !activeRoute.locked) },
                                onProbeExitBatch = { onProbeExitBatch(activeRoute.id, false) },
                                onProbeBandwidthGroup = { onProbeBandwidthGroup(activeRoute.id) },
                                onCancelBandwidthProbe = onCancelBandwidthProbe,
                                onOpenRules = { rightPaneTab = 1 },
                                onOpenProviders = { onSelectTab(VaneTab.Providers) },
                                modifier = Modifier.weight(1f),
                            )
                        } else {
                            RouteDetail(
                                route = activeRoute,
                                serviceCatalog = snapshot.serviceCatalog,
                                tickFlow = tickFlow,
                                appRules = state.settings.local.appRules.filter { it.groupId == activeRoute.id },
                                exitProbes = state.exitProbes,
                                tunnelActive = state.tunnelActive,
                                onOpenProxyGroup = { rightPaneTab = 0 },
                                onSetPolicy = onSetPolicy,
                                onSetLock = onSetLock,
                                onSetRejectDrop = onSetRejectDrop,
                                onSetServices = onSetServices,
                                onAddRule = onAddRule,
                                onSetRuleDrop = onSetRuleDrop,
                                onDeleteRule = onDeleteRule,
                                onAddRuleSet = onAddRuleSet,
                                onDeleteRuleSet = onDeleteRuleSet,
                                onRefreshRuleSet = onRefreshRuleSet,
                                onAddAppRule = onAddAppRule,
                                onDeleteAppRule = onDeleteAppRule,
                                onTestAddress = onTestAddress,
                                onPreviewFilter = onPreviewFilter,
                                onSetFilters = onSetFilters,
                                onBack = null,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }
        }
    } else {
        // CompactPortrait (~425x623) & ExpandedPortrait (~608x860): Stash/Surge calm home + Bottom Sheet picker
        val compact = layoutMode == FoldLayoutMode.CompactPortrait
        LazyColumn(
            modifier = modifier.fillMaxSize().background(colors.bg),
            contentPadding = PaddingValues(
                start = if (compact) 14.dp else 18.dp,
                end = if (compact) 14.dp else 18.dp,
                top = 14.dp,
                bottom = 18.dp + bottomInset,
            ),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            item(key = "hero_portrait") {
                if (compact) {
                    StashHeroControlCard(
                        tunnelActive = state.tunnelActive,
                        coreReady = state.coreReady,
                        coreError = state.coreError,
                        health = snapshot.health,
                        mode = snapshot.mode,
                        busy = state.busy == "切换接管",
                        onToggle = onToggleTunnel,
                        onSetMode = onSetMode,
                    )
                } else {
                    // Inner portrait: TabRail owns VPN power, TopBar owns live rate, Diagnostics owns totals.
                    InnerProxyModeCard(
                        tunnelActive = state.tunnelActive,
                        coreReady = state.coreReady,
                        coreError = state.coreError,
                        mode = snapshot.mode,
                        onSetMode = onSetMode,
                    )
                }
            }

            if (snapshot.alerts.isNotEmpty()) {
                items(snapshot.alerts, key = { "alert_${it.code}_${it.groupId}" }) { alert ->
                    CalmAlertRow(alert = alert, onAction = { onHandleAlert(alert) })
                }
            }

            if (snapshot.importedRouting.isNotEmpty()) {
                item(key = "imported_notice") {
                    ImportedRoutingNotice(snapshot.importedRouting)
                }
            }

            if (snapshot.providers.isEmpty() && proxyRoutes.all { it.nodes.isEmpty() }) {
                item(key = "empty_providers") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(
                            Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 18.dp, vertical = 22.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Icon(VaneIcons.Providers, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(26.dp))
                            Text("还没有可用的节点源", style = VaneSubtitle, color = colors.text)
                            Text(
                                "前往「订阅」粘贴订阅链接或导入本地节点文件，Vane 会自动分配各用途出口。",
                                style = VaneCaption,
                                color = colors.textMuted,
                            )
                            Spacer(Modifier.height(4.dp))
                            VaneButton(
                                text = "前往添加订阅",
                                variant = VaneButtonVariant.Primary,
                                onClick = { onSelectTab(VaneTab.Providers) },
                            )
                        }
                    }
                }
            }

            if (proxyRoutes.isNotEmpty()) {
                item(key = "proxy_routes_header") {
                    VaneSectionHeader(
                        title = "出口策略",
                        subtitle = "${proxyRoutes.size} 组",
                        action = {
                            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                                if (routes.size > 1 && snapshot.importedRouting.isEmpty()) {
                                    VaneButton(
                                        text = if (reorderMode) "完成" else "排序",
                                        icon = if (reorderMode) null else VaneIcons.Sort,
                                        variant = if (reorderMode) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                        compact = true,
                                        onClick = { reorderMode = !reorderMode },
                                    )
                                }
                                VaneButton(
                                    text = "全部测速",
                                    icon = VaneIcons.Zap,
                                    variant = VaneButtonVariant.Secondary,
                                    compact = true,
                                    enabled = state.busy == null,
                                    onClick = { onProbeSpeed(null) },
                                )
                            }
                        },
                    )
                }

                item(key = "proxy_routes_card") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.fillMaxWidth()) {
                            proxyRoutes.forEachIndexed { idx, route ->
                                if (idx > 0) VaneRule()
                                val globalIdx = routes.indexOfFirst { it.id == route.id }
                                PortraitProxyRouteRow(
                                    route = route,
                                    reorderMode = reorderMode,
                                    canMoveUp = globalIdx > 0 && route.id != "default",
                                    canMoveDown = globalIdx in 0 until routes.lastIndex && routes[globalIdx + 1].id != "default" && route.id != "default",
                                    tickFlow = tickFlow,
                                    exitProbes = state.exitProbes,
                                    onClick = { pickerRouteId = route.id },
                                    onLongClick = { onOpenRouteEditor(route.id) },
                                    onMoveUp = {
                                        if (globalIdx > 0) {
                                            val ids = routes.map { it.id }.toMutableList()
                                            ids.add(globalIdx - 1, ids.removeAt(globalIdx))
                                            onReorder(ids)
                                        }
                                    },
                                    onMoveDown = {
                                        if (globalIdx in 0 until routes.lastIndex) {
                                            val ids = routes.map { it.id }.toMutableList()
                                            ids.add(globalIdx + 1, ids.removeAt(globalIdx))
                                            onReorder(ids)
                                        }
                                    },
                                )
                            }
                        }
                    }
                }
            }

            if (otherRoutes.isNotEmpty()) {
                item(key = "other_routes_header") {
                    VaneSectionHeader(
                        title = "直连与拦截",
                        subtitle = "${otherRoutes.size} 组",
                    )
                }
                item(key = "other_routes_card") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.fillMaxWidth()) {
                            otherRoutes.forEachIndexed { idx, route ->
                                if (idx > 0) VaneRule()
                                PortraitStaticRouteRow(
                                    route = route,
                                    onClick = { onOpenRouteEditor(route.id) },
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    // FlClash + Stash in-place Bottom Sheet node picker for portrait postures
    val pickerRoute = pickerRouteId?.let { id -> proxyRoutes.firstOrNull { it.id == id } }
    if (!landscape && pickerRoute != null) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        val sheetScope = rememberCoroutineScope()
        ModalBottomSheet(
            onDismissRequest = { pickerRouteId = null },
            sheetState = sheetState,
            containerColor = colors.surface,
            contentColor = colors.text,
            dragHandle = null,
        ) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .heightIn(max = 620.dp),
            ) {
                // Sheet drag pill
                Box(
                    Modifier
                        .fillMaxWidth()
                        .padding(top = 10.dp, bottom = 4.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Box(
                        Modifier
                            .width(34.dp)
                            .height(4.dp)
                            .background(colors.borderStrong, CircleShape),
                    )
                }
                // Sheet header
                Row(
                    Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(
                                pickerRoute.name,
                                style = VaneSubtitle.copy(fontSize = 16.sp),
                                color = colors.text,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            if (pickerRoute.locked) {
                                Icon(VaneIcons.Lock, contentDescription = "已锁定出口", tint = colors.warn, modifier = Modifier.size(14.dp))
                            }
                        }
                        InlineRouteActiveSubtitle(pickerRoute, tickFlow, state.exitProbes)
                    }
                    VaneButton(
                        text = "规则",
                        icon = VaneIcons.Routes,
                        variant = VaneButtonVariant.Secondary,
                        compact = true,
                        onClick = {
                            sheetScope.launch {
                                sheetState.hide()
                                pickerRouteId = null
                                onOpenRouteEditor(pickerRoute.id)
                            }
                        },
                    )
                }
                VaneRule()

                RouteNodeMatrixPane(
                    route = pickerRoute,
                    columns = if (layoutMode == FoldLayoutMode.CompactPortrait) 1 else 2,
                    state = state,
                    onSelectNode = { node ->
                        onSelectNode(pickerRoute.id, node)
                    },
                    onInspectNode = { node -> inspected = pickerRoute to node },
                    onProbeSpeed = { onProbeSpeed(pickerRoute.id) },
                    onSetPolicy = { p -> onSetPolicy(pickerRoute.id, p) },
                    onToggleLock = { onSetLock(pickerRoute.id, !pickerRoute.locked) },
                    onProbeExitBatch = { onProbeExitBatch(pickerRoute.id, false) },
                    onProbeBandwidthGroup = { onProbeBandwidthGroup(pickerRoute.id) },
                    onCancelBandwidthProbe = onCancelBandwidthProbe,
                    onOpenRules = {
                        sheetScope.launch {
                            sheetState.hide()
                            pickerRouteId = null
                            onOpenRouteEditor(pickerRoute.id)
                        }
                    },
                    onOpenProviders = {
                        sheetScope.launch {
                            sheetState.hide()
                            pickerRouteId = null
                            onSelectTab(VaneTab.Providers)
                        }
                    },
                    modifier = Modifier.weight(1f, fill = false),
                )
            }
        }
    }

    // Long-press Node Inspector sheet
    inspected?.let { (route, node) ->
        NodeInspectorBottomSheet(
            route = route,
            node = node,
            state = state,
            onDismiss = { inspected = null },
            onSelectNode = {
                onSelectNode(route.id, node.name)
                inspected = null
            },
            onProbeExit = {
                onProbeExit(node.name)
                inspected = null
            },
            onProbeBandwidth = {
                onProbeBandwidthNode(node.name)
                inspected = null
            },
            onCopied = {
                onCopied(it)
                inspected = null
            },
        )
    }
}

@Composable
private fun StashHeroControlCard(
    tunnelActive: Boolean,
    coreReady: Boolean,
    coreError: String?,
    health: String,
    mode: String,
    busy: Boolean,
    onToggle: () -> Unit,
    onSetMode: (String) -> Unit,
) {
    val colors = LocalVaneColors.current
    val modeHint = when (mode) {
        "global" -> "全局模式 · 全部流量经代理出口"
        "direct" -> "直连模式 · 流量不经代理节点"
        else -> "规则模式 · 按用途路由自动分流"
    }
    VaneCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.surface,
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .clickable(enabled = !busy, onClick = onToggle),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                StatusDot(
                    health = if (tunnelActive) health.ifEmpty { "ok" } else "untaken",
                    size = 9.dp,
                )
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        when {
                            busy -> "正在切换状态…"
                            tunnelActive -> "VPN 已接管"
                            !coreReady -> "核心启动中"
                            else -> "VPN 未接管"
                        },
                        style = VaneSubtitle.copy(fontSize = 15.5.sp),
                        color = colors.text,
                        maxLines = 1,
                    )
                    Text(
                        when {
                            coreError != null -> coreError
                            !tunnelActive && coreReady -> "开启后按用途路由自动分流"
                            !tunnelActive -> "正在等待本地内核就绪"
                            health == "degraded" || health == "error" -> "${healthLabel(health)} · $modeHint"
                            else -> modeHint
                        },
                        style = VaneCaption,
                        color = when {
                            coreError != null || health == "error" -> colors.danger
                            health == "degraded" -> colors.warn
                            else -> colors.textMuted
                        },
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                VaneSwitch(
                    checked = tunnelActive,
                    onCheckedChange = { onToggle() },
                    enabled = !busy,
                )
            }
            ModeSegmentedBar(mode = mode, onSetMode = onSetMode)
        }
    }
}

/** Pure mode switcher card for inner Fold postures (live rate lives in TopBar, totals in Diagnostics). */
@Composable
private fun InnerProxyModeCard(
    tunnelActive: Boolean,
    coreReady: Boolean,
    coreError: String?,
    mode: String,
    onSetMode: (String) -> Unit,
) {
    val colors = LocalVaneColors.current
    if (tunnelActive && coreError == null) {
        ModeSegmentedBar(mode = mode, onSetMode = onSetMode)
        return
    }
    VaneCard(Modifier.fillMaxWidth(), containerColor = colors.surface) {
        Column(
            Modifier
                .fillMaxWidth()
                .padding(10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(
                coreError ?: if (coreReady) "点击左下角开关启动 VPN 接管" else "正在等待本地内核就绪",
                style = VaneCaption,
                color = if (coreError != null) colors.danger else colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(horizontal = 2.dp),
            )
            ModeSegmentedBar(mode = mode, onSetMode = onSetMode)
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
        selected = mode.ifEmpty { "rule" },
        options = listOf("rule" to "规则", "global" to "全局", "direct" to "直连"),
        onSelect = onSetMode,
        modifier = modifier.fillMaxWidth(),
    )
}

@Composable
private fun CalmAlertRow(alert: Alert, onAction: () -> Unit) {
    val colors = LocalVaneColors.current
    val isError = alert.severity == "error"
    val fg = if (isError) colors.danger else colors.warn
    val bg = if (isError) colors.dangerSoft else colors.warnSoft
    VaneCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = bg,
        borderColor = fg.copy(alpha = 0.28f),
    ) {
        Row(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(9.dp),
        ) {
            Icon(VaneIcons.Warning, contentDescription = null, tint = fg, modifier = Modifier.size(16.dp))
            Text(
                alert.message,
                style = VaneCaption.copy(fontSize = 12.sp),
                color = colors.text,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            val actionText = when (alert.action) {
                "open_providers" -> "查看订阅"
                "pick_node" -> "切换节点"
                "restart_engine" -> "重启内核"
                else -> if (alert.action.isNotEmpty()) "处理" else ""
            }
            if (actionText.isNotEmpty()) {
                VaneButton(
                    text = actionText,
                    variant = if (isError) VaneButtonVariant.Danger else VaneButtonVariant.Secondary,
                    compact = true,
                    onClick = onAction,
                )
            }
        }
    }
}

@Composable
private fun ImportedRoutingNotice(providerName: String) {
    val colors = LocalVaneColors.current
    VaneCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.accentSoft,
        borderColor = colors.accent.copy(alpha = 0.25f),
    ) {
        Row(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(VaneIcons.Routes, contentDescription = null, tint = colors.accent, modifier = Modifier.size(15.dp))
            Text(
                "当前使用订阅「$providerName」自带路由规则，可在订阅页切回 Vane 路由。",
                style = VaneCaption,
                color = colors.text,
                maxLines = 2,
            )
        }
    }
}

/** Strict equal-height 2-line Stash/Surge row with centered enlarged latency on the right. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun PortraitProxyRouteRow(
    route: Route,
    reorderMode: Boolean,
    canMoveUp: Boolean,
    canMoveDown: Boolean,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    onClick: () -> Unit,
    onLongClick: () -> Unit,
    onMoveUp: () -> Unit,
    onMoveDown: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val live = tick.routeNodes[route.id]
    val liveNode = live?.node?.takeIf { it.isNotEmpty() } ?: route.currentNode
    val matched = route.nodes.firstOrNull { it.name == liveNode || (liveNode.isEmpty() && it.selected) }
    val liveDelay = live?.delay?.takeIf { it > 0 }
        ?: route.currentDelay.takeIf { it > 0 }
        ?: matched?.delay?.takeIf { it > 0 }
        ?: 0
    val eff = matched?.let { effectiveExitOf(it, exitProbes) }
    val flagCode = eff?.flagCode ?: if (liveNode.isNotEmpty()) resolveCountryCode(liveNode, "") else ""
    val hasWarnDot = eff != null && ((eff.source == "probe" && eff.isCn) || eff.isSpoof)

    Row(
        Modifier
            .fillMaxWidth()
            .combinedClickable(
                enabled = !reorderMode,
                onClick = onClick,
                onLongClick = onLongClick,
            )
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(5.dp)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    route.name,
                    style = VaneBody.copy(fontSize = 14.5.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.widthIn(min = 76.dp).weight(1f, fill = false),
                )
                VaneBadge(shortPolicyLabel(route.policy), colors.textMuted, colors.raised)
                if (route.locked) {
                    Icon(VaneIcons.Lock, contentDescription = "已锁定出口", tint = colors.warn, modifier = Modifier.size(12.dp))
                }
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (flagCode.isNotEmpty()) {
                    RegionFlag(code = flagCode, width = 18.dp)
                } else {
                    Box(Modifier.width(18.dp), contentAlignment = Alignment.Center) {
                        Icon(VaneIcons.Globe, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(14.dp))
                    }
                }
                Text(
                    if (liveNode.isNotEmpty()) cleanNodeDisplayName(liveNode) else "未选节点（${route.nodes.size} 可选）",
                    style = VaneTnumCaption.copy(fontSize = 12.5.sp),
                    color = if (liveNode.isNotEmpty()) colors.textMuted else colors.textFaint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (hasWarnDot) {
                    Box(
                        Modifier
                            .size(6.dp)
                            .background(if (eff?.isCn == true) colors.danger else colors.warn, CircleShape),
                    )
                }
            }
        }

        if (reorderMode) {
            Row(horizontalArrangement = Arrangement.spacedBy(2.dp), verticalAlignment = Alignment.CenterVertically) {
                if (canMoveUp) {
                    VaneIconTouchButton(
                        icon = VaneIcons.ArrowUp,
                        contentDescription = "上移",
                        tint = colors.textMuted,
                        onClick = onMoveUp,
                    )
                }
                if (canMoveDown) {
                    VaneIconTouchButton(
                        icon = VaneIcons.ArrowDown,
                        contentDescription = "下移",
                        tint = colors.textMuted,
                        onClick = onMoveDown,
                    )
                }
            }
        } else {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                DelayBadge(
                    delay = liveDelay,
                    failed = matched?.failed == true && liveDelay <= 0,
                    refused = matched?.refused == true,
                    httpStatus = matched?.httpStatus ?: 0,
                    large = true,
                )
                Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(15.dp))
            }
        }
    }
}

@Composable
private fun PortraitStaticRouteRow(
    route: Route,
    onClick: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val isReject = route.action == "reject"
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(Modifier.width(20.dp), contentAlignment = Alignment.Center) {
            Icon(
                if (isReject) VaneIcons.Ban else VaneIcons.ArrowUpRightCircle,
                contentDescription = null,
                tint = if (isReject) colors.danger else colors.ok,
                modifier = Modifier.size(17.dp),
            )
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                route.name,
                style = VaneBody.copy(fontSize = 14.sp, fontWeight = FontWeight.SemiBold),
                color = colors.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Text(
                "${route.ruleCount} 条规则 · ${route.services.size} 项内置服务",
                style = VaneTnumCaption,
                color = colors.textFaint,
                maxLines = 1,
            )
        }
        VaneBadge(
            nonProxyActionLabel(route.action),
            if (isReject) colors.danger else colors.ok,
            if (isReject) colors.dangerSoft else colors.okSoft,
        )
        Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(15.dp))
    }
}

@Composable
private fun LandscapeRouteMasterRow(
    route: Route,
    selected: Boolean,
    reorderMode: Boolean,
    canMoveUp: Boolean,
    canMoveDown: Boolean,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    onClick: () -> Unit,
    onMoveUp: () -> Unit,
    onMoveDown: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val live = tick.routeNodes[route.id]
    val liveNode = live?.node?.takeIf { it.isNotEmpty() } ?: route.currentNode
    val matched = route.nodes.firstOrNull { it.name == liveNode || (liveNode.isEmpty() && it.selected) }
    val liveDelay = live?.delay?.takeIf { it > 0 }
        ?: route.currentDelay.takeIf { it > 0 }
        ?: matched?.delay?.takeIf { it > 0 }
        ?: 0
    val eff = matched?.let { effectiveExitOf(it, exitProbes) }
    val flagCode = eff?.flagCode ?: if (liveNode.isNotEmpty()) resolveCountryCode(liveNode, "") else ""

    Row(
        Modifier
            .fillMaxWidth()
            .background(if (selected) colors.accentSoft else Color.Transparent)
            .clickable(enabled = !reorderMode, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            Modifier
                .width(3.dp)
                .height(26.dp)
                .clip(CircleShape)
                .background(if (selected) colors.accent else Color.Transparent),
        )
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    route.name,
                    style = VaneLabel.copy(fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold),
                    color = if (selected) colors.accent else colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (route.locked) {
                    Icon(VaneIcons.Lock, contentDescription = null, tint = colors.warn, modifier = Modifier.size(11.dp))
                }
            }
            if (route.isProxy) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp),
                ) {
                    if (flagCode.isNotEmpty()) {
                        RegionFlag(code = flagCode, width = 15.dp)
                    }
                    Text(
                        if (liveNode.isNotEmpty()) cleanNodeDisplayName(liveNode) else "${route.nodes.size} 个节点",
                        style = VaneTnumCaption,
                        color = colors.textMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                }
            } else {
                Text(
                    "${route.ruleCount} 条规则 · ${route.services.size} 项内置服务",
                    style = VaneTnumCaption,
                    color = colors.textFaint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (reorderMode) {
            if (canMoveUp) {
                VaneIconTouchButton(VaneIcons.ArrowUp, "上移", colors.textMuted, onMoveUp, iconSize = 14.dp)
            }
            if (canMoveDown) {
                VaneIconTouchButton(VaneIcons.ArrowDown, "下移", colors.textMuted, onMoveDown, iconSize = 14.dp)
            }
        } else if (route.isProxy) {
            DelayBadge(
                delay = liveDelay,
                failed = matched?.failed == true && liveDelay <= 0,
                refused = matched?.refused == true,
                httpStatus = matched?.httpStatus ?: 0,
            )
        } else {
            val isReject = route.action == "reject"
            VaneBadge(
                nonProxyActionLabel(route.action),
                if (isReject) colors.danger else colors.ok,
                if (isReject) colors.dangerSoft else colors.okSoft,
            )
        }
    }
}

@Composable
private fun InlineRouteActiveSubtitle(
    route: Route,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val live = tick.routeNodes[route.id]
    val liveNode = live?.node?.takeIf { it.isNotEmpty() } ?: route.currentNode
    val matched = route.nodes.firstOrNull { it.name == liveNode || (liveNode.isEmpty() && it.selected) }
    val liveDelay = live?.delay?.takeIf { it > 0 }
        ?: route.currentDelay.takeIf { it > 0 }
        ?: matched?.delay?.takeIf { it > 0 }
        ?: 0
    val eff = matched?.let { effectiveExitOf(it, exitProbes) }
    val flagCode = eff?.flagCode ?: if (liveNode.isNotEmpty()) resolveCountryCode(liveNode, "") else ""

    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        if (flagCode.isNotEmpty()) {
            RegionFlag(code = flagCode, width = 15.dp)
        }
        Text(
            if (liveNode.isNotEmpty()) cleanNodeDisplayName(liveNode) else "尚未选择出口节点",
            style = VaneTnumCaption,
            color = colors.textMuted,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f, fill = false),
        )
        if (liveNode.isNotEmpty() && (liveDelay > 0 || matched?.failed == true || matched?.refused == true)) {
            DelayBadge(
                delay = liveDelay,
                failed = matched?.failed == true && liveDelay <= 0,
                refused = matched?.refused == true,
                httpStatus = matched?.httpStatus ?: 0,
            )
        }
    }
}

/** Shared node picker workspace used inside both Portrait BottomSheet and Landscape Right Pane. */
@Composable
private fun RouteNodeMatrixPane(
    route: Route,
    columns: Int,
    state: VaneUiState,
    onSelectNode: (String) -> Unit,
    onInspectNode: (Node) -> Unit,
    onProbeSpeed: () -> Unit,
    onSetPolicy: (String) -> Unit,
    onToggleLock: () -> Unit,
    onProbeExitBatch: () -> Unit,
    onProbeBandwidthGroup: () -> Unit,
    onCancelBandwidthProbe: () -> Unit,
    onOpenRules: () -> Unit,
    onOpenProviders: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    var query by remember(route.id) { mutableStateOf("") }
    var region by remember(route.id) { mutableStateOf("all") }
    var sortByDelay by remember { mutableStateOf(false) }
    var hideFailed by remember { mutableStateOf(false) }
    var onlyNonCn by remember { mutableStateOf(false) }
    var menuOpen by remember { mutableStateOf(false) }

    val bwStatus = state.snapshot.bandwidthProbe
    val regionChips = remember(route.nodes, state.exitProbes) {
        val counts = LinkedHashMap<String, Int>()
        route.nodes.forEach { node ->
            val code = effectiveExitOf(node, state.exitProbes).flagCode.ifEmpty { "OTHER" }
            counts[code] = (counts[code] ?: 0) + 1
        }
        counts.entries.sortedByDescending { it.value }.map { it.key to it.value }
    }
    val effectiveRegion = if (region != "all" && regionChips.none { it.first == region }) "all" else region
    val filtered = remember(route.nodes, query, effectiveRegion, sortByDelay, hideFailed, onlyNonCn, state.exitProbes) {
        filterNodesForRoute(route, query, effectiveRegion, sortByDelay, hideFailed, onlyNonCn, state.exitProbes)
    }

    Column(modifier.fillMaxWidth()) {
        // Policy + search + speed test bar
        Column(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            VaneSegmentedControl(
                selected = route.policy.ifEmpty { "auto" },
                options = listOf("auto" to "自动优选", "fallback" to "故障转移", "fixed" to "固定节点"),
                onSelect = onSetPolicy,
                modifier = Modifier.fillMaxWidth(),
            )
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaneSearchBar(
                    value = query,
                    onValueChange = { query = it },
                    placeholder = "搜索节点、地区或订阅",
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = "测速",
                    icon = VaneIcons.Zap,
                    variant = VaneButtonVariant.Primary,
                    enabled = state.busy == null,
                    onClick = onProbeSpeed,
                )
                Box {
                    Box(
                        Modifier
                            .size(38.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .background(colors.raised, RoundedCornerShape(8.dp))
                            .border(1.dp, colors.borderStrong, RoundedCornerShape(8.dp))
                            .clickable { menuOpen = true },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(VaneIcons.MoreHorizontal, contentDescription = "更多操作", tint = colors.textMuted, modifier = Modifier.size(16.dp))
                    }
                    DropdownMenu(
                        expanded = menuOpen,
                        onDismissRequest = { menuOpen = false },
                        containerColor = colors.surface,
                    ) {
                        DropdownMenuItem(
                            text = { Text(if (route.locked) "解除出口锁定" else "锁定出口（断网保护）", style = VaneLabel, color = colors.text) },
                            onClick = {
                                menuOpen = false
                                onToggleLock()
                            },
                        )
                        DropdownMenuItem(
                            text = { Text("批量实测落地出口", style = VaneLabel, color = colors.text) },
                            enabled = !state.batchProbing,
                            onClick = {
                                menuOpen = false
                                onProbeExitBatch()
                            },
                        )
                        DropdownMenuItem(
                            text = {
                                Text(
                                    if (bwStatus.running) "取消带宽测速" else "测本组下行带宽",
                                    style = VaneLabel,
                                    color = if (bwStatus.running) colors.danger else colors.text,
                                )
                            },
                            onClick = {
                                menuOpen = false
                                if (bwStatus.running) onCancelBandwidthProbe() else onProbeBandwidthGroup()
                            },
                        )
                        DropdownMenuItem(
                            text = { Text("编辑路由规则与节点池", style = VaneLabel, color = colors.accent) },
                            onClick = {
                                menuOpen = false
                                onOpenRules()
                            },
                        )
                    }
                }
            }

            // Compact 30dp filter chips row
            LazyRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                item {
                    FilterChipPill("按延迟", sortByDelay) { sortByDelay = !sortByDelay }
                }
                item {
                    FilterChipPill("隐藏超时", hideFailed) { hideFailed = !hideFailed }
                }
                item {
                    FilterChipPill("排除回国", onlyNonCn) { onlyNonCn = !onlyNonCn }
                }
                if (regionChips.size > 1) {
                    item {
                        FilterChipPill("全部地区", effectiveRegion == "all") { region = "all" }
                    }
                    items(regionChips, key = { it.first }) { (code, count) ->
                        val label = if (code == "OTHER") "其他 $count" else "${countryName(code)} $count"
                        FilterChipPill(
                            label = label,
                            active = effectiveRegion == code,
                            flagCode = if (code == "OTHER") null else code,
                            onClick = { region = if (effectiveRegion == code) "all" else code },
                        )
                    }
                }
            }

            if (route.lockWarning.isNotEmpty()) {
                Text(
                    route.lockWarning,
                    style = VaneCaption,
                    color = colors.warn,
                )
            }
        }

        VaneRule()

        if (filtered.isEmpty()) {
            Box(
                Modifier
                    .fillMaxWidth()
                    .padding(24.dp),
                contentAlignment = Alignment.Center,
            ) {
                VaneEmptyState(
                    icon = VaneIcons.Globe,
                    title = if (route.nodes.isEmpty()) "该路由暂无可用节点" else "没有符合筛选条件的节点",
                    subtitle = if (route.nodes.isEmpty()) "请检查订阅是否启用，或在规则页调整节点池范围。" else "尝试清空搜索词或放宽筛选条件。",
                    action = if (route.nodes.isEmpty()) {
                        {
                            VaneButton(
                                text = "前往订阅",
                                variant = VaneButtonVariant.Primary,
                                onClick = onOpenProviders,
                            )
                        }
                    } else null,
                )
            }
        } else {
            val rows = remember(filtered, columns) { filtered.chunked(columns) }
            LazyColumn(
                modifier = Modifier.fillMaxWidth().weight(1f, fill = false),
                contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 14.dp, bottom = 16.dp + LocalBottomInset.current),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(rows, key = { row -> row.joinToString("|") { it.name } }) { rowNodes ->
                    Row(
                        Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        rowNodes.forEach { node ->
                            val eff = effectiveExitOf(node, state.exitProbes)
                            val probing = node.exitProbing || node.bandwidthProbing || node.name in state.probingNodes
                            val selected = node.selected || (route.currentNode.isNotEmpty() && route.currentNode == node.name)
                            ProxyNodeCard(
                                node = node,
                                eff = eff,
                                selected = selected,
                                probing = probing,
                                onClick = { onSelectNode(node.name) },
                                onLongClick = { onInspectNode(node) },
                                modifier = Modifier.weight(1f),
                            )
                        }
                        repeat(columns - rowNodes.size) {
                            Spacer(Modifier.weight(1f))
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun FilterChipPill(
    label: String,
    active: Boolean,
    flagCode: String? = null,
    onClick: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val shape = RoundedCornerShape(8.dp)
    Row(
        Modifier
            .height(30.dp)
            .clip(shape)
            .background(if (active) colors.accentSoft else colors.raised, shape)
            .border(1.dp, if (active) colors.accent.copy(alpha = 0.42f) else colors.borderStrong, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        if (flagCode != null) {
            RegionFlag(code = flagCode, width = 14.dp)
        }
        Text(
            label,
            style = VaneTnumCaption.copy(
                fontSize = 11.5.sp,
                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
            ),
            color = if (active) colors.accent else colors.textMuted,
            maxLines = 1,
        )
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ProxyNodeCard(
    node: Node,
    eff: EffectiveExitInfo,
    selected: Boolean,
    probing: Boolean,
    onClick: () -> Unit,
    onLongClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val shape = RoundedCornerShape(9.dp)
    val hasWarningDot = !probing && ((eff.source == "probe" && eff.isCn) || eff.isSpoof)
    val bg = if (selected) colors.nodeActiveBg else colors.surface
    val border = if (selected) colors.nodeActiveBorder else colors.border
    val bwText = formatBandwidthText(node.bandwidthBps)

    Row(
        modifier = modifier
            .height(46.dp)
            .alpha(if (node.failed && !selected) 0.55f else 1f)
            .clip(shape)
            .background(bg, shape)
            .border(if (selected) 1.5.dp else 1.dp, border, shape)
            .combinedClickable(onClick = onClick, onLongClick = onLongClick)
            .padding(horizontal = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(7.dp),
    ) {
        RegionFlag(code = eff.flagCode, width = 17.dp)
        Text(
            cleanNodeDisplayName(node.name),
            style = VaneBody.copy(
                fontSize = 13.sp,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            ),
            color = colors.text,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        if (selected) {
            Icon(
                VaneIcons.Check,
                contentDescription = "已选中",
                tint = colors.ok,
                modifier = Modifier.size(13.dp),
            )
        }
        if (bwText.isNotEmpty()) {
            Text(
                bwText,
                style = VaneTnumCaption.copy(fontSize = 10.5.sp),
                color = colors.textFaint,
                maxLines = 1,
            )
        }
        if (probing) {
            Box(Modifier.size(6.dp).background(colors.accent, CircleShape))
        } else if (hasWarningDot) {
            Box(Modifier.size(6.dp).background(if (eff.isCn) colors.danger else colors.warn, CircleShape))
        }
        DelayBadge(node.delay, node.failed, node.refused, node.httpStatus)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun NodeInspectorBottomSheet(
    route: Route,
    node: Node,
    state: VaneUiState,
    onDismiss: () -> Unit,
    onSelectNode: () -> Unit,
    onProbeExit: () -> Unit,
    onProbeBandwidth: () -> Unit,
    onCopied: (String) -> Unit,
) {
    val colors = LocalVaneColors.current
    val clipboard = LocalClipboardManager.current
    val eff = effectiveExitOf(node, state.exitProbes)
    val probingExit = node.exitProbing || node.name in state.probingNodes
    val bwStatus = state.snapshot.bandwidthProbe
    val bwText = formatBandwidthText(node.bandwidthBps)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
        contentColor = colors.text,
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 18.dp)
                .padding(bottom = 26.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                RegionFlag(code = eff.flagCode, width = 22.dp)
                Column(Modifier.weight(1f)) {
                    Text(node.name, style = VaneSubtitle, color = colors.text, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Text(
                        listOfNotNull(
                            node.provider.takeIf { it.isNotEmpty() },
                            fullPolicyLabel(route.policy),
                        ).joinToString(" · "),
                        style = VaneCaption,
                        color = colors.textMuted,
                    )
                }
                DelayBadge(node.delay, node.failed, node.refused, node.httpStatus, large = true)
            }

            VaneCard(Modifier.fillMaxWidth(), containerColor = colors.bg) {
                Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp)) {
                    VaneKeyValue(
                        label = "落地地区",
                        value = listOfNotNull(
                            eff.country.takeIf { it.isNotEmpty() }?.let { "${countryName(it)} ($it)" },
                            eff.colo.takeIf { it.isNotEmpty() },
                        ).joinToString(" · ").ifEmpty { "尚未探测" },
                    )
                    if (eff.ip.isNotEmpty()) {
                        VaneRule()
                        VaneKeyValue(label = "出口 IP", value = eff.ip, monoValue = true)
                    }
                    if (bwText.isNotEmpty()) {
                        VaneRule()
                        VaneKeyValue(label = "实测下行带宽", value = bwText)
                    }
                }
            }

            VaneButton(
                text = "切换到此节点",
                variant = VaneButtonVariant.Primary,
                onClick = onSelectNode,
                modifier = Modifier.fillMaxWidth(),
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                VaneButton(
                    text = if (probingExit) "探测中…" else "实测落地出口",
                    icon = VaneIcons.Globe,
                    variant = VaneButtonVariant.Secondary,
                    enabled = !probingExit,
                    onClick = onProbeExit,
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = if (node.bandwidthProbing) "测速中…" else "测下行带宽",
                    icon = VaneIcons.Gauge,
                    variant = VaneButtonVariant.Secondary,
                    enabled = !bwStatus.running && !node.bandwidthProbing,
                    onClick = onProbeBandwidth,
                    modifier = Modifier.weight(1f),
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (eff.ip.isNotEmpty()) {
                    VaneButton(
                        text = "复制出口 IP",
                        icon = VaneIcons.Copy,
                        variant = VaneButtonVariant.Ghost,
                        onClick = {
                            clipboard.setText(AnnotatedString(eff.ip))
                            onCopied(eff.ip)
                        },
                        modifier = Modifier.weight(1f),
                    )
                }
                VaneButton(
                    text = "复制节点名",
                    icon = VaneIcons.Copy,
                    variant = VaneButtonVariant.Ghost,
                    onClick = {
                        clipboard.setText(AnnotatedString(node.name))
                        onCopied(node.name)
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

/** Isolated 1Hz telemetry card for Fold ExpandedLandscape left pane, matching Desktop v0.6.0. */
@Composable
private fun LandscapeTelemetryCard(
    tickFlow: StateFlow<VaneTickState>,
    onOpenInspect: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val last = tick.speed.lastOrNull()
    val downBps = last?.downBps ?: 0L
    val upBps = last?.upBps ?: 0L
    val c = tick.counters

    VaneCard(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onOpenInspect),
        containerColor = colors.surface,
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    "实时流量",
                    style = VaneLabel.copy(fontSize = 11.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.textFaint,
                )
                Text(
                    "${c.activeConns} 连接 ↗",
                    style = VaneTnumCaption.copy(fontSize = 11.sp),
                    color = colors.textMuted,
                )
            }

            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Column(
                    Modifier
                        .weight(1f)
                        .background(colors.raised, RoundedCornerShape(7.dp))
                        .border(1.dp, colors.border, RoundedCornerShape(7.dp))
                        .padding(horizontal = 9.dp, vertical = 7.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text("↓ 实时下行", style = VaneCaption.copy(fontSize = 10.sp), color = colors.textFaint)
                    Text(
                        formatRate(downBps),
                        style = VaneMono.copy(fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold),
                        color = colors.text,
                        maxLines = 1,
                    )
                }
                Column(
                    Modifier
                        .weight(1f)
                        .background(colors.raised, RoundedCornerShape(7.dp))
                        .border(1.dp, colors.border, RoundedCornerShape(7.dp))
                        .padding(horizontal = 9.dp, vertical = 7.dp),
                    verticalArrangement = Arrangement.spacedBy(2.dp),
                ) {
                    Text("↑ 实时上行", style = VaneCaption.copy(fontSize = 10.sp), color = colors.textFaint)
                    Text(
                        formatRate(upBps),
                        style = VaneMono.copy(fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold),
                        color = colors.text,
                        maxLines = 1,
                    )
                }
            }

            dev.vane.ui.theme.Sparkline(
                samples = tick.speed,
                height = 38.dp,
                showPeak = true,
            )

            Row(
                Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("今日统计", style = VaneCaption.copy(fontSize = 11.sp), color = colors.textFaint)
                Text(
                    "↓ ${formatBytes(c.downToday)}  ↑ ${formatBytes(c.upToday)}",
                    style = VaneMono.copy(fontSize = 11.sp),
                    color = colors.textMuted,
                    maxLines = 1,
                )
            }
        }
    }
}
