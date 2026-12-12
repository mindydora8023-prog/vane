package dev.vane.ui.screens

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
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
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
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
import dev.vane.ui.components.TrafficSparklineCard
import dev.vane.ui.components.VaneButton
import dev.vane.ui.components.VaneButtonStyle
import dev.vane.ui.components.VaneCard
import dev.vane.ui.components.VaneCompactButton
import dev.vane.ui.components.VaneCompactHeight
import dev.vane.ui.components.VaneControlShape
import dev.vane.ui.components.VaneFilterChip
import dev.vane.ui.components.VaneSearchBar
import dev.vane.ui.components.VaneTextField
import dev.vane.ui.theme.RegionOrSemanticLead
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo
import kotlinx.coroutines.flow.StateFlow

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProxyScreen(
    posture: FoldPosture,
    snapshot: SnapshotDto,
    optimistic: OptimisticOverrides,
    uiState: UiTransientState,
    tickFlow: StateFlow<TickDto>,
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
    val colors = VaneTheme.colors
    var outerPickerGroupId by remember { mutableStateOf<String?>(null) }
    var routeTargetPicker by remember { mutableStateOf<RouteViewDto?>(null) }
    var showQuickAddRoute by remember { mutableStateOf(false) }

    val selectorGroups = remember(snapshot.groups) {
        snapshot.groups.filter { it.isSelector }
    }
    val focusedGroup = remember(selectorGroups, uiState.activeGroupId) {
        selectorGroups.firstOrNull { it.id.equals(uiState.activeGroupId, ignoreCase = true) }
            ?: selectorGroups.firstOrNull { it.id.equals("proxy", ignoreCase = true) }
            ?: selectorGroups.firstOrNull()
    }
    val focusedSelectedTarget = remember(focusedGroup, optimistic, snapshot) {
        focusedGroup?.let { optimistic.effectiveSelection(it, snapshot) }.orEmpty()
    }

    val filteredNodes = remember(snapshot.nodes, focusedGroup, uiState.sourceFilterBadge, uiState.nodeSearchQuery) {
        val allowedSet = focusedGroup?.members?.toHashSet()
        val query = uiState.nodeSearchQuery.trim().lowercase()
        val badgeFilter = uiState.sourceFilterBadge
        snapshot.nodes.filter { node ->
            val inGroup = allowedSet == null || allowedSet.isEmpty() || allowedSet.contains(node.tag)
            val matchesSource = badgeFilter == null || node.sourceBadge.equals(badgeFilter, ignoreCase = true)
            val matchesQuery = query.isEmpty() ||
                node.name.lowercase().contains(query) ||
                node.sourceBadge.lowercase().contains(query) ||
                node.region.lowercase().contains(query) ||
                node.protocol.lowercase().contains(query)
            inGroup && matchesSource && matchesQuery
        }
    }

    val quickGroupShortcuts = remember(snapshot.groups, focusedGroup) {
        val members = focusedGroup?.members?.toHashSet().orEmpty()
        buildList {
            if (members.contains("auto")) add("auto" to "全局自动")
            snapshot.groups
                .filter { !it.id.equals("proxy", ignoreCase = true) && members.contains(it.id) }
                .forEach { g ->
                    if (g.id != "auto") add(g.id to g.name)
                }
            if (members.contains("direct")) add("direct" to "直连")
        }
    }

    when (posture) {
        FoldPosture.OUTER_PORTRAIT -> {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (snapshot.warnings.isNotEmpty()) {
                    item(key = "warnings") {
                        WarningsStrip(snapshot.warnings)
                    }
                }
                item(key = "main_outbound") {
                    OutboundSelectorsCard(
                        snapshot = snapshot,
                        optimistic = optimistic,
                        selectorGroups = selectorGroups,
                        focusedGroupId = focusedGroup?.id.orEmpty(),
                        showDrawerChevron = true,
                        onGroupClick = { grp ->
                            onSelectGroup(grp.id)
                            outerPickerGroupId = grp.id
                        },
                    )
                }
                item(key = "routes") {
                    ExceptionRoutesCard(
                        snapshot = snapshot,
                        onPickTarget = { routeTargetPicker = it },
                        onRemoveRoute = onRemoveRoute,
                        onOpenQuickAdd = { showQuickAddRoute = true },
                    )
                }
            }
        }

        FoldPosture.INNER_PORTRAIT -> {
            val nodeRows = remember(filteredNodes) { filteredNodes.chunked(2) }
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(14.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (snapshot.warnings.isNotEmpty()) {
                    item(key = "warnings") {
                        WarningsStrip(snapshot.warnings)
                    }
                }
                item(key = "selectors_and_routes") {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        OutboundSelectorsCard(
                            snapshot = snapshot,
                            optimistic = optimistic,
                            selectorGroups = selectorGroups,
                            focusedGroupId = focusedGroup?.id.orEmpty(),
                            showDrawerChevron = false,
                            onGroupClick = { onSelectGroup(it.id) },
                        )
                        ExceptionRoutesCard(
                            snapshot = snapshot,
                            onPickTarget = { routeTargetPicker = it },
                            onRemoveRoute = onRemoveRoute,
                            onOpenQuickAdd = { showQuickAddRoute = true },
                        )
                    }
                }
                item(key = "pool_header") {
                    NodePoolHeader(
                        groupName = focusedGroup?.name ?: "节点池",
                        selectedTarget = focusedSelectedTarget,
                        shortcuts = quickGroupShortcuts,
                        activeSourceBadges = snapshot.activeSourceBadges,
                        selectedSourceBadge = uiState.sourceFilterBadge,
                        searchQuery = uiState.nodeSearchQuery,
                        probingLatency = uiState.probingLatency,
                        onSelectShortcut = { target ->
                            focusedGroup?.let { onSelectOutbound(it.id, target) }
                        },
                        onSourceFilterChange = onSourceFilterChange,
                        onSearchChange = onSearchChange,
                        onProbeLatency = { onProbeLatency(focusedGroup?.id.orEmpty()) },
                    )
                }
                if (nodeRows.isEmpty()) {
                    item(key = "empty_nodes") {
                        EmptyPoolPlaceholder(hasProviders = snapshot.providers.isNotEmpty())
                    }
                } else {
                    items(items = nodeRows, key = { row -> row.first().tag }) { row ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            row.forEach { node ->
                                NodeGridCard(
                                    node = node,
                                    selected = focusedSelectedTarget.equals(node.tag, ignoreCase = true),
                                    probingExit = uiState.probingExitTag == node.tag,
                                    onSelect = {
                                        focusedGroup?.let { onSelectOutbound(it.id, node.tag) }
                                    },
                                    onProbeExit = { onProbeExit(node.tag) },
                                    modifier = Modifier.weight(1f),
                                )
                            }
                            if (row.size == 1) {
                                Spacer(Modifier.weight(1f))
                            }
                        }
                    }
                }
            }
        }

        FoldPosture.INNER_LANDSCAPE -> {
            Row(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(12.dp),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                // Left column: leaf-isolated throughput + 60s Sparkline, Main Outbound, Exception Routes
                LazyColumn(
                    modifier = Modifier
                        .width(276.dp)
                        .fillMaxHeight(),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    if (snapshot.warnings.isNotEmpty()) {
                        item(key = "warnings") {
                            WarningsStrip(snapshot.warnings)
                        }
                    }
                    item(key = "sparkline") {
                        TrafficSparklineCard(
                            tickFlow = tickFlow,
                            initialHistory = snapshot.traffic.history,
                        )
                    }
                    item(key = "selectors") {
                        OutboundSelectorsCard(
                            snapshot = snapshot,
                            optimistic = optimistic,
                            selectorGroups = selectorGroups,
                            focusedGroupId = focusedGroup?.id.orEmpty(),
                            showDrawerChevron = false,
                            onGroupClick = { onSelectGroup(it.id) },
                        )
                    }
                    item(key = "routes") {
                        ExceptionRoutesCard(
                            snapshot = snapshot,
                            onPickTarget = { routeTargetPicker = it },
                            onRemoveRoute = onRemoveRoute,
                            onOpenQuickAdd = { showQuickAddRoute = true },
                        )
                    }
                }

                // Right column: Desktop-isomorphic 2-3 column node workspace
                BoxWithConstraints(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight(),
                ) {
                    val columns = if (maxWidth >= 640.dp) 3 else 2
                    val nodeRows = remember(filteredNodes, columns) { filteredNodes.chunked(columns) }

                    LazyColumn(
                        modifier = Modifier.fillMaxSize(),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        item(key = "toolbar") {
                            NodePoolHeader(
                                groupName = focusedGroup?.name ?: "节点池",
                                selectedTarget = focusedSelectedTarget,
                                shortcuts = quickGroupShortcuts,
                                activeSourceBadges = snapshot.activeSourceBadges,
                                selectedSourceBadge = uiState.sourceFilterBadge,
                                searchQuery = uiState.nodeSearchQuery,
                                probingLatency = uiState.probingLatency,
                                onSelectShortcut = { target ->
                                    focusedGroup?.let { onSelectOutbound(it.id, target) }
                                },
                                onSourceFilterChange = onSourceFilterChange,
                                onSearchChange = onSearchChange,
                                onProbeLatency = { onProbeLatency(focusedGroup?.id.orEmpty()) },
                            )
                        }

                        if (nodeRows.isEmpty()) {
                            item(key = "empty_nodes") {
                                EmptyPoolPlaceholder(hasProviders = snapshot.providers.isNotEmpty())
                            }
                        } else {
                            items(items = nodeRows, key = { row -> row.first().tag }) { row ->
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    row.forEach { node ->
                                        NodeGridCard(
                                            node = node,
                                            selected = focusedSelectedTarget.equals(node.tag, ignoreCase = true),
                                            probingExit = uiState.probingExitTag == node.tag,
                                            onSelect = {
                                                focusedGroup?.let { onSelectOutbound(it.id, node.tag) }
                                            },
                                            onProbeExit = { onProbeExit(node.tag) },
                                            modifier = Modifier.weight(1f),
                                        )
                                    }
                                    repeat(columns - row.size) {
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

    // Outer Portrait Node Selection Bottom Sheet
    val activeDrawerGroupId = outerPickerGroupId
    if (activeDrawerGroupId != null) {
        val sheetGroup = selectorGroups.firstOrNull { it.id.equals(activeDrawerGroupId, ignoreCase = true) } ?: focusedGroup
        val sheetSelected = sheetGroup?.let { optimistic.effectiveSelection(it, snapshot) }.orEmpty()
        ModalBottomSheet(
            onDismissRequest = { outerPickerGroupId = null },
            sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
            containerColor = colors.surface,
        ) {
            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 14.dp),
                contentPadding = PaddingValues(bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                item(key = "sheet_header") {
                    NodePoolHeader(
                        groupName = sheetGroup?.name ?: "选择出口",
                        selectedTarget = sheetSelected,
                        shortcuts = quickGroupShortcuts,
                        activeSourceBadges = snapshot.activeSourceBadges,
                        selectedSourceBadge = uiState.sourceFilterBadge,
                        searchQuery = uiState.nodeSearchQuery,
                        probingLatency = uiState.probingLatency,
                        onSelectShortcut = { target ->
                            sheetGroup?.let { onSelectOutbound(it.id, target) }
                            outerPickerGroupId = null
                        },
                        onSourceFilterChange = onSourceFilterChange,
                        onSearchChange = onSearchChange,
                        onProbeLatency = { onProbeLatency(sheetGroup?.id.orEmpty()) },
                    )
                }
                if (filteredNodes.isEmpty()) {
                    item(key = "empty") {
                        EmptyPoolPlaceholder(hasProviders = snapshot.providers.isNotEmpty())
                    }
                } else {
                    items(items = filteredNodes, key = { it.tag }) { node ->
                        NodeGridCard(
                            node = node,
                            selected = sheetSelected.equals(node.tag, ignoreCase = true),
                            probingExit = uiState.probingExitTag == node.tag,
                            onSelect = {
                                sheetGroup?.let { onSelectOutbound(it.id, node.tag) }
                                outerPickerGroupId = null
                            },
                            onProbeExit = { onProbeExit(node.tag) },
                        )
                    }
                }
            }
        }
    }

    // Route Target Quick-Switch Sheet
    val editingRoute = routeTargetPicker
    if (editingRoute != null) {
        val candidateTargets = remember(snapshot.groups, snapshot.nodes) {
            buildList {
                add("proxy" to "主出口")
                add("auto" to "全局自动")
                snapshot.groups
                    .filter { !it.id.equals("proxy", ignoreCase = true) && !it.id.equals("auto", ignoreCase = true) }
                    .forEach { add(it.id to it.name) }
                add("direct" to "直连")
                add("block" to "拦截")
                snapshot.nodes.take(40).forEach {
                    add(it.tag to "${VaneFormatters.stripLeadingFlagEmoji(it.name)} (${it.sourceBadge})")
                }
            }.distinctBy { it.first }
        }
        ModalBottomSheet(
            onDismissRequest = { routeTargetPicker = null },
            containerColor = colors.surface,
        ) {
            LazyColumn(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 14.dp),
                contentPadding = PaddingValues(bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                item {
                    Text(
                        text = "切换分流出口",
                        style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    )
                    Text(
                        text = editingRoute.match.joinToString(" · "),
                        style = VaneTypo.asciiMono(size = 12.sp, color = colors.textSecondary),
                        modifier = Modifier.padding(top = 2.dp, bottom = 8.dp),
                    )
                }
                items(items = candidateTargets, key = { it.first }) { (targetId, label) ->
                    val isCurrent = editingRoute.configuredTarget.equals(targetId, ignoreCase = true)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(42.dp)
                            .clip(VaneControlShape)
                            .background(if (isCurrent) colors.accentSoft else colors.raised)
                            .border(
                                width = 1.dp,
                                color = if (isCurrent) colors.accent else colors.borderStrong,
                                shape = VaneControlShape,
                            )
                            .clickable {
                                onSetRouteTarget(editingRoute.index, targetId)
                                routeTargetPicker = null
                            }
                            .padding(horizontal = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        val leadCode = snapshot.nodes.firstOrNull { it.tag.equals(targetId, ignoreCase = true) }?.region ?: targetId
                        RegionOrSemanticLead(codeOrId = leadCode)
                        Spacer(Modifier.width(10.dp))
                        Text(
                            text = label,
                            style = VaneTypo.tabular(
                                size = 13.sp,
                                weight = if (isCurrent) FontWeight.SemiBold else FontWeight.Medium,
                                color = colors.textPrimary,
                            ),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        if (isCurrent) {
                            Icon(
                                imageVector = VaneIcons.Check,
                                contentDescription = null,
                                tint = colors.accent,
                                modifier = Modifier.size(16.dp),
                            )
                        }
                    }
                }
            }
        }
    }

    if (showQuickAddRoute) {
        QuickAddRouteSheet(
            snapshot = snapshot,
            onDismiss = { showQuickAddRoute = false },
            onSubmit = { tokens, to ->
                onUpsertRoute(tokens, to)
                showQuickAddRoute = false
            },
        )
    }
}

@Composable
private fun WarningsStrip(warnings: List<String>) {
    val colors = VaneTheme.colors
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(colors.warningSoft)
            .border(1.dp, colors.warning.copy(alpha = 0.4f), RoundedCornerShape(10.dp))
            .padding(horizontal = 12.dp, vertical = 9.dp),
        verticalArrangement = Arrangement.spacedBy(3.dp),
    ) {
        warnings.take(3).forEach { w ->
            Text(
                text = VaneFormatters.cleanBackendDetail(w),
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.warning),
            )
        }
    }
}

@Composable
private fun OutboundSelectorsCard(
    snapshot: SnapshotDto,
    optimistic: OptimisticOverrides,
    selectorGroups: List<GroupViewDto>,
    focusedGroupId: String,
    showDrawerChevron: Boolean,
    onGroupClick: (GroupViewDto) -> Unit,
) {
    val colors = VaneTheme.colors
    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "出口指派",
                style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                modifier = Modifier.weight(1f),
            )
            Text(
                text = VaneFormatters.formatNodeCountCn(snapshot.nodes.size),
                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
            )
        }

        Spacer(Modifier.height(10.dp))

        if (selectorGroups.isEmpty()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(VaneControlShape)
                    .background(colors.raised)
                    .border(1.dp, colors.borderStrong, VaneControlShape)
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RegionOrSemanticLead(codeOrId = "direct")
                Spacer(Modifier.width(10.dp))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = "主出口",
                        style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.textPrimary),
                    )
                    Text(
                        text = "节点池为空，已安全降级至直连",
                        style = VaneTypo.tabular(size = 11.sp, color = colors.textSecondary),
                    )
                }
            }
        } else {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                selectorGroups.forEach { group ->
                    val currentTarget = optimistic.effectiveSelection(group, snapshot)
                    val targetLabel = snapshot.displayTargetLabel(currentTarget)
                    val isFocused = !showDrawerChevron && group.id.equals(focusedGroupId, ignoreCase = true)

                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(VaneControlShape)
                            .background(if (isFocused) colors.accentSoft else colors.raised)
                            .border(
                                width = 1.dp,
                                color = if (isFocused) colors.accent else colors.borderStrong,
                                shape = VaneControlShape,
                            )
                            .clickable { onGroupClick(group) }
                            .padding(horizontal = 11.dp, vertical = 9.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        val nodeRegion = snapshot.nodes.firstOrNull { it.tag == currentTarget }?.region ?: currentTarget
                        RegionOrSemanticLead(codeOrId = nodeRegion)
                        Spacer(Modifier.width(10.dp))
                        Text(
                            text = group.name,
                            style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier
                                .widthIn(min = 76.dp)
                                .weight(1f),
                        )
                        Spacer(Modifier.width(8.dp))
                        Text(
                            text = targetLabel,
                            style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (showDrawerChevron) {
                            Spacer(Modifier.width(4.dp))
                            Icon(
                                imageVector = VaneIcons.ChevronRight,
                                contentDescription = null,
                                tint = colors.textMuted,
                                modifier = Modifier.size(15.dp),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ExceptionRoutesCard(
    snapshot: SnapshotDto,
    onPickTarget: (RouteViewDto) -> Unit,
    onRemoveRoute: (Int) -> Unit,
    onOpenQuickAdd: () -> Unit,
) {
    val colors = VaneTheme.colors
    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "例外指派",
                style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                modifier = Modifier.weight(1f),
            )
            VaneCompactButton(
                text = "快加",
                icon = VaneIcons.Plus,
                onClick = onOpenQuickAdd,
            )
        }

        Spacer(Modifier.height(10.dp))

        if (snapshot.routes.isEmpty()) {
            Text(
                text = "暂无例外分流规则，其余流量按顶部模式转发",
                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
            )
        } else {
            Column(verticalArrangement = Arrangement.spacedBy(7.dp)) {
                snapshot.routes.forEach { route ->
                    var menuOpen by remember { mutableStateOf(false) }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(VaneControlShape)
                            .background(colors.raised)
                            .border(1.dp, colors.borderStrong, VaneControlShape)
                            .padding(start = 10.dp, end = 6.dp, top = 8.dp, bottom = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        RegionOrSemanticLead(codeOrId = route.effectiveTarget)
                        Spacer(Modifier.width(8.dp))
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = route.match.joinToString(" · "),
                                style = VaneTypo.asciiMono(size = 12.sp, weight = FontWeight.Medium, color = colors.textPrimary),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            if (route.degraded) {
                                Text(
                                    text = "原目标 ${route.configuredTarget} 不可用，已降级",
                                    style = VaneTypo.tabular(size = 11.sp, color = colors.warning),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            } else if (route.skipped) {
                                Text(
                                    text = "其他平台条目（本机自动跳过）",
                                    style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                                    maxLines = 1,
                                )
                            }
                        }
                        Spacer(Modifier.width(6.dp))
                        Box(
                            modifier = Modifier
                                .widthIn(min = 76.dp)
                                .height(VaneCompactHeight)
                                .clip(VaneControlShape)
                                .background(colors.surface)
                                .border(1.dp, colors.borderStrong, VaneControlShape)
                                .clickable { onPickTarget(route) }
                                .padding(horizontal = 9.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(
                                text = snapshot.displayTargetLabel(route.effectiveTarget),
                                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textPrimary),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        Spacer(Modifier.width(2.dp))
                        Box {
                            Box(
                                modifier = Modifier
                                    .size(VaneCompactHeight)
                                    .clip(RoundedCornerShape(6.dp))
                                    .clickable { menuOpen = true },
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = VaneIcons.MoreHorizontal,
                                    contentDescription = "分流菜单",
                                    tint = colors.textSecondary,
                                    modifier = Modifier.size(16.dp),
                                )
                            }
                            DropdownMenu(
                                expanded = menuOpen,
                                onDismissRequest = { menuOpen = false },
                            ) {
                                DropdownMenuItem(
                                    text = { Text("切换出口", style = VaneTypo.tabular(size = 13.sp)) },
                                    onClick = {
                                        menuOpen = false
                                        onPickTarget(route)
                                    },
                                )
                                DropdownMenuItem(
                                    text = { Text("删除此规则", style = VaneTypo.tabular(size = 13.sp, color = colors.danger)) },
                                    onClick = {
                                        menuOpen = false
                                        onRemoveRoute(route.index)
                                    },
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
private fun NodePoolHeader(
    groupName: String,
    selectedTarget: String,
    shortcuts: List<Pair<String, String>>,
    activeSourceBadges: List<String>,
    selectedSourceBadge: String?,
    searchQuery: String,
    probingLatency: Boolean,
    onSelectShortcut: (String) -> Unit,
    onSourceFilterChange: (String?) -> Unit,
    onSearchChange: (String) -> Unit,
    onProbeLatency: () -> Unit,
) {
    val colors = VaneTheme.colors
    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            VaneSearchBar(
                query = searchQuery,
                onQueryChange = onSearchChange,
                placeholder = "搜索 $groupName 节点 / 地区 / 协议",
                modifier = Modifier.weight(1f),
            )
            VaneButton(
                text = if (probingLatency) "测速中" else "测延迟",
                icon = VaneIcons.Bolt,
                enabled = !probingLatency,
                onClick = onProbeLatency,
            )
        }

        // Strategy group shortcuts (auto / regional auto / custom groups / direct)
        if (shortcuts.isNotEmpty()) {
            Spacer(Modifier.height(8.dp))
            LazyRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                items(items = shortcuts, key = { "sc_${it.first}" }) { (id, label) ->
                    VaneFilterChip(
                        label = label,
                        selected = selectedTarget.equals(id, ignoreCase = true),
                        onClick = { onSelectShortcut(id) },
                    )
                }
            }
        }

        // Per-source filter pills (30.dp) shown automatically when >= 2 sources are active
        if (activeSourceBadges.size >= 2) {
            Spacer(Modifier.height(8.dp))
            LazyRow(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                item(key = "src_all") {
                    VaneFilterChip(
                        label = "全部",
                        selected = selectedSourceBadge == null,
                        onClick = { onSourceFilterChange(null) },
                    )
                }
                items(items = activeSourceBadges, key = { "src_$it" }) { badge ->
                    VaneFilterChip(
                        label = badge,
                        selected = selectedSourceBadge.equals(badge, ignoreCase = true),
                        onClick = { onSourceFilterChange(badge) },
                    )
                }
            }
        }
    }
}

/**
 * Uniform 2-line 68.dp Node Card (Craft Playbook §4):
 * - Left: 20.dp fixed flag / semantic icon axis.
 * - Middle: `Modifier.weight(1f)` 2-line block (Line 1 = node name, Line 2 = `sourceBadge` + protocol + exit IP).
 * - Right: vertically centered 6.dp latency dot + 13.sp SemiBold `tnum` latency + `⋯` solid-circle menu for on-demand Exit IP probe.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun NodeGridCard(
    node: NodeStatusDto,
    selected: Boolean,
    probingExit: Boolean,
    onSelect: () -> Unit,
    onProbeExit: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = VaneTheme.colors
    var menuOpen by remember { mutableStateOf(false) }
    val shape = RoundedCornerShape(10.dp)

    val latencyColor = when {
        node.latencyMs <= 0 -> colors.textMuted.copy(alpha = 0.45f)
        node.latencyMs < 180 -> colors.accent
        node.latencyMs < 420 -> colors.warning
        else -> colors.danger
    }

    Row(
        modifier = modifier
            .fillMaxWidth()
            .height(68.dp)
            .clip(shape)
            .background(if (selected) colors.accentSoft else colors.surface)
            .border(
                width = if (selected) 1.5.dp else 1.dp,
                color = if (selected) colors.accent else colors.borderStrong,
                shape = shape,
            )
            .combinedClickable(
                onClick = onSelect,
                onLongClick = onProbeExit,
            )
            .padding(start = 11.dp, end = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        RegionOrSemanticLead(codeOrId = node.region)
        Spacer(Modifier.width(9.dp))

        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.Center,
        ) {
            Text(
                text = VaneFormatters.stripLeadingFlagEmoji(node.name),
                style = VaneTypo.tabular(
                    size = 13.sp,
                    weight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                    color = colors.textPrimary,
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            Spacer(Modifier.height(3.dp))
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(4.dp))
                        .background(colors.raised)
                        .border(1.dp, colors.borderStrong, RoundedCornerShape(4.dp))
                        .padding(horizontal = 5.dp, vertical = 1.dp),
                ) {
                    Text(
                        text = node.sourceBadge,
                        style = VaneTypo.tabular(size = 10.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                        maxLines = 1,
                    )
                }
                Text(
                    text = node.protocol.uppercase(),
                    style = VaneTypo.asciiMono(size = 10.sp, color = colors.textMuted),
                    maxLines = 1,
                )
                val exit = node.exit
                if (probingExit) {
                    Text(
                        text = "探测中…",
                        style = VaneTypo.tabular(size = 10.sp, color = colors.accent),
                        maxLines = 1,
                    )
                } else if (exit != null) {
                    Text(
                        text = "${exit.country.ifBlank { exit.ip }}",
                        style = VaneTypo.asciiMono(size = 10.sp, weight = FontWeight.Medium, color = colors.accent),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        Spacer(Modifier.width(6.dp))

        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(
                modifier = Modifier
                    .size(6.dp)
                    .clip(CircleShape)
                    .background(latencyColor),
            )
            Spacer(Modifier.width(5.dp))
            Text(
                text = if (node.latencyMs > 0) "${node.latencyMs} ms" else "—",
                style = VaneTypo.tabular(
                    size = 13.sp,
                    weight = FontWeight.SemiBold,
                    color = if (node.latencyMs > 0) colors.textPrimary else colors.textMuted,
                ),
                maxLines = 1,
            )
            Box {
                Box(
                    modifier = Modifier
                        .size(VaneCompactHeight)
                        .clip(RoundedCornerShape(6.dp))
                        .clickable { menuOpen = true },
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = VaneIcons.MoreHorizontal,
                        contentDescription = "节点更多操作",
                        tint = colors.textSecondary,
                        modifier = Modifier.size(15.dp),
                    )
                }
                DropdownMenu(
                    expanded = menuOpen,
                    onDismissRequest = { menuOpen = false },
                ) {
                    DropdownMenuItem(
                        text = { Text("查出口 IP / 地区", style = VaneTypo.tabular(size = 13.sp)) },
                        onClick = {
                            menuOpen = false
                            onProbeExit()
                        },
                    )
                    val ex = node.exit
                    if (ex != null) {
                        DropdownMenuItem(
                            text = {
                                Text(
                                    text = "${ex.ip} (${ex.country})",
                                    style = VaneTypo.asciiMono(size = 12.sp, color = colors.textSecondary),
                                )
                            },
                            onClick = { menuOpen = false },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun EmptyPoolPlaceholder(hasProviders: Boolean) {
    val colors = VaneTheme.colors
    VaneCard {
        Text(
            text = if (hasProviders) "未匹配到符合筛选条件的节点" else "尚未配置订阅源或自建节点",
            style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.textPrimary),
        )
        Spacer(Modifier.height(4.dp))
        Text(
            text = if (hasProviders) "请尝试清除搜索词或切换来源胶囊" else "前往「配置」页添加机场订阅或通过 WebDAV 拉取 vane.yaml",
            style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun QuickAddRouteSheet(
    snapshot: SnapshotDto,
    onDismiss: () -> Unit,
    onSubmit: (List<String>, String) -> Unit,
) {
    val colors = VaneTheme.colors
    var matchInput by remember { mutableStateOf("suffix:") }
    var targetId by remember { mutableStateOf("proxy") }

    val quickKinds = listOf("suffix:", "domain:", "keyword:", "ruleset:", "app:", "cidr:")
    val targetChoices = remember(snapshot.groups) {
        buildList {
            add("proxy" to "主出口")
            add("direct" to "直连")
            add("block" to "拦截")
            snapshot.groups.filter { !it.id.equals("proxy", ignoreCase = true) }.forEach {
                add(it.id to it.name)
            }
        }.distinctBy { it.first }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "添加例外分流规则",
                style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )
            LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                items(quickKinds) { prefix ->
                    VaneFilterChip(
                        label = prefix,
                        selected = matchInput.startsWith(prefix),
                        onClick = {
                            val afterColon = matchInput.substringAfter(':', "")
                            matchInput = prefix + afterColon
                        },
                    )
                }
            }
            VaneTextField(
                value = matchInput,
                onValueChange = { matchInput = it },
                label = "匹配令牌（支持逗号分隔多条，如 domain:claude.ai, suffix:anthropic.com）",
                placeholder = "suffix:anthropic.com",
                asciiMono = true,
            )
            Text(
                text = "指派目标出口",
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
            )
            LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                items(items = targetChoices, key = { it.first }) { (id, label) ->
                    VaneFilterChip(
                        label = label,
                        selected = targetId.equals(id, ignoreCase = true),
                        onClick = { targetId = id },
                    )
                }
            }
            Spacer(Modifier.height(4.dp))
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaneButton(
                    text = "取消",
                    onClick = onDismiss,
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = "写入 vane.yaml",
                    style = VaneButtonStyle.PRIMARY,
                    onClick = {
                        val tokens = matchInput.split(',').map { it.trim() }.filter { it.isNotEmpty() }
                        onSubmit(tokens, targetId)
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}
