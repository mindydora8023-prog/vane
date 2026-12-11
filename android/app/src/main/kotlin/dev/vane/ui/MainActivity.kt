package dev.vane.ui

// The single Activity across Xiaomi 18 Fold's three postures:
//   - Outer portrait (~425 x 623 dp): TopBar + 4-tab bottom bar (Proxy / Providers / Inspect / Settings)
//   - Inner portrait (~608 x 860 dp): Left TabRail (72dp) + full-width single-pane content
//   - Inner landscape (~860 x 608 dp): Left TabRail (72dp) + 2-pane Surge-inspired flagship cockpit

import android.content.Intent
import android.net.VpnService
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import dev.vane.data.Alert
import dev.vane.data.VaneTickState
import dev.vane.state.VaneTab
import dev.vane.state.VaneUiState
import dev.vane.state.VaneViewModel
import dev.vane.ui.screens.ActivityScreen
import dev.vane.ui.screens.ProvidersScreen
import dev.vane.ui.screens.ProxyWorkspaceScreen
import dev.vane.ui.screens.SettingsScreen
import dev.vane.ui.theme.FoldLayoutMode
import dev.vane.ui.theme.LocalBottomInset
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.StatusDot
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneCaption
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneLogo
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.foldLayoutMode
import dev.vane.ui.theme.formatRate
import dev.vane.ui.theme.healthLabel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.StateFlow

class MainActivity : ComponentActivity() {

    companion object {
        const val EXTRA_REQUEST_VPN_START = "dev.vane.extra.REQUEST_VPN_START"
    }

    private val viewModel: VaneViewModel by viewModels()

    private val permissionPrompt = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        if (result.resultCode == RESULT_OK) {
            viewModel.startTunnel()
        } else {
            viewModel.toast("VPN 授权被拒绝", error = true)
        }
    }

    private val notificationPermission = registerForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { /* Foreground VPN works regardless; permission simply makes the status notification visible on Android 13+. */ }

    private fun ensureNotificationPermission() {
        if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.TIRAMISU) {
            val granted = androidx.core.content.ContextCompat.checkSelfPermission(
                this,
                android.Manifest.permission.POST_NOTIFICATIONS,
            ) == android.content.pm.PackageManager.PERMISSION_GRANTED
            if (!granted) {
                notificationPermission.launch(android.Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.auto(
                android.graphics.Color.TRANSPARENT,
                android.graphics.Color.TRANSPARENT,
            ),
            navigationBarStyle = SystemBarStyle.auto(
                android.graphics.Color.TRANSPARENT,
                android.graphics.Color.TRANSPARENT,
            ),
        )
        super.onCreate(savedInstanceState)

        setContent {
            val state by viewModel.state.collectAsState()
            val effectiveTheme = state.settings.local.themeOverride.ifEmpty {
                state.settings.general.theme
            }
            val systemDark = isSystemInDarkTheme()
            val isDark = when (effectiveTheme) {
                "dark" -> true
                "light" -> false
                else -> systemDark
            }

            val view = LocalView.current
            SideEffect {
                val window = (view.context as? ComponentActivity)?.window ?: return@SideEffect
                WindowCompat.getInsetsController(window, view).apply {
                    isAppearanceLightStatusBars = !isDark
                    isAppearanceLightNavigationBars = !isDark
                }
            }

            VaneTheme(dark = isDark) {
                VaneRoot(
                    state = state,
                    tickFlow = viewModel.tick,
                    viewModel = viewModel,
                    onRequestStart = { requestStartVpn() },
                )
            }
        }

        lifecycle.addObserver(
            LifecycleEventObserver { _, event ->
                when (event) {
                    Lifecycle.Event.ON_START -> viewModel.onForeground()
                    Lifecycle.Event.ON_STOP -> viewModel.onBackground()
                    Lifecycle.Event.ON_RESUME -> viewModel.onResume()
                    else -> Unit
                }
            },
        )

        handleIntent(intent)
        ensureNotificationPermission()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleIntent(intent)
        ensureNotificationPermission()
    }

    private fun handleIntent(intent: Intent?) {
        if (intent?.getBooleanExtra(EXTRA_REQUEST_VPN_START, false) == true) {
            intent.removeExtra(EXTRA_REQUEST_VPN_START)
            requestStartVpn()
        }
    }

    private fun requestStartVpn() {
        val consent = try {
            VpnService.prepare(this)
        } catch (error: Throwable) {
            viewModel.toast(error.message ?: "无法读取 VPN 授权状态", error = true)
            return
        }
        if (consent != null) {
            permissionPrompt.launch(consent)
            return
        }
        viewModel.startTunnel()
    }
}

private fun tabIcon(tab: VaneTab): ImageVector = when (tab) {
    VaneTab.Proxy -> VaneIcons.Globe
    VaneTab.Providers -> VaneIcons.Providers
    VaneTab.Inspect -> VaneIcons.Compass
    VaneTab.Settings -> VaneIcons.Settings
}

@Composable
private fun VaneRoot(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    viewModel: VaneViewModel,
    onRequestStart: () -> Unit,
) {
    val colors = LocalVaneColors.current

    fun handleAlert(alert: Alert) {
        when (alert.action) {
            "open_providers" -> viewModel.selectTab(VaneTab.Providers)
            "pick_node" -> {
                if (alert.groupId.isNotEmpty()) viewModel.openProxyGroup(alert.groupId)
                else viewModel.selectTab(VaneTab.Proxy)
            }
            "restart_engine" -> {
                if (state.tunnelActive) viewModel.rebuildTunnel() else onRequestStart()
            }
            else -> viewModel.selectTab(VaneTab.Providers)
        }
    }

    BoxWithConstraints(
        Modifier
            .fillMaxSize()
            .background(colors.bg),
    ) {
        val mode = foldLayoutMode(maxWidth, maxHeight)
        val compact = mode == FoldLayoutMode.CompactPortrait
        val settingsAttention = state.snapshot.sync.conflict != null || state.snapshot.alerts.isNotEmpty()
        val navBottomInset = WindowInsets.navigationBars.asPaddingValues().calculateBottomPadding()

        CompositionLocalProvider(LocalBottomInset provides if (compact) 0.dp else navBottomInset) {
        if (compact) {
            Column(Modifier.fillMaxSize()) {
                TopBar(state = state, tickFlow = tickFlow, compact = true)
                Box(Modifier.weight(1f)) {
                    Page(
                        state = state,
                        tickFlow = tickFlow,
                        viewModel = viewModel,
                        layoutMode = mode,
                        onRequestStart = onRequestStart,
                        onHandleAlert = ::handleAlert,
                    )
                }
                Box(Modifier.fillMaxWidth().height(1.dp).background(colors.border))
                TabBar(
                    state = state,
                    tickFlow = tickFlow,
                    settingsAttention = settingsAttention,
                    onSelect = viewModel::selectTab,
                )
            }
        } else {
            // Unified full-width TopBar eliminates any sidebar seam piercing the status bar.
            // Content area extends edge-to-edge behind the bottom gesture pill; pages consume LocalBottomInset.
            Column(Modifier.fillMaxSize()) {
                TopBar(state = state, tickFlow = tickFlow, compact = false)
                Box(Modifier.fillMaxWidth().height(1.dp).background(colors.border))
                Row(Modifier.weight(1f).fillMaxWidth()) {
                    TabRail(
                        state = state,
                        tickFlow = tickFlow,
                        settingsAttention = settingsAttention,
                        onSelect = viewModel::selectTab,
                        onToggleTunnel = {
                            if (state.tunnelActive) viewModel.stopTunnel() else onRequestStart()
                        },
                        tight = mode == FoldLayoutMode.ExpandedLandscape,
                    )
                    Box(Modifier.width(1.dp).fillMaxHeight().background(colors.border))
                    Box(Modifier.weight(1f).fillMaxHeight()) {
                        Page(
                            state = state,
                            tickFlow = tickFlow,
                            viewModel = viewModel,
                            layoutMode = mode,
                            onRequestStart = onRequestStart,
                            onHandleAlert = ::handleAlert,
                        )
                    }
                }
            }
        }
        }

        Toast(state, viewModel, compact = compact)
    }
}

@Composable
private fun Page(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    viewModel: VaneViewModel,
    layoutMode: FoldLayoutMode,
    onRequestStart: () -> Unit,
    onHandleAlert: (Alert) -> Unit,
) {
    when (state.tab) {
        VaneTab.Proxy -> ProxyWorkspaceScreen(
            state = state,
            tickFlow = tickFlow,
            layoutMode = layoutMode,
            onToggleTunnel = {
                if (state.tunnelActive) viewModel.stopTunnel() else onRequestStart()
            },
            onSetMode = viewModel::setMode,
            onSelectRoute = viewModel::selectRoute,
            onOpenRouteEditor = viewModel::openRoute,
            onCloseRouteEditor = viewModel::closeRouteEditor,
            onConsumeFocus = viewModel::consumeFocusProxyGroup,
            onSelectNode = viewModel::selectNode,
            onSetPolicy = viewModel::setPolicy,
            onSetLock = viewModel::setLock,
            onSetRejectDrop = viewModel::setRejectDrop,
            onSetServices = viewModel::setRouteServices,
            onAddRule = viewModel::addRule,
            onSetRuleDrop = viewModel::setRuleDrop,
            onDeleteRule = viewModel::deleteRule,
            onAddRuleSet = viewModel::addRuleSet,
            onDeleteRuleSet = viewModel::deleteRuleSet,
            onRefreshRuleSet = viewModel::refreshRuleSet,
            onAddAppRule = viewModel::addAppRule,
            onDeleteAppRule = viewModel::deleteAppRule,
            onTestAddress = viewModel::testAddress,
            onPreviewFilter = viewModel::previewRouteFilter,
            onSetFilters = viewModel::setRouteFilters,
            onReorder = viewModel::reorderRoutes,
            onProbeSpeed = viewModel::probeSpeed,
            onProbeExit = viewModel::probeExit,
            onProbeExitBatch = viewModel::probeExitBatch,
            onProbeBandwidthNode = viewModel::probeBandwidthNode,
            onProbeBandwidthGroup = viewModel::probeBandwidthGroup,
            onCancelBandwidthProbe = viewModel::cancelBandwidthProbe,
            onSelectTab = viewModel::selectTab,
            onHandleAlert = onHandleAlert,
            onCopied = { viewModel.toast("已复制：$it") },
        )
        VaneTab.Providers -> ProvidersScreen(
            state = state,
            layoutMode = layoutMode,
            onRefreshAll = viewModel::refreshProviders,
            onRefresh = viewModel::refreshProvider,
            onToggle = viewModel::setProviderEnabled,
            onPatchDialer = viewModel::patchProviderDialer,
            onPatchUpdateHours = viewModel::patchProviderUpdateHours,
            onEdit = viewModel::editProvider,
            onUseImportedRouting = viewModel::useImportedRouting,
            onDelete = viewModel::deleteProvider,
            onAdd = viewModel::addProvider,
            onImport = viewModel::importProvider,
            onImportError = { viewModel.toast(it, error = true) },
            onCopied = { viewModel.toast("已复制：$it") },
        )
        VaneTab.Inspect -> ActivityScreen(
            state = state,
            tickFlow = tickFlow,
            layoutMode = layoutMode,
            onCloseConnection = viewModel::closeConnection,
            onCloseAll = viewModel::closeAllConnections,
            onClearHistory = viewModel::clearConnectionHistory,
            onClearLogs = viewModel::clearLogs,
            onLogsViewed = viewModel::markLogsSeen,
            onAddRule = { groupId, text -> viewModel.addRule(groupId, text) },
            onAddAppRule = viewModel::addAppRule,
            onTestAddress = viewModel::testAddress,
            onQueryDns = viewModel::queryDns,
            onFlushCache = viewModel::flushCache,
            onOpenRoute = viewModel::openRoute,
            onCopied = { viewModel.toast("已复制：$it") },
        )
        VaneTab.Settings -> SettingsScreen(
            state = state,
            layoutMode = layoutMode,
            onSelectSection = viewModel::selectSettingsSection,
            onSaveSplitTunnel = viewModel::saveSplitTunnel,
            onRebuildTunnel = viewModel::rebuildTunnel,
            onRefreshApps = { viewModel.loadInstalledApps(force = true) },
            onSaveSync = viewModel::saveSyncConfig,
            onClearSync = viewModel::clearSyncConfig,
            onBackupSync = viewModel::backupSync,
            onOpenRestorePreview = viewModel::openRestorePreview,
            onDismissRestorePreview = viewModel::dismissRestorePreview,
            onRestoreSync = viewModel::restoreSync,
            onTestSync = viewModel::testSync,
            onResolveConflict = viewModel::resolveConflict,
            onUndoSync = viewModel::undoSync,
            onRefreshDevNet = viewModel::refreshDevNet,
            onPatchLocal = viewModel::patchLocal,
            onPatchShared = viewModel::patchShared,
            onFlushCache = viewModel::flushCache,
            onSetAutoStartOnBoot = viewModel::setAutoStartOnBoot,
            onUpdateRuleAssets = viewModel::updateRuleAssets,
            onSaveTailnet = viewModel::saveTailnet,
            onSaveTailnetKey = viewModel::saveTailnetKey,
            onClearTailnetKey = viewModel::clearTailnetKey,
            onResetTailnet = viewModel::resetTailnetIdentity,
            onRefreshTailnet = viewModel::refreshTailnetStatus,
        )
    }
}

@Composable
private fun TopBar(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    compact: Boolean,
) {
    val colors = LocalVaneColors.current
    Box(
        Modifier
            .fillMaxWidth()
            .background(colors.bg)
            .statusBarsPadding()
            .height(46.dp),
    ) {
        Row(
            Modifier
                .fillMaxSize()
                .padding(horizontal = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (compact) {
                VaneLogo(size = 20.dp)
                Spacer(Modifier.width(8.dp))
                Text(
                    if (state.tab == VaneTab.Proxy) "Vane" else state.tab.label,
                    style = VaneBody.copy(fontWeight = FontWeight.SemiBold, letterSpacing = 0.2.sp),
                    color = colors.text,
                )
                Spacer(Modifier.width(8.dp))
            } else {
                VaneLogo(size = 20.dp)
                Spacer(Modifier.width(9.dp))
                Text(
                    "Vane",
                    style = VaneBody.copy(fontWeight = FontWeight.Bold, letterSpacing = 0.2.sp),
                    color = colors.text,
                )
                Spacer(Modifier.width(8.dp))
                Text("·", style = VaneBody, color = colors.textFaint)
                Spacer(Modifier.width(8.dp))
                Text(
                    state.tab.label,
                    style = VaneBody.copy(fontWeight = FontWeight.SemiBold),
                    color = colors.text,
                )
                Spacer(Modifier.width(10.dp))
            }

            val healthToneBg = when (state.snapshot.health.lowercase()) {
                "ok" -> colors.okSoft
                "degraded" -> colors.warnSoft
                "error" -> colors.dangerSoft
                else -> colors.raised
            }
            val healthToneFg = when (state.snapshot.health.lowercase()) {
                "ok" -> colors.ok
                "degraded" -> colors.warn
                "error" -> colors.danger
                else -> colors.textMuted
            }
            val healthToneBorder = when (state.snapshot.health.lowercase()) {
                "ok" -> colors.ok.copy(alpha = 0.28f)
                "degraded" -> colors.warn.copy(alpha = 0.3f)
                "error" -> colors.danger.copy(alpha = 0.3f)
                else -> colors.border
            }
            Row(
                Modifier
                    .background(healthToneBg, RoundedCornerShape(999.dp))
                    .border(1.dp, healthToneBorder, RoundedCornerShape(999.dp))
                    .padding(horizontal = 8.dp, vertical = 3.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                StatusDot(state.snapshot.health, size = 6.dp)
                Spacer(Modifier.width(5.dp))
                Text(
                    healthLabel(state.snapshot.health),
                    style = VaneCaption.copy(fontWeight = FontWeight.Medium),
                    color = healthToneFg,
                )
            }

            Spacer(Modifier.weight(1f))

            if (state.tunnelActive && (!compact || (state.coreReady && state.busy == null))) {
                TopBarRateReadout(tickFlow)
                Spacer(Modifier.width(8.dp))
            }
            if (!state.coreReady) {
                VaneBadge("核心未就绪", colors.warn, colors.warnSoft)
            } else if (state.busy != null) {
                VaneBadge(state.busy.orEmpty(), colors.accent, colors.accentSoft)
            }
        }
    }
}

/** Isolated fixed-width bunk-bed Up/Down rate readout (zero horizontal jitter on 1Hz ticks). */
@Composable
private fun TopBarRateReadout(tickFlow: StateFlow<VaneTickState>) {
    val colors = LocalVaneColors.current
    val tick by tickFlow.collectAsState()
    val last = tick.speed.lastOrNull()
    Column(
        modifier = Modifier.width(78.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp),
        horizontalAlignment = Alignment.End,
    ) {
        Row(
            horizontalArrangement = Arrangement.spacedBy(4.dp, Alignment.End),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("↑", style = VaneMono.copy(fontSize = 9.5.sp, lineHeight = 11.sp), color = colors.info)
            Text(
                formatRate(last?.upBps ?: 0),
                style = VaneMono.copy(fontSize = 9.5.sp, lineHeight = 11.sp),
                color = colors.textMuted,
                maxLines = 1,
                softWrap = false,
            )
        }
        Row(
            horizontalArrangement = Arrangement.spacedBy(4.dp, Alignment.End),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text("↓", style = VaneMono.copy(fontSize = 9.5.sp, lineHeight = 11.sp), color = colors.ok)
            Text(
                formatRate(last?.downBps ?: 0),
                style = VaneMono.copy(fontSize = 9.5.sp, lineHeight = 11.sp, fontWeight = FontWeight.SemiBold),
                color = colors.text,
                maxLines = 1,
                softWrap = false,
            )
        }
    }
}

@Composable
private fun TabRail(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    settingsAttention: Boolean,
    onSelect: (VaneTab) -> Unit,
    onToggleTunnel: () -> Unit,
    tight: Boolean,
) {
    val colors = LocalVaneColors.current
    Column(
        Modifier
            .width(74.dp)
            .fillMaxHeight()
            .background(colors.sidebar)
            .navigationBarsPadding()
            .padding(vertical = 10.dp, horizontal = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(if (tight) 3.dp else 5.dp),
    ) {

        VaneTab.entries.forEach { tab ->
            val active = state.tab == tab
            val shape = RoundedCornerShape(9.dp)
            Box(
                Modifier
                    .fillMaxWidth()
                    .clip(shape)
                    .background(if (active) colors.accentSoft else Color.Transparent, shape)
                    .clickable { onSelect(tab) }
                    .padding(vertical = if (tight) 6.dp else 8.dp),
            ) {
                Column(
                    Modifier.fillMaxWidth(),
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    Box {
                        Icon(
                            tabIcon(tab),
                            contentDescription = tab.label,
                            tint = if (active) colors.accent else colors.textMuted,
                            modifier = Modifier.size(17.dp),
                        )
                        if (tab == VaneTab.Settings && settingsAttention) {
                            Box(
                                Modifier
                                    .align(Alignment.TopEnd)
                                    .size(6.dp)
                                    .background(colors.warn, CircleShape),
                            )
                        } else if (tab == VaneTab.Inspect && state.unreadLogAlertCount > 0) {
                            Box(
                                Modifier
                                    .align(Alignment.TopEnd)
                                    .size(6.dp)
                                    .background(colors.warn, CircleShape),
                            )
                        }
                    }
                    Spacer(Modifier.height(3.dp))
                    Text(
                        tab.label,
                        style = VaneCaption.copy(
                            fontSize = 10.5.sp,
                            fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                        ),
                        color = if (active) colors.accent else colors.textMuted,
                        maxLines = 1,
                    )
                }
            }
        }

        Spacer(Modifier.weight(1f))

        val up = state.tunnelActive
        val powerShape = RoundedCornerShape(10.dp)
        Box(
            Modifier
                .size(40.dp)
                .clip(powerShape)
                .background(if (up) colors.ok else colors.raised, powerShape)
                .border(1.dp, if (up) colors.ok else colors.border, powerShape)
                .clickable(enabled = state.busy != "切换接管", onClick = onToggleTunnel),
            contentAlignment = Alignment.Center,
        ) {
            Icon(
                VaneIcons.Power,
                contentDescription = if (up) "停止接管" else "开始接管",
                tint = if (up) Color.White else colors.textMuted,
                modifier = Modifier.size(18.dp),
            )
        }
    }
}

@Composable
private fun TabBar(
    state: VaneUiState,
    tickFlow: StateFlow<VaneTickState>,
    settingsAttention: Boolean,
    onSelect: (VaneTab) -> Unit,
) {
    val colors = LocalVaneColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .background(colors.surface)
            .navigationBarsPadding()
            .height(58.dp)
            .padding(vertical = 5.dp, horizontal = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        VaneTab.entries.forEach { tab ->
            val active = state.tab == tab
            val shape = RoundedCornerShape(9.dp)
            Column(
                Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    .clip(shape)
                    .background(if (active) colors.accentSoft else Color.Transparent, shape)
                    .clickable { onSelect(tab) },
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                Box {
                    Icon(
                        tabIcon(tab),
                        contentDescription = tab.label,
                        tint = if (active) colors.accent else colors.textMuted,
                        modifier = Modifier.size(17.dp),
                    )
                    if (tab == VaneTab.Settings && settingsAttention) {
                        Box(
                            Modifier
                                .align(Alignment.TopEnd)
                                .size(6.dp)
                                .background(colors.warn, CircleShape),
                        )
                    } else if (tab == VaneTab.Inspect && state.unreadLogAlertCount > 0) {
                        Box(
                            Modifier
                                .align(Alignment.TopEnd)
                                .size(6.dp)
                                .background(colors.warn, CircleShape),
                        )
                    }
                }
                Spacer(Modifier.height(3.dp))
                Text(
                    tab.label,
                    style = VaneCaption.copy(
                        fontSize = 10.sp,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                    ),
                    color = if (active) colors.accent else colors.textMuted,
                    maxLines = 1,
                    softWrap = false,
                )
            }
        }
    }
}

@Composable
private fun Toast(state: VaneUiState, viewModel: VaneViewModel, compact: Boolean) {
    val message = state.toast ?: return
    val colors = LocalVaneColors.current
    val actionLabel = state.toastActionLabel

    LaunchedEffect(state.toastId, message) {
        delay(if (actionLabel != null) 5200 else 3200)
        viewModel.clearToast()
    }

    val shape = RoundedCornerShape(9.dp)
    val accent = if (state.toastIsError) colors.danger else colors.ok

    Box(
        Modifier
            .fillMaxSize()
            .navigationBarsPadding()
            .padding(start = 16.dp, end = 16.dp, bottom = if (compact) 68.dp else 16.dp),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Row(
            Modifier
                .clip(shape)
                .background(colors.raised, shape)
                .border(1.dp, accent.copy(alpha = 0.45f), shape)
                .clickable { viewModel.clearToast() }
                .padding(horizontal = 13.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Box(Modifier.size(6.dp).background(accent, CircleShape))
            Text(message, style = VaneLabel, color = colors.text, modifier = Modifier.weight(1f, fill = false))
            if (actionLabel != null) {
                val pillShape = RoundedCornerShape(6.dp)
                Text(
                    text = actionLabel,
                    style = VaneLabel.copy(fontWeight = FontWeight.SemiBold),
                    color = colors.accent,
                    modifier = Modifier
                        .clip(pillShape)
                        .background(colors.accentSoft, pillShape)
                        .border(1.dp, colors.accent.copy(alpha = 0.35f), pillShape)
                        .clickable { viewModel.triggerToastAction() }
                        .padding(horizontal = 8.dp, vertical = 3.dp),
                )
            }
        }
    }
}
