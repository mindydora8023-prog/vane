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

// --- Routes ------------------------------------------------------------------

@Composable
fun RoutesScreen(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    layoutMode: FoldLayoutMode,
    onOpen: (String?) -> Unit,
    onOpenProxyGroup: (String) -> Unit,
    onReorder: (List<String>) -> Unit,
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
    modifier: Modifier = Modifier,
) {
    val twoPane = layoutMode == FoldLayoutMode.ExpandedLandscape
    val selected = state.snapshot.routes.firstOrNull { it.id == state.selectedRouteId }
        ?: if (twoPane) state.snapshot.routes.firstOrNull() else null

    val onMoveRoute: (Int, Int) -> Unit = { from, to ->
        val ids = state.snapshot.routes.map { it.id }.toMutableList()
        if (from in ids.indices && to in ids.indices) {
            val moved = ids.removeAt(from)
            ids.add(to, moved)
            onReorder(ids)
        }
    }

    if (twoPane) {
        Row(modifier.fillMaxSize()) {
            RouteList(
                routes = state.snapshot.routes,
                tickFlow = tickFlow,
                exitProbes = state.exitProbes,
                selectedId = selected?.id,
                compactPane = true,
                onOpen = onOpen,
                onMove = onMoveRoute,
                modifier = Modifier.width(260.dp).fillMaxHeight(),
            )
            Box(Modifier.width(1.dp).fillMaxHeight().background(LocalVaneColors.current.border))
            if (selected == null) {
                VaneEmptyState(
                    icon = VaneIcons.Routes,
                    title = "选择一个路由组",
                    modifier = Modifier.weight(1f).fillMaxHeight(),
                )
            } else {
                RouteDetail(
                    route = selected,
                    tickFlow = tickFlow,
                    appRules = state.settings.local.appRules.filter { it.groupId == selected.id },
                    exitProbes = state.exitProbes,
                    tunnelActive = state.tunnelActive,
                    onOpenProxyGroup = { onOpenProxyGroup(selected.id) },
                    onSetPolicy = onSetPolicy,
                    onSetLock = onSetLock,
                    onSetRejectDrop = onSetRejectDrop,
                    onSetServices = onSetServices,
                    serviceCatalog = state.snapshot.serviceCatalog,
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
                    modifier = Modifier.weight(1f).fillMaxHeight(),
                )
            }
        }
    } else if (selected == null) {
        RouteList(
            routes = state.snapshot.routes,
            tickFlow = tickFlow,
            exitProbes = state.exitProbes,
            selectedId = null,
            compactPane = false,
            onOpen = onOpen,
            onMove = onMoveRoute,
            modifier = modifier.fillMaxSize(),
        )
    } else {
        RouteDetail(
            route = selected,
            tickFlow = tickFlow,
            appRules = state.settings.local.appRules.filter { it.groupId == selected.id },
            exitProbes = state.exitProbes,
            tunnelActive = state.tunnelActive,
            onOpenProxyGroup = { onOpenProxyGroup(selected.id) },
            onSetPolicy = onSetPolicy,
            onSetLock = onSetLock,
            onSetRejectDrop = onSetRejectDrop,
            onSetServices = onSetServices,
            serviceCatalog = state.snapshot.serviceCatalog,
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
            onBack = { onOpen(null) },
            modifier = modifier.fillMaxSize(),
        )
    }
}

@Composable
private fun RouteList(
    routes: List<Route>,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    selectedId: String?,
    compactPane: Boolean = false,
    onOpen: (String?) -> Unit,
    onMove: (Int, Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    LazyColumn(
        modifier,
        contentPadding = PaddingValues(10.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        itemsIndexed(routes, key = { _, r -> r.id }) { index, route ->
            RouteListRow(
                route = route,
                index = index,
                lastIndex = routes.lastIndex,
                active = route.id == selectedId,
                compactPane = compactPane,
                tickFlow = tickFlow,
                exitProbes = exitProbes,
                onOpen = { onOpen(route.id) },
                onMove = onMove,
            )
        }
    }
}

/** Leaf tick subscriber for a single route group row so the list never recomposes wholesale at 1Hz. */
@Composable
private fun RouteListRow(
    route: Route,
    index: Int,
    lastIndex: Int,
    active: Boolean,
    compactPane: Boolean,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    onOpen: () -> Unit,
    onMove: (Int, Int) -> Unit,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val shape = RoundedCornerShape(10.dp)
    val live = tick.routeNodes[route.id]
    val liveNode = live?.node?.takeIf { it.isNotEmpty() } ?: route.currentNode
    val liveDelay = live?.delay ?: route.currentDelay
    val currentObj = route.nodes.firstOrNull { it.name == liveNode || (liveNode.isEmpty() && it.selected) }
    val eff = currentObj?.let { effectiveExitOf(it, exitProbes) }
    val flagCode = eff?.flagCode ?: if (liveNode.isNotEmpty()) resolveCountryCode(liveNode, "") else ""
    val policyText = when (route.policy) {
        "auto" -> "自动优选"
        "fallback" -> "故障转移"
        "fixed" -> "固定节点"
        else -> route.policy
    }

    Row(
        Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(if (active) colors.accentSoft else colors.surface, shape)
            .border(1.dp, if (active) colors.accent.copy(alpha = 0.4f) else colors.border, shape)
            .clickable(onClick = onOpen)
            .padding(horizontal = 12.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.width(20.dp), contentAlignment = Alignment.Center) {
            if (route.isProxy && flagCode.isNotEmpty()) {
                RegionFlag(code = flagCode, width = 18.dp)
            } else if (route.action == "reject") {
                Icon(VaneIcons.Ban, contentDescription = null, tint = colors.danger, modifier = Modifier.size(15.dp))
            } else {
                Icon(VaneIcons.ArrowUpRight, contentDescription = null, tint = colors.textMuted, modifier = Modifier.size(15.dp))
            }
        }
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                Text(
                    route.name,
                    style = VaneBody.copy(fontSize = 14.sp, fontWeight = FontWeight.SemiBold),
                    color = if (active) colors.accent else colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (route.isProxy && !compactPane) {
                    Text(
                        policyText,
                        style = VaneCaption.copy(fontSize = 10.5.sp, fontWeight = FontWeight.Medium),
                        color = colors.textMuted,
                        maxLines = 1,
                        modifier = Modifier
                            .background(colors.raised, RoundedCornerShape(6.dp))
                            .padding(horizontal = 6.dp, vertical = 2.dp),
                    )
                }
            }
            Text(
                if (route.isProxy) {
                    val nodeText = cleanNodeDisplayName(liveNode.ifEmpty { "未选择节点" })
                    if (compactPane) nodeText else "$nodeText · ${route.ruleCount} 规则"
                } else {
                    "${route.ruleCount} 规则"
                },
                style = VaneTnumCaption.copy(fontSize = 11.5.sp),
                color = if (route.isProxy && liveNode.isNotEmpty()) colors.textMuted else colors.textFaint,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (route.isProxy) {
            Spacer(Modifier.width(8.dp))
            Box(
                Modifier.widthIn(min = if (compactPane) 52.dp else 66.dp),
                contentAlignment = Alignment.CenterEnd,
            ) {
                DelayBadge(delay = liveDelay, large = !compactPane)
            }
        }
        Spacer(Modifier.width(10.dp))
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Box(
                Modifier
                    .clip(CircleShape)
                    .clickable(enabled = index > 0) { onMove(index, index - 1) }
                    .padding(3.dp),
            ) {
                Icon(
                    VaneIcons.ArrowUp,
                    contentDescription = "上移",
                    tint = if (index > 0) colors.textMuted else colors.borderStrong,
                    modifier = Modifier.size(13.dp),
                )
            }
            Box(
                Modifier
                    .clip(CircleShape)
                    .clickable(enabled = index < lastIndex) { onMove(index, index + 1) }
                    .padding(3.dp),
            ) {
                Icon(
                    VaneIcons.ArrowDown,
                    contentDescription = "下移",
                    tint = if (index < lastIndex) colors.textMuted else colors.borderStrong,
                    modifier = Modifier.size(13.dp),
                )
            }
        }
    }
}

/** Leaf tick subscriber for RouteDetail's top header row so rules & forms never recompose at 1Hz. */
@Composable
private fun RouteDetailHeaderLiveRow(
    route: Route,
    tickFlow: StateFlow<VaneTickState>,
    exitProbes: Map<String, ExitProbeResult>,
    onOpenProxyGroup: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val live = tick.routeNodes[route.id]
    val liveNode = live?.node?.takeIf { it.isNotEmpty() } ?: route.currentNode
    val liveDelay = live?.delay ?: route.currentDelay
    val currentObj = route.nodes.firstOrNull { it.name == liveNode || (liveNode.isEmpty() && it.selected) }
    val currentEff = currentObj?.let { effectiveExitOf(it, exitProbes) }
    val headerFlag = currentEff?.flagCode ?: if (liveNode.isNotEmpty()) resolveCountryCode(liveNode, "") else ""

    Row(verticalAlignment = Alignment.CenterVertically) {
        if (route.isProxy && headerFlag.isNotEmpty()) {
            RegionFlag(code = headerFlag, width = 20.dp)
            Spacer(Modifier.width(9.dp))
        }
        Column(Modifier.weight(1f)) {
            Text(route.name, style = VaneSubtitle, color = colors.text)
            Text(
                if (route.isProxy) {
                    cleanNodeDisplayName(liveNode.ifEmpty { "未选择节点" })
                } else {
                    route.outbound.ifEmpty { route.action }
                },
                style = if (route.isProxy) VaneTnumCaption.copy(fontSize = 11.5.sp) else VaneMono.copy(fontSize = 11.sp),
                color = colors.textMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        if (route.isProxy) {
            val exitShape = RoundedCornerShape(8.dp)
            Row(
                Modifier
                    .height(30.dp)
                    .clip(exitShape)
                    .background(colors.raised, exitShape)
                    .border(1.dp, if (colors.isDark) colors.border else colors.borderStrong, exitShape)
                    .clickable(onClick = onOpenProxyGroup)
                    .padding(horizontal = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp),
            ) {
                DelayBadge(liveDelay)
                Box(Modifier.width(1.dp).height(12.dp).background(colors.borderStrong))
                Text("切节点", style = VaneCaption.copy(fontWeight = FontWeight.Medium), color = colors.accent)
                Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.accent, modifier = Modifier.size(13.dp))
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun RouteDetail(
    route: Route,
    serviceCatalog: List<ServiceItem>,
    tickFlow: StateFlow<VaneTickState>,
    appRules: List<AppRule>,
    exitProbes: Map<String, ExitProbeResult>,
    tunnelActive: Boolean,
    onOpenProxyGroup: () -> Unit,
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
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
) {
    val colors = LocalVaneColors.current
    var subTab by remember(route.id) { mutableStateOf(0) } // 0: rules, 1: node pool

    var newRule by remember(route.id) { mutableStateOf("") }
    var newRuleDrop by remember(route.id) { mutableStateOf(false) }
    var newAppProc by remember(route.id) { mutableStateOf("") }
    var testHost by remember(route.id) { mutableStateOf("") }
    var testResult by remember(route.id) { mutableStateOf<RuleTest?>(null) }
    var addingRuleSet by remember { mutableStateOf(false) }
    val ruleFocusRequester = remember { FocusRequester() }

    // Hoisted NodeSelectionEditor state synced to live route updates
    var poolMode by remember(route.id, route.selectionMode) {
        mutableStateOf(route.selectionMode.ifEmpty { "all" })
    }
    var poolSelected by remember(route.id, route.selectedNodes) {
        mutableStateOf(route.selectedNodes)
    }
    var poolSearch by remember(route.id) { mutableStateOf("") }
    var poolAdvanced by remember(route.id) { mutableStateOf(false) }
    var poolInclude by remember(route.id, route.includeFilter) { mutableStateOf(route.includeFilter) }
    var poolExclude by remember(route.id, route.excludeFilter) { mutableStateOf(route.excludeFilter) }
    var poolRegex by remember(route.id, route.filterRegex) { mutableStateOf(route.filterRegex) }
    var poolProviders by remember(route.id, route.providerFilter) {
        mutableStateOf(route.providerFilter.joinToString(", "))
    }
    var poolPreview by remember(route.id) { mutableStateOf<RouteFilterPreview?>(null) }
    var poolPreviewLoading by remember(route.id) { mutableStateOf(false) }

    val poolProviderList = remember(poolProviders) {
        poolProviders.split(',', '，', ' ', '\t').map { it.trim() }.filter { it.isNotEmpty() }
    }

    LaunchedEffect(route.id, subTab, poolMode, poolSelected, poolInclude, poolExclude, poolRegex, poolProviders) {
        if (subTab != 1 || !route.isProxy) {
            poolPreviewLoading = false
            return@LaunchedEffect
        }
        poolPreviewLoading = true
        delay(300)
        onPreviewFilter(
            route.id,
            poolMode,
            poolSelected,
            poolInclude,
            poolExclude,
            poolRegex,
            poolProviderList,
        ) {
            poolPreview = it
            poolPreviewLoading = false
        }
    }

    if (onBack != null) {
        BackHandler(onBack = onBack)
    }

    Column(modifier) {
        if (onBack != null) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .background(colors.surface)
                    .clickable(onClick = onBack)
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(VaneIcons.ArrowBack, contentDescription = "返回", tint = colors.accent, modifier = Modifier.size(16.dp))
                Spacer(Modifier.width(8.dp))
                Text("全部路由组", style = VaneLabel, color = colors.accent)
            }
            VaneRule()
        }

        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = 14.dp, end = 14.dp, top = 14.dp, bottom = 18.dp + LocalBottomInset.current),
            verticalArrangement = Arrangement.spacedBy(11.dp),
        ) {
            item(key = "header_${route.id}") {
                VaneCard(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        RouteDetailHeaderLiveRow(
                            route = route,
                            tickFlow = tickFlow,
                            exitProbes = exitProbes,
                            onOpenProxyGroup = onOpenProxyGroup,
                        )

                        if (route.isProxy) {
                            VaneSegmentedControl(
                                selected = route.policy,
                                options = listOf("auto" to "自动优选", "fallback" to "故障转移", "fixed" to "固定节点"),
                                onSelect = { onSetPolicy(route.id, it) },
                                modifier = Modifier.fillMaxWidth(),
                            )

                            val lockDesc = when {
                                !route.locked -> "开启后仅允许经当前策略组代理，断开时不回落直连"
                                route.lockEffective -> "VPN 下强制执行，不会回落直连"
                                else -> route.lockWarning.ifEmpty { "未接管时锁定不拦截流量" }
                            }
                            val lockDescColor = when {
                                !route.locked -> colors.textFaint
                                route.lockEffective -> colors.ok
                                else -> colors.warn
                            }
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                Column(Modifier.weight(1f)) {
                                    Text("出口锁定", style = VaneLabel, color = colors.text)
                                    Text(
                                        lockDesc,
                                        style = VaneCaption,
                                        color = lockDescColor,
                                    )
                                }
                                VaneSwitch(
                                    checked = route.locked,
                                    onCheckedChange = { onSetLock(route.id, it) },
                                )
                            }
                        } else if (route.action == "reject") {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                Column(Modifier.weight(1f)) {
                                    Text("整组静音丢弃（REJECT-DROP）", style = VaneLabel, color = colors.text)
                                    Text(
                                        "适合拦截 UDP/QUIC 或防疯狂重试；普通网页 TCP 广告保持 REJECT 可避免浏览器等超时。",
                                        style = VaneCaption,
                                        color = colors.textFaint,
                                    )
                                }
                                VaneSwitch(
                                    checked = route.rejectDrop,
                                    onCheckedChange = { onSetRejectDrop(route.id, it) },
                                )
                            }
                        }
                    }
                }
            }

            if (route.isProxy) {
                item(key = "subtabs_${route.id}") {
                    VaneSegmentedControl(
                        selected = subTab,
                        options = listOf(0 to "规则 (${route.rules.size})", 1 to "节点池 (${route.nodes.size})"),
                        onSelect = { subTab = it },
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }

            if (subTab == 1 && route.isProxy) {
                nodeSelectionItems(
                    route = route,
                    mode = poolMode,
                    onModeChange = { poolMode = it },
                    selected = poolSelected,
                    onSelectedChange = { poolSelected = it },
                    search = poolSearch,
                    onSearchChange = { poolSearch = it },
                    advanced = poolAdvanced,
                    onToggleAdvanced = { poolAdvanced = !poolAdvanced },
                    include = poolInclude,
                    onIncludeChange = { poolInclude = it },
                    exclude = poolExclude,
                    onExcludeChange = { poolExclude = it },
                    regex = poolRegex,
                    onToggleRegex = { poolRegex = !poolRegex },
                    providers = poolProviders,
                    onProvidersChange = { poolProviders = it },
                    providerList = poolProviderList,
                    preview = poolPreview,
                    previewLoading = poolPreviewLoading,
                    exitProbes = exitProbes,
                    onSetFilters = onSetFilters,
                )
            }

            if (subTab == 0 || !route.isProxy) {
                item(key = "rule_tester") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text("分流诊断测试", style = VaneLabel, color = colors.textMuted)
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                VaneTextField(
                                    value = testHost,
                                    onValueChange = { testHost = it },
                                    placeholder = "example.com",
                                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                                    keyboardActions = KeyboardActions(
                                        onDone = { if (testHost.isNotBlank()) onTestAddress(testHost.trim()) { testResult = it } },
                                    ),
                                    modifier = Modifier.weight(1f),
                                )
                                VaneButton(
                                    text = "测试",
                                    variant = VaneButtonVariant.Primary,
                                    enabled = testHost.isNotBlank(),
                                    onClick = { onTestAddress(testHost.trim()) { testResult = it } },
                                )
                            }
                            testResult?.let { result ->
                                Column(
                                    Modifier
                                        .fillMaxWidth()
                                        .background(colors.bg, RoundedCornerShape(8.dp))
                                        .border(1.dp, colors.border, RoundedCornerShape(8.dp))
                                        .padding(10.dp),
                                ) {
                                    Text("${result.host} → ${result.groupName.ifEmpty { result.action }}", style = VaneMono, color = colors.text)
                                    if (result.matchedRule.isNotEmpty()) {
                                        Text(result.matchedRule, style = VaneCaption, color = colors.textFaint)
                                    }
                                    if (result.note.isNotEmpty()) {
                                        Text(result.note, style = VaneCaption, color = colors.warn)
                                    }
                                }
                            }
                        }
                    }
                }

                if (route.id != "default" && (serviceCatalog.isNotEmpty() || route.services.isNotEmpty())) {
                    item(key = "services_${route.id}") {
                        var editingServices by remember(route.id) { mutableStateOf(false) }
                        VaneCard(Modifier.fillMaxWidth()) {
                            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Text(
                                        "内置服务规则集 (${route.services.size})",
                                        style = VaneLabel,
                                        color = colors.textMuted,
                                        modifier = Modifier.weight(1f),
                                    )
                                    if (serviceCatalog.isNotEmpty()) {
                                        val btnShape = RoundedCornerShape(8.dp)
                                        Box(
                                            modifier = Modifier
                                                .height(30.dp)
                                                .clip(btnShape)
                                                .background(colors.raised, btnShape)
                                                .border(1.dp, colors.borderStrong, btnShape)
                                                .clickable { editingServices = !editingServices }
                                                .padding(horizontal = 10.dp),
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            Text(
                                                if (editingServices) "完成" else "编辑",
                                                style = VaneCaption,
                                                color = colors.text,
                                            )
                                        }
                                    }
                                }
                                if (!editingServices) {
                                    if (route.services.isEmpty()) {
                                        Text("未绑定内置服务", style = VaneCaption, color = colors.textFaint)
                                    } else {
                                        LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                            items(route.services, key = { it.id }) { svc ->
                                                VaneBadge(svc.name.ifEmpty { svc.id }, colors.textMuted, colors.raised)
                                            }
                                        }
                                    }
                                } else {
                                    val selectedIds = route.services.map { it.id }.toSet()
                                    FlowRow(
                                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                                        verticalArrangement = Arrangement.spacedBy(6.dp),
                                    ) {
                                        serviceCatalog.forEach { svc ->
                                            val active = svc.id in selectedIds
                                            val chipShape = RoundedCornerShape(8.dp)
                                            Box(
                                                modifier = Modifier
                                                    .height(30.dp)
                                                    .clip(chipShape)
                                                    .background(
                                                        if (active) colors.accentSoft else colors.raised,
                                                        chipShape,
                                                    )
                                                    .border(
                                                        1.dp,
                                                        if (active) colors.accent else colors.borderStrong,
                                                        chipShape,
                                                    )
                                                    .clickable {
                                                        val next = selectedIds.toMutableSet()
                                                        if (active) next.remove(svc.id) else next.add(svc.id)
                                                        val ordered = serviceCatalog.map { it.id }.filter { it in next }
                                                        onSetServices(route.id, ordered)
                                                    }
                                                    .padding(horizontal = 10.dp),
                                                contentAlignment = Alignment.Center,
                                            ) {
                                                Text(
                                                    text = if (active) "✓ ${svc.name.ifEmpty { svc.id }}" else svc.name.ifEmpty { svc.id },
                                                    style = VaneCaption,
                                                    color = if (active) colors.accent else colors.textMuted,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                item(key = "custom_rules_${route.id}") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text("自定义规则（${route.rules.size}）", style = VaneLabel, color = colors.textMuted)
                            if (route.rules.isEmpty()) {
                                Text("还没有自定义规则", style = VaneCaption, color = colors.textFaint)
                            } else {
                                route.rules.forEachIndexed { idx, rule ->
                                    RuleRow(
                                        rule = rule,
                                        isRejectGroup = route.action == "reject",
                                        groupRejectDrop = route.rejectDrop,
                                        onToggleDrop = { onSetRuleDrop(route.id, rule.id, !rule.drop) },
                                        onDelete = { onDeleteRule(route.id, rule.id) },
                                    )
                                    if (idx < route.rules.lastIndex) VaneRule()
                                }
                            }

                            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                listOf("DOMAIN-SUFFIX,", "DOMAIN,", "IP-CIDR,").forEach { prefix ->
                                    val shape = RoundedCornerShape(6.dp)
                                    Text(
                                        prefix.removeSuffix(","),
                                        style = VaneMono.copy(fontSize = 10.sp),
                                        color = colors.textMuted,
                                        modifier = Modifier
                                            .clip(shape)
                                            .background(colors.raised, shape)
                                            .border(1.dp, colors.border, shape)
                                            .clickable {
                                                newRule = prefix
                                                ruleFocusRequester.requestFocus()
                                            }
                                            .padding(horizontal = 7.dp, vertical = 4.dp),
                                    )
                                }
                            }

                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                VaneTextField(
                                    value = newRule,
                                    onValueChange = { newRule = it },
                                    placeholder = "DOMAIN-SUFFIX,example.com",
                                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                                    keyboardActions = KeyboardActions(
                                        onDone = {
                                            val text = newRule.trim()
                                            if (text.isNotEmpty()) {
                                                onAddRule(route.id, text, route.action == "reject" && newRuleDrop)
                                                newRule = ""
                                            }
                                        },
                                    ),
                                    modifier = Modifier.weight(1f).focusRequester(ruleFocusRequester),
                                )
                                VaneButton(
                                    text = "添加",
                                    icon = VaneIcons.Plus,
                                    variant = VaneButtonVariant.Primary,
                                    enabled = newRule.isNotBlank(),
                                    onClick = {
                                        val text = newRule.trim()
                                        if (text.isNotEmpty()) {
                                            onAddRule(route.id, text, route.action == "reject" && newRuleDrop)
                                            newRule = ""
                                        }
                                    },
                                )
                            }
                            if (route.action == "reject") {
                                Row(
                                    Modifier.clickable { newRuleDrop = !newRuleDrop },
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Checkbox(
                                        checked = newRuleDrop,
                                        onCheckedChange = { newRuleDrop = it },
                                        colors = CheckboxDefaults.colors(checkedColor = colors.warn),
                                    )
                                    Text("新规则静音丢弃（REJECT-DROP）", style = VaneCaption, color = colors.textMuted)
                                }
                            }
                        }
                    }
                }

                item(key = "rulesets_${route.id}") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Text("外部规则集 (${route.ruleSets.size})", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
                                VaneButton(
                                    text = "添加",
                                    icon = VaneIcons.Plus,
                                    variant = VaneButtonVariant.Secondary,
                                    onClick = { addingRuleSet = true },
                                )
                            }
                            if (route.ruleSets.isEmpty()) {
                                Text("暂无外部远程规则集", style = VaneCaption, color = colors.textFaint)
                            } else {
                                route.ruleSets.forEachIndexed { idx, rs ->
                                    RuleSetRow(
                                        rs = rs,
                                        onRefresh = { onRefreshRuleSet(rs.id) },
                                        onDelete = { onDeleteRuleSet(rs.id) },
                                    )
                                    if (idx < route.ruleSets.lastIndex) VaneRule()
                                }
                            }
                        }
                    }
                }

                item(key = "apprules_${route.id}") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Text("本机应用分流 (${appRules.size})", style = VaneLabel, color = colors.textMuted)
                            if (appRules.isEmpty()) {
                                Text("暂无关联到「${route.name}」的进程名规则", style = VaneCaption, color = colors.textFaint)
                            } else {
                                appRules.forEachIndexed { idx, ar ->
                                    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                                        Text(ar.process, style = VaneMono.copy(fontSize = 11.5.sp), color = colors.text, modifier = Modifier.weight(1f))
                                        Box(
                                            Modifier.clip(CircleShape).clickable { onDeleteAppRule(ar.process) }.padding(6.dp),
                                        ) {
                                            Icon(VaneIcons.Trash, contentDescription = "移除", tint = colors.textFaint, modifier = Modifier.size(14.dp))
                                        }
                                    }
                                    if (idx < appRules.lastIndex) VaneRule()
                                }
                            }
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                VaneTextField(
                                    value = newAppProc,
                                    onValueChange = { newAppProc = it },
                                    placeholder = "com.example.app",
                                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                                    keyboardActions = KeyboardActions(
                                        onDone = {
                                            val proc = newAppProc.trim()
                                            if (proc.isNotEmpty()) {
                                                onAddAppRule(route.id, proc)
                                                newAppProc = ""
                                            }
                                        },
                                    ),
                                    modifier = Modifier.weight(1f),
                                )
                                VaneButton(
                                    text = "添加",
                                    icon = VaneIcons.Plus,
                                    variant = VaneButtonVariant.Secondary,
                                    enabled = newAppProc.isNotBlank(),
                                    onClick = {
                                        val proc = newAppProc.trim()
                                        if (proc.isNotEmpty()) {
                                            onAddAppRule(route.id, proc)
                                            newAppProc = ""
                                        }
                                    },
                                )
                            }
                        }
                    }
                }
            }

            if (!tunnelActive) {
                item(key = "offline_note") {
                    Text(
                        "隧道未开启：当前修改已保存，开启 VPN 后自动生效。",
                        style = VaneCaption,
                        color = colors.textFaint,
                    )
                }
            }
        }
    }

    if (addingRuleSet) {
        AddRuleSetDialog(
            onDismiss = { addingRuleSet = false },
            onConfirm = { rsName, rsUrl ->
                addingRuleSet = false
                onAddRuleSet(rsName, route.id, rsUrl)
            },
        )
    }
}

private fun LazyListScope.nodeSelectionItems(
    route: Route,
    mode: String,
    onModeChange: (String) -> Unit,
    selected: List<String>,
    onSelectedChange: (List<String>) -> Unit,
    search: String,
    onSearchChange: (String) -> Unit,
    advanced: Boolean,
    onToggleAdvanced: () -> Unit,
    include: String,
    onIncludeChange: (String) -> Unit,
    exclude: String,
    onExcludeChange: (String) -> Unit,
    regex: Boolean,
    onToggleRegex: () -> Unit,
    providers: String,
    onProvidersChange: (String) -> Unit,
    providerList: List<String>,
    preview: RouteFilterPreview?,
    previewLoading: Boolean,
    exitProbes: Map<String, ExitProbeResult>,
    onSetFilters: (String, String, List<String>, String, String, Boolean, List<String>) -> Unit,
) {
    val pool = route.poolNodes
    val poolNames = pool.map { it.name }.toSet()
    val stale = selected.filter { it !in poolNames }
    val filtered = if (search.isBlank()) pool else pool.filter { it.name.contains(search.trim(), ignoreCase = true) }
    val validSelected = selected.filter { it in poolNames }
    val includeEmpty = mode == "include" && validSelected.isEmpty()
    val hasNarrowing = mode != "all" || include.trim().isNotEmpty() || exclude.trim().isNotEmpty()
    val zeroHit = preview?.let { it.known && it.total > 0 && it.matched == 0 } == true
    val blocked = includeEmpty || previewLoading || (preview?.error?.isNotEmpty() == true) || (zeroHit && hasNarrowing)

    item(key = "pool_controls") {
        val colors = LocalVaneColors.current
        VaneCard(Modifier.fillMaxWidth()) {
            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("节点池筛选（勾选式）", style = VaneLabel, color = colors.textMuted)
                VaneSegmentedControl(
                    selected = mode,
                    options = listOf("all" to "全部节点", "include" to "只选", "exclude" to "排除"),
                    onSelect = onModeChange,
                    modifier = Modifier.fillMaxWidth(),
                )
                if (mode != "all") {
                    VaneSearchBar(
                        value = search,
                        onValueChange = onSearchChange,
                        placeholder = "搜索节点名…",
                    )
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        VaneButton(
                            text = "全选当前",
                            variant = VaneButtonVariant.Secondary,
                            onClick = { onSelectedChange((selected + filtered.map { it.name }).distinct()) },
                        )
                        VaneButton(
                            text = "反选",
                            variant = VaneButtonVariant.Secondary,
                            onClick = {
                                val set = selected.toMutableSet()
                                filtered.forEach { node -> if (!set.add(node.name)) set.remove(node.name) }
                                onSelectedChange(set.toList())
                            },
                        )
                        if (stale.isNotEmpty()) {
                            VaneButton(
                                text = "清失效(${stale.size})",
                                variant = VaneButtonVariant.Danger,
                                onClick = { onSelectedChange(selected.filter { it in poolNames }) },
                            )
                        }
                        Spacer(Modifier.weight(1f))
                        Text("${filtered.size}/${pool.size}", style = VaneMono.copy(fontSize = 10.sp), color = colors.textFaint)
                    }
                }
            }
        }
    }

    if (mode != "all") {
        if (pool.isEmpty()) {
            item(key = "pool_empty") {
                val colors = LocalVaneColors.current
                Text("引擎尚未上报节点，稍后刷新", style = VaneCaption, color = colors.textFaint)
            }
        } else {
            val keyedStale = stale.withStableKeys("stale") { it }
            items(keyedStale, key = { it.first }) { (_, name) ->
                NodeCheckRowCard(
                    name = name,
                    exitCountry = "",
                    exitProbes = exitProbes,
                    checked = true,
                    stale = true,
                    delay = 0,
                    onToggle = { onSelectedChange(selected.filter { it != name }) },
                )
            }
            val keyedPool = filtered.withStableKeys("pool") { it.name }
            items(keyedPool, key = { it.first }) { (_, node) ->
                NodeCheckRowCard(
                    name = node.name,
                    exitCountry = node.exitCountry,
                    exitProbes = exitProbes,
                    checked = node.name in selected,
                    stale = false,
                    delay = node.delay,
                    onToggle = {
                        onSelectedChange(if (node.name in selected) selected - node.name else selected + node.name)
                    },
                )
            }
        }
    }

    item(key = "pool_footer") {
        val colors = LocalVaneColors.current
        VaneCard(Modifier.fillMaxWidth()) {
            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                val current = preview
                val status = when {
                    previewLoading -> "正在计算命中节点…"
                    current == null -> "实时预览命中节点"
                    current.error.isNotEmpty() -> "规则无效：${current.error}"
                    !current.known -> "暂无法预览"
                    else -> "命中 ${current.matched} / ${current.total} 个节点" +
                        (if (current.missing.isNotEmpty()) " · 失效 ${current.missing.size}" else "") +
                        (if (blocked) (if (includeEmpty) " · 请至少选 1 个" else " · 命中 0 禁止保存") else "")
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        status,
                        style = VaneMono.copy(fontSize = 10.5.sp),
                        color = if (!previewLoading && (blocked || current?.error?.isNotEmpty() == true)) colors.danger else colors.textMuted,
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = if (advanced) "收起高级" else "高级匹配",
                        variant = VaneButtonVariant.Ghost,
                        onClick = onToggleAdvanced,
                    )
                    Spacer(Modifier.width(4.dp))
                    VaneButton(
                        text = if (!previewLoading && blocked) "禁止保存" else "保存",
                        variant = VaneButtonVariant.Primary,
                        enabled = !blocked,
                        onClick = { onSetFilters(route.id, mode, selected, include, exclude, regex, providerList) },
                    )
                }

                if (advanced) {
                    VaneRule()
                    Text("高级匹配（关键词/正则），在勾选结果之上进一步收窄", style = VaneCaption, color = colors.textFaint)
                    OutlinedTextField(
                        value = include,
                        onValueChange = onIncludeChange,
                        singleLine = true,
                        label = { Text("只选关键词（空格/逗号）", style = VaneLabel) },
                        textStyle = VaneMono.copy(fontSize = 11.sp),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    OutlinedTextField(
                        value = exclude,
                        onValueChange = onExcludeChange,
                        singleLine = true,
                        label = { Text("排除关键词", style = VaneLabel) },
                        textStyle = VaneMono.copy(fontSize = 11.sp),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        OutlinedTextField(
                            value = providers,
                            onValueChange = onProvidersChange,
                            singleLine = true,
                            label = { Text("限定来源 Provider（可空=全部）", style = VaneLabel) },
                            textStyle = VaneMono.copy(fontSize = 11.sp),
                            modifier = Modifier.weight(1f),
                        )
                        Spacer(Modifier.width(8.dp))
                        VaneButton(
                            text = if (regex) "正则:开" else "关键词",
                            variant = if (regex) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                            onClick = onToggleRegex,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun NodeCheckRowCard(
    name: String,
    exitCountry: String,
    exitProbes: Map<String, ExitProbeResult>,
    checked: Boolean,
    stale: Boolean,
    delay: Int,
    onToggle: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val probeCountry = exitProbes[name]?.country ?: exitCountry
    val flagCode = if (stale) "" else effectiveFlagCodeForName(name, probeCountry)

    VaneCard(Modifier.fillMaxWidth()) {
        Row(
            Modifier.fillMaxWidth().clickable(onClick = onToggle).padding(horizontal = 10.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Checkbox(
                checked = checked,
                onCheckedChange = { onToggle() },
                colors = CheckboxDefaults.colors(checkedColor = colors.accent, uncheckedColor = colors.borderStrong),
            )
            if (!stale) {
                RegionFlag(code = flagCode, width = 16.dp)
                Spacer(Modifier.width(8.dp))
            }
            Text(
                cleanNodeDisplayName(name),
                style = VaneMono.copy(fontSize = 11.5.sp),
                color = if (stale) colors.textFaint else colors.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            if (stale) {
                VaneBadge("已失效", colors.warn, colors.warnSoft)
            } else if (delay > 0) {
                DelayBadge(delay)
            }
        }
    }
}

private fun effectiveFlagCodeForName(name: String, country: String): String {
    val measured = country.trim().uppercase()
    if (measured.length == 2) return if (measured == "UK") "GB" else measured
    return dev.vane.ui.theme.resolveCountryCode(name, "")
}

@Composable
private fun NodeRowCard(
    node: Node,
    selected: Boolean = node.selected,
    exitProbes: Map<String, ExitProbeResult>,
    probing: Boolean,
    onSelect: () -> Unit,
    onProbeExit: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val eff = effectiveExitOf(node, exitProbes)
    VaneCard(
        Modifier.fillMaxWidth(),
        containerColor = if (selected) colors.accentSoft else colors.surface,
        borderColor = if (selected) colors.accent.copy(alpha = 0.45f) else colors.border,
    ) {
        Row(
            Modifier
                .fillMaxWidth()
                .clickable(onClick = onSelect)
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
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                        ),
                        color = if (selected) colors.accent else if (node.failed) colors.textFaint else colors.text,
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
                val loc = listOf(eff.country, eff.colo, eff.ip).filter { it.isNotEmpty() }.joinToString(" · ")
                if (loc.isNotEmpty()) {
                    Text(
                        loc,
                        style = VaneMono.copy(fontSize = 10.sp),
                        color = if (eff.source == "probe") colors.ok else colors.textFaint,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            Spacer(Modifier.width(6.dp))
            DelayBadge(node.delay, node.failed, node.refused, node.httpStatus)
            Spacer(Modifier.width(6.dp))
            Box(
                Modifier
                    .clip(CircleShape)
                    .clickable(enabled = !probing, onClick = onProbeExit)
                    .padding(6.dp),
            ) {
                Icon(
                    VaneIcons.Globe,
                    contentDescription = "实测出口",
                    tint = if (probing) colors.accent else colors.textMuted,
                    modifier = Modifier.size(15.dp),
                )
            }
        }
    }
}

@Composable
private fun RuleSetRow(rs: RuleSetItem, onRefresh: () -> Unit, onDelete: () -> Unit) {
    val colors = LocalVaneColors.current
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(rs.name, style = VaneLabel, color = colors.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
                VaneBadge("${rs.ruleCount} 条", colors.textMuted, colors.raised)
            }
            if (rs.lastError.isNotEmpty()) {
                Text(rs.lastError, style = VaneCaption, color = colors.danger, maxLines = 1, overflow = TextOverflow.Ellipsis)
            } else if (rs.url.isNotEmpty()) {
                Text(
                    middleTruncate(rs.url, maxChars = 42, tailChars = 16),
                    style = VaneMono.copy(fontSize = 10.sp),
                    color = colors.textFaint,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        VaneIconTouchButton(
            icon = VaneIcons.Refresh,
            contentDescription = "更新规则集",
            tint = colors.textMuted,
            onClick = onRefresh,
            iconSize = 14.dp,
        )
        VaneIconTouchButton(
            icon = VaneIcons.Trash,
            contentDescription = "删除规则集",
            tint = colors.textFaint,
            onClick = onDelete,
            iconSize = 14.dp,
        )
    }
}

@Composable
private fun AddRuleSetDialog(onDismiss: () -> Unit, onConfirm: (String, String) -> Unit) {
    var name by remember { mutableStateOf("") }
    var url by remember { mutableStateOf("") }
    val colors = LocalVaneColors.current

    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
        title = { Text("添加远程规则集", style = VaneSubtitle, color = colors.text) },
        text = {
            Column(
                Modifier.imePadding().verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it },
                    singleLine = true,
                    label = { Text("名称", style = VaneLabel) },
                    textStyle = VaneMono,
                    modifier = Modifier.fillMaxWidth(),
                )
                OutlinedTextField(
                    value = url,
                    onValueChange = { url = it },
                    singleLine = true,
                    label = { Text("规则列表 URL", style = VaneLabel) },
                    textStyle = VaneMono.copy(fontSize = 11.sp),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        },
        confirmButton = {
            TextButton(
                enabled = name.isNotBlank() && url.isNotBlank(),
                onClick = { onConfirm(name.trim(), url.trim()) },
            ) {
                Text("添加", style = VaneLabel.copy(fontWeight = FontWeight.SemiBold), color = colors.accent)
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

@Composable
private fun RuleRow(
    rule: Rule,
    isRejectGroup: Boolean = false,
    groupRejectDrop: Boolean = false,
    onToggleDrop: () -> Unit = {},
    onDelete: () -> Unit,
) {
    val colors = LocalVaneColors.current
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(
                middleTruncate(rule.text, maxChars = 38, tailChars = 14),
                style = VaneMono.copy(fontSize = 11.5.sp),
                color = if (rule.disabled) colors.textFaint else colors.text,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (rule.shadowedReason.isNotEmpty()) {
                Text(
                    rule.shadowedReason,
                    style = VaneCaption,
                    color = colors.warn,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        if (isRejectGroup) {
            Spacer(Modifier.width(6.dp))
            if (groupRejectDrop) {
                VaneBadge("跟随 DROP", colors.warn, colors.warnSoft)
            } else {
                val shape = RoundedCornerShape(6.dp)
                Text(
                    if (rule.drop) "DROP" else "REJECT",
                    style = VaneMono.copy(fontSize = 10.sp, fontWeight = FontWeight.Medium),
                    color = if (rule.drop) colors.warn else colors.textMuted,
                    modifier = Modifier
                        .clip(shape)
                        .background(if (rule.drop) colors.warnSoft else colors.raised, shape)
                        .border(1.dp, if (rule.drop) colors.warn.copy(alpha = 0.45f) else colors.border, shape)
                        .clickable(onClick = onToggleDrop)
                        .padding(horizontal = 6.dp, vertical = 3.dp),
                )
            }
        }
        Spacer(Modifier.width(4.dp))
        VaneIconTouchButton(
            icon = VaneIcons.Trash,
            contentDescription = "删除规则",
            tint = colors.textFaint,
            onClick = onDelete,
            iconSize = 14.dp,
        )
    }
}
