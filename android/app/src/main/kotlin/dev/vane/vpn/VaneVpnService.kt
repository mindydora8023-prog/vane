package dev.vane.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.VpnService
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.service.quicksettings.TileService
import android.util.Log
import dev.vane.R
import dev.vane.ui.MainActivity
import org.json.JSONObject
import java.io.File
import java.net.InetAddress
import java.net.InetSocketAddress
import java.util.concurrent.CountDownLatch
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.RejectedExecutionException
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong

/**
 * The process that owns the engine.
 *
 * Three things about this class are not obvious and are load-bearing:
 *
 * **It is a Binder target before it is a VPN.** `bindService` starts the service and runs
 * [onCreate], which boots the Go core. The UI can then read the snapshot, pick a node and
 * edit rules while the user has not granted VPN permission at all. That state - core up,
 * tunnel down - is the normal one while configuring, and the API has to answer in it.
 *
 * **It runs in `:vpn`.** The engine holds the rule sets in memory (tens of megabytes) and
 * the tunnel's goroutines run for as long as the VPN is up. In the main process that is
 * memory the UI gets killed for; here it is a process the system will keep because it has
 * a foreground service.
 *
 * **Every native call runs on one thread.** mihomo's globals - the home directory, the
 * controller, the socket hooks - are process-wide and assume a single writer. A
 * single-thread executor is what makes start, stop and a network change mutually ordered;
 * without it, a network callback that landed during a start would restart the engine under
 * the caller's feet.
 */
class VaneVpnService : VpnService() {

    companion object {
        private const val Tag = "VaneVpnService"

        /** Binds the control interface without touching the tunnel. */
        const val ACTION_BIND_CONTROL = "dev.vane.action.BIND_CONTROL"

        /** Starts the tunnel. Requires `VpnService.prepare` to have been granted. */
        const val ACTION_START_VPN = "dev.vane.action.START_VPN"

        /** Stops the tunnel and the core. */
        const val ACTION_STOP_VPN = "dev.vane.action.STOP_VPN"

        /**
         * Rebuilds the tunnel without stopping the core.
         *
         * A saved split-tunnel list has to be applied through a new interface: the
         * builder's allow and disallow lists are read once, while the tunnel is being
         * established. Stopping and starting would also stop and start the core, which
         * drops the bearer token and the event stream - so the settings page would blink
         * back to a disconnected screen just for changing an exclusion.
         */
        const val ACTION_REBUILD_VPN = "dev.vane.action.REBUILD_VPN"

        private const val NotificationChannelId = "vane-vpn"
        private const val NotificationId = 0x56414E45

        // The tunnel's own addressing. 172.19.0.0/30 gives the phone .1 and leaves .2 for
        // the resolver the config points at, which is inside the tunnel so queries cannot
        // escape it.
        private const val TunnelAddress = "172.19.0.1"
        private const val TunnelPrefix = 30
        private const val TunnelDns = "172.19.0.2"
        private const val TunnelAddress6 = "fdfe:dcba:9876::1"
        private const val TunnelPrefix6 = 126
        private const val TunnelDns6 = "fdfe:dcba:9876::2"

        // A large MTU is right for a gVisor stack over loopback: bigger reads mean fewer
        // syscalls, and the stack fragments where it must. It matches the compiler's
        // `mtu: 9000`.
        private const val TunnelMtu = 9000

        /** How long a Binder getter waits for the core to come up. */
        private const val CoreReadyTimeoutMs = 15_000L

        /**
         * Whether a descriptor is in use, readable from anywhere in the process.
         *
         * The tile lives in this process too, so the answer is local: it needs no binder
         * round-trip, and it cannot be wrong for a moment while a call is in flight.
         */
        @Volatile
        private var tunnelActive = false

        /** What the tile reports, without waking the service. */
        fun isTunnelActive(): Boolean = tunnelActive

        /**
         * Asks the system to redraw the tile.
         *
         * requestListeningState is what makes an active tile update while the panel is
         * closed. Without it the tile only redraws when the panel is opened, so a VPN
         * started from the app would still look off in the shade - which is the one place
         * a user looks to see whether it is on.
         */
        fun syncTile(context: Context) {
            try {
                TileService.requestListeningState(
                    context, ComponentName(context, VaneTileService::class.java),
                )
            } catch (error: Throwable) {
                // Some ROMs refuse this for a tile that is not in the shade. The tile is
                // still correct the next time the panel is opened, so this is not fatal.
                Log.w(Tag, "cannot ask the tile to refresh", error)
            }
        }
    }

    private val worker: ExecutorService = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "vane-core").apply { isDaemon = true }
    }
    private val mainHandler = Handler(Looper.getMainLooper())

    @Volatile
    private var destroyed = false

    private val vpnGen = AtomicLong(0L)

    private fun postWorker(task: () -> Unit) {
        if (destroyed || worker.isShutdown) return
        try {
            worker.execute {
                if (!destroyed) task()
            }
        } catch (_: RejectedExecutionException) {
            // Service is already shutting down; ignore late callbacks safely.
        }
    }

    private lateinit var connectivity: ConnectivityManager

    /** Set once [NativeBridge.nativeInit] has returned successfully. */
    @Volatile
    private var coreReady = false

    /** Serialises a start against the network callback that just fired. */
    private val starting = AtomicBoolean(false)

    private val coreReadyLatch = CountDownLatch(1)

    /** The last resolvers pushed to the engine, so a no-op change is not re-sent. */
    @Volatile
    private var lastDns: String = ""

    /** The networks that can carry the engine's own traffic, newest last. */
    private val underlying = LinkedHashMap<Network, LinkProperties>()
    private val networkCaps = LinkedHashMap<Network, NetworkCapabilities>()

    private var networkCallback: ConnectivityManager.NetworkCallback? = null

    private val control: IVaneControl.Stub = object : IVaneControl.Stub() {
        // The getters wait for the boot. A UI that binds on a cold launch calls
        // getApiEndpoint first, microseconds after onCreate submitted the boot to the
        // worker; answering "" there would make the UI report a core that has not started,
        // which is true for a moment and wrong forever after.
        override fun getApiEndpoint(): String {
            awaitCore()
            return NativeBridge.nativeApiEndpoint()
        }

        override fun getApiToken(): String {
            awaitCore()
            return NativeBridge.nativeApiToken()
        }

        override fun isVpnRunning(): Boolean = NativeBridge.nativeIsVpnRunning()

        override fun getLastError(): String = NativeBridge.nativeLastError()

        override fun getUnderlyingDns(): String = NativeBridge.nativeUnderlyingDns()

        override fun stopVpn() {
            // One-way, so the caller does not wait: stopSelf has to run on the main thread
            // and the engine teardown is on the worker.
            stopVpnInternal()
        }

        override fun rebuildTunnel() {
            postWorker { rebuildTunnelInternal() }
        }
    }

    override fun onCreate() {
        super.onCreate()
        connectivity = getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager

        // Before the tunnel is active, outbound sockets (e.g., subscription fetches or
        // probes) do not need VpnService.protect(fd); enforcing protect() without an
        // active tunnel would fail before VPN consent is granted.
        NativeBridge.setCallbacks(
            protect = { fd -> if (!tunnelActive && !starting.get()) true else protect(fd) },
            resolvePackage = { protocol, srcIp, srcPort, dstIp, dstPort ->
                resolveOwnerPackage(protocol, srcIp, srcPort, dstIp, dstPort)
            },
        )

        // The Keystore callbacks, also before the core: the store is opened during
        // nativeInit and a stored sync password is unsealed then. Registering them later
        // would make the first launch after an upgrade believe no password was saved.
        NativeBridge.setSecretCallbacks(
            protect = { plain -> KeystoreSecretBox.protect(plain) },
            unprotect = { cipher -> KeystoreSecretBox.unprotect(cipher) },
        )

        createNotificationChannel()

        // The core first, the network watch second: the watch's callbacks push resolvers
        // into the engine, and one that fires before the engine exists would be dropped.
        // ensureCore pushes the resolver list itself once it is up, so nothing is lost by
        // the ordering.
        postWorker { ensureCore() }
        registerNetworkCallback()
    }

    override fun onBind(intent: Intent?): IBinder? {
        // The system binds with the `android.net.VpnService` action to hand over the
        // permission result; that path must reach VpnService's own binder or the
        // permission is never granted. Our own binder answers only our action.
        if (intent?.action == ACTION_BIND_CONTROL) {
            return control
        }
        return super.onBind(intent)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_START_VPN, SERVICE_INTERFACE, null -> {
                if (prepare(this) != null) {
                    Log.w(Tag, "start requested without VPN consent; stopping")
                    stopSelf()
                    return START_NOT_STICKY
                }
                val gen = vpnGen.incrementAndGet()
                // Foreground first: the system allows seconds between startForegroundService
                // and startForeground, and a start that waited for the engine to boot would
                // miss that window on a cold launch (or Always-on VPN launch).
                startForegroundCompat()
                postWorker { startVpn(gen) }
            }

            ACTION_STOP_VPN -> stopVpnInternal()

            ACTION_REBUILD_VPN -> postWorker { rebuildTunnelInternal() }

            else -> {
                postWorker { ensureCore() }
            }
        }
        // Not sticky: a redelivered start would try to establish a second tunnel over the
        // first, and Android has no way to tell us the old one is gone.
        return START_NOT_STICKY
    }

    override fun onRevoke() {
        // The user turned the VPN off in system settings, or another VPN app took over.
        // There is no case in which continuing is right.
        Log.i(Tag, "the VPN was revoked")
        val gen = vpnGen.incrementAndGet()
        tunnelActive = false
        syncTile(this)
        postWorker {
            try {
                NativeBridge.nativeMarkVpnStopped("the VPN was revoked by the system")
            } catch (error: Throwable) {
                Log.w(Tag, "could not record the revoke", error)
            }
            if (vpnGen.get() == gen) {
                tunnelActive = false
                syncTile(this)
            }
            mainHandler.post {
                if (!destroyed && vpnGen.get() == gen) {
                    stopForegroundCompat()
                    stopSelf()
                }
            }
        }
    }

    override fun onDestroy() {
        destroyed = true
        vpnGen.incrementAndGet()
        unregisterNetworkCallback()
        // The callbacks go first: a socket opened during teardown must not call into a
        // service that is being destroyed.
        NativeBridge.setCallbacks(null, null)
        NativeBridge.setSecretCallbacks(null, null)
        tunnelActive = false
        syncTile(this)
        try {
            if (!worker.isShutdown) {
                worker.execute { NativeBridge.nativeShutdown() }
            }
        } catch (_: RejectedExecutionException) {
        }
        worker.shutdown()
        try {
            worker.awaitTermination(2, TimeUnit.SECONDS)
        } catch (_: InterruptedException) {
            Thread.currentThread().interrupt()
        }
        super.onDestroy()
    }

    // --- Core lifecycle ---------------------------------------------------------

    /**
     * Boots the core once.
     *
     * Idempotent, because three paths can call it: onCreate, a restart, and a start that
     * arrived before the boot finished. The latch is the only synchronisation the Binder
     * getters need.
     */
    private fun ensureCore() {
        if (coreReady) {
            return
        }
        try {
            val assets = AssetSync.sync(this)
            val data = File(filesDir, "data")
            if (!data.isDirectory && !data.mkdirs()) {
                throw IllegalStateException("cannot create ${data.absolutePath}")
            }
            NativeBridge.nativeInit(data.absolutePath, assets.absolutePath)
            coreReady = true
            Log.i(Tag, "the core is serving ${NativeBridge.nativeApiEndpoint()}")

            // The resolver list the network watch already collected. Pushing it here is
            // what makes the ordering above safe: a callback that fired before the core
            // existed left lastDns empty, and the engine now gets the real list.
            val dns = currentDns()
            if (dns.isNotEmpty()) {
                pushResolvers(dns)
            }
        } catch (error: Throwable) {
            // The exception crossed JNI as IllegalStateException; its message is the Go
            // error, which is the only description of what failed.
            Log.e(Tag, "the core did not start", error)
        } finally {
            coreReadyLatch.countDown()
        }
    }

    /** Waits for the core, briefly, so a start does not race the boot. Retries once if a prior boot failed. */
    private fun awaitCore(): Boolean {
        if (coreReady) {
            return true
        }
        val ready = try {
            coreReadyLatch.await(CoreReadyTimeoutMs, TimeUnit.MILLISECONDS) && coreReady
        } catch (interrupted: InterruptedException) {
            Thread.currentThread().interrupt()
            false
        }
        if (ready) return true
        // Retry once if an earlier transient error counted down the latch without starting the core.
        ensureCore()
        return coreReady
    }

    // --- Tunnel ----------------------------------------------------------------

    /** Establishes the tunnel and hands its descriptor to the engine. */
    private fun startVpn(gen: Long) {
        if (destroyed || vpnGen.get() != gen) {
            return
        }
        if (NativeBridge.nativeIsVpnRunning()) {
            Log.i(Tag, "the tunnel is already up")
            return
        }
        if (!awaitCore()) {
            failStart(gen, "the core did not start: ${NativeBridge.nativeLastError()}")
            return
        }
        if (destroyed || vpnGen.get() != gen) {
            return
        }

        // The resolver list goes in before the tunnel: the engine's own bootstrap
        // queries happen the moment it applies the config, and a config with no
        // resolver would fail them.
        pushResolvers(currentDns())

        if (!starting.compareAndSet(false, true)) {
            // A start is already in flight; establishing a second tunnel over it would
            // leave the first one's descriptor with no reader.
            Log.i(Tag, "a start is already in progress")
            return
        }
        try {
            if (destroyed || vpnGen.get() != gen) {
                return
            }
            val descriptor = try {
                establishTunnel()
            } catch (error: Throwable) {
                failStart(gen, "cannot establish the tunnel: ${error.message}")
                return
            } ?: run {
                // establish() returned null: the platform refused, which happens when the
                // permission was revoked between prepare() and this call.
                failStart(gen, "the platform refused to establish the tunnel")
                return
            }

            if (destroyed || vpnGen.get() != gen) {
                try {
                    descriptor.close()
                } catch (_: Throwable) {
                }
                return
            }

            // detachFd hands the descriptor out of the ParcelFileDescriptor and forgets it.
            // That is the whole point: from here the descriptor belongs to the engine, and
            // a Java-side close would be a second close of a live fd, which Android 11's
            // fdsan turns into an abort. The engine closes it on stop and on shutdown.
            val fd = descriptor.detachFd()
            try {
                NativeBridge.nativeStartVpn(fd)
            } catch (error: Throwable) {
                // The bridge closed the descriptor before throwing - it owns it now - so
                // there is nothing to close here.
                failStart(gen, "the engine refused the tunnel: ${error.message}")
                return
            }
            if (destroyed || vpnGen.get() != gen) {
                try {
                    NativeBridge.nativeStopVpn()
                } catch (_: Throwable) {
                }
                return
            }
            Log.i(Tag, "the tunnel is up")
            tunnelActive = true
            publishNetworks()
            syncTile(this)
        } finally {
            starting.set(false)
        }
    }

    /**
     * Builds the tunnel.
     *
     * The builder's lists are read exactly once, here, which is why a split-tunnel edit
     * needs [rebuildTunnelInternal] afterwards: nothing on this side re-reads them while an
     * interface is up.
     *
     * Two mechanisms, one rule. `addDisallowedApplication` keeps an app's traffic outside
     * the tunnel; `addAllowedApplication` makes it the only traffic inside. Whichever list
     * the mode selects, Vane's own package is kept out: its engine has to reach the proxy
     * server through the platform's network, and a tunnel that swallows its own reader is
     * a loop the engine cannot see.
     */
    private fun establishTunnel(): ParcelFileDescriptor? {
        val builder = Builder()
            .setSession(getString(R.string.app_name))
            .setMtu(TunnelMtu)
            .addAddress(TunnelAddress, TunnelPrefix)
            .addRoute("0.0.0.0", 0)
            .addDnsServer(TunnelDns)
            .addAddress(TunnelAddress6, TunnelPrefix6)
            .addRoute("::", 0)
            .addDnsServer(TunnelDns6)
            // Not metered: the tunnel is not a data plan, and telling the system it is
            // makes every app on the device throttle its own background work.
            .setMetered(false)

        val split = readSplitTunnel()
        if (split.include) {
            applyIncludeList(builder, split.apps)
        } else {
            excludeSelf(builder)
            for (excluded in split.apps) {
                try {
                    builder.addDisallowedApplication(excluded)
                } catch (error: PackageManager.NameNotFoundException) {
                    // An app the user excluded has been uninstalled since. Dropping the
                    // entry is right: there is no traffic to keep out.
                    Log.i(Tag, "excluded package $excluded is not installed")
                }
            }
        }

        return builder.establish()
    }

    /**
     * Adds the allow list, with two guards.
     *
     * The self-exclusion is unconditional: even a config file that names Vane must not put
     * Vane inside its own tunnel. And an empty allow list after that filter falls back to
     * excluding only Vane, because `addAllowedApplication` with nothing added would mean
     * "everything goes through the tunnel" - the opposite of what an allow list asks for,
     * and a surprise nobody would find until they checked a routing table.
     */
    private fun applyIncludeList(builder: Builder, apps: List<String>) {
        val allowed = apps.filter { !it.equals(packageName, ignoreCase = true) }
        if (allowed.isEmpty()) {
            Log.w(Tag, "the allow list is empty, so every app except Vane goes through the tunnel")
            excludeSelf(builder)
            return
        }
        var added = 0
        for (name in allowed) {
            try {
                builder.addAllowedApplication(name)
                added += 1
            } catch (error: PackageManager.NameNotFoundException) {
                // Uninstalled since the list was saved. Nothing to route.
                Log.i(Tag, "allowed package $name is not installed")
            }
        }
        if (added == 0) {
            // All configured packages were uninstalled; calling excludeSelf prevents
            // Android from routing Vane's own traffic back into its own TUN.
            Log.w(Tag, "no allowed packages installed; falling back to self-exclusion")
            excludeSelf(builder)
        }
    }

    /** Keeps Vane's own traffic out of the tunnel. Non-negotiable, hence one place. */
    private fun excludeSelf(builder: Builder) {
        try {
            builder.addDisallowedApplication(packageName)
        } catch (error: PackageManager.NameNotFoundException) {
            // Cannot happen for our own package, and refusing to start over it would be
            // worse than continuing without the exclusion.
            Log.w(Tag, "cannot exclude $packageName from the tunnel", error)
        }
    }

    /** Rebuilds the tunnel in place so a saved split-tunnel list takes effect. */
    private fun rebuildTunnelInternal() {
        val gen = vpnGen.get()
        if (destroyed || !NativeBridge.nativeIsVpnRunning()) {
            // Nothing to rebuild. The next start reads the new list anyway.
            Log.i(Tag, "no tunnel to rebuild")
            return
        }
        Log.i(Tag, "rebuilding the tunnel for a split-tunnel change")

        // Stop only the TUN side. The core keeps running, so the bearer token, the event
        // stream and every WebSocket subscriber survive - which is what keeps the page
        // from blinking back to a disconnected screen for an edit to an app list.
        try {
            NativeBridge.nativeStopVpn()
        } catch (error: Throwable) {
            failStart(gen, "the engine refused to release the tunnel: ${error.message}")
            return
        }
        if (destroyed || vpnGen.get() != gen) {
            return
        }

        if (!starting.compareAndSet(false, true)) {
            return
        }
        try {
            if (destroyed || vpnGen.get() != gen) {
                return
            }
            val descriptor = try {
                establishTunnel()
            } catch (error: Throwable) {
                failStart(gen, "cannot rebuild the tunnel: ${error.message}")
                return
            } ?: run {
                failStart(gen, "the platform refused to rebuild the tunnel")
                return
            }
            if (destroyed || vpnGen.get() != gen) {
                try {
                    descriptor.close()
                } catch (_: Throwable) {
                }
                return
            }

            val fd = descriptor.detachFd()
            try {
                NativeBridge.nativeStartVpn(fd)
            } catch (error: Throwable) {
                failStart(gen, "the engine refused the rebuilt tunnel: ${error.message}")
                return
            }
            if (destroyed || vpnGen.get() != gen) {
                try {
                    NativeBridge.nativeStopVpn()
                } catch (_: Throwable) {
                }
                return
            }
            tunnelActive = true
            publishNetworks()
            syncTile(this)
            Log.i(Tag, "the tunnel is up again")
        } finally {
            starting.set(false)
        }
    }

    /**
     * The split-tunnel settings, from `<dataDir>/data/local.json`.
     *
     * Read here rather than shared through the Go core because the builder needs the list
     * before the tunnel exists. A missing or malformed file means exclude-everything-off,
     * which is the safe default: every app goes through the tunnel and Vane stays outside.
     */
    private fun readSplitTunnel(): SplitTunnel {
        val file = File(File(filesDir, "data"), "local.json")
        if (!file.isFile) {
            return SplitTunnel(include = false, apps = emptyList())
        }
        return try {
            val json = JSONObject(file.readText())
            val include = json.optString("splitTunnelMode") == "include"
            val key = if (include) "includedApps" else "excludedApps"
            val array = json.optJSONArray(key) ?: return SplitTunnel(include, emptyList())
            val apps = buildList {
                for (index in 0 until array.length()) {
                    val name = array.optString(index).trim()
                    // Vane is filtered here as well as in the builder: two independent
                    // guards, because this one is what a reader of the config sees.
                    if (name.isNotEmpty() && !name.equals(packageName, ignoreCase = true)) {
                        add(name)
                    }
                }
            }
            SplitTunnel(include, apps)
        } catch (error: Throwable) {
            Log.w(Tag, "cannot read the split-tunnel list", error)
            SplitTunnel(include = false, apps = emptyList())
        }
    }

    /** One reading of the split-tunnel config. */
    private data class SplitTunnel(val include: Boolean, val apps: List<String>)

    /** Tears the tunnel and the core down, and stops the service. */
    private fun stopVpnInternal() {
        val gen = vpnGen.incrementAndGet()
        tunnelActive = false
        syncTile(this)
        postWorker {
            try {
                NativeBridge.nativeStopVpn()
            } catch (error: Throwable) {
                Log.e(Tag, "the engine did not stop cleanly", error)
            }
            if (vpnGen.get() == gen) {
                tunnelActive = false
                syncTile(this)
            }
            mainHandler.post {
                if (!destroyed && vpnGen.get() == gen) {
                    stopForegroundCompat()
                    stopSelf()
                }
            }
        }
    }

    private fun failStart(gen: Long, reason: String) {
        Log.e(Tag, reason)
        if (vpnGen.get() != gen) {
            return
        }
        tunnelActive = false
        syncTile(this)
        // Record the failure in the core so the snapshot stops claiming a takeover over a
        // tunnel that never came up, and so the reason is observable. Without this the
        // stored flag stayed true and the switch had nothing to fall back to.
        try {
            NativeBridge.nativeMarkVpnStopped(reason)
        } catch (error: Throwable) {
            Log.w(Tag, "could not record the start failure", error)
        }
        mainHandler.post {
            if (!destroyed && vpnGen.get() == gen) {
                stopForegroundCompat()
                stopSelf()
            }
        }
    }

    // --- Networks --------------------------------------------------------------

    /**
     * Follows the platform's networks.
     *
     * Two jobs. First, `setUnderlyingNetworks`: the tunnel has to know which network it is
     * riding on, or the engine's own sockets bind to nothing and fail. Second, the resolver
     * list: a phone that moves from Wi-Fi to cellular changes DNS servers, and the engine
     * has to be told or its queries go to an address that is no longer reachable.
     *
     * `NET_CAPABILITY_NOT_VPN` is in the request so the callback never reports Vane's own
     * tunnel as an underlying network - which would be a loop mihomo cannot detect.
     */
    private fun registerNetworkCallback() {
        val request = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()

        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                val caps = runCatching { connectivity.getNetworkCapabilities(network) }.getOrNull()
                if (caps != null) {
                    synchronized(underlying) { networkCaps[network] = caps }
                }
                postWorker { publishNetworks() }
            }

            override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
                val caps = runCatching { connectivity.getNetworkCapabilities(network) }.getOrNull()
                synchronized(underlying) {
                    underlying[network] = linkProperties
                    if (caps != null) networkCaps[network] = caps
                }
                postWorker {
                    publishNetworks()
                    pushResolvers(currentDns())
                }
            }

            override fun onCapabilitiesChanged(
                network: Network,
                networkCapabilities: NetworkCapabilities,
            ) {
                synchronized(underlying) { networkCaps[network] = networkCapabilities }
                postWorker {
                    publishNetworks()
                    pushResolvers(currentDns())
                }
            }

            override fun onLost(network: Network) {
                synchronized(underlying) {
                    underlying.remove(network)
                    networkCaps.remove(network)
                }
                postWorker {
                    publishNetworks()
                    pushResolvers(currentDns())
                }
            }
        }

        try {
            connectivity.registerNetworkCallback(request, callback)
            networkCallback = callback
        } catch (error: Throwable) {
            Log.e(Tag, "cannot watch the platform's networks", error)
        }
    }

    private fun unregisterNetworkCallback() {
        val callback = networkCallback ?: return
        networkCallback = null
        try {
            connectivity.unregisterNetworkCallback(callback)
        } catch (error: Throwable) {
            Log.w(Tag, "cannot stop watching the platform's networks", error)
        }
    }

    /**
     * Tells the tunnel which networks it is riding on.
     *
     * A null list is meaningful: it says there is no underlying network, and the platform
     * then keeps the tunnel's sockets off the wire rather than sending them out an
     * interface that is gone.
     */
    private fun orderedNetworks(): List<Network> {
        val rawActive = runCatching { connectivity.activeNetwork }.getOrNull()
        val activeCaps = rawActive?.let { runCatching { connectivity.getNetworkCapabilities(it) }.getOrNull() }
        // Ignore the VPN itself when ranking physical underlying networks.
        val active = if (activeCaps?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true) null else rawActive
        return synchronized(underlying) {
            val all = LinkedHashSet<Network>(underlying.keys.size + networkCaps.keys.size)
            all.addAll(underlying.keys)
            all.addAll(networkCaps.keys)
            all.filter { net ->
                networkCaps[net]?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) != true
            }.sortedWith(
                compareByDescending<Network> { net ->
                    val caps = networkCaps[net]
                    val validated = caps?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) == true
                    val isActive = net == active
                    val transportRank = when {
                        caps?.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) == true -> 4
                        caps?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true -> 3
                        caps?.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) == true -> 1
                        else -> 2
                    }
                    (if (isActive) 100 else 0) + (if (validated) 20 else 0) + transportRank
                },
            )
        }
    }

    private fun publishNetworks() {
        val networks = orderedNetworks()
        try {
            setUnderlyingNetworks(networks.takeIf { it.isNotEmpty() }?.toTypedArray())
        } catch (error: Throwable) {
            Log.w(Tag, "cannot set the underlying networks", error)
        }
    }

    /**
     * The current resolvers, comma separated and deduplicated.
     *
     * Prefers DNS servers from the highest-priority active network (e.g. Wi-Fi over
     * standby cellular) so inactive cellular resolvers do not pollute DNS lookups.
     */
    private fun currentDns(): String {
        val networks = orderedNetworks()
        val seen = LinkedHashSet<String>()
        synchronized(underlying) {
            for (network in networks) {
                val props = underlying[network] ?: continue
                for (address in props.dnsServers) {
                    if (!address.isLoopbackAddress && !address.isAnyLocalAddress) {
                        seen.add(address.hostAddress ?: continue)
                    }
                }
                if (seen.isNotEmpty()) break
            }
        }
        return seen.joinToString(",")
    }

    /** Pushes the resolver list, skipping a push that would change nothing. */
    private fun pushResolvers(dnsCsv: String) {
        // Nothing to push into before the core exists. The boot pushes the list itself
        // once it is up, so the value is not lost - only deferred.
        if (!coreReady) {
            return
        }
        if (dnsCsv == lastDns) {
            return
        }
        lastDns = dnsCsv
        try {
            NativeBridge.nativeUpdateNetworks(dnsCsv)
        } catch (error: Throwable) {
            // Degraded, not broken: the engine keeps the previous resolvers. Throwing here
            // would take down a network callback that has to keep running.
            Log.w(Tag, "cannot update the engine's resolvers", error)
        }
    }

    // --- Package resolution ----------------------------------------------------

    /**
     * Finds the app that owns a connection.
     *
     * `getConnectionOwnerUid` is the supported route: it asks the system, needs no root and
     * no privileged file, and works on every device this runs on. What it does not do is
     * resolve to a package name, so that step is ours.
     *
     * `/data/system/packages.list` is deliberately not read. It needs root, it is absent on
     * newer releases, and reading it is the thing that makes a VPN unusable on a stock
     * phone.
     */
    private fun resolveOwnerPackage(
        protocol: Int,
        srcIp: String,
        srcPort: Int,
        dstIp: String,
        dstPort: Int,
    ): String {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            return ""
        }
        return try {
            val source = InetSocketAddress(InetAddress.getByName(srcIp), srcPort)
            val destination = InetSocketAddress(InetAddress.getByName(dstIp), dstPort)
            val uid = connectivity.getConnectionOwnerUid(protocol, source, destination)
            if (uid <= 0) {
                return ""
            }
            packageManager.getPackagesForUid(uid)?.firstOrNull().orEmpty()
        } catch (error: Throwable) {
            // An unresolvable connection is not an error: it is a connection whose owner is
            // gone, or one the system will not attribute. The engine treats "" as unknown.
            ""
        }
    }

    // --- Notification ----------------------------------------------------------

    private fun createNotificationChannel() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
            return
        }
        val channel = NotificationChannel(
            NotificationChannelId,
            getString(R.string.vpn_channel_name),
            // Low: the tunnel's state is visible in the notification, but it is not an
            // alert. A VPN that chimes every reconnect is a VPN people uninstall.
            NotificationManager.IMPORTANCE_LOW,
        ).apply {
            description = getString(R.string.vpn_channel_description)
            setShowBadge(false)
        }
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(channel)
    }

    private fun buildNotification(): Notification {
        val open = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val stop = PendingIntent.getService(
            this,
            1,
            Intent(this, VaneVpnService::class.java).setAction(ACTION_STOP_VPN),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val stopAction = Notification.Action.Builder(
            null,
            getString(R.string.vpn_notification_stop),
            stop,
        ).build()
        return Notification.Builder(this, NotificationChannelId)
            .setContentTitle(getString(R.string.vpn_notification_title))
            .setContentText(getString(R.string.vpn_notification_text))
            .setSmallIcon(R.drawable.ic_vpn_notification)
            .setContentIntent(open)
            .addAction(stopAction)
            .setOngoing(true)
            .setShowWhen(false)
            .build()
    }

    private fun startForegroundCompat() {
        val notification = buildNotification()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            // Android 14 requires the type to be declared at the call, and `specialUse` is
            // the only one that fits a VPN whose work is not media, location or data sync.
            startForeground(NotificationId, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
        } else {
            startForeground(NotificationId, notification)
        }
    }

    private fun stopForegroundCompat() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.N) {
            stopForeground(STOP_FOREGROUND_REMOVE)
        } else {
            @Suppress("DEPRECATION")
            stopForeground(true)
        }
    }
}
