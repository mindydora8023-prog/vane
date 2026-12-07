package dev.vane.state

// The rules that fix the two Phase 3B bugs, tested without Android.
//
// Both are about *not* doing something, which is the kind of behaviour that silently
// regresses: an empty scan must not claim to be loaded, and a dead binding must not be
// left bound. Every case below is one the device reproduced.

import dev.vane.data.InstalledApp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class VaneRecoveryTest {

    // --- the empty-scan latch --------------------------------------------------

    @Test
    fun `an empty scan is not a loaded list`() {
        val outcome = reduceAppScan(emptyList())

        assertEquals(emptyList<InstalledApp>(), outcome.apps)
        assertFalse("an empty result must not latch loaded", outcome.loaded)
        assertFalse(outcome.loading)
    }

    @Test
    fun `a non-empty scan is a loaded list`() {
        val apps = listOf(InstalledApp("com.example.one", "One", false))

        val outcome = reduceAppScan(apps)

        assertEquals(apps, outcome.apps)
        assertTrue(outcome.loaded)
        assertFalse(outcome.loading)
    }

    // --- when to rescan on resume ---------------------------------------------

    @Test
    fun `resume rescans only the empty settings list`() {
        assertTrue(
            "the settings page with nothing loaded must rescan",
            shouldRescanAppsOnResume(VaneTab.Settings, installedAppsEmpty = true, loading = false),
        )
        assertFalse(
            "another page must not trigger the scan",
            shouldRescanAppsOnResume(VaneTab.Dashboard, installedAppsEmpty = true, loading = false),
        )
        assertFalse(
            "a loaded list must not be rescanned on every resume",
            shouldRescanAppsOnResume(VaneTab.Settings, installedAppsEmpty = false, loading = false),
        )
        assertFalse(
            "a scan already in flight must not be doubled",
            shouldRescanAppsOnResume(VaneTab.Settings, installedAppsEmpty = true, loading = true),
        )
    }

    // --- the backoff schedule --------------------------------------------------

    @Test
    fun `the backoff grows, caps, and then stops`() {
        val backoff = RebindBackoff(delaysMs = listOf(10L, 20L, 40L), maxAttempts = 5)

        assertEquals(10L, backoff.nextDelayMs())
        assertEquals(20L, backoff.nextDelayMs())
        assertEquals(40L, backoff.nextDelayMs())
        assertEquals("the last delay is reused at the cap", 40L, backoff.nextDelayMs())
        assertEquals(40L, backoff.nextDelayMs())
        assertNull("the budget is spent", backoff.nextDelayMs())
        assertTrue(backoff.exhausted)
        assertEquals(5, backoff.attempted)
    }

    @Test
    fun `reset restores the whole budget`() {
        val backoff = RebindBackoff(delaysMs = listOf(10L), maxAttempts = 2)
        backoff.nextDelayMs()
        backoff.nextDelayMs()
        assertTrue(backoff.exhausted)

        backoff.reset()

        assertFalse(backoff.exhausted)
        assertEquals(0, backoff.attempted)
        assertEquals(10L, backoff.nextDelayMs())
    }

    // --- the binding coordinator ----------------------------------------------

    /**
     * A coordinator over a fake service.
     *
     * `delayFn` records the wait and returns immediately, so the retry loop reaches a
     * decision synchronously: the schedule is what is under test, not the passage of time.
     */
    private class Harness(
        scope: CoroutineScope,
        maxAttempts: Int = 4,
        private var bindsSucceed: Int = 10,
        var connectedResult: Boolean = true,
        delayFn: suspend (Long) -> Unit = { },
    ) {
        val log = mutableListOf<String>()
        var bindCount = 0
        var unbindCount = 0
        var lostCount = 0
        var connectedActions = 0

        /** How many times the connect action has run, and what it should answer each time. */
        var connectResults: MutableList<Boolean> = mutableListOf()

        val coordinator = CoreBindingCoordinator(
            scope = scope,
            backoff = RebindBackoff(delaysMs = listOf(1L), maxAttempts = maxAttempts),
            bind = {
                bindCount += 1
                log += "bind"
                if (bindsSucceed > 0) {
                    bindsSucceed -= 1
                    true
                } else {
                    false
                }
            },
            unbind = {
                unbindCount += 1
                log += "unbind"
            },
            onLost = {
                lostCount += 1
                log += "lost"
            },
            onConnectedAction = {
                connectedActions += 1
                log += "connected"
                connectResults.removeFirstOrNull() ?: connectedResult
            },
            delayFn = delayFn,
        )
    }

    @Test
    fun `a disconnect unbinds, retries, and reconnects`() = runTest {
        val harness = Harness(this)
        harness.coordinator.start()
        assertTrue(harness.coordinator.bound)

        harness.coordinator.onServiceConnected()
        advanceUntilIdle()
        assertEquals("the core was reached once", 1, harness.connectedActions)

        harness.coordinator.onServiceDisconnected()
        advanceUntilIdle()

        assertEquals("losing the core is reported once", 1, harness.lostCount)
        assertEquals("the dead binding is released", 1, harness.unbindCount)
        assertEquals("and exactly one new one is requested", 2, harness.bindCount)
        assertTrue("the new request is outstanding", harness.coordinator.bound)
        assertFalse("but the core is not reachable until it answers", harness.coordinator.connected)

        harness.coordinator.onServiceConnected()
        advanceUntilIdle()
        assertTrue(harness.coordinator.connected)
        assertEquals("the client was rebuilt on the new binder", 2, harness.connectedActions)
    }

    @Test
    fun `binding died is handled like a disconnect`() = runTest {
        val harness = Harness(this)
        harness.coordinator.start()
        harness.coordinator.onServiceConnected()
        advanceUntilIdle()

        harness.coordinator.onBindingDied()
        advanceUntilIdle()

        assertEquals("losing the binder is reported once", 1, harness.lostCount)
        assertEquals("a dead binding is unbound", 1, harness.unbindCount)
        assertEquals("and re-bound once", 2, harness.bindCount)
    }

    @Test
    fun `the pair of callbacks is one rebind, not two`() = runTest {
        val harness = Harness(this)
        harness.coordinator.start()
        harness.coordinator.onServiceConnected()
        advanceUntilIdle()
        val bindsBefore = harness.bindCount

        // Android may deliver both for the same dead process.
        harness.coordinator.onServiceDisconnected()
        harness.coordinator.onBindingDied()
        advanceUntilIdle()

        assertEquals("the loss is reported once", 1, harness.lostCount)
        assertEquals("one dead binding is unbound once", 1, harness.unbindCount)
        assertEquals("and re-bound once", bindsBefore + 1, harness.bindCount)
    }

    @Test
    fun `a foreground transition retries after the budget ran out`() = runTest {
        // Every bind fails, so the loop spends its budget and gives up.
        val harness = Harness(this, maxAttempts = 2, bindsSucceed = 0)
        harness.coordinator.start()
        assertFalse(harness.coordinator.bound)

        harness.coordinator.onServiceDisconnected()
        advanceUntilIdle()
        assertEquals("start plus two attempts", 3, harness.bindCount)

        harness.coordinator.onForeground()
        advanceUntilIdle()

        assertEquals(
            "coming back to the foreground is the user asking again",
            5,
            harness.bindCount,
        )
    }

    @Test
    fun `close stops a pending retry`() = runTest {
        val harness = Harness(
            this,
            maxAttempts = 100,
            bindsSucceed = 0,
            delayFn = { delay(it) },
        )
        harness.coordinator.start()
        harness.coordinator.onServiceDisconnected()
        // The loop is now parked inside its first wait.
        runCurrent()
        assertEquals("no rebind has happened yet", 1, harness.bindCount)

        harness.coordinator.close()
        advanceUntilIdle()

        assertEquals("no bind happens after close", 1, harness.bindCount)
        assertFalse(harness.coordinator.bound)
    }

    @Test
    fun `a bound binder whose core is not ready retries without unbinding`() = runTest {
        val harness = Harness(this, maxAttempts = 3)
        // The first connect runs before the core has an endpoint; the second succeeds.
        harness.connectResults = mutableListOf(false, true)

        harness.coordinator.start()
        harness.coordinator.onServiceConnected()
        advanceUntilIdle()

        assertEquals("the action ran twice", 2, harness.connectedActions)
        assertTrue("and the core was reached on the second try", harness.coordinator.connected)
        assertEquals(
            "the live binding is never torn down because the core was still booting",
            0,
            harness.unbindCount,
        )
        assertEquals("nor is a second bind requested", 1, harness.bindCount)
    }
}
