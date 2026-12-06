package dev.vane.vpn

import dev.vane.data.BandwidthProbeStatus
import dev.vane.data.GeneralPrefs
import dev.vane.data.Node
import dev.vane.data.Route
import dev.vane.data.Rule
import dev.vane.data.RuleAssets
import dev.vane.data.VaneSnapshot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import kotlin.io.path.createTempDirectory

class DailyFeaturesTest {

    @Test
    fun `BootPrefs defaults false and persists atomic toggles`() {
        val dir = createTempDirectory("vane-boot-prefs-").toFile()
        try {
            val flag = File(dir, "boot-autostart.flag")
            assertFalse(BootPrefs.readFlag(flag))

            BootPrefs.writeFlag(flag, true)
            assertTrue(BootPrefs.readFlag(flag))

            BootPrefs.writeFlag(flag, false)
            assertFalse(BootPrefs.readFlag(flag))
        } finally {
            dir.deleteRecursively()
        }
    }

    @Test
    fun `model defaults match Go backend expectations`() {
        assertTrue(GeneralPrefs.defaults.autoUpdateAssets)
        assertEquals(0, VaneSnapshot.empty.ruleAssets.totalCount)
        assertFalse(VaneSnapshot.empty.bandwidthProbe.running)

        val node = Node(name = "HK-01", bandwidthBps = 10_485_760, bandwidthProbing = true)
        assertEquals(10_485_760L, node.bandwidthBps)
        assertTrue(node.bandwidthProbing)

        val rule = Rule(
            id = "r1",
            text = "ads.example",
            type = "DOMAIN-SUFFIX",
            value = "ads.example",
            disabled = false,
            shadowedReason = "",
            drop = true,
        )
        assertTrue(rule.drop)

        val route = Route(
            id = "block",
            name = "拦截",
            action = "reject",
            policy = "",
            outbound = "REJECT-DROP",
            ruleCount = 1,
            nodes = emptyList(),
            currentNode = "",
            currentDelay = 0,
            failedNodes = 0,
            locked = false,
            lockEffective = false,
            lockWarning = "",
            rejectDrop = true,
        )
        assertTrue(route.rejectDrop)
        assertEquals(0, RuleAssets.empty.overrideCount)
        assertEquals(0, BandwidthProbeStatus.idle.total)
    }
}
