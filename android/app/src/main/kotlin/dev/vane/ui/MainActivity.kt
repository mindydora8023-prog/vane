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
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import dev.vane.data.ConnectionsViewDto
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
 * - True Edge-to-Edge: root canvas (`#F2F3F7` / `#0B0C0F`) paints full-bleed under status bar
 *   and gesture navigation bar with zero side rail in any posture.
 * - Unified TopBar: brand mark + `Vane` wordmark on the left, 34.dp borderless recessed groove
 *   navigation (`代理 | 连接 | 配置`) on the right, aligned to the page's horizontal axis.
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
                    delay(3200L)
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

internal fun postureHorizontalPadding(posture: FoldPosture): Dp = when (posture) {
    FoldPosture.OUTER_PORTRAIT -> 16.dp
    FoldPosture.INNER_PORTRAIT -> 20.dp
    FoldPosture.INNER_LANDSCAPE -> 24.dp
}

internal fun postureMaxWidth(posture: FoldPosture): Dp = when (posture) {
    FoldPosture.OUTER_PORTRAIT -> 540.dp
    FoldPosture.INNER_PORTRAIT -> 540.dp
    FoldPosture.INNER_LANDSCAPE -> 980.dp
}

@Composable
private fun VaneAppShell(
    snapshot: SnapshotDto,
    optimistic: OptimisticOverrides,
    uiState: UiTransientState,
    connections: ConnectionsViewDto,
    installedApps: List<InstalledAppInfo>,
    tickFlow: StateFlow<TickDto>,
    onToggleVpn: (Boolean) -> Unit,
    onSelectMode: (String) -> Unit,
    onSelectTab: (MainTab) -> Unit,
    onDismissBanner: () -> Unit,
    viewModel: VaneViewModel,
) {
    val colors = VaneTheme.colors

    // Full-bleed root canvas (#F2F3F7 / #0B0C0F) extends seamlessly behind status & gesture bars.
    BoxWithConstraints(
        modifier = Modifier
            .fillMaxSize()
            .background(colors.bg),
    ) {
        val posture = resolveFoldPosture(
            widthDp = maxWidth.value.toInt(),
            heightDp = maxHeight.value.toInt(),
        )

        Column(modifier = Modifier.fillMaxSize()) {
            VaneUnifiedTopBar(
                posture = posture,
                selectedTab = uiState.selectedTab,
                tickFlow = tickFlow,
                onSelectTab = onSelectTab,
            )

            BannerToastStrip(
                posture = posture,
                message = uiState.bannerMessage,
                isError = uiState.bannerIsError,
                onDismiss = onDismissBanner,
            )

            // Single navigationBarsPadding application at shell content host.
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .navigationBarsPadding(),
            ) {
                when (uiState.selectedTab) {
                    MainTab.PROXY -> ProxyScreen(
                        posture = posture,
                        snapshot = snapshot,
                        optimistic = optimistic,
                        uiState = uiState,
                        tickFlow = tickFlow,
                        onToggleVpn = onToggleVpn,
                        onSelectMode = onSelectMode,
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
        }
    }
}

@Composable
private fun VaneUnifiedTopBar(
    posture: FoldPosture,
    selectedTab: MainTab,
    tickFlow: StateFlow<TickDto>,
    onSelectTab: (MainTab) -> Unit,
) {
    val colors = VaneTheme.colors
    val hPad = postureHorizontalPadding(posture)
    val maxW = postureMaxWidth(posture)
    val navWidth = if (posture == FoldPosture.OUTER_PORTRAIT) 198.dp else 222.dp

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .statusBarsPadding()
            .padding(horizontal = hPad, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Row(
            modifier = Modifier
                .widthIn(max = maxW)
                .fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Row(
                modifier = Modifier.weight(1f),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                VaneLogo(size = 24.dp)
                Spacer(Modifier.width(9.dp))
                Text(
                    text = "Vane",
                    style = VaneTypo.tabular(
                        size = 19.sp,
                        weight = FontWeight.Bold,
                        color = colors.textPrimary,
                    ),
                    maxLines = 1,
                )
            }

            Spacer(Modifier.width(12.dp))

            // 34.dp borderless recessed groove navigation: concentric 10.dp -> 7.dp radii, zero border.
            Row(
                modifier = Modifier
                    .width(navWidth)
                    .height(34.dp)
                    .clip(RoundedCornerShape(10.dp))
                    .background(colors.groove)
                    .padding(3.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                MainTab.entries.forEach { tab ->
                    val selected = tab == selectedTab
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight()
                            .then(
                                if (selected) {
                                    Modifier.shadow(
                                        elevation = 1.5.dp,
                                        shape = RoundedCornerShape(7.dp),
                                        ambientColor = Color.Black.copy(alpha = 0.14f),
                                        spotColor = Color.Black.copy(alpha = 0.18f),
                                    )
                                } else {
                                    Modifier
                                },
                            )
                            .clip(RoundedCornerShape(7.dp))
                            .background(if (selected) colors.grooveThumb else Color.Transparent)
                            .clickable(
                                role = Role.Tab,
                                interactionSource = remember { MutableInteractionSource() },
                                indication = null,
                            ) { onSelectTab(tab) }
                            .padding(horizontal = 4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.Center,
                    ) {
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
                            Spacer(Modifier.width(3.dp))
                            ActiveConnCountLeaf(tickFlow = tickFlow, selected = selected)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun BannerToastStrip(
    posture: FoldPosture,
    message: String?,
    isError: Boolean,
    onDismiss: () -> Unit,
) {
    if (message.isNullOrBlank()) return
    val colors = VaneTheme.colors
    val hPad = postureHorizontalPadding(posture)
    val maxW = postureMaxWidth(posture)

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = hPad)
            .padding(bottom = 8.dp),
        contentAlignment = Alignment.Center,
    ) {
        Row(
            modifier = Modifier
                .widthIn(max = maxW)
                .fillMaxWidth()
                .clip(RoundedCornerShape(12.dp))
                .background(if (isError) colors.dangerSoft else colors.accentSoft)
                .clickable { onDismiss() }
                .padding(horizontal = 14.dp, vertical = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = message,
                style = VaneTypo.tabular(
                    size = 13.sp,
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
}
