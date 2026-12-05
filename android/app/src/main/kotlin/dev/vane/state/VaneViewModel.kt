package dev.vane.state

// The one piece of UI state.
//
// Everything a page needs is here, in one flow: the snapshot, the settings, the connection
// list, the installed apps, and which page and row the user is looking at. Two reasons for
// one object rather than one flow per concern:
//
//  * The pages are views of one document, and splitting them would let a page draw a
//    revision of the snapshot that another page had already replaced.
//  * Selection has to survive a fold, a rotation and a process-wide settings refresh. Keeping
//    it beside the data is what makes that true without a saved-state bundle for each page.
//
// The view model also owns the one thing the user asked for explicitly: the event stream is
// open while the activity is started and closed when it is not. A VPN status that updates
// every second is worth a socket while someone is looking; it is not worth a wakeup while
// the phone is in a pocket.

import android.app.Application
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.os.IBinder
import android.util.Log
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import dev.vane.data.Connections
import dev.vane.data.InstalledApp
import dev.vane.data.LogLine
import dev.vane.data.RouteFilterPreview
import dev.vane.data.RuleTest
import dev.vane.data.Settings
import dev.vane.data.SpeedSample
import dev.vane.data.SyncConfig
import dev.vane.data.TailnetStatus
import dev.vane.data.VaneApiClient
import dev.vane.data.VaneSnapshot
import dev.vane.vpn.IVaneControl
import dev.vane.vpn.VaneVpnService
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** The five pages. */
enum class VaneTab(val label: String) {
    Overview("总览"),
    Activity("活动"),
    Providers("订阅"),
    Routes("路由"),
    Settings("设置"),
}

/** Which section of the settings page is open. Used by the rail and the compact list. */
enum class SettingsSection(val label: String) {
    SplitTunnel("分应用代理"),
    Tailnet("内置 Tailscale"),
    Sync("加密同步"),
    DevNet("局域网直连"),
    Proxy("本地代理"),
    General("通用与主题"),
}

/** Everything a page can draw. */
data class VaneUiState(
    val snapshot: VaneSnapshot = VaneSnapshot.empty,
    val settings: Settings = Settings.defaults,
    val syncConfig: SyncConfig = SyncConfig.empty,
    val connections: Connections = Connections.empty,
    val logs: List<LogLine> = emptyList(),
    val installedApps: List<InstalledApp> = emptyList(),
    val appsLoaded: Boolean = false,

    /**
     * A scan is in flight.
     *
     * Separate from [appsLoaded] because the two answer different questions: this one is
     * "is the list being read right now" (so the page can say so and a second scan does not
     * start), while that one is "has a non-empty list ever been read".
     */
    val appsLoading: Boolean = false,

    val tab: VaneTab = VaneTab.Overview,
    val settingsSection: SettingsSection = SettingsSection.SplitTunnel,
    val selectedRouteId: String? = null,

    /** Bumped on every tick so a sparkline can redraw without diffing a list. */
    val speedRing: List<Long> = emptyList(),

    val busy: String? = null,
    val toast: String? = null,
    val toastIsError: Boolean = false,

    val connected: Boolean = false,
    val coreReady: Boolean = false,
    val coreError: String? = null,

    /** Whether the tunnel is up, from the service rather than from the snapshot. */
    val tunnelActive: Boolean = false,

    /**
     * The last answer from the built-in tailnet's own status request.
     *
     * It is separate from the snapshot because it costs a MagicDNS round trip: the
     * snapshot carries the switch (which is a file read), and this carries the address the
     * node was given (which is a network answer).
     */
    val tailnetStatus: TailnetStatus = TailnetStatus.empty,
)

class VaneViewModel(app: Application) : AndroidViewModel(app) {

    private val _state = MutableStateFlow(VaneUiState())
    val state: StateFlow<VaneUiState> = _state.asStateFlow()

    private var client: VaneApiClient? = null
    private var control: IVaneControl? = null
    private var activityPollJob: Job? = null
    private var foreground = false

    /**
     * Owns the bind/rebind cycle.
     *
     * The two callbacks that mean "the core is gone" are not the same callback, and on
     * newer Android versions a killed `:vpn` reports through `onBindingDied` instead of
     * `onServiceDisconnected`. Both are routed here so recovery does not depend on which
     * one the platform chose to send.
     */
    private val coordinator = CoreBindingCoordinator(
        scope = viewModelScope,
        bind = { bindControl() },
        unbind = { unbindControl() },
        onLost = {
            control = null
            client?.shutdown()
            client = null
            _state.update { it.copy(connected = false, coreReady = false, tunnelActive = false) }
        },
        onConnectedAction = {
            // The Binder getters block until the core is up, so they must not run on Main.
            connect()
            val ready = client != null
            if (ready) {
                refreshAll()
                if (foreground) {
                    openEvents()
                    restartActivityPolling()
                }
            }
            ready
        },
    )

    private val binding = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, binder: IBinder?) {
            control = IVaneControl.Stub.asInterface(binder)
            Log.i(Tag, "bound to the core")
            // A cold launch races this callback: ON_START can fire before the binder
            // arrives, in which case onForeground had no client to build and this is the
            // first chance to read anything. Repeating the work in the coordinator is what
            // makes the first screen show real state instead of waiting for a resume.
            coordinator.onServiceConnected()
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            Log.w(Tag, "the core disconnected; rebinding")
            coordinator.onServiceDisconnected()
        }

        // Called when the remote process is gone for good rather than merely unbinding.
        // Without this, a killed :vpn leaves the UI bound to a dead binder forever.
        override fun onBindingDied(name: ComponentName) {
            Log.w(Tag, "the core's binding died; rebinding")
            coordinator.onBindingDied()
        }
    }

    init {
        coordinator.start()
    }

    // --- lifecycle -------------------------------------------------------------

    /**
     * Binds the control interface.
     *
     * BIND_AUTO_CREATE is what makes the bind start :vpn and boot the core, which is why the
     * app can show settings before the user has ever granted VPN permission.
     */
    fun bindService() {
        coordinator.start()
    }

    private fun bindControl(): Boolean {
        val intent = Intent(getApplication(), VaneVpnService::class.java)
            .setAction(VaneVpnService.ACTION_BIND_CONTROL)
        return getApplication<Application>().bindService(
            intent, binding, Context.BIND_AUTO_CREATE or Context.BIND_IMPORTANT,
        )
    }

    private fun unbindControl() {
        try {
            getApplication<Application>().unbindService(binding)
        } catch (error: Throwable) {
            // Already unbound: the platform throws when the connection is gone, which is
            // exactly the state a recovery path is usually in.
            Log.w(Tag, "cannot unbind the core", error)
        }
    }

    fun unbindService() {
        coordinator.close()
    }

    /**
     * The activity is visible: read fresh state and open the stream.
     *
     * The explicit reads matter even with a stream open: the stream carries changes from
     * here on, and a phone that was asleep for an hour has no backlog to replay.
     */
    fun onForeground() {
        foreground = true
        // A backgrounded app whose core died has an outstanding retry that the system may
        // have throttled; coming back is when the user expects it to work again.
        coordinator.onForeground()
        viewModelScope.launch {
            connect()
            refreshAll()
            openEvents()
            restartActivityPolling()
        }
    }

    /**
     * The activity is resumed: fill in the app list if it is still empty.
     *
     * This is the second half of the HyperOS fix. The first scan runs before the system's
     * package-visibility prompt has been answered and legitimately returns nothing; the
     * prompt is dismissed while the app is paused, so resuming is the moment the list can
     * finally be read - and it must not require the user to restart the app.
     */
    fun onResume() {
        val current = _state.value
        if (shouldRescanAppsOnResume(current.tab, current.installedApps.isEmpty(), current.appsLoading)) {
            loadInstalledApps(force = true)
        }
    }

    /**
     * The activity is not visible: close the stream and stop polling.
     *
     * This is the power requirement, and it is deliberately blunt - the socket is closed,
     * not merely muted. A socket that parses a snapshot every second in the background keeps
     * the radio awake for a screen nobody is looking at.
     */
    fun onBackground() {
        foreground = false
        client?.closeEvents()
        activityPollJob?.cancel()
        activityPollJob = null
    }

    // --- connection ------------------------------------------------------------

    private suspend fun connect() {
        if (client != null) return
        val service = control ?: return
        // Both getters block until the core is up (the service waits on its own latch), so
        // they run off Main: a cold boot would otherwise stall the first frame.
        val (endpoint, token) = withContext(Dispatchers.IO) {
            val endpoint = try {
                service.apiEndpoint
            } catch (error: Throwable) {
                Log.w(Tag, "cannot read the endpoint", error)
                null
            }
            val token = try {
                service.apiToken
            } catch (error: Throwable) {
                null
            }
            endpoint to token
        }
        if (endpoint.isNullOrEmpty() || token.isNullOrEmpty()) {
            _state.update { it.copy(coreReady = false, coreError = "核心尚未就绪") }
            return
        }
        client = VaneApiClient(endpoint, token)
        _state.update { it.copy(coreReady = true, coreError = null) }
    }

    private fun openEvents() {
        val api = client ?: return
        api.openEvents(
            onSnapshot = { snapshot ->
                val active = realTunnelActive()
                _state.update {
                    it.copy(
                        snapshot = snapshot,
                        connected = true,
                        tunnelActive = active,
                        speedRing = (it.speedRing + tailRate(snapshot)).takeLast(RingSize),
                    )
                }
            },
            onTick = { downBps, upBps, ts, counters ->
                // A tick is one second: the sample, the totals and the connection count. It
                // is what keeps the sparkline and the header rate moving between snapshots,
                // and closing the socket on ON_STOP is what stops it entirely.
                _state.update {
                    val samples = (it.snapshot.speed + SpeedSample(ts, downBps, upBps)).takeLast(RingSize)
                    it.copy(
                        speedRing = (it.speedRing + downBps).takeLast(RingSize),
                        snapshot = it.snapshot.copy(speed = samples, counters = counters),
                    )
                }
            },
            onClosed = { _state.update { it.copy(connected = false) } },
        )
        _state.update { it.copy(connected = true) }
    }

    /** One number per snapshot for the sparkline: the latest download rate. */
    private fun tailRate(snapshot: VaneSnapshot): Long =
        snapshot.speed.lastOrNull()?.downBps ?: 0

    /**
     * The tunnel's real state, asked of the `:vpn` process that owns it.
     *
     * Deliberately not `snapshot.takeover.enabled`: that is the core's stored flag, and a
     * killed `:vpn` leaves it saying true over a tunnel that no longer exists. The switch
     * must follow the device. A binder that has gone away (process dying) answers false,
     * which is the truthful answer and drops the switch back to off instead of hanging on
     * a dead tunnel - the user then turns it on again with a normal consent-checked tap.
     */
    private fun realTunnelActive(): Boolean = try {
        control?.isVpnRunning() == true
    } catch (error: Throwable) {
        false
    }

    // --- reads -----------------------------------------------------------------

    fun refreshAll() {
        viewModelScope.launch {
            val api = client ?: return@launch
            try {
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                val settings = withContext(Dispatchers.IO) { api.settings() }
                val sync = withContext(Dispatchers.IO) { api.syncConfig() }
                val active = realTunnelActive()
                _state.update {
                    it.copy(
                        snapshot = snapshot,
                        settings = settings,
                        syncConfig = sync,
                        connected = true,
                        coreReady = true,
                        tunnelActive = active,
                    )
                }
            } catch (error: Throwable) {
                _state.update { it.copy(coreError = error.message, connected = false) }
            }
        }
    }

    /**
     * Loads the installed-app list.
     *
     * Two guards, and they are not the same guard: [appsLoaded] skips a scan that has
     * already produced a usable list, while [appsLoading] skips a scan that is running.
     * The reduction is what keeps an empty answer from being remembered as an answer.
     */
    fun loadInstalledApps(force: Boolean = false) {
        val current = _state.value
        if (current.appsLoading) return
        if (current.appsLoaded && !force) return
        _state.update { it.copy(appsLoading = true) }
        viewModelScope.launch {
            val apps = withContext(Dispatchers.IO) { scanInstalledApps() }
            val outcome = reduceAppScan(apps)
            _state.update {
                it.copy(
                    installedApps = outcome.apps,
                    appsLoaded = outcome.loaded,
                    appsLoading = outcome.loading,
                )
            }
        }
    }

    private fun scanInstalledApps(): List<InstalledApp> {
        val context = getApplication<Application>()
        val manager = context.packageManager
        val self = context.packageName
        return manager.getInstalledApplications(PackageManager.MATCH_ALL)
            .asSequence()
            // Vane is never offered as a choice: it is already kept out of its own tunnel
            // by the service, and showing a checkbox that cannot be unticked would be a lie.
            .filter { it.packageName != self }
            .map { info ->
                InstalledApp(
                    packageName = info.packageName,
                    label = manager.getApplicationLabel(info).toString(),
                    system = (info.flags and ApplicationInfo.FLAG_SYSTEM) != 0,
                )
            }
            .sortedWith(compareBy({ it.system }, { it.label.lowercase() }))
            .toList()
    }

    // --- activity page ---------------------------------------------------------

    /** Polls connections and logs while that page is open and the app is visible. */
    fun onActivityPageOpened() = restartActivityPolling()

    private fun restartActivityPolling() {
        activityPollJob?.cancel()
        if (!foreground || _state.value.tab != VaneTab.Activity) return
        activityPollJob = viewModelScope.launch {
            while (true) {
                val api = client
                if (api != null) {
                    try {
                        val connections = withContext(Dispatchers.IO) { api.connections() }
                        val logs = withContext(Dispatchers.IO) { api.logs("") }
                        _state.update { it.copy(connections = connections, logs = logs) }
                    } catch (error: Throwable) {
                        // A failed poll is not worth a toast every second; the page keeps
                        // the last good list and the next tick tries again.
                    }
                }
                delay(1000)
            }
        }
    }

    // --- navigation ------------------------------------------------------------

    fun selectTab(tab: VaneTab) {
        _state.update { it.copy(tab = tab, selectedRouteId = null) }
        when (tab) {
            VaneTab.Activity -> restartActivityPolling()
            VaneTab.Settings -> loadInstalledApps()
            else -> {
                activityPollJob?.cancel()
                activityPollJob = null
            }
        }
    }

    fun selectRoute(id: String?) {
        _state.update { it.copy(selectedRouteId = id) }
    }

    fun selectSettingsSection(section: SettingsSection) {
        _state.update { it.copy(settingsSection = section) }
        if (section == SettingsSection.SplitTunnel) loadInstalledApps()
    }

    // --- actions ---------------------------------------------------------------

    /**
     * Turns the tunnel off.
     *
     * Starting is the activity's business, because it needs the platform's consent flow;
     * stopping needs nothing, so it lives here where the binder already is.
     */
    fun stopTunnel() {
        val service = control ?: run {
            toast("核心未连接", error = true)
            return
        }
        try {
            service.stopVpn()
        } catch (error: Throwable) {
            toast(error.message ?: "关闭失败", error = true)
        }
    }

    /**
     * Asks the service to raise the tunnel. Consent must already have been granted.
     *
     * The activity calls this only after `VpnService.prepare` returned null, which is why
     * there is no consent check here: a second one would be a second prompt.
     */
    fun startTunnel() {
        val intent = Intent(getApplication(), VaneVpnService::class.java)
            .setAction(VaneVpnService.ACTION_START_VPN)
        try {
            getApplication<Application>().startForegroundService(intent)
        } catch (error: Throwable) {
            toast(error.message ?: "启动失败", error = true)
        }
    }

    /**
     * Rebuilds the tunnel so a saved split-tunnel list takes effect.
     *
     * The core is untouched, so the endpoint, the token and this very page survive: only the
     * interface is replaced.
     */
    fun rebuildTunnel() {
        val service = control ?: run {
            toast("核心未连接", error = true)
            return
        }
        try {
            service.rebuildTunnel()
            toast("隧道已按新的应用列表重建")
        } catch (error: Throwable) {
            toast(error.message ?: "重建失败", error = true)
        }
    }

    fun saveSplitTunnel(mode: String, apps: List<String>, rebuild: Boolean) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        viewModelScope.launch {
            try {
                withContext(Dispatchers.IO) { api.saveSplitTunnel(mode, apps) }
                // The local cache is updated from the server's answer rather than from the
                // request: the server trims and de-duplicates, and the checkbox list must
                // show what was actually saved.
                val settings = withContext(Dispatchers.IO) { api.settings() }
                _state.update { it.copy(settings = settings) }
                if (rebuild && _state.value.tunnelActive) {
                    rebuildTunnel()
                } else {
                    toast("已保存，下次连接时生效")
                }
            } catch (error: Throwable) {
                toast(error.message ?: "保存失败", error = true)
            }
        }
    }

    fun setMode(mode: String) = mutate("切换模式") { it.setMode(mode) }

    fun selectNode(groupId: String, node: String) = mutate("选择节点") { it.selectNode(groupId, node) }

    fun setPolicy(groupId: String, policy: String) = mutate("切换策略") { it.setPolicy(groupId, policy) }

    fun setLock(groupId: String, locked: Boolean) = mutate("出口锁定") { it.setLock(groupId, locked) }

    fun setRouteFilters(
        groupId: String,
        selectionMode: String,
        selectedNodes: List<String>,
        include: String,
        exclude: String,
        regex: Boolean,
        providers: List<String>,
    ) = mutate("保存节点选择") {
        it.setRouteFilters(groupId, selectionMode, selectedNodes, include, exclude, regex, providers)
    }

    /** Measures a draft selection; a failure leaves the editor showing nothing rather than a wrong count. */
    fun previewRouteFilter(
        groupId: String,
        selectionMode: String,
        selectedNodes: List<String>,
        include: String,
        exclude: String,
        regex: Boolean,
        providers: List<String>,
        onResult: (RouteFilterPreview?) -> Unit,
    ) {
        val api = client ?: return
        viewModelScope.launch {
            val result = try {
                withContext(Dispatchers.IO) {
                    api.previewRouteFilter(groupId, selectionMode, selectedNodes, include, exclude, regex, providers)
                }
            } catch (error: Throwable) {
                null
            }
            onResult(result)
        }
    }

    fun addRule(groupId: String, text: String) = mutate("添加规则") { it.addRule(groupId, text) }

    fun deleteRule(groupId: String, ruleId: String) = mutate("删除规则") { it.deleteRule(groupId, ruleId) }

    fun probeSpeed(groupId: String?) = mutate("测速") { it.probeSpeed(groupId) }

    fun probeExit(node: String) = mutate("落地探测") { it.probeExit(node) }

    fun refreshProviders() {
        val api = client ?: return
        val ids = _state.value.snapshot.providers.filter { it.enabled }.map { it.id }
        if (ids.isEmpty()) {
            toast("没有已启用的订阅", error = true)
            return
        }
        _state.update { it.copy(busy = "刷新订阅") }
        viewModelScope.launch {
            var failures = 0
            try {
                withContext(Dispatchers.IO) {
                    // One call per provider: the API refreshes one at a time, and a single
                    // failure should not stop the rest.
                    for (id in ids) {
                        try {
                            api.refreshProvider(id)
                        } catch (error: Throwable) {
                            failures++
                        }
                    }
                }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                _state.update { it.copy(snapshot = snapshot, busy = null) }
                if (failures == 0) toast("订阅已刷新") else toast("$failures 个订阅刷新失败", error = true)
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                toast(error.message ?: "刷新失败", error = true)
            }
        }
    }

    fun refreshProvider(id: String) = mutate("刷新订阅") { it.refreshProvider(id) }

    fun addProvider(name: String, url: String, links: List<String>, hours: Int) =
        mutate("添加订阅") { it.addProvider(name, url, links, hours) }

    /** Imports a local file the picker already read via the ContentResolver. */
    fun importProvider(name: String, fileName: String, content: String) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(busy = "导入文件") }
        viewModelScope.launch {
            try {
                withContext(Dispatchers.IO) { api.importProvider(name, fileName, content) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                _state.update { it.copy(snapshot = snapshot, busy = null) }
                toast("已导入本地节点文件")
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                toast(error.message ?: "导入失败", error = true)
            }
        }
    }

    fun setProviderEnabled(id: String, enabled: Boolean) =
        mutate(if (enabled) "启用订阅" else "停用订阅") { it.setProviderEnabled(id, enabled) }

    fun deleteProvider(id: String) = mutate("删除订阅") { it.deleteProvider(id) }

    fun closeConnection(id: String) = mutate("断开连接", showToast = false) { it.closeConnection(id) }

    fun closeAllConnections() = mutate("断开全部", showToast = false) { it.closeAllConnections() }

    fun testAddress(host: String, onResult: (RuleTest?) -> Unit) {
        val api = client ?: return
        viewModelScope.launch {
            val result = try {
                withContext(Dispatchers.IO) { api.testAddress(host) }
            } catch (error: Throwable) {
                toast(error.message ?: "测试失败", error = true)
                null
            }
            onResult(result)
        }
    }

    fun saveSyncConfig(body: JSONObject, passphrase: String) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        viewModelScope.launch {
            try {
                // The passphrase is sent and then forgotten: it is stored by the core under
                // the Keystore, and the UI never holds it, never writes it and never reads
                // it back.
                val config = withContext(Dispatchers.IO) { api.updateSyncConfig(body) }
                _state.update { it.copy(syncConfig = config) }
                toast("同步设置已保存")
            } catch (error: Throwable) {
                toast(error.message ?: "保存失败", error = true)
            }
        }
    }

    fun syncNow() = mutate("立即同步") { it.syncNow() }

    fun testSync() = mutate("测试连接") { it.testSync() }

    fun resolveConflict(choice: String) = mutate("解决冲突") { it.resolveConflict(choice) }

    fun undoSync() = mutate("撤销同步") { it.undoSync() }

    fun refreshDevNet() = mutate("刷新局域网拓扑") { it.refreshDevNet() }

    // --- the built-in tailnet --------------------------------------------------

    /**
     * Saves the switch, the node name and the suffix.
     *
     * The answer is kept as the section's own state rather than thrown away, because the
     * core may have repaired what was typed (a hostname with a capital letter becomes
     * lowercase) and the field has to show what was actually saved.
     */
    fun saveTailnet(enabled: Boolean, hostname: String, suffix: String) =
        tailnetCall("保存内置 Tailscale") { it.setTailnetPrefs(enabled, hostname, suffix) }

    /**
     * Stores the auth key.
     *
     * The key is handed to the core once and not kept: the field is cleared after this
     * returns, so a screenshot of the page cannot contain a credential.
     */
    fun saveTailnetKey(authKey: String) {
        if (authKey.isBlank()) {
            toast("Auth Key 不能为空", error = true)
            return
        }
        tailnetCall("保存 Auth Key") { it.setTailnetKey(authKey.trim()) }
    }

    fun clearTailnetKey() = tailnetCall("清除 Auth Key") { it.clearTailnetKey() }

    fun resetTailnetIdentity() = tailnetCall("重置节点身份") { it.resetTailnetIdentity() }

    /** Asks the tailnet where this phone is. Slow by nature: it may start the client. */
    fun refreshTailnetStatus() = tailnetCall("检查 tailnet", announce = false) { it.tailnetStatus() }

    /**
     * Runs one tailnet request, stores what came back, and rebuilds the tunnel if the core
     * says the change needs one.
     *
     * A change made while the VPN is up cannot restart the engine - stopping it closes the
     * TUN device the service owns - so the core answers with needsTunnelRebuild and the
     * service re-establishes the device, which is the only way to close the old tailscale
     * client without leaving it connected.
     */
    private fun tailnetCall(
        label: String,
        announce: Boolean = true,
        block: (VaneApiClient) -> TailnetStatus,
    ) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(busy = label) }
        viewModelScope.launch {
            try {
                val status = withContext(Dispatchers.IO) { block(api) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                _state.update { it.copy(snapshot = snapshot, tailnetStatus = status, busy = null) }
                if (status.needsTunnelRebuild && _state.value.tunnelActive) {
                    rebuildTunnel()
                    return@launch
                }
                if (announce) {
                    val message = if (status.running || status.tailnet.active) {
                        "$label 完成"
                    } else {
                        "$label 完成，tailnet 尚未连通"
                    }
                    this@VaneViewModel.toast(message)
                }
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                this@VaneViewModel.toast(error.message ?: "$label 失败", error = true)
            }
        }
    }

    fun patchLocal(body: JSONObject, label: String) = mutate(label) { it.patchLocal(body) }

    fun patchShared(body: JSONObject, label: String) = mutate(label) { it.patchShared(body) }

    /** Runs one mutation, refreshes the snapshot afterwards, and reports either outcome. */
    private fun mutate(label: String, showToast: Boolean = true, block: (VaneApiClient) -> Unit) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(busy = label) }
        viewModelScope.launch {
            try {
                withContext(Dispatchers.IO) { block(api) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                val settings = withContext(Dispatchers.IO) { api.settings() }
                _state.update {
                    it.copy(snapshot = snapshot, settings = settings, busy = null)
                }
                if (showToast) toast("$label 完成")
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                toast(error.message ?: "$label 失败", error = true)
            }
        }
    }

    fun toast(message: String, error: Boolean = false) {
        _state.update { it.copy(toast = message, toastIsError = error) }
    }

    fun clearToast() = _state.update { it.copy(toast = null) }

    override fun onCleared() {
        activityPollJob?.cancel()
        coordinator.close()
        client?.shutdown()
        client = null
        super.onCleared()
    }

    private companion object {
        const val Tag = "VaneViewModel"

        /** How many samples the sparkline keeps. One a second, so a minute. */
        const val RingSize = 60
    }
}
