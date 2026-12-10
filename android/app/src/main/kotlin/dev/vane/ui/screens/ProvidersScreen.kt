package dev.vane.ui.screens

// Providers & Routes screens for Xiaomi 18 Fold's three postures:
//   - Providers: 2-column grid on ExpandedLandscape (860x608), chained dialerProxy,
//     clipboard paste, copy URL, and useImportedRouting confirmation
//   - Routes: 2-pane ONLY on ExpandedLandscape (full-width push-detail on ExpandedPortrait 608x860),
//     single LazyColumn in RouteDetail (zero nested scroll), RegionFlags, RuleSets & AppRules

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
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
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.AppRule
import dev.vane.data.ExitProbeResult
import dev.vane.data.Node
import dev.vane.data.Provider
import dev.vane.data.Route
import dev.vane.data.RouteFilterPreview
import dev.vane.data.Rule
import dev.vane.data.RuleSetItem
import dev.vane.data.RuleTest
import dev.vane.data.ServiceItem
import dev.vane.data.VaneTickState
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.DelayBadge
import dev.vane.ui.theme.FoldLayoutMode
import dev.vane.ui.theme.LocalBottomInset
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.RegionFlag
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneButton
import dev.vane.ui.theme.VaneButtonVariant
import dev.vane.ui.theme.VaneCaption
import dev.vane.ui.theme.VaneCard
import dev.vane.ui.theme.VaneConfirmDialog
import dev.vane.ui.theme.VaneEmptyState
import dev.vane.ui.theme.VaneIconTouchButton
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneSwitch
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneRule
import dev.vane.ui.theme.VaneSearchBar
import dev.vane.ui.theme.VaneSegmentedControl
import dev.vane.ui.theme.VaneSubtitle
import dev.vane.ui.theme.VaneTextField
import dev.vane.ui.theme.VaneTnumCaption
import dev.vane.ui.theme.VaneTnumLabel
import dev.vane.ui.theme.cleanNodeDisplayName
import dev.vane.ui.theme.formatBytes
import dev.vane.ui.theme.formatExpiry
import dev.vane.ui.theme.formatMaskedHost
import dev.vane.ui.theme.middleTruncate
import dev.vane.ui.theme.resolveCountryCode
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext


private val NODE_SCHEMES = listOf(
    "vmess://", "vless://", "trojan://", "ss://", "ssr://",
    "hysteria://", "hysteria2://", "hy2://", "tuic://",
    "wireguard://", "socks5://", "http://", "https://",
)

private fun looksLikeNodes(text: String): Boolean {
    val lines = text.lines().map { it.trim() }.filter { it.isNotEmpty() }
    if (lines.isEmpty()) return false
    if (lines.size > 1) {
        return lines.all { line -> NODE_SCHEMES.any { line.lowercase().startsWith(it) } }
    }
    val only = lines[0].lowercase()
    return NODE_SCHEMES.any { it != "http://" && it != "https://" && only.startsWith(it) }
}

// --- Providers ---------------------------------------------------------------

@Composable
fun ProvidersScreen(
    state: VaneUiState,
    layoutMode: FoldLayoutMode,
    onRefreshAll: () -> Unit,
    onRefresh: (String) -> Unit,
    onToggle: (String, Boolean) -> Unit,
    onPatchDialer: (String, String) -> Unit,
    onPatchUpdateHours: (String, Int) -> Unit,
    onEdit: (String, String, String?, List<String>?, Int?, String) -> Unit,
    onUseImportedRouting: (String) -> Unit,
    onDelete: (String) -> Unit,
    onAdd: (String, String, List<String>, Int, String) -> Unit,
    onImport: (String, String, String, String) -> Unit,
    onImportError: (String) -> Unit,
    onCopied: (String) -> Unit = {},
    modifier: Modifier = Modifier,
) {
    var adding by remember { mutableStateOf(false) }
    var editingProvider by remember { mutableStateOf<Provider?>(null) }
    var confirmDelete by remember { mutableStateOf<Provider?>(null) }
    var confirmImported by remember { mutableStateOf<Provider?>(null) }
    var editingDialerFor by remember { mutableStateOf<Provider?>(null) }
    val colors = LocalVaneColors.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val clipboard = LocalClipboardManager.current
    val proxyGroups = remember(state.snapshot.routes) { state.snapshot.routes.filter { it.isProxy } }
    val refreshAllBusy = state.busy == "刷新订阅"

    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        scope.launch {
            runCatching { withContext(Dispatchers.IO) { readPickedFile(context, uri) } }
                .onSuccess { (name, content) -> onImport(name, name, content, "") }
                .onFailure { onImportError(it.message ?: "无法读取所选文件") }
        }
    }

    val totalNodes = remember(state.snapshot.providers) {
        state.snapshot.providers.filter { it.enabled }.sumOf { it.nodeCount }
    }

    Column(modifier.fillMaxSize()) {
        Row(
            Modifier
                .fillMaxWidth()
                .height(44.dp)
                .background(colors.surface)
                .padding(horizontal = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                "${state.snapshot.providers.size} 个来源 · 启用 $totalNodes 节点",
                style = VaneTnumCaption,
                color = colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            VaneButton(
                text = if (refreshAllBusy) "刷新中" else "刷新",
                icon = VaneIcons.Refresh,
                variant = VaneButtonVariant.Secondary,
                compact = true,
                enabled = state.snapshot.providers.isNotEmpty() && !refreshAllBusy,
                onClick = onRefreshAll,
            )
            VaneButton(
                text = "导入",
                icon = VaneIcons.Upload,
                variant = VaneButtonVariant.Secondary,
                compact = true,
                enabled = !refreshAllBusy,
                onClick = { picker.launch(arrayOf("*/*")) },
            )
            VaneButton(
                text = "添加",
                icon = VaneIcons.Plus,
                variant = VaneButtonVariant.Primary,
                compact = true,
                enabled = !refreshAllBusy,
                onClick = { adding = true },
            )
        }
        VaneRule()

        if (state.snapshot.providers.isEmpty()) {
            VaneEmptyState(
                icon = VaneIcons.Providers,
                title = "还没有订阅源",
                subtitle = "支持粘贴机场订阅链接、单条或多条节点链接，或导入本地配置文件",
                modifier = Modifier.fillMaxSize(),
            ) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    VaneButton(
                        text = "添加订阅",
                        icon = VaneIcons.Plus,
                        variant = VaneButtonVariant.Primary,
                        onClick = { adding = true },
                    )
                    VaneButton(
                        text = "导入文件",
                        icon = VaneIcons.Upload,
                        variant = VaneButtonVariant.Secondary,
                        onClick = { picker.launch(arrayOf("*/*")) },
                    )
                }
            }
        } else {
            val useTwoCols = layoutMode == FoldLayoutMode.ExpandedLandscape && state.snapshot.providers.size > 1
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 14.dp, bottom = 18.dp + LocalBottomInset.current),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                if (useTwoCols) {
                    val rows = state.snapshot.providers.chunked(2)
                    items(rows, key = { it.joinToString("_") { p -> p.id } }) { pair ->
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            pair.forEach { provider ->
                                Box(Modifier.weight(1f)) {
                                    ProviderCard(
                                        provider = provider,
                                        proxyGroups = proxyGroups,
                                        busy = refreshAllBusy,
                                        onRefresh = { onRefresh(provider.id) },
                                        onToggle = { onToggle(provider.id, it) },
                                        onPatchUpdateHours = { onPatchUpdateHours(provider.id, it) },
                                        onEdit = { editingProvider = provider },
                            onEditDialer = { editingDialerFor = provider },
                                        onUseImported = { confirmImported = provider },
                                        onCopyUrl = {
                                            clipboard.setText(AnnotatedString(provider.url))
                                            onCopied("订阅链接")
                                        },
                                        onDelete = { confirmDelete = provider },
                                    )
                                }
                            }
                            if (pair.size == 1) Spacer(Modifier.weight(1f))
                        }
                    }
                } else {
                    items(state.snapshot.providers, key = { it.id }) { provider ->
                        ProviderCard(
                            provider = provider,
                            proxyGroups = proxyGroups,
                            busy = refreshAllBusy,
                            onRefresh = { onRefresh(provider.id) },
                            onToggle = { onToggle(provider.id, it) },
                            onPatchUpdateHours = { onPatchUpdateHours(provider.id, it) },
                            onEdit = { editingProvider = provider },
                            onEditDialer = { editingDialerFor = provider },
                            onUseImported = { confirmImported = provider },
                            onCopyUrl = {
                                            clipboard.setText(AnnotatedString(provider.url))
                                            onCopied("订阅链接")
                                        },
                            onDelete = { confirmDelete = provider },
                        )
                    }
                }
            }
        }
    }

    if (adding) {
        AddProviderDialog(
            proxyGroups = proxyGroups,
            onDismiss = { adding = false },
            onConfirm = { name, url, links, hours, dialer ->
                adding = false
                onAdd(name, url, links, hours, dialer)
            },
        )
    }

    editingProvider?.let { target ->
        EditProviderDialog(
            provider = target,
            proxyGroups = proxyGroups,
            onDismiss = { editingProvider = null },
            onConfirm = { name, url, links, hours, dialer ->
                editingProvider = null
                onEdit(target.id, name, url, links, hours, dialer)
            },
        )
    }

    editingDialerFor?.let { target ->
        DialerProxyDialog(
            provider = target,
            proxyGroups = proxyGroups,
            onDismiss = { editingDialerFor = null },
            onSelect = { dialer ->
                editingDialerFor = null
                onPatchDialer(target.id, dialer)
            },
        )
    }

    confirmImported?.let { target ->
        VaneConfirmDialog(
            title = "采用订阅自带分流",
            message = "是否使用「${target.name}」配置中携带的规则覆盖当前分流结构？",
            confirmLabel = "确认覆盖",
            danger = false,
            onConfirm = {
                confirmImported = null
                onUseImportedRouting(target.id)
            },
            onDismiss = { confirmImported = null },
        )
    }

    confirmDelete?.let { target ->
        VaneConfirmDialog(
            title = "删除订阅源",
            message = "确定删除「${target.name}」及包含的 ${target.nodeCount} 个节点吗？",
            confirmLabel = "删除",
            onConfirm = {
                confirmDelete = null
                onDelete(target.id)
            },
            onDismiss = { confirmDelete = null },
        )
    }
}

private fun dialerLabel(dialerProxy: String, proxyGroups: List<Route>): String {
    if (dialerProxy.isBlank()) return ""
    return if (dialerProxy.startsWith("group:")) {
        val gid = dialerProxy.removePrefix("group:")
        proxyGroups.firstOrNull { it.id == gid }?.name ?: gid
    } else {
        dialerProxy.removePrefix("node:")
    }
}

private val AUTO_UPDATE_PRESETS = listOf(6, 12, 24, 72)

@Composable
private fun ProviderCard(
    provider: Provider,
    proxyGroups: List<Route>,
    busy: Boolean,
    onRefresh: () -> Unit,
    onToggle: (Boolean) -> Unit,
    onPatchUpdateHours: (Int) -> Unit,
    onEdit: () -> Unit,
    onEditDialer: () -> Unit,
    onUseImported: () -> Unit,
    onCopyUrl: () -> Unit,
    onDelete: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val chainTarget = remember(provider.dialerProxy, proxyGroups) {
        dialerLabel(provider.dialerProxy, proxyGroups)
    }
    var updateMenuOpen by remember { mutableStateOf(false) }
    var moreMenuOpen by remember { mutableStateOf(false) }
    val maskedHost = remember(provider.url) { formatMaskedHost(provider.url) }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            provider.name,
                            style = VaneSubtitle,
                            color = colors.text,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        if (provider.kind != "subscription") {
                            VaneBadge(
                                when (provider.kind) {
                                    "file" -> "文件"
                                    else -> "自建"
                                },
                                colors.textMuted,
                                colors.raised,
                            )
                        }
                        if (!provider.enabled) {
                            VaneBadge("已停用", colors.textFaint, colors.raised)
                        }
                    }
                    Spacer(Modifier.height(3.dp))
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            "${provider.nodeCount} 个节点",
                            style = VaneTnumCaption,
                            color = colors.textFaint,
                            maxLines = 1,
                        )
                        if (maskedHost.isNotEmpty()) {
                            Text("·", style = VaneCaption, color = colors.textFaint)
                            Row(
                                Modifier
                                    .clip(RoundedCornerShape(4.dp))
                                    .clickable(onClick = onCopyUrl)
                                    .padding(horizontal = 4.dp, vertical = 2.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Text(
                                    maskedHost,
                                    style = VaneMono.copy(fontSize = 11.sp),
                                    color = colors.textFaint,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f, fill = false),
                                )
                                Icon(
                                    VaneIcons.Copy,
                                    contentDescription = "复制订阅地址",
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(13.dp),
                                )
                            }
                        }
                    }
                }
                VaneSwitch(
                    checked = provider.enabled,
                    onCheckedChange = onToggle,
                    enabled = !busy,
                )
            }

            if (provider.total > 0) {
                Spacer(Modifier.height(10.dp))
                Box(
                    Modifier
                        .fillMaxWidth()
                        .height(5.dp)
                        .background(colors.raised, RoundedCornerShape(999.dp)),
                ) {
                    val barColor = when {
                        provider.quotaFraction > 0.9f -> colors.danger
                        provider.quotaFraction > 0.75f -> colors.warn
                        else -> colors.ok
                    }
                    Box(
                        Modifier
                            .fillMaxWidth(provider.quotaFraction)
                            .fillMaxHeight()
                            .background(barColor, RoundedCornerShape(999.dp)),
                    )
                }
                Spacer(Modifier.height(5.dp))
                Row {
                    Text(
                        "${formatBytes(provider.used)} / ${formatBytes(provider.total)}",
                        style = VaneTnumCaption,
                        color = colors.textMuted,
                    )
                    Spacer(Modifier.weight(1f))
                    Text(
                        formatExpiry(provider.expireAt),
                        style = VaneTnumCaption,
                        color = colors.textFaint,
                    )
                }
            }

            if (provider.lastError.isNotEmpty()) {
                Spacer(Modifier.height(8.dp))
                Text(
                    provider.lastError,
                    style = VaneCaption,
                    color = colors.danger,
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(colors.dangerSoft, RoundedCornerShape(7.dp))
                        .padding(horizontal = 9.dp, vertical = 6.dp),
                )
            }

            Spacer(Modifier.height(10.dp))
            VaneRule()
            Spacer(Modifier.height(8.dp))

            // Single-line footer: left actions inside weight(1f) cluster so trailing ⋯ stays flush-right
            Row(
                Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    Modifier.weight(1f),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                VaneButton(
                    text = "刷新",
                    icon = VaneIcons.Refresh,
                    variant = VaneButtonVariant.Secondary,
                    compact = true,
                    enabled = !busy,
                    onClick = onRefresh,
                )

                if (provider.kind == "subscription") {
                    Box {
                        val cycleText = if (provider.updateHours > 0) "每 ${provider.updateHours}h" else "手动"
                        val pillShape = RoundedCornerShape(8.dp)
                        Row(
                            Modifier
                                .height(30.dp)
                                .clip(pillShape)
                                .background(colors.raised, pillShape)
                                .border(1.dp, if (colors.isDark) colors.border else colors.borderStrong, pillShape)
                                .clickable(enabled = !busy) { updateMenuOpen = true }
                                .padding(horizontal = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp),
                        ) {
                            Text(cycleText, style = VaneTnumLabel.copy(fontSize = 11.5.sp), color = colors.text, maxLines = 1)
                            Icon(VaneIcons.ChevronDown, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(12.dp))
                        }
                        DropdownMenu(
                            expanded = updateMenuOpen,
                            onDismissRequest = { updateMenuOpen = false },
                            containerColor = colors.surface,
                        ) {
                            val presets = remember(provider.updateHours) {
                                val base = listOf(0) + AUTO_UPDATE_PRESETS
                                if (provider.updateHours in base) base else (base + provider.updateHours).sorted()
                            }
                            presets.forEach { h ->
                                DropdownMenuItem(
                                    text = {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                            Text(
                                                if (h == 0) "手动更新" else "每 $h 小时自动更新",
                                                style = VaneTnumLabel,
                                                color = if (provider.updateHours == h) colors.accent else colors.text,
                                                modifier = Modifier.weight(1f),
                                            )
                                            if (provider.updateHours == h) {
                                                Icon(VaneIcons.Check, contentDescription = null, tint = colors.accent, modifier = Modifier.size(13.dp))
                                            }
                                        }
                                    },
                                    onClick = {
                                        updateMenuOpen = false
                                        if (provider.updateHours != h) onPatchUpdateHours(h)
                                    },
                                )
                            }
                        }
                    }
                }

                if (proxyGroups.isNotEmpty()) {
                    val pillShape = RoundedCornerShape(8.dp)
                    Row(
                        Modifier
                            .weight(1f, fill = false)
                            .height(30.dp)
                            .clip(pillShape)
                            .background(if (chainTarget.isNotEmpty()) colors.accentSoft else colors.raised, pillShape)
                            .border(
                                1.dp,
                                if (chainTarget.isNotEmpty()) colors.accent.copy(alpha = 0.4f)
                                else if (colors.isDark) colors.border else colors.borderStrong,
                                pillShape,
                            )
                            .clickable(enabled = !busy, onClick = onEditDialer)
                            .padding(horizontal = 9.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Text(
                            if (chainTarget.isEmpty()) "直连" else "中转:$chainTarget",
                            style = VaneLabel.copy(fontSize = 11.5.sp),
                            color = if (chainTarget.isNotEmpty()) colors.accent else colors.text,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false),
                        )
                        Icon(
                            VaneIcons.ChevronDown,
                            contentDescription = null,
                            tint = if (chainTarget.isNotEmpty()) colors.accent else colors.textMuted,
                            modifier = Modifier.size(12.dp),
                        )
                    }
                }
                }

                Box {
                    val moreShape = RoundedCornerShape(8.dp)
                    Box(
                        Modifier
                            .size(30.dp)
                            .clip(moreShape)
                            .background(colors.raised, moreShape)
                            .border(1.dp, colors.borderStrong, moreShape)
                            .clickable(enabled = !busy) { moreMenuOpen = true },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(VaneIcons.MoreHorizontal, contentDescription = "更多操作", tint = colors.textMuted, modifier = Modifier.size(15.dp))
                    }
                    DropdownMenu(
                        expanded = moreMenuOpen,
                        onDismissRequest = { moreMenuOpen = false },
                        containerColor = colors.surface,
                    ) {
                        DropdownMenuItem(
                            leadingIcon = { Icon(VaneIcons.Edit, contentDescription = null, tint = colors.text, modifier = Modifier.size(14.dp)) },
                            text = { Text("编辑订阅源", style = VaneLabel, color = colors.text) },
                            onClick = {
                                moreMenuOpen = false
                                onEdit()
                            },
                        )
                        if (provider.url.isNotEmpty()) {
                            DropdownMenuItem(
                                leadingIcon = { Icon(VaneIcons.Copy, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(14.dp)) },
                                text = { Text("复制订阅链接", style = VaneLabel, color = colors.text) },
                                onClick = {
                                    moreMenuOpen = false
                                    onCopyUrl()
                                },
                            )
                        }
                        if (provider.hasImportedRouting) {
                            DropdownMenuItem(
                                leadingIcon = { Icon(VaneIcons.Routes, contentDescription = null, tint = colors.accent, modifier = Modifier.size(14.dp)) },
                                text = { Text("应用订阅自带路由规则", style = VaneLabel, color = colors.accent) },
                                onClick = {
                                    moreMenuOpen = false
                                    onUseImported()
                                },
                            )
                        }
                        DropdownMenuItem(
                            leadingIcon = { Icon(VaneIcons.Trash, contentDescription = null, tint = colors.danger, modifier = Modifier.size(14.dp)) },
                            text = { Text("删除订阅源", style = VaneLabel, color = colors.danger) },
                            onClick = {
                                moreMenuOpen = false
                                onDelete()
                            },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun DialerProxyDialog(
    provider: Provider,
    proxyGroups: List<Route>,
    onDismiss: () -> Unit,
    onSelect: (String) -> Unit,
) {
    val colors = LocalVaneColors.current
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
        title = { Text("设置链式中转（前置代理）", style = VaneSubtitle, color = colors.text) },
        text = {
            Column(
                Modifier.verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    "将「${provider.name}」的节点经由下列路由组中转出站（适合落地家宽/原生 IP 订阅）。",
                    style = VaneCaption,
                    color = colors.textMuted,
                )
                VaneButton(
                    text = if (provider.dialerProxy.isEmpty()) "✓ 直连（不使用前置中转）" else "直连（取消中转）",
                    variant = if (provider.dialerProxy.isEmpty()) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                    modifier = Modifier.fillMaxWidth(),
                    onClick = { onSelect("") },
                )
                proxyGroups.forEach { group ->
                    val token = "group:${group.id}"
                    val active = provider.dialerProxy == token
                    VaneButton(
                        text = (if (active) "✓ " else "") + "经由「${group.name}」中转",
                        variant = if (active) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                        modifier = Modifier.fillMaxWidth(),
                        onClick = { onSelect(token) },
                    )
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onDismiss) {
                Text("关闭", style = VaneLabel, color = colors.textMuted)
            }
        },
    )
}

@Composable
private fun AddProviderDialog(
    proxyGroups: List<Route>,
    onDismiss: () -> Unit,
    onConfirm: (String, String, List<String>, Int, String) -> Unit,
) {
    var draft by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var autoUpdate by remember { mutableStateOf(true) }
    var selectedHours by remember { mutableStateOf(24) }
    var dialerProxy by remember { mutableStateOf("") }
    val colors = LocalVaneColors.current
    val clipboard = LocalClipboardManager.current

    val isNodes = remember(draft) { looksLikeNodes(draft) }
    val lineCount = remember(draft) { draft.lines().count { it.trim().isNotEmpty() } }

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
        title = {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("添加订阅源", style = VaneSubtitle, color = colors.text, modifier = Modifier.weight(1f))
                if (draft.isNotBlank()) {
                    VaneBadge(
                        if (isNodes) "识别为 $lineCount 个节点" else "识别为订阅链接",
                        colors.accent,
                        colors.accentSoft,
                    )
                }
            }
        },
        text = {
            Column(
                Modifier.imePadding().verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    VaneButton(
                        text = "从剪贴板粘贴",
                        icon = VaneIcons.Copy,
                        variant = VaneButtonVariant.Ghost,
                        onClick = {
                            clipboard.getText()?.text?.let { clip ->
                                if (clip.isNotBlank()) draft = clip.trim()
                            }
                        },
                    )
                }
                OutlinedTextField(
                    value = draft,
                    onValueChange = { draft = it },
                    minLines = 3,
                    maxLines = 5,
                    label = { Text("订阅地址或节点链接（每行一条）", style = VaneLabel) },
                    textStyle = VaneMono.copy(fontSize = 11.sp),
                    modifier = Modifier.fillMaxWidth(),
                )
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    singleLine = true,
                    label = { Text("名称（可选）", style = VaneLabel) },
                    textStyle = VaneMono,
                    modifier = Modifier.fillMaxWidth(),
                )
                if (!isNodes) {
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text("自动更新订阅", style = VaneLabel, color = colors.text)
                            Text(
                                if (autoUpdate) "每 $selectedHours 小时后台刷新" else "仅手动刷新",
                                style = VaneCaption,
                                color = colors.textFaint,
                            )
                        }
                        VaneSwitch(
                            checked = autoUpdate,
                            onCheckedChange = { autoUpdate = it },
                        )
                    }
                    if (autoUpdate) {
                        LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(AUTO_UPDATE_PRESETS, key = { it }) { h ->
                                val active = selectedHours == h
                                VaneButton(
                                    text = "每 ${h}h",
                                    variant = if (active) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                    onClick = { selectedHours = h },
                                )
                            }
                        }
                    }
                }
                if (proxyGroups.isNotEmpty()) {
                    Text("可选：前置链式中转组", style = VaneCaption, color = colors.textMuted)
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        item {
                            val active = dialerProxy.isEmpty()
                            VaneButton(
                                text = "直连（无中转）",
                                variant = if (active) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                onClick = { dialerProxy = "" },
                            )
                        }
                        items(proxyGroups, key = { it.id }) { g ->
                            val token = "group:${g.id}"
                            val active = dialerProxy == token
                            VaneButton(
                                text = g.name,
                                variant = if (active) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                onClick = { dialerProxy = if (active) "" else token },
                            )
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(
                enabled = draft.isNotBlank(),
                onClick = {
                    val trimmed = draft.trim()
                    val label = name.trim().ifEmpty { if (isNodes) "自建节点" else "新订阅" }
                    if (isNodes) {
                        val links = trimmed.lines().map { it.trim() }.filter { it.isNotEmpty() }
                        onConfirm(label, "", links, 0, dialerProxy)
                    } else {
                        onConfirm(label, trimmed, emptyList(), if (autoUpdate) selectedHours else 0, dialerProxy)
                    }
                },
            ) {
                Text("添加", style = VaneLabel.copy(fontWeight = FontWeight.SemiBold), color = colors.accent)
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("取消", style = VaneLabel, color = colors.textMuted) }
        },
    )
}

@Composable
private fun EditProviderDialog(
    provider: Provider,
    proxyGroups: List<Route>,
    onDismiss: () -> Unit,
    onConfirm: (String, String?, List<String>?, Int?, String) -> Unit,
) {
    val isSubscription = provider.kind == "subscription"
    val isInline = provider.kind == "inline"
    var name by remember(provider.id) { mutableStateOf(provider.name) }
    var url by remember(provider.id) { mutableStateOf(provider.url) }
    var linksText by remember(provider.id) { mutableStateOf(provider.links.joinToString("\n")) }
    var autoUpdate by remember(provider.id) { mutableStateOf(provider.updateHours > 0) }
    var selectedHours by remember(provider.id) {
        mutableStateOf(if (provider.updateHours > 0) provider.updateHours else 24)
    }
    var dialerProxy by remember(provider.id) { mutableStateOf(provider.dialerProxy) }
    val colors = LocalVaneColors.current
    val clipboard = LocalClipboardManager.current

    val parsedLinks = remember(linksText) {
        linksText.lines().map { it.trim() }.filter { it.isNotEmpty() }
    }
    val valid = name.isNotBlank() &&
        (!isSubscription || url.isNotBlank()) &&
        (!isInline || parsedLinks.isNotEmpty())
    val urlChanged = isSubscription && url.trim() != provider.url

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
        title = { Text("编辑订阅源", style = VaneSubtitle, color = colors.text) },
        text = {
            Column(
                Modifier.imePadding().verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                VaneTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = "名称",
                    placeholder = "订阅源名称",
                    mono = false,
                    modifier = Modifier.fillMaxWidth(),
                )
                if (isSubscription) {
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Row(
                            Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text("订阅链接", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
                            VaneButton(
                                text = "粘贴",
                                icon = VaneIcons.Copy,
                                variant = VaneButtonVariant.Ghost,
                                compact = true,
                                onClick = {
                                    clipboard.getText()?.text?.let { clip ->
                                        if (clip.isNotBlank()) url = clip.trim()
                                    }
                                },
                            )
                        }
                        VaneTextField(
                            value = url,
                            onValueChange = { url = it },
                            placeholder = "https://...",
                            supportingText = if (urlChanged) "修改链接后保存将自动重新拉取节点" else "",
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text("自动更新订阅", style = VaneLabel, color = colors.text)
                            Text(
                                if (autoUpdate) "每 $selectedHours 小时后台刷新" else "仅手动刷新",
                                style = VaneCaption,
                                color = colors.textFaint,
                            )
                        }
                        VaneSwitch(
                            checked = autoUpdate,
                            onCheckedChange = { autoUpdate = it },
                        )
                    }
                    if (autoUpdate) {
                        LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            items(AUTO_UPDATE_PRESETS, key = { it }) { h ->
                                val active = selectedHours == h
                                VaneButton(
                                    text = "每 ${h}h",
                                    variant = if (active) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                    compact = true,
                                    onClick = { selectedHours = h },
                                )
                            }
                        }
                    }
                } else if (isInline) {
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Row(
                            Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text("节点链接（每行一条）", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
                            VaneButton(
                                text = "粘贴",
                                icon = VaneIcons.Copy,
                                variant = VaneButtonVariant.Ghost,
                                compact = true,
                                onClick = {
                                    clipboard.getText()?.text?.let { clip ->
                                        if (clip.isNotBlank()) linksText = clip.trim()
                                    }
                                },
                            )
                        }
                        OutlinedTextField(
                            value = linksText,
                            onValueChange = { linksText = it },
                            minLines = 3,
                            maxLines = 6,
                            textStyle = VaneMono.copy(fontSize = 11.sp),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
                if (proxyGroups.isNotEmpty()) {
                    Text("前置链式中转组", style = VaneLabel, color = colors.textMuted)
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        item {
                            val active = dialerProxy.isEmpty()
                            VaneButton(
                                text = "直连（无中转）",
                                variant = if (active) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                compact = true,
                                onClick = { dialerProxy = "" },
                            )
                        }
                        items(proxyGroups, key = { it.id }) { g ->
                            val token = "group:${g.id}"
                            val active = dialerProxy == token
                            VaneButton(
                                text = g.name,
                                variant = if (active) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                                compact = true,
                                onClick = { dialerProxy = if (active) "" else token },
                            )
                        }
                    }
                }
            }
        },
        confirmButton = {
            TextButton(
                enabled = valid,
                onClick = {
                    onConfirm(
                        name.trim(),
                        if (isSubscription) url.trim() else null,
                        if (isInline) parsedLinks else null,
                        if (isSubscription) (if (autoUpdate) selectedHours else 0) else null,
                        dialerProxy,
                    )
                },
            ) {
                Text(
                    if (urlChanged) "保存并拉取" else "保存",
                    style = VaneLabel.copy(fontWeight = FontWeight.SemiBold),
                    color = if (valid) colors.accent else colors.textFaint,
                )
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) { Text("取消", style = VaneLabel, color = colors.textMuted) }
        },
    )
}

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
