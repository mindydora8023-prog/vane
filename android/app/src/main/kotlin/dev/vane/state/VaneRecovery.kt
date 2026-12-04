package dev.vane.state

// The two recovery rules of Phase 3B, kept out of Android so they can be tested.
//
// Both bugs this file fixes were invisible to the compiler and to CI:
//
//  * A scan that returned nothing still marked the list "loaded", so the first scan -
//    which on HyperOS runs before its own permission prompt has been answered - froze an
//    empty list for the life of the process. The fix is a rule, not a flag: empty means
//    "not loaded yet".
//
//  * A dead `:vpn` process left the UI bound to a dead binder forever. `onBindingDied` is
//    the callback newer Android versions send when the remote process is gone completely
//    (as opposed to a graceful disconnect), and handling only `onServiceDisconnected`
//    misses it. The fix is a bounded, resettable backoff with one owner of the retry.

import dev.vane.data.InstalledApp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** What one scan should do to the UI state. */
data class AppScanOutcome(
    val apps: List<InstalledApp>,
    val loaded: Boolean,
    val loading: Boolean,
)

/**
 * Reduces a scan to the state change it justifies.
 *
 * An empty result is not "loaded": on a device that gates package visibility behind a
 * prompt, the first call legitimately returns nothing, and latching that answer is what
 * made the settings page keep saying "没有匹配的应用" after the user had granted access.
 */
fun reduceAppScan(scanned: List<InstalledApp>): AppScanOutcome =
    AppScanOutcome(apps = scanned, loaded = scanned.isNotEmpty(), loading = false)

/**
 * Whether coming back to the foreground should re-run the scan.
 *
 * Only the page that shows the list, only when it has nothing, and never while a scan is
 * already in flight - so a user who grants the permission and returns sees the list fill
 * itself in instead of having to restart the app.
 */
fun shouldRescanAppsOnResume(tab: VaneTab, installedAppsEmpty: Boolean, loading: Boolean): Boolean =
    tab == VaneTab.Settings && installedAppsEmpty && !loading

/**
 * The delay schedule for re-binding a dead core.
 *
 * Bounded on purpose. An unbounded retry loop against a service that cannot start is a
 * battery drain that never surfaces as an error; after [maxAttempts] the UI stops trying
 * and waits for the user - a foreground transition resets it, because that is a person
 * asking again.
 */
class RebindBackoff(
    private val delaysMs: List<Long> = listOf(500L, 1_000L, 2_000L, 4_000L, 5_000L),
    private val maxAttempts: Int = 8,
) {
    private var attempts = 0

    /** The delay before the next attempt, or null when the budget is spent. */
    fun nextDelayMs(): Long? {
        if (attempts >= maxAttempts) return null
        val index = attempts.coerceAtMost(delaysMs.lastIndex)
        attempts += 1
        return delaysMs[index]
    }

    /** Forgets the failures, for a foreground transition. */
    fun reset() {
        attempts = 0
    }

    /** How many attempts have been made since the last reset. For tests and logging. */
    val attempted: Int get() = attempts

    /** Whether another attempt would still be allowed. */
    val exhausted: Boolean get() = attempts >= maxAttempts
}

/**
 * Owns the bind/rebind state of the control connection.
 *
 * One object rather than callbacks scattered through the view model, because the failure
 * modes interact: `onBindingDied` can arrive right after `onServiceDisconnected`, a rebind
 * can be in flight when the service connects again, and a foreground transition must be
 * able to reset the schedule without starting a second loop. Every one of those is a
 * state transition here, and every one has a test.
 *
 * [onConnectedAction] reports whether the core was usable. A binder can connect before the
 * core has an endpoint - a cold boot - and answering "connected" then would latch a UI
 * that says it is bound while every call fails. Returning false schedules another attempt.
 */
class CoreBindingCoordinator(
    private val scope: CoroutineScope,
    private val backoff: RebindBackoff = RebindBackoff(),
    private val bind: () -> Boolean,
    private val unbind: () -> Unit,
    private val onLost: () -> Unit,
    private val onConnectedAction: suspend () -> Boolean,
    private val delayFn: suspend (Long) -> Unit = { delay(it) },
) {
    var bound: Boolean = false
        private set
    var connected: Boolean = false
        private set
    private var closed = false
    private var rebindJob: Job? = null

    /** Binds for the first time. Idempotent. */
    fun start() {
        if (closed || bound) return
        bound = bind()
    }

    /** The binder arrived: stop retrying and rebuild everything that depends on it. */
    fun onServiceConnected() {
        rebindJob?.cancel()
        rebindJob = null
        backoff.reset()
        bound = true
        connected = true
        scope.launch {
            if (!onConnectedAction()) {
                // Bound, but the core has no endpoint yet. Retry without unbinding: the
                // service is alive, so unbinding would only tear down a working binding.
                connected = false
                scheduleRebind(unbindFirst = false)
            }
        }
    }

    /** A graceful disconnect: the service went away but the process may live on. */
    fun onServiceDisconnected() {
        loseBinding()
    }

    /**
     * The remote process died completely.
     *
     * Newer Android versions send this instead of - or in addition to -
     * `onServiceDisconnected`. Handling both through one path is what makes the recovery
     * version-independent, and [scheduleRebind]'s in-flight guard deduplicates the pair.
     */
    fun onBindingDied() {
        loseBinding()
    }

    private fun loseBinding() {
        if (closed) return
        val wasConnected = connected
        connected = false
        bound = false
        if (wasConnected || rebindJob == null) onLost()
        scheduleRebind(unbindFirst = true)
    }

    /** The user is looking again: give the retry a fresh budget. */
    fun onForeground() {
        if (closed || connected) return
        backoff.reset()
        if (rebindJob?.isActive != true) scheduleRebind(unbindFirst = bound)
    }

    /** Stops everything, for `onCleared`. */
    fun close() {
        closed = true
        rebindJob?.cancel()
        rebindJob = null
        if (bound) {
            bound = false
            unbind()
        }
    }

    /**
     * The one retry loop.
     *
     * [unbindFirst] releases a binding that is known dead before asking for a new one; a
     * second bind without an unbind leaks the old connection and, on some versions, keeps
     * delivering the dead binder's callbacks.
     */
    private fun scheduleRebind(unbindFirst: Boolean) {
        if (closed) return
        if (rebindJob?.isActive == true) {
            if (unbindFirst && bound) {
                bound = false
                unbind()
            }
            return
        }
        if (unbindFirst && bound) {
            bound = false
            unbind()
        }
        rebindJob = scope.launch {
            while (!connected && !closed) {
                val wait = backoff.nextDelayMs() ?: break
                delayFn(wait)
                if (closed) break
                if (bound) {
                    bound = false
                    unbind()
                }
                bound = bind()
            }
            rebindJob = null
        }
    }
}
