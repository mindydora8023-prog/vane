package dev.vane.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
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
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.vane.data.FoldPosture
import dev.vane.data.MainTab
import dev.vane.data.OptimisticOverrides
import dev.vane.data.SnapshotDto
import dev.vane.data.TickDto
import dev.vane.data.resolveFoldPosture
import dev.vane.state.InstalledAppInfo
import dev.vane.state.UiTransientState
import dev.vane.state.VaneViewModel
import dev.vane.ui.components.ActiveConnCountLeaf
import dev.vane.ui.components.SpeedTickerLeaf
import dev.vane.ui.components.VaneSegmentedControl
import dev.vane.ui.components.VaneSwitch
import dev.vane.ui.screens.ConfigScreen
import dev.vane.ui.screens.ConnectionsScreen
import dev.vane.ui.screens.ProxyScreen
import dev.vane.ui.theme.VaneAppTheme
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneLogo
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.StateFlow

/**
 * Single-instance foldable host Activity for Xiaomi 18 Fold 3 postures.
 *
 * - Full `configChanges` in AndroidManifest keeps one Activity and one AIDL Binder
 *   alive across hinge fold/unfold/rotation with zero flicker or tunnel drop.
 * - True Edge-to-Edge (Craft Playbook §2): root container stays full-bleed;
 *   `TabRail`, `TopBar`, and `BottomTabBar` paint full-bleed backgrounds first, then apply
 *   `statusBarsPadding()` / `navigationBarsPadding()` (applied once per shell branch).
 */
class MainActivity : ComponentActivity() {

    private val viewModel: VaneViewModel by viewModels()

    private val vpnPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        if (result.resultCode == RESULT_OK) {
            requestNotificationPermissionIfNeeded()
            viewModel.toggleVpn(enable = true, onNeedPermission = {})
        }
    }

    private val notificationPermissionLauncher = registerForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { /* non-blocking */ }

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)

        setContent {
            val snapshot by viewModel.snapshotFlow.collectAsStateWithLifecycle()
            val optimistic by viewModel.optimisticFlow.collectAsStateWithLifecycle()
            val uiState by viewModel.uiStateFlow.collectAsStateWithLifecycle()
            val connections by viewModel.connectionsFlow.collectAsStateWithLifecycle()
            val installedApps by viewModel.installedAppsFlow.collectAsStateWithLifecycle()

            val sysDark = isSystemInDarkTheme()
            val useDark = when (snapshot.local.theme.lowercase()) {
                "dark" -> true
                "light" -> false
                else -> sysDark
            }

            LaunchedEffect(useDark) {
                val barStyle = if (useDark) {
                    SystemBarStyle.dark(Color.Transparent.toArgb())
                } else {
                    SystemBarStyle.light(Color.Transparent.toArgb(), Color.Transparent.toArgb())
                }
                enableEdgeToEdge(statusBarStyle = barStyle, navigationBarStyle = barStyle)
            }

            val lifecycleOwner = LocalLifecycleOwner.current
            DisposableEffect(lifecycleOwner) {
                val observer = LifecycleEventObserver { _, event ->
                    when (event) {
                        Lifecycle.Event.ON_START -> viewModel.onUiStarted()
                        Lifecycle.Event.ON_STOP -> viewModel.onUiStopped()
                        else -> Unit
                    }
                }
                lifecycleOwner.lifecycle.addObserver(observer)
                onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
            }

            LaunchedEffect(uiState.bannerMessage) {
                if (uiState.bannerMessage != null) {
                    delay(3500L)
                    viewModel.dismissBanner()
                }
            }

            VaneAppTheme(themePref = snapshot.local.theme) {
                VaneAppShell(
                    snapshot = snapshot,
                    optimistic = optimistic,
                    uiState = uiState,
                    connections = connections,
                    installedApps = installedApps,
                    tickFlow = viewModel.tickFlow,
                    onToggleVpn = { enable ->
                        if (enable) requestNotificationPermissionIfNeeded()
                        viewModel.toggleVpn(enable) { intent ->
                            vpnPermissionLauncher.launch(intent)
                        }
                    },
                    onSelectMode = viewModel::setMode,
                    onSelectTab = viewModel::selectTab,
                    onDismissBanner = viewModel::dismissBanner,
                    viewModel = viewModel,
                )
            }
        }
    }

    private fun requestNotificationPermissionIfNeeded() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            if (ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS)
                != PackageManager.PERMISSION_GRANTED
            ) {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }
}

@Composable
private fun VaneAppShell(
    snapshot: SnapshotDto,
    optimistic: OptimisticOverrides,
    uiState: UiTransientState,
    connections: dev.vane.data.ConnectionsViewDto,
    installedApps: List<InstalledAppInfo>,
    tickFlow: StateFlow<TickDto>,
    onToggleVpn: (Boolean) -> Unit,
    onSelectMode: (String) -> Unit,
    onSelectTab: (MainTab) -> Unit,
    onDismissBanner: () -> Unit,
    viewModel: VaneViewModel,
) {
    val colors = VaneTheme.colors
    val effectiveMode = optimistic.effectiveMode(snapshot)

    // Craft Playbook §2: Root BoxWithConstraints stays full-bleed so bar backgrounds extend under system bars.
    BoxWithConstraints(
        modifier = Modifier
            .fillMaxSize()
            .background(colors.bg),
    ) {
        val posture = resolveFoldPosture(
            widthDp = maxWidth.value.toInt(),
            heightDp = maxHeight.value.toInt(),
        )

        if (posture == FoldPosture.OUTER_PORTRAIT) {
            // Outer screen (~425x623dp): TopBar eats statusBarsPadding; BottomTabBar eats navigationBarsPadding once.
            Column(modifier = Modifier.fillMaxSize()) {
                OuterTopBar(
                    vpnActive = snapshot.tunEnabled,
                    vpnTransitioning = uiState.vpnTransitioning,
                    mode = effectiveMode,
                    tickFlow = tickFlow,
                    onToggleVpn = onToggleVpn,
                    onSelectMode = onSelectMode,
                )
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(colors.border),
                )
                BannerToastStrip(
                    message = uiState.bannerMessage,
                    isError = uiState.bannerIsError,
                    onDismiss = onDismissBanner,
                )
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth(),
                ) {
                    ActiveTabScreen(
                        posture = posture,
                        snapshot = snapshot,
                        optimistic = optimistic,
                        uiState = uiState,
                        connections = connections,
                        installedApps = installedApps,
                        tickFlow = tickFlow,
                        viewModel = viewModel,
                    )
                }
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(1.dp)
                        .background(colors.border),
                )
                OuterBottomTabBar(
                    selectedTab = uiState.selectedTab,
                    tickFlow = tickFlow,
                    onSelectTab = onSelectTab,
                )
            }
        } else {
            // Inner Portrait (~608x860dp) & Inner Landscape (~860x608dp):
            // 74.dp TabRail paints sidebar background first, then statusBarsPadding + navigationBarsPadding;
            // Right TopBar paints surface background first, then statusBarsPadding;
            // Right page container applies navigationBarsPadding ONCE.
            Row(modifier = Modifier.fillMaxSize()) {
                InnerTabRail(
                    selectedTab = uiState.selectedTab,
                    vpnActive = snapshot.tunEnabled,
                    tickFlow = tickFlow,
                    onSelectTab = onSelectTab,
                )
                Box(
                    modifier = Modifier
                        .width(1.dp)
                        .fillMaxHeight()
                        .background(colors.border),
                )
                Column(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight(),
                ) {
                    InnerTopBar(
                        posture = posture,
                        snapshot = snapshot,
                        vpnTransitioning = uiState.vpnTransitioning,
                        mode = effectiveMode,
                        tickFlow = tickFlow,
                        onToggleVpn = onToggleVpn,
                        onSelectMode = onSelectMode,
                    )
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(1.dp)
                            .background(colors.border),
                    )
                    BannerToastStrip(
                        message = uiState.bannerMessage,
                        isError = uiState.bannerIsError,
                        onDismiss = onDismissBanner,
                    )
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxWidth()
                            .navigationBarsPadding(),
                    ) {
                        ActiveTabScreen(
                            posture = posture,
                            snapshot = snapshot,
                            optimistic = optimistic,
                            uiState = uiState,
                            connections = connections,
                            installedApps = installedApps,
                            tickFlow = tickFlow,
                            viewModel = viewModel,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ActiveTabScreen(
    posture: FoldPosture,
    snapshot: SnapshotDto,
    optimistic: OptimisticOverrides,
    uiState: UiTransientState,
    connections: dev.vane.data.ConnectionsViewDto,
    installedApps: List<InstalledAppInfo>,
    tickFlow: StateFlow<TickDto>,
    viewModel: VaneViewModel,
) {
    when (uiState.selectedTab) {
        MainTab.PROXY -> ProxyScreen(
            posture = posture,
            snapshot = snapshot,
            optimistic = optimistic,
            uiState = uiState,
            tickFlow = tickFlow,
            onSelectGroup = viewModel::setActiveGroup,
            onSelectOutbound = viewModel::selectOutbound,
            onSearchChange = viewModel::setNodeSearchQuery,
            onSourceFilterChange = viewModel::setSourceFilter,
            onProbeLatency = viewModel::probeLatency,
            onProbeExit = viewModel::probeExit,
            onSetRouteTarget = viewModel::setRouteTarget,
            onUpsertRoute = { tokens, to -> viewModel.upsertRoute(tokens, to) },
            onRemoveRoute = viewModel::removeRoute,
        )

        MainTab.CONNECTIONS -> ConnectionsScreen(
            posture = posture,
            snapshot = snapshot,
            connections = connections,
            onCloseConnection = viewModel::closeConnection,
            onCloseAllConnections = viewModel::closeAllConnections,
            onQuickAssignRoute = { tokens, to -> viewModel.upsertRoute(tokens, to) },
        )

        MainTab.CONFIG -> ConfigScreen(
            posture = posture,
            snapshot = snapshot,
            uiState = uiState,
            installedApps = installedApps,
            onRefreshProviders = viewModel::refreshProviders,
            onToggleProviderEnabled = viewModel::setProviderEnabled,
            onUpsertProvider = viewModel::upsertProvider,
            onRemoveProvider = viewModel::removeProvider,
            onConfigureSync = viewModel::configureSync,
            onRunSync = viewModel::runSync,
            onDismissConflict = viewModel::dismissConflict,
            onOpenSplitTunnelApps = viewModel::loadInstalledAppsIfNeeded,
            onSaveSplitTunnel = viewModel::setSplitTunnel,
            onConfigureTailscale = { en, host, magic, key ->
                viewModel.configureTailscale(en, host, magic, key)
            },
            onResetTailscale = viewModel::resetTailscale,
            onSetAutoStart = viewModel::setAutoStart,
            onSetTheme = viewModel::setTheme,
            onFlushDnsCache = viewModel::flushDnsCache,
            onLoadRawYaml = viewModel::loadRawYaml,
            onValidateYaml = viewModel::validateYaml,
            onSaveRawYaml = viewModel::saveRawYaml,
        )
    }
}

@Composable
private fun InnerTabRail(
    selectedTab: MainTab,
    vpnActive: Boolean,
    tickFlow: StateFlow<TickDto>,
    onSelectTab: (MainTab) -> Unit,
) {
    val colors = VaneTheme.colors
    Column(
        modifier = Modifier
            .width(74.dp)
            .fillMaxHeight()
            .background(colors.sidebar)
            .statusBarsPadding()
            .navigationBarsPadding()
            .padding(vertical = 12.dp, horizontal = 7.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Box(contentAlignment = Alignment.BottomEnd) {
            VaneLogo(size = 28.dp)
            if (vpnActive) {
                Box(
                    modifier = Modifier
                        .size(8.dp)
                        .clip(CircleShape)
                        .background(colors.accent)
                        .border(1.5.dp, colors.sidebar, CircleShape),
                )
            }
        }
        Spacer(Modifier.height(18.dp))

        MainTab.entries.forEach { tab ->
            val selected = tab == selectedTab
            val icon = when (tab) {
                MainTab.PROXY -> VaneIcons.Proxy
                MainTab.CONNECTIONS -> VaneIcons.Connections
                MainTab.CONFIG -> VaneIcons.Config
            }
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(vertical = 3.dp)
                    .clip(RoundedCornerShape(10.dp))
                    .background(if (selected) colors.surface else Color.Transparent)
                    .then(
                        if (selected) Modifier.border(1.dp, colors.borderStrong, RoundedCornerShape(10.dp)) else Modifier,
                    )
                    .clickable(role = Role.Tab) { onSelectTab(tab) }
                    .padding(vertical = 8.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Icon(
                    imageVector = icon,
                    contentDescription = tab.title,
                    tint = if (selected) colors.textPrimary else colors.textSecondary,
                    modifier = Modifier.size(19.dp),
                )
                Spacer(Modifier.height(3.dp))
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    Text(
                        text = tab.title,
                        style = VaneTypo.tabular(
                            size = 11.sp,
                            weight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                            color = if (selected) colors.textPrimary else colors.textSecondary,
                        ),
                    )
                    if (tab == MainTab.CONNECTIONS) {
                        ActiveConnCountLeaf(tickFlow = tickFlow)
                    }
                }
            }
        }
    }
}

@Composable
private fun InnerTopBar(
    posture: FoldPosture,
    snapshot: SnapshotDto,
    vpnTransitioning: Boolean,
    mode: String,
    tickFlow: StateFlow<TickDto>,
    onToggleVpn: (Boolean) -> Unit,
    onSelectMode: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    val compactBar = posture == FoldPosture.INNER_PORTRAIT
    val gap = if (compactBar) 8.dp else 10.dp
    // Background first, then statusBarsPadding — zero partial top decorative color strip!
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(colors.surface)
            .statusBarsPadding()
            .padding(horizontal = if (compactBar) 12.dp else 14.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                modifier = Modifier
                    .size(8.dp)
                    .clip(CircleShape)
                    .background(if (snapshot.tunEnabled) colors.accent else colors.textMuted.copy(alpha = 0.45f)),
            )
            Spacer(Modifier.width(7.dp))
            Text(
                text = when {
                    vpnTransitioning -> "切换中…"
                    snapshot.tunEnabled -> "已连接 · ${snapshot.displayTargetLabel(snapshot.activeProxyTarget())}"
                    else -> "未连接"
                },
                style = VaneTypo.tabular(
                    size = 13.sp,
                    weight = FontWeight.SemiBold,
                    color = if (snapshot.tunEnabled) colors.textPrimary else colors.textSecondary,
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false),
            )
            Spacer(Modifier.width(gap))
            VaneSwitch(
                checked = snapshot.tunEnabled,
                enabled = !vpnTransitioning,
                onCheckedChange = onToggleVpn,
            )
        }

        Spacer(Modifier.width(gap))

        VaneSegmentedControl(
            options = listOf(
                "rule" to "规则",
                "global" to "全局",
                "direct" to "直连",
            ),
            selected = mode.lowercase(),
            onSelect = onSelectMode,
            compact = true,
            modifier = Modifier.width(if (compactBar) 148.dp else 168.dp),
        )

        Spacer(Modifier.width(gap))
        SpeedTickerLeaf(tickFlow = tickFlow, compact = compactBar)
    }
}

@Composable
private fun OuterTopBar(
    vpnActive: Boolean,
    vpnTransitioning: Boolean,
    mode: String,
    tickFlow: StateFlow<TickDto>,
    onToggleVpn: (Boolean) -> Unit,
    onSelectMode: (String) -> Unit,
) {
    val colors = VaneTheme.colors
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .background(colors.surface)
            .statusBarsPadding()
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            VaneLogo(size = 22.dp)
            Spacer(Modifier.width(8.dp))
            Row(
                modifier = Modifier.weight(1f),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    modifier = Modifier
                        .size(7.dp)
                        .clip(CircleShape)
                        .background(if (vpnActive) colors.accent else colors.textMuted.copy(alpha = 0.45f)),
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    text = when {
                        vpnTransitioning -> "正在切换…"
                        vpnActive -> "隧道已连接"
                        else -> "未连接"
                    },
                    style = VaneTypo.tabular(
                        size = 13.sp,
                        weight = FontWeight.SemiBold,
                        color = if (vpnActive) colors.textPrimary else colors.textSecondary,
                    ),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            SpeedTickerLeaf(tickFlow = tickFlow, compact = true)
            Spacer(Modifier.width(8.dp))
            VaneSwitch(
                checked = vpnActive,
                enabled = !vpnTransitioning,
                onCheckedChange = onToggleVpn,
            )
        }

        VaneSegmentedControl(
            options = listOf(
                "rule" to "规则",
                "global" to "全局",
                "direct" to "直连",
            ),
            selected = mode.lowercase(),
            onSelect = onSelectMode,
            modifier = Modifier.fillMaxWidth(),
        )
    }
}

@Composable
private fun OuterBottomTabBar(
    selectedTab: MainTab,
    tickFlow: StateFlow<TickDto>,
    onSelectTab: (MainTab) -> Unit,
) {
    val colors = VaneTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(colors.surface)
            .navigationBarsPadding()
            .padding(horizontal = 10.dp, vertical = 6.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        MainTab.entries.forEach { tab ->
            val selected = tab == selectedTab
            val icon = when (tab) {
                MainTab.PROXY -> VaneIcons.Proxy
                MainTab.CONNECTIONS -> VaneIcons.Connections
                MainTab.CONFIG -> VaneIcons.Config
            }
            Row(
                modifier = Modifier
                    .weight(1f)
                    .height(38.dp)
                    .clip(RoundedCornerShape(9.dp))
                    .background(if (selected) colors.raised else Color.Transparent)
                    .then(
                        if (selected) Modifier.border(1.dp, colors.borderStrong, RoundedCornerShape(9.dp)) else Modifier,
                    )
                    .clickable(role = Role.Tab) { onSelectTab(tab) }
                    .padding(horizontal = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.Center,
            ) {
                Icon(
                    imageVector = icon,
                    contentDescription = tab.title,
                    tint = if (selected) colors.textPrimary else colors.textSecondary,
                    modifier = Modifier.size(17.dp),
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    text = tab.title,
                    style = VaneTypo.tabular(
                        size = 13.sp,
                        weight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                        color = if (selected) colors.textPrimary else colors.textSecondary,
                    ),
                    maxLines = 1,
                )
                if (tab == MainTab.CONNECTIONS) {
                    Spacer(Modifier.width(4.dp))
                    ActiveConnCountLeaf(tickFlow = tickFlow)
                }
            }
        }
    }
}

@Composable
private fun BannerToastStrip(
    message: String?,
    isError: Boolean,
    onDismiss: () -> Unit,
) {
    if (message.isNullOrBlank()) return
    val colors = VaneTheme.colors
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .background(if (isError) colors.dangerSoft else colors.accentSoft)
            .clickable { onDismiss() }
            .padding(horizontal = 14.dp, vertical = 7.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = message,
            style = VaneTypo.tabular(
                size = 12.sp,
                weight = FontWeight.Medium,
                color = if (isError) colors.danger else colors.accent,
            ),
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        Spacer(Modifier.width(8.dp))
        Icon(
            imageVector = VaneIcons.Close,
            contentDescription = "关闭提示",
            tint = if (isError) colors.danger else colors.accent,
            modifier = Modifier.size(14.dp),
        )
    }
}
