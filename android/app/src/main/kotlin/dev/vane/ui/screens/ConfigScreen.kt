package dev.vane.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.BuildConfig
import dev.vane.data.FoldPosture
import dev.vane.data.ProviderViewDto
import dev.vane.data.SnapshotDto
import dev.vane.data.SyncConflictDto
import dev.vane.data.VaneFormatters
import dev.vane.state.InstalledAppInfo
import dev.vane.state.UiTransientState
import dev.vane.ui.components.VaneButton
import dev.vane.ui.components.VaneButtonStyle
import dev.vane.ui.components.VaneCard
import dev.vane.ui.components.VaneCompactButton
import dev.vane.ui.components.VaneCompactHeight
import dev.vane.ui.components.VaneControlShape
import dev.vane.ui.components.VaneKeyValueRow
import dev.vane.ui.components.VaneSearchBar
import dev.vane.ui.components.VaneSecretField
import dev.vane.ui.components.VaneSegmentedControl
import dev.vane.ui.components.VaneSwitch
import dev.vane.ui.components.VaneTextField
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo
import kotlinx.coroutines.delay

@Composable
fun ConfigScreen(
    posture: FoldPosture,
    snapshot: SnapshotDto,
    uiState: UiTransientState,
    installedApps: List<InstalledAppInfo>,
    onRefreshProviders: (List<String>) -> Unit,
    onToggleProviderEnabled: (id: String, enabled: Boolean) -> Unit,
    onUpsertProvider: (id: String, name: String, badge: String, url: String, update: String, enabled: Boolean, onDone: () -> Unit) -> Unit,
    onRemoveProvider: (String) -> Unit,
    onConfigureSync: (baseUrl: String, remotePath: String, username: String, deviceName: String, password: String, passphrase: String, autoSync: Boolean, onDone: () -> Unit) -> Unit,
    onRunSync: (action: String, force: Boolean) -> Unit,
    onDismissConflict: () -> Unit,
    onOpenSplitTunnelApps: () -> Unit,
    onSaveSplitTunnel: (mode: String, apps: List<String>, onDone: () -> Unit) -> Unit,
    onConfigureTailscale: (enabled: Boolean, hostname: String, magicDnsSuffix: String, authKey: String) -> Unit,
    onResetTailscale: () -> Unit,
    onSetAutoStart: (Boolean) -> Unit,
    onSetTheme: (String) -> Unit,
    onFlushDnsCache: () -> Unit,
    onLoadRawYaml: ((String) -> Unit) -> Unit,
    onValidateYaml: (String, (Boolean, String) -> Unit) -> Unit,
    onSaveRawYaml: (String, () -> Unit) -> Unit,
) {
    var editingProvider by remember { mutableStateOf<ProviderViewDto?>(null) }
    var showAddProvider by remember { mutableStateOf(false) }
    var showSyncConfigSheet by remember { mutableStateOf(false) }
    var showSplitTunnelSheet by remember { mutableStateOf(false) }
    var showYamlEditorSheet by remember { mutableStateOf(false) }

    if (posture == FoldPosture.INNER_LANDSCAPE) {
        // Desktop-isomorphic 2-column Bento layout on Xiaomi 18 Fold inner landscape
        Row(
            modifier = Modifier
                .fillMaxSize()
                .padding(12.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                item(key = "providers") {
                    ProvidersSectionCard(
                        providers = snapshot.providers,
                        onAdd = { showAddProvider = true },
                        onRefreshAll = { onRefreshProviders(emptyList()) },
                        onRefreshOne = { onRefreshProviders(listOf(it)) },
                        onToggleEnabled = onToggleProviderEnabled,
                        onEdit = { editingProvider = it },
                        onRemove = onRemoveProvider,
                    )
                }
                item(key = "webdav") {
                    WebDavSyncSectionCard(
                        snapshot = snapshot,
                        syncing = uiState.syncing,
                        onOpenConfigure = { showSyncConfigSheet = true },
                        onRunSync = { act -> onRunSync(act, false) },
                    )
                }
            }

            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight(),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                item(key = "splittunnel") {
                    SplitTunnelSectionCard(
                        snapshot = snapshot,
                        onOpenPicker = {
                            onOpenSplitTunnelApps()
                            showSplitTunnelSheet = true
                        },
                    )
                }
                item(key = "tailscale") {
                    TailscaleSectionCard(
                        snapshot = snapshot,
                        onSave = onConfigureTailscale,
                        onReset = onResetTailscale,
                    )
                }
                item(key = "system_cache") {
                    SystemAndCacheSectionCard(
                        snapshot = snapshot,
                        autoStart = uiState.autoStartOnBoot,
                        onSetAutoStart = onSetAutoStart,
                        onSetTheme = onSetTheme,
                        onFlushDnsCache = onFlushDnsCache,
                    )
                }
                item(key = "yaml_editor") {
                    YamlEditorEntryCard(
                        snapshot = snapshot,
                        onOpenEditor = { showYamlEditorSheet = true },
                    )
                }
            }
        }
    } else {
        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(if (posture == FoldPosture.OUTER_PORTRAIT) 12.dp else 14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            item(key = "providers") {
                ProvidersSectionCard(
                    providers = snapshot.providers,
                    onAdd = { showAddProvider = true },
                    onRefreshAll = { onRefreshProviders(emptyList()) },
                    onRefreshOne = { onRefreshProviders(listOf(it)) },
                    onToggleEnabled = onToggleProviderEnabled,
                    onEdit = { editingProvider = it },
                    onRemove = onRemoveProvider,
                )
            }
            item(key = "webdav") {
                WebDavSyncSectionCard(
                    snapshot = snapshot,
                    syncing = uiState.syncing,
                    onOpenConfigure = { showSyncConfigSheet = true },
                    onRunSync = { act -> onRunSync(act, false) },
                )
            }
            item(key = "splittunnel") {
                SplitTunnelSectionCard(
                    snapshot = snapshot,
                    onOpenPicker = {
                        onOpenSplitTunnelApps()
                        showSplitTunnelSheet = true
                    },
                )
            }
            item(key = "tailscale") {
                TailscaleSectionCard(
                    snapshot = snapshot,
                    onSave = onConfigureTailscale,
                    onReset = onResetTailscale,
                )
            }
            item(key = "system_cache") {
                SystemAndCacheSectionCard(
                    snapshot = snapshot,
                    autoStart = uiState.autoStartOnBoot,
                    onSetAutoStart = onSetAutoStart,
                    onSetTheme = onSetTheme,
                    onFlushDnsCache = onFlushDnsCache,
                )
            }
            item(key = "yaml_editor") {
                YamlEditorEntryCard(
                    snapshot = snapshot,
                    onOpenEditor = { showYamlEditorSheet = true },
                )
            }
        }
    }

    if (showAddProvider || editingProvider != null) {
        ProviderEditSheet(
            initial = editingProvider,
            onDismiss = {
                showAddProvider = false
                editingProvider = null
            },
            onSave = { id, name, badge, url, update, enabled ->
                onUpsertProvider(id, name, badge, url, update, enabled) {
                    showAddProvider = false
                    editingProvider = null
                }
            },
        )
    }

    if (showSyncConfigSheet) {
        SyncConfigSheet(
            snapshot = snapshot,
            onDismiss = { showSyncConfigSheet = false },
            onSave = { baseUrl, remotePath, username, deviceName, password, passphrase, autoSync ->
                onConfigureSync(baseUrl, remotePath, username, deviceName, password, passphrase, autoSync) {
                    showSyncConfigSheet = false
                }
            },
        )
    }

    val conflict = uiState.conflictDialog
    if (conflict != null) {
        SyncConflictDialog(
            conflict = conflict,
            onDismiss = onDismissConflict,
            onForcePull = { onRunSync("pull", true) },
            onForcePush = { onRunSync("push", true) },
        )
    }

    if (showSplitTunnelSheet) {
        SplitTunnelPickerSheet(
            initialMode = snapshot.local.splitTunnelMode,
            initialApps = snapshot.local.splitTunnelApps,
            installedApps = installedApps,
            onDismiss = { showSplitTunnelSheet = false },
            onSave = { mode, apps ->
                onSaveSplitTunnel(mode, apps) {
                    showSplitTunnelSheet = false
                }
            },
        )
    }

    if (showYamlEditorSheet) {
        RawYamlEditorSheet(
            onDismiss = { showYamlEditorSheet = false },
            onLoadRawYaml = onLoadRawYaml,
            onValidateYaml = onValidateYaml,
            onSaveRawYaml = { yaml ->
                onSaveRawYaml(yaml) {
                    showYamlEditorSheet = false
                }
            },
        )
    }
}

@Composable
private fun ProvidersSectionCard(
    providers: List<ProviderViewDto>,
    onAdd: () -> Unit,
    onRefreshAll: () -> Unit,
    onRefreshOne: (String) -> Unit,
    onToggleEnabled: (String, Boolean) -> Unit,
    onEdit: (ProviderViewDto) -> Unit,
    onRemove: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "订阅节点源",
                style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                modifier = Modifier.weight(1f),
            )
            if (providers.isNotEmpty()) {
                VaneCompactButton(
                    text = "全刷",
                    icon = VaneIcons.Refresh,
                    onClick = onRefreshAll,
                )
                Spacer(Modifier.width(6.dp))
            }
            VaneCompactButton(
                text = "添加",
                icon = VaneIcons.Plus,
                onClick = onAdd,
            )
        }

        Spacer(Modifier.height(10.dp))

        if (providers.isEmpty()) {
            Text(
                text = "尚未添加订阅源。支持 Clash Meta YAML、Base64/明文分享链接与 sing-box JSON",
                style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
            )
        } else {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                providers.forEach { p ->
                    var menuOpen by remember { mutableStateOf(false) }
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(10.dp))
                            .background(colors.raised)
                            .border(1.dp, colors.borderStrong, RoundedCornerShape(10.dp))
                            .padding(11.dp),
                    ) {
                        // Title row: Name + badge (weight(1f)) + Refresh icon + More menu + 40x22 VaneSwitch
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Row(
                                modifier = Modifier.weight(1f),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = p.name,
                                    style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f, fill = false),
                                )
                                Spacer(Modifier.width(6.dp))
                                Box(
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(4.dp))
                                        .background(colors.surface)
                                        .border(1.dp, colors.borderStrong, RoundedCornerShape(4.dp))
                                        .padding(horizontal = 5.dp, vertical = 1.dp),
                                ) {
                                    Text(
                                        text = p.badge,
                                        style = VaneTypo.tabular(size = 10.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                                    )
                                }
                            }
                            Spacer(Modifier.width(6.dp))
                            Box(
                                modifier = Modifier
                                    .size(VaneCompactHeight)
                                    .clip(RoundedCornerShape(6.dp))
                                    .clickable { onRefreshOne(p.id) },
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = VaneIcons.Refresh,
                                    contentDescription = "刷新订阅",
                                    tint = colors.textSecondary,
                                    modifier = Modifier.size(15.dp),
                                )
                            }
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
                                        contentDescription = "订阅菜单",
                                        tint = colors.textSecondary,
                                        modifier = Modifier.size(15.dp),
                                    )
                                }
                                DropdownMenu(
                                    expanded = menuOpen,
                                    onDismissRequest = { menuOpen = false },
                                ) {
                                    DropdownMenuItem(
                                        text = { Text("编辑订阅", style = VaneTypo.tabular(size = 13.sp)) },
                                        onClick = {
                                            menuOpen = false
                                            onEdit(p)
                                        },
                                    )
                                    DropdownMenuItem(
                                        text = { Text("删除订阅", style = VaneTypo.tabular(size = 13.sp, color = colors.danger)) },
                                        onClick = {
                                            menuOpen = false
                                            onRemove(p.id)
                                        },
                                    )
                                }
                            }
                            Spacer(Modifier.width(4.dp))
                            VaneSwitch(
                                checked = p.enabled,
                                onCheckedChange = { onToggleEnabled(p.id, it) },
                            )
                        }

                        Spacer(Modifier.height(4.dp))

                        // Scrubbed URL (never leaks subscription token!)
                        Text(
                            text = VaneFormatters.redactUrlToOrigin(p.url),
                            style = VaneTypo.asciiMono(size = 11.sp, color = colors.textMuted),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )

                        Spacer(Modifier.height(6.dp))

                        // Craft Playbook §4: neutral description when disabled; error only when enabled & errored!
                        if (!p.enabled) {
                            Text(
                                text = "已停用 · 缓存 ${VaneFormatters.formatNodeCountCn(p.nodeCount)} 暂不汇入节点池",
                                style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                            )
                        } else {
                            val metaParts = buildList {
                                add(VaneFormatters.formatNodeCountCn(p.nodeCount))
                                if (p.usage.hasTrafficQuota) {
                                    add("${VaneFormatters.formatBytes(p.usage.used)} / ${VaneFormatters.formatBytes(p.usage.total)}")
                                }
                                if (p.usage.expire > 0L) {
                                    add(VaneFormatters.formatExpireDaysCn(p.usage.expire))
                                }
                                add(VaneFormatters.formatRelativeTimeCn(p.updatedAtEpochSec))
                            }
                            Text(
                                text = metaParts.joinToString(" · "),
                                style = VaneTypo.tabular(size = 11.sp, color = colors.textSecondary),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            if (p.lastError.isNotBlank()) {
                                Spacer(Modifier.height(3.dp))
                                Text(
                                    text = VaneFormatters.cleanBackendDetail(p.lastError),
                                    style = VaneTypo.tabular(size = 11.sp, color = colors.warning),
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis,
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
private fun WebDavSyncSectionCard(
    snapshot: SnapshotDto,
    syncing: Boolean,
    onOpenConfigure: () -> Unit,
    onRunSync: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    val sync = snapshot.sync

    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "WebDAV 端到端加密同步",
                style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                modifier = Modifier.weight(1f),
            )
            VaneCompactButton(
                text = "设置凭据",
                onClick = onOpenConfigure,
            )
        }

        Spacer(Modifier.height(8.dp))

        if (!sync.configured) {
            Text(
                text = "仅加密同步 vane.yaml（保留注释，绝不同步本地端口、分应用列表与节点缓存）",
                style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
            )
        } else {
            VaneKeyValueRow(
                label = "远端地址",
                value = VaneFormatters.redactUrlToOrigin(sync.baseUrl),
                asciiValue = true,
            )
            VaneKeyValueRow(
                label = "上次同步",
                value = VaneFormatters.formatRelativeTimeCn(sync.lastSyncAt),
                showDivider = false,
            )
            Spacer(Modifier.height(8.dp))
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaneCompactButton(
                    text = if (syncing) "同步中…" else "智能同步",
                    enabled = !syncing,
                    onClick = { onRunSync("sync") },
                    modifier = Modifier.weight(1f),
                )
                VaneCompactButton(
                    text = "推送",
                    enabled = !syncing,
                    onClick = { onRunSync("push") },
                    modifier = Modifier.weight(1f),
                )
                VaneCompactButton(
                    text = "拉取",
                    enabled = !syncing,
                    onClick = { onRunSync("pull") },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun SplitTunnelSectionCard(
    snapshot: SnapshotDto,
    onOpenPicker: () -> Unit,
) {
    val colors = VaneTheme.colors
    val modeLabel = if (snapshot.local.splitTunnelMode.equals("include", ignoreCase = true)) {
        "仅代理选中应用"
    } else {
        "绕过选中应用"
    }
    val count = snapshot.local.splitTunnelApps.size

    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "分应用代理",
                style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                modifier = Modifier.weight(1f),
            )
            VaneCompactButton(
                text = "管理应用",
                onClick = onOpenPicker,
            )
        }
        Spacer(Modifier.height(6.dp))
        VaneKeyValueRow(label = "分流策略", value = modeLabel)
        VaneKeyValueRow(label = "已选应用", value = "$count 个应用", showDivider = false)
    }
}

@Composable
private fun TailscaleSectionCard(
    snapshot: SnapshotDto,
    onSave: (enabled: Boolean, hostname: String, magicDnsSuffix: String, authKey: String) -> Unit,
    onReset: () -> Unit,
) {
    val colors = VaneTheme.colors
    val ts = snapshot.local.tailscale

    var enabled by remember(ts.enabled) { mutableStateOf(ts.enabled) }
    var hostname by remember(ts.hostname) { mutableStateOf(ts.hostname) }
    var magicSuffix by remember(ts.magicDnsSuffix) { mutableStateOf(ts.magicDnsSuffix) }
    var authKeyInput by remember { mutableStateOf("") }
    var menuOpen by remember { mutableStateOf(false) }

    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = "内置 Tailscale (tsnet)",
                style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                modifier = Modifier.weight(1f),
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
                        contentDescription = "Tailscale 更多操作",
                        tint = colors.textSecondary,
                        modifier = Modifier.size(15.dp),
                    )
                }
                DropdownMenu(
                    expanded = menuOpen,
                    onDismissRequest = { menuOpen = false },
                ) {
                    DropdownMenuItem(
                        text = {
                            Text(
                                text = "清除凭据并重置身份",
                                style = VaneTypo.tabular(size = 13.sp, color = colors.danger),
                            )
                        },
                        onClick = {
                            menuOpen = false
                            authKeyInput = ""
                            onReset()
                        },
                    )
                }
            }
            Spacer(Modifier.width(4.dp))
            VaneSwitch(
                checked = enabled,
                onCheckedChange = { next ->
                    enabled = next
                    onSave(next, hostname, magicSuffix, authKeyInput)
                    authKeyInput = ""
                },
            )
        }

        Spacer(Modifier.height(5.dp))

        // Craft Playbook §4 & §5 #7: When switch is OFF, show neutral text — NEVER warning color!
        val hasKey = ts.credentialStored || authKeyInput.isNotBlank()
        when {
            !enabled -> {
                Text(
                    text = if (ts.credentialStored) {
                        "当前未启用 · Keystore 已密封保存 AuthKey，开启后单隧道同时接入 Tailnet"
                    } else {
                        "当前未启用 · 关闭时不注入 tsnet 端点，可预先密封保存 AuthKey"
                    },
                    style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
                )
            }
            !hasKey -> {
                Text(
                    text = "已开启但尚未保存 AuthKey，请填入密钥并点击保存后生效",
                    style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.warning),
                )
            }
            else -> {
                Text(
                    text = "已就绪 · 单 VpnService 同时承载翻墙代理与 100.64.0.0/10 / MagicDNS",
                    style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.accent),
                )
            }
        }

        Spacer(Modifier.height(10.dp))

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            VaneTextField(
                value = hostname,
                onValueChange = { hostname = it },
                label = "设备主机名",
                placeholder = "vane-phone",
                asciiMono = true,
                modifier = Modifier.weight(1f),
            )
            VaneTextField(
                value = magicSuffix,
                onValueChange = { magicSuffix = it },
                label = "MagicDNS 后缀",
                placeholder = "tailxxxx.ts.net",
                asciiMono = true,
                modifier = Modifier.weight(1f),
            )
        }

        Spacer(Modifier.height(8.dp))

        VaneSecretField(
            value = authKeyInput,
            onValueChange = { authKeyInput = it },
            label = "AuthKey（只写密封至 Android Keystore）",
            placeholder = if (ts.credentialStored) "已密封保存（留空保持不变）" else "tskey-auth-...",
        )

        Spacer(Modifier.height(10.dp))

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            VaneCompactButton(
                text = "保存 Tailscale 设置",
                onClick = {
                    onSave(enabled, hostname, magicSuffix, authKeyInput)
                    authKeyInput = ""
                },
                modifier = Modifier.weight(1f),
            )
        }
    }
}

@Composable
private fun SystemAndCacheSectionCard(
    snapshot: SnapshotDto,
    autoStart: Boolean,
    onSetAutoStart: (Boolean) -> Unit,
    onSetTheme: (String) -> Unit,
    onFlushDnsCache: () -> Unit,
) {
    val colors = VaneTheme.colors
    val pkgLabel = if (BuildConfig.DEBUG) "dev.vane.android.dev" else "dev.vane.android"

    VaneCard {
        Text(
            text = "系统与缓存",
            style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
        )
        Spacer(Modifier.height(8.dp))

        // Switch row without cramming unrelated buttons (Craft Playbook §4)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = "开机自动恢复连接",
                    style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.textPrimary),
                )
                Text(
                    text = if (autoStart) "设备重启后自动拉起前台 VPN 隧道" else "设备重启后保持未连接状态",
                    style = VaneTypo.tabular(size = 11.sp, color = colors.textSecondary),
                )
            }
            Spacer(Modifier.width(10.dp))
            VaneSwitch(
                checked = autoStart,
                onCheckedChange = onSetAutoStart,
            )
        }

        Box(Modifier.fillMaxWidth().height(1.dp).background(colors.border))
        Spacer(Modifier.height(10.dp))

        Text(
            text = "界面主题",
            style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
            modifier = Modifier.padding(bottom = 6.dp),
        )
        VaneSegmentedControl(
            options = listOf(
                "system" to "跟随系统",
                "light" to "浅色",
                "dark" to "深色",
            ),
            selected = snapshot.local.theme.lowercase().let {
                if (it == "light" || it == "dark") it else "system"
            },
            onSelect = onSetTheme,
        )

        Spacer(Modifier.height(8.dp))
        VaneKeyValueRow(
            label = "本地混合端口",
            value = "127.0.0.1:${snapshot.local.mixedPort}",
            asciiValue = true,
        )
        VaneKeyValueRow(
            label = "应用包名",
            value = pkgLabel,
            asciiValue = true,
        )
        VaneKeyValueRow(
            label = "内核版本",
            value = "${snapshot.version} (arm64 · 16KB)",
            asciiValue = true,
            showDivider = false,
        )

        Spacer(Modifier.height(10.dp))
        VaneButton(
            text = "清空 DNS / Fake-IP 缓存",
            icon = VaneIcons.Refresh,
            onClick = onFlushDnsCache,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
private fun YamlEditorEntryCard(
    snapshot: SnapshotDto,
    onOpenEditor: () -> Unit,
) {
    val colors = VaneTheme.colors
    VaneCard {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = "声明式配置 vane.yaml",
                    style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                )
                Spacer(Modifier.height(2.dp))
                Text(
                    text = "${snapshot.providers.size} 个订阅源 · ${snapshot.inlineNodeCount} 个自建节点 · ${snapshot.routes.size} 条分流",
                    style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
                )
            }
            Spacer(Modifier.width(8.dp))
            VaneButton(
                text = "编辑源码",
                icon = VaneIcons.Code,
                onClick = onOpenEditor,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ProviderEditSheet(
    initial: ProviderViewDto?,
    onDismiss: () -> Unit,
    onSave: (id: String, name: String, badge: String, url: String, update: String, enabled: Boolean) -> Unit,
) {
    val colors = VaneTheme.colors
    var id by remember(initial) { mutableStateOf(initial?.id.orEmpty()) }
    var name by remember(initial) { mutableStateOf(initial?.name.orEmpty()) }
    var badge by remember(initial) { mutableStateOf(initial?.badge.orEmpty()) }
    var url by remember(initial) { mutableStateOf(initial?.url.orEmpty()) }
    var update by remember(initial) { mutableStateOf(initial?.update?.ifBlank { "24h" } ?: "24h") }
    val enabled = initial?.enabled ?: true

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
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
                text = if (initial == null) "添加订阅节点源" else "编辑订阅节点源",
                style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaneTextField(
                    value = id,
                    onValueChange = { if (initial == null) id = it },
                    label = "唯一 ID（英文/数字）",
                    placeholder = "main",
                    asciiMono = true,
                    modifier = Modifier.weight(1f),
                )
                VaneTextField(
                    value = badge,
                    onValueChange = { badge = it },
                    label = "来源短标",
                    placeholder = "主力",
                    modifier = Modifier.weight(1f),
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaneTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = "显示名称",
                    placeholder = "主力专线",
                    modifier = Modifier.weight(1f),
                )
                VaneTextField(
                    value = update,
                    onValueChange = { update = it },
                    label = "自动刷新周期",
                    placeholder = "24h",
                    asciiMono = true,
                    modifier = Modifier.weight(1f),
                )
            }
            VaneTextField(
                value = url,
                onValueChange = { url = it },
                label = "订阅链接 URL",
                placeholder = "https://...",
                asciiMono = true,
            )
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
                    text = "保存并拉取",
                    style = VaneButtonStyle.PRIMARY,
                    enabled = id.isNotBlank() && url.isNotBlank(),
                    onClick = { onSave(id, name.ifBlank { id }, badge, url, update, enabled) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SyncConfigSheet(
    snapshot: SnapshotDto,
    onDismiss: () -> Unit,
    onSave: (baseUrl: String, remotePath: String, username: String, deviceName: String, password: String, passphrase: String, autoSync: Boolean) -> Unit,
) {
    val colors = VaneTheme.colors
    val sync = snapshot.sync
    var baseUrl by remember(sync.baseUrl) { mutableStateOf(sync.baseUrl) }
    var remotePath by remember(sync.remotePath) { mutableStateOf(sync.remotePath.ifBlank { "vane/vane.yaml.enc" }) }
    var username by remember(sync.username) { mutableStateOf(sync.username) }
    var deviceName by remember(sync.deviceName) { mutableStateOf(sync.deviceName.ifBlank { "Xiaomi-18-Fold" }) }
    var password by remember { mutableStateOf("") }
    var passphrase by remember { mutableStateOf("") }
    var autoSync by remember(snapshot.local.webdav.autoSync) { mutableStateOf(snapshot.local.webdav.autoSync) }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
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
                text = "配置 WebDAV 端到端加密同步",
                style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )
            VaneTextField(
                value = baseUrl,
                onValueChange = { baseUrl = it },
                label = "WebDAV 服务器地址",
                placeholder = "https://dav.example.com/dav",
                asciiMono = true,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaneTextField(
                    value = username,
                    onValueChange = { username = it },
                    label = "用户名",
                    placeholder = "user",
                    asciiMono = true,
                    modifier = Modifier.weight(1f),
                )
                VaneTextField(
                    value = remotePath,
                    onValueChange = { remotePath = it },
                    label = "远端加密文件路径",
                    placeholder = "vane/vane.yaml.enc",
                    asciiMono = true,
                    modifier = Modifier.weight(1f),
                )
            }
            // Paired 38.dp side-by-side secret fields — guaranteed pixel-identical height!
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaneSecretField(
                    value = password,
                    onValueChange = { password = it },
                    label = "WebDAV 密码",
                    placeholder = if (sync.hasSecrets) "已保存" else "应用专用密码",
                    modifier = Modifier.weight(1f),
                )
                VaneSecretField(
                    value = passphrase,
                    onValueChange = { passphrase = it },
                    label = "E2EE 加密口令",
                    placeholder = if (sync.hasSecrets) "已保存" else "双端一致口令",
                    modifier = Modifier.weight(1f),
                )
            }
            VaneTextField(
                value = deviceName,
                onValueChange = { deviceName = it },
                label = "本机设备标识",
                placeholder = "Xiaomi-18-Fold",
                asciiMono = true,
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "配置变更后自动同步",
                    style = VaneTypo.tabular(size = 13.sp, color = colors.textPrimary),
                    modifier = Modifier.weight(1f),
                )
                VaneSwitch(checked = autoSync, onCheckedChange = { autoSync = it })
            }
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
                    text = "加密保存",
                    style = VaneButtonStyle.PRIMARY,
                    enabled = baseUrl.isNotBlank() && username.isNotBlank(),
                    onClick = {
                        onSave(baseUrl, remotePath, username, deviceName, password, passphrase, autoSync)
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun SyncConflictDialog(
    conflict: SyncConflictDto,
    onDismiss: () -> Unit,
    onForcePull: () -> Unit,
    onForcePush: () -> Unit,
) {
    val colors = VaneTheme.colors
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
        title = {
            Text(
                text = "检测到双端并发修改冲突",
                style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    text = "本机 vane.yaml 与远端设备（${conflict.remoteDevice}）均发生了未合并修改。",
                    style = VaneTypo.tabular(size = 13.sp, color = colors.textSecondary),
                )
                Text(
                    text = "安全保护：若选择「拉取远端」，系统会先将本机当前配置原子备份为 vane.yaml.bak，绝不静默丢失手写规则。",
                    style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.accent),
                )
            }
        },
        confirmButton = {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                VaneCompactButton(text = "取消", onClick = onDismiss)
                VaneCompactButton(text = "推送本机覆盖", onClick = onForcePush)
                VaneCompactButton(text = "备份并拉取远端", onClick = onForcePull)
            }
        },
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SplitTunnelPickerSheet(
    initialMode: String,
    initialApps: List<String>,
    installedApps: List<InstalledAppInfo>,
    onDismiss: () -> Unit,
    onSave: (mode: String, apps: List<String>) -> Unit,
) {
    val colors = VaneTheme.colors
    var mode by remember(initialMode) {
        mutableStateOf(if (initialMode.equals("include", ignoreCase = true)) "include" else "exclude")
    }
    var selectedSet by remember(initialApps) { mutableStateOf(initialApps.toHashSet()) }
    var searchQuery by remember { mutableStateOf("") }
    var showSystemApps by remember { mutableStateOf(false) }

    val filteredApps = remember(installedApps, searchQuery, showSystemApps, selectedSet) {
        val q = searchQuery.trim().lowercase()
        installedApps.filter { app ->
            val sysOk = showSystemApps || !app.isSystemApp || selectedSet.contains(app.packageName)
            val qOk = q.isEmpty() ||
                app.label.lowercase().contains(q) ||
                app.packageName.lowercase().contains(q)
            sysOk && qOk
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .height(540.dp)
                .padding(horizontal = 16.dp)
                .padding(bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "分应用代理 (${selectedSet.size})",
                    style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    modifier = Modifier.weight(1f),
                )
                if (selectedSet.isNotEmpty()) {
                    VaneCompactButton(
                        text = "清空选择",
                        onClick = { selectedSet = hashSetOf() },
                    )
                }
            }

            VaneSegmentedControl(
                options = listOf(
                    "exclude" to "绕过选中应用",
                    "include" to "仅代理选中应用",
                ),
                selected = mode,
                onSelect = { mode = it },
            )

            VaneSearchBar(
                query = searchQuery,
                onQueryChange = { searchQuery = it },
                placeholder = "搜索应用名称或包名",
            )

            // Dedicated switch row with zero unrelated action buttons (Craft Playbook §4)
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "显示系统应用",
                    style = VaneTypo.tabular(size = 13.sp, color = colors.textSecondary),
                    modifier = Modifier.weight(1f),
                )
                VaneSwitch(
                    checked = showSystemApps,
                    onCheckedChange = { showSystemApps = it },
                )
            }

            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (installedApps.isEmpty()) {
                    item {
                        Text(
                            text = "正在读取已安装应用列表…",
                            style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                        )
                    }
                } else {
                    items(items = filteredApps, key = { it.packageName }) { app ->
                        val checked = selectedSet.contains(app.packageName)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(VaneControlShape)
                                .background(if (checked) colors.accentSoft else colors.raised)
                                .border(
                                    width = 1.dp,
                                    color = if (checked) colors.accent else colors.borderStrong,
                                    shape = VaneControlShape,
                                )
                                .clickable {
                                    selectedSet = HashSet(selectedSet).apply {
                                        if (checked) remove(app.packageName) else add(app.packageName)
                                    }
                                }
                                .padding(horizontal = 11.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = app.label,
                                    style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.textPrimary),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                                Text(
                                    text = app.packageName,
                                    style = VaneTypo.asciiMono(size = 11.sp, color = colors.textMuted),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            Spacer(Modifier.width(8.dp))
                            VaneSwitch(
                                checked = checked,
                                onCheckedChange = { next ->
                                    selectedSet = HashSet(selectedSet).apply {
                                        if (next) add(app.packageName) else remove(app.packageName)
                                    }
                                },
                            )
                        }
                    }
                }
            }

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
                    text = "保存并生效",
                    style = VaneButtonStyle.PRIMARY,
                    onClick = { onSave(mode, selectedSet.sorted()) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun RawYamlEditorSheet(
    onDismiss: () -> Unit,
    onLoadRawYaml: ((String) -> Unit) -> Unit,
    onValidateYaml: (String, (Boolean, String) -> Unit) -> Unit,
    onSaveRawYaml: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    var yamlText by remember { mutableStateOf("") }
    var loaded by remember { mutableStateOf(false) }
    var validOk by remember { mutableStateOf(true) }
    var validMsg by remember { mutableStateOf("正在加载 vane.yaml…") }

    LaunchedEffect(Unit) {
        onLoadRawYaml { loadedYaml ->
            yamlText = loadedYaml
            loaded = true
            validOk = true
            validMsg = "已加载当前配置（保存完整保留注释）"
        }
    }

    LaunchedEffect(yamlText, loaded) {
        if (!loaded) return@LaunchedEffect
        delay(320L)
        onValidateYaml(yamlText) { ok, msg ->
            validOk = ok
            validMsg = msg
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .height(540.dp)
                .padding(horizontal = 16.dp)
                .padding(bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "vane.yaml 编辑器",
                    style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    modifier = Modifier.weight(1f),
                )
                VaneCompactButton(
                    text = "重新加载",
                    onClick = {
                        onLoadRawYaml { yamlText = it }
                    },
                )
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(8.dp))
                    .background(if (validOk) colors.accentSoft else colors.dangerSoft)
                    .border(
                        width = 1.dp,
                        color = if (validOk) colors.accent.copy(alpha = 0.4f) else colors.danger.copy(alpha = 0.4f),
                        shape = RoundedCornerShape(8.dp),
                    )
                    .padding(horizontal = 10.dp, vertical = 7.dp),
            ) {
                Text(
                    text = validMsg,
                    style = VaneTypo.tabular(
                        size = 12.sp,
                        weight = FontWeight.Medium,
                        color = if (validOk) colors.accent else colors.danger,
                    ),
                )
            }

            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(10.dp))
                    .background(colors.raised)
                    .border(1.dp, colors.borderStrong, RoundedCornerShape(10.dp))
                    .padding(12.dp),
            ) {
                BasicTextField(
                    value = yamlText,
                    onValueChange = { yamlText = it },
                    textStyle = VaneTypo.asciiMono(size = 12.sp, color = colors.textPrimary),
                    cursorBrush = SolidColor(colors.textPrimary),
                    modifier = Modifier.fillMaxSize(),
                )
            }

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
                    text = "校验语法",
                    onClick = {
                        onValidateYaml(yamlText) { ok, msg ->
                            validOk = ok
                            validMsg = msg
                        }
                    },
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = "保存并应用",
                    style = VaneButtonStyle.PRIMARY,
                    enabled = loaded && validOk,
                    onClick = { onSaveRawYaml(yamlText) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}
