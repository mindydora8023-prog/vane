package dev.vane.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import androidx.core.app.NotificationCompat
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.ServiceConnection
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.ProxyInfo
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.os.RemoteCallbackList
import android.util.Log
import dev.vane.BuildConfig
import dev.vane.R
import dev.vane.core.vane.PlatformBridge
import dev.vane.core.vane.Vane
import dev.vane.data.CoreEventDto
import dev.vane.data.RpcEnvelope
import dev.vane.data.SnapshotDto
import dev.vane.data.TickDto
import dev.vane.data.TunOpenOptionsDto
import dev.vane.data.VaneFormatters
import dev.vane.data.VaneJson
import dev.vane.data.buildJsonObj
import dev.vane.data.resolveEffectiveSplitTunnel
import dev.vane.data.resolveEffectiveTunDnsServers
import dev.vane.ui.MainActivity
import dev.vane.ui.components.UiHumanizers
import go.Seq
import java.io.File
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.util.concurrent.Callable
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/**
 * Isolated `:vpn` process hosting the embedded `sing-box v1.14.9` Go core via
 * `gomobile bind` (16 KB ELF page-aligned AAR) and communicating with `MainActivity`
 * strictly over AIDL Binder + `RemoteCallbackList` (zero local TCP HTTP/WS servers).
 */
class VaneVpnService : VpnService() {

    private val secretBox = KeystoreSecretBox()
    private val uidPackageCache = ConcurrentHashMap<Int, String>()
    private val lifecycleExecutor = Executors.newSingleThreadExecutor { r ->
        Thread(r, "vane-vpn-lifecycle").apply { isDaemon = true }
    }

    private val activeListenerCount = AtomicInteger(0)
    private val screenInteractive = AtomicBoolean(true)
    private var screenReceiverRegistered = false
    @Volatile
    private var tailnetActiveFlag: Boolean = false
    @Volatile
    private var lastNotifTitle: String = ""
    @Volatile
    private var lastNotifContent: String = ""

    private val screenStateReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            when (intent?.action) {
                Intent.ACTION_SCREEN_ON -> {
                    screenInteractive.set(true)
                    syncTickForwarding()
                    if (tunnelUpFlag.get()) {
                        lifecycleExecutor.execute {
                            runCatching { refreshStatusFromSnapshot() }
                        }
                    }
                }
                Intent.ACTION_SCREEN_OFF -> {
                    screenInteractive.set(false)
                    syncTickForwarding()
                }
            }
        }
    }

    private val callbacks = object : RemoteCallbackList<IVaneEventListener>() {
        override fun onCallbackDied(callback: IVaneEventListener?) {
            super.onCallbackDied(callback)
            syncListenerCount()
        }
    }

    private var networkCallbackRegistered = false
    @Volatile
    private var currentPhysicalNetwork: Network? = null
    @Volatile
    private var boundStandbyNetwork: Network? = null
    @Volatile
    private var lastPushedNetHandle: Long = -1L
    @Volatile
    private var lastPushedIfName: String = ""
    @Volatile
    private var lastPushedIfAddrs: String = ""
    @Volatile
    private var lastPushedIfIndex: Int = -1
    @Volatile
    private var lastPushedExpensive: Boolean = false
    @Volatile
    private var lastPushedConstrained: Boolean = false
    @Volatile
    private var lastUnderlyingNetHandle: Long = -1L

    @Volatile
    private var engine: IVaneEngineService? = null
    @Volatile
    private var engineReady = CountDownLatch(1)
    private var engineBound = false
    private val engineLock = Any()
    private val engineDeathRecipient = IBinder.DeathRecipient {
        engine = null
        engineReady = CountDownLatch(1)
        lifecycleExecutor.execute { runCatching { refreshStatusFromSnapshot() } }
    }
    private val engineConnection: ServiceConnection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, service: IBinder?) {
            val stub = IVaneEngineService.Stub.asInterface(service) ?: return
            runCatching { service?.linkToDeath(engineDeathRecipient, 0) }
            engine = stub
            engineReady.countDown()
            runCatching { stub.registerListener(engineEventListener) }
            fanOutEvent("snapshot", "{\"type\":\"snapshot\"}")
            lifecycleExecutor.execute {
                runCatching { reloadGuardIfActiveBlocking() }
                runCatching { refreshStatusFromSnapshot() }
            }
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            engine = null
            engineReady = CountDownLatch(1)
            // Drop the dead binding and ask the system to recreate the
            // restartable :engine process. The guard keeps TUN online and
            // rejects proxy-intended flows in the meantime.
            Handler(Looper.getMainLooper()).post {
                if (engine == null && engineBound) {
                    runCatching { unbindService(engineConnection) }
                    engineBound = false
                }
                if (engine == null) {
                    runCatching { ensureEngineBound() }
                }
            }
            lifecycleExecutor.execute {
                runCatching { refreshStatusFromSnapshot() }
            }
        }
    }
    private val engineEventListener: IVaneEventListener = object : IVaneEventListener.Stub() {
        override fun onVaneEvent(eventType: String?, payloadJson: String?) {
            val type = eventType.orEmpty()
            val payload = payloadJson.orEmpty()
            if (type == "snapshot") {
                lifecycleExecutor.execute {
                    runCatching { reloadGuardIfActiveBlocking() }
                    runCatching { refreshStatusFromSnapshot() }
                }
            }
            if (type == "tick") {
                if (tunnelUpFlag.get() && screenInteractive.get()) {
                    updateNotificationFromTick(payload)
                }
            }
            fanOutEvent(type, payload)
        }
    }

    private val physicalNetworkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            notifyPhysicalNetwork(network)
        }

        override fun onCapabilitiesChanged(network: Network, networkCapabilities: NetworkCapabilities) {
            if (networkCapabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return
            if (!networkCapabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) return
            notifyPhysicalNetwork(network, networkCapabilities)
        }

        override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
            val cm = getSystemService(ConnectivityManager::class.java) ?: return
            val caps = cm.getNetworkCapabilities(network) ?: return
            if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return
            if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) return
            currentPhysicalNetwork = network
            syncStandbyProcessNetworkBinding(cm)
            pushInterfaceToCore(network, linkProperties, caps)
        }

        override fun onLost(network: Network) {
            val cm = getSystemService(ConnectivityManager::class.java) ?: return
            if (currentPhysicalNetwork == network) {
                currentPhysicalNetwork = null
            }
            seedCurrentPhysicalNetwork()
            if (currentPhysicalNetwork == null) {
                lastPushedNetHandle = -1L
                lastPushedIfName = ""
                lastPushedIfAddrs = ""
                lastPushedIfIndex = -1
                syncActiveUnderlyingNetwork(null)
                syncStandbyProcessNetworkBinding(cm)
                Vane.resetNetwork()
            }
        }
    }

    private val platformBridge = object : PlatformBridge {
        override fun protectSocket(fd: Int) {
            val protectedOk = this@VaneVpnService.protect(fd)
            if (!protectedOk && tunnelUpFlag.get()) {
                throw IllegalStateException("VpnService.protect($fd) rejected by OS")
            }
        }

        override fun openTun(optionsJSON: String): Int {
            getSystemService(ConnectivityManager::class.java)?.let { cm ->
                unbindStandbyProcessNetwork(cm)
            }
            val opts = TunOpenOptionsDto.parse(optionsJSON)
            val builder = Builder()
                .setSession(if (BuildConfig.VANE_DEV_PROFILE) "Vane Dev" else "Vane")
                .setMtu(opts.mtu)
                .setBlocking(false)

            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                builder.setMetered(false)
                if (opts.httpProxyEnabled && opts.httpProxyServer.isNotBlank() && opts.httpProxyPort in 1..65535) {
                    runCatching {
                        builder.setHttpProxy(
                            ProxyInfo.buildDirectProxy(
                                opts.httpProxyServer,
                                opts.httpProxyPort,
                                opts.httpProxyBypassDomains,
                            ),
                        )
                    }
                }
            }
            currentPhysicalNetwork?.let { net ->
                runCatching { builder.setUnderlyingNetworks(arrayOf(net)) }
            }

            for (cidr in opts.inet4Address) {
                addCidrAddress(builder, cidr)
            }
            for (cidr in opts.inet6Address) {
                addCidrAddress(builder, cidr)
            }

            if (opts.inet4Routes.isEmpty() && opts.inet6Routes.isEmpty()) {
                builder.addRoute("0.0.0.0", 0)
                builder.addRoute("::", 0)
            } else {
                for (route in opts.inet4Routes) {
                    addCidrRoute(builder, route)
                }
                for (route in opts.inet6Routes) {
                    addCidrRoute(builder, route)
                }
            }

            for (dns in resolveEffectiveTunDnsServers(opts)) {
                runCatching { builder.addDnsServer(InetAddress.getByName(dns)) }
            }

            val installedSet = queryInstalledPackageNames()
            val plan = resolveEffectiveSplitTunnel(
                includePackages = opts.includePackage,
                excludePackages = opts.excludePackage,
                installedPackages = installedSet,
                selfPackage = packageName,
            )
            if (plan.useAllowList) {
                for (pkg in plan.allowedPackages) {
                    runCatching { builder.addAllowedApplication(pkg) }
                }
            } else {
                for (pkg in plan.disallowedPackages) {
                    runCatching { builder.addDisallowedApplication(pkg) }
                }
            }

            val pfd = builder.establish()
                ?: throw IllegalStateException("VPN 隧道创建失败（请确认已授予系统 VPN 权限）")
            tunnelUpFlag.set(true)
            lastUnderlyingNetHandle = -1L
            syncActiveUnderlyingNetwork(currentPhysicalNetwork)
            syncTickForwarding()
            return pfd.detachFd()
        }

        override fun findConnectionOwner(
            ipProtocol: Int,
            sourceAddress: String,
            sourcePort: Int,
            destAddress: String,
            destPort: Int,
        ): Int {
            val cm = getSystemService(ConnectivityManager::class.java) ?: return -1
            return try {
                val src = InetSocketAddress(InetAddress.getByName(sourceAddress), sourcePort)
                val dst = InetSocketAddress(InetAddress.getByName(destAddress), destPort)
                cm.getConnectionOwnerUid(ipProtocol, src, dst)
            } catch (_: Exception) {
                -1
            }
        }

        override fun packageNameByUID(uid: Int): String {
            if (uid < 0) return ""
            uidPackageCache[uid]?.let { return it }
            val resolved = runCatching {
                packageManager.getPackagesForUid(uid)?.firstOrNull().orEmpty()
            }.getOrDefault("")
            if (resolved.isNotEmpty()) {
                uidPackageCache[uid] = resolved
            }
            return resolved
        }

        override fun sealSecret(plain: ByteArray?): ByteArray =
            secretBox.seal(plain ?: ByteArray(0))

        override fun openSecret(sealed: ByteArray?): ByteArray =
            secretBox.open(sealed ?: ByteArray(0))

        override fun onEvent(eventType: String?, payloadJSON: String?) {
            val type = eventType.orEmpty()
            val payload = payloadJSON.orEmpty()
            if (type == "snapshot") {
                refreshStatusFromSnapshot()
            }
            if (type == "tick") {
                if (tunnelUpFlag.get() && screenInteractive.get()) {
                    updateNotificationFromTick(payload)
                }
                if (activeListenerCount.get() <= 0) {
                    return
                }
            }
            fanOutEvent(type, payload)
        }

        override fun writeLog(message: String?) {
            if (BuildConfig.DEBUG && !message.isNullOrBlank()) {
                Log.d(TAG, message.trim())
            }
        }
    }

    private val binder = object : IVaneService.Stub() {
        override fun startVpn(): String = runOnLifecycle {
            startVpnInternal()
        }

        override fun stopVpn(): String = runOnLifecycle {
            stopVpnInternal()
        }

        override fun rebuildTunnel(): String = runOnLifecycle {
            val eng = ensureEngineBound() ?: return@runOnLifecycle RpcEnvelope.failure("代理引擎暂不可用")
            val env = RpcEnvelope.parse(eng.rebuildTunnel())
            if (env.ok) {
                runCatching { reloadGuardIfActiveBlocking() }
                refreshStatusFromSnapshot()
            }
            env
        }

        override fun isVpnRunning(): Boolean = tunnelUpFlag.get() || Vane.isTunnelActive()

        override fun getSnapshotJson(): String {
            return runCatching {
                val eng = ensureEngineBound() ?: return@runCatching "{}"
                injectAndroidPrefsIntoSnapshot(eng.getSnapshotJson())
            }.onFailure { e ->
                Log.e(TAG, "getSnapshotJson failed", e)
            }.getOrElse { "{}" }
        }

        override fun getTickJson(): String {
            val eng = engine ?: return "{}"
            return runCatching { eng.getTickJson() }.getOrElse { "{}" }
        }

        override fun invokeJson(method: String?, payloadJson: String?): String {
            val m = method?.trim().orEmpty()
            val p = payloadJson?.trim().orEmpty().ifEmpty { "{}" }
            return try {
                when (m) {
                    "setAutoStart" -> {
                        val enabled = VaneJson.parseObj(p).bool("enabled", false)
                        BootPrefs.setAutoStartEnabled(this@VaneVpnService, enabled)
                        fanOutEvent("snapshot", "{\"type\":\"snapshot\"}")
                        RpcEnvelope.success("{\"ok\":true}").toJson()
                    }
                    "getAutoStart" -> {
                        val enabled = BootPrefs.isAutoStartEnabled(this@VaneVpnService)
                        RpcEnvelope.success(buildJsonObj { put("enabled", enabled) }).toJson()
                    }
                    else -> {
                        val eng = ensureEngineBound() ?: return RpcEnvelope.failure("代理引擎暂不可用").toJson()
                        val raw = eng.invokeJson(m, p)
                        val env = RpcEnvelope.parse(raw)
                        if (env.ok && Vane.isGuardRunning()) {
                            runCatching { reloadGuardIfActiveBlocking() }
                        }
                        if (m == "selectOutbound" || m == "setMode" || m == "setTakeover" ||
                            m == "setLocalPortAndLan" ||
                            m == "outbound.upsert" || m == "outbound.remove"
                        ) {
                            refreshStatusFromSnapshot()
                        }
                        raw
                    }
                }
            } catch (e: Exception) {
                RpcEnvelope.failure(e.message ?: "调用 $m 失败").toJson()
            }
        }

        override fun registerListener(listener: IVaneEventListener?) {
            if (listener != null) {
                callbacks.register(listener)
                syncListenerCount()
            }
        }

        override fun unregisterListener(listener: IVaneEventListener?) {
            if (listener != null) {
                callbacks.unregister(listener)
                syncListenerCount()
            }
        }
    }

    override fun onCreate() {
        super.onCreate()
        Seq.setContext(applicationContext)
        ensureNotificationChannel()
        registerScreenMonitor()
        registerPhysicalNetworkMonitor()
        // Start binding the restartable engine process early so standby UI
        // requests and VPN startup do not wait on a cold bind.
        runCatching { ensureEngineBound() }
    }

    override fun onBind(intent: Intent?): IBinder? {
        if (intent?.action == SERVICE_INTERFACE) {
            return super.onBind(intent)
        }
        lifecycleExecutor.execute {
            runCatching { ensureEngineBound() }
        }
        return binder
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_START_VPN -> {
                val flushDns = intent.getBooleanExtra(EXTRA_FLUSH_DNS_CACHE, false)
                promoteToForeground("Vane 正在连接…", "正在初始化内嵌隧道")
                lifecycleExecutor.execute {
                    val res = startVpnInternal(flushDnsCache = flushDns)
                    if (!res.ok) {
                        stopForeground(STOP_FOREGROUND_REMOVE)
                        stopSelf()
                    }
                }
                return START_STICKY
            }
            ACTION_STOP_VPN -> {
                lifecycleExecutor.execute {
                    stopVpnInternal()
                    stopSelf()
                }
                return START_NOT_STICKY
            }
            ACTION_REBUILD_VPN -> {
                lifecycleExecutor.execute {
                    runCatching {
                        val eng = ensureEngineBound()
                        if (eng != null) {
                            eng.rebuildTunnel()
                            reloadGuardIfActiveBlocking()
                        }
                        refreshStatusFromSnapshot()
                    }
                }
                return START_STICKY
            }
        }
        return START_NOT_STICKY
    }

    override fun onRevoke() {
        lifecycleExecutor.execute {
            stopVpnInternal()
            stopSelf()
        }
        super.onRevoke()
    }

    override fun onDestroy() {
        unregisterScreenMonitor()
        unregisterPhysicalNetworkMonitor()
        callbacks.kill()
        activeListenerCount.set(0)
        tunnelUpFlag.set(false)
        lastUnderlyingNetHandle = -1L
        Vane.setTickForwarding(false)
        runCatching { Vane.stopGuardService() }
        if (engineBound) {
            runCatching { unbindService(engineConnection) }
            engineBound = false
        }
        engine = null
        lifecycleExecutor.shutdownNow()
        super.onDestroy()
    }

    private fun ensureEngineBound(): IVaneEngineService? {
        engine?.let { return it }
        synchronized(engineLock) {
            engine?.let { return it }
            if (!engineBound) {
                val intent = Intent(this, VaneEngineService::class.java).apply {
                    action = ACTION_BIND_ENGINE
                }
                engineBound = runCatching {
                    bindService(intent, engineConnection, Context.BIND_AUTO_CREATE)
                }.getOrDefault(false)
            }
        }
        if (engineBound && Looper.myLooper() != Looper.getMainLooper()) {
            runCatching { engineReady.await(8, TimeUnit.SECONDS) }
        }
        return engine
    }

    private fun reloadGuardIfActiveBlocking() {
        if (!Vane.isGuardRunning()) return
        val dataDir = File(filesDir, "core").apply { mkdirs() }
        Vane.reloadGuardService(dataDir.absolutePath)
        forceReseedPhysicalNetwork()
    }

    private fun forceReseedPhysicalNetwork() {
        // Vane.updateDefaultInterface is a no-op before the guard adapter is
        // created; reset dedup state so the freshly started/reloaded guard
        // immediately receives the physical interface currently in use.
        lastPushedNetHandle = -1L
        lastPushedIfName = ""
        lastPushedIfAddrs = ""
        lastPushedIfIndex = -1
        lastPushedExpensive = false
        lastPushedConstrained = false
        seedCurrentPhysicalNetwork(allowStandbyBind = false)
    }

    private fun runOnLifecycle(block: () -> RpcEnvelope): String {
        return try {
            lifecycleExecutor.submit(Callable { block() }).get().toJson()
        } catch (e: Exception) {
            val cause = e.cause ?: e
            RpcEnvelope.failure(cause.message ?: "VPN 操作失败").toJson()
        }
    }

    private fun startVpnInternal(flushDnsCache: Boolean = false): RpcEnvelope {
        if (VpnService.prepare(this) != null) {
            return RpcEnvelope.failure("NEED_VPN_PERMISSION")
        }
        transitioningFlag.set(true)
        VaneTileService.requestRefresh(this)
        val guardWasRunning = Vane.isGuardRunning()
        return try {
            val eng = ensureEngineBound() ?: throw IllegalStateException("代理引擎暂不可用")
            promoteToForeground("Vane 正在连接…", "正在建立 16KB 原生隧道")
            getSystemService(ConnectivityManager::class.java)?.let { cm ->
                unbindStandbyProcessNetwork(cm)
            }
            seedCurrentPhysicalNetwork(allowStandbyBind = false)
            // The engine compiles the full TUN-aware plan, publishes
            // guard-plan.json and runs only its private loopback proxy inbound.
            val takeover = RpcEnvelope.parse(eng.invokeJson("setTakeover", "{\"enabled\":true,\"method\":\"tun\"}"))
            if (!takeover.ok) {
                throw IllegalStateException(takeover.error.ifBlank { "代理引擎启动失败" })
            }
            if (flushDnsCache) {
                runCatching { eng.invokeJson("flushDNSCache", "{}") }
            }
            val coreDir = File(filesDir, "core").apply { mkdirs() }
            if (Vane.isGuardRunning()) {
                Vane.reloadGuardService(coreDir.absolutePath)
            } else {
                Vane.startGuardService(coreDir.absolutePath, platformBridge)
            }
            forceReseedPhysicalNetwork()
            BootPrefs.setWasVpnActive(this, true)
            refreshStatusFromSnapshot()
            RpcEnvelope.success("{\"running\":true}")
        } catch (e: Exception) {
            if (!guardWasRunning) {
                runCatching { Vane.stopGuardService() }
                runCatching { engine?.invokeJson("setTakeover", "{\"enabled\":false,\"method\":\"tun\"}") }
                BootPrefs.setWasVpnActive(this, false)
                tunnelUpFlag.set(false)
                lastUnderlyingNetHandle = -1L
                getSystemService(ConnectivityManager::class.java)?.let { cm ->
                    syncStandbyProcessNetworkBinding(cm)
                }
                stopForeground(STOP_FOREGROUND_REMOVE)
            }
            RpcEnvelope.failure(e.message ?: "启动 VPN 失败")
        } finally {
            transitioningFlag.set(false)
            tunnelUpFlag.set(Vane.isTunnelActive())
            syncTickForwarding()
            VaneTileService.requestRefresh(this)
        }
    }

    private fun stopVpnInternal(): RpcEnvelope {
        transitioningFlag.set(true)
        VaneTileService.requestRefresh(this)
        return try {
            runCatching { Vane.stopGuardService() }
            runCatching { engine?.invokeJson("setTakeover", "{\"enabled\":false,\"method\":\"tun\"}") }
            BootPrefs.setWasVpnActive(this, false)
            tunnelUpFlag.set(false)
            lastUnderlyingNetHandle = -1L
            syncTickForwarding()
            getSystemService(ConnectivityManager::class.java)?.let { cm ->
                syncStandbyProcessNetworkBinding(cm)
            }
            outboundSummaryText = ""
            tailnetActiveFlag = false
            lastNotifTitle = ""
            lastNotifContent = ""
            stopForeground(STOP_FOREGROUND_REMOVE)
            fanOutEvent("snapshot", "{\"type\":\"snapshot\"}")
            RpcEnvelope.success("{\"running\":false}")
        } finally {
            transitioningFlag.set(false)
            VaneTileService.requestRefresh(this)
        }
    }

    private fun refreshStatusFromSnapshot() {
        val active = tunnelUpFlag.get() || Vane.isTunnelActive()
        tunnelUpFlag.set(active)
        syncTickForwarding()
        if (active) {
            val snapRaw = runCatching { engine?.getSnapshotJson() }.getOrNull()
            if (!snapRaw.isNullOrBlank() && snapRaw != "{}") {
                val snap = runCatching { SnapshotDto.parse(snapRaw) }.getOrNull()
                if (snap != null) {
                    val targetLabel = UiHumanizers.displayOutboundName(snap, snap.activeProxyTarget())
                    outboundSummaryText = targetLabel
                    tailnetActiveFlag = snap.tailscaleMode.isNotEmpty()
                    val todayTotal = (snap.traffic.todayDown + snap.traffic.todayUp).let { today ->
                        if (today > 0L) today else (snap.traffic.sessionDown + snap.traffic.sessionUp)
                    }.coerceAtLeast(0L)
                    val title = formatLiveNotificationTitle(snap.traffic.downBps, snap.traffic.upBps)
                    val subtitle = formatLiveNotificationContent(
                        outboundName = targetLabel,
                        todayTotalBytes = todayTotal,
                        tailnetActive = tailnetActiveFlag,
                    )
                    promoteToForeground(title, subtitle)
                }
            } else if (engine == null) {
                outboundSummaryText = "代理引擎不可用"
                promoteToForeground(
                    "Vane 已连接 · 代理流量已拦截",
                    "直连仍可用 · 等待代理引擎恢复",
                )
            }
        }
        VaneTileService.requestRefresh(this)
    }

    private fun updateNotificationFromTick(payload: String) {
        if (!tunnelUpFlag.get() || !screenInteractive.get()) return
        val tick = runCatching { CoreEventDto.parse(payload).tick }.getOrNull()
            ?: runCatching { TickDto.parse(payload) }.getOrNull()
            ?: return
        val todayTotal = (tick.todayDown + tick.todayUp).let { today ->
            if (today > 0L) today else (tick.sessionDown + tick.sessionUp)
        }.coerceAtLeast(0L)
        val title = formatLiveNotificationTitle(tick.downBps, tick.upBps)
        val content = formatLiveNotificationContent(
            outboundName = outboundSummaryText,
            todayTotalBytes = todayTotal,
            tailnetActive = tailnetActiveFlag,
        )
        if (title == lastNotifTitle && content == lastNotifContent) return
        lastNotifTitle = title
        lastNotifContent = content
        val nm = getSystemService(NotificationManager::class.java) ?: return
        runCatching { nm.notify(NOTIFICATION_ID, buildVpnNotification(title, content)) }
    }

    private fun injectAndroidPrefsIntoSnapshot(rawSnapshot: String): String {
        if (rawSnapshot.isBlank()) return "{}"
        return rawSnapshot
    }

    private fun syncListenerCount() {
        val count = callbacks.registeredCallbackCount
        activeListenerCount.set(count)
        syncTickForwarding()
    }

    private fun syncTickForwarding() {
        val shouldForward = activeListenerCount.get() > 0 || (tunnelUpFlag.get() && screenInteractive.get())
        runCatching { Vane.setTickForwarding(shouldForward) }
    }

    private fun registerScreenMonitor() {
        val pm = getSystemService(PowerManager::class.java)
        screenInteractive.set(pm?.isInteractive != false)
        if (screenReceiverRegistered) return
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(Intent.ACTION_SCREEN_OFF)
        }
        runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                registerReceiver(screenStateReceiver, filter, Context.RECEIVER_NOT_EXPORTED)
            } else {
                registerReceiver(screenStateReceiver, filter)
            }
            screenReceiverRegistered = true
        }
    }

    private fun unregisterScreenMonitor() {
        if (!screenReceiverRegistered) return
        runCatching { unregisterReceiver(screenStateReceiver) }
        screenReceiverRegistered = false
    }

    private fun fanOutEvent(eventType: String, payloadJson: String) {
        synchronized(callbacks) {
            val n = callbacks.beginBroadcast()
            try {
                for (i in 0 until n) {
                    runCatching {
                        callbacks.getBroadcastItem(i).onVaneEvent(eventType, payloadJson)
                    }
                }
            } finally {
                callbacks.finishBroadcast()
            }
        }
    }

    private fun registerPhysicalNetworkMonitor() {
        if (networkCallbackRegistered) return
        val cm = getSystemService(ConnectivityManager::class.java) ?: return
        val req = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .removeTransportType(NetworkCapabilities.TRANSPORT_VPN)
            .build()
        runCatching {
            cm.registerNetworkCallback(req, physicalNetworkCallback)
            networkCallbackRegistered = true
        }
    }

    private fun unregisterPhysicalNetworkMonitor() {
        if (!networkCallbackRegistered) return
        val cm = getSystemService(ConnectivityManager::class.java)
        runCatching { cm?.unregisterNetworkCallback(physicalNetworkCallback) }
        networkCallbackRegistered = false
    }

    private fun seedCurrentPhysicalNetwork(allowStandbyBind: Boolean = true) {
        val cm = getSystemService(ConnectivityManager::class.java) ?: return
        @Suppress("DEPRECATION")
        val rawCandidates = buildList {
            cm.activeNetwork?.let { add(it) }
            addAll(cm.allNetworks)
        }.distinct()
        val candidates = rawCandidates.sortedByDescending { net ->
            cm.getNetworkCapabilities(net)
                ?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) == true
        }
        for (net in candidates) {
            val caps = cm.getNetworkCapabilities(net) ?: continue
            if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) continue
            if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) continue
            val lp = cm.getLinkProperties(net) ?: continue
            if (!lp.interfaceName.isNullOrBlank()) {
                currentPhysicalNetwork = net
                if (allowStandbyBind) {
                    syncStandbyProcessNetworkBinding(cm)
                }
                pushInterfaceToCore(net, lp, caps)
                return
            }
        }
    }

    private fun notifyPhysicalNetwork(network: Network, capsOverride: NetworkCapabilities? = null) {
        val cm = getSystemService(ConnectivityManager::class.java) ?: return
        val caps = capsOverride ?: cm.getNetworkCapabilities(network) ?: return
        if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return
        if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) return
        val lp = cm.getLinkProperties(network) ?: return
        if (lp.interfaceName.isNullOrBlank()) return
        currentPhysicalNetwork = network
        syncStandbyProcessNetworkBinding(cm)
        pushInterfaceToCore(network, lp, caps)
    }

    /**
     * When Vane Dev is in standby mode (`!tunnelUpFlag.get()`, e.g. while daily-driver Vane v0.6.0
     * owns the active system VPN), `VpnService.protect(fd)` is inactive for our process. Binding
     * `:vpn` to the validated physical `NET_CAPABILITY_INTERNET + NOT_VPN` network ensures DoH DNS,
     * latency probes, and subscription refreshes egress directly on cellular/Wi-Fi without looping
     * through another app's active TUN.
     */
    private fun syncStandbyProcessNetworkBinding(cm: ConnectivityManager) {
        if (tunnelUpFlag.get() || transitioningFlag.get()) {
            unbindStandbyProcessNetwork(cm)
            return
        }
        val target = currentPhysicalNetwork
        if (boundStandbyNetwork != target) {
            val ok = runCatching { cm.bindProcessToNetwork(target) }.getOrDefault(false)
            if (ok) {
                boundStandbyNetwork = target
                if (Vane.isRunning()) {
                    runCatching { Vane.resetNetwork() }
                }
            }
        }
    }

    private fun unbindStandbyProcessNetwork(cm: ConnectivityManager) {
        if (boundStandbyNetwork != null) {
            runCatching { cm.bindProcessToNetwork(null) }
            boundStandbyNetwork = null
        }
    }

    private fun pushInterfaceToCore(network: Network, lp: LinkProperties, caps: NetworkCapabilities) {
        syncActiveUnderlyingNetwork(network)
        val ifName = lp.interfaceName?.trim().orEmpty()
        if (ifName.isEmpty()) return
        val addrCsv = lp.linkAddresses
            .mapNotNull { la ->
                val host = la.address?.hostAddress?.substringBefore('%')?.trim().orEmpty()
                if (host.isEmpty()) null else "$host/${la.prefixLength}"
            }
            .distinct()
            .sorted()
            .joinToString(",")
        val ifSpec = if (addrCsv.isNotEmpty()) "$ifName|$addrCsv" else ifName
        val ifIndex = runCatching { NetworkInterface.getByName(ifName)?.index ?: 1 }.getOrDefault(1)
        val isExpensive = !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
        val isConstrained = !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_RESTRICTED)
        val netHandle = network.networkHandle
        if (netHandle == lastPushedNetHandle &&
            ifName == lastPushedIfName &&
            addrCsv == lastPushedIfAddrs &&
            ifIndex == lastPushedIfIndex &&
            isExpensive == lastPushedExpensive &&
            isConstrained == lastPushedConstrained
        ) {
            return
        }
        val prevHandle = lastPushedNetHandle
        val sameIfNewHandle = prevHandle != -1L &&
            netHandle != prevHandle &&
            ifName == lastPushedIfName &&
            ifIndex == lastPushedIfIndex
        lastPushedNetHandle = netHandle
        lastPushedIfName = ifName
        lastPushedIfAddrs = addrCsv
        lastPushedIfIndex = ifIndex
        lastPushedExpensive = isExpensive
        lastPushedConstrained = isConstrained
        Vane.updateDefaultInterface(ifSpec, ifIndex, isExpensive, isConstrained)
        if (sameIfNewHandle) {
            runCatching { Vane.resetNetwork() }
        }
    }

    private fun syncActiveUnderlyingNetwork(network: Network?) {
        if (!tunnelUpFlag.get()) {
            lastUnderlyingNetHandle = -1L
            return
        }
        if (network == null) {
            if (lastUnderlyingNetHandle != 0L) {
                lastUnderlyingNetHandle = 0L
                runCatching { setUnderlyingNetworks(emptyArray()) }
            }
            return
        }
        val handle = network.networkHandle
        if (handle != lastUnderlyingNetHandle) {
            lastUnderlyingNetHandle = handle
            runCatching { setUnderlyingNetworks(arrayOf(network)) }
        }
    }

    private fun queryInstalledPackageNames(): Set<String> {
        return runCatching {
            packageManager.getInstalledPackages(0)
                .mapNotNull { it.packageName?.trim() }
                .filter { it.isNotEmpty() }
                .toHashSet()
        }.getOrDefault(setOf(packageName))
    }

    private fun addCidrAddress(builder: Builder, cidr: String) {
        val (addr, prefix) = splitCidr(cidr) ?: return
        runCatching { builder.addAddress(InetAddress.getByName(addr), prefix) }
    }

    private fun addCidrRoute(builder: Builder, cidr: String) {
        val (addr, prefix) = splitCidr(cidr) ?: return
        runCatching { builder.addRoute(InetAddress.getByName(addr), prefix) }
    }

    private fun splitCidr(cidr: String): Pair<String, Int>? {
        val clean = cidr.trim()
        val slash = clean.indexOf('/')
        if (slash <= 0) return null
        val addr = clean.substring(0, slash).trim()
        val prefix = clean.substring(slash + 1).trim().toIntOrNull() ?: return null
        return addr to prefix
    }

    private fun ensureNotificationChannel() {
        val nm = getSystemService(NotificationManager::class.java) ?: return
        runCatching { nm.deleteNotificationChannel(LEGACY_NOTIFICATION_CHANNEL_ID) }
        val channel = NotificationChannel(
            NOTIFICATION_CHANNEL_ID,
            getString(R.string.vpn_channel_name),
            NotificationManager.IMPORTANCE_DEFAULT,
        ).apply {
            setSound(null, null)
            enableVibration(false)
            enableLights(false)
            setShowBadge(false)
            description = "Vane 2.0 常驻隧道实时速率、累计流量与快速断开控制"
        }
        nm.createNotificationChannel(channel)
    }

    private fun promoteToForeground(title: String, contentText: String) {
        lastNotifTitle = title
        lastNotifContent = contentText
        val notification = buildVpnNotification(title, contentText)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(
                NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE,
            )
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun buildVpnNotification(title: String, contentText: String): Notification {
        val openAppIntent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val contentPi = PendingIntent.getActivity(
            this,
            1001,
            openAppIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        val stopIntent = Intent(this, VaneVpnService::class.java).apply {
            action = ACTION_STOP_VPN
        }
        val stopPi = PendingIntent.getService(
            this,
            1002,
            stopIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val disconnectAction = NotificationCompat.Action.Builder(
            0,
            getString(R.string.vpn_action_disconnect),
            stopPi,
        ).build()

        return NotificationCompat.Builder(this, NOTIFICATION_CHANNEL_ID)
            .setSmallIcon(R.drawable.ic_vpn_notification)
            .setContentTitle(title)
            .setContentText(contentText)
            .setContentIntent(contentPi)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setCategory(NotificationCompat.CATEGORY_SERVICE)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
            .addAction(disconnectAction)
            .build()
    }

    companion object {
        private const val TAG = "VaneVpnService"
        private const val LEGACY_NOTIFICATION_CHANNEL_ID = "vane_vpn_status"
        internal const val NOTIFICATION_CHANNEL_ID = "vane_vpn_live_v2"
        private const val NOTIFICATION_ID = 20010

        const val ACTION_BIND_CONTROL = "dev.vane.action.BIND_CONTROL"
        const val ACTION_BIND_ENGINE = "dev.vane.action.BIND_ENGINE"
        const val ACTION_START_VPN = "dev.vane.action.START_VPN"
        const val ACTION_STOP_VPN = "dev.vane.action.STOP_VPN"
        const val ACTION_REBUILD_VPN = "dev.vane.action.REBUILD_VPN"
        const val EXTRA_FLUSH_DNS_CACHE = "dev.vane.extra.FLUSH_DNS_CACHE"

        private val transitioningFlag = AtomicBoolean(false)
        private val tunnelUpFlag = AtomicBoolean(false)
        @Volatile
        private var outboundSummaryText: String = ""

        fun isTransitioning(): Boolean = transitioningFlag.get()
        fun isTunnelUp(): Boolean = tunnelUpFlag.get()
        fun currentOutboundSummary(): String = outboundSummaryText

        internal fun formatLiveNotificationTitle(downBps: Long, upBps: Long): String =
            "Vane 已连接 · ↓ ${VaneFormatters.formatRate(downBps)}  ↑ ${VaneFormatters.formatRate(upBps)}"

        internal fun formatLiveNotificationContent(
            outboundName: String,
            todayTotalBytes: Long,
            tailnetActive: Boolean,
        ): String = buildString {
            append("主出口：").append(outboundName.ifBlank { "自动选择" })
            append(" · 今日 ").append(VaneFormatters.formatBytes(todayTotalBytes))
            if (tailnetActive) {
                append(" · Tailnet")
            }
        }
    }
}
