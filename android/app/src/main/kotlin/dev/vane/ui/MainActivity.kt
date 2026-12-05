package dev.vane.ui

// The one activity, and the three postures it has to look right in.
//
// **Edge to edge, always.** Android 15 draws every app behind the system bars whether it asks
// to or not, so the honest arrangement is to opt in deliberately and then consume
// `WindowInsets.safeDrawing` once, at the root. That single consumption covers the status bar,
// the gesture bar and the hinge/cutout area; every child then lays out in real space. The
// alternative - scattering padding through the tree - is how a bar ends up under the clock on
// one device and floating above it on another. Phase 3A's debug screen is the cautionary tale:
// its top row sat under the status bar and looked broken to anyone tapping the upper half.
//
// **One activity across the fold.** The manifest handles the configuration change, so unfolding
// does not recreate this activity. Nothing here re-reads state on resume for that reason: the
// view model, its socket and its selection all survive, which is what makes the transition feel
// like a layout change rather than an app restart.
//
// **Lifecycle drives the socket.** ON_START opens the event stream and ON_STOP closes it. That
// is the power requirement: a backgrounded VPN status is not worth a woken radio.

import android.content.Intent
import android.content.res.Configuration
import android.net.VpnService
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.view.WindowCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import dev.vane.state.VaneTab
import dev.vane.state.VaneUiState
import dev.vane.state.VaneViewModel
import dev.vane.ui.screens.ActivityScreen
import dev.vane.ui.screens.OverviewScreen
import dev.vane.ui.screens.ProvidersScreen
import dev.vane.ui.screens.RoutesScreen
import dev.vane.ui.screens.SettingsScreen
import dev.vane.ui.theme.FoldLayoutMode
import dev.vane.ui.theme.LocalVaneColors
import dev.vane.ui.theme.StatusDot
import dev.vane.ui.theme.VaneBadge
import dev.vane.ui.theme.VaneBody
import dev.vane.ui.theme.VaneLabel
import dev.vane.ui.theme.VaneMono
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.foldLayoutMode
import dev.vane.ui.theme.formatRate
import dev.vane.ui.theme.healthLabel
import kotlinx.coroutines.delay

class MainActivity : ComponentActivity() {

    companion object {
        /**
         * Set by the quick-settings tile when it needs the user to approve the VPN.
         *
         * The tile cannot show the consent dialog itself, so it asks for this activity to
         * finish the job: without the extra the user would approve the VPN and then have to
         * find the switch, which is the half-finished flow a tile exists to avoid.
         */
        const val EXTRA_REQUEST_VPN_START = "dev.vane.extra.REQUEST_VPN_START"
    }

    private val viewModel: VaneViewModel by viewModels()

    /** The system's consent flow. A result of RESULT_OK means the tunnel may be raised. */
    private val permissionPrompt = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        if (result.resultCode == RESULT_OK) {
            viewModel.startTunnel()
        } else {
            viewModel.toast("VPN 授权被拒绝", error = true)
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        // Before setContent: the very first frame has to be behind the bars, or the app
        // flickers from an inset layout into an edge-to-edge one.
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
            val isDark = when (state.settings.local.themeOverride) {
                "dark" -> true
                "light" -> false
                else -> (resources.configuration.uiMode and
                    Configuration.UI_MODE_NIGHT_MASK) == Configuration.UI_MODE_NIGHT_YES
            }

            // The bar icons have to flip with the theme. Without this a light theme draws
            // light-grey icons on white, which reads as a broken status bar.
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
                    viewModel = viewModel,
                    onRequestStart = { requestStartVpn() },
                )
            }
        }

        // The socket lives and dies with visibility rather than with the activity's
        // existence: a rotation or a fold must not close it, and a background must.
        lifecycle.addObserver(
            LifecycleEventObserver { _, event ->
                when (event) {
                    Lifecycle.Event.ON_START -> viewModel.onForeground()
                    Lifecycle.Event.ON_STOP -> viewModel.onBackground()
                    // The package-visibility prompt is answered while the app is paused, so
                    // this is the moment the installed-app list can finally be read.
                    Lifecycle.Event.ON_RESUME -> viewModel.onResume()
                    else -> Unit
                }
            },
        )

        handleIntent(intent)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleIntent(intent)
    }

    /** A tap on the tile while consent was missing arrives here. */
    private fun handleIntent(intent: Intent?) {
        if (intent?.getBooleanExtra(EXTRA_REQUEST_VPN_START, false) == true) {
            intent.removeExtra(EXTRA_REQUEST_VPN_START)
            requestStartVpn()
        }
    }

    /**
     * Asks the platform for consent, then starts the tunnel.
     *
     * `VpnService.prepare` returns null when consent was already granted and an Intent when it
     * was not. That Intent is a system surface: it is launched, never bypassed, and a refusal is
     * reported rather than retried.
     */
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

/** The shell: one top bar, one page, and the navigation the posture allows. */
@Composable
private fun VaneRoot(state: VaneUiState, viewModel: VaneViewModel, onRequestStart: () -> Unit) {
    val colors = LocalVaneColors.current

    BoxWithConstraints(
        Modifier
            .fillMaxSize()
            .background(colors.bg)
            // One consumption of the system insets for the whole tree. Everything below
            // this point lays out in real, unobstructed space, so no child has to know
            // whether it is near a status bar, a gesture pill or a hinge.
            .windowInsetsPadding(WindowInsets.safeDrawing),
    ) {
        val mode = foldLayoutMode(maxWidth, maxHeight)
        val compact = mode == FoldLayoutMode.CompactPortrait

        if (compact) {
            Column(Modifier.fillMaxSize()) {
                TopBar(state, compact = true)
                Box(Modifier.weight(1f)) {
                    Page(state, viewModel, compact = true, expanded = false, onRequestStart = onRequestStart)
                }
                TabBar(state = state, onSelect = viewModel::selectTab)
            }
        } else {
            Row(Modifier.fillMaxSize()) {
                TabRail(
                    state = state,
                    onSelect = viewModel::selectTab,
                    tight = mode == FoldLayoutMode.ExpandedLandscape,
                )
                Box(Modifier.width(1.dp).fillMaxHeight().background(colors.border))
                Column(Modifier.weight(1f).fillMaxHeight()) {
                    TopBar(state, compact = true)
                    Box(Modifier.weight(1f)) {
                        Page(state, viewModel, compact = true, expanded = true, onRequestStart = onRequestStart)
                    }
                }
            }
        }

        Toast(state, viewModel)
    }
}

/** The page for the selected tab. One place, so a tab cannot forget a parameter. */
@Composable
private fun Page(
    state: VaneUiState,
    viewModel: VaneViewModel,
    compact: Boolean,
    expanded: Boolean,
    onRequestStart: () -> Unit,
) {
    when (state.tab) {
        VaneTab.Overview -> OverviewScreen(
            state = state,
            compact = compact,
            onToggleTunnel = {
                if (state.tunnelActive) viewModel.stopTunnel() else onRequestStart()
            },
            onSetMode = viewModel::setMode,
            onOpenRoute = {
                viewModel.selectRoute(it)
                viewModel.selectTab(VaneTab.Routes)
            },
            onSelectTab = viewModel::selectTab,
        )
        VaneTab.Activity -> ActivityScreen(
            state = state,
            onCloseConnection = viewModel::closeConnection,
            onCloseAll = viewModel::closeAllConnections,
        )
        VaneTab.Providers -> ProvidersScreen(
            state = state,
            onRefreshAll = viewModel::refreshProviders,
            onRefresh = viewModel::refreshProvider,
            onToggle = viewModel::setProviderEnabled,
            onDelete = viewModel::deleteProvider,
            onAdd = viewModel::addProvider,
            onImport = viewModel::importProvider,
            onImportError = { viewModel.toast(it, error = true) },
        )
        VaneTab.Routes -> RoutesScreen(
            state = state,
            expanded = expanded,
            onOpen = viewModel::selectRoute,
            onSelectNode = viewModel::selectNode,
            onSetPolicy = viewModel::setPolicy,
            onSetLock = viewModel::setLock,
            onProbeSpeed = viewModel::probeSpeed,
            onProbeExit = viewModel::probeExit,
            onAddRule = viewModel::addRule,
            onDeleteRule = viewModel::deleteRule,
            onTestAddress = viewModel::testAddress,
            onPreviewFilter = viewModel::previewRouteFilter,
            onSetFilters = viewModel::setRouteFilters,
        )
        VaneTab.Settings -> SettingsScreen(
            state = state,
            expanded = expanded,
            onSelectSection = viewModel::selectSettingsSection,
            onSaveSplitTunnel = viewModel::saveSplitTunnel,
            onRebuildTunnel = viewModel::rebuildTunnel,
            onRefreshApps = { viewModel.loadInstalledApps(force = true) },
            onSaveSync = viewModel::saveSyncConfig,
            onSyncNow = viewModel::syncNow,
            onTestSync = viewModel::testSync,
            onResolveConflict = viewModel::resolveConflict,
            onUndoSync = viewModel::undoSync,
            onRefreshDevNet = viewModel::refreshDevNet,
            onPatchLocal = viewModel::patchLocal,
            onPatchShared = viewModel::patchShared,
            onSaveTailnet = viewModel::saveTailnet,
            onSaveTailnetKey = viewModel::saveTailnetKey,
            onClearTailnetKey = viewModel::clearTailnetKey,
            onResetTailnet = viewModel::resetTailnetIdentity,
            onRefreshTailnet = viewModel::refreshTailnetStatus,
        )
    }
}

/** Status, the live rate and what the core is busy with. Compact by necessity. */
@Composable
private fun TopBar(state: VaneUiState, compact: Boolean) {
    val colors = LocalVaneColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .height(if (compact) 38.dp else 40.dp)
            .background(colors.surface)
            .padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            "Vane",
            style = VaneBody.copy(fontWeight = FontWeight.SemiBold, letterSpacing = 0.4.sp),
            color = colors.text,
        )
        Spacer(Modifier.width(10.dp))
        StatusDot(state.snapshot.health, size = 6.dp)
        Spacer(Modifier.width(5.dp))
        Text(healthLabel(state.snapshot.health), style = VaneLabel, color = colors.textMuted)

        Spacer(Modifier.weight(1f))

        if (state.tunnelActive) {
            val last = state.snapshot.speed.lastOrNull()
            Text(
                "↓${formatRate(last?.downBps ?: 0)} ↑${formatRate(last?.upBps ?: 0)}",
                style = VaneMono.copy(fontSize = 10.sp),
                color = colors.textFaint,
            )
            Spacer(Modifier.width(8.dp))
        }
        if (!state.coreReady) {
            VaneBadge("核心未就绪", colors.warn, colors.warnSoft)
        } else if (state.busy != null) {
            VaneBadge(state.busy.orEmpty(), colors.accent, colors.accentSoft)
        }
    }
}

/**
 * The rail: words, for a screen with height to spare.
 *
 * `tight` is the unfolded-landscape case, where 608dp of height has to hold a full page: the
 * rail gives back a few dp per row rather than stealing them from the content.
 */
@Composable
private fun TabRail(state: VaneUiState, onSelect: (VaneTab) -> Unit, tight: Boolean) {
    val colors = LocalVaneColors.current
    Column(
        Modifier
            .width(if (tight) 72.dp else 78.dp)
            .fillMaxHeight()
            .background(colors.surface)
            .padding(vertical = 6.dp, horizontal = 4.dp),
        verticalArrangement = Arrangement.spacedBy(if (tight) 1.dp else 2.dp),
    ) {
        VaneTab.entries.forEach { tab ->
            val active = state.tab == tab
            Column(
                Modifier
                    .fillMaxWidth()
                    .clickable { onSelect(tab) }
                    .background(
                        if (active) colors.accentSoft else Color.Transparent,
                        RoundedCornerShape(4.dp),
                    )
                    .padding(vertical = if (tight) 7.dp else 9.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text(
                    tab.label,
                    style = VaneLabel,
                    color = if (active) colors.accent else colors.textMuted,
                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                    maxLines = 1,
                )
            }
        }
    }
}

/** The bottom bar, for the outer screen: five labels across 425dp. */
@Composable
private fun TabBar(state: VaneUiState, onSelect: (VaneTab) -> Unit) {
    val colors = LocalVaneColors.current
    Row(
        Modifier
            .fillMaxWidth()
            .height(52.dp)
            .background(colors.surface)
            .padding(vertical = 4.dp, horizontal = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        VaneTab.entries.forEach { tab ->
            val active = state.tab == tab
            Column(
                Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    .clickable { onSelect(tab) }
                    .background(
                        if (active) colors.accentSoft else Color.Transparent,
                        RoundedCornerShape(4.dp),
                    ),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Center,
            ) {
                Box(
                    Modifier
                        .size(if (active) 4.dp else 3.dp)
                        .background(if (active) colors.accent else Color.Transparent, CircleShape),
                )
                Spacer(Modifier.height(3.dp))
                Text(
                    tab.label,
                    style = VaneLabel.copy(fontSize = 10.sp),
                    color = if (active) colors.accent else colors.textMuted,
                    maxLines = 1,
                )
            }
        }
    }
}

/** A toast that dismisses itself, because a tool should not require a tap to clear. */
@Composable
private fun Toast(state: VaneUiState, viewModel: VaneViewModel) {
    val message = state.toast ?: return
    val colors = LocalVaneColors.current

    LaunchedEffect(message) {
        delay(3200)
        viewModel.clearToast()
    }

    Box(Modifier.fillMaxSize().padding(14.dp), contentAlignment = Alignment.BottomCenter) {
        Row(
            Modifier
                .background(colors.raised, RoundedCornerShape(5.dp))
                .clickable { viewModel.clearToast() }
                .padding(horizontal = 11.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(
                Modifier
                    .size(5.dp)
                    .background(if (state.toastIsError) colors.danger else colors.ok, CircleShape),
            )
            Spacer(Modifier.width(7.dp))
            Text(message, style = VaneLabel, color = colors.text)
        }
    }
}
