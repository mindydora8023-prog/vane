package dev.vane.data

import java.net.InetAddress
import java.time.Instant

/**
 * Xiaomi 18 Fold 3-posture adaptive layout classification:
 * - OUTER_PORTRAIT (~425x623dp): widthDp < 560 -> Bottom TabBar, 1-col layout + node picker sheet.
 * - INNER_PORTRAIT (~608x860dp): widthDp >= 560 && !(widthDp >= 680 && widthDp > heightDp) -> 74dp TabRail + 2-col node grid.
 * - INNER_LANDSCAPE (~860x608dp): widthDp >= 680 && widthDp > heightDp -> 74dp TabRail + Desktop-isomorphic 2-pane workspace.
 */
enum class FoldPosture {
    OUTER_PORTRAIT,
    INNER_PORTRAIT,
    INNER_LANDSCAPE,
}

fun resolveFoldPosture(widthDp: Int, heightDp: Int): FoldPosture {
    if (widthDp < 560) return FoldPosture.OUTER_PORTRAIT
    if (widthDp >= 680 && widthDp > heightDp) return FoldPosture.INNER_LANDSCAPE
    return FoldPosture.INNER_PORTRAIT
}

enum class MainTab(val title: String) {
    PROXY("代理"),
    CONNECTIONS("连接"),
    CONFIG("配置"),
}

/** Lossless JSON envelope returned across AIDL Binder calls. */
data class RpcEnvelope(
    val ok: Boolean,
    val resultJson: String = "{}",
    val error: String = "",
) {
    fun toJson(): String = buildJsonObj {
        put("ok", ok)
        put("resultJson", resultJson)
        if (error.isNotEmpty()) put("error", error)
    }

    companion object {
        fun success(resultJson: String = "{\"ok\":true}"): RpcEnvelope =
            RpcEnvelope(ok = true, resultJson = resultJson.ifBlank { "{}" })

        fun failure(message: String): RpcEnvelope =
            RpcEnvelope(ok = false, resultJson = "{}", error = message.ifBlank { "未知错误" })

        fun parse(raw: String?): RpcEnvelope {
            if (raw.isNullOrBlank()) return failure("服务未返回响应")
            return try {
                val o = VaneJson.parseObj(raw)
                RpcEnvelope(
                    ok = o.bool("ok", false),
                    resultJson = o.str("resultJson", "{}"),
                    error = o.str("error", ""),
                )
            } catch (e: Exception) {
                failure(e.message ?: "解析响应失败")
            }
        }
    }
}

data class UsageInfoDto(
    val upload: Long = 0L,
    val download: Long = 0L,
    val total: Long = 0L,
    val expire: Long = 0L,
) {
    val used: Long get() = (upload + download).coerceAtLeast(0L)
    val hasTrafficQuota: Boolean get() = total > 0L

    companion object {
        fun fromJson(o: JsonObj?): UsageInfoDto {
            if (o == null) return UsageInfoDto()
            return UsageInfoDto(
                upload = o.long("upload"),
                download = o.long("download"),
                total = o.long("total"),
                expire = o.long("expire"),
            )
        }
    }
}

data class ProviderViewDto(
    val id: String,
    val name: String,
    val badge: String,
    val url: String,
    val enabled: Boolean,
    val update: String = "",
    val nodeCount: Int = 0,
    val skippedCount: Int = 0,
    val updatedAtEpochSec: Long = 0L,
    val lastError: String = "",
    val usage: UsageInfoDto = UsageInfoDto(),
) {
    companion object {
        fun fromJson(o: JsonObj): ProviderViewDto = ProviderViewDto(
            id = o.str("id"),
            name = o.str("name").ifBlank { o.str("id") },
            badge = o.str("badge").ifBlank { o.str("name").take(4).ifBlank { o.str("id") } },
            url = o.str("url"),
            enabled = o.bool("enabled", true),
            update = o.str("update"),
            nodeCount = o.int("nodeCount"),
            skippedCount = o.int("skippedCount"),
            updatedAtEpochSec = parseIsoEpochSec(o.str("updatedAt")),
            lastError = o.str("lastError"),
            usage = UsageInfoDto.fromJson(o.obj("usage")),
        )
    }
}

data class ExitInfoDto(
    val nodeTag: String,
    val ip: String,
    val country: String,
    val colo: String = "",
    val warp: String = "",
    val checkedAt: Long = 0L,
) {
    companion object {
        fun fromJson(o: JsonObj?): ExitInfoDto? {
            if (o == null) return null
            val ip = o.str("ip")
            if (ip.isBlank()) return null
            return ExitInfoDto(
                nodeTag = o.str("nodeTag"),
                ip = ip,
                country = o.str("country"),
                colo = o.str("colo"),
                warp = o.str("warp"),
                checkedAt = o.long("checkedAt"),
            )
        }
    }
}

data class NodeStatusDto(
    val tag: String,
    val id: String,
    val name: String,
    val sourceId: String,
    val sourceBadge: String,
    val protocol: String,
    val region: String,
    val latencyMs: Int = 0,
    val exit: ExitInfoDto? = null,
) {
    companion object {
        fun fromJson(o: JsonObj): NodeStatusDto = NodeStatusDto(
            tag = o.str("tag"),
            id = o.str("id"),
            name = o.str("name").ifBlank { o.str("tag") },
            sourceId = o.str("sourceId"),
            sourceBadge = o.str("sourceBadge").ifBlank { o.str("sourceId") },
            protocol = o.str("protocol"),
            region = o.str("region", "OTHER"),
            latencyMs = o.int("latencyMs", 0),
            exit = ExitInfoDto.fromJson(o.obj("exit")),
        )
    }
}

data class GroupViewDto(
    val id: String,
    val name: String,
    val type: String, // "selector" | "urltest" | "detour" | "chain"
    val builtin: Boolean = false,
    val members: List<String> = emptyList(),
    val selected: String = "",
    val node: String = "",
    val via: String = "",
    val mode: String = "", // "" / "include" | "exclude"
    val configuredNodes: List<String> = emptyList(),
) {
    val isSelector: Boolean get() = type.equals("selector", ignoreCase = true)

    companion object {
        fun fromJson(o: JsonObj): GroupViewDto = GroupViewDto(
            id = o.str("id"),
            name = o.str("name").ifBlank { o.str("id") },
            type = o.str("type"),
            builtin = o.bool("builtin", false),
            members = o.stringList("members"),
            selected = o.str("selected"),
            node = o.str("node"),
            via = o.str("via"),
            mode = o.str("mode"),
            configuredNodes = o.stringList("configuredNodes"),
        )
    }
}

data class RouteViewDto(
    val index: Int,
    val group: String = "",
    val ruleCount: Int = 0,
    val match: List<String>,
    val exclude: List<String> = emptyList(),
    val configuredTarget: String,
    val effectiveTarget: String,
    val action: String,
    val degraded: Boolean = false,
    val disabled: Boolean = false,
    val skipped: Boolean = false,
    val skipReason: String = "",
) {
    companion object {
        fun fromJson(o: JsonObj): RouteViewDto = RouteViewDto(
            index = o.int("index"),
            group = o.str("group"),
            ruleCount = o.int("ruleCount"),
            match = o.stringList("match"),
            exclude = o.stringList("exclude"),
            configuredTarget = o.str("configuredTarget"),
            effectiveTarget = o.str("effectiveTarget"),
            action = o.str("action"),
            degraded = o.bool("degraded"),
            disabled = o.bool("disabled"),
            skipped = o.bool("skipped"),
            skipReason = o.str("skipReason"),
        )
    }
}

data class RulesetSourceDto(
    val name: String,
    val count: Int,
) {
    companion object {
        fun fromJson(o: JsonObj): RulesetSourceDto = RulesetSourceDto(
            name = o.str("name"),
            count = o.int("count"),
        )
    }
}

data class BuiltinRuleItemDto(
    val token: String,
    val source: String = "",
    val excluded: Boolean = false,
) {
    companion object {
        fun fromJson(o: JsonObj): BuiltinRuleItemDto = BuiltinRuleItemDto(
            token = o.str("token"),
            source = o.str("source"),
            excluded = o.bool("excluded"),
        )
    }
}

data class RouteProbeDto(
    val status: String, // "matched" | "excluded" | "unmatched"
    val matchedToken: String = "",
    val suggestedToken: String = "",
) {
    companion object {
        fun fromJson(o: JsonObj?): RouteProbeDto? {
            if (o == null) return null
            val st = o.str("status")
            if (st.isBlank()) return null
            return RouteProbeDto(
                status = st,
                matchedToken = o.str("matchedToken"),
                suggestedToken = o.str("suggestedToken"),
            )
        }
    }
}

data class RouteInspectDto(
    val index: Int = 0,
    val match: List<String> = emptyList(),
    val baseRulesets: List<String> = emptyList(),
    val addedRules: List<String> = emptyList(),
    val excludedRules: List<String> = emptyList(),
    val builtinTotal: Int = 0,
    val filteredTotal: Int = 0,
    val sources: List<RulesetSourceDto> = emptyList(),
    val query: String = "",
    val probe: RouteProbeDto? = null,
    val builtinItems: List<BuiltinRuleItemDto> = emptyList(),
) {
    companion object {
        fun parse(raw: String): RouteInspectDto {
            val o = VaneJson.parseObj(raw)
            return RouteInspectDto(
                index = o.int("index"),
                match = o.stringList("match"),
                baseRulesets = o.stringList("baseRulesets"),
                addedRules = o.stringList("addedRules"),
                excludedRules = o.stringList("excludedRules"),
                builtinTotal = o.int("builtinTotal"),
                filteredTotal = o.int("filteredTotal"),
                sources = o.arr("sources")?.objects()?.map { RulesetSourceDto.fromJson(it) } ?: emptyList(),
                query = o.str("query"),
                probe = RouteProbeDto.fromJson(o.obj("probe")),
                builtinItems = o.arr("builtinItems")?.objects()?.map { BuiltinRuleItemDto.fromJson(it) } ?: emptyList(),
            )
        }
    }
}

/** One bounded page of individually stored user rules; origin is irrelevant to editing. */
data class RouteRulesPageDto(
    val index: Int = 0,
    val target: String = "",
    val total: Int = 0,
    val matched: Int = 0,
    val offset: Int = 0,
    val limit: Int = 80,
    val query: String = "",
    val rules: List<String> = emptyList(),
    val truncated: Boolean = false,
) {
    companion object {
        fun parse(raw: String): RouteRulesPageDto {
            val o = VaneJson.parseObj(raw)
            return RouteRulesPageDto(
                index = o.int("index"),
                target = o.str("target"),
                total = o.int("total"),
                matched = o.int("matched"),
                offset = o.int("offset"),
                limit = o.int("limit", 80),
                query = o.str("query"),
                rules = o.stringList("rules"),
                truncated = o.bool("truncated"),
            )
        }
    }
}

data class RuleSummaryTargetDto(val target: String = "", val count: Int = 0)

data class RuleTableSummaryDto(
    val total: Int = 0,
    val enabled: Int = 0,
    val targets: List<RuleSummaryTargetDto> = emptyList(),
) {
    companion object {
        fun fromJson(o: JsonObj?): RuleTableSummaryDto? {
            if (o == null) return null
            return RuleTableSummaryDto(
                total = o.int("total"),
                enabled = o.int("enabled"),
                targets = o.arr("targets")?.objects()?.map { RuleSummaryTargetDto(it.str("target"), it.int("count")) } ?: emptyList(),
            )
        }
    }
}

data class RuleRowDto(val index: Int = 0, val value: String = "", val to: String = "", val disabled: Boolean = false)

data class RuleTablePageDto(
    val total: Int = 0,
    val matched: Int = 0,
    val offset: Int = 0,
    val limit: Int = 80,
    val query: String = "",
    val rules: List<RuleRowDto> = emptyList(),
    val truncated: Boolean = false,
) {
    companion object {
        fun parse(raw: String): RuleTablePageDto {
            val o = VaneJson.parseObj(raw)
            return RuleTablePageDto(
                total = o.int("total"),
                matched = o.int("matched"),
                offset = o.int("offset"),
                limit = o.int("limit", 80),
                query = o.str("query"),
                rules = o.arr("rules")?.objects()?.map {
                    RuleRowDto(it.int("index"), it.str("value"), it.str("to"), it.bool("disabled"))
                } ?: emptyList(),
                truncated = o.bool("truncated"),
            )
        }
    }
}

data class TailscaleLocalDto(
    val enabled: Boolean = false,
    val hostname: String = "vane-phone",
    val magicDnsSuffix: String = "",
    val credentialStored: Boolean = false,
    val ephemeral: Boolean = false,
    val acceptRoutes: Boolean = false,
    val exitNode: String = "",
    val exitNodeAllowLANAccess: Boolean = false,
    val controlUrl: String = "",
    val upstream: String = "",
) {
    companion object {
        fun fromJson(o: JsonObj?): TailscaleLocalDto {
            if (o == null) return TailscaleLocalDto()
            return TailscaleLocalDto(
                enabled = o.bool("enabled"),
                hostname = o.str("hostname", "vane-phone").ifBlank { "vane-phone" },
                magicDnsSuffix = o.str("magicDnsSuffix"),
                credentialStored = o.bool("credentialStored"),
                ephemeral = o.bool("ephemeral"),
                acceptRoutes = o.bool("acceptRoutes"),
                exitNode = o.str("exitNode"),
                exitNodeAllowLANAccess = o.bool("exitNodeAllowLANAccess"),
                controlUrl = o.str("controlUrl"),
                upstream = o.str("upstream"),
            )
        }
    }
}

data class WebDAVLocalDto(
    val url: String = "",
    val username: String = "",
    val autoSync: Boolean = false,
    val lastETag: String = "",
    val lastBaseSha256: String = "",
) {
    companion object {
        fun fromJson(o: JsonObj?): WebDAVLocalDto {
            if (o == null) return WebDAVLocalDto()
            return WebDAVLocalDto(
                url = o.str("url"),
                username = o.str("username"),
                autoSync = o.bool("autoSync"),
                lastETag = o.str("lastETag"),
                lastBaseSha256 = o.str("lastBaseSha256"),
            )
        }
    }
}

data class LocalConfigDto(
    val mixedPort: Int = 17890,
    val allowLan: Boolean = false,
    val takeoverEnabled: Boolean = false,
    val takeoverMethod: String = "tun",
    val mode: String = "rule",
    val mainOutbound: String = "auto",
    val selected: Map<String, String> = emptyMap(),
    val splitTunnelMode: String = "exclude",
    val splitTunnelApps: List<String> = emptyList(),
    val tailscale: TailscaleLocalDto = TailscaleLocalDto(),
    val webdav: WebDAVLocalDto = WebDAVLocalDto(),
    val theme: String = "system",
) {
    companion object {
        fun fromJson(o: JsonObj?): LocalConfigDto {
            if (o == null) return LocalConfigDto()
            return LocalConfigDto(
                mixedPort = o.int("mixedPort", 17890),
                allowLan = o.bool("allowLan"),
                takeoverEnabled = o.bool("takeoverEnabled"),
                takeoverMethod = o.str("takeoverMethod", "tun"),
                mode = o.str("mode", "rule").ifBlank { "rule" },
                mainOutbound = o.str("mainOutbound", "auto").ifBlank { "auto" },
                selected = o.stringMap("selected"),
                splitTunnelMode = o.str("splitTunnelMode", "exclude").ifBlank { "exclude" },
                splitTunnelApps = o.stringList("splitTunnelApps"),
                tailscale = TailscaleLocalDto.fromJson(o.obj("tailscale")),
                webdav = WebDAVLocalDto.fromJson(o.obj("webdav")),
                theme = o.str("theme", "system").ifBlank { "system" },
            )
        }
    }
}

data class SpeedSampleDto(
    val timestamp: Long,
    val upBps: Long,
    val downBps: Long,
) {
    companion object {
        fun fromJson(o: JsonObj): SpeedSampleDto = SpeedSampleDto(
            timestamp = o.long("timestamp"),
            upBps = o.long("upBps"),
            downBps = o.long("downBps"),
        )
    }
}

data class TrafficSnapshotDto(
    val upBps: Long = 0L,
    val downBps: Long = 0L,
    val sessionUp: Long = 0L,
    val sessionDown: Long = 0L,
    val todayDate: String = "",
    val todayUp: Long = 0L,
    val todayDown: Long = 0L,
    val history: List<SpeedSampleDto> = emptyList(),
    val activeConns: Int = 0,
) {
    companion object {
        fun fromJson(o: JsonObj?): TrafficSnapshotDto {
            if (o == null) return TrafficSnapshotDto()
            return TrafficSnapshotDto(
                upBps = o.long("upBps"),
                downBps = o.long("downBps"),
                sessionUp = o.long("sessionUp"),
                sessionDown = o.long("sessionDown"),
                todayDate = o.str("todayDate"),
                todayUp = o.long("todayUp"),
                todayDown = o.long("todayDown"),
                history = o.arr("history")?.objects()?.map { SpeedSampleDto.fromJson(it) } ?: emptyList(),
                activeConns = o.int("activeConns"),
            )
        }
    }
}

data class SyncStateDto(
    val configured: Boolean = false,
    val hasSecrets: Boolean = false,
    val baseUrl: String = "",
    val remotePath: String = "",
    val username: String = "",
    val deviceName: String = "",
    val lastBaseSha256: String = "",
    val lastEtag: String = "",
    val lastSyncAt: Long = 0L,
    val lastRemoteDevice: String = "",
    val localSha256: String = "",
) {
    companion object {
        fun fromJson(o: JsonObj?): SyncStateDto {
            if (o == null) return SyncStateDto()
            return SyncStateDto(
                configured = o.bool("configured"),
                hasSecrets = o.bool("hasSecrets"),
                baseUrl = o.str("baseUrl"),
                remotePath = o.str("remotePath"),
                username = o.str("username"),
                deviceName = o.str("deviceName"),
                lastBaseSha256 = o.str("lastBaseSha256"),
                lastEtag = o.str("lastEtag"),
                lastSyncAt = o.long("lastSyncAt"),
                lastRemoteDevice = o.str("lastRemoteDevice"),
                localSha256 = o.str("localSha256"),
            )
        }
    }
}

data class SnapshotDto(
    val version: String = "2.0.0",
    val platform: String = "android",
    val dev: Boolean = false,
    val running: Boolean = false,
    val tunEnabled: Boolean = false,
    val fakeIpEnabled: Boolean = false,
    val tailscaleMode: String = "",
    val mainOutbound: String = "direct",
    val local: LocalConfigDto = LocalConfigDto(),
    val providers: List<ProviderViewDto> = emptyList(),
    val groups: List<GroupViewDto> = emptyList(),
    val nodes: List<NodeStatusDto> = emptyList(),
    val routes: List<RouteViewDto> = emptyList(),
    val ruleTable: RuleTableSummaryDto? = null,
    val warnings: List<String> = emptyList(),
    val traffic: TrafficSnapshotDto = TrafficSnapshotDto(),
    val sync: SyncStateDto = SyncStateDto(),
    val inlineNodeCount: Int = 0,
) {
    /** Distinct active source badges across the compiled node pool (for >=2 source filter bar). */
    val activeSourceBadges: List<String>
        get() {
            val seen = LinkedHashSet<String>()
            for (p in providers) {
                if (p.enabled && p.badge.isNotBlank()) seen.add(p.badge)
            }
            for (n in nodes) {
                if (n.sourceBadge.isNotBlank()) seen.add(n.sourceBadge)
            }
            return seen.toList()
        }

    fun activeProxyTarget(): String {
        val proxyGroup = groups.firstOrNull { it.id.equals("proxy", ignoreCase = true) }
        return proxyGroup?.selected?.ifBlank { local.mainOutbound } ?: local.mainOutbound
    }

    fun displayTargetLabel(targetId: String): String {
        when (targetId.lowercase()) {
            "direct" -> return "直连"
            "block", "reject" -> return "拦截"
            "auto" -> return "全局自动"
            "proxy" -> return "主出口"
        }
        groups.firstOrNull { it.id.equals(targetId, ignoreCase = true) }?.let { return it.name }
        nodes.firstOrNull { it.tag.equals(targetId, ignoreCase = true) || it.id.equals(targetId, ignoreCase = true) }
            ?.let { return VaneFormatters.stripLeadingFlagEmoji(it.name) }
        return targetId
    }

    companion object {
        fun parse(raw: String): SnapshotDto {
            val o = VaneJson.parseObj(raw)
            val cfgObj = o.obj("config")
            val inlineCount = cfgObj?.arr("nodes")?.size ?: 0
            return SnapshotDto(
                version = o.str("version", "2.0.0"),
                platform = o.str("platform", "android"),
                dev = o.bool("dev"),
                running = o.bool("running"),
                tunEnabled = o.bool("tunEnabled"),
                fakeIpEnabled = o.bool("fakeIpEnabled"),
                tailscaleMode = o.str("tailscaleMode"),
                mainOutbound = o.str("mainOutbound", "direct"),
                local = LocalConfigDto.fromJson(o.obj("local")),
                providers = o.arr("providers")?.objects()?.map { ProviderViewDto.fromJson(it) } ?: emptyList(),
                groups = o.arr("groups")?.objects()?.map { GroupViewDto.fromJson(it) } ?: emptyList(),
                nodes = o.arr("nodes")?.objects()?.map { NodeStatusDto.fromJson(it) } ?: emptyList(),
                routes = o.arr("routes")?.objects()?.map { RouteViewDto.fromJson(it) } ?: emptyList(),
                ruleTable = RuleTableSummaryDto.fromJson(o.obj("ruleTable")),
                warnings = o.stringList("warnings"),
                traffic = TrafficSnapshotDto.fromJson(o.obj("traffic")),
                sync = SyncStateDto.fromJson(o.obj("sync")),
                inlineNodeCount = inlineCount,
            )
        }
    }
}

data class TickDto(
    val running: Boolean = false,
    val timestamp: Long = 0L,
    val upBps: Long = 0L,
    val downBps: Long = 0L,
    val sessionUp: Long = 0L,
    val sessionDown: Long = 0L,
    val todayUp: Long = 0L,
    val todayDown: Long = 0L,
    val activeConns: Int = 0,
) {
    companion object {
        fun parse(raw: String): TickDto {
            if (raw.isBlank()) return TickDto()
            return fromJson(VaneJson.parseObj(raw))
        }

        fun fromJson(o: JsonObj?): TickDto {
            if (o == null) return TickDto()
            return TickDto(
                running = o.bool("running"),
                timestamp = o.long("timestamp"),
                upBps = o.long("upBps"),
                downBps = o.long("downBps"),
                sessionUp = o.long("sessionUp"),
                sessionDown = o.long("sessionDown"),
                todayUp = o.long("todayUp"),
                todayDown = o.long("todayDown"),
                activeConns = o.int("activeConns"),
            )
        }
    }
}

data class CoreEventDto(
    val type: String,
    val timestamp: Long = 0L,
    val tick: TickDto? = null,
    val message: String = "",
) {
    companion object {
        fun parse(raw: String): CoreEventDto {
            val o = VaneJson.parseObj(raw)
            return CoreEventDto(
                type = o.str("type"),
                timestamp = o.long("timestamp"),
                tick = o.obj("tick")?.let { TickDto.fromJson(it) },
                message = o.str("message"),
            )
        }
    }
}

data class ConnectionRecordDto(
    val id: String,
    val network: String,
    val protocol: String,
    val inbound: String,
    val source: String,
    val destination: String,
    val domain: String = "",
    val ip: String = "",
    val port: Int = 0,
    val app: String = "",
    val rule: String = "",
    val chains: List<String> = emptyList(),
    val outbound: String = "",
    val upload: Long = 0L,
    val download: Long = 0L,
    val startedAtEpochSec: Long = 0L,
    val closedAtEpochSec: Long = 0L,
    val active: Boolean = true,
) {
    companion object {
        fun fromJson(o: JsonObj): ConnectionRecordDto = ConnectionRecordDto(
            id = o.str("id"),
            network = o.str("network"),
            protocol = o.str("protocol"),
            inbound = o.str("inbound"),
            source = o.str("source"),
            destination = o.str("destination"),
            domain = o.str("domain"),
            ip = o.str("ip"),
            port = o.int("port"),
            app = o.str("app"),
            rule = o.str("rule"),
            chains = o.stringList("chains"),
            outbound = o.str("outbound"),
            upload = o.long("upload"),
            download = o.long("download"),
            startedAtEpochSec = parseIsoEpochSec(o.str("startedAt")),
            closedAtEpochSec = parseIsoEpochSec(o.str("closedAt")),
            active = o.bool("active", true),
        )
    }
}

data class ConnectionsViewDto(
    val active: List<ConnectionRecordDto> = emptyList(),
    val closed: List<ConnectionRecordDto> = emptyList(),
) {
    companion object {
        fun parse(raw: String): ConnectionsViewDto {
            val o = VaneJson.parseObj(raw)
            return ConnectionsViewDto(
                active = o.arr("active")?.objects()?.map { ConnectionRecordDto.fromJson(it) } ?: emptyList(),
                closed = o.arr("closed")?.objects()?.map { ConnectionRecordDto.fromJson(it) } ?: emptyList(),
            )
        }
    }
}

data class SyncConflictDto(
    val remoteDevice: String,
    val remoteUpdatedAt: Long,
    val localSha256: String,
    val remoteSha256: String,
    val baseSha256: String = "",
) {
    companion object {
        fun tryParseError(errMsg: String): SyncConflictDto? {
            val idx = errMsg.indexOf("CONFLICT:")
            if (idx >= 0) {
                val jsonPart = errMsg.substring(idx + "CONFLICT:".length).trim()
                return try {
                    val o = VaneJson.parseObj(jsonPart)
                    SyncConflictDto(
                        remoteDevice = o.str("remoteDevice", "远端设备"),
                        remoteUpdatedAt = o.long("remoteUpdatedAt"),
                        localSha256 = o.str("localSha256"),
                        remoteSha256 = o.str("remoteSha256"),
                        baseSha256 = o.str("baseSha256"),
                    )
                } catch (_: Exception) {
                    SyncConflictDto("远端设备", 0L, "", "")
                }
            }
            if (errMsg.contains("sync: conflict", ignoreCase = true)) {
                return SyncConflictDto("远端设备", 0L, "", "")
            }
            return null
        }
    }
}

const val DEFAULT_TUN_MTU = 1400

data class TunOpenOptionsDto(
    val mtu: Int = DEFAULT_TUN_MTU,
    val autoRoute: Boolean = true,
    val strictRoute: Boolean = false,
    val inet4Address: List<String> = emptyList(),
    val inet6Address: List<String> = emptyList(),
    val inet4Routes: List<String> = emptyList(),
    val inet6Routes: List<String> = emptyList(),
    val dnsServers: List<String> = emptyList(),
    val includePackage: List<String> = emptyList(),
    val excludePackage: List<String> = emptyList(),
    val httpProxyEnabled: Boolean = false,
    val httpProxyServer: String = "",
    val httpProxyPort: Int = 0,
    val httpProxyBypassDomains: List<String> = emptyList(),
) {
    companion object {
        fun parse(raw: String): TunOpenOptionsDto {
            val o = VaneJson.parseObj(raw)
            return TunOpenOptionsDto(
                mtu = o.int("mtu", DEFAULT_TUN_MTU).let { if (it <= 0) DEFAULT_TUN_MTU else it },
                autoRoute = o.bool("autoRoute", true),
                strictRoute = o.bool("strictRoute", false),
                inet4Address = o.stringList("inet4Address"),
                inet6Address = o.stringList("inet6Address"),
                inet4Routes = o.stringList("inet4Routes"),
                inet6Routes = o.stringList("inet6Routes"),
                dnsServers = o.stringList("dnsServers"),
                includePackage = o.stringList("includePackage"),
                excludePackage = o.stringList("excludePackage"),
                httpProxyEnabled = o.bool("httpProxyEnabled", false),
                httpProxyServer = o.str("httpProxyServer", "").trim(),
                httpProxyPort = o.int("httpProxyPort", 0),
                httpProxyBypassDomains = o.stringList("httpProxyBypassDomains"),
            )
        }
    }
}

/**
 * Resolves effective TUN DNS servers for `VpnService.Builder.addDnsServer(...)`.
 * When `opts.dnsServers` is empty (sing-box leaves `tunOptions.DNSServers` empty
 * under custom `platform.Interface`), derives the in-subnet peer address (`addr + 1`,
 * e.g. `172.19.0.1/30` -> `172.19.0.2`, `fdfe:dcba:9876::1/126` -> `fdfe:dcba:9876::2`)
 * so Android `netd` always sends 100% of DNS queries into `tun0` (`hijack-dns` + Fake-IP).
 */
fun resolveEffectiveTunDnsServers(opts: TunOpenOptionsDto): List<String> {
    val explicit = opts.dnsServers
        .map { it.trim() }
        .filter { it.isNotEmpty() }
        .distinct()
    if (explicit.isNotEmpty()) return explicit

    val derived = ArrayList<String>(2)
    derivePeerDnsFromCidrs(opts.inet4Address, expectedByteLen = 4)?.let { derived.add(it) }
    derivePeerDnsFromCidrs(opts.inet6Address, expectedByteLen = 16)?.let { derived.add(it) }
    return derived
}

private fun derivePeerDnsFromCidrs(cidrs: List<String>, expectedByteLen: Int): String? {
    val maxBits = expectedByteLen * 8
    for (raw in cidrs) {
        val clean = raw.trim()
        val slash = clean.indexOf('/')
        if (slash <= 0) continue
        val addrStr = clean.substring(0, slash).trim()
        val prefixBits = clean.substring(slash + 1).trim().toIntOrNull() ?: continue
        if (prefixBits < 0 || prefixBits >= maxBits) continue
        val baseBytes = runCatching { InetAddress.getByName(addrStr).address }.getOrNull() ?: continue
        if (baseBytes.size != expectedByteLen) continue

        val nextBytes = baseBytes.copyOf()
        var carry = 1
        for (i in nextBytes.indices.reversed()) {
            if (carry == 0) break
            val sum = (nextBytes[i].toInt() and 0xFF) + carry
            nextBytes[i] = (sum and 0xFF).toByte()
            carry = sum ushr 8
        }
        if (carry != 0 || !sharesPrefixBits(baseBytes, nextBytes, prefixBits)) continue
        val peerAddr = runCatching { InetAddress.getByAddress(nextBytes).hostAddress }.getOrNull()
        if (!peerAddr.isNullOrBlank()) return peerAddr
    }
    return null
}

private fun sharesPrefixBits(a: ByteArray, b: ByteArray, prefixBits: Int): Boolean {
    val fullBytes = prefixBits / 8
    for (i in 0 until fullBytes) {
        if (a[i] != b[i]) return false
    }
    val remBits = prefixBits % 8
    if (remBits > 0) {
        val mask = (0xFF shl (8 - remBits)) and 0xFF
        if ((a[fullBytes].toInt() and mask) != (b[fullBytes].toInt() and mask)) return false
    }
    return true
}

data class SplitTunnelPlan(
    val useAllowList: Boolean,
    val allowedPackages: List<String>,
    val disallowedPackages: List<String>,
    val fellBackFromEmptyInclude: Boolean = false,
)

/**
 * Computes safe VpnService.Builder application filtering:
 * - Always excludes [selfPackage] so Vane's own sockets never loop back into TUN.
 * - In `include` mode, only installed packages other than [selfPackage] are added via
 *   `addAllowedApplication`; if none of the requested packages are installed on this
 *   device, safely falls back to disallowing [selfPackage] instead of creating a broken
 *   or self-looping tunnel.
 */
fun resolveEffectiveSplitTunnel(
    includePackages: List<String>,
    excludePackages: List<String>,
    installedPackages: Set<String>,
    selfPackage: String,
): SplitTunnelPlan {
    val cleanSelf = selfPackage.trim()
    if (includePackages.isNotEmpty()) {
        val validAllowed = includePackages
            .map { it.trim() }
            .filter { it.isNotEmpty() && it != cleanSelf && installedPackages.contains(it) }
            .distinct()
        return if (validAllowed.isNotEmpty()) {
            SplitTunnelPlan(
                useAllowList = true,
                allowedPackages = validAllowed,
                disallowedPackages = emptyList(),
                fellBackFromEmptyInclude = false,
            )
        } else {
            // Safe fallback when none of the include list apps are installed.
            SplitTunnelPlan(
                useAllowList = false,
                allowedPackages = emptyList(),
                disallowedPackages = listOfNotNull(cleanSelf.takeIf { it.isNotEmpty() }),
                fellBackFromEmptyInclude = true,
            )
        }
    }

    val validDisallowed = buildList {
        if (cleanSelf.isNotEmpty()) add(cleanSelf)
        for (pkg in excludePackages) {
            val t = pkg.trim()
            if (t.isNotEmpty() && t != cleanSelf && installedPackages.contains(t)) {
                add(t)
            }
        }
    }.distinct()

    return SplitTunnelPlan(
        useAllowList = false,
        allowedPackages = emptyList(),
        disallowedPackages = validDisallowed,
        fellBackFromEmptyInclude = false,
    )
}

/**
 * Optimistic UI state holder for instant 0ms node/group selection and mode switching,
 * with deterministic rollback if the underlying Binder/Go RPC fails.
 */
data class OptimisticOverrides(
    val mode: String? = null,
    val selections: Map<String, String> = emptyMap(),
) {
    fun effectiveMode(snapshot: SnapshotDto): String = mode ?: snapshot.local.mode

    fun effectiveSelection(group: GroupViewDto, snapshot: SnapshotDto): String {
        selections[group.id]?.let { return it }
        if (group.selected.isNotBlank()) return group.selected
        if (group.id.equals("proxy", ignoreCase = true)) return snapshot.local.mainOutbound
        return snapshot.local.selected[group.id].orEmpty()
    }

    fun reconcileWith(snapshot: SnapshotDto): OptimisticOverrides {
        val nextMode = mode?.takeIf { !it.equals(snapshot.local.mode, ignoreCase = true) }
        val nextSel = selections.filter { (groupId, targetId) ->
            val grp = snapshot.groups.firstOrNull { it.id.equals(groupId, ignoreCase = true) }
            grp != null && !grp.selected.equals(targetId, ignoreCase = true)
        }
        return OptimisticOverrides(mode = nextMode, selections = nextSel)
    }
}

private fun parseIsoEpochSec(iso: String): Long {
    val t = iso.trim()
    if (t.isEmpty() || t.startsWith("0001-01-01")) return 0L
    return try {
        Instant.parse(t).epochSecond
    } catch (_: Exception) {
        0L
    }
}
