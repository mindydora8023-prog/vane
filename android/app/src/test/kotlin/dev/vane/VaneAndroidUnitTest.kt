package dev.vane

import dev.vane.data.ConnectionRecordDto
import dev.vane.data.ConnectionsViewDto
import dev.vane.data.CoreEventDto
import dev.vane.data.FoldPosture
import dev.vane.data.GroupViewDto
import dev.vane.data.NodeStatusDto
import dev.vane.data.OptimisticOverrides
import dev.vane.data.ProviderViewDto
import dev.vane.data.RouteInspectDto
import dev.vane.data.RpcEnvelope
import dev.vane.data.SnapshotDto
import dev.vane.data.SyncConflictDto
import dev.vane.data.TickDto
import dev.vane.data.TunOpenOptionsDto
import dev.vane.data.UsageInfoDto
import dev.vane.data.DEFAULT_TUN_MTU
import dev.vane.data.VaneFormatters
import dev.vane.data.resolveEffectiveSplitTunnel
import dev.vane.data.resolveEffectiveTunDnsServers
import dev.vane.data.resolveFoldPosture
import dev.vane.ui.components.SPARKLINE_MAX_RENDER_POINTS
import dev.vane.ui.components.SPARKLINE_WINDOW_SECONDS
import dev.vane.ui.components.UiHumanizers
import dev.vane.ui.components.downsampleSparklinePoints
import dev.vane.ui.theme.resolveRegionFlagEmoji
import dev.vane.vpn.VaneVpnService
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class VaneAndroidUnitTest {

    @Test
    fun xiaomi18FoldThreePostureBreakpoints() {
        // 1. Outer folded portrait (~425 x 623dp, plus display-size DPR variations)
        assertEquals(FoldPosture.OUTER_PORTRAIT, resolveFoldPosture(425, 623))
        assertEquals(FoldPosture.OUTER_PORTRAIT, resolveFoldPosture(392, 610))
        assertEquals(FoldPosture.OUTER_PORTRAIT, resolveFoldPosture(559, 640))

        // 2. Inner rotated portrait (~608 x 860dp, plus margin variations)
        assertEquals(FoldPosture.INNER_PORTRAIT, resolveFoldPosture(608, 860))
        assertEquals(FoldPosture.INNER_PORTRAIT, resolveFoldPosture(560, 820))
        assertEquals(FoldPosture.INNER_PORTRAIT, resolveFoldPosture(679, 620))
        assertEquals(FoldPosture.INNER_PORTRAIT, resolveFoldPosture(720, 880))

        // 3. Inner unfolded landscape (~860 x 608dp, isomorphic 2-pane workspace)
        assertEquals(FoldPosture.INNER_LANDSCAPE, resolveFoldPosture(860, 608))
        assertEquals(FoldPosture.INNER_LANDSCAPE, resolveFoldPosture(680, 580))
        assertEquals(FoldPosture.INNER_LANDSCAPE, resolveFoldPosture(920, 640))
    }

    @Test
    fun urlRedactionScrubsTokensPathsAndDefaultPorts() {
        assertEquals(
            "https://sub1.example.com",
            VaneFormatters.redactUrlToOrigin("https://sub1.example.com/api/v1/client/subscribe?token=secret123&flag=meta#main"),
        )
        assertEquals(
            "https://sub2.example.com:8443",
            VaneFormatters.redactUrlToOrigin("https://user:pass@sub2.example.com:8443/clash.yaml?key=abc"),
        )
        assertEquals(
            "https://dav.example.com",
            VaneFormatters.redactUrlToOrigin("https://dav.example.com:443/remote.php/dav/files/me/"),
        )
        assertEquals(
            "http://[::1]:18080",
            VaneFormatters.redactUrlToOrigin("http://[::1]:18080/sub?token=1"),
        )
        assertEquals("", VaneFormatters.redactUrlToOrigin("   "))
        assertEquals("<redacted>", VaneFormatters.redactUrlToOrigin("not-a-valid-url-with-secret"))
    }

    @Test
    fun formattingEnforcesTabularChineseSpacesAndCleanFloatPrecision() {
        assertEquals("0 B", VaneFormatters.formatBytes(0))
        assertEquals("900 B", VaneFormatters.formatBytes(900))
        assertEquals("1.5 KB", VaneFormatters.formatBytes(1536))
        assertEquals("3.21 KB", VaneFormatters.formatBytes((3.21 * 1024).toLong()))
        assertEquals("12.5 MB", VaneFormatters.formatBytes((12.5 * 1024 * 1024).toLong()))
        assertEquals("73.2 GB", VaneFormatters.formatBytes((73.2 * 1024 * 1024 * 1024).toLong()))
        assertEquals("128 GB", VaneFormatters.formatBytes(128L * 1024 * 1024 * 1024))
        assertEquals("129.2 GB", VaneFormatters.formatBytes((129.2 * 1024 * 1024 * 1024).toLong()))
        assertEquals("384.1 GB", VaneFormatters.formatBytes((384.1 * 1024 * 1024 * 1024).toLong()))
        assertFalse(VaneFormatters.formatBytes(123456789L).contains("0000"))
        assertEquals("1.5 KB/s", VaneFormatters.formatRate(1536))

        // Mandatory space between digits and Chinese units
        val now = 1_800_000_000L
        assertEquals("刚刚", VaneFormatters.formatRelativeTimeCn(now - 3, now))
        assertEquals("25 秒前", VaneFormatters.formatRelativeTimeCn(now - 25, now))
        assertEquals("12 分钟前", VaneFormatters.formatRelativeTimeCn(now - 12 * 60, now))
        assertEquals("6 小时前", VaneFormatters.formatRelativeTimeCn(now - 6 * 3600, now))
        assertEquals("3 天前", VaneFormatters.formatRelativeTimeCn(now - 3 * 86400, now))
        assertEquals("13 天后到期", VaneFormatters.formatExpireDaysCn(now + 13 * 86400 + 3600, now))
        assertEquals("已过期", VaneFormatters.formatExpireDaysCn(now - 10, now))
        assertNull(VaneFormatters.formatExpireRemainingCn(0L, now))
        assertNull(VaneFormatters.formatExpireRemainingCn(-100L, now))
        assertEquals("剩余 24 天", VaneFormatters.formatExpireRemainingCn(now + 24 * 86400 + 3600, now))
        assertEquals("今日到期", VaneFormatters.formatExpireRemainingCn(now + 6 * 3600, now))
        assertEquals("已过期", VaneFormatters.formatExpireRemainingCn(now - 60, now))
        assertEquals("36 个节点", VaneFormatters.formatNodeCountCn(36))

        // 5-minute (300s) sparkline window & smooth downsampling to <= 60 Bezier points
        assertEquals(300, SPARKLINE_WINDOW_SECONDS)
        assertEquals(60, SPARKLINE_MAX_RENDER_POINTS)
        assertEquals(listOf(100L, 200L, 300L), downsampleSparklinePoints(listOf(100L, 200L, 300L)))
        val fiveMinSamples = List(300) { idx -> (idx * 1024).toLong() }
        val downsampled = downsampleSparklinePoints(fiveMinSamples)
        assertEquals(60, downsampled.size)
        assertTrue(downsampled.last() > downsampled.first())

        // Strip redundant trailing Chinese period & duplicate leading flag emoji
        assertEquals("连接超时，已沿用本地缓存", VaneFormatters.cleanBackendDetail("连接超时，已沿用本地缓存。 "))
        assertEquals("台湾 01丨1x TW", VaneFormatters.stripLeadingFlagEmoji("🇹🇼 台湾 01丨1x TW"))
        assertEquals("美国-家宽 01丨5x US", VaneFormatters.stripLeadingFlagEmoji("🇺🇸 美国-家宽 01丨5x US"))
        assertEquals("GCP-Reality", VaneFormatters.stripLeadingFlagEmoji("GCP-Reality"))
        assertEquals("🇹🇼", VaneFormatters.stripLeadingFlagEmoji("🇹🇼"))
        assertEquals("anthropic.com", VaneFormatters.extractRootDomain("api.claude.anthropic.com"))
        assertEquals("example.co.uk", VaneFormatters.extractRootDomain("a.b.example.co.uk"))
    }

    @Test
    fun routeAndSettingsHumanizersEliminateRawCodePrefixesAndAsciiMonoViolations() {
        val ads = UiHumanizers.humanizeRouteMatch(listOf("ruleset:ads"))
        assertEquals("广告拦截", ads.title)
        assertEquals("规则集", ads.kindLabel)

        val ai = UiHumanizers.humanizeRouteMatch(listOf("ruleset:ai"))
        assertEquals("AI 服务", ai.title)
        assertEquals("规则集", ai.kindLabel)

        val tg = UiHumanizers.humanizeRouteMatch(listOf("ruleset:telegram"))
        assertEquals("Telegram", tg.title)
        assertEquals("规则集", tg.kindLabel)

        val suffix = UiHumanizers.humanizeRouteMatch(listOf("suffix:claude.ai"))
        assertEquals("claude.ai", suffix.title)
        assertEquals("后缀", suffix.kindLabel)

        val cidr = UiHumanizers.humanizeRouteMatch(listOf("cidr:160.79.104.0/21"))
        assertEquals("160.79.104.0/21", cidr.title)
        assertEquals("网段", cidr.kindLabel)

        val multi = UiHumanizers.humanizeRouteMatch(listOf("domain:claude.ai", "suffix:anthropic.com"))
        assertEquals("claude.ai", multi.title)
        assertEquals("域名 +1", multi.kindLabel)

        val steamCnRuleset = UiHumanizers.humanizeRouteMatch(listOf("ruleset:steam-cn"))
        assertEquals("Steam 下载节点", steamCnRuleset.title)
        assertEquals("规则集", steamCnRuleset.kindLabel)

        val aiWithOverrides = UiHumanizers.humanizeRouteMatch(
            matchList = listOf("ruleset:ai", "suffix:my-llm.io"),
            excludeList = listOf("domain:client-api.arkoselabs.com"),
        )
        assertEquals("AI 服务", aiWithOverrides.title)
        assertEquals("规则集 · +1 / 豁免 1", aiWithOverrides.kindLabel)

        val adsWithExcl = UiHumanizers.humanizeRouteMatch(
            matchList = listOf("ruleset:ads"),
            excludeList = listOf("domain:addata.jd.com"),
        )
        assertEquals("广告拦截", adsWithExcl.title)
        assertEquals("规则集 · 豁免 1", adsWithExcl.kindLabel)

        val inspectDto = RouteInspectDto.parse(
            """
            {
              "index": 1,
              "match": ["ruleset:ai", "suffix:my-llm.io"],
              "baseRulesets": ["ruleset:ai"],
              "addedRules": ["suffix:my-llm.io"],
              "excludedRules": ["domain:client-api.arkoselabs.com"],
              "builtinTotal": 241,
              "filteredTotal": 2,
              "sources": [{"name": "OpenAI", "count": 48}, {"name": "Anthropic", "count": 21}],
              "query": "openai",
              "probe": {"status": "matched", "matchedToken": "suffix:openai.com (OpenAI)", "suggestedToken": "domain:api.openai.com"},
              "builtinItems": [{"token": "suffix:openai.com", "source": "OpenAI", "excluded": false}]
            }
            """.trimIndent(),
        )
        assertEquals(241, inspectDto.builtinTotal)
        assertEquals(2, inspectDto.sources.size)
        assertEquals("matched", inspectDto.probe?.status)
        assertEquals("suffix:openai.com", inspectDto.builtinItems.first().token)

        val steamBundle = UiHumanizers.humanizeRouteMatch(
            listOf("suffix:steamcontent.com", "suffix:steamserver.net"),
        )
        assertEquals("Steam 下载节点", steamBundle.title)
        assertEquals("2 项", steamBundle.kindLabel)

        // Live VPN foreground notification formatting & upgraded anti-fold channel ID
        assertEquals("vane_vpn_live_v2", VaneVpnService.NOTIFICATION_CHANNEL_ID)
        assertEquals(
            "Vane 已连接 · ↓ 1.5 MB/s  ↑ 64 KB/s",
            VaneVpnService.formatLiveNotificationTitle(
                downBps = (1.5 * 1024 * 1024).toLong(),
                upBps = 64L * 1024,
            ),
        )
        assertEquals(
            "主出口：自动选择 · 今日 1.25 GB",
            VaneVpnService.formatLiveNotificationContent(
                outboundName = "自动选择",
                todayTotalBytes = (1.25 * 1024 * 1024 * 1024).toLong(),
                tailnetActive = false,
            ),
        )
        assertEquals(
            "主出口：自动选择 · 今日 1.25 GB",
            VaneVpnService.formatLiveNotificationContent(
                outboundName = "",
                todayTotalBytes = (1.25 * 1024 * 1024 * 1024).toLong(),
                tailnetActive = false,
            ),
        )
        assertEquals(
            "主出口：台湾 01 · 今日 512 MB · Tailnet",
            VaneVpnService.formatLiveNotificationContent(
                outboundName = "台湾 01",
                todayTotalBytes = 512L * 1024 * 1024,
                tailnetActive = true,
            ),
        )

        // Pure ASCII guard for FontFamily.Monospace placeholders and inputs
        assertTrue(UiHumanizers.isPureAscii("https://dav.example.com/dav"))
        assertTrue(UiHumanizers.isPureAscii("vane-phone"))
        assertFalse(UiHumanizers.isPureAscii("例如 claude.ai"))
        assertFalse(UiHumanizers.isPureAscii("已密封保存，留空保持不变"))
        assertFalse(UiHumanizers.isPureAscii(""))

        // Auto provider ID generation (collision-free & non-reserved)
        assertEquals(
            "sub1",
            UiHumanizers.generateProviderId("主力专线", "https://sub1.example.com/api?token=xyz", emptySet()),
        )
        assertEquals(
            "gcp-taiwan",
            UiHumanizers.generateProviderId("GCP Taiwan", "https://203.0.113.10.sslip.io/a", emptySet()),
        )
        assertEquals(
            "gcp-taiwan-2",
            UiHumanizers.generateProviderId("GCP Taiwan", "https://203.0.113.10.sslip.io/a", setOf("gcp-taiwan")),
        )
        assertEquals(
            "sub-proxy",
            UiHumanizers.generateProviderId("proxy", "", emptySet()),
        )
        assertEquals(
            "sub1.example.com",
            UiHumanizers.defaultProviderName("", "https://sub1.example.com/api?token=xyz", "sub1"),
        )

        assertEquals("🇹🇼", resolveRegionFlagEmoji("OTHER", "GCP Taiwan"))
        assertEquals("🇺🇸", resolveRegionFlagEmoji("us-auto", "美国自动"))
        assertEquals("🇲🇴", resolveRegionFlagEmoji("MO", "澳门 01"))
        assertEquals("🇲🇴", resolveRegionFlagEmoji("OTHER", "🇲🇴 澳门 01"))
        assertEquals("🇨🇦", resolveRegionFlagEmoji("CA", "加拿大 01"))
        assertEquals("🇦🇺", resolveRegionFlagEmoji("AU", "澳大利亚 01"))
        assertEquals("🇹🇭", resolveRegionFlagEmoji("TH", "泰国 01"))
        assertEquals("🇲🇾", resolveRegionFlagEmoji("MY", "马来西亚 01"))
        assertEquals("🇻🇳", resolveRegionFlagEmoji("VN", "越南 01"))
        assertEquals("🇮🇩", resolveRegionFlagEmoji("OTHER", "印度尼西亚 01"))
        assertEquals("🇮🇳", resolveRegionFlagEmoji("OTHER", "印度 01"))
        assertEquals("🇵🇭", resolveRegionFlagEmoji("PH", "菲律宾 01"))
        assertEquals("🇮🇹", resolveRegionFlagEmoji("IT", "意大利 01"))
        assertEquals("🇲🇽", resolveRegionFlagEmoji("MX", "墨西哥 01"))
        assertEquals("🇦🇷", resolveRegionFlagEmoji("AR", "阿根廷 01"))
        assertEquals("🇳🇿", resolveRegionFlagEmoji("OTHER", "新西兰 01"))
        assertEquals("🇵🇰", resolveRegionFlagEmoji("PK", "巴基斯坦 01"))
        assertEquals("🇧🇷", resolveRegionFlagEmoji("BR", "巴西 01"))
        assertEquals("🇲🇻", resolveRegionFlagEmoji("MV", "马尔代夫 01"))
        assertEquals("🇬🇺", resolveRegionFlagEmoji("GU", "关岛 01"))
        // Custom strategy group with id="ai" ("AI 服务") must render semantic icon (null flag), not Anguilla 🇦🇮!
        assertNull(resolveRegionFlagEmoji("ai", "AI 服务"))
        // ASCII word-boundary fallback for "GCP TW" / "GCP-TPE" without false positives on "Plus Network"
        assertEquals("🇹🇼", resolveRegionFlagEmoji("OTHER", "GCP-Hy2 GCP TW"))
        assertEquals("🇹🇼", resolveRegionFlagEmoji("OTHER", "GCP-TPE"))
        assertNull(resolveRegionFlagEmoji("OTHER", "Plus Network Fast"))

        // Probed exit.country ("TW") immediately promotes flag on region="OTHER" nodes (e.g. GCP-Reality)
        val gcpProbedSnap = SnapshotDto.parse(
            """
            {
              "providers": [{"id": "gcp", "name": "GCP", "badge": "GCP", "url": "https://example.com/s", "enabled": true}],
              "groups": [
                {"id": "proxy", "name": "主出口", "type": "selector", "builtin": true, "members": ["auto", "gcp:GCP-Reality"], "selected": "auto"},
                {"id": "auto", "name": "自动选择", "type": "urltest", "builtin": true, "members": ["gcp:GCP-Reality"], "selected": "gcp:GCP-Reality"}
              ],
              "nodes": [
                {
                  "tag": "gcp:GCP-Reality",
                  "id": "gcp:GCP-Reality",
                  "name": "GCP-Reality",
                  "sourceId": "gcp",
                  "sourceBadge": "GCP",
                  "protocol": "vless",
                  "region": "OTHER",
                  "latencyMs": 42,
                  "exit": {"nodeTag": "gcp:GCP-Reality", "ip": "35.201.1.1", "country": "TW", "colo": "TPE"}
                }
              ]
            }
            """.trimIndent(),
        )
        val gcpNode = gcpProbedSnap.nodes.first()
        assertEquals("TW", UiHumanizers.effectiveNodeRegion(gcpNode))
        assertEquals("🇹🇼", UiHumanizers.resolveNodeFlagEmoji(gcpNode, "GCP"))
        assertEquals("🇹🇼", UiHumanizers.resolveActiveOutboundSummary(gcpProbedSnap, "gcp:GCP-Reality").flagEmoji)
        assertEquals("🇹🇼", UiHumanizers.resolveActiveOutboundSummary(gcpProbedSnap, "auto").flagEmoji)

        val now = 1_800_000_000L
        val prov = ProviderViewDto(
            id = "gcp",
            name = "GCP Taiwan",
            badge = "GCP",
            url = "https://203.0.113.10.sslip.io/sub?token=secret",
            enabled = true,
            nodeCount = 2,
            updatedAtEpochSec = now - 5,
            usage = UsageInfoDto(
                upload = 10L * 1024 * 1024 * 1024,
                download = 54L * 1024 * 1024 * 1024,
                total = 200L * 1024 * 1024 * 1024,
            ),
        )
        assertEquals(
            "203.0.113.10.sslip.io · 2 节点 · 刚刚",
            UiHumanizers.formatProviderSubtitle(prov, now),
        )
        assertEquals(
            "sub-main.example.com · 37 节点 · 30 分钟前",
            UiHumanizers.formatProviderSubtitle(
                prov.copy(
                    url = "https://sub-main.example.com/api/v1/client/subscribe?token=secret",
                    nodeCount = 37,
                    updatedAtEpochSec = now - 30 * 60,
                ),
                now,
            ),
        )
        assertEquals(
            "sub-main.example.com · 已停用",
            UiHumanizers.formatProviderSubtitle(
                prov.copy(
                    url = "http://sub-main.example.com/sub?key=1",
                    enabled = false,
                ),
                now,
            ),
        )

        val conn = ConnectionRecordDto(
            id = "c1",
            network = "tcp",
            protocol = "tls",
            inbound = "tun-in",
            source = "172.19.0.1:1234",
            destination = "www.google.com:443",
            domain = "www.google.com",
            port = 443,
            app = "com.android.chrome",
            outbound = "p-23e53a60:GCP-Hy2",
        )
        assertEquals("www.google.com", UiHumanizers.displayConnectionHost(conn))
        assertEquals("GCP-Hy2", UiHumanizers.displayConnectionOutbound(SnapshotDto(), conn))

        // Defensive group-to-leaf penetration for connection rows & top-down chain formatting
        val penetrationSnap = SnapshotDto.parse(
            """
            {
              "groups": [
                {"id": "proxy", "name": "主出口", "type": "selector", "builtin": true, "members": ["auto", "gcp:GCP-Reality"], "selected": "auto"},
                {"id": "auto", "name": "自动选择", "type": "urltest", "builtin": true, "members": ["gcp:GCP-Reality", "tag:US-07"], "selected": "", "node": ""},
                {"id": "ai", "name": "AI服务", "type": "urltest", "builtin": false, "members": ["tag:US-07"], "selected": "", "node": ""}
              ],
              "nodes": [
                {"tag": "gcp:GCP-Reality", "id": "gcp:GCP-Reality", "name": "GCP-Reality", "sourceId": "gcp", "sourceBadge": "GCP", "protocol": "vless", "region": "TW"},
                {"tag": "tag:US-07", "id": "tag:US-07", "name": "🇺🇸 美国-家宽 07丨5x US", "sourceId": "tag", "sourceBadge": "TAG", "protocol": "trojan", "region": "US"}
              ],
              "local": {
                "mixedPort": 17890,
                "tailscale": {"enabled": false},
                "webdav": {"autoSync": true}
              },
              "sync": {
                "configured": true,
                "lastSyncAt": ${now - 5 * 60},
                "lastRemoteDevice": "EXAMPLE-PC"
              }
            }
            """.trimIndent(),
        )
        val autoConn = conn.copy(chains = listOf("proxy", "auto"), outbound = "auto")
        assertEquals("GCP-Reality", UiHumanizers.displayConnectionOutbound(penetrationSnap, autoConn))
        assertEquals("主出口 → 自动选择 → GCP-Reality", UiHumanizers.formatConnectionChain(penetrationSnap, autoConn))

        val aiConn = conn.copy(chains = listOf("ai"), outbound = "ai")
        assertEquals("美国-家宽 07丨5x US", UiHumanizers.displayConnectionOutbound(penetrationSnap, aiConn))
        assertEquals("AI服务 → 美国-家宽 07丨5x US", UiHumanizers.formatConnectionChain(penetrationSnap, aiConn))

        val directConn = conn.copy(chains = listOf("direct"), outbound = "direct")
        assertEquals("直连", UiHumanizers.displayConnectionOutbound(penetrationSnap, directConn))
        assertEquals("直连", UiHumanizers.formatConnectionChain(penetrationSnap, directConn))

        // Unified WebDAV sync status & Config footer formatting
        assertEquals("2.0.0", SnapshotDto().version)
        assertEquals(
            "自动 · 5 分钟前",
            UiHumanizers.formatWebDavSyncStatus(penetrationSnap, syncing = false, hasConflict = false, nowEpochSec = now),
        )
        assertEquals(
            "同步中…",
            UiHumanizers.formatWebDavSyncStatus(penetrationSnap, syncing = true, hasConflict = false, nowEpochSec = now),
        )
        assertEquals(
            "待处理冲突",
            UiHumanizers.formatWebDavSyncStatus(penetrationSnap, syncing = false, hasConflict = true, nowEpochSec = now),
        )
        assertEquals(
            "Vane 2.0.0 · 本地端口 17890",
            UiHumanizers.formatConfigFooter(penetrationSnap),
        )
        assertEquals(
            "Vane 2.0.0 · 本地端口 17890 · Tailscale 已启用",
            UiHumanizers.formatConfigFooter(
                penetrationSnap.copy(
                    local = penetrationSnap.local.copy(
                        tailscale = penetrationSnap.local.tailscale.copy(enabled = true),
                    ),
                ),
            ),
        )
    }

    @Test
    fun aidlJsonModelsAndOptimisticStateReconciliation() {
        val sampleSnapshotJson = """
            {
              "version": "2.0.0",
              "platform": "android",
              "dev": true,
              "running": true,
              "tunEnabled": true,
              "fakeIpEnabled": true,
              "tailscaleMode": "android-endpoint",
              "mainOutbound": "proxy",
              "local": {
                "mixedPort": 17891,
                "takeoverEnabled": true,
                "takeoverMethod": "tun",
                "mode": "rule",
                "mainOutbound": "hk-auto",
                "selected": {"proxy": "hk-auto"},
                "splitTunnelMode": "exclude",
                "splitTunnelApps": ["com.tencent.mm"],
                "tailscale": {
                  "enabled": true,
                  "hostname": "xiaomi-18-fold",
                  "magicDnsSuffix": "tailnet.ts.net",
                  "credentialStored": true
                },
                "theme": "system"
              },
              "config": {
                "nodes": [{"id": "self-us", "name": "美西自建"}]
              },
              "providers": [
                {"id": "main", "name": "主力专线", "badge": "主力", "url": "https://sub1.example.com/a?token=1", "enabled": true, "nodeCount": 20, "usage": {"upload": 1024, "download": 2048, "total": 107374182400, "expire": 1900000000}},
                {"id": "backup", "name": "备用机场", "badge": "备用", "url": "https://sub2.example.com/b?token=2", "enabled": true, "nodeCount": 12}
              ],
              "groups": [
                {"id": "proxy", "name": "主出口", "type": "selector", "builtin": true, "members": ["auto", "hk-auto", "main:HK-01", "self-us"], "selected": "hk-auto"},
                {"id": "hk-auto", "name": "香港自动", "type": "urltest", "builtin": true, "members": ["main:HK-01"], "selected": "main:HK-01"}
              ],
              "nodes": [
                {"tag": "main:HK-01", "id": "main:HK-01", "name": "香港 IEPL 01", "sourceId": "main", "sourceBadge": "主力", "protocol": "vless", "region": "HK", "latencyMs": 34, "exit": {"nodeTag": "main:HK-01", "ip": "203.0.113.8", "country": "HK", "colo": "HKG"}},
                {"tag": "self-us", "id": "self-us", "name": "美西自建", "sourceId": "inline", "sourceBadge": "自建", "protocol": "hysteria2", "region": "US", "latencyMs": 142}
              ],
              "routes": [
                {"index": 0, "match": ["domain:claude.ai", "suffix:anthropic.com"], "configuredTarget": "self-us", "effectiveTarget": "self-us", "action": "route"}
              ],
              "traffic": {
                "upBps": 4096,
                "downBps": 1048576,
                "todayUp": 10000,
                "todayDown": 50000,
                "activeConns": 5,
                "history": [{"timestamp": 1700000001, "upBps": 4096, "downBps": 1048576}]
              },
              "sync": {
                "configured": true,
                "hasSecrets": true,
                "baseUrl": "https://dav.example.com/vane",
                "username": "alice",
                "lastSyncAt": 1700000000
              }
            }
        """.trimIndent()

        val snap = SnapshotDto.parse(sampleSnapshotJson)
        assertTrue(snap.running)
        assertTrue(snap.tunEnabled)
        assertEquals(17891, snap.local.mixedPort)
        assertEquals(listOf("主力", "备用", "自建"), snap.activeSourceBadges)
        assertEquals(1, snap.inlineNodeCount)
        assertEquals("香港自动", snap.displayTargetLabel(snap.activeProxyTarget()))
        assertEquals("HK", snap.nodes.first().exit?.country)

        val summary = UiHumanizers.resolveActiveOutboundSummary(snap, "hk-auto")
        assertEquals("香港自动", summary.label)
        assertEquals("🇭🇰", summary.flagEmoji)
        assertEquals(34, summary.latencyMs)

        // Optimistic 0ms override & reconciliation
        val proxyGroup = snap.groups.first { it.id == "proxy" }
        var opt = OptimisticOverrides(mode = "global", selections = mapOf("proxy" to "self-us"))
        assertEquals("global", opt.effectiveMode(snap))
        assertEquals("self-us", opt.effectiveSelection(proxyGroup, snap))

        // Once backend snapshot catches up, optimistic overrides clear automatically
        val caughtUpSnap = snap.copy(
            local = snap.local.copy(mode = "global"),
            groups = listOf(proxyGroup.copy(selected = "self-us")),
        )
        opt = opt.reconcileWith(caughtUpSnap)
        assertNull(opt.mode)
        assertTrue(opt.selections.isEmpty())

        // Tick & Event & Connections & Conflict parsing
        val ev = CoreEventDto.parse("""{"type":"tick","timestamp":1700000002,"tick":{"running":true,"timestamp":1700000002,"upBps":512,"downBps":2048,"activeConns":3}}""")
        assertEquals("tick", ev.type)
        assertEquals(2048L, ev.tick?.downBps)
        assertEquals(3, TickDto.parse("""{"activeConns":3}""").activeConns)

        val conns = ConnectionsViewDto.parse("""{"active":[{"id":"c-1","network":"tcp","protocol":"tls","inbound":"tun-in","source":"172.19.0.1:54321","destination":"claude.ai:443","domain":"claude.ai","port":443,"app":"com.android.chrome","chains":["proxy","self-us"],"outbound":"self-us","upload":120,"download":4500,"active":true}],"closed":[]}""")
        assertEquals(1, conns.active.size)
        assertEquals("com.android.chrome", conns.active.first().app)

        val conflict = SyncConflictDto.tryParseError("""CONFLICT:{"remoteDevice":"Windows-Desktop","remoteUpdatedAt":1700000099,"localSha256":"aaa","remoteSha256":"bbb"}""")
        assertNotNull(conflict)
        assertEquals("Windows-Desktop", conflict?.remoteDevice)

        val env = RpcEnvelope.parse(RpcEnvelope.success("""{"closed":4}""").toJson())
        assertTrue(env.ok)

        // Custom pure-checklist strategy group DTO parsing (mode + configuredNodes) & humanizer summaries
        val customGroupSnap = SnapshotDto.parse(
            """
            {
              "groups": [
                {"id": "auto", "name": "自动选择", "type": "urltest", "builtin": true, "members": ["gcp:TW-01", "tag:US-01", "tag:JP-01"]},
                {"id": "ai", "name": "AI 服务", "type": "urltest", "builtin": false, "mode": "include", "configuredNodes": ["gcp:TW-01", "tag:US-01"], "members": ["gcp:TW-01", "tag:US-01"]},
                {"id": "non-hk", "name": "非港自动", "type": "urltest", "builtin": false, "mode": "exclude", "configuredNodes": ["tag:HK-01", "tag:HK-02"], "members": ["gcp:TW-01", "tag:US-01"]},
                {"id": "pinned-us", "name": "美区固定", "type": "selector", "builtin": false, "mode": "include", "configuredNodes": ["tag:US-01"], "members": ["tag:US-01"], "selected": "tag:US-01"},
                {"id": "vps-isp", "name": "VPS 到 ISP", "type": "chain", "builtin": false, "configuredNodes": ["gcp:TW-01", "tag:US-01"], "members": ["gcp:TW-01", "tag:US-01"], "selected": "tag:US-01", "node": "tag:US-01", "via": "gcp:TW-01"}
              ],
              "nodes": [
                {"tag": "gcp:TW-01", "id": "TW-01", "name": "台湾 01", "sourceId": "gcp", "sourceBadge": "GCP", "protocol": "vless", "region": "TW"},
                {"tag": "tag:US-01", "id": "US-01", "name": "🇺🇸 美国 01", "sourceId": "tag", "sourceBadge": "TAG", "protocol": "trojan", "region": "US"}
              ]
            }
            """.trimIndent(),
        )
        assertEquals("自动选择", UiHumanizers.displayOutboundName(customGroupSnap, "auto"))
        val includeGrp = customGroupSnap.groups.first { it.id == "ai" }
        assertFalse(includeGrp.builtin)
        assertFalse(UiHumanizers.isPinnedSingleNodeGroup(includeGrp))
        assertEquals("include", includeGrp.mode)
        assertEquals(listOf("gcp:TW-01", "tag:US-01"), includeGrp.configuredNodes)
        assertEquals("2 个节点 · 自动选择", UiHumanizers.formatCustomGroupSubtitle(includeGrp, customGroupSnap))

        val excludeGrp = customGroupSnap.groups.first { it.id == "non-hk" }
        assertEquals("exclude", excludeGrp.mode)
        assertFalse(UiHumanizers.isPinnedSingleNodeGroup(excludeGrp))
        assertEquals("已排除 2 个节点", UiHumanizers.formatCustomGroupSubtitle(excludeGrp, customGroupSnap))

        val pinnedGrp = customGroupSnap.groups.first { it.id == "pinned-us" }
        assertTrue(UiHumanizers.isPinnedSingleNodeGroup(pinnedGrp))
        assertEquals("固定单节点 · 美国 01", UiHumanizers.formatCustomGroupSubtitle(pinnedGrp, customGroupSnap))

        val chainGrp = customGroupSnap.groups.first { it.id == "vps-isp" }
        assertEquals("chain", chainGrp.type)
        assertEquals(listOf("gcp:TW-01", "tag:US-01"), chainGrp.members)
        assertEquals("tag:US-01", chainGrp.node)
        assertEquals("gcp:TW-01", chainGrp.via)
        assertFalse(UiHumanizers.isPinnedSingleNodeGroup(chainGrp))
        assertEquals("链式代理 · 台湾 01 → 美国 01", UiHumanizers.formatCustomGroupSubtitle(chainGrp, customGroupSnap))

        val matchedTags = UiHumanizers.resolveMatchedNodeTags(
            nodes = customGroupSnap.nodes,
            configuredNodes = listOf("gcp:TW-01", "美国 01"),
        )
        assertEquals(setOf("gcp:TW-01", "tag:US-01"), matchedTags)
    }

    @Test
    fun splitTunnelIncludeAlwaysExcludesSelfAndSafelyFallsBackWhenUninstalled() {
        val selfPkg = "dev.vane.android.dev"
        val installed = setOf(selfPkg, "com.android.chrome", "org.telegram.messenger")

        val tunOpts = TunOpenOptionsDto.parse(
            """{"mtu":9000,"autoRoute":true,"inet4Address":["172.19.0.1/30"],"includePackage":["dev.vane.android.dev","org.telegram.messenger","com.missing.app"]}""",
        )
        val includePlan = resolveEffectiveSplitTunnel(
            includePackages = tunOpts.includePackage,
            excludePackages = tunOpts.excludePackage,
            installedPackages = installed,
            selfPackage = selfPkg,
        )
        assertTrue(includePlan.useAllowList)
        assertEquals(listOf("org.telegram.messenger"), includePlan.allowedPackages)
        assertFalse(includePlan.allowedPackages.contains(selfPkg))
        assertFalse(includePlan.fellBackFromEmptyInclude)

        // All include packages missing (or only self selected) -> safe fallback disallowing selfPkg
        val fallbackPlan = resolveEffectiveSplitTunnel(
            includePackages = listOf("com.not.installed", selfPkg),
            excludePackages = emptyList(),
            installedPackages = installed,
            selfPackage = selfPkg,
        )
        assertFalse(fallbackPlan.useAllowList)
        assertTrue(fallbackPlan.fellBackFromEmptyInclude)
        assertEquals(listOf(selfPkg), fallbackPlan.disallowedPackages)

        // Exclude mode always disallows selfPkg + installed excluded packages
        val excludePlan = resolveEffectiveSplitTunnel(
            includePackages = emptyList(),
            excludePackages = listOf("com.android.chrome", "com.ghost.app"),
            installedPackages = installed,
            selfPackage = selfPkg,
        )
        assertFalse(excludePlan.useAllowList)
        assertEquals(listOf(selfPkg, "com.android.chrome"), excludePlan.disallowedPackages)

        // TUN default MTU = 1400 & fallback peer DNS server derivation when sing-box omits dnsServers
        val defaultTunOpts = TunOpenOptionsDto.parse(
            """{"autoRoute":true,"inet4Address":["172.19.0.1/30"],"inet6Address":["fdfe:dcba:9876::1/126"]}""",
        )
        assertEquals(DEFAULT_TUN_MTU, defaultTunOpts.mtu)
        val derivedDns = resolveEffectiveTunDnsServers(defaultTunOpts)
        assertEquals(2, derivedDns.size)
        assertEquals("172.19.0.2", derivedDns[0])
        assertEquals(
            java.net.InetAddress.getByName("fdfe:dcba:9876::2"),
            java.net.InetAddress.getByName(derivedDns[1]),
        )

        val explicitDnsOpts = defaultTunOpts.copy(dnsServers = listOf(" 1.1.1.1 ", "1.1.1.1"))
        assertEquals(listOf("1.1.1.1"), resolveEffectiveTunDnsServers(explicitDnsOpts))

        val hostOnlyOpts = TunOpenOptionsDto.parse(
            """{"inet4Address":["172.19.0.1/32"],"inet6Address":["fdfe:dcba:9876::1/128"]}""",
        )
        assertTrue(resolveEffectiveTunDnsServers(hostOnlyOpts).isEmpty())

        val proxyTunOpts = TunOpenOptionsDto.parse(
            """{"mtu":1400,"autoRoute":true,"inet4Address":["172.19.0.1/30"],"httpProxyEnabled":true,"httpProxyServer":"127.0.0.1","httpProxyPort":17890,"httpProxyBypassDomains":["localhost","*.local","127.*","192.168.*"]}""",
        )
        assertTrue(proxyTunOpts.httpProxyEnabled)
        assertEquals("127.0.0.1", proxyTunOpts.httpProxyServer)
        assertEquals(17890, proxyTunOpts.httpProxyPort)
        assertEquals(listOf("localhost", "*.local", "127.*", "192.168.*"), proxyTunOpts.httpProxyBypassDomains)
    }

    @Test
    fun localPortParserValidatesPortRangeAndSummary() {
        assertEquals(8023, VaneFormatters.parseLocalPort("8023"))
        assertEquals(8023, VaneFormatters.parseLocalPort(" 8023 "))
        assertEquals(1, VaneFormatters.parseLocalPort("1"))
        assertEquals(65535, VaneFormatters.parseLocalPort("65535"))

        assertNull(VaneFormatters.parseLocalPort(""))
        assertNull(VaneFormatters.parseLocalPort("   "))
        assertNull(VaneFormatters.parseLocalPort("0"))
        assertNull(VaneFormatters.parseLocalPort("65536"))
        assertNull(VaneFormatters.parseLocalPort("-1"))
        assertNull(VaneFormatters.parseLocalPort("80a23"))
        assertNull(VaneFormatters.parseLocalPort("８０２３"))

        assertEquals("8023 · 仅本机", VaneFormatters.formatLocalPortSummary(8023, allowLan = false))
        assertEquals("8023 · 允许局域网", VaneFormatters.formatLocalPortSummary(8023, allowLan = true))
    }

    @Test
    fun architectureBorderlessDesignAndComposeRedlinesHoldAcrossSourceTree() {
        val projectAppDir = sequenceOf(
            File("."),
            File("app"),
            File("android/app"),
        ).firstOrNull { File(it, "src/main/kotlin/dev/vane").isDirectory }
            ?: error("Could not locate app/src/main/kotlin/dev/vane")

        val ktFiles = File(projectAppDir, "src/main/kotlin")
            .walkTopDown()
            .filter { it.isFile && it.extension == "kt" }
            .toList()
        assertTrue("Expected Kotlin source files", ktFiles.size >= 10)

        for (file in ktFiles) {
            val text = file.readText(Charsets.UTF_8)

            // 1. Zero local HTTP/WebSocket clients, OkHttp, Bearer tokens, or /proc/net reads
            assertFalse("${file.name} must not use okhttp", text.contains("okhttp", ignoreCase = true))
            assertFalse("${file.name} must not use HttpURLConnection", text.contains("HttpURLConnection"))
            assertFalse("${file.name} must not use WebSocket", text.contains("WebSocket"))
            assertFalse("${file.name} must not use Bearer token", text.contains("Bearer "))
            assertFalse("${file.name} must not read /proc/net", text.contains("/proc/net"))

            // 2. Compose craft redlines: zero OutlinedTextField, zero M3 Switch, zero IntrinsicSize.Min, zero safeDrawing
            assertFalse("${file.name} must not use 56dp OutlinedTextField", text.contains("OutlinedTextField"))
            assertFalse("${file.name} must not use M3 Switch", text.contains("androidx.compose.material3.Switch"))
            assertFalse("${file.name} must not use IntrinsicSize.Min", text.contains("IntrinsicSize.Min"))
            assertFalse("${file.name} must not use WindowInsets.safeDrawing", text.contains("safeDrawing"))

            // 3. Vane 2.0 borderless redesign & foldable sheet safety redlines across UI tree:
            if (file.path.replace('\\', '/').contains("/dev/vane/ui/")) {
                assertFalse("${file.name} must not retain legacy 74dp TabRail", text.contains("TabRail"))
                assertFalse("${file.name} must not retain 74.dp side rail width", text.contains("74.dp"))
                assertFalse("${file.name} must not retain legacy NodeGridCard wall", text.contains("NodeGridCard"))
                assertFalse("${file.name} must not use 1.dp Modifier.border box clutter", text.contains(".border("))
                assertFalse("${file.name} must not render node.protocol.uppercase() noise", text.contains("protocol.uppercase()"))
                assertFalse("${file.name} must not render per-row MoreHorizontal icon", text.contains("MoreHorizontal"))
                assertFalse("${file.name} must not hardcode 580.dp sheet height", text.contains(".height(580.dp)"))
                assertFalse("${file.name} must not hardcode 540.dp sheet height", text.contains(".height(540.dp)"))
            }

            if (file.name == "VaneComponents.kt") {
                assertTrue(
                    "VaneComponents.kt must guard asciiMono placeholders with UiHumanizers.isPureAscii",
                    text.contains("UiHumanizers.isPureAscii(placeholder)"),
                )
            }

            // 4. 1Hz tickFlow leaf isolation: only TelemetryLeaves.kt may collect tickFlow!
            if (file.name != "TelemetryLeaves.kt") {
                assertFalse(
                    "${file.name} must not collect tickFlow outside TelemetryLeaves.kt",
                    text.contains("tickFlow.collectAsState"),
                )
            }
        }

        // 5. R8 proguard-rules.pro JNI & AIDL keep guards must be present
        val proguardFile = File(projectAppDir, "proguard-rules.pro")
        assertTrue("proguard-rules.pro must exist", proguardFile.isFile)
        val proguardText = proguardFile.readText(Charsets.UTF_8)
        assertTrue(proguardText.contains("-keep class dev.vane.core.**"))
        assertTrue(proguardText.contains("-keep class go.**"))
        assertTrue(proguardText.contains("-keep class dev.vane.vpn.IVane*"))
        assertTrue(proguardText.contains("implements dev.vane.core.vane.PlatformBridge"))
    }

}
