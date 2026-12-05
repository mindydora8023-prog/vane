package dev.vane.ui.screens

// Providers and Routes.
//
// These are the two pages where the list-detail split earns itself: a phone held unfolded has
// 608 or 860dp across, and a node list next to the group that owns it is one glance instead of
// three back-taps. On the outer screen they fall back to push-detail, which is the only thing
// 425dp can honestly do.

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.Node
import dev.vane.data.Provider
import dev.vane.data.Route
import dev.vane.data.Rule
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneCard
import dev.vane.ui.theme.VaneKeyValue
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneRule
import dev.vane.ui.theme.formatBytes
import dev.vane.ui.theme.formatDelay
import dev.vane.ui.theme.formatExpiry

// --- Providers ---------------------------------------------------------------

@Composable
fun ProvidersScreen(
    state: VaneUiState,
    onRefreshAll: () -> Unit,
    onRefresh: (String) -> Unit,
    onToggle: (String, Boolean) -> Unit,
    onDelete: (String) -> Unit,
    onAdd: (String, String, List<String>, Int) -> Unit,
    onImport: (String, String, String) -> Unit,
    onImportError: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    var adding by remember { mutableStateOf(false) }
    val colors = LocalVaneColors.current
    val context = LocalContext.current

    // SAF OpenDocument: the URI is read once here and never persisted; only the
    // file's text reaches the core, which validates it and stages it privately.
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        runCatching { readPickedFile(context, uri) }
            .onSuccess { (name, content) -> onImport(name, name, content) }
            .onFailure { onImportError(it.message ?: "无法读取所选文件") }
    }

    Column(modifier.fillMaxSize()) {
        Row(
            Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                "${state.snapshot.providers.size} 个订阅",
                style = VaneLabel,
                color = colors.textMuted,
            )
            Spacer(Modifier.weight(1f))
            Text(
                "全部刷新",
                style = VaneLabel,
                color = colors.accent,
                modifier = Modifier.clickable(onClick = onRefreshAll).padding(horizontal = 8.dp, vertical = 4.dp),
            )
            Spacer(Modifier.width(4.dp))
            Text(
                "导入文件",
                style = VaneLabel,
                color = colors.accent,
                modifier = Modifier.clickable { picker.launch(arrayOf("*/*")) }.padding(horizontal = 8.dp, vertical = 4.dp),
            )
            Spacer(Modifier.width(4.dp))
            Text(
                "添加",
                style = VaneLabel,
                color = colors.accent,
                modifier = Modifier.clickable { adding = true }.padding(horizontal = 8.dp, vertical = 4.dp),
            )
        }
        VaneRule()

        if (state.snapshot.providers.isEmpty()) {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                Text("还没有订阅", style = VaneMono, color = colors.textFaint)
            }
        } else {
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = androidx.compose.foundation.layout.PaddingValues(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                items(state.snapshot.providers, key = { it.id }) { provider ->
                    ProviderCard(
                        provider = provider,
                        onRefresh = { onRefresh(provider.id) },
                        onToggle = { onToggle(provider.id, it) },
                        onDelete = { onDelete(provider.id) },
                    )
                }
            }
        }
    }

    if (adding) {
        AddProviderDialog(
            onDismiss = { adding = false },
            onConfirm = { name, url, links, hours ->
                adding = false
                onAdd(name, url, links, hours)
            },
        )
    }
}

@Composable
private fun ProviderCard(
    provider: Provider,
    onRefresh: () -> Unit,
    onToggle: (Boolean) -> Unit,
    onDelete: () -> Unit,
) {
    val colors = LocalVaneColors.current
    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(12.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    provider.name,
                    style = VaneBody.copy(fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                    modifier = Modifier.weight(1f),
                    maxLines = 1,
                )
                Switch(
                    checked = provider.enabled,
                    onCheckedChange = onToggle,
                    colors = SwitchDefaults.colors(
                        checkedThumbColor = colors.bg,
                        checkedTrackColor = colors.ok,
                        uncheckedThumbColor = colors.textFaint,
                        uncheckedTrackColor = colors.raised,
                    ),
                    modifier = Modifier,
                )
            }
            Spacer(Modifier.height(4.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    "${provider.kind} · ${provider.nodeCount} 节点",
                    style = VaneMono.copy(fontSize = 10.sp),
                    color = colors.textFaint,
                )
                if (provider.updateHours > 0) {
                    Spacer(Modifier.width(8.dp))
                    Text(
                        "每 ${provider.updateHours}h",
                        style = VaneMono.copy(fontSize = 10.sp),
                        color = colors.textFaint,
                    )
                }
            }

            // The quota bar, only when the server reported a total: a bar drawn for an
            // unknown quota would be a progress the user could not act on.
            if (provider.total > 0) {
                Spacer(Modifier.height(8.dp))
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(4.dp)
                        .background(colors.raised, RoundedCornerShape(2.dp)),
                ) {
                    Box(
                        Modifier
                            .fillMaxWidth(provider.quotaFraction)
                            .fillMaxHeight()
                            .background(
                                if (provider.quotaFraction > 0.9f) colors.danger else colors.accent,
                                RoundedCornerShape(2.dp),
                            ),
                    )
                }
                Spacer(Modifier.height(4.dp))
                Row {
                    Text(
                        "${formatBytes(provider.used)} / ${formatBytes(provider.total)}",
                        style = VaneMono.copy(fontSize = 10.sp),
                        color = colors.textMuted,
                    )
                    Spacer(Modifier.weight(1f))
                    Text(
                        formatExpiry(provider.expireAt),
                        style = VaneMono.copy(fontSize = 10.sp),
                        color = colors.textFaint,
                    )
                }
            }

            if (provider.lastError.isNotEmpty()) {
                Spacer(Modifier.height(6.dp))
                Text(provider.lastError, style = VaneLabel, color = colors.danger)
            }

            Spacer(Modifier.height(8.dp))
            VaneRule()
            Spacer(Modifier.height(6.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    "刷新",
                    style = VaneLabel,
                    color = colors.accent,
                    modifier = Modifier.clickable(onClick = onRefresh).padding(vertical = 3.dp),
                )
                Spacer(Modifier.weight(1f))
                Text(
                    "删除",
                    style = VaneLabel,
                    color = colors.danger,
                    modifier = Modifier.clickable(onClick = onDelete).padding(vertical = 3.dp),
                )
            }
        }
    }
}

@Composable
private fun AddProviderDialog(
    onDismiss: () -> Unit,
    onConfirm: (String, String, List<String>, Int) -> Unit,
) {
    var name by remember { mutableStateOf("") }
    var url by remember { mutableStateOf("") }
    var links by remember { mutableStateOf("") }
    var hours by remember { mutableStateOf("0") }
    val colors = LocalVaneColors.current

    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("添加订阅", style = VaneBody, color = colors.text) },
        text = {
            Column(Modifier.imePadding(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    singleLine = true,
                    label = { Text("名称", style = VaneLabel) },
                    textStyle = VaneMono,
                )
                OutlinedTextField(
                    value = url,
                    onValueChange = { url = it },
                    singleLine = true,
                    label = { Text("订阅地址（http/https）", style = VaneLabel) },
                    textStyle = VaneMono,
                )
                OutlinedTextField(
                    value = links,
                    onValueChange = { links = it },
                    label = { Text("或粘贴节点链接，每行一个", style = VaneLabel) },
                    textStyle = VaneMono,
                )
                OutlinedTextField(
                    value = hours,
                    onValueChange = { hours = it.filter { ch -> ch.isDigit() } },
                    singleLine = true,
                    label = { Text("自动刷新间隔（小时，0 为手动）", style = VaneLabel) },
                    textStyle = VaneMono,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                )
            }
        },
        confirmButton = {
            TextButton(
                onClick = {
                    val list = links.split('\n').map { it.trim() }.filter { it.isNotEmpty() }
                    onConfirm(name.trim(), url.trim(), list, hours.toIntOrNull() ?: 0)
                },
            ) { Text("保存", color = colors.accent) }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("取消", color = colors.textMuted) }
        },
        containerColor = colors.surface,
    )
}

// --- Routes ------------------------------------------------------------------

/**
 * The route groups, and the selected one's detail.
 *
 * On an expanded screen this is two columns: the list at 240dp and the detail filling the
 * rest, which on the 860dp landscape screen is 620dp of detail - enough for a node list with
 * delays beside the rules. On the outer screen it is one column with a back bar, because two
 * columns at 425dp would be two cramped columns.
 */
@Composable
fun RoutesScreen(
    state: VaneUiState,
    expanded: Boolean,
    onOpen: (String?) -> Unit,
    onSelectNode: (String, String) -> Unit,
    onSetPolicy: (String, String) -> Unit,
    onSetLock: (String, Boolean) -> Unit,
    onProbeSpeed: (String) -> Unit,
    onProbeExit: (String) -> Unit,
    onAddRule: (String, String) -> Unit,
    onDeleteRule: (String, String) -> Unit,
    onTestAddress: (String, (dev.vane.data.RuleTest?) -> Unit) -> Unit,
    onPreviewFilter: (String, String, List<String>, String, String, Boolean, List<String>, (dev.vane.data.RouteFilterPreview?) -> Unit) -> Unit,
    onSetFilters: (String, String, List<String>, String, String, Boolean, List<String>) -> Unit,
    modifier: Modifier = Modifier,
) {
    val selected = state.snapshot.routes.firstOrNull { it.id == state.selectedRouteId }

    if (expanded) {
        Row(modifier.fillMaxSize()) {
            RouteList(
                routes = state.snapshot.routes,
                selectedId = state.selectedRouteId,
                onOpen = onOpen,
                modifier = Modifier.width(240.dp).fillMaxHeight(),
            )
            Box(Modifier.width(1.dp).fillMaxHeight().background(LocalVaneColors.current.border))
            if (selected == null) {
                Box(Modifier.weight(1f).fillMaxHeight(), contentAlignment = Alignment.Center) {
                    Text("选择一个路由组", style = VaneMono, color = LocalVaneColors.current.textFaint)
                }
            } else {
                RouteDetail(
                    route = selected,
                    tunnelActive = state.tunnelActive,
                    onSelectNode = onSelectNode,
                    onSetPolicy = onSetPolicy,
                    onSetLock = onSetLock,
                    onProbeSpeed = onProbeSpeed,
                    onProbeExit = onProbeExit,
                    onAddRule = onAddRule,
                    onDeleteRule = onDeleteRule,
                    onTestAddress = onTestAddress,
                    onPreviewFilter = onPreviewFilter,
                    onSetFilters = onSetFilters,
                    modifier = Modifier.weight(1f).fillMaxHeight(),
                )
            }
        }
    } else if (selected == null) {
        RouteList(
            routes = state.snapshot.routes,
            selectedId = null,
            onOpen = onOpen,
            modifier = modifier.fillMaxSize(),
        )
    } else {
        RouteDetail(
            route = selected,
            tunnelActive = state.tunnelActive,
            onSelectNode = onSelectNode,
            onSetPolicy = onSetPolicy,
            onSetLock = onSetLock,
            onProbeSpeed = onProbeSpeed,
            onProbeExit = onProbeExit,
            onAddRule = onAddRule,
            onDeleteRule = onDeleteRule,
            onTestAddress = onTestAddress,
            onPreviewFilter = onPreviewFilter,
            onSetFilters = onSetFilters,
            onBack = { onOpen(null) },
            modifier = modifier.fillMaxSize(),
        )
    }
}

@Composable
private fun RouteList(
    routes: List<Route>,
    selectedId: String?,
    onOpen: (String?) -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    LazyColumn(modifier, contentPadding = androidx.compose.foundation.layout.PaddingValues(8.dp)) {
        items(routes, key = { it.id }) { route ->
            val active = route.id == selectedId
            Column(
                Modifier
                    .fillMaxWidth()
                    .background(
                        if (active) colors.accentSoft else Color.Transparent,
                        RoundedCornerShape(4.dp),
                    )
                    .clickable { onOpen(route.id) }
                    .padding(horizontal = 9.dp, vertical = 7.dp),
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(route.name, style = VaneBody, color = colors.text, maxLines = 1, modifier = Modifier.weight(1f))
                    if (route.isProxy) {
                        Text(
                            formatDelay(route.currentDelay),
                            style = VaneMono.copy(fontSize = 10.sp),
                            color = if (route.currentDelay > 0) colors.ok else colors.textFaint,
                        )
                    }
                }
                Text(
                    "${route.action.uppercase()} · ${route.ruleCount} 条规则" +
                        if (route.failedNodes > 0) " · ${route.failedNodes} 个失败" else "",
                    style = VaneMono.copy(fontSize = 10.sp),
                    color = if (route.failedNodes > 0) colors.warn else colors.textFaint,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
private fun RouteDetail(
    route: Route,
    tunnelActive: Boolean,
    onSelectNode: (String, String) -> Unit,
    onSetPolicy: (String, String) -> Unit,
    onSetLock: (String, Boolean) -> Unit,
    onProbeSpeed: (String) -> Unit,
    onProbeExit: (String) -> Unit,
    onAddRule: (String, String) -> Unit,
    onDeleteRule: (String, String) -> Unit,
    onTestAddress: (String, (dev.vane.data.RuleTest?) -> Unit) -> Unit,
    onPreviewFilter: (String, String, List<String>, String, String, Boolean, List<String>, (dev.vane.data.RouteFilterPreview?) -> Unit) -> Unit,
    onSetFilters: (String, String, List<String>, String, String, Boolean, List<String>) -> Unit,
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
) {
    val colors = LocalVaneColors.current
    var newRule by remember(route.id) { mutableStateOf("") }
    var testHost by remember(route.id) { mutableStateOf("") }
    var testResult by remember(route.id) { mutableStateOf<dev.vane.data.RuleTest?>(null) }

    Column(modifier) {
        if (onBack != null) {
            Row(
                Modifier.fillMaxWidth().clickable(onClick = onBack).padding(horizontal = 12.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("←", style = VaneMono, color = colors.accent)
                Spacer(Modifier.width(6.dp))
                Text("路由组", style = VaneLabel, color = colors.accent)
            }
            VaneRule()
        }

        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(route.name, style = VaneBody.copy(fontWeight = FontWeight.SemiBold, fontSize = 15.sp), color = colors.text)
            VaneKeyValue("动作", route.action.uppercase())
            VaneKeyValue("策略", route.policy.ifEmpty { "—" })
            VaneKeyValue("规则数", "${route.ruleCount}")
            VaneKeyValue("出站", route.outbound.ifEmpty { "—" })

            if (route.isProxy) {
                // Policy: auto, fallback, or a fixed node. The lock is explained rather than
                // disabled, because a lock that cannot be kept is exactly what the UI must not
                // claim silently.
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    listOf("auto" to "自动", "fallback" to "回退").forEach { (value, label) ->
                        val active = route.policy == value
                        Text(
                            label,
                            style = VaneLabel,
                            color = if (active) colors.accent else colors.textMuted,
                            modifier = Modifier
                                .background(
                                    if (active) colors.accentSoft else colors.raised,
                                    RoundedCornerShape(3.dp),
                                )
                                .clickable { onSetPolicy(route.id, value) }
                                .padding(horizontal = 9.dp, vertical = 4.dp),
                        )
                    }
                    Spacer(Modifier.weight(1f))
                    Text(
                        "测速",
                        style = VaneLabel,
                        color = colors.accent,
                        modifier = Modifier
                            .clickable { onProbeSpeed(route.id) }
                            .padding(horizontal = 8.dp, vertical = 4.dp),
                    )
                }

                VaneRule()
                NodeSelectionEditor(route = route, onPreviewFilter = onPreviewFilter, onSetFilters = onSetFilters)
                VaneRule()

                if (route.nodes.isNotEmpty()) {
                    Text("节点", style = VaneLabel, color = colors.textFaint)
                    route.nodes.forEach { node ->
                        NodeRow(
                            node = node,
                            onSelect = { onSelectNode(route.id, node.name) },
                            onProbeExit = { onProbeExit(node.name) },
                        )
                    }
                } else {
                    Text("这个组没有可用节点", style = VaneMono, color = colors.warn)
                }

                VaneRule()
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("出口锁定", style = VaneBody, color = colors.text)
                        Text(
                            if (route.lockEffective) {
                                "TUN / VPN 下可强制执行，流量不会回落直连。"
                            } else {
                                route.lockWarning.ifEmpty {
                                    "接管未生效时锁定不会拦截任何流量。"
                                }
                            },
                            style = VaneMono.copy(fontSize = 10.sp),
                            color = if (route.lockEffective) colors.ok else colors.warn,
                        )
                    }
                    Switch(
                        checked = route.locked,
                        onCheckedChange = { onSetLock(route.id, it) },
                        colors = SwitchDefaults.colors(
                            checkedThumbColor = colors.bg,
                            checkedTrackColor = colors.warn,
                            uncheckedThumbColor = colors.textFaint,
                            uncheckedTrackColor = colors.raised,
                        ),
                    )
                }
            }

            VaneRule()

            Text("规则测试", style = VaneLabel, color = colors.textFaint)
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(
                    value = testHost,
                    onValueChange = { testHost = it },
                    singleLine = true,
                    placeholder = { Text("example.com", style = VaneMono, color = colors.textFaint) },
                    textStyle = VaneMono,
                    modifier = Modifier.weight(1f),
                )
                TextButton(onClick = { onTestAddress(testHost.trim()) { testResult = it } }) {
                    Text("测试", color = colors.accent, style = VaneLabel)
                }
            }
            testResult?.let { result ->
                Column(
                    Modifier
                        .fillMaxWidth()
                        .background(colors.raised, RoundedCornerShape(4.dp))
                        .padding(8.dp),
                ) {
                    Text(
                        "${result.host} → ${result.groupName.ifEmpty { result.action }}",
                        style = VaneMono,
                        color = colors.text,
                    )
                    if (result.matchedRule.isNotEmpty()) {
                        Text(result.matchedRule, style = VaneMono.copy(fontSize = 10.sp), color = colors.textFaint)
                    }
                    if (result.note.isNotEmpty()) {
                        Text(result.note, style = VaneMono.copy(fontSize = 10.sp), color = colors.warn)
                    }
                }
            }

            VaneRule()

            Text("规则（${route.rules.size}）", style = VaneLabel, color = colors.textFaint)
            route.rules.forEach { rule -> RuleRow(rule, onDelete = { onDeleteRule(route.id, rule.id) }) }

            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(
                    value = newRule,
                    onValueChange = { newRule = it },
                    singleLine = true,
                    placeholder = {
                        Text("DOMAIN-SUFFIX,example.com", style = VaneMono.copy(fontSize = 10.sp), color = colors.textFaint)
                    },
                    textStyle = VaneMono.copy(fontSize = 11.sp),
                    modifier = Modifier.weight(1f),
                )
                TextButton(
                    onClick = {
                        val text = newRule.trim()
                        if (text.isNotEmpty()) {
                            onAddRule(route.id, text)
                            newRule = ""
                        }
                    },
                ) { Text("添加", color = colors.accent, style = VaneLabel) }
            }

            if (!tunnelActive) {
                Text(
                    "隧道未开启：节点与规则的选择已保存，开启 VPN 后生效。",
                    style = VaneMono.copy(fontSize = 10.sp),
                    color = colors.textFaint,
                )
            }
            Spacer(Modifier.height(8.dp))
        }
    }
}

@Composable
private fun NodeSelectionEditor(
    route: Route,
    onPreviewFilter: (String, String, List<String>, String, String, Boolean, List<String>, (dev.vane.data.RouteFilterPreview?) -> Unit) -> Unit,
    onSetFilters: (String, String, List<String>, String, String, Boolean, List<String>) -> Unit,
) {
    val colors = LocalVaneColors.current
    var mode by remember(route.id) { mutableStateOf(route.selectionMode.ifEmpty { "all" }) }
    var selected by remember(route.id) { mutableStateOf(route.selectedNodes) }
    var search by remember(route.id) { mutableStateOf("") }
    var advanced by remember(route.id) { mutableStateOf(false) }
    var include by remember(route.id) { mutableStateOf(route.includeFilter) }
    var exclude by remember(route.id) { mutableStateOf(route.excludeFilter) }
    var regex by remember(route.id) { mutableStateOf(route.filterRegex) }
    var providers by remember(route.id) { mutableStateOf(route.providerFilter.joinToString(", ")) }
    var preview by remember(route.id) { mutableStateOf<dev.vane.data.RouteFilterPreview?>(null) }

    val pool = route.poolNodes
    val poolNames = pool.map { it.name }.toSet()
    val stale = selected.filter { it !in poolNames }
    val providerList = providers.split(',', '，', ' ', '\t').map { it.trim() }.filter { it.isNotEmpty() }
    val filtered = if (search.isBlank()) pool else pool.filter { it.name.contains(search.trim(), ignoreCase = true) }
    val validSelected = selected.filter { it in poolNames }
    val includeEmpty = mode == "include" && validSelected.isEmpty()
    val hasNarrowing = mode != "all" || include.trim().isNotEmpty() || exclude.trim().isNotEmpty()
    val zeroHit = preview?.let { it.known && it.total > 0 && it.matched == 0 } == true
    val blocked = includeEmpty || (zeroHit && hasNarrowing)

    LaunchedEffect(route.id, mode, selected, include, exclude, regex, providers) {
        kotlinx.coroutines.delay(300)
        onPreviewFilter(route.id, mode, selected, include, exclude, regex, providerList) { preview = it }
    }

    Text("节点选择（勾选式）", style = VaneLabel, color = colors.textFaint)
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        listOf("all" to "全部节点", "include" to "只选", "exclude" to "排除").forEach { (value, label) ->
            val active = mode == value
            Text(
                label,
                style = VaneLabel,
                color = if (active) colors.accent else colors.textMuted,
                modifier = Modifier
                    .background(if (active) colors.accentSoft else colors.raised, RoundedCornerShape(3.dp))
                    .clickable { mode = value }
                    .padding(horizontal = 9.dp, vertical = 4.dp),
            )
        }
    }

    if (mode != "all") {
        OutlinedTextField(
            value = search,
            onValueChange = { search = it },
            singleLine = true,
            placeholder = { Text("搜索节点名（仅过滤列表）", style = VaneMono.copy(fontSize = 10.sp), color = colors.textFaint) },
            textStyle = VaneMono.copy(fontSize = 11.sp),
            modifier = Modifier.fillMaxWidth(),
        )
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("全选当前", style = VaneLabel, color = colors.accent, modifier = Modifier.clickable {
                selected = (selected + filtered.map { it.name }).distinct()
            }.padding(vertical = 3.dp))
            Text("反选当前", style = VaneLabel, color = colors.accent, modifier = Modifier.clickable {
                val set = selected.toMutableSet()
                filtered.forEach { node -> if (!set.add(node.name)) set.remove(node.name) }
                selected = set.toList()
            }.padding(vertical = 3.dp))
            if (stale.isNotEmpty()) {
                Text("清理失效(${stale.size})", style = VaneLabel, color = colors.danger, modifier = Modifier.clickable {
                    selected = selected.filter { it in poolNames }
                }.padding(vertical = 3.dp))
            }
            Spacer(Modifier.weight(1f))
            Text("共${pool.size} · 显示${filtered.size}", style = VaneMono.copy(fontSize = 9.sp), color = colors.textFaint)
        }

        if (pool.isEmpty()) {
            Text("引擎尚未上报节点，稍后刷新", style = VaneMono.copy(fontSize = 10.sp), color = colors.textFaint)
        } else {
            stale.forEach { name ->
                NodeCheckRow(name = name, checked = true, stale = true, delay = 0, onToggle = {
                    selected = selected.filter { it != name }
                })
            }
            filtered.forEach { node ->
                NodeCheckRow(
                    name = node.name,
                    checked = node.name in selected,
                    stale = false,
                    delay = node.delay,
                    onToggle = {
                        selected = if (node.name in selected) selected - node.name else selected + node.name
                    },
                )
            }
        }
    }

    val current = preview
    val status = when {
        current == null -> "勾选后实时预览命中节点"
        current.error.isNotEmpty() -> "规则无效：${current.error}"
        !current.known -> "引擎尚未上报节点，暂无法预览"
        else -> "命中 ${current.matched} / ${current.total} 个节点" +
            (if (current.missing.isNotEmpty()) " · 失效 ${current.missing.size}" else "") +
            (if (blocked) (if (includeEmpty) " · 只选0个禁止保存" else " · 命中0禁止保存") else "")
    }
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            status,
            style = VaneMono.copy(fontSize = 10.sp),
            color = if (blocked || current?.error?.isNotEmpty() == true) colors.danger else colors.textMuted,
            modifier = Modifier.weight(1f),
        )
        Text(if (advanced) "收起高级" else "高级匹配", style = VaneLabel, color = colors.accent, modifier = Modifier.clickable { advanced = !advanced }.padding(horizontal = 6.dp))
        TextButton(enabled = !blocked, onClick = { onSetFilters(route.id, mode, selected, include, exclude, regex, providerList) }) {
            Text(if (blocked) "禁止保存" else "保存", color = if (blocked) colors.textFaint else colors.accent, style = VaneLabel)
        }
    }

    if (advanced) {
        VaneRule()
        Text("高级匹配（关键词/正则），在勾选结果之上进一步收窄", style = VaneMono.copy(fontSize = 9.sp), color = colors.textFaint)
        OutlinedTextField(value = include, onValueChange = { include = it }, singleLine = true, label = { Text("只选关键词（空格/逗号）", style = VaneLabel) }, textStyle = VaneMono.copy(fontSize = 11.sp), modifier = Modifier.fillMaxWidth())
        OutlinedTextField(value = exclude, onValueChange = { exclude = it }, singleLine = true, label = { Text("排除关键词", style = VaneLabel) }, textStyle = VaneMono.copy(fontSize = 11.sp), modifier = Modifier.fillMaxWidth())
        Row(verticalAlignment = Alignment.CenterVertically) {
            OutlinedTextField(value = providers, onValueChange = { providers = it }, singleLine = true, label = { Text("限定来源 Provider（可空=全部）", style = VaneLabel) }, textStyle = VaneMono.copy(fontSize = 11.sp), modifier = Modifier.weight(1f))
            Spacer(Modifier.width(8.dp))
            Text(
                if (regex) "正则:开" else "关键词",
                style = VaneLabel,
                color = if (regex) colors.accent else colors.textMuted,
                modifier = Modifier
                    .background(if (regex) colors.accentSoft else colors.raised, RoundedCornerShape(3.dp))
                    .clickable { regex = !regex }
                    .padding(horizontal = 8.dp, vertical = 4.dp),
            )
        }
    }
}

@Composable
private fun NodeCheckRow(name: String, checked: Boolean, stale: Boolean, delay: Int, onToggle: () -> Unit) {
    val colors = LocalVaneColors.current
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onToggle).padding(vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Checkbox(checked = checked, onCheckedChange = { onToggle() })
        Text(
            name,
            style = VaneMono.copy(fontSize = 11.sp),
            color = if (stale) colors.textFaint else colors.text,
            maxLines = 1,
            modifier = Modifier.weight(1f),
        )
        if (stale) {
            VaneBadge("已失效", colors.warn, colors.warnSoft)
        } else if (delay > 0) {
            Text(formatDelay(delay), style = VaneMono.copy(fontSize = 9.sp), color = colors.ok)
        }
    }
}

@Composable
private fun NodeRow(node: Node, onSelect: () -> Unit, onProbeExit: () -> Unit) {
    val colors = LocalVaneColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .background(
                if (node.selected) colors.accentSoft else Color.Transparent,
                RoundedCornerShape(3.dp),
            )
            .clickable(onClick = onSelect)
            .padding(horizontal = 8.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier.size(5.dp).background(
                when {
                    node.selected -> colors.accent
                    node.failed -> colors.danger
                    node.delay > 0 -> colors.ok
                    else -> colors.textFaint
                },
                CircleShape,
            ),
        )
        Spacer(Modifier.width(7.dp))
        Column(Modifier.weight(1f)) {
            Text(node.name, style = VaneMono.copy(fontSize = 11.sp), color = colors.text, maxLines = 1)
            if (node.exitCountry.isNotEmpty() || node.exitColo.isNotEmpty()) {
                Text(
                    listOf(node.exitCountry, node.exitColo).filter { it.isNotEmpty() }.joinToString(" · "),
                    style = VaneMono.copy(fontSize = 9.sp),
                    color = colors.textFaint,
                    maxLines = 1,
                )
            }
        }
        // A 403 is not a failure: it is the site refusing this exit, which is a fact the
        // user needs to see rather than a red row to guess at.
        if (node.refused) {
            VaneBadge("403 拒绝", colors.warn, colors.warnSoft)
            Spacer(Modifier.width(6.dp))
        }
        Text(
            formatDelay(node.delay),
            style = VaneMono.copy(fontSize = 10.sp),
            color = when {
                node.refused -> colors.warn
                node.delay > 0 -> colors.ok
                else -> colors.textFaint
            },
        )
        Text(
            "↵",
            style = VaneMono.copy(fontSize = 10.sp),
            color = colors.textFaint,
            modifier = Modifier.clickable(onClick = onProbeExit).padding(start = 8.dp),
        )
    }
}

/**
 * Reads a picked document once and returns its display name and UTF-8 text.
 *
 * The content:// URI is not kept: it is read inside this call and released, so no
 * permission grant outlives the pick and the app's private providers directory is
 * the only place the content ends up. Fails loudly rather than importing an empty
 * or oversize file.
 */
private fun readPickedFile(context: Context, uri: Uri): Pair<String, String> {
    val resolver = context.contentResolver
    var name = "imported.yaml"
    resolver.query(uri, null, null, null, null)?.use { cursor ->
        val index = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
        if (index >= 0 && cursor.moveToFirst()) {
            cursor.getString(index)?.takeIf { it.isNotBlank() }?.let { name = it }
        }
    }
    val bytes = resolver.openInputStream(uri)?.use { it.readBytes() }
        ?: throw IllegalArgumentException("无法打开所选文件")
    if (bytes.isEmpty()) throw IllegalArgumentException("文件为空")
    if (bytes.size > (1 shl 20)) throw IllegalArgumentException("文件超过 1 MB 上限")
    return name to String(bytes, Charsets.UTF_8)
}

@Composable
private fun RuleRow(rule: Rule, onDelete: () -> Unit) {
    val colors = LocalVaneColors.current
    Row(Modifier.fillMaxWidth().padding(vertical = 3.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(
                rule.text,
                style = VaneMono.copy(fontSize = 10.sp),
                color = if (rule.disabled) colors.textFaint else colors.text,
                maxLines = 1,
            )
            if (rule.shadowedReason.isNotEmpty()) {
                Text(
                    rule.shadowedReason,
                    style = VaneMono.copy(fontSize = 9.sp),
                    color = colors.warn,
                    maxLines = 1,
                )
            }
        }
        Text(
            "×",
            style = VaneMono,
            color = colors.textFaint,
            modifier = Modifier.clickable(onClick = onDelete).padding(horizontal = 8.dp),
        )
    }
}
