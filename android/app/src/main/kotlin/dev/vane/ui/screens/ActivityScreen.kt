package dev.vane.ui.screens

// ActivityScreen: 4-tab view (实时 | 历史 | 按应用 | 日志) with full Inspector sheet.

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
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
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.Connection
import dev.vane.data.ConnectionHistoryItem
import dev.vane.data.DNSQueryResult
import dev.vane.data.LogLine
import dev.vane.data.RuleTest
import dev.vane.data.VaneTickState
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.FoldLayoutMode
import dev.vane.ui.theme.LocalBottomInset
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.Sparkline
import androidx.compose.runtime.LaunchedEffect
import dev.vane.ui.theme.VaneAppIcon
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
import dev.vane.ui.theme.VaneTextField
import dev.vane.ui.theme.VaneTnumCaption
import dev.vane.ui.theme.VaneTnumLabel
import dev.vane.ui.theme.formatBytes
import dev.vane.ui.theme.formatDurationMs
import dev.vane.ui.theme.formatRate
import dev.vane.ui.theme.formatRelativeTime
import dev.vane.ui.theme.formatTimeOfDay
import dev.vane.ui.theme.middleTruncate
import kotlinx.coroutines.flow.StateFlow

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
    val displayName: String,
    val isUnknown: Boolean,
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

private val CHAIN_HASH_RE = Regex("\\s*·\\s*[0-9a-f]{4,8}\\b", RegexOption.IGNORE_CASE)

private fun cleanChainDisplay(chain: String, routeNames: Map<String, String> = emptyMap()): String {
    if (chain.isBlank()) return ""
    val cleaned = CHAIN_HASH_RE.replace(chain, "")
    val parts = cleaned.split("→").map { it.trim() }.filter { it.isNotEmpty() }
    val filtered = parts.filterNot { it.startsWith("vane-") && (it.endsWith("-auto") || it.endsWith("-fallback")) }
    val result = (if (filtered.isNotEmpty()) filtered else parts).map { seg ->
        val raw = seg.removePrefix("vane-")
        routeNames[raw] ?: raw
    }
    return result.distinct().joinToString(" → ")
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ActivityScreen(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    layoutMode: FoldLayoutMode,
    onCloseConnection: (String) -> Unit,
    onCloseAll: () -> Unit,
    onClearHistory: () -> Unit,
    onClearLogs: () -> Unit,
    onLogsViewed: () -> Unit,
    onAddRule: (String, String) -> Unit,
    onAddAppRule: (String, String) -> Unit,
    onTestAddress: (String, (RuleTest?) -> Unit) -> Unit,
    onQueryDns: (String, String, (DNSQueryResult?) -> Unit) -> Unit,
    onFlushCache: () -> Unit,
    onOpenRoute: (String) -> Unit,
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
    var logsPaused by remember { mutableStateOf(false) }
    var pausedLogsSnapshot by remember { mutableStateOf(state.logs) }
    var inspected by remember { mutableStateOf<InspectTarget?>(null) }
    var assigningApp by remember { mutableStateOf<String?>(null) }
    var confirmCloseAll by remember { mutableStateOf(false) }

    LaunchedEffect(subTab, state.logs.size) {
        if (subTab == 3) {
            onLogsViewed()
        }
    }

    val routeNames = remember(state.snapshot.routes) {
        state.snapshot.routes.associate { it.id to it.name }
    }
    val installedAppMap = remember(state.installedApps) {
        state.installedApps.associateBy { it.packageName }
    }
    val closedHistory = remember(state.history) {
        state.history.filter { !it.active }
    }

    // Surge-style Route + DNS diagnostics state (collapsed on portrait by default to maximize list height)
    val landscape = layoutMode == FoldLayoutMode.ExpandedLandscape
    var diagPanelOpen by remember { mutableStateOf(false) }
    var diagHost by remember { mutableStateOf("") }
    var diagBusy by remember { mutableStateOf(false) }
    var diagRule by remember { mutableStateOf<RuleTest?>(null) }
    var diagDns by remember { mutableStateOf<DNSQueryResult?>(null) }
    var diagExpanded by remember { mutableStateOf(false) }

    fun runDiagnostics() {
        val target = diagHost.trim()
        if (target.isEmpty()) return
        diagBusy = true
        diagPanelOpen = true
        diagExpanded = true
        diagRule = null
        diagDns = null
        var pending = 2
        fun finishOne() {
            pending -= 1
            if (pending <= 0) diagBusy = false
        }
        onTestAddress(target) {
            diagRule = it
            finishOne()
        }
        onQueryDns(target, "A") {
            diagDns = it
            finishOne()
        }
    }

    val liveSource = if (paused) pausedSnapshot else state.connections.items
    val colors = LocalVaneColors.current
    val clipboard = LocalClipboardManager.current

    Column(modifier.fillMaxSize()) {
        Column(
            Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .padding(horizontal = 14.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(7.dp),
        ) {
            if (landscape) {
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    InspectLiveTelemetryStrip(
                        tickFlow = tickFlow,
                        tunnelActive = state.tunnelActive,
                        diagOpen = false,
                        onToggleDiag = null,
                        modifier = Modifier.weight(0.46f),
                    )
                    Row(
                        Modifier.weight(0.54f),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        VaneTextField(
                            value = diagHost,
                            onValueChange = { diagHost = it },
                            placeholder = "输入域名或 IP，诊断路由与 DNS",
                            mono = true,
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                            keyboardActions = KeyboardActions(onSearch = { runDiagnostics() }),
                            modifier = Modifier.weight(1f),
                        )
                        VaneButton(
                            text = if (diagBusy) "诊断中" else "诊断",
                            icon = VaneIcons.Compass,
                            variant = VaneButtonVariant.Primary,
                            enabled = !diagBusy && diagHost.trim().isNotEmpty(),
                            onClick = { runDiagnostics() },
                        )
                    }
                }
            } else {
                InspectLiveTelemetryStrip(
                    tickFlow = tickFlow,
                    tunnelActive = state.tunnelActive,
                    diagOpen = diagPanelOpen,
                    onToggleDiag = { diagPanelOpen = !diagPanelOpen },
                    modifier = Modifier.fillMaxWidth(),
                )
                if (diagPanelOpen) {
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        VaneTextField(
                            value = diagHost,
                            onValueChange = { diagHost = it },
                            placeholder = "输入域名或 IP，诊断路由与 DNS",
                            mono = true,
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                            keyboardActions = KeyboardActions(onSearch = { runDiagnostics() }),
                            modifier = Modifier.weight(1f),
                        )
                        VaneButton(
                            text = if (diagBusy) "诊断中" else "诊断",
                            icon = VaneIcons.Compass,
                            variant = VaneButtonVariant.Primary,
                            enabled = !diagBusy && diagHost.trim().isNotEmpty(),
                            onClick = { runDiagnostics() },
                        )
                    }
                }
            }

            if (diagExpanded && (diagRule != null || diagDns != null)) {
                DiagnosticChainCard(
                    host = diagHost.trim(),
                    ruleResult = diagRule,
                    dnsResult = diagDns,
                    onOpenRoute = onOpenRoute,
                    onFlushCache = onFlushCache,
                    onDismiss = { diagExpanded = false },
                )
            }

            val logTabLabel = if (state.unreadLogAlertCount > 0 && subTab != 3) {
                "日志 (${state.logs.size}) •"
            } else {
                "日志 (${state.logs.size})"
            }
            VaneSegmentedControl(
                selected = subTab,
                options = listOf(
                    0 to "实时 (${liveSource.size})",
                    1 to "历史 (${closedHistory.size})",
                    2 to "按应用",
                    3 to logTabLabel,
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
                                text = "全断",
                                variant = VaneButtonVariant.Danger,
                                compact = true,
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
                        if (closedHistory.isNotEmpty()) {
                            VaneButton(
                                text = "清空",
                                variant = VaneButtonVariant.Danger,
                                compact = true,
                                onClick = onClearHistory,
                            )
                        }
                    }
                }
                3 -> {
                    val activeLogsSource = if (logsPaused) pausedLogsSnapshot else state.logs
                    val filteredForCopy = activeLogsSource
                        .asReversed()
                        .filter { logFilter == "all" || it.level.lowercase().startsWith(logFilter.take(4)) }
                        .filter { query.isBlank() || it.payload.contains(query, ignoreCase = true) }
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        LazyRow(Modifier.weight(1f), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(listOf("all" to "全部", "error" to "Error", "warning" to "Warn", "info" to "Info", "debug" to "Debug")) { (key, label) ->
                                FilterChipPill(label = label, active = logFilter == key) { logFilter = key }
                            }
                        }
                        FilterChipPill(
                            label = if (logsPaused) "已暂停" else "暂停",
                            active = logsPaused,
                        ) {
                            if (!logsPaused) pausedLogsSnapshot = state.logs
                            logsPaused = !logsPaused
                        }
                        if (filteredForCopy.isNotEmpty()) {
                            VaneButton(
                                text = "复制",
                                variant = VaneButtonVariant.Secondary,
                                compact = true,
                                onClick = {
                                    val text = filteredForCopy.joinToString("\n") { line ->
                                        val time = formatTimeOfDay(line.ts)
                                        if (time.isNotEmpty()) "$time ${line.render()}" else line.render()
                                    }
                                    clipboard.setText(AnnotatedString(text))
                                    onCopied("${filteredForCopy.size} 条日志")
                                },
                            )
                        }
                        if (state.logs.isNotEmpty()) {
                            VaneButton(
                                text = "清空",
                                variant = VaneButtonVariant.Danger,
                                compact = true,
                                onClick = {
                                    logsPaused = false
                                    pausedLogsSnapshot = emptyList()
                                    onClearLogs()
                                },
                            )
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
                        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 14.dp, bottom = 18.dp + LocalBottomInset.current),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        items(keyedLive, key = { it.first }) { (_, row) ->
                            ConnectionRow(row, routeNames = routeNames, onClick = { inspected = LiveInspect(row) })
                        }
                    }
                }
            }

            1 -> {
                val rows = closedHistory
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
                        title = "暂无已结束的连接历史",
                        subtitle = "活跃连接请在「实时」查看；已关闭、短连接与失败记录会保留最近 500 条",
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    val keyedHist = remember(rows) { rows.withStableKeys("hist") { "${it.id}_${it.started}" } }
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 12.dp, bottom = 18.dp + LocalBottomInset.current),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        items(keyedHist, key = { it.first }) { (_, row) ->
                            HistoryRow(row, routeNames = routeNames, onClick = { inspected = HistoryInspect(row) })
                        }
                    }
                }
            }

            2 -> {
                val appRuleMap = remember(state.settings.local.appRules) {
                    state.settings.local.appRules.associateBy { it.process.lowercase() }
                }
                val summaries = remember(liveSource, state.history, appRuleMap, installedAppMap, query) {
                    val map = linkedMapOf<String, AppTrafficSummary>()
                    val unknownKey = "__unknown__"
                    fun accumulate(proc: String, down: Long, up: Long) {
                        val trimmed = proc.trim()
                        val isUnknown = trimmed.isEmpty()
                        val key = if (isUnknown) unknownKey else trimmed
                        val prev = map[key]
                        if (prev == null) {
                            val label = if (isUnknown) {
                                "系统 / 未识别应用"
                            } else {
                                installedAppMap[trimmed]?.label?.takeIf { it.isNotBlank() } ?: trimmed
                            }
                            map[key] = AppTrafficSummary(
                                process = if (isUnknown) "" else trimmed,
                                displayName = label,
                                isUnknown = isUnknown,
                                count = 1,
                                down = down,
                                up = up,
                                assignedGroupId = if (isUnknown) null else appRuleMap[trimmed.lowercase()]?.groupId,
                            )
                        } else {
                            map[key] = prev.copy(count = prev.count + 1, down = prev.down + down, up = prev.up + up)
                        }
                    }
                    liveSource.forEach { accumulate(it.process, it.down, it.up) }
                    state.history.forEach { if (!it.active) accumulate(it.process, it.download, it.upload) }
                    map.values
                        .filter {
                            query.isBlank() ||
                                it.displayName.contains(query, ignoreCase = true) ||
                                it.process.contains(query, ignoreCase = true)
                        }
                        .sortedWith(compareBy<AppTrafficSummary> { it.isUnknown }.thenByDescending { it.down + it.up })
                }

                if (summaries.isEmpty()) {
                    VaneEmptyState(
                        icon = VaneIcons.Apps,
                        title = "暂无流量统计记录",
                        subtitle = "连接产生后可按应用查看流量并设置专属分流规则",
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 12.dp, bottom = 18.dp + LocalBottomInset.current),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        items(summaries, key = { if (it.isUnknown) "__unknown__" else it.process }) { item ->
                            VaneCard(Modifier.fillMaxWidth()) {
                                Row(
                                    Modifier
                                        .fillMaxWidth()
                                        .then(if (!item.isUnknown) Modifier.clickable { assigningApp = item.process } else Modifier)
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    VaneAppIcon(packageName = item.process, size = 30.dp)
                                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                        Text(
                                            item.displayName,
                                            style = VaneBody.copy(fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold),
                                            color = colors.text,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                        val subline = buildString {
                                            if (!item.isUnknown && item.displayName != item.process) {
                                                append(item.process)
                                                append(" · ")
                                            }
                                            append("${item.count} 次连接 · ↓ ${formatBytes(item.down)} ↑ ${formatBytes(item.up)}")
                                        }
                                        Text(
                                            subline,
                                            style = VaneTnumCaption.copy(fontSize = 10.5.sp),
                                            color = colors.textFaint,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis,
                                        )
                                    }
                                    if (item.isUnknown) {
                                        VaneBadge("系统/未归属", colors.textFaint, colors.raised)
                                    } else if (item.assignedGroupId != null) {
                                        VaneBadge(routeNames[item.assignedGroupId] ?: item.assignedGroupId, colors.accent, colors.accentSoft)
                                    } else {
                                        VaneBadge("默认规则", colors.textMuted, colors.raised)
                                    }
                                }
                            }
                        }
                    }
                }
            }

            else -> {
                val activeLogs = if (logsPaused) pausedLogsSnapshot else state.logs
                // Newest first so opening Logs immediately surfaces the latest events.
                val rows = activeLogs
                    .asReversed()
                    .filter { logFilter == "all" || it.level.lowercase().startsWith(logFilter.take(4)) }
                    .filter { query.isBlank() || it.payload.contains(query, ignoreCase = true) }

                if (rows.isEmpty()) {
                    VaneEmptyState(
                        icon = VaneIcons.Activity,
                        title = "暂无内核日志",
                        subtitle = "当前日志级别为 ${state.settings.general.logLevel.ifEmpty { "warning" }}，可在设置中调整",
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    LazyColumn(
                        Modifier.fillMaxSize(),
                        contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 12.dp, bottom = 18.dp + LocalBottomInset.current),
                    ) {
                        item(key = "logs_container_card") {
                            VaneCard(Modifier.fillMaxWidth()) {
                                Column(
                                    Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 12.dp, vertical = 8.dp),
                                    verticalArrangement = Arrangement.spacedBy(2.dp),
                                ) {
                                    rows.forEachIndexed { idx, line ->
                                        if (idx > 0) VaneRule()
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
                        VaneKeyValue("出站链路", cleanChainDisplay(conn.chain, routeNames).ifEmpty { "—" })
                        if (conn.routeGroup.isNotEmpty()) {
                            VaneKeyValue("路由组", routeNames[conn.routeGroup] ?: conn.routeGroup)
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
    val shape = RoundedCornerShape(8.dp)
    Box(
        modifier = Modifier
            .height(30.dp)
            .clip(shape)
            .background(if (active) colors.accentSoft else colors.raised, shape)
            .border(1.dp, if (active) colors.accent.copy(alpha = 0.4f) else colors.borderStrong, shape)
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            label,
            style = VaneCaption.copy(fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium),
            color = if (active) colors.accent else colors.textMuted,
            maxLines = 1,
        )
    }
}

@Composable
private fun ConnectionRow(row: Connection, routeNames: Map<String, String>, onClick: () -> Unit) {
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
                        cleanChainDisplay(row.chain, routeNames).ifEmpty { null },
                        if (row.started > 0L) formatRelativeTime(row.started) else null,
                    ).joinToString(" · "),
                    style = VaneTnumCaption,
                    color = colors.textFaint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(8.dp))
            Column(horizontalAlignment = Alignment.End) {
                Text("↓ ${formatBytes(row.down)}", style = VaneMono.copy(fontSize = 11.sp), color = colors.ok)
                Text("↑ ${formatBytes(row.up)}", style = VaneMono.copy(fontSize = 10.sp), color = colors.info)
            }
        }
    }
}

@Composable
private fun HistoryRow(row: ConnectionHistoryItem, routeNames: Map<String, String>, onClick: () -> Unit) {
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
                    if (row.error.isNotEmpty()) {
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
                        cleanChainDisplay(row.chain, routeNames).ifEmpty { null },
                        if (row.started > 0L) formatRelativeTime(row.started) else null,
                    ).joinToString(" · "),
                    style = VaneTnumCaption,
                    color = colors.textFaint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(8.dp))
            Column(horizontalAlignment = Alignment.End) {
                Text(
                    if (row.durationMs > 0) formatDurationMs(row.durationMs) else "—",
                    style = VaneTnumCaption.copy(fontSize = 11.sp, fontWeight = FontWeight.Medium),
                    color = colors.textMuted,
                )
                Text(
                    "↓ ${formatBytes(row.download)}  ↑ ${formatBytes(row.upload)}",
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
            .padding(vertical = 5.dp),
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

/** Isolated 1Hz leaf showing Diagnostics-exclusive today totals & active connections (live rate lives in TopBar). */
@Composable
private fun InspectLiveTelemetryStrip(
    tickFlow: StateFlow<VaneTickState>,
    tunnelActive: Boolean,
    diagOpen: Boolean,
    onToggleDiag: (() -> Unit)?,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()

    VaneCard(
        modifier = modifier,
        containerColor = colors.bg,
    ) {
        Row(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                Modifier.weight(1f),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Text(
                    "今日",
                    style = VaneCaption,
                    color = colors.textFaint,
                    maxLines = 1,
                )
                Text(
                    "↓ ${formatBytes(tick.counters.downToday)}",
                    style = VaneTnumLabel.copy(fontSize = 12.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.ok,
                    maxLines = 1,
                )
                Text(
                    "↑ ${formatBytes(tick.counters.upToday)}",
                    style = VaneTnumLabel.copy(fontSize = 12.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.info,
                    maxLines = 1,
                )
                Text("·", style = VaneCaption, color = colors.textFaint)
                Text(
                    "${tick.counters.activeConns} 活跃",
                    style = VaneTnumCaption,
                    color = colors.textMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (tunnelActive && tick.speed.size >= 2 && onToggleDiag == null) {
                Sparkline(
                    samples = tick.speed,
                    height = 24.dp,
                    modifier = Modifier.width(68.dp),
                )
            }
            if (onToggleDiag != null) {
                VaneButton(
                    text = if (diagOpen) "收起" else "路由检测",
                    icon = VaneIcons.Compass,
                    variant = if (diagOpen) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                    compact = true,
                    onClick = onToggleDiag,
                )
            }
        }
    }
}

/** Visual Route + DNS / Fake-IP diagnostics chain card. */
@Composable
private fun DiagnosticChainCard(
    host: String,
    ruleResult: RuleTest?,
    dnsResult: DNSQueryResult?,
    onOpenRoute: (String) -> Unit,
    onFlushCache: () -> Unit,
    onDismiss: () -> Unit,
) {
    val colors = LocalVaneColors.current
    VaneCard(
        modifier = Modifier.fillMaxWidth(),
        containerColor = colors.bg,
        borderColor = colors.accent.copy(alpha = 0.28f),
    ) {
        Column(
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(VaneIcons.Compass, contentDescription = null, tint = colors.accent, modifier = Modifier.size(14.dp))
                Text(
                    host,
                    style = VaneMono.copy(fontSize = 12.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Box(
                    Modifier
                        .size(26.dp)
                        .clip(RoundedCornerShape(6.dp))
                        .clickable(onClick = onDismiss),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(VaneIcons.Close, contentDescription = "收起诊断", tint = colors.textFaint, modifier = Modifier.size(14.dp))
                }
            }

            if (ruleResult != null) {
                VaneRule()
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text("路由", style = VaneCaption, color = colors.textFaint)
                    val routeLabel = ruleResult.groupName.ifEmpty { ruleResult.action.uppercase() }
                    Box(
                        Modifier
                            .clip(RoundedCornerShape(6.dp))
                            .background(colors.accentSoft)
                            .clickable(enabled = ruleResult.groupId.isNotEmpty()) {
                                onOpenRoute(ruleResult.groupId)
                            }
                            .padding(horizontal = 8.dp, vertical = 3.dp),
                    ) {
                        Text(
                            routeLabel,
                            style = VaneTnumLabel.copy(fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold),
                            color = colors.accent,
                            maxLines = 1,
                        )
                    }
                    if (ruleResult.outbound.isNotEmpty()) {
                        Text("→", style = VaneCaption, color = colors.textFaint)
                        Text(
                            ruleResult.outbound,
                            style = VaneTnumCaption.copy(fontWeight = FontWeight.Medium),
                            color = colors.text,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                    }
                }
                if (ruleResult.matchedRule.isNotEmpty() || ruleResult.note.isNotEmpty()) {
                    Text(
                        listOfNotNull(
                            ruleResult.matchedRule.takeIf { it.isNotEmpty() },
                            ruleResult.matchedSource.takeIf { it.isNotEmpty() },
                            ruleResult.note.takeIf { it.isNotEmpty() },
                        ).joinToString(" · "),
                        style = VaneMono.copy(fontSize = 11.sp),
                        color = colors.textMuted,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            if (dnsResult != null) {
                VaneRule()
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text("DNS", style = VaneCaption, color = colors.textFaint)
                    if (dnsResult.isFakeIp) {
                        VaneBadge("Fake-IP", colors.warn, colors.warnSoft)
                    }
                    val answersText = if (dnsResult.answers.isEmpty()) {
                        "无 A 记录 (status=${dnsResult.status})"
                    } else {
                        dnsResult.answers.take(3).joinToString(", ") { it.data }
                    }
                    Text(
                        answersText,
                        style = VaneMono.copy(fontSize = 11.sp),
                        color = colors.text,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = "清缓存",
                        variant = VaneButtonVariant.Ghost,
                        compact = true,
                        onClick = onFlushCache,
                    )
                }
            }
        }
    }
}
