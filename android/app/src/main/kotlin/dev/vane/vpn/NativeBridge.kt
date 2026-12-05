package dev.vane.vpn

import android.util.Log

/**
 * The JNI surface, and the only place Kotlin names a native function.
 *
 * Everything the core needs from the platform arrives through two callbacks:
 *
 *  - [protectFd] for every socket the engine opens. A socket that is not protected is
 *    routed back into the tunnel, so the engine reads its own output: an infinite loop
 *    that takes the phone's networking down with it. The call has to answer for the
 *    descriptor it is given, and it runs on whichever of the engine's threads opened the
 *    socket.
 *
 *  - [resolvePackageName] for every connection, so a rule can send one app's traffic
 *    somewhere else. It answers with a package name, or "" for unknown.
 *
 * Both are `@JvmStatic` on purpose: the native side caches them with `GetStaticMethodID`
 * and the signatures in `jni_android.go` are written against exactly these shapes. A
 * renamed parameter is fine; a renamed function is not.
 */
object NativeBridge {
    private const val Tag = "VaneNative"

    init {
        // One library, loaded once. Loading it registers JNI_OnLoad, which is what caches
        // the class and the two callback ids above - so the callbacks must already exist,
        // which they do because this object is the one being initialised.
        System.loadLibrary("vane_bridge")
    }

    @Volatile
    private var protectCallback: ((Int) -> Boolean)? = null

    @Volatile
    private var packageResolverCallback: ((Int, String, Int, String, Int) -> String)? = null

    @Volatile
    private var protectSecretCallback: ((ByteArray) -> ByteArray?)? = null

    @Volatile
    private var unprotectSecretCallback: ((ByteArray) -> ByteArray?)? = null

    /**
     * Installs the platform callbacks.
     *
     * Called before [nativeInit], on the service's own thread. Passing null clears them,
     * which is what teardown does: a callback that outlives its service would call into a
     * VpnService that has already been closed.
     */
    fun setCallbacks(
        protect: ((Int) -> Boolean)?,
        resolvePackage: ((Int, String, Int, String, Int) -> String)?,
    ) {
        protectCallback = protect
        packageResolverCallback = resolvePackage
    }

    /**
     * Installs the secret storage callbacks.
     *
     * Separate from [setCallbacks] because they answer a different question and fail
     * differently: a socket hook that is missing breaks the tunnel loudly, while a secret
     * box that is missing only means sync cannot store a password. Keeping them apart lets
     * the service report which one is absent.
     *
     * The core calls these while the VPN is running and while it is not: a sync can be
     * configured before the user ever grants VPN permission.
     */
    fun setSecretCallbacks(
        protect: ((ByteArray) -> ByteArray?)?,
        unprotect: ((ByteArray) -> ByteArray?)?,
    ) {
        protectSecretCallback = protect
        unprotectSecretCallback = unprotect
    }

    /**
     * Seals a secret with the device key.
     *
     * Called from the core's goroutine through JNI, so an exception here would become a
     * pending JNI exception nothing clears. A failure is reported as null, which the Go
     * side turns into "sync cannot store this" - a visible refusal rather than an
     * undefined state.
     */
    @JvmStatic
    fun protectSecret(plain: ByteArray): ByteArray? {
        val callback = protectSecretCallback ?: return null
        return try {
            callback(plain)
        } catch (error: Throwable) {
            Log.w(Tag, "protectSecret(${plain.size} bytes) failed", error)
            null
        }
    }

    /**
     * Opens a sealed secret.
     *
     * Null means "nothing readable", which covers a wrong key, a truncated file and a
     * re-installed app. The core reports the same thing for all three: no stored password.
     */
    @JvmStatic
    fun unprotectSecret(cipher: ByteArray): ByteArray? {
        val callback = unprotectSecretCallback ?: return null
        return try {
            callback(cipher)
        } catch (error: Throwable) {
            Log.w(Tag, "unprotectSecret(${cipher.size} bytes) failed", error)
            null
        }
    }

    /**
     * Keeps a socket out of the tunnel.
     *
     * Called from the engine, on the engine's thread. An exception here would propagate
     * into Go as a pending JNI exception that nothing clears, so the failure is swallowed
     * and reported as `false`: the engine then closes the socket and the connection fails,
     * which is a visible error rather than an undefined one.
     */
    @JvmStatic
    fun protectFd(fd: Int): Boolean {
        val callback = protectCallback ?: return false
        return try {
            callback(fd)
        } catch (error: Throwable) {
            Log.w(Tag, "protectFd($fd) failed", error)
            false
        }
    }

    /**
     * Maps a connection to the app that owns it.
     *
     * The protocol is the IANA number the engine passes (6 for TCP, 17 for UDP); the
     * addresses are dotted or colon-separated text because that is what crosses JNI
     * without a second encoding.
     */
    @JvmStatic
    fun resolvePackageName(
        protocol: Int,
        srcIp: String,
        srcPort: Int,
        dstIp: String,
        dstPort: Int,
    ): String {
        val callback = packageResolverCallback ?: return ""
        return try {
            callback(protocol, srcIp, srcPort, dstIp, dstPort)
        } catch (error: Throwable) {
            Log.w(Tag, "resolvePackageName($protocol) failed", error)
            ""
        }
    }

    // --- The bridge itself ---------------------------------------------------------
    //
    // These names match `Java_dev_vane_vpn_NativeBridge_*` in cmd/android-bridge/jni_android.go
    // one for one. A mismatch is not a compile error on either side: the JVM reports
    // UnsatisfiedLinkError at the first call, which is why the CI cross-checks the two
    // lists.

    /**
     * Opens the store, starts the core and serves the local API.
     *
     * Blocking by design: the controller has to bind before the endpoint means anything,
     * and a caller that got an answer before that would immediately ask a port that is not
     * listening yet. It is called on the service's worker thread, never on the main one.
     *
     * @param dataDir where the store, runtime.json and the engine's work directory live.
     * @param assetsDir the rule data, already extracted from the APK.
     */
    @JvmStatic
    external fun nativeInit(dataDir: String, assetsDir: String)

    /**
     * Starts the tunnel on an already-open descriptor.
     *
     * Ownership passes to the engine on success. On failure the bridge closes it, because
     * a descriptor left open keeps the interface up with no reader.
     */
    @JvmStatic
    external fun nativeStartVpn(tunFd: Int)

    /** Stops the tunnel, keeping the API and the token alive. */
    @JvmStatic
    external fun nativeStopVpn()

    /**
     * Records that the tunnel is not running, without needing a descriptor.
     *
     * Called by the service when establish() returns null, a rebuild fails, or the VPN is
     * revoked: those paths never reach [nativeStopVpn], yet the stored takeover flag is
     * what the switch reads. Clearing it here is what lets the switch fall back to off and
     * keeps the snapshot honest. The reason is kept for [nativeLastError].
     */
    @JvmStatic
    external fun nativeMarkVpnStopped(reason: String)

    /**
     * Pushes the platform's resolvers into the engine.
     *
     * Called on every network change. A comma separated list, possibly empty: an empty
     * list is a real answer - a network with no resolvers - and is passed through rather
     * than skipped.
     */
    @JvmStatic
    external fun nativeUpdateNetworks(dnsCsv: String)

    /** Local API host:port, or "" before [nativeInit] succeeds. */
    @JvmStatic
    external fun nativeApiEndpoint(): String

    /** Bearer token for that API, or "". */
    @JvmStatic
    external fun nativeApiToken(): String

    /** Whether a descriptor is in use. */
    @JvmStatic
    external fun nativeIsVpnRunning(): Boolean

    /** Why the last operation failed, or "". */
    @JvmStatic
    external fun nativeLastError(): String

    /** The resolvers the platform last reported, comma separated. */
    @JvmStatic
    external fun nativeUnderlyingDns(): String

    /** Stops the engine and the API. Safe to call twice. */
    @JvmStatic
    external fun nativeShutdown()
}
