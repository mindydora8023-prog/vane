package dev.vane.ui.theme

import androidx.compose.ui.unit.dp
import dev.vane.data.Provider
import dev.vane.data.Tailnet
import dev.vane.data.TailnetStatus
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class VaneFormatAndFoldTest {

    @Test
    fun `foldLayoutMode maps Xiaomi 18 Fold postures accurately`() {
        assertEquals(FoldLayoutMode.CompactPortrait, foldLayoutMode(425.dp, 623.dp))
        assertEquals(FoldLayoutMode.ExpandedLandscape, foldLayoutMode(860.dp, 608.dp))
        assertEquals(FoldLayoutMode.ExpandedPortrait, foldLayoutMode(608.dp, 860.dp))
        // Boundary checks around 560dp / 680dp.
        assertEquals(FoldLayoutMode.CompactPortrait, foldLayoutMode(559.dp, 800.dp))
        assertEquals(FoldLayoutMode.ExpandedPortrait, foldLayoutMode(680.dp, 900.dp))
    }

    @Test
    fun `formatMaskedHost hides subscription paths and secret query tokens`() {
        assertEquals(
            "sub.example.com",
            formatMaskedHost("https://sub.example.com/api/v1/client/subscribe?token=super-secret-123"),
        )
        assertEquals("example.org", formatMaskedHost("http://example.org:8443/sub/clash.yaml"))
        assertEquals("", formatMaskedHost("   "))
    }

    @Test
    fun `cleanNodeDisplayName removes emoji flags and internal dedup hash suffixes`() {
        assertEquals("香港 IEPL 01", cleanNodeDisplayName("🇭🇰 香港 IEPL 01 · a1b2c3"))
        assertEquals("Tokyo-02", cleanNodeDisplayName("🇯🇵 | Tokyo-02"))
        assertEquals("SG-Direct", cleanNodeDisplayName("SG-Direct"))
    }

    @Test
    fun `resolveCountryCode prefers measured exit, normalizes UK to GB, and falls back to name`() {
        assertEquals("JP", resolveCountryCode("🇭🇰 Hong Kong 01", exitCountry = "jp"))
        assertEquals("GB", resolveCountryCode("London 01", exitCountry = "UK"))
        assertEquals("HK", resolveCountryCode("🇭🇰 HK-IEPL-01"))
        assertEquals("US", resolveCountryCode("美国 洛杉矶 GIA"))
        assertEquals("", resolveCountryCode("Unknown Relay 99"))
    }

    @Test
    fun `format helpers render bytes, rates, durations, relative time, and middle truncation`() {
        assertEquals("0 B", formatBytes(-10))
        assertEquals("1.0 KB", formatBytes(1024))
        assertEquals("2.00 GB", formatBytes(2L * 1024 * 1024 * 1024))
        assertEquals("1.0 KB/s", formatRate(1024))
        assertEquals("—", formatDelay(0))
        assertEquals("45 ms", formatDelay(45))
        assertEquals("850ms", formatDurationMs(850))
        assertEquals("1.5s", formatDurationMs(1500))
        assertEquals("2m5s", formatDurationMs(125_000))

        val now = 1_700_000_000_000L
        assertEquals("—", formatRelativeTime(0, now))
        assertEquals("刚刚", formatRelativeTime(now - 3_000L, now))
        assertEquals("5 分钟前", formatRelativeTime(now - 300_000L, now))
        assertEquals("short.example", middleTruncate("short.example", maxChars = 20, tailChars = 6))
        val truncated = middleTruncate("very-long-subscription-domain.example.com", maxChars = 20, tailChars = 8)
        assertTrue(truncated.contains("…"))
        assertTrue(truncated.endsWith("mple.com"))
    }

    @Test
    fun `provider quotaFraction clamps safely and TailnetStatus running reflects status`() {
        val zero = Provider("1", "P", "subscription", true, "", emptyList(), 0, 10, 0, 0, 0, 0, "")
        assertEquals(0f, zero.quotaFraction, 0.0001f)

        val half = zero.copy(used = 50, total = 100)
        assertEquals(0.5f, half.quotaFraction, 0.0001f)

        val over = zero.copy(used = 250, total = 100)
        assertEquals(1f, over.quotaFraction, 0.0001f)

        assertTrue(TailnetStatus(Tailnet.empty, "running", "100.64.0.1", false).running)
        assertFalse(TailnetStatus(Tailnet.empty, "off", "", false).running)
    }
}