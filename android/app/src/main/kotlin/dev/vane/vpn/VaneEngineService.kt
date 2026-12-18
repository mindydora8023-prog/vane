package dev.vane.vpn

import android.app.Service
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.IBinder
import android.os.ParcelFileDescriptor
import android.os.RemoteCallbackList
import android.util.Log
import dev.vane.BuildConfig
import dev.vane.core.vane.PlatformBridge
import dev.vane.core.vane.Vane
import dev.vane.data.RpcEnvelope
import go.Seq
import java.io.File
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.NetworkInterface
import java.util.concurrent.Callable
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicInteger

/**
 * Restartable `:engine` process hosting the full Vane control core and the
 * proxy-only sing-box engine. It never opens a TUN: the resident `:vpn` guard
 * owns VpnService/TUN and forwards only proxy-intended flows to this process's
 * private loopback mixed inbound. If this process dies, those flows fail at
 * the guard's SOCKS outbound while direct-classified flows keep working.
 */
class VaneEngineService : Service() {

    private val secretBox = KeystoreSecretBox()
    private val uidPackageCache = ConcurrentHashMap<Int, String>()
    private val lifecycleExecutor = Executors.newSingleThreadExecutor { r ->
        Thread(r, "vane-engine-lifecycle").apply { isDaemon = true }
    }
    private val activeListenerCount = AtomicInteger(0)
    @Volatile
    private var currentPhysicalNetwork: Network? = null
    private var networkCallbackRegistered = false

    private val callbacks = object : RemoteCallbackList<IVaneEventListener>() {
        override fun onCallbackDied(callback: IVaneEventListener?) {
            super.onCallbackDied(callback)
            syncListenerCount()
        }
    }

    private val physicalNetworkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            refreshPhysicalNetwork(network)
        }

        override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
            if (!caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) {
                refreshPhysicalNetwork(network)
            }
        }

        override fun onLost(network: Network) {
            if (currentPhysicalNetwork == network) {
                currentPhysicalNetwork = null
            }
            refreshPhysicalNetwork(null)
        }
    }

    private fun usablePhysicalNetwork(cm: ConnectivityManager, network: Network): Boolean {
        val caps = cm.getNetworkCapabilities(network) ?: return false
        if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)) return false
        if (!caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)) return false
        val lp = cm.getLinkProperties(network) ?: return false
        return !lp.interfaceName.isNullOrBlank()
    }

    private fun findPhysicalNetwork(cm: ConnectivityManager): Network? {
        val candidates = buildList {
            cm.activeNetwork?.let { add(it) }
            addAll(cm.allNetworks)
        }.distinct().sortedByDescending { net ->
            cm.getNetworkCapabilities(net)
                ?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) == true
        }
        return candidates.firstOrNull { usablePhysicalNetwork(cm, it) }
    }

    private fun refreshPhysicalNetwork(preferred: Network?) {
        val cm = getSystemService(ConnectivityManager::class.java) ?: return
        val chosen = when {
            preferred != null && usablePhysicalNetwork(cm, preferred) -> preferred
            else -> findPhysicalNetwork(cm)
        } ?: return
        currentPhysicalNetwork = chosen
        // Keep the engine's own control-plane sockets (subscription refresh,
        // WebDAV sync, Java DNS) on the physical network while the guard owns
        // the UID-wide VPN route.
        runCatching { cm.bindProcessToNetwork(chosen) }
        val caps = cm.getNetworkCapabilities(chosen) ?: return
        val lp = cm.getLinkProperties(chosen) ?: return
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
        runCatching { Vane.updateDefaultInterface(ifSpec, ifIndex, isExpensive, isConstrained) }
    }

    private fun protectSocketInternal(fd: Int) {
        var physical = currentPhysicalNetwork
        if (physical == null) {
            refreshPhysicalNetwork(null)
            physical = currentPhysicalNetwork
        }
        val network = physical ?: throw IllegalStateException("engine: no physical network available for socket protection")
        val pfd = ParcelFileDescriptor.fromFd(fd)
        try {
            network.bindSocket(pfd.fileDescriptor)
        } finally {
            // fromFd takes ownership of the Go socket fd; detach releases it
            // back to Go without closing the descriptor.
            runCatching { pfd.detachFd() }
        }
    }

    private val platformBridge = object : PlatformBridge {
        override fun protectSocket(fd: Int) {
            protectSocketInternal(fd)
        }

        override fun openTun(optionsJSON: String): Int {
            throw IllegalStateException("engine process must never open TUN")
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
            fanOutEvent(eventType.orEmpty(), payloadJSON.orEmpty())
        }

        override fun writeLog(message: String?) {
            if (BuildConfig.DEBUG && !message.isNullOrBlank()) {
                Log.d(TAG, message.trim())
            }
        }
    }

    private val binder = object : IVaneEngineService.Stub() {
        override fun getSnapshotJson(): String {
            return runCatching {
                ensureCoreStandbyReadyOnLifecycle()
                Vane.snapshotJSON(false)
            }.onFailure { e ->
                Log.e(TAG, "getSnapshotJson failed", e)
            }.getOrElse { "{}" }
        }

        override fun getTickJson(): String {
            if (!Vane.isRunning()) return "{}"
            return runCatching { Vane.tickJSON() }.getOrElse { "{}" }
        }

        override fun invokeJson(method: String?, payloadJson: String?): String {
            val m = method?.trim().orEmpty()
            val p = payloadJson?.trim().orEmpty().ifEmpty { "{}" }
            return try {
                ensureCoreStandbyReadyOnLifecycle()
                val result = Vane.invokeJSON(m, p)
                RpcEnvelope.success(result).toJson()
            } catch (e: Exception) {
                RpcEnvelope.failure(e.message ?: "调用 $m 失败").toJson()
            }
        }

        override fun rebuildTunnel(): String {
            return try {
                ensureCoreStandbyReadyOnLifecycle()
                val out = Vane.invokeJSON("rebuildTunnel", "{}")
                RpcEnvelope.success(out).toJson()
            } catch (e: Exception) {
                RpcEnvelope.failure(e.message ?: "重建隧道失败").toJson()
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
        registerPhysicalNetworkMonitor()
        refreshPhysicalNetwork(null)
    }

    override fun onBind(intent: Intent?): IBinder {
        lifecycleExecutor.execute {
            runCatching { ensureCoreStandbyReady() }.onFailure { e ->
                Log.e(TAG, "engine standby init failed", e)
            }
        }
        return binder
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        lifecycleExecutor.execute {
            runCatching { ensureCoreStandbyReady() }.onFailure { e ->
                Log.e(TAG, "engine start init failed", e)
            }
        }
        return START_STICKY
    }

    override fun onDestroy() {
        unregisterPhysicalNetworkMonitor()
        callbacks.kill()
        activeListenerCount.set(0)
        Vane.setTickForwarding(false)
        runCatching { Vane.stopService() }
        lifecycleExecutor.shutdownNow()
        super.onDestroy()
    }

    private fun ensureCoreStandbyReady() {
        if (Vane.isRunning()) return
        val assetsRoot = AssetSync.syncIfNeeded(applicationContext)
        val dataDir = File(filesDir, "core").apply { mkdirs() }
        val coreYaml = File(dataDir, "vane.yaml")
        val rootSeedYaml = File(filesDir, "vane.yaml")
        if (!coreYaml.exists() && rootSeedYaml.isFile && rootSeedYaml.length() > 0L) {
            runCatching { rootSeedYaml.copyTo(coreYaml, overwrite = false) }
        }
        Vane.startEngineStandbyService(
            dataDir.absolutePath,
            assetsRoot.absolutePath,
            BuildConfig.VANE_DEV_PROFILE,
            0,
            platformBridge,
        )
        refreshPhysicalNetwork(null)
    }

    private fun ensureCoreStandbyReadyOnLifecycle() {
        if (Vane.isRunning()) return
        lifecycleExecutor.submit(Callable { ensureCoreStandbyReady() }).get()
    }

    private fun syncListenerCount() {
        val count = callbacks.registeredCallbackCount
        activeListenerCount.set(count)
        runCatching { Vane.setTickForwarding(count > 0) }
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

    companion object {
        private const val TAG = "VaneEngineService"
    }
}
