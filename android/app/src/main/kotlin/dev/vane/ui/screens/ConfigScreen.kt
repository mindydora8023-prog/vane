package dev.vane.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.FoldPosture
import dev.vane.data.ProviderViewDto
import dev.vane.data.SnapshotDto
import dev.vane.data.SyncConflictDto
import dev.vane.data.VaneFormatters
import dev.vane.state.InstalledAppInfo
import dev.vane.state.UiTransientState
import dev.vane.ui.components.AppIconImage
import dev.vane.ui.components.UiHumanizers
import dev.vane.ui.components.VaneButton
import dev.vane.ui.components.VaneButtonStyle
import dev.vane.ui.components.VaneGroupedCard
import dev.vane.ui.components.VaneInsetDivider
import dev.vane.ui.components.VaneSearchBar
import dev.vane.ui.components.VaneSecretField
import dev.vane.ui.components.VaneSectionHeader
import dev.vane.ui.components.VaneSegmentedControl
import dev.vane.ui.components.VaneSheetDragHandle
import dev.vane.ui.components.VaneSwitch
import dev.vane.ui.components.VaneTextField
import dev.vane.ui.components.groupedItemShape
import dev.vane.ui.components.vaneSpringOverscroll
import dev.vane.ui.postureHorizontalPadding
import dev.vane.ui.postureMaxWidth
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo
import kotlinx.coroutines.delay

/**
 * Pure Apple Settings / Tailscale Inset-Grouped Config Screen:
 * - Zero exposed input forms or multi-button footers on the main page.
 * - Group 1 (`节点源`): single borderless white card with clean subscription rows + `+ 添加订阅源` bottom row.
 * - Group 2 (`网络与系统`): `本地混合端口`, `分应用代理`, `Tailscale 内网节点`, `开机自动启动`, `清空 DNS 与 Fake-IP 缓存`.
 * - Group 3 (`同步与配置`): `WebDAV 加密同步`, `vane.yaml 配置文件`, `外观主题` + minimal footer version.
 */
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
    onConfigureTailscale: (enabled: Boolean, hostname: String, magicDnsSuffix: String, authKey: String, ephemeral: Boolean, acceptRoutes: Boolean, exitNode: String, allowLan: Boolean, controlUrl: String, upstream: String) -> Unit,
    onResetTailscale: () -> Unit,
    onSetAutoStart: (Boolean) -> Unit,
    onSaveLocalPort: (Int, Boolean, (Boolean, String) -> Unit) -> Unit,
    onSetTheme: (String) -> Unit,
    onFlushDnsCache: () -> Unit,
    onLoadRawYaml: ((String) -> Unit) -> Unit,
    onValidateYaml: (String, (Boolean, String) -> Unit) -> Unit,
    onSaveRawYaml: (String, () -> Unit) -> Unit,
) {
    var editingProvider by remember { mutableStateOf<ProviderViewDto?>(null) }
    var showAddProvider by remember { mutableStateOf(false) }
    var showTailscaleSheet by remember { mutableStateOf(false) }
    var showSyncSheet by remember { mutableStateOf(false) }
    var showSplitTunnelSheet by remember { mutableStateOf(false) }
    var showYamlEditorSheet by remember { mutableStateOf(false) }
    var showPortSheet by remember { mutableStateOf(false) }

    val existingProviderIds = remember(snapshot.providers) {
        snapshot.providers.map { it.id }.toSet()
    }

    val hPad = postureHorizontalPadding(posture)
    val maxW = postureMaxWidth(posture)

    if (posture == FoldPosture.INNER_LANDSCAPE) {
        val leftCfgState = rememberLazyListState()
        val rightCfgState = rememberLazyListState()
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
                    state = leftCfgState,
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .vaneSpringOverscroll(leftCfgState),
                    contentPadding = PaddingValues(top = 6.dp, bottom = 28.dp),
                    verticalArrangement = Arrangement.spacedBy(18.dp),
                ) {
                    item(key = "providers_group") {
                        ProvidersGroupedSection(
                            providers = snapshot.providers,
                            onRefreshAll = { onRefreshProviders(emptyList()) },
                            onRefreshOne = { onRefreshProviders(listOf(it)) },
                            onToggleEnabled = onToggleProviderEnabled,
                            onOpenDetail = { editingProvider = it },
                            onOpenAdd = { showAddProvider = true },
                        )
                    }
                    item(key = "version_footer") {
                        ConfigVersionFooter(snapshot)
                    }
                }

                LazyColumn(
                    state = rightCfgState,
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .vaneSpringOverscroll(rightCfgState),
                    contentPadding = PaddingValues(top = 6.dp, bottom = 28.dp),
                    verticalArrangement = Arrangement.spacedBy(18.dp),
                ) {
                    item(key = "network_group") {
                        NetworkAndTunnelGroupedSection(
                            snapshot = snapshot,
                            autoStart = uiState.autoStartOnBoot,
                            onOpenSplitTunnel = {
                                onOpenSplitTunnelApps()
                                showSplitTunnelSheet = true
                            },
                            onOpenTailscale = { showTailscaleSheet = true },
                            onOpenLocalPort = { showPortSheet = true },
                            onSetAutoStart = onSetAutoStart,
                            onFlushDnsCache = onFlushDnsCache,
                        )
                    }
                    item(key = "sync_group") {
                        SyncAndConfigGroupedSection(
                            snapshot = snapshot,
                            syncing = uiState.syncing,
                            hasConflict = uiState.conflictDialog != null,
                            onOpenWebDav = { showSyncSheet = true },
                            onOpenYamlEditor = { showYamlEditorSheet = true },
                            onSetTheme = onSetTheme,
                        )
                    }
                }
            }
        }
    } else {
        val mainCfgState = rememberLazyListState()
        Box(
            modifier = Modifier
                .fillMaxSize()
                .padding(horizontal = hPad),
            contentAlignment = Alignment.TopCenter,
        ) {
            LazyColumn(
                state = mainCfgState,
                modifier = Modifier
                    .widthIn(max = maxW)
                    .fillMaxSize()
                    .vaneSpringOverscroll(mainCfgState),
                contentPadding = PaddingValues(top = 6.dp, bottom = 28.dp),
                verticalArrangement = Arrangement.spacedBy(18.dp),
            ) {
                item(key = "providers_group") {
                    ProvidersGroupedSection(
                        providers = snapshot.providers,
                        onRefreshAll = { onRefreshProviders(emptyList()) },
                        onRefreshOne = { onRefreshProviders(listOf(it)) },
                        onToggleEnabled = onToggleProviderEnabled,
                        onOpenDetail = { editingProvider = it },
                        onOpenAdd = { showAddProvider = true },
                    )
                }
                item(key = "network_group") {
                    NetworkAndTunnelGroupedSection(
                        snapshot = snapshot,
                        autoStart = uiState.autoStartOnBoot,
                        onOpenSplitTunnel = {
                            onOpenSplitTunnelApps()
                            showSplitTunnelSheet = true
                        },
                        onOpenTailscale = { showTailscaleSheet = true },
                        onOpenLocalPort = { showPortSheet = true },
                        onSetAutoStart = onSetAutoStart,
                        onFlushDnsCache = onFlushDnsCache,
                    )
                }
                item(key = "sync_group") {
                    SyncAndConfigGroupedSection(
                        snapshot = snapshot,
                        syncing = uiState.syncing,
                        hasConflict = uiState.conflictDialog != null,
                        onOpenWebDav = { showSyncSheet = true },
                        onOpenYamlEditor = { showYamlEditorSheet = true },
                        onSetTheme = onSetTheme,
                    )
                }
                item(key = "version_footer") {
                    ConfigVersionFooter(snapshot)
                }
            }
        }
    }

    if (showAddProvider || editingProvider != null) {
        ProviderDetailSheet(
            initial = editingProvider,
            existingIds = existingProviderIds,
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
            onDelete = { id ->
                onRemoveProvider(id)
                editingProvider = null
            },
        )
    }

    if (showTailscaleSheet) {
    TailscaleConfigSheet(
        snapshot = snapshot,
        status = uiState.tailscaleStatus,
            onDismiss = { showTailscaleSheet = false },
        onSave = { enabled, hostname, magic, authKey, ephemeral, acceptRoutes, exitNode, allowLan, controlUrl, upstream ->
            onConfigureTailscale(enabled, hostname, magic, authKey, ephemeral, acceptRoutes, exitNode, allowLan, controlUrl, upstream)
                showTailscaleSheet = false
            },
            onReset = {
                onResetTailscale()
                showTailscaleSheet = false
            },
        )
    }

    if (showSyncSheet) {
        WebDavSyncSheet(
            snapshot = snapshot,
            syncing = uiState.syncing,
            onDismiss = { showSyncSheet = false },
            onRunSync = { act -> onRunSync(act, false) },
            onSave = { baseUrl, remotePath, username, deviceName, password, passphrase, autoSync ->
                onConfigureSync(baseUrl, remotePath, username, deviceName, password, passphrase, autoSync) {
                    showSyncSheet = false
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

    if (showPortSheet) {
        LocalPortSheet(
            initialPort = snapshot.local.mixedPort,
            onDismiss = { showPortSheet = false },
            onSave = { port, onResult ->
                onSaveLocalPort(port, snapshot.local.allowLan, onResult)
            },
        )
    }
}

@Composable
private fun ProvidersGroupedSection(
    providers: List<ProviderViewDto>,
    onRefreshAll: () -> Unit,
    onRefreshOne: (String) -> Unit,
    onToggleEnabled: (String, Boolean) -> Unit,
    onOpenDetail: (ProviderViewDto) -> Unit,
    onOpenAdd: () -> Unit,
) {
    val colors = VaneTheme.colors
    Column(modifier = Modifier.fillMaxWidth()) {
        VaneSectionHeader(
            title = "节点源",
            actionText = if (providers.isNotEmpty()) "全部刷新" else null,
            onAction = onRefreshAll,
        )

        VaneGroupedCard {
            providers.forEach { p ->
                val nowSec = System.currentTimeMillis() / 1000L
                val subtitle = remember(p, nowSec / 30L) {
                    UiHumanizers.formatProviderSubtitle(p, nowSec)
                }
                val expireText = remember(p.usage.expire, nowSec / 60L) {
                    VaneFormatters.formatExpireRemainingCn(p.usage.expire, nowSec)
                }
                val expireColor = when {
                    p.usage.expire <= 0L -> colors.textMuted
                    p.usage.expire <= nowSec || expireText == "已过期" -> colors.danger
                    (p.usage.expire - nowSec) <= 7L * 86400L -> colors.warning
                    else -> colors.textMuted
                }

                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable(role = Role.Button) { onOpenDetail(p) }
                        .padding(horizontal = 16.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(
                                text = p.name,
                                style = VaneTypo.tabular(
                                    size = 15.sp,
                                    weight = FontWeight.Medium,
                                    color = colors.textPrimary,
                                ),
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f, fill = false),
                            )
                            if (p.badge.isNotBlank() && !p.badge.equals(p.name, ignoreCase = true)) {
                                Spacer(Modifier.width(6.dp))
                                Text(
                                    text = p.badge,
                                    style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                    maxLines = 1,
                                )
                            }
                        }
                        Spacer(Modifier.height(3.dp))
                        Text(
                            text = subtitle,
                            style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )

                        if (p.usage.hasTrafficQuota) {
                            val fraction = (p.usage.used.toFloat() / p.usage.total.toFloat()).coerceIn(0f, 1f)
                            val baseBarColor = when {
                                fraction >= 0.95f -> colors.danger
                                fraction >= 0.85f -> colors.warning
                                else -> colors.accent
                            }
                            val barColor = if (p.enabled) baseBarColor else baseBarColor.copy(alpha = 0.45f)

                            Spacer(Modifier.height(7.dp))
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(3.dp)
                                    .clip(RoundedCornerShape(1.5.dp))
                                    .background(colors.cardGroove),
                            ) {
                                if (fraction > 0f) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth(fraction)
                                            .fillMaxHeight()
                                            .clip(RoundedCornerShape(1.5.dp))
                                            .background(barColor),
                                    )
                                }
                            }
                            Spacer(Modifier.height(4.dp))
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                Text(
                                    text = "${VaneFormatters.formatBytes(p.usage.used)} / ${VaneFormatters.formatBytes(p.usage.total)}",
                                    style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f),
                                )
                                if (expireText != null) {
                                    Spacer(Modifier.width(8.dp))
                                    Text(
                                        text = expireText,
                                        style = VaneTypo.tabular(
                                            size = 12.sp,
                                            color = expireColor,
                                        ),
                                        maxLines = 1,
                                    )
                                }
                            }
                        } else if (expireText != null) {
                            Spacer(Modifier.height(3.dp))
                            Text(
                                text = expireText,
                                style = VaneTypo.tabular(
                                    size = 12.sp,
                                    color = expireColor,
                                ),
                                maxLines = 1,
                            )
                        }
                    }

                    Spacer(Modifier.width(10.dp))

                    Box(
                        modifier = Modifier
                            .size(32.dp)
                            .clip(CircleShape)
                            .clickable(role = Role.Button) { onRefreshOne(p.id) },
                        contentAlignment = Alignment.Center,
                    ) {
                        Icon(
                            imageVector = VaneIcons.Refresh,
                            contentDescription = "刷新订阅",
                            tint = colors.textSecondary,
                            modifier = Modifier.size(16.dp),
                        )
                    }

                    Spacer(Modifier.width(6.dp))

                    VaneSwitch(
                        checked = p.enabled,
                        onCheckedChange = { onToggleEnabled(p.id, it) },
                    )
                }

                VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(50.dp)
                    .clickable(role = Role.Button, onClick = onOpenAdd)
                    .padding(horizontal = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "+ 添加订阅源",
                    style = VaneTypo.tabular(
                        size = 15.sp,
                        weight = FontWeight.Medium,
                        color = colors.accent,
                    ),
                )
            }
        }
    }
}

@Composable
private fun NetworkAndTunnelGroupedSection(
    snapshot: SnapshotDto,
    autoStart: Boolean,
    onOpenSplitTunnel: () -> Unit,
    onOpenTailscale: () -> Unit,
    onOpenLocalPort: () -> Unit,
    onSetAutoStart: (Boolean) -> Unit,
    onFlushDnsCache: () -> Unit,
) {
    val colors = VaneTheme.colors
    val splitCount = snapshot.local.splitTunnelApps.size
    val splitValue = if (snapshot.local.splitTunnelMode.equals("include", ignoreCase = true)) {
        "仅代理 $splitCount 个应用"
    } else {
        "排除 $splitCount 个应用"
    }
    val ts = snapshot.local.tailscale
    val tsValue = if (ts.enabled) ts.hostname.ifBlank { "已开启" } else "已关闭"

    Column(modifier = Modifier.fillMaxWidth()) {
        VaneSectionHeader(title = "网络与系统")

        VaneGroupedCard {
            SettingsNavRow(
                title = "本地混合端口",
                value = VaneFormatters.formatLocalPortSummary(snapshot.local.mixedPort, snapshot.local.allowLan),
                onClick = onOpenLocalPort,
            )
            VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)

            SettingsNavRow(
                title = "分应用代理",
                value = splitValue,
                onClick = onOpenSplitTunnel,
            )
            VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)

            SettingsNavRow(
                title = "Tailscale 内网节点",
                value = tsValue,
                onClick = onOpenTailscale,
            )
            VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(50.dp)
                    .padding(horizontal = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "开机自动启动",
                    style = VaneTypo.tabular(size = 15.sp, color = colors.textPrimary),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Spacer(Modifier.width(12.dp))
                VaneSwitch(
                    checked = autoStart,
                    onCheckedChange = onSetAutoStart,
                )
            }
            VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(50.dp)
                    .clickable(role = Role.Button, onClick = onFlushDnsCache)
                    .padding(horizontal = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "清空 DNS 与 Fake-IP 缓存",
                    style = VaneTypo.tabular(
                        size = 15.sp,
                        weight = FontWeight.Normal,
                        color = colors.accent,
                    ),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun LocalPortSheet(
    initialPort: Int,
    onDismiss: () -> Unit,
    onSave: (Int, (Boolean, String) -> Unit) -> Unit,
) {
    val colors = VaneTheme.colors
    var portText by remember(initialPort) { mutableStateOf(initialPort.toString()) }
    var errorText by remember { mutableStateOf<String?>(null) }
    var saving by remember { mutableStateOf(false) }

    ModalBottomSheet(
        onDismissRequest = { if (!saving) onDismiss() },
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
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = "本地混合端口",
                style = VaneTypo.tabular(size = 18.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )
            Text(
                text = "本机应用与系统 HTTP 代理通过此端口接入 Vane。保存后内核会重建隧道并自动切换到新端口。",
                style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
            )
            VaneTextField(
                value = portText,
                onValueChange = { raw ->
                    portText = raw.filter { it in '0'..'9' }.take(5)
                    errorText = null
                },
                label = "混合监听端口（1 - 65535）",
                placeholder = initialPort.toString(),
                asciiMono = true,
                keyboardType = KeyboardType.Number,
            )
            if (errorText != null) {
                Text(
                    text = errorText.orEmpty(),
                    style = VaneTypo.tabular(size = 12.sp, color = colors.danger),
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
            }
            Spacer(Modifier.height(4.dp))
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                VaneButton(
                    text = "取消",
                    onClick = onDismiss,
                    enabled = !saving,
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = if (saving) "应用中…" else "保存并应用",
                    style = VaneButtonStyle.PRIMARY,
                    enabled = !saving && portText.isNotEmpty(),
                    onClick = {
                        val parsed = VaneFormatters.parseLocalPort(portText)
                        if (parsed == null) {
                            errorText = "端口号需在 1 - 65535 之间"
                        } else if (parsed == initialPort) {
                            onDismiss()
                        } else {
                            errorText = null
                            saving = true
                            onSave(parsed) { ok, message ->
                                saving = false
                                if (ok) {
                                    onDismiss()
                                } else {
                                    errorText = message.ifBlank { "修改端口失败" }
                                }
                            }
                        }
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@Composable
private fun SyncAndConfigGroupedSection(
    snapshot: SnapshotDto,
    syncing: Boolean,
    hasConflict: Boolean,
    onOpenWebDav: () -> Unit,
    onOpenYamlEditor: () -> Unit,
    onSetTheme: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    val syncStatus = UiHumanizers.formatWebDavSyncStatus(
        snapshot = snapshot,
        syncing = syncing,
        hasConflict = hasConflict,
    )
    val syncStatusColor = if (!syncing && hasConflict) colors.warning else colors.textSecondary
    val currentTheme = snapshot.local.theme.lowercase().let {
        if (it == "light" || it == "dark") it else "system"
    }

    Column(modifier = Modifier.fillMaxWidth()) {
        VaneSectionHeader(title = "同步与配置")

        VaneGroupedCard {
            SettingsNavRow(
                title = "WebDAV 加密同步",
                value = syncStatus,
                valueColor = syncStatusColor,
                onClick = onOpenWebDav,
            )
            VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)

            SettingsNavRow(
                title = "vane.yaml 配置文件",
                value = "${snapshot.routes.size} 条规则",
                onClick = onOpenYamlEditor,
            )
            VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(50.dp)
                    .padding(horizontal = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "外观主题",
                    style = VaneTypo.tabular(size = 15.sp, color = colors.textPrimary),
                    maxLines = 1,
                    modifier = Modifier.weight(1f),
                )
                Spacer(Modifier.width(12.dp))
                VaneSegmentedControl(
                    options = listOf(
                        "system" to "自动",
                        "light" to "浅色",
                        "dark" to "深色",
                    ),
                    selected = currentTheme,
                    onSelect = onSetTheme,
                    height = 30.dp,
                    onCard = true,
                    modifier = Modifier.width(150.dp),
                )
            }
        }
    }
}

@Composable
private fun SettingsNavRow(
    title: String,
    value: String,
    valueColor: Color = Color.Unspecified,
    onClick: () -> Unit,
) {
    val colors = VaneTheme.colors
    val resolvedValueColor = if (valueColor == Color.Unspecified) colors.textSecondary else valueColor
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(50.dp)
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = title,
            style = VaneTypo.tabular(size = 15.sp, color = colors.textPrimary),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Spacer(Modifier.width(12.dp))
        Text(
            text = value,
            style = VaneTypo.tabular(size = 14.sp, color = resolvedValueColor),
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 188.dp),
        )
        Spacer(Modifier.width(5.dp))
        Icon(
            imageVector = VaneIcons.ChevronRight,
            contentDescription = null,
            tint = colors.chevron,
            modifier = Modifier.size(15.dp),
        )
    }
}

@Composable
private fun ConfigVersionFooter(snapshot: SnapshotDto) {
    val colors = VaneTheme.colors
    Text(
        text = UiHumanizers.formatConfigFooter(snapshot),
        style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
        textAlign = TextAlign.Center,
        modifier = Modifier
            .fillMaxWidth()
            .padding(top = 4.dp, bottom = 12.dp),
    )
}

/**
 * Frictionless Subscription Detail Sheet:
 * - Never exposes raw internal engineering `标识 ID` (auto-derived from name/URL on add, preserved on edit).
 * - Uses a clean borderless segmented groove (`手动 | 6h | 12h | 24h | 72h`) for auto-update cadence.
 * - Scrollable + `navigationBarsPadding()` + `imePadding()` for landscape & soft-keyboard safety.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ProviderDetailSheet(
    initial: ProviderViewDto?,
    existingIds: Set<String>,
    onDismiss: () -> Unit,
    onSave: (id: String, name: String, badge: String, url: String, update: String, enabled: Boolean) -> Unit,
    onDelete: (id: String) -> Unit,
) {
    val colors = VaneTheme.colors
    var name by remember(initial) { mutableStateOf(initial?.name.orEmpty()) }
    var badge by remember(initial) { mutableStateOf(initial?.badge.orEmpty()) }
    var url by remember(initial) { mutableStateOf(initial?.url.orEmpty()) }
    val initialInterval = remember(initial) {
        val raw = initial?.update?.trim().orEmpty()
        when {
            initial == null -> "24h"
            raw == "0" -> ""
            else -> raw
        }
    }
    var updateInterval by remember(initialInterval) { mutableStateOf(initialInterval) }
    val enabled = initial?.enabled ?: true

    val intervalOptions = remember(initialInterval) {
        val standard = listOf(
            "" to "手动",
            "6h" to "6h",
            "12h" to "12h",
            "24h" to "24h",
            "72h" to "72h",
        )
        if (standard.any { it.first.equals(initialInterval, ignoreCase = true) }) {
            standard
        } else {
            standard + (initialInterval to initialInterval)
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
                .navigationBarsPadding()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 18.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = if (initial == null) "添加订阅源" else initial.name,
                    style = VaneTypo.tabular(size = 18.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (initial != null) {
                    Text(
                        text = "删除订阅",
                        style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.Medium, color = colors.danger),
                        modifier = Modifier
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button) { onDelete(initial.id) }
                            .padding(horizontal = 8.dp, vertical = 6.dp),
                    )
                }
            }

            if (initial != null && initial.enabled && initial.lastError.isNotBlank()) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(colors.warningSoft)
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                ) {
                    Text(
                        text = "上次拉取提示：${VaneFormatters.cleanBackendDetail(initial.lastError)}",
                        style = VaneTypo.tabular(size = 12.sp, color = colors.warning),
                    )
                }
            }

            VaneTextField(
                value = url,
                onValueChange = { url = it },
                label = "订阅地址",
                placeholder = "https://...",
                asciiMono = true,
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                VaneTextField(
                    value = name,
                    onValueChange = { name = it },
                    label = "名称（选填）",
                    placeholder = "例如 主力专线",
                    modifier = Modifier.weight(0.62f),
                )
                VaneTextField(
                    value = badge,
                    onValueChange = { badge = it },
                    label = "短标（选填）",
                    placeholder = "主力",
                    modifier = Modifier.weight(0.38f),
                )
            }

            Column {
                Text(
                    text = "自动更新周期",
                    style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                    modifier = Modifier.padding(start = 4.dp, bottom = 5.dp),
                )
                VaneSegmentedControl(
                    options = intervalOptions,
                    selected = intervalOptions.firstOrNull { it.first.equals(updateInterval, ignoreCase = true) }?.first ?: updateInterval,
                    onSelect = { updateInterval = it },
                    height = 34.dp,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            Spacer(Modifier.height(4.dp))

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
                    text = "保存并更新",
                    style = VaneButtonStyle.PRIMARY,
                    enabled = url.trim().isNotEmpty(),
                    onClick = {
                        val finalId = initial?.id?.takeIf { it.isNotBlank() }
                            ?: UiHumanizers.generateProviderId(name, url, existingIds)
                        val finalName = UiHumanizers.defaultProviderName(name, url, finalId)
                        onSave(finalId, finalName, badge, url, updateInterval, enabled)
                    },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TailscaleConfigSheet(
    snapshot: SnapshotDto,
    status: String = "",
    onDismiss: () -> Unit,
    onSave: (enabled: Boolean, hostname: String, magicDnsSuffix: String, authKey: String, ephemeral: Boolean, acceptRoutes: Boolean, exitNode: String, allowLan: Boolean, controlUrl: String, upstream: String) -> Unit,
    onReset: () -> Unit,
) {
    val colors = VaneTheme.colors
    val ts = snapshot.local.tailscale

    var enabled by remember(ts.enabled) { mutableStateOf(ts.enabled) }
    var hostname by remember(ts.hostname) { mutableStateOf(ts.hostname) }
    var magicSuffix by remember(ts.magicDnsSuffix) { mutableStateOf(ts.magicDnsSuffix) }
    var authKeyInput by remember { mutableStateOf("") }
    var ephemeral by remember(ts.ephemeral) { mutableStateOf(ts.ephemeral) }
    var acceptRoutes by remember(ts.acceptRoutes) { mutableStateOf(ts.acceptRoutes) }
    var exitNode by remember(ts.exitNode) { mutableStateOf(ts.exitNode) }
    var allowLan by remember(ts.exitNodeAllowLANAccess) { mutableStateOf(ts.exitNodeAllowLANAccess) }
    var controlUrl by remember(ts.controlUrl) { mutableStateOf(ts.controlUrl) }
    var upstream by remember(ts.upstream) { mutableStateOf(if (ts.upstream == "proxy") "proxy" else "direct") }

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
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "Tailscale 内网节点",
                    style = VaneTypo.tabular(size = 18.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    modifier = Modifier.weight(1f),
                )
                if (ts.credentialStored) {
                    Text(
                        text = "重置身份",
                        style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.Medium, color = colors.danger),
                        modifier = Modifier
                            .clip(RoundedCornerShape(8.dp))
                            .clickable(role = Role.Button, onClick = onReset)
                            .padding(horizontal = 8.dp, vertical = 6.dp),
                    )
                }
            }

            if (status.isNotBlank()) {
                Text(status, style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.accent), modifier = Modifier.padding(horizontal = 4.dp))
            }

            VaneGroupedCard(inSheet = true) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(50.dp)
                        .padding(horizontal = 16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "启用 Tailscale",
                        style = VaneTypo.tabular(size = 15.sp, color = colors.textPrimary),
                        modifier = Modifier.weight(1f),
                    )
                    VaneSwitch(
                        checked = enabled,
                        onCheckedChange = { enabled = it },
                    )
                }
            }

            val hasKey = ts.credentialStored || authKeyInput.isNotBlank()
            Text(
                text = when {
                    !enabled -> if (ts.credentialStored) {
                        "当前已关闭 · Android Keystore 已密封保存凭据，开启后单隧道同时接入内网"
                    } else {
                        "当前已关闭 · 可预先填入 AuthKey 密封保存，开启后免装独立客户端直连 Tailnet"
                    }
                    !hasKey -> "已开启 · 保存后使用浏览器登录 Tailscale，也可填入 AuthKey 免交互"
                    else -> "Tailscale 将使用已保存的认证密钥连接；单隧道同时承载代理与 Tailnet 内网路由"
                },
                style = VaneTypo.tabular(
                    size = 12.sp,
                    color = colors.textSecondary,
                ),
                modifier = Modifier.padding(horizontal = 4.dp),
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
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

            VaneSecretField(
                value = authKeyInput,
                onValueChange = { authKeyInput = it },
                label = "AuthKey（可选，Keystore 硬件密封）",
                placeholder = if (ts.credentialStored) "已密封保存，留空保持不变" else "留空使用浏览器登录，或填入 tskey-auth-...",
            )

            VaneGroupedCard(inSheet = true) {
                Row(
                    modifier = Modifier.fillMaxWidth().height(50.dp).padding(horizontal = 16.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text("前置代理", style = VaneTypo.tabular(size = 15.sp, color = colors.textPrimary), modifier = Modifier.weight(1f))
                    listOf("direct" to "直连", "proxy" to "主出口").forEach { (value, label) ->
                        Text(
                            text = label,
                            style = VaneTypo.tabular(size = 14.sp, weight = if (upstream == value) FontWeight.SemiBold else FontWeight.Normal, color = if (upstream == value) colors.accent else colors.textSecondary),
                            modifier = Modifier.clip(RoundedCornerShape(8.dp)).clickable(role = Role.Button) { upstream = value }.padding(horizontal = 8.dp, vertical = 6.dp),
                        )
                    }
                }
            }

            VaneGroupedCard(inSheet = true) {
                listOf(
                    Triple("临时设备", ephemeral, { v: Boolean -> ephemeral = v }),
                    Triple("接受子网路由", acceptRoutes, { v: Boolean -> acceptRoutes = v }),
                    Triple("出口节点允许访问局域网", allowLan, { v: Boolean -> allowLan = v }),
                ).forEachIndexed { idx, (label, checked, setter) ->
                    if (idx > 0) VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
                    Row(
                        modifier = Modifier.fillMaxWidth().height(50.dp).padding(horizontal = 16.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(label, style = VaneTypo.tabular(size = 15.sp, color = colors.textPrimary), modifier = Modifier.weight(1f))
                        VaneSwitch(checked = checked, onCheckedChange = setter)
                    }
                }
            }

            VaneTextField(
                value = exitNode,
                onValueChange = { exitNode = it.trim() },
                label = "出口节点（可选）",
                placeholder = "设备名或 Tailscale IP，留空不使用",
                asciiMono = true,
            )
            VaneTextField(
                value = controlUrl,
                onValueChange = { controlUrl = it.trim() },
                label = "控制服务器（可选）",
                placeholder = "留空使用 Tailscale 官方",
                asciiMono = true,
            )

            Spacer(Modifier.height(4.dp))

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
                    text = "保存",
                    style = VaneButtonStyle.PRIMARY,
                    onClick = { onSave(enabled, hostname, magicSuffix, authKeyInput, ephemeral, acceptRoutes, exitNode, allowLan, controlUrl, upstream) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun WebDavSyncSheet(
    snapshot: SnapshotDto,
    syncing: Boolean,
    onDismiss: () -> Unit,
    onRunSync: (String) -> Unit,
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
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(
                text = "WebDAV 加密同步",
                style = VaneTypo.tabular(size = 18.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )

            if (sync.configured) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    VaneButton(
                        text = if (syncing) "同步中…" else "智能同步",
                        style = VaneButtonStyle.PRIMARY,
                        enabled = !syncing,
                        onClick = { onRunSync("sync") },
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = "推送",
                        enabled = !syncing,
                        onClick = { onRunSync("push") },
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = "拉取",
                        enabled = !syncing,
                        onClick = { onRunSync("pull") },
                        modifier = Modifier.weight(1f),
                    )
                }
            }

            VaneTextField(
                value = baseUrl,
                onValueChange = { baseUrl = it },
                label = "服务器地址",
                placeholder = "https://dav.example.com/dav",
                asciiMono = true,
            )

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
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
                    label = "远端路径",
                    placeholder = "vane/vane.yaml.enc",
                    asciiMono = true,
                    modifier = Modifier.weight(1f),
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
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
                    label = "端到端加密口令",
                    placeholder = if (sync.hasSecrets) "已保存" else "双端一致口令",
                    modifier = Modifier.weight(1f),
                )
            }

            VaneTextField(
                value = deviceName,
                onValueChange = { deviceName = it },
                label = "设备标识",
                placeholder = "Xiaomi-18-Fold",
                asciiMono = true,
            )

            val lastSyncSubtitle = remember(sync.lastSyncAt, sync.lastRemoteDevice) {
                val rel = VaneFormatters.formatRelativeTimeCn(sync.lastSyncAt)
                if (sync.lastRemoteDevice.isNotBlank()) {
                    "上次同步：$rel · ${sync.lastRemoteDevice}"
                } else {
                    "上次同步：$rel"
                }
            }
            VaneGroupedCard(inSheet = true) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 11.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = "配置变更后自动同步",
                            style = VaneTypo.tabular(size = 15.sp, color = colors.textPrimary),
                        )
                        Spacer(Modifier.height(2.dp))
                        Text(
                            text = lastSyncSubtitle,
                            style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Spacer(Modifier.width(12.dp))
                    VaneSwitch(checked = autoSync, onCheckedChange = { autoSync = it })
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                VaneButton(
                    text = "关闭",
                    onClick = onDismiss,
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = "保存凭据",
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
                text = "同步冲突保护",
                style = VaneTypo.tabular(size = 17.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )
        },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    text = "本机配置与远端设备（${conflict.remoteDevice}）均存在未合并改动。",
                    style = VaneTypo.tabular(size = 14.sp, color = colors.textSecondary),
                )
                Text(
                    text = "选择拉取远端时，系统会自动将本机配置备份为 vane.yaml.bak，确保手写规则零丢失。",
                    style = VaneTypo.tabular(size = 13.sp, color = colors.accent),
                )
            }
        },
        confirmButton = {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                VaneButton(text = "取消", onClick = onDismiss)
                VaneButton(text = "推送本机", onClick = onForcePush)
                VaneButton(text = "备份并拉取", style = VaneButtonStyle.PRIMARY, onClick = onForcePull)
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
        containerColor = colors.sheetBg,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        dragHandle = { VaneSheetDragHandle() },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .fillMaxHeight(0.84f)
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 18.dp)
                .padding(bottom = 18.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "分应用代理 (${selectedSet.size})",
                    style = VaneTypo.tabular(size = 18.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    modifier = Modifier.weight(1f),
                )
                if (selectedSet.isNotEmpty()) {
                    Text(
                        text = "清空选择",
                        style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.Medium, color = colors.accent),
                        modifier = Modifier
                            .clip(RoundedCornerShape(8.dp))
                            .clickable { selectedSet = hashSetOf() }
                            .padding(horizontal = 8.dp, vertical = 6.dp),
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
                height = 34.dp,
                modifier = Modifier.fillMaxWidth(),
            )

            VaneSearchBar(
                query = searchQuery,
                onQueryChange = { searchQuery = it },
                placeholder = "搜索应用名称或包名",
                height = 38.dp,
            )

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "显示系统应用",
                    style = VaneTypo.tabular(size = 14.sp, color = colors.textSecondary),
                    modifier = Modifier.weight(1f),
                )
                VaneSwitch(
                    checked = showSystemApps,
                    onCheckedChange = { showSystemApps = it },
                )
            }

            val appsListState = rememberLazyListState()
            LazyColumn(
                state = appsListState,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .vaneSpringOverscroll(appsListState, inBottomSheet = true),
            ) {
                if (installedApps.isEmpty()) {
                    item(key = "apps_loading", contentType = "loading") {
                        VaneGroupedCard(inSheet = true) {
                            Box(modifier = Modifier.padding(16.dp)) {
                                Text(
                                    text = "正在加载已安装应用…",
                                    style = VaneTypo.tabular(size = 13.sp, color = colors.textMuted),
                                )
                            }
                        }
                    }
                } else {
                    itemsIndexed(
                        items = filteredApps,
                        key = { _, app -> app.packageName },
                        contentType = { _, _ -> "split_app_row" },
                    ) { index, app ->
                        val checked = selectedSet.contains(app.packageName)
                        val shape = groupedItemShape(index, filteredApps.size)
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(shape)
                                .background(colors.sheetSurface),
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable {
                                        selectedSet = HashSet(selectedSet).apply {
                                            if (checked) remove(app.packageName) else add(app.packageName)
                                        }
                                    }
                                    .padding(horizontal = 16.dp, vertical = 10.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                AppIconImage(
                                    packageName = app.packageName,
                                    contentDescription = app.label,
                                    size = 36.dp,
                                    cornerRadius = 9.dp,
                                )
                                Spacer(Modifier.width(12.dp))
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        text = app.label,
                                        style = VaneTypo.tabular(
                                            size = 15.sp,
                                            weight = FontWeight.Normal,
                                            color = colors.textPrimary,
                                        ),
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Text(
                                        text = app.packageName,
                                        style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                Spacer(Modifier.width(10.dp))
                                VaneSwitch(
                                    checked = checked,
                                    onCheckedChange = { next ->
                                        selectedSet = HashSet(selectedSet).apply {
                                            if (next) add(app.packageName) else remove(app.packageName)
                                        }
                                    },
                                )
                            }
                            if (index < filteredApps.lastIndex) {
                                VaneInsetDivider(startIndent = 64.dp, endIndent = 16.dp)
                            }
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
                    text = "保存应用列表",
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
            validMsg = "语法就绪（保存时完整保留注释）"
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
        containerColor = colors.sheetBg,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        dragHandle = { VaneSheetDragHandle() },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .fillMaxHeight(0.84f)
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 18.dp)
                .padding(bottom = 18.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "vane.yaml 配置文件",
                    style = VaneTypo.tabular(size = 18.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    modifier = Modifier.weight(1f),
                )
                Text(
                    text = "重新加载",
                    style = VaneTypo.tabular(size = 14.sp, weight = FontWeight.Medium, color = colors.accent),
                    modifier = Modifier
                        .clip(RoundedCornerShape(8.dp))
                        .clickable { onLoadRawYaml { yamlText = it } }
                        .padding(horizontal = 8.dp, vertical = 6.dp),
                )
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(10.dp))
                    .background(if (validOk) colors.accentSoft else colors.dangerSoft)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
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
                    .clip(RoundedCornerShape(16.dp))
                    .background(colors.sheetSurface)
                    .padding(14.dp),
            ) {
                val yamlScrollState = rememberScrollState()
                BasicTextField(
                    value = yamlText,
                    onValueChange = { yamlText = it },
                    textStyle = VaneTypo.asciiMono(size = 12.sp, color = colors.textPrimary),
                    cursorBrush = SolidColor(colors.accent),
                    modifier = Modifier
                        .fillMaxSize()
                        .vaneSpringOverscroll(yamlScrollState, inBottomSheet = true)
                        .verticalScroll(yamlScrollState),
                )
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
                    text = "校验",
                    onClick = {
                        onValidateYaml(yamlText) { ok, msg ->
                            validOk = ok
                            validMsg = msg
                        }
                    },
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = "保存应用",
                    style = VaneButtonStyle.PRIMARY,
                    enabled = loaded && validOk,
                    onClick = { onSaveRawYaml(yamlText) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}
