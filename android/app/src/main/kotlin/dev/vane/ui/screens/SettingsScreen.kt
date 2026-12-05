package dev.vane.ui.screens

// Settings, and the two constraints it is here to enforce.
//
// **It renders only what the platform can do.** Every row that is Windows-only - the system
// proxy, the elevated service, the UWP loopback list, the MCP policy table - is keyed on the
// snapshot's capability block. The Android build never draws them, and there is no build flag
// to forget: the flags come from the core that is actually running.
//
// **It never touches a secret.** The WebDAV password and the snapshot passphrase are typed
// into fields that are sent once through the local HTTP API; the core seals them with the
// Android Keystore inside `:vpn`. The page learns only whether a secret is stored, which is
// what the two "已存储 / 未设置" rows show. No SharedPreferences, no file, and no second copy
// of the key in this process.
//
// The split-tunnel section is the other half of the user's request: a full package list with
// search, a system-app toggle and a locked self-row, plus a save that can rebuild the tunnel
// in place so the list takes effect without dropping the core.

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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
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
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.InstalledApp
import dev.vane.data.Settings
import dev.vane.data.SyncConfig
import dev.vane.state.SettingsSection
import dev.vane.state.VaneUiState
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneCard
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneRule
import org.json.JSONObject

/** The sections this platform actually offers, in the order the rail shows them. */
fun settingsSectionsFor(state: VaneUiState): List<SettingsSection> = buildList {
    if (state.snapshot.capabilities.appSplitTunnel) add(SettingsSection.SplitTunnel)
    if (state.snapshot.tailnet.supported) add(SettingsSection.Tailnet)
    add(SettingsSection.Sync)
    add(SettingsSection.DevNet)
    add(SettingsSection.Proxy)
    add(SettingsSection.General)
}

@Composable
fun SettingsScreen(
    state: VaneUiState,
    expanded: Boolean,
    onSelectSection: (SettingsSection) -> Unit,
    onSaveSplitTunnel: (String, List<String>, Boolean) -> Unit,
    onRebuildTunnel: () -> Unit,
    onRefreshApps: () -> Unit,
    onSaveSync: (JSONObject, String) -> Unit,
    onSyncNow: () -> Unit,
    onTestSync: () -> Unit,
    onResolveConflict: (String) -> Unit,
    onUndoSync: () -> Unit,
    onRefreshDevNet: () -> Unit,
    onPatchLocal: (JSONObject, String) -> Unit,
    onPatchShared: (JSONObject, String) -> Unit,
    onSaveTailnet: (Boolean, String, String) -> Unit,
    onSaveTailnetKey: (String) -> Unit,
    onClearTailnetKey: () -> Unit,
    onResetTailnet: () -> Unit,
    onRefreshTailnet: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val sections = remember(state.snapshot.capabilities.appSplitTunnel) { settingsSectionsFor(state) }
    // A section can disappear when the snapshot changes. Falling back to the first offered
    // section is what keeps the page from drawing nothing.
    val current = if (state.settingsSection in sections) state.settingsSection else sections.first()

    if (expanded) {
        Row(modifier.fillMaxSize()) {
            Column(Modifier.width(200.dp).fillMaxHeight().padding(vertical = 8.dp)) {
                val colors = LocalVaneColors.current
                sections.forEach { section ->
                    val active = section == current
                    Text(
                        section.label,
                        style = VaneLabel,
                        color = if (active) colors.accent else colors.textMuted,
                        modifier = Modifier
                            .fillMaxWidth()
                            .background(
                                if (active) colors.accentSoft else Color.Transparent,
                                RoundedCornerShape(4.dp),
                            )
                            .clickable { onSelectSection(section) }
                            .padding(horizontal = 10.dp, vertical = 8.dp),
                    )
                }
            }
            Box(Modifier.width(1.dp).fillMaxHeight().background(LocalVaneColors.current.border))
            SectionBody(
                section = current,
                state = state,
                scrollable = true,
                onSaveSplitTunnel = onSaveSplitTunnel,
                onRebuildTunnel = onRebuildTunnel,
                onRefreshApps = onRefreshApps,
                onSaveSync = onSaveSync,
                onSyncNow = onSyncNow,
                onTestSync = onTestSync,
                onResolveConflict = onResolveConflict,
                onUndoSync = onUndoSync,
                onRefreshDevNet = onRefreshDevNet,
                onPatchLocal = onPatchLocal,
                onPatchShared = onPatchShared,
                onSaveTailnet = onSaveTailnet,
                onSaveTailnetKey = onSaveTailnetKey,
                onClearTailnetKey = onClearTailnetKey,
                onResetTailnet = onResetTailnet,
                onRefreshTailnet = onRefreshTailnet,
                modifier = Modifier.weight(1f).fillMaxHeight(),
            )
        }
    } else {
        // One scroll container for the whole page. The sections below therefore must not
        // each scroll: nesting a verticalScroll inside a verticalScroll is an infinite
        // height constraint, which Compose refuses at runtime.
        Column(modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
            sections.forEach { section ->
                SectionHeader(section.label)
                SectionBody(
                    section = section,
                    state = state,
                    scrollable = false,
                    onSaveSplitTunnel = onSaveSplitTunnel,
                    onRebuildTunnel = onRebuildTunnel,
                    onRefreshApps = onRefreshApps,
                    onSaveSync = onSaveSync,
                    onSyncNow = onSyncNow,
                    onTestSync = onTestSync,
                    onResolveConflict = onResolveConflict,
                    onUndoSync = onUndoSync,
                    onRefreshDevNet = onRefreshDevNet,
                    onPatchLocal = onPatchLocal,
                    onPatchShared = onPatchShared,
                    onSaveTailnet = onSaveTailnet,
                    onSaveTailnetKey = onSaveTailnetKey,
                    onClearTailnetKey = onClearTailnetKey,
                    onResetTailnet = onResetTailnet,
                    onRefreshTailnet = onRefreshTailnet,
                )
            }
            Spacer(Modifier.height(20.dp))
        }
    }
}

@Composable
private fun SectionHeader(title: String) {
    val colors = LocalVaneColors.current
    Column(Modifier.padding(horizontal = 12.dp, vertical = 6.dp)) {
        Text(title, style = VaneLabel.copy(fontWeight = FontWeight.SemiBold), color = colors.textMuted)
    }
}

@Composable
private fun SectionBody(
    section: SettingsSection,
    state: VaneUiState,
    scrollable: Boolean,
    onSaveSplitTunnel: (String, List<String>, Boolean) -> Unit,
    onRebuildTunnel: () -> Unit,
    onRefreshApps: () -> Unit,
    onSaveSync: (JSONObject, String) -> Unit,
    onSyncNow: () -> Unit,
    onTestSync: () -> Unit,
    onResolveConflict: (String) -> Unit,
    onUndoSync: () -> Unit,
    onRefreshDevNet: () -> Unit,
    onPatchLocal: (JSONObject, String) -> Unit,
    onPatchShared: (JSONObject, String) -> Unit,
    onSaveTailnet: (Boolean, String, String) -> Unit,
    onSaveTailnetKey: (String) -> Unit,
    onClearTailnetKey: () -> Unit,
    onResetTailnet: () -> Unit,
    onRefreshTailnet: () -> Unit,
    modifier: Modifier = Modifier,
) {
    // Two callers, two scrolling arrangements: the expanded layout gives the section its own
    // column, while the compact layout already sits inside one scroll container. Passing the
    // decision in is what keeps the compact case from nesting two scrolls.
    val body: Modifier = if (scrollable) {
        modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(12.dp)
    } else {
        modifier.fillMaxWidth().padding(12.dp)
    }
    Column(body, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        when (section) {
            SettingsSection.SplitTunnel -> SplitTunnelSection(
                state = state,
                onSave = onSaveSplitTunnel,
                onRebuild = onRebuildTunnel,
                onRefreshApps = onRefreshApps,
            )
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
                onSyncNow = onSyncNow,
                onTest = onTestSync,
                onResolve = onResolveConflict,
                onUndo = onUndoSync,
            )
            SettingsSection.DevNet -> DevNetSection(state, onRefresh = onRefreshDevNet)
            SettingsSection.Proxy -> ProxySection(state, onPatchLocal = onPatchLocal)
            SettingsSection.General -> GeneralSection(
                state,
                onPatchLocal = onPatchLocal,
                onPatchShared = onPatchShared,
            )
        }
    }
}

// --- built-in tailnet --------------------------------------------------------

/**
 * The phone's own Tailscale client.
 *
 * Two deliberate omissions. There is no field that shows a stored key back: the core
 * answers with a boolean, so the page can say "已保存" but never re-display a credential.
 * And there is no "exit node" or "accept routes" switch, because this client exists to let
 * the phone reach a tailnet, not to move the phone's internet through it - a tailnet exit
 * node would be a second way to lose the public route the proxy already provides.
 */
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
    var enabled by remember(tailnet.enabled) { mutableStateOf(tailnet.enabled) }
    var hostname by remember(tailnet.hostname) { mutableStateOf(tailnet.hostname) }
    var suffix by remember(tailnet.suffix) { mutableStateOf(tailnet.suffix) }
    var authKey by remember { mutableStateOf("") }
    var confirmReset by remember { mutableStateOf(false) }

    Text(
        "在 Vane 内部运行一个 Tailscale 节点，只把 100.64.0.0/10、fd7a:115c:a1e0::/48 和 *.ts.net " +
            "分流过去；公网流量仍走现有的代理节点。设置只保存在本机。",
        style = VaneLabel,
        color = colors.textMuted,
    )

    Row(verticalAlignment = Alignment.CenterVertically) {
        Text("启用内置 Tailscale", style = VaneBody, color = colors.text, modifier = Modifier.weight(1f))
        Switch(
            checked = enabled,
            onCheckedChange = { enabled = it },
            colors = SwitchDefaults.colors(
                checkedThumbColor = colors.bg,
                checkedTrackColor = colors.accent,
                uncheckedThumbColor = colors.textFaint,
                uncheckedTrackColor = colors.raised,
            ),
        )
    }

    OutlinedTextField(
        value = hostname,
        onValueChange = { hostname = it },
        singleLine = true,
        label = { Text("设备名", style = VaneLabel, color = colors.textMuted) },
        placeholder = { Text("vane-phone", style = VaneMono, color = colors.textFaint) },
        textStyle = VaneMono,
        modifier = Modifier.fillMaxWidth(),
    )

    OutlinedTextField(
        value = suffix,
        onValueChange = { suffix = it },
        singleLine = true,
        label = { Text("tailnet 后缀", style = VaneLabel, color = colors.textMuted) },
        placeholder = { Text("tailabc123.ts.net", style = VaneMono, color = colors.textFaint) },
        textStyle = VaneMono,
        modifier = Modifier.fillMaxWidth(),
    )

    TextButton(
        onClick = { onSave(enabled, hostname, suffix) },
        enabled = state.busy == null,
    ) {
        Text("保存设备名与后缀", color = colors.accent, style = VaneLabel)
    }

    Text("凭据", style = VaneLabel.copy(fontWeight = FontWeight.SemiBold), color = colors.textMuted)
    Text(
        if (tailnet.credentialStored) {
            "已保存（加密存放在 :vpn 进程的 Keystore 中，本页不会显示原文）"
        } else {
            "未设置：填入 Tailscale 管理台生成的 auth key"
        },
        style = VaneLabel,
        color = if (tailnet.credentialStored) colors.text else colors.textMuted,
    )

    OutlinedTextField(
        value = authKey,
        onValueChange = { authKey = it },
        singleLine = true,
        label = { Text("Auth Key", style = VaneLabel, color = colors.textMuted) },
        placeholder = { Text("tskey-auth-…", style = VaneMono, color = colors.textFaint) },
        textStyle = VaneMono,
        visualTransformation = PasswordVisualTransformation(),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        modifier = Modifier.fillMaxWidth(),
    )

    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        TextButton(
            onClick = {
                onSaveKey(authKey)
                // The field is cleared whatever the outcome: a key that stayed on screen
                // would be a credential in a screenshot.
                authKey = ""
            },
            enabled = state.busy == null && authKey.isNotBlank(),
        ) {
            Text("保存 Auth Key", color = colors.accent, style = VaneLabel)
        }
        TextButton(onClick = onClearKey, enabled = state.busy == null && tailnet.credentialStored) {
            Text("清除凭据", color = colors.textMuted, style = VaneLabel)
        }
    }

    Text("运行状态", style = VaneLabel.copy(fontWeight = FontWeight.SemiBold), color = colors.textMuted)
    val status = state.tailnetStatus
    Text(
        when (status.status) {
            "running" -> "运行中"
            "waiting-credential" -> "已开启，待录入 Auth Key"
            "no-suffix" -> "已开启，请填写 tailnet 后缀以便自检"
            "engine-stopped" -> "已开启，引擎未运行"
            "error" -> "已开启，未连通"
            else -> if (tailnet.active) "已编译进配置" else "未启用"
        },
        style = VaneBody,
        color = if (status.running) colors.accent else colors.text,
    )
    if (status.selfIp.isNotEmpty()) {
        Text("本机 tailnet 地址 ${status.selfIp}", style = VaneMono, color = colors.text)
    }
    val detail = if (status.tailnet.error.isNotEmpty()) status.tailnet.error else tailnet.error
    if (detail.isNotEmpty()) {
        Text(detail, style = VaneLabel, color = colors.textMuted)
    }

    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        TextButton(onClick = onRefresh, enabled = state.busy == null) {
            Text(if (state.busy == "检查 tailnet") "检查中…" else "检查连通性", color = colors.accent, style = VaneLabel)
        }
        // Two taps rather than a dialog: the confirmation is the second tap, and it is
        // about an action nothing local can undo.
        TextButton(
            onClick = {
                if (confirmReset) {
                    onReset()
                    confirmReset = false
                } else {
                    confirmReset = true
                }
            },
            enabled = state.busy == null,
        ) {
            Text(
                if (confirmReset) "确认重置？点此执行" else "重置节点身份",
                color = if (confirmReset) colors.text else colors.textMuted,
                style = VaneLabel,
            )
        }
    }
    if (confirmReset) {
        Text(
            "会删除本机的节点密钥与凭据，下次录入将注册成新设备；旧设备请到 Tailscale 管理台删除。",
            style = VaneLabel,
            color = colors.textMuted,
        )
    }
}

// --- split tunnel ------------------------------------------------------------

@Composable
private fun SplitTunnelSection(
    state: VaneUiState,
    onSave: (String, List<String>, Boolean) -> Unit,
    onRebuild: () -> Unit,
    onRefreshApps: () -> Unit,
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

    // The mode's own description, because "include" and "exclude" are only obvious once you
    // have already understood them.
    Text(
        if (mode == "include") {
            "只有勾选的应用走 VPN，其余直连。Vane 自身永不进入隧道。"
        } else {
            "勾选的应用直连，其余走 VPN。Vane 自身永不进入隧道。"
        },
        style = VaneLabel,
        color = colors.textMuted,
    )

    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        listOf("exclude" to "排除名单", "include" to "仅包含").forEach { (value, label) ->
            val active = mode == value
            Text(
                label,
                style = VaneLabel,
                color = if (active) colors.accent else colors.textMuted,
                modifier = Modifier
                    .background(
                        if (active) colors.accentSoft else colors.raised,
                        RoundedCornerShape(3.dp),
                    )
                    .clickable {
                        mode = value
                        // The two lists are independent on the server, so switching mode is
                        // not a copy: it changes which list is being edited, and the
                        // selection follows the list the mode now means.
                        selected = (if (value == "include") {
                            state.settings.local.includedApps
                        } else {
                            state.settings.local.excludedApps
                        }).toSet()
                    }
                    .padding(horizontal = 9.dp, vertical = 4.dp),
            )
        }
    }

    OutlinedTextField(
        value = query,
        onValueChange = { query = it },
        singleLine = true,
        placeholder = { Text("搜索应用", style = VaneMono, color = colors.textFaint) },
        textStyle = VaneMono,
        modifier = Modifier.fillMaxWidth(),
    )

    Row(verticalAlignment = Alignment.CenterVertically) {
        Text("显示系统应用", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
        // The scan can legitimately come back empty when the platform gates package
        // visibility behind a prompt. A button here is what lets the user ask again after
        // answering it, instead of restarting the app to get a first scan.
        TextButton(onClick = onRefreshApps, enabled = !state.appsLoading) {
            Text(
                if (state.appsLoading) "读取中…" else "刷新列表",
                color = if (state.appsLoading) colors.textFaint else colors.accent,
                style = VaneLabel,
            )
        }
        Switch(
            checked = showSystem,
            onCheckedChange = { showSystem = it },
            colors = SwitchDefaults.colors(
                checkedThumbColor = colors.bg,
                checkedTrackColor = colors.accent,
                uncheckedThumbColor = colors.textFaint,
                uncheckedTrackColor = colors.raised,
            ),
        )
    }

    // Vane itself, pinned. It is not a checkbox because it cannot be one: the tunnel builder
    // refuses to put this package inside the tunnel in either mode.
    Row(
        Modifier.fillMaxWidth().padding(vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Checkbox(
            checked = false,
            onCheckedChange = null,
            enabled = false,
            colors = CheckboxDefaults.colors(disabledCheckedColor = colors.borderStrong),
        )
        Column(Modifier.weight(1f)) {
            Text("Vane", style = VaneBody, color = colors.textMuted)
            Text(self, style = VaneMono.copy(fontSize = 9.sp), color = colors.textFaint)
        }
        VaneBadge("强制直连", colors.textFaint, colors.raised)
    }
    VaneRule()

    val visible = state.installedApps
        .filter { showSystem || !it.system }
        .filter {
            query.isBlank() ||
                it.label.contains(query, ignoreCase = true) ||
                it.packageName.contains(query, ignoreCase = true)
        }

    // Three distinct states, because they mean different things to the user: a scan in
    // flight, a scan that produced nothing (permission not granted yet), and a filter that
    // matched nothing. Collapsing them into one message is what hid the bug.
    if (state.appsLoading) {
        Text("正在读取应用列表…", style = VaneMono, color = colors.textFaint)
    } else if (state.installedApps.isEmpty()) {
        Text("未获取到应用列表，请授权后点“刷新列表”", style = VaneMono, color = colors.textFaint)
    } else if (visible.isEmpty()) {
        Text("没有匹配的应用", style = VaneMono, color = colors.textFaint)
    }

    // A bounded viewport, not a Column of every package: an unfolded phone reports several
    // hundred installed apps, and composing them all in one pass is both slow and pointless
    // when four fit on screen.
    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 380.dp)) {
        items(visible, key = { it.packageName }) { app ->
            AppRow(
                app = app,
                checked = app.packageName in selected,
                onToggle = { checked ->
                    selected = if (checked) selected + app.packageName else selected - app.packageName
                },
            )
        }
    }

    Spacer(Modifier.height(4.dp))
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(
            "已选 ${selected.size} 个",
            style = VaneLabel,
            color = colors.textMuted,
            modifier = Modifier.weight(1f),
        )
        TextButton(onClick = { onSave(mode, selected.toList(), false) }) {
            Text("保存", color = colors.accent, style = VaneLabel)
        }
        if (state.tunnelActive) {
            TextButton(onClick = { onSave(mode, selected.toList(), true) }) {
                Text("保存并重建隧道", color = colors.accent, style = VaneLabel)
            }
        } else {
            TextButton(onClick = onRebuild, enabled = false) {
                Text("隧道未开启", color = colors.textFaint, style = VaneLabel)
            }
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
            .padding(vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Checkbox(
            checked = checked,
            onCheckedChange = onToggle,
            colors = CheckboxDefaults.colors(
                checkedColor = colors.accent,
                uncheckedColor = colors.borderStrong,
            ),
        )
        Column(Modifier.weight(1f)) {
            Text(app.label, style = VaneBody, color = colors.text, maxLines = 1)
            Text(app.packageName, style = VaneMono.copy(fontSize = 9.sp), color = colors.textFaint, maxLines = 1)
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
    onSyncNow: () -> Unit,
    onTest: () -> Unit,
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

    Row(verticalAlignment = Alignment.CenterVertically) {
        Text("加密后端", style = VaneLabel, color = colors.textFaint, modifier = Modifier.weight(1f))
        // The badge names the mechanism the core actually used, from the core itself.
        VaneBadge(
            if (config.backend.isEmpty()) "android-keystore" else config.backend,
            colors.ok,
            colors.okSoft,
        )
    }
    Text(
        "密码由 Android Keystore 密封，只存在于 :vpn 进程；界面进程只显示是否已存。",
        style = VaneMono.copy(fontSize = 9.sp),
        color = colors.textFaint,
    )

    OutlinedTextField(value = url, onValueChange = { url = it }, singleLine = true,
        label = { Text("WebDAV 地址", style = VaneLabel) }, textStyle = VaneMono,
        modifier = Modifier.fillMaxWidth())
    OutlinedTextField(value = path, onValueChange = { path = it }, singleLine = true,
        label = { Text("远端路径", style = VaneLabel) }, textStyle = VaneMono,
        modifier = Modifier.fillMaxWidth())
    OutlinedTextField(value = user, onValueChange = { user = it }, singleLine = true,
        label = { Text("用户名", style = VaneLabel) }, textStyle = VaneMono,
        modifier = Modifier.fillMaxWidth())
    OutlinedTextField(
        value = password,
        onValueChange = { password = it },
        singleLine = true,
        label = { Text(if (config.hasPassword) "密码（已存储，留空不改）" else "密码（未设置）", style = VaneLabel) },
        textStyle = VaneMono,
        visualTransformation = PasswordVisualTransformation(),
        modifier = Modifier.fillMaxWidth(),
    )
    OutlinedTextField(
        value = passphrase,
        onValueChange = { passphrase = it },
        singleLine = true,
        label = { Text(if (config.hasPassphrase) "快照口令（已存储，留空不改）" else "快照口令（未设置）", style = VaneLabel) },
        textStyle = VaneMono,
        visualTransformation = PasswordVisualTransformation(),
        modifier = Modifier.fillMaxWidth(),
    )
    OutlinedTextField(value = device, onValueChange = { device = it }, singleLine = true,
        label = { Text("本机名称", style = VaneLabel) }, textStyle = VaneMono,
        modifier = Modifier.fillMaxWidth())

    Row(verticalAlignment = Alignment.CenterVertically) {
        Text("自动同步", style = VaneLabel, color = colors.textMuted, modifier = Modifier.weight(1f))
        Switch(
            checked = autoSync,
            onCheckedChange = { autoSync = it },
            colors = SwitchDefaults.colors(
                checkedThumbColor = colors.bg,
                checkedTrackColor = colors.ok,
                uncheckedThumbColor = colors.textFaint,
                uncheckedTrackColor = colors.raised,
            ),
        )
    }

    Row(verticalAlignment = Alignment.CenterVertically) {
        TextButton(onClick = {
            val body = JSONObject()
                .put("url", url.trim())
                .put("remotePath", path.trim())
                .put("username", user.trim())
                .put("deviceName", device.trim())
                .put("autoSync", autoSync)
            // Only sent when typed: an empty field means "keep the stored one", which is what
            // lets a user rename a device without retyping a password.
            if (password.isNotEmpty()) body.put("password", password)
            if (passphrase.isNotEmpty()) body.put("passphrase", passphrase)
            onSave(body, passphrase)
            password = ""
            passphrase = ""
        }) { Text("保存", color = colors.accent, style = VaneLabel) }

            TextButton(onClick = onTest, enabled = config.configured) {
                Text("测试", color = if (config.configured) colors.accent else colors.textFaint, style = VaneLabel)
            }
            TextButton(onClick = onSyncNow, enabled = config.configured) {
                Text("立即同步", color = if (config.configured) colors.accent else colors.textFaint, style = VaneLabel)
            }
            if (state.snapshot.sync.canUndo) {
                TextButton(onClick = onUndo) { Text("撤销", color = colors.warn, style = VaneLabel) }
            }
        }

    val sync = state.snapshot.sync
    if (sync.message.isNotEmpty()) {
        Text(sync.message, style = VaneMono.copy(fontSize = 10.sp), color = colors.textMuted)
    }
    sync.conflict?.let { conflict ->
        VaneCard(Modifier.fillMaxWidth()) {
            Column(Modifier.padding(10.dp)) {
                Text("同步冲突", style = VaneBody, color = colors.warn)
                Text(
                    "远端来自 ${conflict.remoteDevice.ifEmpty { "另一台设备" }}",
                    style = VaneMono.copy(fontSize = 10.sp),
                    color = colors.textMuted,
                )
                Row {
                    TextButton(onClick = { onResolve("local") }) {
                        Text("保留本机", color = colors.accent, style = VaneLabel)
                    }
                    TextButton(onClick = { onResolve("remote") }) {
                        Text("取用远端", color = colors.accent, style = VaneLabel)
                    }
                }
            }
        }
    }
}

// --- devnet ------------------------------------------------------------------

/**
 * The machine's own network, kept direct.
 *
 * Read-only plus a refresh, because the list is a measurement rather than a preference: the
 * core enumerates the interfaces it sees and reports which ones it keeps out of the tunnel.
 * Exposing a checkbox per entry would promise a control the core does not read.
 */
@Composable
private fun DevNetSection(state: VaneUiState, onRefresh: () -> Unit) {
    val colors = LocalVaneColors.current
    Text(
        "这些网络保持直连，不进 VPN：局域网设备、Tailscale 之类的覆盖网络。",
        style = VaneLabel,
        color = colors.textMuted,
    )
    if (state.snapshot.devnet.scenarios.isEmpty()) {
        Text("没有检测到直连场景", style = VaneMono, color = colors.textFaint)
    } else {
        state.snapshot.devnet.scenarios.forEach { scenario ->
            Row(Modifier.fillMaxWidth().padding(vertical = 5.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(scenario.name.ifEmpty { scenario.id }, style = VaneBody, color = colors.text)
                    Text(
                        if (scenario.disabled) "已关闭" else "保持直连",
                        style = VaneMono.copy(fontSize = 10.sp),
                        color = if (scenario.disabled) colors.textFaint else colors.ok,
                    )
                }
            }
        }
    }
    TextButton(onClick = onRefresh) {
        Text("刷新局域网拓扑", color = colors.accent, style = VaneLabel)
    }
}

// --- proxy -------------------------------------------------------------------

@Composable
private fun ProxySection(state: VaneUiState, onPatchLocal: (JSONObject, String) -> Unit) {
    val colors = LocalVaneColors.current
    var port by remember(state.settings.local.mixedPort) { mutableStateOf(state.settings.local.mixedPort.toString()) }
    var allowLan by remember(state.settings.local.allowLan) { mutableStateOf(state.settings.local.allowLan) }

    Text(
        "本地代理端口，供同一台设备上支持代理的程序使用（浏览器、终端）。",
        style = VaneLabel,
        color = colors.textMuted,
    )
    OutlinedTextField(
        value = port,
        onValueChange = { port = it.filter { ch -> ch.isDigit() }.take(5) },
        singleLine = true,
        label = { Text("端口", style = VaneLabel) },
        textStyle = VaneMono,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
        modifier = Modifier.fillMaxWidth(),
    )
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text("允许局域网访问", style = VaneBody, color = colors.text, modifier = Modifier.weight(1f))
        Switch(
            checked = allowLan,
            onCheckedChange = { allowLan = it },
            colors = SwitchDefaults.colors(
                checkedThumbColor = colors.bg,
                checkedTrackColor = colors.ok,
                uncheckedThumbColor = colors.textFaint,
                uncheckedTrackColor = colors.raised,
            ),
        )
    }
    TextButton(onClick = {
        val value = port.toIntOrNull() ?: 0
        val body = JSONObject().put("mixedPort", value).put("allowLan", allowLan)
        onPatchLocal(body, "本地代理")
    }) { Text("保存", color = colors.accent, style = VaneLabel) }
}

// --- general -----------------------------------------------------------------

@Composable
private fun GeneralSection(
    state: VaneUiState,
    onPatchLocal: (JSONObject, String) -> Unit,
    onPatchShared: (JSONObject, String) -> Unit,
) {
    val colors = LocalVaneColors.current
    var theme by remember(state.settings.local.themeOverride) { mutableStateOf(state.settings.local.themeOverride) }
    var logLevel by remember(state.settings.general.logLevel) { mutableStateOf(state.settings.general.logLevel) }
    var concurrency by remember(state.settings.general.speedTestConcurrency) {
        mutableStateOf(state.settings.general.speedTestConcurrency.toString())
    }

    Text("主题", style = VaneLabel, color = colors.textFaint)
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        listOf("system" to "跟随系统", "dark" to "深色", "light" to "浅色").forEach { (value, label) ->
            val active = theme == value
            Text(
                label,
                style = VaneLabel,
                color = if (active) colors.accent else colors.textMuted,
                modifier = Modifier
                    .background(
                        if (active) colors.accentSoft else colors.raised,
                        RoundedCornerShape(3.dp),
                    )
                    .clickable {
                        theme = value
                        onPatchLocal(JSONObject().put("themeOverride", value), "主题")
                    }
                    .padding(horizontal = 9.dp, vertical = 4.dp),
            )
        }
    }

    VaneRule()

    Text("日志级别", style = VaneLabel, color = colors.textFaint)
    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        listOf("debug", "info", "warning", "error").forEach { level ->
            val active = logLevel == level
            Text(
                level,
                style = VaneMono.copy(fontSize = 10.sp),
                color = if (active) colors.accent else colors.textMuted,
                modifier = Modifier
                    .background(
                        if (active) colors.accentSoft else colors.raised,
                        RoundedCornerShape(3.dp),
                    )
                    .clickable {
                        logLevel = level
                        onPatchShared(JSONObject().put("logLevel", level), "日志级别")
                    }
                    .padding(horizontal = 8.dp, vertical = 4.dp),
            )
        }
    }

    VaneRule()

    OutlinedTextField(
        value = concurrency,
        onValueChange = { concurrency = it.filter { ch -> ch.isDigit() }.take(2) },
        singleLine = true,
        label = { Text("测速并发", style = VaneLabel) },
        textStyle = VaneMono,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
        modifier = Modifier.fillMaxWidth(),
    )
    TextButton(onClick = {
        val value = concurrency.toIntOrNull() ?: 0
        onPatchShared(JSONObject().put("speedTestConcurrency", value), "测速并发")
    }) { Text("保存", color = colors.accent, style = VaneLabel) }

    if (state.snapshot.lockWarning.isNotEmpty()) {
        Spacer(Modifier.height(8.dp))
        Text(state.snapshot.lockWarning, style = VaneMono.copy(fontSize = 10.sp), color = colors.warn)
    }
    Spacer(Modifier.height(8.dp))
    Text(
        "Vane ${state.snapshot.version.ifEmpty { "—" }} · ${state.snapshot.capabilities.platform}",
        style = VaneMono.copy(fontSize = 9.sp),
        color = colors.textFaint,
    )
}
