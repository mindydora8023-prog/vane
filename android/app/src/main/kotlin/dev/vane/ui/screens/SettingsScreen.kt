package dev.vane.ui.screens

// Settings screen, aligned with core/api capabilities and Xiaomi 18 Fold's 3 postures:
//   - ExpandedLandscape (860x608): 2-column section rail + body
//   - ExpandedPortrait (608x860) & CompactPortrait (425x623): horizontal section pill bar + full-width body
//   - SplitTunnelSection uses a SINGLE LazyColumn (zero nested scroll crash/jank!)
//   - DevNetSection renders real DevNetView fields (enabled, tailscaleRunning, suffix, peerCount, lanBypassCount, ruleCount)
//   - SyncSection supports testing unsaved drafts & clearing sync config
//   - ProxySection includes tunStrictDns; GeneralSection includes local+shared theme & speedTestIntervalSec

import android.content.Intent
import android.provider.Settings
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import dev.vane.ui.theme.VaneAppIcon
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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.InstalledApp
import dev.vane.data.SyncConfig
import dev.vane.data.SyncDiffItem
import dev.vane.state.SettingsSection
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.FoldLayoutMode
import dev.vane.ui.theme.LocalBottomInset
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneButton
import dev.vane.ui.theme.VaneButtonVariant
import dev.vane.ui.theme.VaneCaption
import dev.vane.ui.theme.VaneCard
import dev.vane.ui.theme.VaneConfirmDialog
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneKeyValue
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneRule
import dev.vane.ui.theme.VaneSearchBar
import dev.vane.ui.theme.VaneSecretField
import dev.vane.ui.theme.VaneSectionHeader
import dev.vane.ui.theme.VaneSegmentedControl
import dev.vane.ui.theme.VaneSubtitle
import dev.vane.ui.theme.VaneSwitch
import dev.vane.ui.theme.VaneTextField
import dev.vane.ui.theme.VaneTnumCaption
import dev.vane.ui.theme.VaneTnumLabel
import dev.vane.ui.theme.formatRelativeTime
import org.json.JSONObject

fun settingsSectionsFor(state: VaneUiState): List<SettingsSection> = buildList {
    if (state.snapshot.capabilities.appSplitTunnel) add(SettingsSection.SplitTunnel)
    if (state.snapshot.tailnet.supported) add(SettingsSection.Tailnet)
    add(SettingsSection.Sync)
    add(SettingsSection.DevNet)
    add(SettingsSection.Proxy)
    add(SettingsSection.General)
}

private fun sectionIcon(section: SettingsSection): ImageVector = when (section) {
    SettingsSection.SplitTunnel -> VaneIcons.Apps
    SettingsSection.Tailnet -> VaneIcons.Shield
    SettingsSection.Sync -> VaneIcons.Cloud
    SettingsSection.DevNet -> VaneIcons.Network
    SettingsSection.Proxy -> VaneIcons.Globe
    SettingsSection.General -> VaneIcons.Settings
}

@Composable
fun SettingsScreen(
    state: VaneUiState,
    layoutMode: FoldLayoutMode,
    onSelectSection: (SettingsSection) -> Unit,
    onSaveSplitTunnel: (String, List<String>, Boolean) -> Unit,
    onRebuildTunnel: () -> Unit,
    onRefreshApps: () -> Unit,
    onSaveSync: (JSONObject, String) -> Unit,
    onClearSync: () -> Unit,
    onBackupSync: () -> Unit,
    onOpenRestorePreview: () -> Unit,
    onDismissRestorePreview: () -> Unit,
    onRestoreSync: (String) -> Unit,
    onTestSync: (JSONObject?) -> Unit,
    onResolveConflict: (String) -> Unit,
    onUndoSync: () -> Unit,
    onRefreshDevNet: () -> Unit,
    onPatchLocal: (JSONObject, String) -> Unit,
    onPatchShared: (JSONObject, String) -> Unit,
    onFlushCache: () -> Unit,
    onSetAutoStartOnBoot: (Boolean) -> Unit,
    onUpdateRuleAssets: () -> Unit,
    onSaveTailnet: (Boolean, String, String) -> Unit,
    onSaveTailnetKey: (String) -> Unit,
    onClearTailnetKey: () -> Unit,
    onResetTailnet: () -> Unit,
    onRefreshTailnet: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    val bottomInset = LocalBottomInset.current
    val sections = remember(state.snapshot.capabilities.appSplitTunnel, state.snapshot.tailnet.supported) {
        settingsSectionsFor(state)
    }
    val current = if (state.settingsSection in sections) state.settingsSection else sections.first()
    val twoPane = layoutMode == FoldLayoutMode.ExpandedLandscape
    var portraitDetailOpen by remember { mutableStateOf(false) }

    if (twoPane) {
        Row(modifier.fillMaxSize()) {
            Column(
                Modifier
                    .width(204.dp)
                    .fillMaxHeight()
                    .background(colors.surface)
                    .padding(start = 10.dp, end = 10.dp, top = 10.dp, bottom = 10.dp + bottomInset),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                sections.forEach { section ->
                    val active = section == current
                    val shape = RoundedCornerShape(8.dp)
                    Row(
                        Modifier
                            .fillMaxWidth()
                            .clip(shape)
                            .background(if (active) colors.accentSoft else Color.Transparent, shape)
                            .clickable { onSelectSection(section) }
                            .padding(horizontal = 10.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(
                            sectionIcon(section),
                            contentDescription = null,
                            tint = if (active) colors.accent else colors.textMuted,
                            modifier = Modifier.size(16.dp),
                        )
                        Spacer(Modifier.width(9.dp))
                        Text(
                            section.label,
                            style = VaneLabel.copy(
                                fontSize = 13.sp,
                                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                            ),
                            color = if (active) colors.accent else colors.textMuted,
                            maxLines = 1,
                        )
                    }
                }
            }
            Box(Modifier.width(1.dp).fillMaxHeight().background(colors.border))
            SectionBody(
                section = current,
                state = state,
                onSaveSplitTunnel = onSaveSplitTunnel,
                onRebuildTunnel = onRebuildTunnel,
                onRefreshApps = onRefreshApps,
                onSaveSync = onSaveSync,
                onClearSync = onClearSync,
                onBackupSync = onBackupSync,
                onOpenRestorePreview = onOpenRestorePreview,
                onDismissRestorePreview = onDismissRestorePreview,
                onRestoreSync = onRestoreSync,
                onTestSync = onTestSync,
                onResolveConflict = onResolveConflict,
                onUndoSync = onUndoSync,
                onRefreshDevNet = onRefreshDevNet,
                onPatchLocal = onPatchLocal,
                onPatchShared = onPatchShared,
                onFlushCache = onFlushCache,
                onSetAutoStartOnBoot = onSetAutoStartOnBoot,
                onUpdateRuleAssets = onUpdateRuleAssets,
                onSaveTailnet = onSaveTailnet,
                onSaveTailnetKey = onSaveTailnetKey,
                onClearTailnetKey = onClearTailnetKey,
                onResetTailnet = onResetTailnet,
                onRefreshTailnet = onRefreshTailnet,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
        }
    } else if (!portraitDetailOpen) {
        // Stash / Surge vertical grouped settings menu — zero horizontal scrolling!
        val networkSections = sections.filter {
            it == SettingsSection.SplitTunnel ||
                it == SettingsSection.Proxy ||
                it == SettingsSection.DevNet ||
                it == SettingsSection.Tailnet
        }
        val otherSections = sections.filter {
            it == SettingsSection.Sync || it == SettingsSection.General
        }
        val horizontalPad = if (layoutMode == FoldLayoutMode.CompactPortrait) 14.dp else 18.dp

        LazyColumn(
            modifier = modifier.fillMaxSize().background(colors.bg),
            contentPadding = PaddingValues(
                start = horizontalPad,
                end = horizontalPad,
                top = 14.dp,
                bottom = 18.dp + bottomInset,
            ),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            if (networkSections.isNotEmpty()) {
                item(key = "hdr_net") {
                    VaneSectionHeader("网络与代理")
                }
                item(key = "card_net") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.fillMaxWidth()) {
                            networkSections.forEachIndexed { idx, section ->
                                if (idx > 0) VaneRule()
                                SettingsMenuRow(
                                    section = section,
                                    summary = sectionSummary(section, state),
                                    attention = false,
                                    onClick = {
                                        onSelectSection(section)
                                        portraitDetailOpen = true
                                    },
                                )
                            }
                        }
                    }
                }
            }
            if (otherSections.isNotEmpty()) {
                item(key = "hdr_other") {
                    VaneSectionHeader("同步与偏好")
                }
                item(key = "card_other") {
                    VaneCard(Modifier.fillMaxWidth()) {
                        Column(Modifier.fillMaxWidth()) {
                            otherSections.forEachIndexed { idx, section ->
                                if (idx > 0) VaneRule()
                                SettingsMenuRow(
                                    section = section,
                                    summary = sectionSummary(section, state),
                                    attention = section == SettingsSection.Sync && state.snapshot.sync.conflict != null,
                                    onClick = {
                                        onSelectSection(section)
                                        portraitDetailOpen = true
                                    },
                                )
                            }
                        }
                    }
                }
            }
        }
    } else {
        BackHandler { portraitDetailOpen = false }
        Column(modifier.fillMaxSize()) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .background(colors.surface)
                    .clickable { portraitDetailOpen = false }
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Icon(VaneIcons.ArrowBack, contentDescription = "返回设置", tint = colors.accent, modifier = Modifier.size(16.dp))
                Text(
                    current.label,
                    style = VaneBody.copy(fontSize = 14.5.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
            }
            VaneRule()

            SectionBody(
                section = current,
                state = state,
                onSaveSplitTunnel = onSaveSplitTunnel,
                onRebuildTunnel = onRebuildTunnel,
                onRefreshApps = onRefreshApps,
                onSaveSync = onSaveSync,
                onClearSync = onClearSync,
                onBackupSync = onBackupSync,
                onOpenRestorePreview = onOpenRestorePreview,
                onDismissRestorePreview = onDismissRestorePreview,
                onRestoreSync = onRestoreSync,
                onTestSync = onTestSync,
                onResolveConflict = onResolveConflict,
                onUndoSync = onUndoSync,
                onRefreshDevNet = onRefreshDevNet,
                onPatchLocal = onPatchLocal,
                onPatchShared = onPatchShared,
                onFlushCache = onFlushCache,
                onSetAutoStartOnBoot = onSetAutoStartOnBoot,
                onUpdateRuleAssets = onUpdateRuleAssets,
                onSaveTailnet = onSaveTailnet,
                onSaveTailnetKey = onSaveTailnetKey,
                onClearTailnetKey = onClearTailnetKey,
                onResetTailnet = onResetTailnet,
                onRefreshTailnet = onRefreshTailnet,
                modifier = Modifier.weight(1f).fillMaxWidth(),
            )
        }
    }
}

private fun sectionSummary(section: SettingsSection, state: VaneUiState): String = when (section) {
    SettingsSection.SplitTunnel -> {
        val local = state.settings.local
        val rawList = if (local.splitTunnelMode == "include") local.includedApps else local.excludedApps
        val count = if (state.appsLoaded) {
            val installed = state.installedApps.mapTo(HashSet(state.installedApps.size)) { it.packageName }
            rawList.count { it in installed }
        } else {
            rawList.size
        }
        val modeLabel = if (local.splitTunnelMode == "include") "仅代理名单" else "绕过直连"
        "$modeLabel · 已选 $count 个"
    }
    SettingsSection.Tailnet -> {
        val t = state.snapshot.tailnet
        when {
            !t.enabled -> "未启用"
            t.active -> if (t.hostname.isNotEmpty()) "已连通 · ${t.hostname}" else "已连通"
            else -> "等待连通"
        }
    }
    SettingsSection.Sync -> {
        val s = state.snapshot.sync
        when {
            s.conflict != null -> "发现云端冲突，点击处理"
            state.syncConfig.configured -> if (state.syncConfig.autoSync) "已配置 · 自动同步" else "已配置 · 手动同步"
            else -> "WebDAV 端到端加密备份"
        }
    }
    SettingsSection.DevNet -> {
        val d = state.snapshot.devnet
        if (d.enabled) "已启用 · ${d.ruleCount} 条规则" else "未启用"
    }
    SettingsSection.Proxy -> {
        val local = state.settings.local
        "端口 ${local.mixedPort} · ${if (local.tunStrictDns) "严格 DNS" else "普通 DNS"}"
    }
    SettingsSection.General -> {
        val theme = state.settings.local.themeOverride.ifEmpty { state.settings.general.theme }
        val themeLabel = when (theme) {
            "light" -> "浅色外观"
            "dark" -> "深色外观"
            else -> "跟随系统"
        }
        val boot = if (state.autoStartOnBoot) " · 开机自启" else ""
        "$themeLabel$boot"
    }
}

@Composable
private fun SettingsMenuRow(
    section: SettingsSection,
    summary: String,
    attention: Boolean,
    onClick: () -> Unit,
) {
    val colors = LocalVaneColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 13.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(
            Modifier
                .size(32.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(colors.raised),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                sectionIcon(section),
                contentDescription = null,
                tint = colors.accent,
                modifier = Modifier.size(16.dp),
            )
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(
                    section.label,
                    style = VaneBody.copy(fontSize = 14.5.sp, fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                    maxLines = 1,
                )
                if (attention) {
                    Box(Modifier.size(7.dp).background(colors.warn, RoundedCornerShape(999.dp)))
                }
            }
            Text(
                summary,
                style = VaneTnumCaption,
                color = if (attention) colors.warn else colors.textFaint,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
        Icon(VaneIcons.ChevronRight, contentDescription = null, tint = colors.textFaint, modifier = Modifier.size(15.dp))
    }
}

@Composable
private fun SectionBody(
    section: SettingsSection,
    state: VaneUiState,
    onSaveSplitTunnel: (String, List<String>, Boolean) -> Unit,
    onRebuildTunnel: () -> Unit,
    onRefreshApps: () -> Unit,
    onSaveSync: (JSONObject, String) -> Unit,
    onClearSync: () -> Unit,
    onBackupSync: () -> Unit,
    onOpenRestorePreview: () -> Unit,
    onDismissRestorePreview: () -> Unit,
    onRestoreSync: (String) -> Unit,
    onTestSync: (JSONObject?) -> Unit,
    onResolveConflict: (String) -> Unit,
    onUndoSync: () -> Unit,
    onRefreshDevNet: () -> Unit,
    onPatchLocal: (JSONObject, String) -> Unit,
    onPatchShared: (JSONObject, String) -> Unit,
    onFlushCache: () -> Unit,
    onSetAutoStartOnBoot: (Boolean) -> Unit,
    onUpdateRuleAssets: () -> Unit,
    onSaveTailnet: (Boolean, String, String) -> Unit,
    onSaveTailnetKey: (String) -> Unit,
    onClearTailnetKey: () -> Unit,
    onResetTailnet: () -> Unit,
    onRefreshTailnet: () -> Unit,
    modifier: Modifier = Modifier,
) {
    if (section == SettingsSection.SplitTunnel) {
        // Rendered directly with its own LazyColumn — zero nested scroll!
        SplitTunnelSection(
            state = state,
            onSave = onSaveSplitTunnel,
            onRebuild = onRebuildTunnel,
            onRefreshApps = onRefreshApps,
            modifier = modifier,
        )
        return
    }

    val bottomInset = LocalBottomInset.current
    Column(
        modifier
            .verticalScroll(rememberScrollState())
            .padding(start = 14.dp, end = 14.dp, top = 14.dp, bottom = 14.dp + bottomInset),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        when (section) {
            SettingsSection.SplitTunnel -> Unit
            SettingsSection.Tailnet -> TailnetSection(
                state = state,
                onSave = onSaveTailnet,
                onSaveKey = onSaveTailnetKey,
                onClearKey = onClearTailnetKey,
                onReset = onResetTailnet,
                onRefresh = onRefreshTailnet,
            )
            SettingsSection.Sync -> SyncSection(
                state = state,
                onSave = onSaveSync,
                onClear = onClearSync,
                onBackup = onBackupSync,
                onOpenRestore = onOpenRestorePreview,
                onDismissRestore = onDismissRestorePreview,
                onRestore = onRestoreSync,
                onTest = onTestSync,
                onResolve = onResolveConflict,
                onUndo = onUndoSync,
            )
            SettingsSection.DevNet -> DevNetSection(state, onRefresh = onRefreshDevNet)
            SettingsSection.Proxy -> ProxySection(
                state = state,
                onPatchLocal = onPatchLocal,
                onFlushCache = onFlushCache,
            )
            SettingsSection.General -> GeneralSection(
                state,
                onPatchLocal = onPatchLocal,
                onPatchShared = onPatchShared,
                onSetAutoStartOnBoot = onSetAutoStartOnBoot,
                onUpdateRuleAssets = onUpdateRuleAssets,
            )
        }
        Spacer(Modifier.height(10.dp))
    }
}

// --- built-in tailnet --------------------------------------------------------

@Composable
private fun TailnetSection(
    state: VaneUiState,
    onSave: (Boolean, String, String) -> Unit,
    onSaveKey: (String) -> Unit,
    onClearKey: () -> Unit,
    onReset: () -> Unit,
    onRefresh: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val tailnet = state.snapshot.tailnet
    var hostname by remember(tailnet.hostname) { mutableStateOf(tailnet.hostname) }
    var suffix by remember(tailnet.suffix) { mutableStateOf(tailnet.suffix) }
    var authKey by remember { mutableStateOf("") }
    var confirmReset by remember { mutableStateOf(false) }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("内置 Tailscale 节点", style = VaneSubtitle, color = colors.text)
                    Text("仅分流 100.64.0.0/10 与 *.ts.net · 公网仍走代理", style = VaneCaption, color = colors.textFaint)
                }
                VaneBadge("仅本机", colors.textMuted, colors.raised)
            }

            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("启用内置 Tailscale", style = VaneBody, color = colors.text)
                    Text("切换后立即应用", style = VaneCaption, color = colors.textFaint)
                }
                VaneSwitch(
                    checked = tailnet.enabled,
                    enabled = state.busy == null,
                    onCheckedChange = { next ->
                        onSave(next, hostname, suffix)
                    },
                )
            }

            BoxWithConstraints(Modifier.fillMaxWidth()) {
                if (maxWidth >= 450.dp) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        VaneTextField(
                            value = hostname,
                            onValueChange = { hostname = it },
                            label = "设备名",
                            placeholder = "vane-phone",
                            modifier = Modifier.weight(0.9f),
                        )
                        VaneTextField(
                            value = suffix,
                            onValueChange = { suffix = it },
                            label = "Tailnet 后缀",
                            placeholder = "tailabc123.ts.net",
                            modifier = Modifier.weight(1.1f),
                        )
                    }
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        VaneTextField(
                            value = hostname,
                            onValueChange = { hostname = it },
                            label = "设备名",
                            placeholder = "vane-phone",
                            modifier = Modifier.fillMaxWidth(),
                        )
                        VaneTextField(
                            value = suffix,
                            onValueChange = { suffix = it },
                            label = "Tailnet 后缀",
                            placeholder = "tailabc123.ts.net",
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }

            val deviceDirty = hostname.trim() != tailnet.hostname || suffix.trim() != tailnet.suffix
            VaneButton(
                text = "保存设备配置",
                variant = VaneButtonVariant.Primary,
                enabled = state.busy == null && deviceDirty,
                onClick = { onSave(tailnet.enabled, hostname, suffix) },
            )
        }
    }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("认证凭据", style = VaneSubtitle, color = colors.text, modifier = Modifier.weight(1f))
                VaneBadge(
                    if (tailnet.credentialStored) "已安全保存" else "未设置",
                    colors.textMuted,
                    colors.raised,
                )
            }
            Text(
                "Auth Key 经 Keystore 加密存储于 :vpn 进程，界面不会回显明文",
                style = VaneCaption,
                color = colors.textFaint,
            )

            VaneSecretField(
                value = authKey,
                onValueChange = { authKey = it },
                label = "Auth Key",
                placeholder = "tskey-auth-…",
                modifier = Modifier.fillMaxWidth(),
            )

            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                VaneButton(
                    text = "保存 Auth Key",
                    variant = VaneButtonVariant.Primary,
                    enabled = state.busy == null && authKey.isNotBlank(),
                    onClick = {
                        onSaveKey(authKey)
                        authKey = ""
                    },
                )
                VaneButton(
                    text = "清除凭据",
                    variant = VaneButtonVariant.Secondary,
                    enabled = state.busy == null && tailnet.credentialStored,
                    onClick = onClearKey,
                )
            }
        }
    }

    val status = state.tailnetStatus
    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("运行状态", style = VaneSubtitle, color = colors.text, modifier = Modifier.weight(1f))
                VaneBadge(
                    when (status.status) {
                        "running" -> "运行中"
                        "waiting-credential" -> "待录入 Key"
                        "no-suffix" -> "待填后缀"
                        "engine-stopped" -> "引擎未运行"
                        "error" -> "未连通"
                        else -> if (tailnet.active) "已就绪" else "未启用"
                    },
                    if (status.running) colors.ok else colors.textMuted,
                    if (status.running) colors.okSoft else colors.raised,
                )
            }
            if (status.selfIp.isNotEmpty()) {
                VaneKeyValue("本机地址", status.selfIp, monoValue = true)
            }
            val detail = if (status.tailnet.error.isNotEmpty()) status.tailnet.error else tailnet.error
            if (detail.isNotEmpty()) {
                Text(detail, style = VaneCaption, color = colors.danger)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                VaneButton(
                    text = if (state.busy == "检查 tailnet") "检查中…" else "检查连通性",
                    icon = VaneIcons.Refresh,
                    enabled = state.busy == null,
                    onClick = onRefresh,
                )
                VaneButton(
                    text = "重置节点身份",
                    variant = VaneButtonVariant.Danger,
                    enabled = state.busy == null,
                    onClick = { confirmReset = true },
                )
            }
        }
    }

    if (confirmReset) {
        VaneConfirmDialog(
            title = "重置 Tailscale 节点身份",
            message = "这会删除本机的节点密钥与 Auth Key，下次将注册为全新设备；旧设备需到 Tailscale 管理台手动移除。",
            confirmLabel = "确认重置",
            onConfirm = {
                confirmReset = false
                onReset()
            },
            onDismiss = { confirmReset = false },
        )
    }
}

// --- split tunnel (single LazyColumn, zero nested scroll) ---------------------

@Composable
private fun SplitTunnelSection(
    state: VaneUiState,
    onSave: (String, List<String>, Boolean) -> Unit,
    onRebuild: () -> Unit,
    onRefreshApps: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = LocalVaneColors.current
    var mode by remember(state.settings.local.splitTunnelMode) {
        mutableStateOf(state.settings.local.splitTunnelMode)
    }
    var selected by remember(state.settings.local.splitTunnelMode, state.settings.local.activeApps) {
        mutableStateOf(state.settings.local.activeApps.toSet())
    }
    var query by remember { mutableStateOf("") }
    var showSystem by remember { mutableStateOf(false) }
    val self = "dev.vane.android"

    // Cluster apps based on the saved set for this mode so rows do not jump mid-tap,
    // and re-cluster cleanly on screen open, mode switch, and right after saving.
    val savedAppsForMode = remember(mode, state.settings.local.includedApps, state.settings.local.excludedApps) {
        (if (mode == "include") state.settings.local.includedApps else state.settings.local.excludedApps).toSet()
    }

    val installedPkgSet = remember(state.installedApps) {
        state.installedApps.mapTo(HashSet(state.installedApps.size)) { it.packageName }
    }
    val visibleSelectedCount = if (state.appsLoaded) selected.count { it in installedPkgSet } else selected.size
    val uninstalledSelectedCount = if (state.appsLoaded) (selected.size - visibleSelectedCount).coerceAtLeast(0) else 0

    val (checkedApps, uncheckedApps) = remember(state.installedApps, savedAppsForMode, showSystem, query) {
        val filtered = state.installedApps
            .filter { showSystem || !it.system || (it.packageName in savedAppsForMode) }
            .filter {
                query.isBlank() ||
                    it.label.contains(query, ignoreCase = true) ||
                    it.packageName.contains(query, ignoreCase = true)
            }
        val checked = filtered
            .filter { it.packageName in savedAppsForMode }
            .sortedBy { it.label.lowercase() }
        val unchecked = filtered
            .filter { it.packageName !in savedAppsForMode }
            .sortedBy { it.label.lowercase() }
        checked to unchecked
    }

    Column(modifier.fillMaxSize()) {
        LazyColumn(
            modifier = Modifier.weight(1f).fillMaxWidth(),
            contentPadding = PaddingValues(14.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            item(key = "split_header") {
                VaneCard(Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text("分应用代理", style = VaneSubtitle, color = colors.text)
                                Text(
                                    if (mode == "include") "仅勾选的应用走 VPN，其余直连" else "勾选的应用直连，其余走 VPN",
                                    style = VaneCaption,
                                    color = colors.textFaint,
                                )
                            }
                            VaneBadge("仅本机", colors.textMuted, colors.raised)
                        }

                        VaneSegmentedControl(
                            selected = mode,
                            options = listOf("exclude" to "绕过直连", "include" to "仅代理名单"),
                            onSelect = { value ->
                                mode = value
                                selected = (if (value == "include") {
                                    state.settings.local.includedApps
                                } else {
                                    state.settings.local.excludedApps
                                }).toSet()
                            },
                            modifier = Modifier.fillMaxWidth(),
                        )

                        VaneSearchBar(
                            value = query,
                            onValueChange = { query = it },
                            placeholder = "搜索应用名或包名…",
                        )

                        Row(
                            Modifier.fillMaxWidth().padding(vertical = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text("显示系统应用", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
                            VaneSwitch(
                                checked = showSystem,
                                onCheckedChange = { showSystem = it },
                            )
                        }

                        Row(
                            Modifier
                                .fillMaxWidth()
                                .background(colors.bg, RoundedCornerShape(8.dp))
                                .border(1.dp, colors.border, RoundedCornerShape(8.dp))
                                .padding(horizontal = 10.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text("Vane 自身", style = VaneLabel, color = colors.textMuted)
                                Text(self, style = VaneMono.copy(fontSize = 10.sp), color = colors.textFaint)
                            }
                            VaneBadge("强制直连防环路", colors.textMuted, colors.raised)
                        }
                    }
                }
            }

            if (state.appsLoading) {
                item(key = "apps_loading") {
                    Text("正在读取已安装应用…", style = VaneCaption, color = colors.textFaint)
                }
            } else if (state.installedApps.isEmpty()) {
                item(key = "apps_empty") {
                    Row(
                        Modifier.fillMaxWidth().padding(vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            "未获取到应用列表，请授予读取应用权限后点“刷新列表”",
                            style = VaneCaption,
                            color = colors.warn,
                            modifier = Modifier.weight(1f),
                        )
                        VaneButton(
                            text = "刷新列表",
                            icon = VaneIcons.Refresh,
                            variant = VaneButtonVariant.Secondary,
                            compact = true,
                            enabled = !state.appsLoading,
                            onClick = onRefreshApps,
                        )
                    }
                }
            } else if (checkedApps.isEmpty() && uncheckedApps.isEmpty()) {
                item(key = "apps_nomatch") {
                    Row(
                        Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text("没有匹配的应用", style = VaneCaption, color = colors.textFaint, modifier = Modifier.weight(1f))
                        VaneButton(
                            text = "刷新列表",
                            icon = VaneIcons.Refresh,
                            variant = VaneButtonVariant.Ghost,
                            compact = true,
                            enabled = !state.appsLoading,
                            onClick = onRefreshApps,
                        )
                    }
                }
            } else {
                if (checkedApps.isEmpty()) {
                    item(key = "apps_refresh_row") {
                        Row(
                            Modifier.fillMaxWidth().padding(top = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                "应用列表 (${uncheckedApps.size})",
                                style = VaneTnumLabel.copy(fontWeight = FontWeight.SemiBold),
                                color = colors.textMuted,
                                modifier = Modifier.weight(1f),
                            )
                            VaneButton(
                                text = if (state.appsLoading) "读取中…" else "刷新列表",
                                icon = VaneIcons.Refresh,
                                variant = VaneButtonVariant.Ghost,
                                compact = true,
                                enabled = !state.appsLoading,
                                onClick = onRefreshApps,
                            )
                        }
                    }
                }
                if (checkedApps.isNotEmpty()) {
                    item(key = "apps_checked_header") {
                        Row(
                            Modifier.fillMaxWidth().padding(top = 4.dp, bottom = 2.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                "已勾选 (${checkedApps.size})",
                                style = VaneTnumLabel.copy(fontWeight = FontWeight.SemiBold),
                                color = colors.accent,
                                modifier = Modifier.weight(1f),
                            )
                            VaneButton(
                                text = if (state.appsLoading) "读取中…" else "刷新列表",
                                icon = VaneIcons.Refresh,
                                variant = VaneButtonVariant.Ghost,
                                compact = true,
                                enabled = !state.appsLoading,
                                onClick = onRefreshApps,
                            )
                        }
                    }
                    item(key = "apps_checked_card") {
                        VaneCard(Modifier.fillMaxWidth()) {
                            Column(Modifier.fillMaxWidth()) {
                                checkedApps.forEachIndexed { idx, app ->
                                    if (idx > 0) VaneRule()
                                    AppRow(
                                        app = app,
                                        checked = app.packageName in selected,
                                        onToggle = { checked ->
                                            selected = if (checked) selected + app.packageName else selected - app.packageName
                                        },
                                    )
                                }
                            }
                        }
                    }
                }
                if (uncheckedApps.isNotEmpty()) {
                    item(key = "apps_unchecked_header") {
                        Text(
                            "未勾选 (${uncheckedApps.size})",
                            style = VaneTnumLabel.copy(fontWeight = FontWeight.SemiBold),
                            color = colors.textMuted,
                            modifier = Modifier.padding(top = 6.dp, bottom = 2.dp),
                        )
                    }
                    item(key = "apps_unchecked_card") {
                        VaneCard(Modifier.fillMaxWidth()) {
                            Column(Modifier.fillMaxWidth()) {
                                uncheckedApps.forEachIndexed { idx, app ->
                                    if (idx > 0) VaneRule()
                                    AppRow(
                                        app = app,
                                        checked = app.packageName in selected,
                                        onToggle = { checked ->
                                            selected = if (checked) selected + app.packageName else selected - app.packageName
                                        },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }

        VaneRule()
        val bottomInset = LocalBottomInset.current
        Row(
            Modifier
                .fillMaxWidth()
                .background(colors.surface)
                .padding(start = 14.dp, end = 14.dp, top = 10.dp, bottom = 10.dp + bottomInset),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Column(Modifier.weight(1f)) {
                Text(
                    "已选 $visibleSelectedCount 个",
                    style = VaneTnumLabel,
                    color = colors.textMuted,
                )
                if (uninstalledSelectedCount > 0) {
                    Text(
                        "另有 $uninstalledSelectedCount 个已卸载应用，保存时自动清理",
                        style = VaneCaption,
                        color = colors.textFaint,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            val cleanedSelection = if (state.appsLoaded) {
                selected.filter { it in installedPkgSet }
            } else {
                selected.toList()
            }
            VaneButton(
                text = if (state.tunnelActive) "保存并生效" else "保存",
                variant = VaneButtonVariant.Primary,
                onClick = { onSave(mode, cleanedSelection, state.tunnelActive) },
            )
        }
    }
}

@Composable
private fun AppRow(app: InstalledApp, checked: Boolean, onToggle: (Boolean) -> Unit) {
    val colors = LocalVaneColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .clickable { onToggle(!checked) }
            .padding(start = 4.dp, end = 12.dp, top = 5.dp, bottom = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Checkbox(
            checked = checked,
            onCheckedChange = onToggle,
            colors = CheckboxDefaults.colors(checkedColor = colors.accent, uncheckedColor = colors.borderStrong, checkmarkColor = colors.accentFg),
        )
        VaneAppIcon(packageName = app.packageName, size = 28.dp)
        Column(Modifier.weight(1f)) {
            Text(app.label, style = VaneBody.copy(fontSize = 13.sp), color = colors.text, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(app.packageName, style = VaneMono.copy(fontSize = 10.sp), color = colors.textFaint, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (app.system) {
            VaneBadge("系统", colors.textFaint, colors.raised)
        }
    }
}

// --- sync --------------------------------------------------------------------

@Composable
private fun SyncSection(
    state: VaneUiState,
    onSave: (JSONObject, String) -> Unit,
    onClear: () -> Unit,
    onBackup: () -> Unit,
    onOpenRestore: () -> Unit,
    onDismissRestore: () -> Unit,
    onRestore: (String) -> Unit,
    onTest: (JSONObject?) -> Unit,
    onResolve: (String) -> Unit,
    onUndo: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val config: SyncConfig = state.syncConfig

    var url by remember(config.url) { mutableStateOf(config.url) }
    var path by remember(config.remotePath) { mutableStateOf(config.remotePath.ifEmpty { "/vane/shared.vane.enc" }) }
    var user by remember(config.username) { mutableStateOf(config.username) }
    var password by remember { mutableStateOf("") }
    var passphrase by remember { mutableStateOf("") }
    var device by remember(config.deviceName) { mutableStateOf(config.deviceName.ifEmpty { "Xiaomi 18 Fold" }) }
    var autoSync by remember(config.autoSync) { mutableStateOf(config.autoSync) }
    var confirmClear by remember { mutableStateOf(false) }

    fun buildPayload(): JSONObject {
        val body = JSONObject()
            .put("url", url.trim())
            .put("remotePath", path.trim())
            .put("username", user.trim())
            .put("deviceName", device.trim())
            .put("autoSync", autoSync)
        if (password.isNotEmpty()) body.put("password", password)
        if (passphrase.isNotEmpty()) body.put("passphrase", passphrase)
        return body
    }

    val dirty = url.trim() != config.url ||
        path.trim() != config.remotePath.ifEmpty { "/vane/shared.vane.enc" } ||
        user.trim() != config.username ||
        password.isNotEmpty() ||
        passphrase.isNotEmpty()

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("WebDAV 加密同步", style = VaneSubtitle, color = colors.text)
                    Text("密码经 Keystore 密封存储于 :vpn 进程", style = VaneCaption, color = colors.textFaint)
                }
                VaneBadge(
                    "仅本机",
                    colors.textMuted,
                    colors.raised,
                )
            }

            VaneTextField(
                value = url,
                onValueChange = { url = it },
                label = "WebDAV 地址",
                placeholder = "https://example.com/dav",
                modifier = Modifier.fillMaxWidth(),
            )
            VaneTextField(
                value = path,
                onValueChange = { path = it },
                label = "远端路径",
                placeholder = "/vane/shared.vane.enc",
                modifier = Modifier.fillMaxWidth(),
            )
            BoxWithConstraints(Modifier.fillMaxWidth()) {
                if (maxWidth >= 450.dp) {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            VaneTextField(
                                value = user,
                                onValueChange = { user = it },
                                label = "用户名",
                                modifier = Modifier.weight(1f),
                            )
                            VaneTextField(
                                value = device,
                                onValueChange = { device = it },
                                label = "本机名称",
                                modifier = Modifier.weight(1f),
                            )
                        }
                        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            VaneSecretField(
                                value = password,
                                onValueChange = { password = it },
                                label = "密码",
                                placeholder = if (config.hasPassword) "已存，留空不改" else "未设置",
                                modifier = Modifier.weight(1f),
                            )
                            VaneSecretField(
                                value = passphrase,
                                onValueChange = { passphrase = it },
                                label = "快照口令",
                                placeholder = if (config.hasPassphrase) "已存，留空不改" else "未设置",
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        VaneTextField(
                            value = user,
                            onValueChange = { user = it },
                            label = "用户名",
                            modifier = Modifier.fillMaxWidth(),
                        )
                        VaneSecretField(
                            value = password,
                            onValueChange = { password = it },
                            label = "密码",
                            placeholder = if (config.hasPassword) "已存，留空不改" else "未设置",
                            modifier = Modifier.fillMaxWidth(),
                        )
                        VaneSecretField(
                            value = passphrase,
                            onValueChange = { passphrase = it },
                            label = "快照口令",
                            placeholder = if (config.hasPassphrase) "已存，留空不改" else "未设置",
                            modifier = Modifier.fillMaxWidth(),
                        )
                        VaneTextField(
                            value = device,
                            onValueChange = { device = it },
                            label = "本机名称",
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                }
            }

            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("自动同步", style = VaneBody, color = colors.text)
                    Text(
                        if (config.configured) "改动后静默 30 秒自动上传（切换立即生效）" else "保存同步设置后生效",
                        style = VaneCaption,
                        color = colors.textFaint,
                    )
                }
                VaneSwitch(
                    checked = if (config.configured) config.autoSync else autoSync,
                    enabled = state.busy == null,
                    onCheckedChange = { next ->
                        if (config.configured) {
                            val savedPayload = JSONObject()
                                .put("url", config.url)
                                .put("remotePath", config.remotePath)
                                .put("username", config.username)
                                .put("deviceName", config.deviceName)
                                .put("autoSync", next)
                            onSave(savedPayload, "")
                        } else {
                            autoSync = next
                        }
                    },
                )
            }

            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                VaneButton(
                    text = "测试连接",
                    variant = VaneButtonVariant.Secondary,
                    enabled = (config.configured || url.isNotBlank()) && state.busy == null,
                    onClick = { onTest(if (dirty && url.isNotBlank()) buildPayload() else null) },
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = "保存配置",
                    variant = if (dirty || !config.configured) VaneButtonVariant.Primary else VaneButtonVariant.Secondary,
                    enabled = (dirty || !config.configured) && url.isNotBlank() && state.busy == null,
                    onClick = {
                        onSave(buildPayload(), passphrase)
                        password = ""
                        passphrase = ""
                    },
                    modifier = Modifier.weight(1f),
                )
            }

            if (config.configured) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    VaneButton(
                        text = "备份到云端",
                        variant = if (dirty) VaneButtonVariant.Secondary else VaneButtonVariant.Primary,
                        enabled = state.busy == null,
                        onClick = onBackup,
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = "从云端恢复",
                        variant = VaneButtonVariant.Secondary,
                        enabled = state.busy == null,
                        onClick = onOpenRestore,
                        modifier = Modifier.weight(1f),
                    )
                }
            }

            if (state.snapshot.sync.canUndo || config.configured) {
                VaneRule()
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    if (state.snapshot.sync.canUndo) {
                        VaneButton(
                            text = "撤销上次恢复",
                            variant = VaneButtonVariant.Secondary,
                            compact = true,
                            enabled = state.busy == null,
                            onClick = onUndo,
                        )
                    }
                    Spacer(Modifier.weight(1f))
                    if (config.configured) {
                        VaneButton(
                            text = "清除配置",
                            variant = VaneButtonVariant.Danger,
                            compact = true,
                            enabled = state.busy == null,
                            onClick = { confirmClear = true },
                        )
                    }
                }
            }

            val sync = state.snapshot.sync
            if (sync.lastSyncAt > 0L || sync.message.isNotEmpty()) {
                val statusLine = listOfNotNull(
                    if (sync.lastSyncAt > 0L) "上次同步：${formatRelativeTime(sync.lastSyncAt)}" else null,
                    sync.message.takeIf { it.isNotEmpty() },
                ).joinToString(" · ")
                Row(
                    Modifier
                        .fillMaxWidth()
                        .background(colors.bg, RoundedCornerShape(8.dp))
                        .border(1.dp, colors.border, RoundedCornerShape(8.dp))
                        .padding(horizontal = 10.dp, vertical = 7.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Box(Modifier.size(6.dp).background(colors.ok, RoundedCornerShape(999.dp)))
                    Text(
                        statusLine,
                        style = VaneTnumCaption,
                        color = colors.textMuted,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
            sync.conflict?.let { conflict ->
                VaneCard(Modifier.fillMaxWidth(), borderColor = colors.warn, containerColor = colors.warnSoft) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text("检测到同步冲突", style = VaneLabel.copy(fontWeight = FontWeight.SemiBold), color = colors.warn)
                        Text(
                            "远端来自 ${conflict.remoteDevice.ifEmpty { "另一台设备" }}",
                            style = VaneCaption,
                            color = colors.text,
                        )
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            VaneButton(text = "保留本机", onClick = { onResolve("local") })
                            VaneButton(text = "采用远端", variant = VaneButtonVariant.Primary, onClick = { onResolve("remote") })
                        }
                    }
                }
            }
        }
    }

    if (state.restorePreviewOpen) {
        SyncRestoreDiffDialog(
            loading = state.restorePreviewLoading,
            error = state.restorePreviewError,
            preview = state.restorePreview,
            onDismiss = onDismissRestore,
            onRestore = onRestore,
        )
    }

    if (confirmClear) {
        VaneConfirmDialog(
            title = "清除 WebDAV 同步配置",
            message = "将移除远端地址、密码和加密口令，但不会删除当前已配置的路由与节点。",
            confirmLabel = "确认清除",
            onConfirm = {
                confirmClear = false
                onClear()
            },
            onDismiss = { confirmClear = false },
        )
    }
}

@Composable
private fun SyncRestoreDiffDialog(
    loading: Boolean,
    error: String?,
    preview: dev.vane.data.SyncRestorePreview?,
    onDismiss: () -> Unit,
    onRestore: (String) -> Unit,
) {
    val colors = LocalVaneColors.current
    AlertDialog(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
        titleContentColor = colors.text,
        textContentColor = colors.textMuted,
        title = { Text("从云端备份恢复", style = VaneSubtitle) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                when {
                    loading -> Text("正在下载并对比云端与本机差异…", style = VaneBody, color = colors.textMuted)
                    error != null -> Text(error, style = VaneBody, color = colors.danger)
                    preview == null || !preview.found ->
                        Text("云端尚无备份文件，请先在一台设备上点击「备份到云端」。", style = VaneBody)
                    else -> {
                        val timeText = if (preview.remoteTime > 0L) {
                            java.text.SimpleDateFormat("MM-dd HH:mm", java.util.Locale.getDefault())
                                .format(java.util.Date(preview.remoteTime))
                        } else {
                            ""
                        }
                        Text(
                            "来源：${preview.remoteDevice.ifEmpty { "未知设备" }}" +
                                if (timeText.isNotEmpty()) " · $timeText" else "",
                            style = VaneCaption,
                            color = colors.textMuted,
                        )
                        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            if (preview.same) {
                                VaneBadge("与本机完全一致", colors.ok, colors.okSoft)
                            } else {
                                if (preview.summary.added > 0) VaneBadge("+${preview.summary.added} 云端新增", colors.ok, colors.okSoft)
                                if (preview.summary.changed > 0) VaneBadge("~${preview.summary.changed} 差异", colors.warn, colors.warnSoft)
                                if (preview.summary.removed > 0) VaneBadge("-${preview.summary.removed} 仅本机", colors.danger, colors.dangerSoft)
                            }
                        }
                        Text(
                            "兼容恢复保留本机独有项目并合入云端；覆盖恢复用云端完整替换本机（支持撤销）。",
                            style = VaneCaption,
                            color = colors.textFaint,
                        )
                        if (preview.items.isNotEmpty()) {
                            LazyColumn(
                                modifier = Modifier.fillMaxWidth().weight(1f, fill = false).heightIn(max = 260.dp),
                                verticalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                items(preview.items) { item ->
                                    SyncDiffItemCard(item)
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            if (!loading && error == null && preview != null && preview.found) {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    VaneButton(
                        text = "覆盖恢复",
                        variant = VaneButtonVariant.Danger,
                        onClick = { onRestore("overwrite") },
                    )
                    VaneButton(
                        text = "兼容恢复",
                        variant = VaneButtonVariant.Primary,
                        onClick = { onRestore("merge") },
                    )
                }
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("取消", style = VaneLabel, color = colors.textMuted)
            }
        },
    )
}

@Composable
private fun SyncDiffItemCard(item: SyncDiffItem) {
    val colors = LocalVaneColors.current
    val sectionLabel = when (item.section) {
        "provider" -> "订阅源"
        "route" -> "路由组"
        "ruleset" -> "规则集"
        "routing_mode" -> "路由模式"
        "general" -> "通用偏好"
        else -> item.section
    }
    val (kindLabel, kindColor, kindSoft) = when (item.kind) {
        "added" -> Triple("云端新增", colors.ok, colors.okSoft)
        "removed" -> Triple("仅本机", colors.danger, colors.dangerSoft)
        else -> Triple("差异", colors.warn, colors.warnSoft)
    }
    VaneCard(Modifier.fillMaxWidth(), containerColor = colors.bg) {
        Column(Modifier.padding(9.dp), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                VaneBadge(sectionLabel, colors.textMuted, colors.raised)
                VaneBadge(kindLabel, kindColor, kindSoft)
                Text(
                    item.name,
                    style = VaneLabel.copy(fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (item.localSummary.isNotEmpty()) {
                Text("本机：${item.localSummary}", style = VaneCaption, color = colors.textFaint)
            }
            if (item.remoteSummary.isNotEmpty()) {
                Text("云端：${item.remoteSummary}", style = VaneCaption, color = colors.textMuted)
            }
        }
    }
}

// --- devnet (aligned 1:1 with core/api DevNetView) -----------------------------

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DevNetSection(state: VaneUiState, onRefresh: () -> Unit) {
    val colors = LocalVaneColors.current
    val devnet = state.snapshot.devnet
    val tailnet = state.snapshot.tailnet
    val tsUp = devnet.tailscaleRunning || tailnet.active
    val tsSuffix = devnet.tailscaleSuffix.ifEmpty { tailnet.suffix }
    var showRules by remember { mutableStateOf(false) }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("局域网与覆盖网络直连", style = VaneSubtitle, color = colors.text)
                    Text("自动绕过局域网与 Tailscale 网段，不进代理隧道", style = VaneCaption, color = colors.textFaint)
                }
                VaneButton(text = "刷新", icon = VaneIcons.Refresh, compact = true, onClick = onRefresh)
            }

            VaneRule()

            Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("直连旁路状态", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
                VaneBadge(
                    if (devnet.enabled) "已启用" else "未启用",
                    if (devnet.enabled) colors.ok else colors.textFaint,
                    if (devnet.enabled) colors.okSoft else colors.raised,
                )
            }
            VaneRule()
            Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                Text("Tailscale 覆盖网", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
                VaneBadge(
                    when {
                        tailnet.active -> "内置运行中"
                        devnet.tailscaleRunning -> "已检测运行中"
                        else -> "未运行"
                    },
                    if (tsUp) colors.ok else colors.textFaint,
                    if (tsUp) colors.okSoft else colors.raised,
                )
            }
            if (tsSuffix.isNotEmpty()) {
                VaneRule()
                VaneKeyValue("MagicDNS 后缀", tsSuffix, monoValue = true)
            }
            if (!tailnet.supported || devnet.peerCount > 0) {
                VaneRule()
                VaneKeyValue("对等节点数", "${devnet.peerCount} 台")
            }
            VaneRule()
            VaneKeyValue("局域网绕过段", "${devnet.lanBypassCount} 项")
            VaneRule()
            VaneKeyValue("DIRECT 直连规则", "${devnet.ruleCount} 条")
        }
    }

    if (devnet.bypass.isNotEmpty() || devnet.rules.isNotEmpty()) {
        VaneCard(Modifier.fillMaxWidth()) {
            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("已生效的旁路明细", style = VaneSubtitle, color = colors.text)
                        Text("以下私网段与本地域名将直接放行，不进入代理", style = VaneCaption, color = colors.textFaint)
                    }
                    if (devnet.rules.isNotEmpty()) {
                        VaneButton(
                            text = if (showRules) "收起规则" else "查看规则",
                            variant = VaneButtonVariant.Ghost,
                            compact = true,
                            onClick = { showRules = !showRules },
                        )
                    }
                }
                if (devnet.bypass.isNotEmpty()) {
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        devnet.bypass.forEach { entry ->
                            Text(
                                entry,
                                style = VaneMono.copy(fontSize = 11.sp),
                                color = colors.textMuted,
                                modifier = Modifier
                                    .background(colors.bg, RoundedCornerShape(6.dp))
                                    .border(1.dp, colors.border, RoundedCornerShape(6.dp))
                                    .padding(horizontal = 8.dp, vertical = 4.dp),
                            )
                        }
                    }
                }
                if (showRules && devnet.rules.isNotEmpty()) {
                    VaneRule()
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        devnet.rules.forEach { rule ->
                            Text(
                                rule,
                                style = VaneMono.copy(fontSize = 11.sp),
                                color = colors.textFaint,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        }
    }
}

// --- proxy -------------------------------------------------------------------

@Composable
private fun ProxySection(
    state: VaneUiState,
    onPatchLocal: (JSONObject, String) -> Unit,
    onFlushCache: () -> Unit,
) {
    val colors = LocalVaneColors.current
    var port by remember(state.settings.local.mixedPort) { mutableStateOf(state.settings.local.mixedPort.toString()) }
    val allowLan = state.settings.local.allowLan
    val strictDns = state.settings.local.tunStrictDns
    val parsedPort = port.toIntOrNull()
    val portInvalid = port.isEmpty() || parsedPort == null || parsedPort !in 1024..65535
    val portChanged = !portInvalid && parsedPort != state.settings.local.mixedPort

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("本地混合代理与 DNS", style = VaneSubtitle, color = colors.text)
                    Text("供本机或局域网设备通过 HTTP/SOCKS5 接入", style = VaneCaption, color = colors.textFaint)
                }
                VaneBadge("仅本机", colors.textMuted, colors.raised)
            }

            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Row(
                    Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.Bottom,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    VaneTextField(
                        value = port,
                        onValueChange = { port = it.filter { ch -> ch.isDigit() }.take(5) },
                        label = "监听端口",
                        prefix = if (allowLan) "0.0.0.0:" else "127.0.0.1:",
                        isError = portInvalid,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = "应用端口",
                        variant = VaneButtonVariant.Primary,
                        enabled = portChanged && state.busy == null,
                        onClick = {
                            val value = parsedPort ?: return@VaneButton
                            onPatchLocal(JSONObject().put("mixedPort", value), "监听端口")
                        },
                    )
                }
                if (portInvalid) {
                    Text("端口需在 1024–65535 之间", style = VaneCaption, color = colors.danger)
                }
            }

            VaneRule()

            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Column(Modifier.weight(1f)) {
                    Text("允许局域网设备连接", style = VaneBody, color = colors.text)
                    Text("开启后监听 0.0.0.0 · 切换立即生效", style = VaneCaption, color = colors.textFaint)
                }
                VaneSwitch(
                    checked = allowLan,
                    onCheckedChange = { next ->
                        onPatchLocal(
                            JSONObject().put("allowLan", next),
                            if (next) "已允许局域网设备连接" else "已关闭局域网代理",
                        )
                    },
                )
            }

            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Column(Modifier.weight(1f)) {
                    Text("TUN 严格 DNS 劫持", style = VaneBody, color = colors.text)
                    Text("关闭时跳过系统 53 端口嗅探，兼容部分定制网络 · 切换立即生效", style = VaneCaption, color = colors.textFaint)
                }
                VaneSwitch(
                    checked = strictDns,
                    onCheckedChange = { next ->
                        onPatchLocal(
                            JSONObject().put("tunStrictDns", next),
                            if (next) "已开启严格 DNS 劫持" else "已关闭严格 DNS 劫持",
                        )
                    },
                )
            }

            VaneRule()

            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("清理 DNS 与 FakeIP 缓存", style = VaneBody, color = colors.text)
                    Text("不断开现有连接，新请求按新规则重新解析", style = VaneCaption, color = colors.textFaint)
                }
                Spacer(Modifier.width(8.dp))
                VaneButton(
                    text = if (state.busy == "清理缓存") "清理中" else "立即清理",
                    enabled = state.snapshot.takeover.engineRunning && state.busy == null,
                    onClick = onFlushCache,
                )
            }
        }
    }
}

// --- general -----------------------------------------------------------------

@Composable
private fun GeneralSection(
    state: VaneUiState,
    onPatchLocal: (JSONObject, String) -> Unit,
    onPatchShared: (JSONObject, String) -> Unit,
    onSetAutoStartOnBoot: (Boolean) -> Unit,
    onUpdateRuleAssets: () -> Unit,
) {
    val colors = LocalVaneColors.current
    val context = LocalContext.current
    val themeOverride = state.settings.local.themeOverride
    val sharedTheme = state.settings.general.theme.ifEmpty { "system" }
    val logLevel = state.settings.general.logLevel
    var concurrency by remember(state.settings.general.speedTestConcurrency) {
        mutableStateOf(state.settings.general.speedTestConcurrency.toString())
    }
    var intervalSec by remember(state.settings.general.speedTestIntervalSec) {
        mutableStateOf(state.settings.general.speedTestIntervalSec.toString())
    }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("本机外观主题覆盖", style = VaneSubtitle, color = colors.text, modifier = Modifier.weight(1f))
                VaneBadge("仅本机", colors.textMuted, colors.raised)
            }
            VaneSegmentedControl(
                selected = themeOverride,
                options = listOf("" to "随云端", "system" to "跟随系统", "dark" to "深色", "light" to "浅色"),
                onSelect = { value ->
                    onPatchLocal(JSONObject().put("themeOverride", value), "本机主题")
                },
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("开机自启与常驻", style = VaneSubtitle, color = colors.text)
                    Text("重启后自动恢复 VPN 接管；小米/HyperOS 请在系统设置开启「自启动」与省电无限制", style = VaneCaption, color = colors.textFaint)
                }
                VaneBadge("仅本机", colors.textMuted, colors.raised)
            }

            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Column(Modifier.weight(1f)) {
                    Text("开机自动连接 VPN", style = VaneBody, color = colors.text)
                    Text("需已授予过本机 VPN 权限", style = VaneCaption, color = colors.textFaint)
                }
                VaneSwitch(
                    checked = state.autoStartOnBoot,
                    onCheckedChange = onSetAutoStartOnBoot,
                )
            }

            VaneRule()

            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("系统始终开启 VPN（Always-on）", style = VaneBody, color = colors.text)
                    Text("在系统 VPN 设置中开启可由系统托管拉起，不依赖广播自启", style = VaneCaption, color = colors.textFaint)
                }
                Spacer(Modifier.width(8.dp))
                VaneButton(
                    text = "系统 VPN 设置",
                    onClick = {
                        try {
                            context.startActivity(
                                Intent(Settings.ACTION_VPN_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK),
                            )
                        } catch (_: Throwable) {
                        }
                    },
                )
            }
        }
    }

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("内核与云端默认偏好", style = VaneSubtitle, color = colors.text, modifier = Modifier.weight(1f))
                VaneBadge("跨设备同步", colors.accent, colors.accentSoft)
            }

            Text("云端默认主题", style = VaneLabel, color = colors.textMuted)
            VaneSegmentedControl(
                selected = sharedTheme,
                options = listOf("system" to "跟随系统", "dark" to "深色", "light" to "浅色"),
                onSelect = { value ->
                    onPatchShared(JSONObject().put("theme", value), "默认主题")
                },
                modifier = Modifier.fillMaxWidth(),
            )

            Text("日志级别", style = VaneLabel, color = colors.textMuted)
            VaneSegmentedControl(
                selected = logLevel,
                options = listOf("debug" to "Debug", "info" to "Info", "warning" to "Warn", "error" to "Error"),
                onSelect = { level ->
                    onPatchShared(JSONObject().put("logLevel", level), "日志级别")
                },
                modifier = Modifier.fillMaxWidth(),
            )

            VaneRule()

            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("异常出口自动避险", style = VaneBody, color = colors.text)
                Text("自动验证活跃节点出口，避开送中 (CN) 或名称伪装节点", style = VaneCaption, color = colors.textFaint)
                VaneSegmentedControl(
                    selected = state.settings.general.autoAvoidBadExit.ifEmpty { "strict" },
                    options = listOf("strict" to "全部避险", "cn-only" to "仅避送中", "off" to "关闭"),
                    onSelect = { mode ->
                        onPatchShared(JSONObject().put("autoAvoidBadExit", mode), "出口避险策略")
                    },
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }

    val concValue = concurrency.toIntOrNull()
    val concInvalid = concValue == null || concValue !in 1..64
    val intervalValue = intervalSec.toIntOrNull()
    val intervalInvalid = intervalValue == null || intervalValue !in 5..3600
    val speedPrefsDirty = concValue != state.settings.general.speedTestConcurrency ||
        intervalValue != state.settings.general.speedTestIntervalSec

    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text("测速偏好", style = VaneSubtitle, color = colors.text, modifier = Modifier.weight(1f))
                VaneBadge("跨设备同步", colors.accent, colors.accentSoft)
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                VaneTextField(
                    value = concurrency,
                    onValueChange = { concurrency = it.filter { ch -> ch.isDigit() }.take(2) },
                    label = "测速并发数",
                    suffix = "个",
                    isError = concInvalid,
                    supportingText = if (concInvalid) "范围 1–64" else "",
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    modifier = Modifier.weight(1f),
                )
                VaneTextField(
                    value = intervalSec,
                    onValueChange = { intervalSec = it.filter { ch -> ch.isDigit() }.take(4) },
                    label = "测速间隔",
                    suffix = "秒",
                    isError = intervalInvalid,
                    supportingText = if (intervalInvalid) "范围 5–3600" else "",
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    modifier = Modifier.weight(1f),
                )
            }
            VaneButton(
                text = "保存测速偏好",
                variant = VaneButtonVariant.Primary,
                enabled = speedPrefsDirty && !concInvalid && !intervalInvalid && state.busy == null,
                onClick = {
                    val conc = concValue ?: return@VaneButton
                    val interval = intervalValue ?: return@VaneButton
                    onPatchShared(
                        JSONObject()
                            .put("speedTestConcurrency", conc)
                            .put("speedTestIntervalSec", interval),
                        "测速偏好",
                    )
                },
            )
        }
    }

    val ruleAssets = state.snapshot.ruleAssets
    VaneCard(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("内置规则数据（.mrs / GeoIP）", style = VaneSubtitle, color = colors.text)
                    Text("从 MetaCubeX 官方仓库增量更新，离线保留 APK 内置兜底副本", style = VaneCaption, color = colors.textFaint)
                }
                when {
                    ruleAssets.updating || state.busy == "更新规则库" ->
                        VaneBadge("更新中", colors.accent, colors.accentSoft)
                    ruleAssets.overrideCount > 0 && ruleAssets.overrideCount >= ruleAssets.totalCount && ruleAssets.totalCount > 0 ->
                        VaneBadge("已热更 ${ruleAssets.overrideCount}/${ruleAssets.totalCount}", colors.ok, colors.okSoft)
                    ruleAssets.overrideCount > 0 ->
                        VaneBadge("热更新 ${ruleAssets.overrideCount}/${ruleAssets.totalCount}", colors.textMuted, colors.raised)
                    else ->
                        VaneBadge("内置版本", colors.textMuted, colors.raised)
                }
            }

            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Column(Modifier.weight(1f)) {
                    Text("每周自动静默更新规则库", style = VaneBody, color = colors.text)
                    Text("仅在 VPN 接管中且网络空闲时后台检查", style = VaneCaption, color = colors.textFaint)
                }
                VaneSwitch(
                    checked = state.settings.general.autoUpdateAssets,
                    onCheckedChange = { next ->
                        onPatchShared(
                            JSONObject().put("autoUpdateAssets", next),
                            if (next) "已开启规则库每周自动更新" else "已关闭规则库自动更新",
                        )
                    },
                )
            }

            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    val builtinRemaining = (ruleAssets.totalCount - ruleAssets.overrideCount).coerceAtLeast(0)
                    val baseHint = when {
                        ruleAssets.lastError.isNotEmpty() -> "上次异常：${ruleAssets.lastError}"
                        ruleAssets.lastUpdatedAt > 0 -> "上次更新：${formatRelativeTime(ruleAssets.lastUpdatedAt)}"
                        ruleAssets.lastCheckedAt > 0 -> "上次检查：${formatRelativeTime(ruleAssets.lastCheckedAt)}（已是最新）"
                        else -> "尚未在线检查过更新"
                    }
                    val hint = if (ruleAssets.lastError.isEmpty() && ruleAssets.overrideCount > 0 && builtinRemaining > 0) {
                        "$baseHint · 其余 $builtinRemaining 项使用内置副本"
                    } else {
                        baseHint
                    }
                    Text(
                        hint,
                        style = VaneCaption,
                        color = if (ruleAssets.lastError.isNotEmpty()) colors.danger else colors.textFaint,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Spacer(Modifier.width(8.dp))
                VaneButton(
                    text = if (ruleAssets.updating || state.busy == "更新规则库") "更新中" else "立即更新",
                    icon = VaneIcons.Refresh,
                    variant = VaneButtonVariant.Secondary,
                    enabled = !ruleAssets.updating && state.busy == null,
                    onClick = onUpdateRuleAssets,
                )
            }
        }
    }

    if (state.snapshot.lockWarning.isNotEmpty()) {
        Text(state.snapshot.lockWarning, style = VaneCaption, color = colors.warn)
    }
    Text(
        "Vane ${state.snapshot.version.ifEmpty { "—" }} · ${state.snapshot.capabilities.platform}",
        style = VaneMono.copy(fontSize = 10.sp),
        color = colors.textFaint,
    )
}
