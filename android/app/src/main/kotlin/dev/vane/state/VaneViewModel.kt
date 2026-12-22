package dev.vane.state

import android.app.Application
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.content.pm.ApplicationInfo
import android.net.VpnService
import android.net.Uri
import android.os.IBinder
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import dev.vane.data.ConnectionsViewDto
import dev.vane.data.CoreEventDto
import dev.vane.data.JsonArr
import dev.vane.data.MainTab
import dev.vane.data.OptimisticOverrides
import dev.vane.data.RouteInspectDto
import dev.vane.data.RouteRulesPageDto
import dev.vane.data.RuleTablePageDto
import dev.vane.data.RpcEnvelope
import dev.vane.data.SnapshotDto
import dev.vane.data.SyncConflictDto
import dev.vane.data.TickDto
import dev.vane.data.VaneFormatters
import org.json.JSONObject
import dev.vane.data.VaneJson
import dev.vane.data.buildJsonObj
import dev.vane.data.buildJsonObjVal
import dev.vane.vpn.IVaneEventListener
import dev.vane.vpn.IVaneService
import dev.vane.vpn.VaneVpnService
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.util.concurrent.atomic.AtomicBoolean

data class InstalledAppInfo(
    val packageName: String,
    val label: String,
    val isSystemApp: Boolean,
)

data class UiTransientState(
    val binderConnected: Boolean = false,
    val vpnTransitioning: Boolean = false,
    val autoStartOnBoot: Boolean = false,
    val selectedTab: MainTab = MainTab.PROXY,
    val activeGroupId: String = "proxy",
    val sourceFilterBadge: String? = null,
    val nodeSearchQuery: String = "",
    val probingLatency: Boolean = false,
    val probingExitTag: String? = null,
    val syncing: Boolean = false,
    val conflictDialog: SyncConflictDto? = null,
    val bannerMessage: String? = null,
    val bannerIsError: Boolean = false,
    val tailscaleStatus: String = "",
)

/**
 * Pure AIDL Binder state coordinator for `MainActivity`.
 *
 * - Pure AIDL Binder IPC between UI and `:vpn` process.
 * - Registers [IVaneEventListener] strictly while UI is visible (`onUiStarted` .. `onUiStopped`),
 *   so `:vpn` performs zero 1Hz Binder/JNI wakeups when the screen is off or backgrounded.
 * - Keeps 1Hz [tickFlow] isolated from [snapshotFlow] so page trees never recompose every second.
 */
class VaneViewModel(application: Application) : AndroidViewModel(application) {

    private val _snapshotFlow = MutableStateFlow(SnapshotDto())
    val snapshotFlow: StateFlow<SnapshotDto> = _snapshotFlow.asStateFlow()

    private val _tickFlow = MutableStateFlow(TickDto())
    val tickFlow: StateFlow<TickDto> = _tickFlow.asStateFlow()

    private val _optimisticFlow = MutableStateFlow(OptimisticOverrides())
    val optimisticFlow: StateFlow<OptimisticOverrides> = _optimisticFlow.asStateFlow()

    private val tsStatusPrefs = getApplication<Application>().getSharedPreferences("vane_tailscale_status", Context.MODE_PRIVATE)
    private val _uiStateFlow = MutableStateFlow(UiTransientState(tailscaleStatus = tsStatusPrefs.getString("text", "").orEmpty()))
    val uiStateFlow: StateFlow<UiTransientState> = _uiStateFlow.asStateFlow()

    private val _connectionsFlow = MutableStateFlow(ConnectionsViewDto())
    val connectionsFlow: StateFlow<ConnectionsViewDto> = _connectionsFlow.asStateFlow()

    private val _installedAppsFlow = MutableStateFlow<List<InstalledAppInfo>>(emptyList())
    val installedAppsFlow: StateFlow<List<InstalledAppInfo>> = _installedAppsFlow.asStateFlow()

    @Volatile
    private var serviceBinder: IVaneService? = null
    @Volatile
    private var uiVisible = false
    @Volatile
    private var listenerRegistered = false
    private var bound = false
    private var connectionsPollJob: Job? = null
    private val snapshotRefreshRunning = AtomicBoolean(false)
    private val snapshotRefreshPending = AtomicBoolean(false)

    private val eventListener = object : IVaneEventListener.Stub() {
        override fun onVaneEvent(eventType: String?, payloadJson: String?) {
            val type = eventType.orEmpty()
            val payload = payloadJson.orEmpty()
            when (type) {
                "tick" -> {
                    val ev = runCatching { CoreEventDto.parse(payload) }.getOrNull()
                    val tick = ev?.tick ?: runCatching { TickDto.parse(payload) }.getOrNull()
                    if (tick != null) {
                        val prev = _tickFlow.value
                        val metricsChanged = prev.running != tick.running ||
                            prev.upBps != tick.upBps ||
                            prev.downBps != tick.downBps ||
                            prev.activeConns != tick.activeConns ||
                            prev.todayUp != tick.todayUp ||
                            prev.todayDown != tick.todayDown ||
                            (tick.upBps > 0L || tick.downBps > 0L)
                        if (metricsChanged) {
                            _tickFlow.value = tick
                        }
                    }
                }
                "snapshot" -> {
                    refreshSnapshotAsync()
                }
                "tailscale.notification" -> {
                    val obj = runCatching { JSONObject(payload) }.getOrNull()
                    if (obj?.optString("identifier") == "tailscale.status") {
                        val body = runCatching { JSONObject(obj.optString("body")) }.getOrNull()
                        val state = body?.optString("state").orEmpty()
                        val self = body?.optJSONObject("status")?.optJSONObject("Self")
                        val ip = self?.optJSONArray("TailscaleIPs")?.optString(0).orEmpty()
                        val dns = self?.optString("DNSName").orEmpty().trimEnd('.')
                        val text = when (state) {
                            "Running" -> "Tailnet 已连接" + (if (ip.isNotBlank()) " · $ip" else "") + (if (dns.isNotBlank()) " · $dns" else "")
                            "NeedsLogin" -> "Tailnet 需要浏览器登录"
                            "Starting" -> "Tailscale 正在启动…"
                            "Stopped" -> "Tailscale 已停止"
                            else -> if (state.isNotBlank()) "Tailscale 状态：$state" else "Tailscale 状态未知"
                        }
                        _uiStateFlow.update { it.copy(tailscaleStatus = text) }
                        tsStatusPrefs.edit().putString("text", text).apply()
                        return@onVaneEvent
                    }
                    val url = obj?.optString("openUrl").orEmpty()
                    val message = VaneFormatters.cleanBackendDetail(obj?.optString("body").orEmpty())
                    if (message.isNotEmpty()) showBanner(message, isError = false)
                    if (url.startsWith("https://")) {
                        val pending = "Tailnet 需要浏览器登录 · 等待完成授权"
                        _uiStateFlow.update { it.copy(tailscaleStatus = pending) }
                        tsStatusPrefs.edit().putString("text", pending).apply()
                        runCatching {
                            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(url)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                            getApplication<Application>().startActivity(intent)
                        }.onFailure { showBanner("无法打开 Tailscale 登录页面", isError = true) }
                    }
                    refreshSnapshotAsync()
                }
                "warnings", "error" -> {
                    val ev = runCatching { CoreEventDto.parse(payload) }.getOrNull()
                    val msg = VaneFormatters.cleanBackendDetail(ev?.message.orEmpty())
                    if (msg.isNotEmpty()) {
                        showBanner(msg, isError = type == "error")
                    }
                    refreshSnapshotAsync()
                }
            }
        }
    }

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, service: IBinder?) {
            val stub = IVaneService.Stub.asInterface(service)
            serviceBinder = stub
            _uiStateFlow.update { it.copy(binderConnected = true) }
            syncListenerRegistration()
            refreshSnapshotAsync()
            refreshAutoStartAsync()
            syncConnectionsPolling()
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            serviceBinder = null
            listenerRegistered = false
            _uiStateFlow.update { it.copy(binderConnected = false) }
            // Re-bind automatically if :vpn was restarted.
            ensureBound()
        }
    }

    init {
        ensureBound()
    }

    fun ensureBound() {
        val app = getApplication<Application>()
        val intent = Intent(app, VaneVpnService::class.java).apply {
            action = VaneVpnService.ACTION_BIND_CONTROL
        }
        runCatching {
            bound = app.bindService(intent, connection, Context.BIND_AUTO_CREATE)
        }
    }

    fun onUiStarted() {
        uiVisible = true
        if (serviceBinder == null) {
            ensureBound()
        }
        syncListenerRegistration()
        refreshSnapshotAsync()
        syncConnectionsPolling()
    }

    fun onUiStopped() {
        uiVisible = false
        syncListenerRegistration()
        syncConnectionsPolling()
    }

    override fun onCleared() {
        uiVisible = false
        syncListenerRegistration()
        connectionsPollJob?.cancel()
        if (bound) {
            runCatching { getApplication<Application>().unbindService(connection) }
            bound = false
        }
        super.onCleared()
    }

    private fun syncListenerRegistration() {
        val svc = serviceBinder ?: return
        if (uiVisible && !listenerRegistered) {
            runCatching {
                svc.registerListener(eventListener)
                listenerRegistered = true
            }
        } else if (!uiVisible && listenerRegistered) {
            runCatching {
                svc.unregisterListener(eventListener)
                listenerRegistered = false
            }
        }
    }

    fun selectTab(tab: MainTab) {
        _uiStateFlow.update { it.copy(selectedTab = tab) }
        syncConnectionsPolling()
    }

    fun setActiveGroup(groupId: String) {
        _uiStateFlow.update { it.copy(activeGroupId = groupId) }
    }

    fun setSourceFilter(badge: String?) {
        _uiStateFlow.update { it.copy(sourceFilterBadge = badge) }
    }

    fun setNodeSearchQuery(query: String) {
        _uiStateFlow.update { it.copy(nodeSearchQuery = query) }
    }

    fun dismissBanner() {
        _uiStateFlow.update { it.copy(bannerMessage = null) }
    }

    fun dismissConflict() {
        _uiStateFlow.update { it.copy(conflictDialog = null) }
    }

    private fun showBanner(message: String, isError: Boolean = false) {
        val cleaned = VaneFormatters.cleanBackendDetail(message)
        if (cleaned.isEmpty()) return
        _uiStateFlow.update { it.copy(bannerMessage = cleaned, bannerIsError = isError) }
    }

    /**
     * Single-flight coalesced snapshot refresh: guarantees at most 1 background Binder
     * `getSnapshotJson()` fetch executes at a time so burst events never queue parallel
     * Binder calls or out-of-order full-tree recompositions.
     */
    fun refreshSnapshotAsync() {
        snapshotRefreshPending.set(true)
        if (!snapshotRefreshRunning.compareAndSet(false, true)) return

        viewModelScope.launch(Dispatchers.IO) {
            try {
                while (snapshotRefreshPending.getAndSet(false)) {
                    val svc = serviceBinder ?: break
                    val raw = runCatching { svc.snapshotJson }.getOrNull() ?: continue
                    if (raw.isBlank() || raw == "{}") continue
                    val parsed = runCatching { SnapshotDto.parse(raw) }.getOrNull() ?: continue
                    _snapshotFlow.value = parsed
                    _optimisticFlow.update { it.reconcileWith(parsed) }
                    _tickFlow.update { prev ->
                        prev.copy(
                            running = parsed.running,
                            upBps = parsed.traffic.upBps,
                            downBps = parsed.traffic.downBps,
                            sessionUp = parsed.traffic.sessionUp,
                            sessionDown = parsed.traffic.sessionDown,
                            todayUp = parsed.traffic.todayUp,
                            todayDown = parsed.traffic.todayDown,
                            activeConns = parsed.traffic.activeConns,
                        )
                    }
                }
            } finally {
                snapshotRefreshRunning.set(false)
                if (snapshotRefreshPending.get() && snapshotRefreshRunning.compareAndSet(false, true)) {
                    refreshSnapshotTrailing()
                }
            }
        }
    }

    private fun refreshSnapshotTrailing() {
        viewModelScope.launch(Dispatchers.IO) {
            try {
                while (snapshotRefreshPending.getAndSet(false)) {
                    val svc = serviceBinder ?: break
                    val raw = runCatching { svc.snapshotJson }.getOrNull() ?: continue
                    if (raw.isBlank() || raw == "{}") continue
                    val parsed = runCatching { SnapshotDto.parse(raw) }.getOrNull() ?: continue
                    _snapshotFlow.value = parsed
                    _optimisticFlow.update { it.reconcileWith(parsed) }
                }
            } finally {
                snapshotRefreshRunning.set(false)
            }
        }
    }

    private fun refreshAutoStartAsync() {
        viewModelScope.launch(Dispatchers.IO) {
            val env = invokeRpc("getAutoStart", "{}")
            if (env.ok) {
                val enabled = VaneJson.parseObj(env.resultJson).bool("enabled", false)
                _uiStateFlow.update { it.copy(autoStartOnBoot = enabled) }
            }
        }
    }

    private fun syncConnectionsPolling() {
        val shouldPoll = uiVisible && _uiStateFlow.value.selectedTab == MainTab.CONNECTIONS && serviceBinder != null
        if (!shouldPoll) {
            connectionsPollJob?.cancel()
            connectionsPollJob = null
            return
        }
        if (connectionsPollJob?.isActive == true) return
        connectionsPollJob = viewModelScope.launch(Dispatchers.IO) {
            while (isActive) {
                val env = invokeRpc("connections", "{}")
                if (env.ok) {
                    runCatching { ConnectionsViewDto.parse(env.resultJson) }.getOrNull()?.let {
                        _connectionsFlow.value = it
                    }
                }
                delay(1500L)
            }
        }
    }

    fun refreshConnectionsNow() {
        viewModelScope.launch(Dispatchers.IO) {
            val env = invokeRpc("connections", "{}")
            if (env.ok) {
                runCatching { ConnectionsViewDto.parse(env.resultJson) }.getOrNull()?.let {
                    _connectionsFlow.value = it
                }
            }
        }
    }

    private suspend fun invokeRpc(method: String, payloadJson: String = "{}"): RpcEnvelope =
        withContext(Dispatchers.IO) {
            val svc = serviceBinder ?: return@withContext RpcEnvelope.failure("正在连接后台服务")
            val raw = runCatching { svc.invokeJson(method, payloadJson) }
                .getOrElse { return@withContext RpcEnvelope.failure(it.message ?: "跨进程通信异常") }
            RpcEnvelope.parse(raw)
        }

    fun toggleVpn(enable: Boolean, onNeedPermission: (Intent) -> Unit) {
        val app = getApplication<Application>()
        if (enable) {
            val prepareIntent = VpnService.prepare(app)
            if (prepareIntent != null) {
                onNeedPermission(prepareIntent)
                return
            }
        }
        viewModelScope.launch {
            _uiStateFlow.update { it.copy(vpnTransitioning = true) }
            try {
                if (enable) {
                    val fgIntent = Intent(app, VaneVpnService::class.java).apply {
                        action = VaneVpnService.ACTION_START_VPN
                    }
                    app.startForegroundService(fgIntent)
                    val env = withContext(Dispatchers.IO) {
                        RpcEnvelope.parse(serviceBinder?.startVpn())
                    }
                    if (!env.ok) {
                        if (env.error == "NEED_VPN_PERMISSION") {
                            VpnService.prepare(app)?.let(onNeedPermission)
                        } else {
                            showBanner(env.error, isError = true)
                        }
                    }
                } else {
                    val env = withContext(Dispatchers.IO) {
                        RpcEnvelope.parse(serviceBinder?.stopVpn())
                    }
                    if (!env.ok) {
                        showBanner(env.error, isError = true)
                    }
                }
                refreshSnapshotAsync()
            } finally {
                _uiStateFlow.update { it.copy(vpnTransitioning = false) }
            }
        }
    }

    /** 0ms optimistic routing mode switch with rollback on error. */
    fun setMode(mode: String) {
        val prev = _optimisticFlow.value
        _optimisticFlow.update { it.copy(mode = mode) }
        viewModelScope.launch {
            val env = invokeRpc("setMode", buildJsonObj { put("mode", mode) })
            if (!env.ok) {
                _optimisticFlow.value = prev
                showBanner(env.error, isError = true)
            } else {
                refreshSnapshotAsync()
            }
        }
    }

    /** 0ms optimistic Selector node/group selection with rollback on error. */
    fun selectOutbound(groupId: String, targetId: String) {
        val prev = _optimisticFlow.value
        _optimisticFlow.update { it.copy(selections = it.selections + (groupId to targetId)) }
        viewModelScope.launch {
            val env = invokeRpc(
                "selectOutbound",
                buildJsonObj {
                    put("groupId", groupId)
                    put("targetId", targetId)
                },
            )
            if (!env.ok) {
                _optimisticFlow.value = prev
                showBanner(env.error, isError = true)
            } else {
                refreshSnapshotAsync()
            }
        }
    }

    fun probeLatency(target: String = "") {
        if (_uiStateFlow.value.probingLatency) return
        viewModelScope.launch {
            _uiStateFlow.update { it.copy(probingLatency = true) }
            try {
                val env = invokeRpc("probeLatency", buildJsonObj { put("target", target) })
                if (!env.ok) {
                    showBanner(env.error, isError = true)
                } else {
                    refreshSnapshotAsync()
                }
            } finally {
                _uiStateFlow.update { it.copy(probingLatency = false) }
            }
        }
    }

    fun probeExit(nodeTag: String) {
        viewModelScope.launch {
            _uiStateFlow.update { it.copy(probingExitTag = nodeTag) }
            try {
                val env = invokeRpc("probeExit", buildJsonObj { put("nodeId", nodeTag) })
                if (!env.ok) {
                    showBanner(env.error, isError = true)
                } else {
                    val info = runCatching { VaneJson.parseObj(env.resultJson) }.getOrNull()
                    if (info != null && info.str("ip").isNotEmpty()) {
                        val loc = listOf(info.str("country"), info.str("colo")).filter { it.isNotEmpty() }.joinToString(" · ")
                        showBanner("出口 ${info.str("ip")}" + if (loc.isNotEmpty()) " ($loc)" else "")
                    }
                    refreshSnapshotAsync()
                }
            } finally {
                _uiStateFlow.update { it.copy(probingExitTag = null) }
            }
        }
    }

    fun setRouteTarget(index: Int, to: String) {
        viewModelScope.launch {
            val env = invokeRpc(
                "setRouteTarget",
                buildJsonObj {
                    put("index", index)
                    put("to", to)
                },
            )
            if (!env.ok) showBanner(env.error, isError = true) else refreshSnapshotAsync()
        }
    }

    fun upsertRoute(matchTokens: List<String>, to: String, onDone: (() -> Unit)? = null) {
        val cleaned = matchTokens.map { it.trim() }.filter { it.isNotEmpty() }
        if (cleaned.isEmpty()) {
            showBanner("请填写匹配规则（如 domain:claude.ai）", isError = true)
            return
        }
        viewModelScope.launch {
            val env = invokeRpc(
                "upsertRoute",
                buildJsonObj {
                    putStrings("match", cleaned)
                    put("to", to)
                },
            )
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                refreshSnapshotAsync()
                showBanner("已写入分流规则并保留注释")
                onDone?.invoke()
            }
        }
    }

    suspend fun inspectRoute(index: Int, query: String, limit: Int = 80): RouteInspectDto? {
        val env = invokeRpc(
            "inspectRoute",
            buildJsonObj {
                put("index", index)
                put("query", query.trim())
                put("limit", limit)
            },
        )
        if (!env.ok) return null
        return runCatching { RouteInspectDto.parse(env.resultJson) }.getOrNull()
    }

    fun updateRouteRules(
        index: Int,
        matchTokens: List<String>,
        excludeTokens: List<String>,
        toastMessage: String? = null,
        onDone: (() -> Unit)? = null,
    ) {
        val cleanMatch = matchTokens.map { it.trim() }.filter { it.isNotEmpty() }.distinct()
        val cleanExclude = excludeTokens.map { it.trim() }.filter { it.isNotEmpty() }.distinct()
        if (cleanMatch.isEmpty()) {
            showBanner("至少需要保留 1 项匹配条件", isError = true)
            return
        }
        viewModelScope.launch {
            val env = invokeRpc(
                "updateRouteRules",
                buildJsonObj {
                    put("index", index)
                    putStrings("match", cleanMatch)
                    putStrings("exclude", cleanExclude)
                },
            )
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                refreshSnapshotAsync()
                if (!toastMessage.isNullOrBlank()) {
                    showBanner(toastMessage)
                }
                onDone?.invoke()
            }
        }
    }

    suspend fun routeRules(index: Int, query: String, offset: Int, limit: Int = 80): RouteRulesPageDto? {
        val env = invokeRpc(
            "routeRules",
            buildJsonObj {
                put("index", index)
                put("query", query.trim())
                put("offset", offset)
                put("limit", limit)
            },
        )
        if (!env.ok) return null
        return runCatching { RouteRulesPageDto.parse(env.resultJson) }.getOrNull()
    }

    fun addRouteRule(index: Int, token: String, toastMessage: String? = null, onDone: (() -> Unit)? = null) {
        viewModelScope.launch {
            val env = invokeRpc(
                "addRouteRule",
                buildJsonObj {
                    put("index", index)
                    put("token", token.trim())
                },
            )
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                refreshSnapshotAsync()
                if (!toastMessage.isNullOrBlank()) showBanner(toastMessage)
                onDone?.invoke()
            }
        }
    }

    fun removeRouteRule(index: Int, token: String, toastMessage: String? = null, onDone: (() -> Unit)? = null) {
        viewModelScope.launch {
            val env = invokeRpc(
                "removeRouteRule",
                buildJsonObj {
                    put("index", index)
                    put("token", token.trim())
                },
            )
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                refreshSnapshotAsync()
                if (!toastMessage.isNullOrBlank()) showBanner(toastMessage)
                onDone?.invoke()
            }
        }
    }

    suspend fun ruleTable(query: String, offset: Int, limit: Int = 8): RuleTablePageDto? {
        val env = invokeRpc(
            "ruleList",
            buildJsonObj {
                put("query", query.trim())
                put("offset", offset)
                put("limit", limit)
            },
        )
        if (!env.ok) return null
        return runCatching { RuleTablePageDto.parse(env.resultJson) }.getOrNull()
    }

    /**
     * Single native entrypoint for the shared React rule table hosted in the
     * Android WebView. Only the canonical user-rule RPCs are exposed.
     */
    suspend fun bridgeRuleRequest(method: String, payloadJson: String): RpcEnvelope {
        if (method == "ruleBootstrap") {
            val fresh = invokeRpc("snapshot", "{}")
            if (!fresh.ok) return fresh
            val snap = runCatching { SnapshotDto.parse(fresh.resultJson) }.getOrElse {
                return RpcEnvelope.failure(it.message ?: "解析规则表状态失败")
            }
            val ids = (listOf("block", "proxy", "direct") + snap.groups.map { it.id } + snap.nodes.map { it.tag })
                .filter { it.isNotBlank() }
                .distinct()
            val targets = JsonArr(ids.map { id ->
                buildJsonObjVal {
                    put("id", id)
                    put("label", snap.displayTargetLabel(id))
                }
            })
            val summary = snap.ruleTable?.let { s ->
                buildJsonObjVal {
                    put("total", s.total)
                    put("enabled", s.enabled)
                }
            }
            val obj = buildJsonObjVal {
                put("targets", targets)
                if (summary != null) put("summary", summary)
                val configuration = getApplication<Application>().resources.configuration
                put("viewport", buildJsonObjVal {
                    put("width", configuration.screenWidthDp)
                    put("height", configuration.screenHeightDp)
                })
            }
            return RpcEnvelope.success(VaneJson.stringify(obj))
        }
        if (method !in setOf("ruleList", "ruleAdd", "ruleRemove", "ruleSetTarget", "ruleMove")) {
            return RpcEnvelope.failure("共享规则前端不允许调用 $method")
        }
        val env = invokeRpc(method, payloadJson)
        if (env.ok && method != "ruleList") {
            refreshSnapshotAsync()
        }
        return env
    }

    suspend fun addRule(value: String, to: String): Boolean {
        val env = invokeRpc("ruleAdd", buildJsonObj { put("value", value.trim()); put("to", to.trim()) })
        if (!env.ok) {
            showBanner(env.error, isError = true)
            return false
        }
        refreshSnapshotAsync()
        return true
    }

    suspend fun removeRule(index: Int, value: String): Boolean {
        val env = invokeRpc("ruleRemove", buildJsonObj { put("index", index); put("value", value) })
        if (!env.ok) {
            showBanner(env.error, isError = true)
            return false
        }
        refreshSnapshotAsync()
        return true
    }

    suspend fun setRuleTarget(index: Int, to: String): Boolean {
        val env = invokeRpc("ruleSetTarget", buildJsonObj { put("index", index); put("to", to) })
        if (!env.ok) {
            showBanner(env.error, isError = true)
            return false
        }
        refreshSnapshotAsync()
        return true
    }

    suspend fun moveRule(index: Int, delta: Int): Boolean {
        val env = invokeRpc("ruleMove", buildJsonObj { put("index", index); put("delta", delta) })
        if (!env.ok) {
            showBanner(env.error, isError = true)
            return false
        }
        refreshSnapshotAsync()
        return true
    }

    fun removeRoute(index: Int) {
        viewModelScope.launch {
            val env = invokeRpc("removeRoute", buildJsonObj { put("index", index) })
            if (!env.ok) showBanner(env.error, isError = true) else refreshSnapshotAsync()
        }
    }

    fun upsertOutboundGroup(
        id: String,
        name: String,
        type: String,
        mode: String,
        nodes: List<String>,
        onDone: (() -> Unit)? = null,
    ) {
        val cleanId = id.trim()
        val cleanName = name.trim()
        val cleanType = if (type.equals("select", ignoreCase = true)) "select" else "auto"
        val cleanMode = if (cleanType == "select" || !mode.equals("exclude", ignoreCase = true)) "include" else "exclude"
        val cleanNodes = nodes.map { it.trim() }.filter { it.isNotEmpty() }.distinct().let {
            if (cleanType == "select") it.take(1) else it
        }
        if (cleanName.isEmpty()) {
            showBanner("请输入策略组名称", isError = true)
            return
        }
        if (cleanNodes.isEmpty()) {
            showBanner(if (cleanType == "select") "请选择要固定的节点" else "请至少勾选 1 个节点", isError = true)
            return
        }
        viewModelScope.launch {
            val env = invokeRpc(
                "outbound.upsert",
                buildJsonObj {
                    if (cleanId.isNotEmpty()) put("id", cleanId)
                    put("name", cleanName)
                    put("type", cleanType)
                    put("mode", cleanMode)
                    putStrings("nodes", cleanNodes)
                },
            )
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                refreshSnapshotAsync()
                showBanner("已保存策略组「$cleanName」")
                onDone?.invoke()
            }
        }
    }

    fun removeOutboundGroup(
        id: String,
        onDone: (() -> Unit)? = null,
    ) {
        val cleanId = id.trim()
        if (cleanId.isEmpty()) return
        viewModelScope.launch {
            val env = invokeRpc("outbound.remove", buildJsonObj { put("id", cleanId) })
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                refreshSnapshotAsync()
                showBanner("已删除策略组")
                onDone?.invoke()
            }
        }
    }

    fun refreshProviders(ids: List<String> = emptyList()) {
        viewModelScope.launch {
            showBanner("正在刷新订阅节点源…")
            val env = invokeRpc("refreshProviders", buildJsonObj { putStrings("ids", ids) })
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                showBanner("订阅节点池已更新")
            }
            refreshSnapshotAsync()
        }
    }

    fun setProviderEnabled(id: String, enabled: Boolean) {
        viewModelScope.launch {
            val env = invokeRpc(
                "setProviderEnabled",
                buildJsonObj {
                    put("id", id)
                    put("enabled", enabled)
                },
            )
            if (!env.ok) showBanner(env.error, isError = true) else refreshSnapshotAsync()
        }
    }

    fun upsertProvider(
        id: String,
        name: String,
        badge: String,
        url: String,
        updateInterval: String,
        enabled: Boolean = true,
        onSuccess: (() -> Unit)? = null,
    ) {
        viewModelScope.launch {
            val env = invokeRpc(
                "upsertProvider",
                buildJsonObj {
                    put("id", id.trim())
                    put("name", name.trim())
                    put("badge", badge.trim())
                    put("url", url.trim())
                    put("update", updateInterval.trim())
                    put("enabled", enabled)
                },
            )
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                onSuccess?.invoke()
                refreshProviders(listOf(id.trim()))
            }
        }
    }

    fun removeProvider(id: String) {
        viewModelScope.launch {
            val env = invokeRpc("removeProvider", buildJsonObj { put("id", id) })
            if (!env.ok) showBanner(env.error, isError = true) else refreshSnapshotAsync()
        }
    }

    fun closeConnection(id: String) {
        viewModelScope.launch {
            invokeRpc("closeConnection", buildJsonObj { put("id", id) })
            refreshConnectionsNow()
        }
    }

    fun closeAllConnections() {
        viewModelScope.launch {
            val env = invokeRpc("closeAllConnections", "{}")
            if (env.ok) {
                val count = VaneJson.parseObj(env.resultJson).int("closed", 0)
                showBanner("已断开 $count 条活动连接")
            }
            refreshConnectionsNow()
        }
    }

    fun configureSync(
        baseUrl: String,
        remotePath: String,
        username: String,
        deviceName: String,
        password: String,
        passphrase: String,
        autoSync: Boolean,
        onSaved: (() -> Unit)? = null,
    ) {
        viewModelScope.launch {
            val payload = buildJsonObj {
                put(
                    "config",
                    buildJsonObjVal {
                        put("baseUrl", baseUrl.trim())
                        put("remotePath", remotePath.trim())
                        put("username", username.trim())
                        put("deviceName", deviceName.trim().ifEmpty { "Xiaomi-18-Fold" })
                    },
                )
                put(
                    "secrets",
                    buildJsonObjVal {
                        put("password", password)
                        put("passphrase", passphrase)
                    },
                )
                put("autoSync", autoSync)
            }
            val env = invokeRpc("configureSync", payload)
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                showBanner("WebDAV 凭据已由 Keystore 加密保存")
                refreshSnapshotAsync()
                onSaved?.invoke()
            }
        }
    }

    fun runSync(action: String = "sync", force: Boolean = false) {
        if (_uiStateFlow.value.syncing) return
        viewModelScope.launch {
            _uiStateFlow.update { it.copy(syncing = true, conflictDialog = null) }
            try {
                val env = invokeRpc(
                    "runSync",
                    buildJsonObj {
                        put("action", action)
                        put("force", force)
                    },
                )
                if (!env.ok) {
                    val conflict = SyncConflictDto.tryParseError(env.error)
                    if (conflict != null) {
                        _uiStateFlow.update { it.copy(conflictDialog = conflict) }
                    } else {
                        showBanner(env.error, isError = true)
                    }
                } else {
                    val res = VaneJson.parseObj(env.resultJson)
                    val act = res.str("action")
                    val bak = res.bool("backupWritten", false)
                    val msg = when (act) {
                        "pushed" -> "已加密推送 vane.yaml 至 WebDAV"
                        "pulled" -> if (bak) "已备份本地 vane.yaml.bak 并应用远端配置" else "已拉取并应用远端 vane.yaml"
                        else -> "本地与远端配置已一致"
                    }
                    showBanner(msg)
                    refreshSnapshotAsync()
                }
            } finally {
                _uiStateFlow.update { it.copy(syncing = false) }
            }
        }
    }

    fun loadInstalledAppsIfNeeded() {
        if (_installedAppsFlow.value.isNotEmpty()) return
        viewModelScope.launch(Dispatchers.IO) {
            val app = getApplication<Application>()
            val pm = app.packageManager
            val selfPkg = app.packageName
            val apps = runCatching {
                pm.getInstalledApplications(0)
                    .asSequence()
                    .filter { it.packageName != selfPkg }
                    .map { info ->
                        val isSys = (info.flags and ApplicationInfo.FLAG_SYSTEM) != 0 &&
                            (info.flags and ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) == 0
                        val label = runCatching { pm.getApplicationLabel(info).toString().trim() }
                            .getOrDefault(info.packageName)
                            .ifEmpty { info.packageName }
                        InstalledAppInfo(
                            packageName = info.packageName,
                            label = label,
                            isSystemApp = isSys,
                        )
                    }
                    .sortedWith(compareBy<InstalledAppInfo> { it.isSystemApp }.thenBy(String.CASE_INSENSITIVE_ORDER) { it.label })
                    .toList()
            }.getOrDefault(emptyList())
            _installedAppsFlow.value = apps
        }
    }

    fun setSplitTunnel(mode: String, apps: List<String>, onSaved: (() -> Unit)? = null) {
        viewModelScope.launch {
            val env = invokeRpc(
                "setSplitTunnel",
                buildJsonObj {
                    put("mode", mode)
                    putStrings("apps", apps)
                },
            )
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                showBanner(if (_snapshotFlow.value.tunEnabled) "分应用代理已保存并无缝重建隧道" else "分应用代理列表已保存")
                refreshSnapshotAsync()
                onSaved?.invoke()
            }
        }
    }

    fun configureTailscale(
        enabled: Boolean,
        hostname: String,
        magicDnsSuffix: String,
        authKey: String,
        ephemeral: Boolean = false,
        acceptRoutes: Boolean = false,
        exitNode: String = "",
        exitNodeAllowLanAccess: Boolean = false,
        controlUrl: String = "",
        upstream: String = "",
        onSaved: (() -> Unit)? = null,
    ) {
        viewModelScope.launch {
            val env = invokeRpc(
                "configureTailscale",
                buildJsonObj {
                    put("enabled", enabled)
                    put("hostname", hostname.trim())
                    put("magicDnsSuffix", magicDnsSuffix.trim())
                    put("authKey", authKey.trim())
                    put("ephemeral", ephemeral)
                    put("acceptRoutes", acceptRoutes)
                    put("exitNode", exitNode.trim())
                    put("exitNodeAllowLanAccess", exitNodeAllowLanAccess)
                    put("controlUrl", controlUrl.trim())
                    put("upstream", upstream.trim())
                },
            )
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                showBanner("内置 Tailscale 配置已更新")
                refreshSnapshotAsync()
                onSaved?.invoke()
            }
        }
    }

    fun resetTailscale() {
        viewModelScope.launch {
            val env = invokeRpc("resetTailscale", "{}")
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                showBanner("已清除 Keystore 密钥与本地节点身份")
                refreshSnapshotAsync()
            }
        }
    }

    fun setAutoStart(enabled: Boolean) {
        _uiStateFlow.update { it.copy(autoStartOnBoot = enabled) }
        viewModelScope.launch {
            val env = invokeRpc("setAutoStart", buildJsonObj { put("enabled", enabled) })
            if (!env.ok) {
                _uiStateFlow.update { it.copy(autoStartOnBoot = !enabled) }
                showBanner(env.error, isError = true)
            }
        }
    }

    fun setTheme(theme: String) {
        viewModelScope.launch {
            val env = invokeRpc("setTheme", buildJsonObj { put("theme", theme) })
            if (!env.ok) showBanner(env.error, isError = true) else refreshSnapshotAsync()
        }
    }

    /**
     * Applies the device-local mixed inbound port. The core persists local.json,
     * rebinds the mixed listener, and on Android updates the VPN platform HTTP proxy.
     */
    fun setLocalPortAndLan(mixedPort: Int, allowLan: Boolean, onResult: (Boolean, String) -> Unit) {
        viewModelScope.launch {
            val env = invokeRpc(
                "setLocalPortAndLan",
                buildJsonObj {
                    put("mixedPort", mixedPort)
                    put("allowLan", allowLan)
                },
            )
            if (!env.ok) {
                val detail = VaneFormatters.cleanBackendDetail(env.error).ifBlank { "修改端口失败" }
                showBanner(detail, isError = true)
                onResult(false, detail)
            } else {
                val message = "监听端口已应用为 $mixedPort"
                showBanner(message)
                refreshSnapshotAsync()
                onResult(true, message)
            }
        }
    }

    fun flushDnsCache() {
        viewModelScope.launch {
            val env = invokeRpc("flushDNSCache", "{}")
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                showBanner("已清空 DNS 与 Fake-IP 缓存并重建核心")
                refreshSnapshotAsync()
            }
        }
    }

    fun loadRawYaml(onLoaded: (String) -> Unit) {
        viewModelScope.launch {
            val env = invokeRpc("getRawYAML", "{}")
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                val yaml = VaneJson.parseObj(env.resultJson).str("yaml")
                onLoaded(yaml)
            }
        }
    }

    fun validateYaml(yaml: String, onResult: (Boolean, String) -> Unit) {
        viewModelScope.launch {
            val env = invokeRpc("validateYAML", buildJsonObj { put("yaml", yaml) })
            if (env.ok) {
                onResult(true, "语法与 sing-box 编译校验通过")
            } else {
                onResult(false, VaneFormatters.cleanBackendDetail(env.error))
            }
        }
    }

    fun saveRawYaml(yaml: String, onSaved: () -> Unit) {
        viewModelScope.launch {
            val env = invokeRpc("saveRawYAML", buildJsonObj { put("yaml", yaml) })
            if (!env.ok) {
                showBanner(env.error, isError = true)
            } else {
                showBanner("已保存 vane.yaml 并重新编译路由")
                refreshSnapshotAsync()
                onSaved()
            }
        }
    }
}
