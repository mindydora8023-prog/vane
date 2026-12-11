package dev.vane.state

// Single source of UI state for Android, with 1Hz telemetry cleanly isolated in `tick`
// so inactive tabs and heavy node lists never recompose once a second.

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
import dev.vane.data.ConnectionHistoryItem
import dev.vane.data.Connections
import dev.vane.data.DNSQueryResult
import dev.vane.data.ExitProbeResult
import dev.vane.data.InstalledApp
import dev.vane.data.LogLine
import dev.vane.data.RouteFilterPreview
import dev.vane.data.RuleTest
import dev.vane.data.Settings
import dev.vane.data.SpeedSample
import dev.vane.data.SyncConfig
import dev.vane.data.SyncRestorePreview
import dev.vane.data.TailnetStatus
import dev.vane.data.TickRoute
import dev.vane.data.VaneApiClient
import dev.vane.data.VaneApiException
import dev.vane.data.VaneSnapshot
import dev.vane.data.VaneTickState
import dev.vane.vpn.BootPrefs
import dev.vane.vpn.IVaneControl
import dev.vane.vpn.VaneVpnService
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject

/** The four flagship destinations: unified Proxy workspace, Providers, Inspect, and Settings. */
enum class VaneTab(val label: String) {
    Proxy("代理"),
    Providers("订阅"),
    Inspect("诊断"),
    Settings("设置"),
}

/** Which section of the settings page is open. */
enum class SettingsSection(val label: String) {
    SplitTunnel("分应用代理"),
    Tailnet("内置 Tailscale"),
    Sync("加密同步"),
    DevNet("局域网直连"),
    Proxy("本地代理"),
    General("通用与主题"),
}

/** Everything a page draws (excluding 1Hz telemetry which lives in [VaneViewModel.tick]). */
data class VaneUiState(
    val snapshot: VaneSnapshot = VaneSnapshot.empty,
    val settings: Settings = Settings.defaults,
    val syncConfig: SyncConfig = SyncConfig.empty,
    val restorePreview: SyncRestorePreview? = null,
    val restorePreviewOpen: Boolean = false,
    val restorePreviewLoading: Boolean = false,
    val restorePreviewError: String? = null,
    val connections: Connections = Connections.empty,
    val history: List<ConnectionHistoryItem> = emptyList(),
    val logs: List<LogLine> = emptyList(),
    val unreadLogAlertCount: Int = 0,
    val lastSeenLogAlertTs: Long = 0L,
    val installedApps: List<InstalledApp> = emptyList(),
    val appsLoaded: Boolean = false,
    val appsLoading: Boolean = false,

    val tab: VaneTab = VaneTab.Proxy,
    val settingsSection: SettingsSection = SettingsSection.SplitTunnel,
    val selectedRouteId: String? = null,
    val editingRouteId: String? = null,
    val expandedProxyGroups: Map<String, Boolean> = emptyMap(),
    val focusProxyGroupId: String? = null,

    /** Cached exit probes keyed by node name, merged cleanly into NodeCard/Picker. */
    val exitProbes: Map<String, ExitProbeResult> = emptyMap(),
    val probingNodes: Set<String> = emptySet(),
    val batchProbing: Boolean = false,

    val busy: String? = null,
    val toast: String? = null,
    val toastIsError: Boolean = false,
    val toastId: Long = 0L,
    val toastActionLabel: String? = null,

    val connected: Boolean = false,
    val coreReady: Boolean = false,
    val coreError: String? = null,
    val tunnelActive: Boolean = false,
    val tailnetStatus: TailnetStatus = TailnetStatus.empty,
    val autoStartOnBoot: Boolean = false,
)

class VaneViewModel(app: Application) : AndroidViewModel(app) {

    private val _state = MutableStateFlow(VaneUiState())
    val state: StateFlow<VaneUiState> = _state.asStateFlow()

    private val _tick = MutableStateFlow(VaneTickState())
    val tick: StateFlow<VaneTickState> = _tick.asStateFlow()

    private var client: VaneApiClient? = null
    private var control: IVaneControl? = null
    private val connectMutex = Mutex()
    private var activityPollJob: Job? = null
    private var wsReconnectJob: Job? = null
    private var previewJob: Job? = null
    private var wsReconnectAttempt = 0
    private var previewSeq = 0L
    private var lastAuthRecoverAt = 0L
    private var foreground = false
    private var nextToastId = 0L
    private var pendingToastAction: (() -> Unit)? = null

    private val coordinator = CoreBindingCoordinator(
        scope = viewModelScope,
        bind = { bindControl() },
        unbind = { unbindControl() },
        onLost = {
            control = null
            wsReconnectJob?.cancel()
            wsReconnectJob = null
            client?.shutdown()
            client = null
            _state.update { it.copy(connected = false, coreReady = false, tunnelActive = false) }
        },
        onConnectedAction = {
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
            coordinator.onServiceConnected()
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            Log.w(Tag, "the core disconnected; rebinding")
            coordinator.onServiceDisconnected()
        }

        override fun onBindingDied(name: ComponentName) {
            Log.w(Tag, "the core's binding died; rebinding")
            coordinator.onBindingDied()
        }
    }

    init {
        _state.update { it.copy(autoStartOnBoot = BootPrefs.isAutoStartEnabled(app)) }
        coordinator.start()
    }

    // --- lifecycle -------------------------------------------------------------

    fun bindService() {
        coordinator.start()
    }

    private fun bindControl(): Boolean {
        val intent = Intent(getApplication(), VaneVpnService::class.java)
            .setAction(VaneVpnService.ACTION_BIND_CONTROL)
        return getApplication<Application>().bindService(
            intent,
            binding,
            Context.BIND_AUTO_CREATE or Context.BIND_IMPORTANT,
        )
    }

    private fun unbindControl() {
        try {
            getApplication<Application>().unbindService(binding)
        } catch (error: Throwable) {
            Log.w(Tag, "cannot unbind the core", error)
        }
    }

    fun unbindService() {
        coordinator.close()
    }

    fun onForeground() {
        foreground = true
        wsReconnectAttempt = 0
        coordinator.onForeground()
        if (client != null) {
            refreshAll()
            openEvents()
            restartActivityPolling()
        }
    }

    fun onResume() {
        val current = _state.value
        if (shouldRescanAppsOnResume(current.tab, current.installedApps.isEmpty(), current.appsLoading)) {
            loadInstalledApps(force = true)
        }
    }

    fun onBackground() {
        foreground = false
        wsReconnectJob?.cancel()
        wsReconnectJob = null
        client?.closeEvents()
        activityPollJob?.cancel()
        activityPollJob = null
    }

    // --- connection ------------------------------------------------------------

    private suspend fun connect() = connectMutex.withLock {
        if (client != null) return
        val service = control ?: return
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
        if (control !== service || client != null) return
        if (endpoint.isNullOrEmpty() || token.isNullOrEmpty()) {
            _state.update { it.copy(coreReady = false, coreError = "核心尚未就绪") }
            return
        }
        client = VaneApiClient(endpoint, token)
        _state.update { it.copy(coreReady = true, coreError = null) }
    }

    private fun openEvents() {
        val api = client ?: return
        wsReconnectJob?.cancel()
        wsReconnectJob = null
        api.openEvents(
            onSnapshot = { snapshot ->
                viewModelScope.launch(Dispatchers.Main.immediate) {
                    wsReconnectAttempt = 0
                    applySnapshot(snapshot)
                }
            },
            onTick = { downBps, upBps, ts, counters, routeNodes ->
                viewModelScope.launch(Dispatchers.Main.immediate) {
                    wsReconnectAttempt = 0
                    _tick.update { current ->
                        val samples = (current.speed + SpeedSample(ts, downBps, upBps)).takeLast(RingSize)
                        current.copy(
                            speed = samples,
                            counters = counters,
                            routeNodes = if (routeNodes.isEmpty()) current.routeNodes else routeNodes,
                        )
                    }
                }
            },
            onClosed = {
                viewModelScope.launch(Dispatchers.Main.immediate) {
                    _state.update { it.copy(connected = false) }
                    scheduleWsReconnect()
                }
            },
            onNotice = { kind, text ->
                viewModelScope.launch(Dispatchers.Main.immediate) {
                    toast(text, error = kind == "warn")
                }
            },
        )
        _state.update { it.copy(connected = true) }
    }

    private fun scheduleWsReconnect() {
        if (!foreground || client == null) return
        if (wsReconnectJob?.isActive == true) return
        val delays = WsBackoffMs
        val delayMs = delays[wsReconnectAttempt.coerceAtMost(delays.lastIndex)]
        wsReconnectAttempt += 1
        wsReconnectJob = viewModelScope.launch {
            delay(delayMs)
            wsReconnectJob = null
            if (foreground && client != null) {
                refreshAll()
                openEvents()
            }
        }
    }

    private suspend fun applySnapshot(snapshot: VaneSnapshot) {
        val active = withContext(Dispatchers.IO) { realTunnelActive() }
        val currentSnap = _state.value.snapshot
        val sameInstance = currentSnap.instanceId.isNotEmpty() &&
            currentSnap.instanceId == snapshot.instanceId
        if (sameInstance && snapshot.revision < currentSnap.revision) {
            return
        }
        _state.update { current ->
            val currentSame = current.snapshot.instanceId.isNotEmpty() &&
                current.snapshot.instanceId == snapshot.instanceId
            if (currentSame && snapshot.revision < current.snapshot.revision) {
                return@update current
            }
            current.copy(
                snapshot = snapshot,
                connected = true,
                coreReady = true,
                tunnelActive = active,
            )
        }
        _tick.update { current ->
            val routeMap = snapshot.routes.associate {
                it.id to TickRoute(it.currentNode, it.currentDelay, it.failedNodes)
            }
            current.copy(
                speed = if (snapshot.speed.isNotEmpty()) snapshot.speed.takeLast(RingSize) else current.speed,
                counters = snapshot.counters,
                routeNodes = routeMap,
            )
        }
    }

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
                val (snapshot, settings, sync) = withContext(Dispatchers.IO) {
                    val snap = api.snapshot()
                    val set = api.settings()
                    val sc = api.syncConfig()
                    Triple(snap, set, sc)
                }
                applySnapshot(snapshot)
                _state.update {
                    it.copy(
                        settings = settings,
                        syncConfig = sync,
                    )
                }
                viewModelScope.launch {
                    val tn = withContext(Dispatchers.IO) { runCatching { api.tailnetStatus() }.getOrNull() }
                    if (tn != null) {
                        _state.update { it.copy(tailnetStatus = tn) }
                    }
                }
                viewModelScope.launch {
                    val warnLogs = withContext(Dispatchers.IO) { runCatching { api.logs("warning") }.getOrNull() }
                    if (warnLogs != null) {
                        _state.update { current ->
                            val unread = warnLogs.count { it.ts > current.lastSeenLogAlertTs }
                            current.copy(unreadLogAlertCount = unread)
                        }
                    }
                }
            } catch (error: Throwable) {
                if (recoverFromUnauthorized(error)) return@launch
                _state.update { it.copy(coreError = error.message, connected = false) }
            }
        }
    }

    private fun recoverFromUnauthorized(error: Throwable): Boolean {
        if (error !is VaneApiException || error.statusCode != 401) return false
        wsReconnectJob?.cancel()
        wsReconnectJob = null
        client?.shutdown()
        client = null
        _state.update { it.copy(connected = false) }
        val now = System.currentTimeMillis()
        if (now - lastAuthRecoverAt > 2000L && control != null) {
            lastAuthRecoverAt = now
            viewModelScope.launch {
                connect()
                if (client != null) {
                    refreshAll()
                    if (foreground) openEvents()
                }
            }
        }
        return true
    }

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
            .filter { it.packageName != self }
            .distinctBy { it.packageName }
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

    fun onActivityPageOpened() = restartActivityPolling()

    private fun restartActivityPolling() {
        activityPollJob?.cancel()
        if (!foreground || _state.value.tab != VaneTab.Inspect) return
        activityPollJob = viewModelScope.launch {
            while (true) {
                val api = client
                if (api != null) {
                    try {
                        val connections = withContext(Dispatchers.IO) { api.connections() }
                        val history = withContext(Dispatchers.IO) { api.connectionHistory() }
                        val logs = withContext(Dispatchers.IO) { api.logs("") }
                        _state.update { current ->
                            val unread = logs.count { line ->
                                val lv = line.level.lowercase()
                                (lv == "error" || lv == "warning" || lv == "warn") && line.ts > current.lastSeenLogAlertTs
                            }
                            current.copy(
                                connections = connections,
                                history = history,
                                logs = logs,
                                unreadLogAlertCount = unread,
                            )
                        }
                    } catch (error: Throwable) {
                        if (recoverFromUnauthorized(error)) break
                        // Retry on next tick
                    }
                }
                delay(1000)
            }
        }
    }

    // --- navigation ------------------------------------------------------------

    fun selectTab(tab: VaneTab) {
        _state.update {
            it.copy(
                tab = tab,
                editingRouteId = if (tab == VaneTab.Proxy) it.editingRouteId else null,
            )
        }
        when (tab) {
            VaneTab.Inspect -> {
                restartActivityPolling()
                loadInstalledApps()
            }
            VaneTab.Settings -> loadInstalledApps()
            else -> {
                activityPollJob?.cancel()
                activityPollJob = null
            }
        }
    }

    /** Opens a route group's rules & policy editor inside the unified Proxy workspace. */
    fun openRoute(id: String) {
        activityPollJob?.cancel()
        activityPollJob = null
        _state.update {
            it.copy(
                tab = VaneTab.Proxy,
                selectedRouteId = id,
                editingRouteId = id,
            )
        }
    }

    fun closeRouteEditor() {
        _state.update { it.copy(editingRouteId = null) }
    }

    /** Navigates to the unified Proxy tab and focuses [groupId] for quick node picking. */
    fun openProxyGroup(groupId: String) {
        activityPollJob?.cancel()
        activityPollJob = null
        _state.update {
            it.copy(
                tab = VaneTab.Proxy,
                selectedRouteId = groupId,
                editingRouteId = null,
                expandedProxyGroups = it.expandedProxyGroups + (groupId to true),
                focusProxyGroupId = groupId,
            )
        }
    }

    fun setProxyGroupExpanded(groupId: String, expanded: Boolean) {
        _state.update { it.copy(expandedProxyGroups = it.expandedProxyGroups + (groupId to expanded)) }
    }

    fun setAllProxyGroupsExpanded(groupIds: List<String>, expanded: Boolean) {
        _state.update {
            val next = it.expandedProxyGroups.toMutableMap()
            groupIds.forEach { id -> next[id] = expanded }
            it.copy(expandedProxyGroups = next)
        }
    }

    fun consumeFocusProxyGroup() {
        _state.update { if (it.focusProxyGroupId != null) it.copy(focusProxyGroupId = null) else it }
    }

    fun selectRoute(id: String?) {
        _state.update { it.copy(selectedRouteId = id) }
    }

    fun selectSettingsSection(section: SettingsSection) {
        _state.update { it.copy(settingsSection = section) }
        if (section == SettingsSection.SplitTunnel) loadInstalledApps()
    }

    // --- actions ---------------------------------------------------------------

    fun stopTunnel() {
        val service = control ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(busy = "切换接管") }
        try {
            service.stopVpn()
            reconcileTunnelState(expectActive = false)
        } catch (error: Throwable) {
            _state.update { it.copy(busy = null) }
            toast(error.message ?: "关闭失败", error = true)
        }
    }

    fun startTunnel() {
        val intent = Intent(getApplication(), VaneVpnService::class.java)
            .setAction(VaneVpnService.ACTION_START_VPN)
        _state.update { it.copy(busy = "切换接管") }
        try {
            getApplication<Application>().startForegroundService(intent)
            reconcileTunnelState(expectActive = true)
        } catch (error: Throwable) {
            _state.update { it.copy(busy = null) }
            toast(error.message ?: "启动失败", error = true)
        }
    }

    private fun reconcileTunnelState(expectActive: Boolean) {
        viewModelScope.launch {
            var active = withContext(Dispatchers.IO) { realTunnelActive() }
            var lastErr = ""
            for (attempt in 0 until 12) {
                delay(350)
                active = withContext(Dispatchers.IO) { realTunnelActive() }
                if (active == expectActive) break
                if (expectActive) {
                    val err = withContext(Dispatchers.IO) { runCatching { control?.lastError.orEmpty() }.getOrDefault("") }
                    if (err.isNotEmpty() && attempt >= 2) {
                        lastErr = err
                        break
                    }
                }
            }
            _state.update {
                it.copy(
                    tunnelActive = active,
                    busy = if (it.busy == "切换接管") null else it.busy,
                )
            }
            if (expectActive && !active && lastErr.isNotEmpty()) {
                toast("隧道启动失败：$lastErr", error = true)
            }
            refreshAll()
        }
    }

    fun rebuildTunnel() {
        val service = control ?: run {
            toast("核心未连接", error = true)
            return
        }
        try {
            service.rebuildTunnel()
            toast("隧道已按最新配置重建")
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

    fun setMode(mode: String) {
        val prevMode = _state.value.snapshot.mode
        if (prevMode == mode) return
        _state.update { s -> s.copy(snapshot = s.snapshot.copy(mode = mode)) }
        mutate(
            label = "切换模式",
            showToast = false,
            onError = { _state.update { s -> s.copy(snapshot = s.snapshot.copy(mode = prevMode)) } },
        ) { it.setMode(mode) }
    }

    fun selectNode(groupId: String, node: String) {
        val prevSnapshot = _state.value.snapshot
        val prevTick = _tick.value
        val targetRoute = prevSnapshot.routes.firstOrNull { it.id == groupId }
        val pickedNode = targetRoute?.nodes?.firstOrNull { it.name == node }
        if (targetRoute != null) {
            val nextDelay = pickedNode?.delay ?: targetRoute.currentDelay
            _state.update { s ->
                s.copy(
                    snapshot = s.snapshot.copy(
                        routes = s.snapshot.routes.map { r ->
                            if (r.id != groupId) r
                            else r.copy(
                                currentNode = node,
                                currentDelay = nextDelay,
                                nodes = r.nodes.map { n -> n.copy(selected = n.name == node) },
                            )
                        },
                    ),
                )
            }
            _tick.update { t ->
                val cur = t.routeNodes[groupId]
                t.copy(
                    routeNodes = t.routeNodes + (groupId to dev.vane.data.TickRoute(
                        node = node,
                        delay = nextDelay,
                        failedNodes = cur?.failedNodes ?: targetRoute.failedNodes,
                    )),
                )
            }
        }
        mutate(
            label = "选择节点",
            showToast = false,
            onError = {
                _state.update { s -> s.copy(snapshot = prevSnapshot) }
                _tick.value = prevTick
            },
        ) { it.selectNode(groupId, node) }
    }

    fun setPolicy(groupId: String, policy: String) {
        val prevRoutes = _state.value.snapshot.routes
        _state.update { s ->
            s.copy(
                snapshot = s.snapshot.copy(
                    routes = s.snapshot.routes.map { r -> if (r.id == groupId) r.copy(policy = policy) else r },
                ),
            )
        }
        mutate(
            label = "切换策略",
            showToast = false,
            onError = { _state.update { s -> s.copy(snapshot = s.snapshot.copy(routes = prevRoutes)) } },
        ) { it.setPolicy(groupId, policy) }
    }

    fun setLock(groupId: String, locked: Boolean) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        viewModelScope.launch {
            _state.update { it.copy(busy = "出口锁定") }
            try {
                val warning = withContext(Dispatchers.IO) { api.setLock(groupId, locked) }
                refreshAll()
                if (warning.isNotEmpty()) {
                    toast(warning, error = true)
                } else {
                    toast(if (locked) "已开启出口锁定" else "已关闭出口锁定")
                }
            } catch (error: Throwable) {
                if (!recoverFromUnauthorized(error)) {
                    toast(error.message ?: "出口锁定失败", error = true)
                }
            } finally {
                _state.update { if (it.busy == "出口锁定") it.copy(busy = null) else it }
            }
        }
    }

    fun setRejectDrop(groupId: String, drop: Boolean) = mutate(
        label = "切换静音丢弃",
        successMessage = if (drop) "已开启整组静音丢弃（REJECT-DROP）" else "已切回普通拦截（REJECT）",
    ) { it.setRejectDrop(groupId, drop) }

    fun setRouteServices(groupId: String, services: List<String>) = mutate(
        label = "更新内置服务",
        showToast = false,
    ) { it.setRouteServices(groupId, services) }

    fun reorderRoutes(ids: List<String>) = mutate("调整路由优先级", showToast = false) { it.reorderRoutes(ids) }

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
        val api = client ?: run {
            onResult(null)
            return
        }
        val seq = ++previewSeq
        previewJob?.cancel()
        previewJob = viewModelScope.launch {
            val result = try {
                withContext(Dispatchers.IO) {
                    api.previewRouteFilter(groupId, selectionMode, selectedNodes, include, exclude, regex, providers)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (error: Throwable) {
                null
            }
            if (seq == previewSeq) {
                onResult(result)
            }
        }
    }

    fun addRule(groupId: String, text: String, drop: Boolean = false) =
        mutate("添加规则") { it.addRule(groupId, text, drop) }

    fun setRuleDrop(groupId: String, ruleId: String, drop: Boolean) = mutate(
        label = "切换拦截方式",
        showToast = false,
    ) { it.setRuleDrop(groupId, ruleId, drop) }

    fun deleteRule(groupId: String, ruleId: String) {
        val deleted = _state.value.snapshot.routes
            .firstOrNull { it.id == groupId }
            ?.rules
            ?.firstOrNull { it.id == ruleId }
        val ruleText = deleted?.text
        val ruleDrop = deleted?.drop ?: false
        mutate(
            label = "删除规则",
            showToast = false,
            successMessage = "已删除规则",
            successActionLabel = if (!ruleText.isNullOrEmpty()) "撤销" else null,
            successAction = if (!ruleText.isNullOrEmpty()) ({ addRule(groupId, ruleText, ruleDrop) }) else null,
        ) {
            it.deleteRule(groupId, ruleId)
        }
    }

    fun addRuleSet(name: String, groupId: String, url: String) = mutate("添加规则集") { it.addRuleSet(name, groupId, url) }

    fun deleteRuleSet(id: String) = mutate("删除规则集") { it.deleteRuleSet(id) }

    fun refreshRuleSet(id: String) = mutate("更新规则集") { it.refreshRuleSet(id) }

    fun addAppRule(groupId: String, process: String) = mutate("添加应用分流") { it.addAppRule(groupId, process) }

    fun deleteAppRule(process: String) {
        val prevGroup = _state.value.settings.local.appRules
            .firstOrNull { it.process.equals(process, ignoreCase = true) }
            ?.groupId
        mutate(
            label = "移除应用分流",
            showToast = false,
            successMessage = "已移除应用分流",
            successActionLabel = if (!prevGroup.isNullOrEmpty()) "撤销" else null,
            successAction = if (!prevGroup.isNullOrEmpty()) ({ addAppRule(prevGroup, process) }) else null,
        ) {
            it.deleteAppRule(process)
        }
    }

    fun probeSpeed(groupId: String?) = mutate("测速") { it.probeSpeed(groupId) }

    fun probeExit(node: String) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(probingNodes = it.probingNodes + node) }
        viewModelScope.launch {
            try {
                val res = withContext(Dispatchers.IO) { api.probeExit(node) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                applySnapshot(snapshot)
                _state.update {
                    it.copy(
                        exitProbes = it.exitProbes + (res.node to res),
                        probingNodes = it.probingNodes - node,
                    )
                }
                val loc = listOf(res.country, res.colo).filter { s -> s.isNotEmpty() }.joinToString(" · ")
                val warpTag = if (res.warp) " · WARP" else ""
                val msg = if (loc.isNotEmpty()) "实测出口：$loc$warpTag" else "已探测落地"
                toast(msg)
            } catch (error: Throwable) {
                _state.update { it.copy(probingNodes = it.probingNodes - node) }
                toast(error.message ?: "落地探测失败", error = true)
            }
        }
    }

    fun probeExitBatch(groupId: String?, force: Boolean = false) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        if (_state.value.batchProbing) return
        _state.update { it.copy(batchProbing = true, busy = "批量验真") }
        viewModelScope.launch {
            try {
                val res = withContext(Dispatchers.IO) { api.probeExitBatch(groupId = groupId, force = force) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                applySnapshot(snapshot)
                _state.update { current ->
                    val merged = current.exitProbes.toMutableMap()
                    res.results.forEach { item -> merged[item.node] = item }
                    current.copy(exitProbes = merged, batchProbing = false, busy = null)
                }
                val summary = if (res.failed > 0) {
                    "已验真 ${res.results.size} 节点（${res.failed} 失败）"
                } else {
                    "已完成 ${res.results.size} 个节点出口验真"
                }
                toast(summary, error = res.results.isEmpty() && res.failed > 0)
            } catch (error: Throwable) {
                _state.update { it.copy(batchProbing = false, busy = null) }
                toast(error.message ?: "批量验真失败", error = true)
            }
        }
    }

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
                    for (id in ids) {
                        try {
                            api.refreshProvider(id)
                        } catch (error: Throwable) {
                            failures++
                        }
                    }
                }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                applySnapshot(snapshot)
                _state.update { it.copy(busy = null) }
                if (failures == 0) toast("订阅已刷新") else toast("$failures 个订阅刷新失败", error = true)
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                toast(error.message ?: "刷新失败", error = true)
            }
        }
    }

    fun refreshProvider(id: String) = mutate("刷新订阅") { it.refreshProvider(id) }

    fun addProvider(name: String, url: String, links: List<String>, hours: Int, dialerProxy: String = "") =
        mutate("添加订阅") { it.addProvider(name, url, links, hours, dialerProxy) }

    fun importProvider(name: String, fileName: String, content: String, dialerProxy: String = "") {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(busy = "导入文件") }
        viewModelScope.launch {
            try {
                withContext(Dispatchers.IO) { api.importProvider(name, fileName, content, dialerProxy) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                applySnapshot(snapshot)
                _state.update { it.copy(busy = null) }
                toast("已导入本地节点文件")
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                toast(error.message ?: "导入失败", error = true)
            }
        }
    }

    fun patchProviderDialer(id: String, dialerProxy: String) =
        mutate(if (dialerProxy.isEmpty()) "取消中转" else "设置中转代理") {
            it.patchProvider(id, JSONObject().put("dialerProxy", dialerProxy))
        }

    fun patchProviderUpdateHours(id: String, updateHours: Int) =
        mutate(if (updateHours > 0) "开启自动更新" else "关闭自动更新") {
            it.patchProvider(id, JSONObject().put("updateHours", updateHours))
        }

    fun editProvider(
        id: String,
        name: String,
        url: String?,
        links: List<String>?,
        updateHours: Int?,
        dialerProxy: String,
    ) = mutate("保存订阅", successMessage = "订阅源已更新") {
        val body = JSONObject()
            .put("name", name.trim())
            .put("dialerProxy", dialerProxy.trim())
        if (url != null) body.put("url", url.trim())
        if (links != null) body.put("links", org.json.JSONArray(links))
        if (updateHours != null) body.put("updateHours", updateHours)
        it.patchProvider(id, body)
    }

    fun setProviderEnabled(id: String, enabled: Boolean) =
        mutate(if (enabled) "启用订阅" else "停用订阅") { it.setProviderEnabled(id, enabled) }

    fun deleteProvider(id: String) = mutate("删除订阅") { it.deleteProvider(id) }

    fun useImportedRouting(id: String) = mutate("使用自带路由") { it.useImportedRouting(id) }

    fun closeConnection(id: String) = mutate("断开连接", showToast = false) { it.closeConnection(id) }

    fun closeAllConnections() = mutate("断开全部", showToast = false) { it.closeAllConnections() }

    fun clearConnectionHistory() {
        val api = client ?: return
        viewModelScope.launch {
            try {
                withContext(Dispatchers.IO) { api.clearConnectionHistory() }
                _state.update { it.copy(history = emptyList()) }
                toast("已清空历史记录")
            } catch (error: Throwable) {
                toast(error.message ?: "清空失败", error = true)
            }
        }
    }

    fun markLogsSeen() {
        _state.update { current ->
            val maxTs = current.logs.maxOfOrNull { it.ts } ?: System.currentTimeMillis()
            val nextSeen = maxOf(current.lastSeenLogAlertTs, maxTs, System.currentTimeMillis())
            current.copy(lastSeenLogAlertTs = nextSeen, unreadLogAlertCount = 0)
        }
    }

    fun clearLogs() {
        val api = client ?: return
        viewModelScope.launch {
            try {
                withContext(Dispatchers.IO) { api.clearLogs() }
                val now = System.currentTimeMillis()
                _state.update {
                    it.copy(
                        logs = emptyList(),
                        unreadLogAlertCount = 0,
                        lastSeenLogAlertTs = maxOf(it.lastSeenLogAlertTs, now),
                    )
                }
                toast("已清空日志")
            } catch (error: Throwable) {
                toast(error.message ?: "清空日志失败", error = true)
            }
        }
    }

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

    fun queryDns(name: String, type: String = "A", onResult: (DNSQueryResult?) -> Unit) {
        val api = client ?: return
        viewModelScope.launch {
            val result = try {
                withContext(Dispatchers.IO) { api.queryDns(name, type) }
            } catch (error: Throwable) {
                toast(error.message ?: "DNS 查询失败", error = true)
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
                val config = withContext(Dispatchers.IO) { api.updateSyncConfig(body) }
                _state.update { it.copy(syncConfig = config) }
                toast("同步设置已保存")
            } catch (error: Throwable) {
                toast(error.message ?: "保存失败", error = true)
            }
        }
    }

    fun clearSyncConfig() {
        val api = client ?: return
        viewModelScope.launch {
            try {
                withContext(Dispatchers.IO) { api.clearSyncConfig() }
                val config = withContext(Dispatchers.IO) { api.syncConfig() }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                applySnapshot(snapshot)
                _state.update { it.copy(syncConfig = config) }
                toast("同步配置已清除")
            } catch (error: Throwable) {
                toast(error.message ?: "清除失败", error = true)
            }
        }
    }

    fun syncNow() {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(busy = "立即同步") }
        viewModelScope.launch {
            try {
                val reply = withContext(Dispatchers.IO) { api.syncNow() }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                val settings = withContext(Dispatchers.IO) { api.settings() }
                applySnapshot(snapshot)
                _state.update { it.copy(settings = settings, busy = null) }
                toast(if (reply.pulled) "已从云端拉取最新配置" else "同步完成")
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                if (!recoverFromUnauthorized(error)) {
                    toast(error.message ?: "立即同步失败", error = true)
                }
            }
        }
    }

    fun backupSync() = mutate("备份到云端") { it.backupSync() }

    fun openRestorePreview() {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update {
            it.copy(
                restorePreviewOpen = true,
                restorePreviewLoading = true,
                restorePreviewError = null,
                restorePreview = null,
            )
        }
        viewModelScope.launch {
            try {
                val preview = withContext(Dispatchers.IO) { api.previewRestoreSync() }
                _state.update {
                    it.copy(
                        restorePreviewLoading = false,
                        restorePreview = preview,
                    )
                }
            } catch (error: Throwable) {
                _state.update {
                    it.copy(
                        restorePreviewLoading = false,
                        restorePreviewError = error.message ?: "读取云端差异失败",
                    )
                }
            }
        }
    }

    fun dismissRestorePreview() {
        _state.update {
            it.copy(
                restorePreviewOpen = false,
                restorePreviewLoading = false,
                restorePreviewError = null,
            )
        }
    }

    fun restoreSync(mode: String) {
        _state.update { it.copy(restorePreviewOpen = false) }
        val label = if (mode == "merge") "兼容恢复" else "覆盖恢复"
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(busy = label) }
        viewModelScope.launch {
            try {
                val reply = withContext(Dispatchers.IO) { api.restoreSync(mode) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                val settings = withContext(Dispatchers.IO) { api.settings() }
                applySnapshot(snapshot)
                _state.update { it.copy(settings = settings, busy = null) }
                if (reply.applied) {
                    toast("${label}完成", actionLabel = "撤销", action = { undoSync() })
                } else {
                    toast("云端与本机一致，无需恢复")
                }
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                if (!recoverFromUnauthorized(error)) {
                    toast(error.message ?: "${label}失败", error = true)
                }
            }
        }
    }

    fun testSync(draft: JSONObject? = null) = mutate("测试连接") { it.testSync(draft) }

    fun resolveConflict(choice: String) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        _state.update { it.copy(busy = "解决冲突") }
        viewModelScope.launch {
            try {
                val reply = withContext(Dispatchers.IO) { api.resolveConflict(choice) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                val settings = withContext(Dispatchers.IO) { api.settings() }
                applySnapshot(snapshot)
                _state.update { it.copy(settings = settings, busy = null) }
                toast(if (reply.pulled) "已采用云端配置" else "已解决冲突并上传")
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                if (!recoverFromUnauthorized(error)) {
                    toast(error.message ?: "解决冲突失败", error = true)
                }
            }
        }
    }

    fun undoSync() = mutate("撤销同步") { it.undoSync() }

    fun refreshDevNet() = mutate("刷新局域网拓扑") { it.refreshDevNet() }

    // --- the built-in tailnet --------------------------------------------------

    fun saveTailnet(enabled: Boolean, hostname: String, suffix: String) =
        tailnetCall("保存内置 Tailscale") { it.setTailnetPrefs(enabled, hostname, suffix) }

    fun saveTailnetKey(authKey: String) {
        if (authKey.isBlank()) {
            toast("Auth Key 不能为空", error = true)
            return
        }
        tailnetCall("保存 Auth Key") { it.setTailnetKey(authKey.trim()) }
    }

    fun clearTailnetKey() = tailnetCall("清除 Auth Key") { it.clearTailnetKey() }

    fun resetTailnetIdentity() = tailnetCall("重置节点身份") { it.resetTailnetIdentity() }

    fun refreshTailnetStatus() = tailnetCall("检查 tailnet", announce = false) { it.tailnetStatus() }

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
                applySnapshot(snapshot)
                _state.update { it.copy(tailnetStatus = status, busy = null) }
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
                if (!recoverFromUnauthorized(error)) {
                    this@VaneViewModel.toast(error.message ?: "$label 失败", error = true)
                }
            }
        }
    }

    fun patchLocal(body: JSONObject, label: String) = mutate(label) { it.patchLocal(body) }

    fun patchShared(body: JSONObject, label: String) = mutate(label) { it.patchShared(body) }

    fun setAutoStartOnBoot(enabled: Boolean) {
        BootPrefs.setAutoStartEnabled(getApplication(), enabled)
        _state.update { it.copy(autoStartOnBoot = enabled) }
        toast(if (enabled) "已开启开机自动连接 VPN" else "已关闭开机自动连接 VPN")
    }

    fun flushCache() = mutate(
        label = "清理缓存",
        successMessage = "已清理 DNS 与 FakeIP 缓存",
    ) { it.flushCache() }

    fun updateRuleAssets() {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        if (_state.value.snapshot.ruleAssets.updating || _state.value.busy != null) return
        _state.update { it.copy(busy = "更新规则库") }
        viewModelScope.launch {
            try {
                val res = withContext(Dispatchers.IO) { api.updateRuleAssets() }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                applySnapshot(snapshot)
                _state.update { it.copy(busy = null) }
                when {
                    res.updated > 0 -> toast("规则库已更新 ${res.updated} 项" + if (res.failed > 0) "，${res.failed} 项失败" else "")
                    res.failed > 0 -> toast("规则库更新失败：${res.error.ifEmpty { "${res.failed} 项未完成" }}", error = true)
                    else -> toast("内置规则库已是最新")
                }
            } catch (error: Throwable) {
                _state.update { it.copy(busy = null) }
                toast(error.message ?: "更新规则库失败", error = true)
            }
        }
    }

    fun probeBandwidthNode(node: String) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        if (_state.value.snapshot.bandwidthProbe.running) return
        viewModelScope.launch {
            try {
                val res = withContext(Dispatchers.IO) { api.probeBandwidth(node = node) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                applySnapshot(snapshot)
                val item = res.results.firstOrNull()
                when {
                    res.cancelled -> toast("已停止测带宽")
                    item != null && item.error.isEmpty() && item.bytesPerSec > 0 -> {
                        val mb = item.bytesPerSec.toDouble() / (1024.0 * 1024.0)
                        val text = if (mb >= 1.0) "%.2f MB/s".format(mb) else "${item.bytesPerSec / 1024} KB/s"
                        toast("$node 下载速度：$text")
                    }
                    else -> toast("$node 测带宽失败" + if (item?.error?.isNotEmpty() == true) "：${item.error}" else "", error = true)
                }
            } catch (error: Throwable) {
                toast(error.message ?: "测带宽失败", error = true)
            }
        }
    }

    fun probeBandwidthGroup(groupId: String) {
        val api = client ?: run {
            toast("核心未连接", error = true)
            return
        }
        if (_state.value.snapshot.bandwidthProbe.running) return
        viewModelScope.launch {
            try {
                val res = withContext(Dispatchers.IO) { api.probeBandwidth(groupId = groupId) }
                val snapshot = withContext(Dispatchers.IO) { api.snapshot() }
                applySnapshot(snapshot)
                val okCount = res.results.count { it.error.isEmpty() && it.bytesPerSec > 0 }
                if (res.cancelled) {
                    toast("已停止测带宽，完成 $okCount 个节点")
                } else {
                    toast("测带宽完成：$okCount 个成功" + if (res.failed > 0) "，${res.failed} 个失败" else "", error = okCount == 0 && res.failed > 0)
                }
            } catch (error: Throwable) {
                toast(error.message ?: "分组测带宽失败", error = true)
            }
        }
    }

    fun cancelBandwidthProbe() {
        val api = client ?: return
        viewModelScope.launch {
            try {
                withContext(Dispatchers.IO) { api.cancelBandwidthProbe() }
            } catch (error: Throwable) {
                toast(error.message ?: "停止测速失败", error = true)
            }
        }
    }

    private fun mutate(
        label: String,
        showToast: Boolean = true,
        successMessage: String? = null,
        successActionLabel: String? = null,
        successAction: (() -> Unit)? = null,
        onError: (() -> Unit)? = null,
        block: (VaneApiClient) -> Unit,
    ) {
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
                applySnapshot(snapshot)
                _state.update { it.copy(settings = settings, busy = null) }
                when {
                    successMessage != null -> toast(
                        message = successMessage,
                        actionLabel = successActionLabel,
                        action = successAction,
                    )
                    showToast -> toast("$label 完成")
                }
            } catch (error: Throwable) {
                onError?.invoke()
                _state.update { it.copy(busy = null) }
                if (!recoverFromUnauthorized(error)) {
                    toast(error.message ?: "$label 失败", error = true)
                }
            }
        }
    }

    fun toast(
        message: String,
        error: Boolean = false,
        actionLabel: String? = null,
        action: (() -> Unit)? = null,
    ) {
        pendingToastAction = action
        val id = ++nextToastId
        _state.update {
            it.copy(
                toast = message,
                toastIsError = error,
                toastId = id,
                toastActionLabel = if (action != null) actionLabel else null,
            )
        }
    }

    fun triggerToastAction() {
        val action = pendingToastAction
        clearToast()
        action?.invoke()
    }

    fun clearToast() {
        pendingToastAction = null
        _state.update { it.copy(toast = null, toastActionLabel = null) }
    }

    override fun onCleared() {
        activityPollJob?.cancel()
        wsReconnectJob?.cancel()
        coordinator.close()
        client?.shutdown()
        client = null
        super.onCleared()
    }

    private data class RefreshBundle(
        val snapshot: VaneSnapshot,
        val settings: Settings,
        val syncConfig: SyncConfig,
        val tailnetStatus: TailnetStatus?,
    )

    private companion object {
        const val Tag = "VaneViewModel"
        const val RingSize = 60
        val WsBackoffMs = listOf(250L, 500L, 1_000L, 2_000L, 5_000L)
    }
}
