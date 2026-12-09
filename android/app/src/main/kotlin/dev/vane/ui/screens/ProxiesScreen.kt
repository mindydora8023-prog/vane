package dev.vane.ui.screens

// Proxies: Layout B (vertically stacked collapsible route group accordions) +
// Option C (ultra-minimal single-line node cards with warning dots + long-press Inspector sheet).
//
// Adaptive columns for Xiaomi 18 Fold:
//   - CompactPortrait (~425dp): 1 column
//   - ExpandedPortrait (~608dp): 2 columns (~238dp/card)
//   - ExpandedLandscape (~860dp): 3 columns (~239dp/card)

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
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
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
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.ExitProbeResult
import dev.vane.data.Node
import dev.vane.data.Route
import dev.vane.data.VaneTickState
import dev.vane.state.VaneTab
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.DelayBadge
import dev.vane.ui.theme.FoldLayoutMode
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.RegionFlag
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
import dev.vane.ui.theme.VaneSearchBar
import dev.vane.ui.theme.VaneSubtitle
import dev.vane.ui.theme.VaneTnumCaption
import dev.vane.ui.theme.cleanNodeDisplayName
import dev.vane.ui.theme.countryName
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

private fun proxyPolicyLabel(policy: String): String = when (policy) {
    "auto" -> "自动优选"
    "fallback" -> "故障转移"
    "fixed" -> "固定节点"
    else -> policy.ifEmpty { "代理" }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class, ExperimentalFoundationApi::class)
@Composable
fun ProxiesScreen(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    layoutMode: FoldLayoutMode,
    onSelectNode: (String, String) -> Unit,
    onSetPolicy: (String, String) -> Unit,
    onSetLock: (String, Boolean) -> Unit,
    onProbeSpeed: (String?) -> Unit,
    onProbeExit: (String) -> Unit,
    onProbeExitBatch: (String?, Boolean) -> Unit,
    onProbeBandwidthNode: (String) -> Unit,
    onProbeBandwidthGroup: (String) -> Unit,
    onCancelBandwidthProbe: () -> Unit,
    onSetGroupExpanded: (String, Boolean) -> Unit,
    onSetAllGroupsExpanded: (List<String>, Boolean) -> Unit,
    onConsumeFocus: () -> Unit,
    onOpenRoute: (String) -> Unit,
    onSelectTab: (VaneTab) -> Unit,
    onCopied: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val clipboard = LocalClipboardManager.current
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()

    var query by remember { mutableStateOf("") }
    var regionFilter by remember { mutableStateOf("all") }
    var sortByDelay by remember { mutableStateOf(false) }
    var hideFailed by remember { mutableStateOf(false) }
    var onlyNonCn by remember { mutableStateOf(false) }
    var filterSheetOpen by remember { mutableStateOf(false) }
    var inspected by remember { mutableStateOf<Pair<Route, Node>?>(null) }

    val proxyRoutes = remember(state.snapshot.routes) {
        state.snapshot.routes.filter { it.isProxy }
    }
    val defaultOpenId = remember(proxyRoutes) {
        proxyRoutes.firstOrNull { it.id == "default" }?.id ?: proxyRoutes.firstOrNull()?.id
    }
    fun isExpanded(id: String): Boolean =
        state.expandedProxyGroups[id] ?: (id == defaultOpenId)

    val regionChips = remember(proxyRoutes, state.exitProbes) {
        val counts = LinkedHashMap<String, Int>()
        val seen = HashSet<String>()
        proxyRoutes.forEach { route ->
            route.nodes.forEach { node ->
                if (seen.add(node.name)) {
                    val code = effectiveExitOf(node, state.exitProbes).flagCode.ifEmpty { "OTHER" }
                    counts[code] = (counts[code] ?: 0) + 1
                }
            }
        }
        counts.entries.sortedByDescending { it.value }.map { it.key to it.value }
    }
    val effectiveRegion = if (regionFilter != "all" && regionChips.none { it.first == regionFilter }) "all" else regionFilter
    val hasActiveFilters = sortByDelay || hideFailed || onlyNonCn || effectiveRegion != "all"

    val columns = when (layoutMode) {
        FoldLayoutMode.CompactPortrait -> 1
        FoldLayoutMode.ExpandedPortrait -> 2
        FoldLayoutMode.ExpandedLandscape -> 3
    }
    val compact = layoutMode == FoldLayoutMode.CompactPortrait
    val bwStatus = state.snapshot.bandwidthProbe

    // Scroll to focused group when navigated from Dashboard or Alert.
    LaunchedEffect(state.focusProxyGroupId, proxyRoutes) {
        val targetId = state.focusProxyGroupId ?: return@LaunchedEffect
        val idx = proxyRoutes.indexOfFirst { it.id == targetId }
        if (idx >= 0) {
            listState.animateScrollToItem(idx)
        }
        onConsumeFocus()
    }

    fun filterNodes(route: Route): List<Node> {
        val needle = query.trim()
        val groupHit = needle.isNotEmpty() && route.name.contains(needle, ignoreCase = true)
        var list = route.nodes
        if (effectiveRegion != "all") {
            list = list.filter { node ->
                val code = effectiveExitOf(node, state.exitProbes).flagCode.ifEmpty { "OTHER" }
                code == effectiveRegion
            }
        }
        if (hideFailed) list = list.filter { !it.failed }
        if (onlyNonCn) {
            list = list.filter { node ->
                val eff = effectiveExitOf(node, state.exitProbes)
                !eff.isCn && !eff.isSpoof
            }
        }
        if (needle.isNotEmpty() && !groupHit) {
            list = list.filter { node ->
                val eff = effectiveExitOf(node, state.exitProbes)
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

    Column(modifier.fillMaxSize()) {
        // Sticky Scheme A toolbar
        Column(
            Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (compact) {
                VaneSearchBar(
                    value = query,
                    onValueChange = { query = it },
                    placeholder = "搜索节点或策略组…",
                )
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    VaneButton(
                        text = "定位",
                        icon = VaneIcons.Crosshair,
                        variant = VaneButtonVariant.Secondary,
                        enabled = proxyRoutes.isNotEmpty(),
                        onClick = {
                            val target = proxyRoutes.firstOrNull { isExpanded(it.id) } ?: proxyRoutes.firstOrNull()
                            if (target != null) {
                                onSetGroupExpanded(target.id, true)
                                val idx = proxyRoutes.indexOfFirst { it.id == target.id }
                                if (idx >= 0) scope.launch { listState.animateScrollToItem(idx) }
                            }
                        },
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = if (state.busy == "测速") "测速中…" else "测速",
                        icon = VaneIcons.Zap,
                        variant = VaneButtonVariant.Secondary,
                        enabled = proxyRoutes.isNotEmpty() && state.busy != "测速",
                        onClick = { onProbeSpeed(null) },
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = if (hasActiveFilters) "更多 ·" else "更多",
                        icon = VaneIcons.MoreHorizontal,
                        variant = if (hasActiveFilters) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                        onClick = { filterSheetOpen = true },
                        modifier = Modifier.weight(1f),
                    )
                }
            } else {
                Row(
                    Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    VaneSearchBar(
                        value = query,
                        onValueChange = { query = it },
                        placeholder = "搜索节点或策略组…",
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = "定位",
                        icon = VaneIcons.Crosshair,
                        variant = VaneButtonVariant.Secondary,
                        enabled = proxyRoutes.isNotEmpty(),
                        onClick = {
                            val target = proxyRoutes.firstOrNull { isExpanded(it.id) } ?: proxyRoutes.firstOrNull()
                            if (target != null) {
                                onSetGroupExpanded(target.id, true)
                                val idx = proxyRoutes.indexOfFirst { it.id == target.id }
                                if (idx >= 0) scope.launch { listState.animateScrollToItem(idx) }
                            }
                        },
                    )
                    VaneButton(
                        text = if (state.busy == "测速") "测速中…" else "测速",
                        icon = VaneIcons.Zap,
                        variant = VaneButtonVariant.Secondary,
                        enabled = proxyRoutes.isNotEmpty() && state.busy != "测速",
                        onClick = { onProbeSpeed(null) },
                    )
                    VaneButton(
                        text = if (hasActiveFilters) "更多 ·" else "更多",
                        icon = VaneIcons.MoreHorizontal,
                        variant = if (hasActiveFilters) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                        onClick = { filterSheetOpen = true },
                    )
                }
            }

            if (bwStatus.running) {
                Row(
                    Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(8.dp))
                        .background(colors.accentSoft)
                        .border(1.dp, colors.accent.copy(alpha = 0.35f), RoundedCornerShape(8.dp))
                        .padding(horizontal = 10.dp, vertical = 7.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(VaneIcons.Gauge, contentDescription = null, tint = colors.accent, modifier = Modifier.size(14.dp))
                    Text(
                        "测带宽 ${bwStatus.completed}/${bwStatus.total}" +
                            if (bwStatus.current.isNotEmpty()) " · ${cleanNodeDisplayName(bwStatus.current)}" else "",
                        style = VaneTnumCaption.copy(fontSize = 11.sp),
                        color = colors.text,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = "停止",
                        variant = VaneButtonVariant.Danger,
                        compact = true,
                        onClick = onCancelBandwidthProbe,
                    )
                }
            }
        }
        VaneRule()

        if (proxyRoutes.isEmpty()) {
            VaneEmptyState(
                icon = VaneIcons.Globe,
                title = "还没有代理路由组",
                subtitle = "请先前往「订阅」添加订阅或导入本地节点文件",
                modifier = Modifier.fillMaxSize(),
            ) {
                VaneButton(
                    text = "前往订阅源",
                    variant = VaneButtonVariant.Primary,
                    onClick = { onSelectTab(VaneTab.Providers) },
                )
            }
        } else {
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(14.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                items(proxyRoutes, key = { it.id }) { route ->
                    val expanded = isExpanded(route.id)
                    val filtered = filterNodes(route)
                    val isSearching = query.isNotBlank() || hasActiveFilters

                    ProxyGroupAccordion(
                        route = route,
                        expanded = expanded,
                        isSearching = isSearching,
                        filteredNodes = filtered,
                        columns = columns,
                        compact = compact,
                        tickFlow = tickFlow,
                        exitProbes = state.exitProbes,
                        probingNodes = state.probingNodes,
                        speedBusy = state.busy == "测速",
                        batchBusy = state.batchProbing,
                        bwRunning = bwStatus.running,
                        onToggleExpand = { onSetGroupExpanded(route.id, !expanded) },
                        onSelectNode = { nodeName -> onSelectNode(route.id, nodeName) },
                        onInspectNode = { node -> inspected = route to node },
                        onProbeGroupSpeed = { onProbeSpeed(route.id) },
                        onSetPolicy = { policy -> onSetPolicy(route.id, policy) },
                        onToggleLock = { onSetLock(route.id, !route.locked) },
                        onProbeGroupExitBatch = { onProbeExitBatch(route.id, true) },
                        onProbeGroupBandwidth = { onProbeBandwidthGroup(route.id) },
                        onOpenRouteRules = { onOpenRoute(route.id) },
                    )
                }
            }
        }
    }

    if (filterSheetOpen) {
        ModalBottomSheet(
            onDismissRequest = { filterSheetOpen = false },
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
            containerColor = colors.surface,
        ) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp)
                    .padding(bottom = 26.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text("筛选、排序与批量操作", style = VaneSubtitle, color = colors.text)

                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text("排序与过滤", style = VaneCaption, color = colors.textFaint)
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        VaneButton(
                            text = if (sortByDelay) "按延迟 ↑ ✓" else "按延迟从低到高",
                            icon = VaneIcons.Sort,
                            variant = if (sortByDelay) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                            onClick = { sortByDelay = !sortByDelay },
                        )
                        VaneButton(
                            text = if (hideFailed) "隐藏超时 ✓" else "隐藏超时节点",
                            icon = VaneIcons.EyeOff,
                            variant = if (hideFailed) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                            onClick = { hideFailed = !hideFailed },
                        )
                        VaneButton(
                            text = if (onlyNonCn) "仅非送中 ✓" else "仅看非送中 (CN)",
                            icon = VaneIcons.Filter,
                            variant = if (onlyNonCn) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                            onClick = { onlyNonCn = !onlyNonCn },
                        )
                    }
                }

                if (regionChips.size >= 2) {
                    VaneRule()
                    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text("按地区筛选", style = VaneCaption, color = colors.textFaint)
                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            RegionFilterChip(
                                label = "全部",
                                flagCode = null,
                                active = effectiveRegion == "all",
                                onClick = { regionFilter = "all" },
                            )
                            regionChips.take(12).forEach { (code, _) ->
                                val active = effectiveRegion == code
                                RegionFilterChip(
                                    label = if (code == "OTHER") "其他" else countryName(code),
                                    flagCode = if (code == "OTHER") "" else code,
                                    active = active,
                                    onClick = { regionFilter = if (active) "all" else code },
                                )
                            }
                        }
                    }
                }

                VaneRule()
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("批量操作", style = VaneCaption, color = colors.textFaint)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        VaneButton(
                            text = if (state.batchProbing) "验真中…" else "批量出口验真",
                            icon = VaneIcons.Globe,
                            variant = VaneButtonVariant.Secondary,
                            enabled = !state.batchProbing && proxyRoutes.isNotEmpty(),
                            onClick = {
                                filterSheetOpen = false
                                onProbeExitBatch(null, false)
                            },
                            modifier = Modifier.weight(1f),
                        )
                    }
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        VaneButton(
                            text = "展开全部组",
                            variant = VaneButtonVariant.Secondary,
                            onClick = {
                                onSetAllGroupsExpanded(proxyRoutes.map { it.id }, true)
                                filterSheetOpen = false
                            },
                            modifier = Modifier.weight(1f),
                        )
                        VaneButton(
                            text = "折叠全部组",
                            variant = VaneButtonVariant.Secondary,
                            onClick = {
                                onSetAllGroupsExpanded(proxyRoutes.map { it.id }, false)
                                filterSheetOpen = false
                            },
                            modifier = Modifier.weight(1f),
                        )
                    }
                }
            }
        }
    }

    inspected?.let { (route, node) ->
        val eff = effectiveExitOf(node, state.exitProbes)
        val probingExit = node.exitProbing || node.name in state.probingNodes
        ModalBottomSheet(
            onDismissRequest = { inspected = null },
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
            containerColor = colors.surface,
        ) {
            Column(
                Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp)
                    .padding(bottom = 26.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(9.dp)) {
                    RegionFlag(code = eff.flagCode, width = 20.dp)
                    Text(
                        node.name,
                        style = VaneSubtitle,
                        color = colors.text,
                        modifier = Modifier.weight(1f),
                    )
                    DelayBadge(node.delay, node.failed, node.refused, node.httpStatus)
                }

                VaneCard(Modifier.fillMaxWidth(), containerColor = colors.raised) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                        when {
                            probingExit -> Text("正在实测 Cloudflare 出口…", style = VaneCaption, color = colors.accent)
                            eff.source == "probe" && eff.isCn -> Text(
                                "⚠ 实测出口位于中国大陆 (${eff.country}${if (eff.colo.isNotEmpty()) "·${eff.colo}" else ""}${if (eff.ip.isNotEmpty()) " · ${eff.ip}" else ""})",
                                style = VaneLabel,
                                color = colors.danger,
                            )
                            eff.isSpoof -> Text(
                                "⚠ 实测出口与名称不符：${eff.country}${if (eff.colo.isNotEmpty()) "·${eff.colo}" else ""}${if (eff.ip.isNotEmpty()) " · ${eff.ip}" else ""}",
                                style = VaneLabel,
                                color = colors.warn,
                            )
                            eff.source == "probe" && eff.country.isNotEmpty() -> Text(
                                "● 实测出口：${eff.country}${if (eff.colo.isNotEmpty()) "·${eff.colo}" else ""}${if (eff.ip.isNotEmpty()) " · ${eff.ip}" else ""}${if (eff.warp) " · WARP" else ""}",
                                style = VaneLabel,
                                color = colors.ok,
                            )
                            eff.country.isNotEmpty() -> Text(
                                "推测地区：${countryName(eff.country)}（未实测）",
                                style = VaneCaption,
                                color = colors.textMuted,
                            )
                            else -> Text("出口地区未核验", style = VaneCaption, color = colors.textFaint)
                        }

                        if (node.bandwidthProbing) {
                            Text("正在测试下行带宽…", style = VaneCaption, color = colors.accent)
                        } else if (node.bandwidthBps > 0L) {
                            Text(
                                "实测下行带宽：${formatBandwidthText(node.bandwidthBps)}",
                                style = VaneTnumCaption.copy(fontSize = 11.5.sp),
                                color = colors.textMuted,
                            )
                        }
                        if (node.refused) {
                            Text(
                                "目标站点返回 ${if (node.httpStatus > 0) node.httpStatus else 403} 拒绝（节点本身可连通）",
                                style = VaneCaption,
                                color = colors.warn,
                            )
                        }
                        if (node.provider.isNotEmpty()) {
                            Text("订阅源：${node.provider}", style = VaneCaption, color = colors.textFaint)
                        }
                    }
                }

                VaneButton(
                    text = "固定切换到此节点",
                    icon = VaneIcons.Check,
                    variant = VaneButtonVariant.Primary,
                    onClick = {
                        onSelectNode(route.id, node.name)
                        inspected = null
                    },
                    modifier = Modifier.fillMaxWidth(),
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    VaneButton(
                        text = if (probingExit) "探测中…" else "实测落地出口",
                        icon = VaneIcons.Globe,
                        variant = VaneButtonVariant.Secondary,
                        enabled = !probingExit,
                        onClick = {
                            onProbeExit(node.name)
                            inspected = null
                        },
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = if (node.bandwidthProbing) "测速中…" else "测下行带宽",
                        icon = VaneIcons.Gauge,
                        variant = VaneButtonVariant.Secondary,
                        enabled = !bwStatus.running && !node.bandwidthProbing,
                        onClick = {
                            onProbeBandwidthNode(node.name)
                            inspected = null
                        },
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
                                inspected = null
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
                            inspected = null
                        },
                        modifier = Modifier.weight(1f),
                    )
                }
            }
        }
    }
}

@Composable
private fun RegionFilterChip(
    label: String,
    flagCode: String?,
    active: Boolean,
    onClick: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val shape = RoundedCornerShape(8.dp)
    Row(
        Modifier
            .clip(shape)
            .background(if (active) colors.accentSoft else colors.raised, shape)
            .border(1.dp, if (active) colors.accent.copy(alpha = 0.4f) else colors.borderStrong, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp),
    ) {
        if (flagCode != null) {
            RegionFlag(code = flagCode, width = 14.dp)
        }
        Text(
            label,
            style = VaneCaption.copy(fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium),
            color = if (active) colors.accent else colors.textMuted,
            maxLines = 1,
        )
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ProxyGroupAccordion(
    route: Route,
    expanded: Boolean,
    isSearching: Boolean,
    filteredNodes: List<Node>,
    columns: Int,
    compact: Boolean,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    probingNodes: Set<String>,
    speedBusy: Boolean,
    batchBusy: Boolean,
    bwRunning: Boolean,
    onToggleExpand: () -> Unit,
    onSelectNode: (String) -> Unit,
    onInspectNode: (Node) -> Unit,
    onProbeGroupSpeed: () -> Unit,
    onSetPolicy: (String) -> Unit,
    onToggleLock: () -> Unit,
    onProbeGroupExitBatch: () -> Unit,
    onProbeGroupBandwidth: () -> Unit,
    onOpenRouteRules: () -> Unit,
) {
    val colors = LocalVaneColors.current
    var menuOpen by remember { mutableStateOf(false) }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.fillMaxWidth()) {
            // Accordion Header
            Column(
                Modifier
                    .fillMaxWidth()
                    .clickable(onClick = onToggleExpand)
                    .padding(horizontal = 14.dp, vertical = 11.dp),
                verticalArrangement = Arrangement.spacedBy(if (compact) 7.dp else 0.dp),
            ) {
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(7.dp),
                ) {
                    Icon(
                        if (expanded) VaneIcons.ChevronDown else VaneIcons.ChevronRight,
                        contentDescription = null,
                        tint = colors.textFaint,
                        modifier = Modifier.size(15.dp),
                    )
                    Row(
                        Modifier.widthIn(min = 76.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            route.name,
                            style = VaneBody.copy(fontSize = 14.sp, fontWeight = FontWeight.SemiBold),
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
                    }
                    Text(
                        proxyPolicyLabel(route.policy),
                        style = VaneCaption.copy(fontSize = 10.5.sp, fontWeight = FontWeight.Medium),
                        color = colors.textMuted,
                        maxLines = 1,
                        modifier = Modifier
                            .background(colors.raised, RoundedCornerShape(6.dp))
                            .padding(horizontal = 7.dp, vertical = 2.dp),
                    )
                    Text(
                        if (isSearching) "${filteredNodes.size}/${route.nodes.size}" else "${route.nodes.size} 节点",
                        style = VaneTnumCaption,
                        color = colors.textFaint,
                        maxLines = 1,
                        modifier = Modifier.widthIn(min = 42.dp),
                    )

                    if (!compact) {
                        GroupHeaderLive(
                            route = route,
                            tickFlow = tickFlow,
                            exitProbes = exitProbes,
                            alignEnd = true,
                            modifier = Modifier.weight(1f),
                        )
                        Box(Modifier.width(1.dp).height(14.dp).background(colors.borderStrong))
                    } else {
                        Spacer(Modifier.weight(1f))
                    }

                    Box(
                        Modifier
                            .size(30.dp)
                            .clip(RoundedCornerShape(7.dp))
                            .clickable(enabled = !speedBusy && route.nodes.isNotEmpty(), onClick = onProbeGroupSpeed),
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            VaneIcons.Refresh,
                            contentDescription = "测速本组",
                            tint = if (speedBusy) colors.accent else colors.textMuted,
                            modifier = Modifier.size(14.dp),
                        )
                    }

                    Box {
                        Box(
                            Modifier
                                .size(30.dp)
                                .clip(RoundedCornerShape(7.dp))
                                .clickable { menuOpen = true },
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                VaneIcons.MoreHorizontal,
                                contentDescription = "更多组操作",
                                tint = colors.textMuted,
                                modifier = Modifier.size(15.dp),
                            )
                        }
                        DropdownMenu(
                            expanded = menuOpen,
                            onDismissRequest = { menuOpen = false },
                            containerColor = colors.surface,
                        ) {
                            listOf("auto" to "策略：自动优选", "fallback" to "策略：故障转移", "fixed" to "策略：固定节点").forEach { (p, label) ->
                                DropdownMenuItem(
                                    text = {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                            Text(
                                                label,
                                                style = VaneLabel,
                                                color = if (route.policy == p) colors.accent else colors.text,
                                                modifier = Modifier.weight(1f),
                                            )
                                            if (route.policy == p) {
                                                Icon(VaneIcons.Check, contentDescription = null, tint = colors.accent, modifier = Modifier.size(13.dp))
                                            }
                                        }
                                    },
                                    onClick = {
                                        menuOpen = false
                                        if (route.policy != p) onSetPolicy(p)
                                    },
                                )
                            }
                            DropdownMenuItem(
                                text = {
                                    Text(
                                        if (route.locked) "解除出口锁定" else "开启出口锁定",
                                        style = VaneLabel,
                                        color = if (route.locked) colors.warn else colors.text,
                                    )
                                },
                                onClick = {
                                    menuOpen = false
                                    onToggleLock()
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("批量验真本组出口", style = VaneLabel, color = colors.text) },
                                enabled = !batchBusy && route.nodes.isNotEmpty(),
                                onClick = {
                                    menuOpen = false
                                    onProbeGroupExitBatch()
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("测试本组下行带宽", style = VaneLabel, color = colors.text) },
                                enabled = !bwRunning && route.nodes.isNotEmpty(),
                                onClick = {
                                    menuOpen = false
                                    onProbeGroupBandwidth()
                                },
                            )
                            DropdownMenuItem(
                                text = { Text("编辑规则与节点池", style = VaneLabel, color = colors.accent) },
                                onClick = {
                                    menuOpen = false
                                    onOpenRouteRules()
                                },
                            )
                        }
                    }
                }

                if (compact) {
                    Row(
                        Modifier.fillMaxWidth().padding(start = 22.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        GroupHeaderLive(
                            route = route,
                            tickFlow = tickFlow,
                            exitProbes = exitProbes,
                            alignEnd = false,
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }

            // Accordion Body: Option C Ultra-Minimal Single-Line Node Cards
            if (expanded) {
                VaneRule()
                Column(
                    Modifier
                        .fillMaxWidth()
                        .padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (filteredNodes.isEmpty()) {
                        Text(
                            if (route.nodes.isEmpty()) "该策略组暂无可用节点，请前往「订阅」或「路由 → 节点池」检查。" else "当前筛选条件下没有匹配节点。",
                            style = VaneCaption,
                            color = colors.textFaint,
                            modifier = Modifier.padding(vertical = 8.dp),
                        )
                    } else {
                        val rows = filteredNodes.chunked(columns)
                        rows.forEach { rowNodes ->
                            Row(
                                Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                rowNodes.forEach { node ->
                                    val eff = effectiveExitOf(node, exitProbes)
                                    val probing = node.exitProbing || node.bandwidthProbing || node.name in probingNodes
                                    OptionCNodeCard(
                                        node = node,
                                        eff = eff,
                                        selected = node.selected || (route.currentNode.isNotEmpty() && route.currentNode == node.name),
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
    }
}

/** Isolated 1Hz leaf subscriber for each accordion header's active node & latency. */
@Composable
private fun GroupHeaderLive(
    route: Route,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    alignEnd: Boolean = true,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val live = tick.routeNodes[route.id]
    val liveNode = live?.node?.takeIf { it.isNotEmpty() } ?: route.currentNode
    val liveDelay = live?.delay ?: route.currentDelay
    val matched = route.nodes.firstOrNull { it.name == liveNode || (liveNode.isEmpty() && it.selected) }
    val eff = matched?.let { effectiveExitOf(it, exitProbes) }
    val flagCode = eff?.flagCode ?: if (liveNode.isNotEmpty()) resolveCountryCode(liveNode, "") else ""

    if (liveNode.isEmpty()) {
        Box(modifier, contentAlignment = if (alignEnd) Alignment.CenterEnd else Alignment.CenterStart) {
            Text("待选择", style = VaneCaption, color = colors.textFaint)
        }
        return
    }

    if (alignEnd) {
        Row(
            modifier = modifier,
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.End,
        ) {
            Row(
                Modifier.weight(1f, fill = false),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (flagCode.isNotEmpty()) {
                    RegionFlag(code = flagCode, width = 17.dp)
                }
                Text(
                    cleanNodeDisplayName(liveNode),
                    style = VaneLabel.copy(fontSize = 12.sp),
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(6.dp))
            Box(Modifier.widthIn(min = 60.dp), contentAlignment = Alignment.CenterEnd) {
                DelayBadge(delay = liveDelay)
            }
        }
    } else {
        Row(
            modifier = modifier,
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            if (flagCode.isNotEmpty()) {
                RegionFlag(code = flagCode, width = 17.dp)
            }
            Text(
                cleanNodeDisplayName(liveNode),
                style = VaneLabel.copy(fontSize = 12.sp),
                color = colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            DelayBadge(delay = liveDelay)
        }
    }
}

/** Option C ultra-minimal single-line node card: flag + name + check + optional warning dot + delay. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun OptionCNodeCard(
    node: Node,
    eff: EffectiveExitInfo,
    selected: Boolean,
    probing: Boolean,
    onClick: () -> Unit,
    onLongClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val shape = RoundedCornerShape(10.dp)
    val hasWarningDot = !probing && ((eff.source == "probe" && eff.isCn) || eff.isSpoof)
    val bg = if (selected) colors.nodeActiveBg else colors.bg
    val border = if (selected) colors.nodeActiveBorder else colors.borderStrong

    Row(
        modifier = modifier
            .height(44.dp)
            .alpha(if (node.failed && !selected) 0.58f else 1f)
            .clip(shape)
            .background(bg, shape)
            .border(1.dp, border, shape)
            .combinedClickable(onClick = onClick, onLongClick = onLongClick)
            .padding(horizontal = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(6.dp),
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
        if (probing) {
            Box(Modifier.size(6.dp).background(colors.accent, CircleShape))
        } else if (hasWarningDot) {
            Box(Modifier.size(6.dp).background(if (eff.isCn) colors.danger else colors.warn, CircleShape))
        }
        DelayBadge(node.delay, node.failed, node.refused, node.httpStatus)
    }
}
