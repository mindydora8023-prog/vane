package dev.vane.data

// The snapshot & local API models, aligned 1:1 with core/api/types.go & desktop/src/api/types.ts.

import org.json.JSONArray
import org.json.JSONObject

/** What this platform can do. The UI hides what it cannot. */
data class PlatformCapabilities(
    val platform: String,
    val systemProxy: Boolean,
    val windowsService: Boolean,
    val uwpLoopback: Boolean,
    val mcp: Boolean,
    val appSplitTunnel: Boolean,
    val vpnConsent: Boolean,
) {
    val isAndroid: Boolean get() = platform == "android"

    companion object {
        val android = PlatformCapabilities(
            platform = "android",
            systemProxy = false,
            windowsService = false,
            uwpLoopback = false,
            mcp = false,
            appSplitTunnel = true,
            vpnConsent = true,
        )

        fun from(json: JSONObject?): PlatformCapabilities {
            if (json == null) return android
            return PlatformCapabilities(
                platform = json.optString("platform", "android"),
                systemProxy = json.optBoolean("systemProxy", false),
                windowsService = json.optBoolean("windowsService", false),
                uwpLoopback = json.optBoolean("uwpLoopback", false),
                mcp = json.optBoolean("mcp", false),
                appSplitTunnel = json.optBoolean("appSplitTunnel", true),
                vpnConsent = json.optBoolean("vpnConsent", true),
            )
        }
    }
}

/** The takeover switch and what it is doing. */
data class Takeover(
    val enabled: Boolean,
    val method: String,
    val engineRunning: Boolean,
    val engineError: String,
    val mixedPort: Int,
    val proxyBackend: String,
    val noSystemProxy: Boolean = false,
) {
    companion object {
        val stopped = Takeover(false, "tun", false, "", 0, "vpn", false)

        fun from(json: JSONObject?): Takeover {
            if (json == null) return stopped
            return Takeover(
                enabled = json.optBoolean("enabled", false),
                method = json.optString("method", "tun").ifEmpty { "tun" },
                engineRunning = json.optBoolean("engineRunning", false),
                engineError = json.optString("engineError", ""),
                mixedPort = json.optInt("mixedPort", 0),
                proxyBackend = json.optString("proxyBackend", "vpn"),
                noSystemProxy = json.optBoolean("noSystemProxy", false),
            )
        }
    }
}

/** One way traffic can reach Vane, with its measured state. */
data class Entry(
    val kind: String,
    val label: String,
    val status: String,
    val detail: String,
    val server: String,
) {
    companion object {
        fun from(json: JSONObject): Entry = Entry(
            kind = json.optString("kind", ""),
            label = json.optString("label", ""),
            status = json.optString("status", "unused"),
            detail = json.optString("detail", ""),
            server = json.optString("server", ""),
        )
    }
}

/** One node source. */
data class Provider(
    val id: String,
    val name: String,
    val kind: String,
    val enabled: Boolean,
    val url: String,
    val links: List<String> = emptyList(),
    val nodeCount: Int,
    val used: Long,
    val total: Long,
    val remaining: Long,
    val expireAt: Long,
    val fetchedAt: Long,
    val lastError: String,
    val hasImportedRouting: Boolean = false,
    val updateHours: Int = 0,
    val dialerProxy: String = "",
) {
    val quotaFraction: Float
        get() = if (total <= 0) 0f else (used.toFloat() / total.toFloat()).coerceIn(0f, 1f)

    companion object {
        fun from(json: JSONObject): Provider {
            val usage = json.optJSONObject("usage")
            return Provider(
                id = json.optString("id"),
                name = json.optString("name"),
                kind = json.optString("kind"),
                enabled = json.optBoolean("enabled", true),
                url = json.optString("url", ""),
                links = json.optJSONArray("links").stringList(),
                nodeCount = json.optInt("nodeCount", 0),
                used = usage?.optLong("used", 0) ?: 0,
                total = usage?.optLong("total", 0) ?: 0,
                remaining = usage?.optLong("remaining", -1) ?: -1,
                expireAt = usage?.optLong("expireAt", 0) ?: 0,
                fetchedAt = json.optLong("fetchedAt", 0),
                lastError = json.optString("lastError", ""),
                hasImportedRouting = json.optBoolean("hasImportedRouting", false),
                updateHours = json.optInt("updateHours", 0),
                dialerProxy = json.optString("dialerProxy", ""),
            )
        }
    }
}

/** One node a route group can choose from. */
data class Node(
    val name: String,
    val provider: String = "",
    val selected: Boolean = false,
    val delay: Int = 0,
    val failed: Boolean = false,
    val refused: Boolean = false,
    val httpStatus: Int = 0,
    val exitCountry: String = "",
    val exitColo: String = "",
    val exitIp: String = "",
    val exitWarp: Boolean = false,
    val exitSource: String = "",
    val exitProbing: Boolean = false,
    val bandwidthBps: Long = 0,
    val bandwidthAt: Long = 0,
    val bandwidthError: String = "",
    val bandwidthProbing: Boolean = false,
) {
    companion object {
        fun from(json: JSONObject): Node = Node(
            name = json.optString("name"),
            provider = json.optString("provider", ""),
            selected = json.optBoolean("selected", false),
            delay = json.optInt("delay", 0),
            failed = json.optBoolean("failed", false),
            refused = json.optBoolean("refused", false),
            httpStatus = json.optInt("httpStatus", 0),
            exitCountry = json.optString("exitCountry", ""),
            exitColo = json.optString("exitColo", ""),
            exitIp = json.optString("exitIp", ""),
            exitWarp = json.optBoolean("exitWarp", false),
            exitSource = json.optString("exitSource", ""),
            exitProbing = json.optBoolean("exitProbing", false),
            bandwidthBps = json.optLong("bandwidthBps", 0),
            bandwidthAt = json.optLong("bandwidthAt", 0),
            bandwidthError = json.optString("bandwidthError", ""),
            bandwidthProbing = json.optBoolean("bandwidthProbing", false),
        )
    }
}

/** One built-in rule set a route group subscribes to. */
data class ServiceItem(val id: String, val name: String) {
    companion object {
        fun from(json: JSONObject): ServiceItem = ServiceItem(
            id = json.optString("id", ""),
            name = json.optString("name", ""),
        )
    }
}

/** One external rule list attached to a route group. */
data class RuleSetItem(
    val id: String,
    val name: String,
    val groupId: String,
    val enabled: Boolean,
    val url: String,
    val ruleCount: Int,
    val skipped: Int,
    val updatedAt: Long,
    val lastError: String,
) {
    companion object {
        fun from(json: JSONObject): RuleSetItem = RuleSetItem(
            id = json.optString("id", ""),
            name = json.optString("name", ""),
            groupId = json.optString("groupId", ""),
            enabled = json.optBoolean("enabled", true),
            url = json.optString("url", ""),
            ruleCount = json.optInt("ruleCount", 0),
            skipped = json.optInt("skipped", 0),
            updatedAt = json.optLong("updatedAt", 0),
            lastError = json.optString("lastError", ""),
        )
    }
}

/** One of the user's own rules. */
data class Rule(
    val id: String,
    val text: String,
    val type: String,
    val value: String,
    val disabled: Boolean,
    val shadowedReason: String,
    val resolve: Boolean = false,
    val drop: Boolean = false,
) {
    companion object {
        fun from(json: JSONObject): Rule = Rule(
            id = json.optString("id"),
            text = json.optString("text"),
            type = json.optString("type", ""),
            value = json.optString("value", ""),
            disabled = json.optBoolean("disabled", false),
            shadowedReason = json.optString("shadowedReason", ""),
            resolve = json.optBoolean("resolve", false),
            drop = json.optBoolean("drop", false),
        )
    }
}

/** Per-app routing rule in local settings. */
data class AppRule(
    val groupId: String,
    val process: String,
    val disabled: Boolean = false,
) {
    companion object {
        fun from(json: JSONObject): AppRule = AppRule(
            groupId = json.optString("groupId", ""),
            process = json.optString("process", ""),
            disabled = json.optBoolean("disabled", false),
        )
    }
}

/** One route group: what it recognises and where it sends it. */
data class Route(
    val id: String,
    val name: String,
    val action: String,
    val policy: String,
    val outbound: String,
    val ruleCount: Int,
    val nodes: List<Node>,
    val currentNode: String,
    val currentDelay: Int,
    val failedNodes: Int,
    val locked: Boolean,
    val lockEffective: Boolean,
    val lockWarning: String,
    val services: List<ServiceItem> = emptyList(),
    val rules: List<Rule> = emptyList(),
    val ruleSets: List<RuleSetItem> = emptyList(),
    val builtin: Boolean = false,
    val rejectDrop: Boolean = false,
    val targetUrl: String = "",
    val selectionMode: String = "all",
    val selectedNodes: List<String> = emptyList(),
    val poolNodes: List<Node> = emptyList(),
    val includeFilter: String = "",
    val excludeFilter: String = "",
    val filterRegex: Boolean = false,
    val providerFilter: List<String> = emptyList(),
    val matchedNodes: Int = 0,
    val expectedStatus: String = "",
    val refusedStatus: String = "",
) {
    val isProxy: Boolean get() = action == "proxy"

    companion object {
        fun from(json: JSONObject): Route = Route(
            id = json.optString("id"),
            name = json.optString("name"),
            action = json.optString("action"),
            policy = json.optString("policy"),
            outbound = json.optString("outbound", ""),
            ruleCount = json.optInt("ruleCount", 0),
            nodes = json.optJSONArray("nodes").objects { Node.from(it) },
            currentNode = json.optString("currentNode", ""),
            currentDelay = json.optInt("currentDelay", 0),
            failedNodes = json.optInt("failedNodes", 0),
            locked = json.optBoolean("locked", false),
            lockEffective = json.optBoolean("lockEffective", false),
            lockWarning = json.optString("lockWarning", ""),
            services = json.optJSONArray("services").objects { ServiceItem.from(it) },
            rules = json.optJSONArray("rules").objects { Rule.from(it) },
            ruleSets = json.optJSONArray("ruleSets").objects { RuleSetItem.from(it) },
            builtin = json.optBoolean("builtin", false),
            rejectDrop = json.optBoolean("rejectDrop", false),
            targetUrl = json.optString("targetUrl", ""),
            selectionMode = json.optString("selectionMode", "all").ifEmpty { "all" },
            selectedNodes = json.optJSONArray("selectedNodes").stringList(),
            poolNodes = json.optJSONArray("poolNodes").objects { Node.from(it) },
            includeFilter = json.optString("includeFilter", ""),
            excludeFilter = json.optString("excludeFilter", ""),
            filterRegex = json.optBoolean("filterRegex", false),
            providerFilter = json.optJSONArray("providerFilter").stringList(),
            matchedNodes = json.optInt("matchedNodes", 0),
            expectedStatus = json.optString("expectedStatus", ""),
            refusedStatus = json.optString("refusedStatus", ""),
        )
    }
}

/** A live preview of a route group's node filter, from the core. */
data class RouteFilterPreview(
    val total: Int,
    val matched: Int,
    val sample: List<String>,
    val known: Boolean,
    val missing: List<String>,
    val error: String,
) {
    fun blocksSave(hasFilter: Boolean): Boolean =
        known && total > 0 && matched == 0 && hasFilter

    companion object {
        fun from(json: JSONObject?): RouteFilterPreview {
            if (json == null) return RouteFilterPreview(0, 0, emptyList(), false, emptyList(), "")
            return RouteFilterPreview(
                total = json.optInt("total", 0),
                matched = json.optInt("matched", 0),
                sample = json.optJSONArray("sample").stringList(),
                known = json.optBoolean("known", false),
                missing = json.optJSONArray("missing").stringList(),
                error = json.optString("error", ""),
            )
        }
    }
}

/** One throughput sample. */
data class SpeedSample(val ts: Long, val downBps: Long, val upBps: Long)

/** Today's and this run's totals plus live connection count. */
data class Counters(
    val upToday: Long,
    val downToday: Long,
    val upRun: Long = 0,
    val downRun: Long = 0,
    val activeConns: Int = 0,
) {
    companion object {
        val zero = Counters(0, 0, 0, 0, 0)

        fun from(json: JSONObject?): Counters = Counters(
            upToday = json?.optLong("upToday", 0) ?: 0,
            downToday = json?.optLong("downToday", 0) ?: 0,
            upRun = json?.optLong("upRun", 0) ?: 0,
            downRun = json?.optLong("downRun", 0) ?: 0,
            activeConns = json?.optInt("activeConns", 0) ?: 0,
        )
    }
}

/** An alert. */
data class Alert(
    val code: String,
    val severity: String,
    val message: String,
    val action: String,
    val groupId: String = "",
) {
    companion object {
        fun from(json: JSONObject): Alert = Alert(
            code = json.optString("code"),
            severity = json.optString("severity", "info"),
            message = json.optString("message"),
            action = json.optString("action", ""),
            groupId = json.optString("groupId", ""),
        )
    }
}

/** A sync conflict, which the user settles by keeping one side. */
data class SyncConflict(
    val remoteDevice: String,
    val remoteTime: Long,
    val localHash: String = "",
    val remoteHash: String = "",
)

/** Result of a manual or conflict-resolution sync run. */
data class SyncRunReply(
    val ok: Boolean,
    val pulled: Boolean,
) {
    companion object {
        fun from(json: JSONObject): SyncRunReply = SyncRunReply(
            ok = json.optBoolean("ok", true),
            pulled = json.optBoolean("pulled", false),
        )
    }
}

/** Result of restoring from WebDAV backup. */
data class SyncRestoreReply(
    val ok: Boolean,
    val applied: Boolean,
) {
    companion object {
        fun from(json: JSONObject): SyncRestoreReply = SyncRestoreReply(
            ok = json.optBoolean("ok", true),
            applied = json.optBoolean("applied", true),
        )
    }
}

/** The WebDAV sync state. */
data class SyncState(
    val configured: Boolean,
    val status: String,
    val message: String,
    val lastSyncAt: Long,
    val canUndo: Boolean,
    val conflict: SyncConflict?,
    val remoteHash: String = "",
    val baseHash: String = "",
) {
    companion object {
        val empty = SyncState(false, "not-configured", "", 0, false, null)

        fun from(json: JSONObject?): SyncState {
            if (json == null) return empty
            val conflictJson = json.optJSONObject("conflict")
            return SyncState(
                configured = json.optBoolean("configured", false),
                status = json.optString("status", "not-configured"),
                message = json.optString("lastMessage", "").ifEmpty { json.optString("message", "") },
                lastSyncAt = json.optLong("lastSyncAt", 0),
                canUndo = json.optBoolean("canUndo", false),
                conflict = conflictJson?.let {
                    SyncConflict(
                        remoteDevice = it.optString("remoteDevice", ""),
                        remoteTime = it.optLong("remoteTime", 0),
                        localHash = it.optString("localHash", ""),
                        remoteHash = it.optString("remoteHash", ""),
                    )
                },
                remoteHash = json.optString("remoteHash", ""),
                baseHash = json.optString("baseHash", ""),
            )
        }
    }
}

/** The sync setup, without secrets: presence only. */
data class SyncConfig(
    val configured: Boolean,
    val url: String,
    val remotePath: String,
    val username: String,
    val deviceName: String,
    val autoSync: Boolean,
    val hasPassword: Boolean,
    val hasPassphrase: Boolean,
    val backend: String,
) {
    companion object {
        val empty = SyncConfig(false, "", "", "", "", false, false, false, "android-keystore")

        fun from(json: JSONObject?): SyncConfig {
            if (json == null) return empty
            return SyncConfig(
                configured = json.optBoolean("configured", false),
                url = json.optString("url", ""),
                remotePath = json.optString("remotePath", ""),
                username = json.optString("username", ""),
                deviceName = json.optString("deviceName", ""),
                autoSync = json.optBoolean("autoSync", false),
                hasPassword = json.optBoolean("hasPassword", false),
                hasPassphrase = json.optBoolean("hasPassphrase", false),
                backend = json.optString("backend", "android-keystore"),
            )
        }
    }
}

/** One difference between the local config and the cloud backup. */
data class SyncDiffItem(
    val section: String,
    val kind: String,
    val name: String,
    val localSummary: String,
    val remoteSummary: String,
) {
    companion object {
        fun from(json: JSONObject): SyncDiffItem = SyncDiffItem(
            section = json.optString("section", ""),
            kind = json.optString("kind", ""),
            name = json.optString("name", ""),
            localSummary = json.optString("localSummary", ""),
            remoteSummary = json.optString("remoteSummary", ""),
        )
    }
}

/** Counts of diff items by change kind. */
data class SyncDiffSummary(
    val added: Int,
    val changed: Int,
    val removed: Int,
) {
    companion object {
        val empty = SyncDiffSummary(0, 0, 0)

        fun from(json: JSONObject?): SyncDiffSummary {
            if (json == null) return empty
            return SyncDiffSummary(
                added = json.optInt("added", 0),
                changed = json.optInt("changed", 0),
                removed = json.optInt("removed", 0),
            )
        }
    }
}

/** Remote backup metadata and diff against local shared configuration. */
data class SyncRestorePreview(
    val found: Boolean,
    val same: Boolean,
    val remoteDevice: String,
    val remoteTime: Long,
    val summary: SyncDiffSummary,
    val items: List<SyncDiffItem>,
    val localHash: String = "",
    val remoteHash: String = "",
) {
    companion object {
        val empty = SyncRestorePreview(false, false, "", 0L, SyncDiffSummary.empty, emptyList())

        fun from(json: JSONObject?): SyncRestorePreview {
            if (json == null) return empty
            return SyncRestorePreview(
                found = json.optBoolean("found", false),
                same = json.optBoolean("same", false),
                remoteDevice = json.optString("remoteDevice", ""),
                remoteTime = json.optLong("remoteTime", 0L),
                summary = SyncDiffSummary.from(json.optJSONObject("summary")),
                items = json.optJSONArray("items").objects { SyncDiffItem.from(it) },
                localHash = json.optString("localHash", ""),
                remoteHash = json.optString("remoteHash", ""),
            )
        }
    }
}

/** The machine's own network (LAN & overlay), matching core/api/DevNetView. */
data class DevNet(
    val enabled: Boolean,
    val tailscaleRunning: Boolean,
    val tailscaleSuffix: String,
    val peerCount: Int,
    val lanBypassCount: Int,
    val ruleCount: Int,
    val bypass: List<String> = emptyList(),
    val rules: List<String> = emptyList(),
) {
    companion object {
        val empty = DevNet(false, false, "", 0, 0, 0, emptyList(), emptyList())

        fun from(json: JSONObject?): DevNet {
            if (json == null) return empty
            return DevNet(
                enabled = json.optBoolean("enabled", false),
                tailscaleRunning = json.optBoolean("tailscaleRunning", false),
                tailscaleSuffix = json.optString("tailscaleSuffix", ""),
                peerCount = json.optInt("peerCount", 0),
                lanBypassCount = json.optInt("lanBypassCount", 0),
                ruleCount = json.optInt("ruleCount", 0),
                bypass = json.optJSONArray("bypass").stringList(),
                rules = json.optJSONArray("rules").stringList(),
            )
        }
    }
}

/** The phone's own Tailscale client, as the snapshot carries it. */
data class Tailnet(
    val supported: Boolean,
    val enabled: Boolean,
    val hostname: String,
    val suffix: String,
    val credentialStored: Boolean,
    val active: Boolean,
    val error: String,
) {
    companion object {
        val empty = Tailnet(
            supported = false,
            enabled = false,
            hostname = "",
            suffix = "",
            credentialStored = false,
            active = false,
            error = "",
        )

        fun from(json: JSONObject?): Tailnet {
            if (json == null) return empty
            return Tailnet(
                supported = json.optBoolean("supported", false),
                enabled = json.optBoolean("enabled", false),
                hostname = json.optString("hostname", ""),
                suffix = json.optString("suffix", ""),
                credentialStored = json.optBoolean("credentialStored", false),
                active = json.optBoolean("active", false),
                error = json.optString("error", ""),
            )
        }
    }
}

/** The tailnet plus MagicDNS status. */
data class TailnetStatus(
    val tailnet: Tailnet,
    val status: String,
    val selfIp: String,
    val needsTunnelRebuild: Boolean,
) {
    val running: Boolean get() = status == "running"

    companion object {
        val empty = TailnetStatus(Tailnet.empty, "unsupported", "", false)

        fun from(json: JSONObject?): TailnetStatus {
            if (json == null) return empty
            return TailnetStatus(
                tailnet = Tailnet.from(json),
                status = json.optString("status", "off"),
                selfIp = json.optString("selfIp", ""),
                needsTunnelRebuild = json.optBoolean("needsTunnelRebuild", false),
            )
        }
    }
}

/** The device-only settings, without secrets. */
data class LocalSettings(
    val mixedPort: Int,
    val allowLan: Boolean,
    val mode: String,
    val tunStrictDns: Boolean,
    val themeOverride: String,
    val appRules: List<AppRule>,
    val splitTunnelMode: String,
    val excludedApps: List<String>,
    val includedApps: List<String>,
    val takeoverMethod: String = "tun",
) {
    val activeApps: List<String>
        get() = if (splitTunnelMode == "include") includedApps else excludedApps

    companion object {
        val defaults = LocalSettings(
            mixedPort = 17890,
            allowLan = false,
            mode = "rule",
            tunStrictDns = true,
            themeOverride = "",
            appRules = emptyList(),
            splitTunnelMode = "exclude",
            excludedApps = emptyList(),
            includedApps = emptyList(),
            takeoverMethod = "tun",
        )

        fun from(json: JSONObject?): LocalSettings {
            if (json == null) return defaults
            return LocalSettings(
                mixedPort = json.optInt("mixedPort", 17890),
                allowLan = json.optBoolean("allowLan", false),
                mode = json.optString("mode", "rule"),
                tunStrictDns = json.optBoolean("tunStrictDns", true),
                themeOverride = json.optString("themeOverride", ""),
                appRules = json.optJSONArray("appRules").objects { AppRule.from(it) },
                splitTunnelMode = json.optString("splitTunnelMode", "exclude").ifEmpty { "exclude" },
                excludedApps = json.optJSONArray("excludedApps").stringList(),
                includedApps = json.optJSONArray("includedApps").stringList(),
                takeoverMethod = json.optString("takeoverMethod", "tun").ifEmpty { "tun" },
            )
        }
    }
}

/** The synced preferences. */
data class GeneralPrefs(
    val speedTestIntervalSec: Int,
    val speedTestConcurrency: Int,
    val logLevel: String,
    val theme: String,
    val language: String,
    val autoUpdateAssets: Boolean = true,
    val autoAvoidBadExit: String = "",
) {
    companion object {
        val defaults = GeneralPrefs(
            speedTestIntervalSec = 300,
            speedTestConcurrency = 8,
            logLevel = "warning",
            theme = "system",
            language = "zh-Hans",
            autoUpdateAssets = true,
            autoAvoidBadExit = "",
        )

        fun from(json: JSONObject?): GeneralPrefs {
            if (json == null) return defaults
            return GeneralPrefs(
                speedTestIntervalSec = json.optInt("speedTestIntervalSec", 300),
                speedTestConcurrency = json.optInt("speedTestConcurrency", 8),
                logLevel = json.optString("logLevel", "warning"),
                theme = json.optString("theme", "system"),
                language = json.optString("language", "zh-Hans"),
                autoUpdateAssets = json.optBoolean("autoUpdateAssets", true),
                autoAvoidBadExit = json.optString("autoAvoidBadExit", ""),
            )
        }
    }
}

/** Both settings documents. */
data class Settings(val general: GeneralPrefs, val local: LocalSettings) {
    companion object {
        val defaults = Settings(GeneralPrefs.defaults, LocalSettings.defaults)

        fun from(json: JSONObject?): Settings {
            if (json == null) return defaults
            return Settings(
                general = GeneralPrefs.from(json.optJSONObject("general")),
                local = LocalSettings.from(json.optJSONObject("local")),
            )
        }
    }
}

/** One live connection. */
data class Connection(
    val id: String,
    val host: String,
    val rule: String,
    val rulePayload: String,
    val chains: List<String>,
    val chain: String,
    val down: Long,
    val up: Long,
    val process: String,
    val network: String,
    val destIp: String = "",
    val destPort: String = "",
    val routeGroup: String = "",
    val sourceIp: String = "",
    val started: Long = 0,
) {
    companion object {
        fun from(json: JSONObject): Connection {
            val chains = json.optJSONArray("chains").stringList()
            return Connection(
                id = json.optString("id"),
                host = json.optString("host", ""),
                rule = json.optString("rule", ""),
                rulePayload = json.optString("rulePayload", ""),
                chains = chains,
                chain = chains.joinToString(" → "),
                down = json.optLong("download", 0),
                up = json.optLong("upload", 0),
                process = json.optString("process", ""),
                network = json.optString("network", ""),
                destIp = json.optString("destIp", ""),
                destPort = json.optString("destPort", ""),
                routeGroup = json.optString("routeGroup", ""),
                sourceIp = json.optString("sourceIp", ""),
                started = json.optLong("started", 0),
            )
        }
    }
}

/** One entry in the rolling connection history ledger (live, closed, short-lived, or failed). */
data class ConnectionHistoryItem(
    val id: String,
    val upload: Long,
    val download: Long,
    val started: Long,
    val closedAt: Long,
    val durationMs: Long,
    val active: Boolean,
    val chains: List<String>,
    val chain: String,
    val rule: String,
    val rulePayload: String,
    val network: String,
    val host: String,
    val destIp: String,
    val destPort: String,
    val process: String,
    val routeGroup: String,
    val sourceIp: String,
    val error: String,
    val source: String,
) {
    companion object {
        fun from(json: JSONObject): ConnectionHistoryItem {
            val chains = json.optJSONArray("chains").stringList()
            return ConnectionHistoryItem(
                id = json.optString("id"),
                upload = json.optLong("upload", 0),
                download = json.optLong("download", 0),
                started = json.optLong("started", 0),
                closedAt = json.optLong("closedAt", 0),
                durationMs = json.optLong("durationMs", 0),
                active = json.optBoolean("active", false),
                chains = chains,
                chain = chains.joinToString(" → "),
                rule = json.optString("rule", ""),
                rulePayload = json.optString("rulePayload", ""),
                network = json.optString("network", ""),
                host = json.optString("host", ""),
                destIp = json.optString("destIp", ""),
                destPort = json.optString("destPort", ""),
                process = json.optString("process", ""),
                routeGroup = json.optString("routeGroup", ""),
                sourceIp = json.optString("sourceIp", ""),
                error = json.optString("error", ""),
                source = json.optString("source", ""),
            )
        }
    }
}

/** The connections page: totals and the rows. */
data class Connections(val items: List<Connection>, val upTotal: Long, val downTotal: Long) {
    companion object {
        val empty = Connections(emptyList(), 0, 0)

        fun from(json: JSONObject?): Connections {
            if (json == null) return empty
            return Connections(
                items = json.optJSONArray("items").objects { Connection.from(it) },
                upTotal = json.optLong("upTotal", 0),
                downTotal = json.optLong("downTotal", 0),
            )
        }
    }
}

/** One log line. */
data class LogLine(val ts: Long = 0, val level: String, val payload: String) {
    companion object {
        fun from(json: JSONObject): LogLine = LogLine(
            ts = json.optLong("ts", 0),
            level = json.optString("level", "info"),
            payload = json.optString("payload", ""),
        )
    }

    fun render(): String = if (level.isEmpty()) payload else "[$level] $payload"
}

/** Measured exit location and Cloudflare/WARP check result for one node. */
data class ExitProbeResult(
    val node: String,
    val country: String,
    val colo: String,
    val ip: String,
    val warp: Boolean,
    val source: String,
    val at: Long,
) {
    companion object {
        fun from(json: JSONObject): ExitProbeResult = ExitProbeResult(
            node = json.optString("node", ""),
            country = json.optString("country", ""),
            colo = json.optString("colo", ""),
            ip = json.optString("ip", ""),
            warp = json.optBoolean("warp", false),
            source = json.optString("source", "unknown"),
            at = json.optLong("at", 0),
        )
    }
}

/** Batch exit verification result. */
data class ExitBatchResult(val results: List<ExitProbeResult>, val failed: Int) {
    companion object {
        fun from(json: JSONObject): ExitBatchResult = ExitBatchResult(
            results = json.optJSONArray("results").objects { ExitProbeResult.from(it) },
            failed = json.optInt("failed", 0),
        )
    }
}

/** Live per-route summary from a 1Hz WebSocket tick. */
data class TickRoute(val node: String, val delay: Int, val failedNodes: Int) {
    companion object {
        fun from(json: JSONObject): TickRoute = TickRoute(
            node = json.optString("node", ""),
            delay = json.optInt("delay", 0),
            failedNodes = json.optInt("failedNodes", 0),
        )
    }
}

/** High-frequency 1Hz telemetry isolated from heavy route/provider state. */
data class VaneTickState(
    val speed: List<SpeedSample> = emptyList(),
    val counters: Counters = Counters.zero,
    val routeNodes: Map<String, TickRoute> = emptyMap(),
)

/** Where a hostname would go. */
data class RuleTest(
    val host: String,
    val groupName: String,
    val action: String,
    val outbound: String,
    val matchedRule: String,
    val note: String,
    val groupId: String = "",
    val matchedSource: String = "",
) {
    companion object {
        fun from(json: JSONObject?): RuleTest? {
            if (json == null) return null
            val matched = json.optJSONObject("matched")
            return RuleTest(
                host = json.optString("host", ""),
                groupName = json.optString("groupName", ""),
                action = json.optString("action", ""),
                outbound = json.optString("outbound", ""),
                matchedRule = matched?.optString("rule", "") ?: "",
                note = json.optString("note", ""),
                groupId = json.optString("groupId", ""),
                matchedSource = matched?.optString("source", "") ?: "",
            )
        }
    }
}

/** One DNS record returned by GET /v1/dns/query. */
data class DNSQueryRecord(
    val name: String = "",
    val type: Int = 0,
    val ttl: Int = 0,
    val data: String = "",
) {
    companion object {
        fun from(json: JSONObject): DNSQueryRecord = DNSQueryRecord(
            name = json.optString("name", ""),
            type = json.optInt("type", 0),
            ttl = json.optInt("ttl", 0),
            data = json.optString("data", ""),
        )
    }
}

/** Response of GET /v1/dns/query. */
data class DNSQueryResult(
    val name: String = "",
    val type: String = "A",
    val status: Int = 0,
    val answers: List<DNSQueryRecord> = emptyList(),
    val isFakeIp: Boolean = false,
) {
    companion object {
        fun from(json: JSONObject?): DNSQueryResult? {
            if (json == null) return null
            return DNSQueryResult(
                name = json.optString("name", ""),
                type = json.optString("type", "A"),
                status = json.optInt("status", 0),
                answers = json.optJSONArray("answers").objects { DNSQueryRecord.from(it) },
                isFakeIp = json.optBoolean("isFakeIp", false),
            )
        }
    }
}

/** Online rule-data refresh status. */
data class RuleAssets(
    val totalCount: Int = 0,
    val overrideCount: Int = 0,
    val updating: Boolean = false,
    val lastCheckedAt: Long = 0,
    val lastUpdatedAt: Long = 0,
    val lastError: String = "",
) {
    companion object {
        val empty = RuleAssets()

        fun from(json: JSONObject?): RuleAssets {
            if (json == null) return empty
            return RuleAssets(
                totalCount = json.optInt("totalCount", 0),
                overrideCount = json.optInt("overrideCount", 0),
                updating = json.optBoolean("updating", false),
                lastCheckedAt = json.optLong("lastCheckedAt", 0),
                lastUpdatedAt = json.optLong("lastUpdatedAt", 0),
                lastError = json.optString("lastError", ""),
            )
        }
    }
}

/** Result of one rule-data refresh. */
data class RuleAssetsUpdateResult(
    val checked: Int = 0,
    val updated: Int = 0,
    val unchanged: Int = 0,
    val failed: Int = 0,
    val updatedAt: Long = 0,
    val error: String = "",
) {
    companion object {
        fun from(json: JSONObject): RuleAssetsUpdateResult = RuleAssetsUpdateResult(
            checked = json.optInt("checked", 0),
            updated = json.optInt("updated", 0),
            unchanged = json.optInt("unchanged", 0),
            failed = json.optInt("failed", 0),
            updatedAt = json.optLong("updatedAt", 0),
            error = json.optString("error", ""),
        )
    }
}

/** Live progress of a running download-bandwidth probe. */
data class BandwidthProbeStatus(
    val running: Boolean = false,
    val groupId: String = "",
    val current: String = "",
    val completed: Int = 0,
    val total: Int = 0,
) {
    companion object {
        val idle = BandwidthProbeStatus()

        fun from(json: JSONObject?): BandwidthProbeStatus {
            if (json == null) return idle
            return BandwidthProbeStatus(
                running = json.optBoolean("running", false),
                groupId = json.optString("groupId", ""),
                current = json.optString("current", ""),
                completed = json.optInt("completed", 0),
                total = json.optInt("total", 0),
            )
        }
    }
}

/** One node's bandwidth measurement. */
data class BandwidthProbeItem(
    val node: String,
    val bytesPerSec: Long,
    val bytes: Long,
    val durationMs: Long,
    val testedAt: Long,
    val error: String = "",
) {
    companion object {
        fun from(json: JSONObject): BandwidthProbeItem = BandwidthProbeItem(
            node = json.optString("node", ""),
            bytesPerSec = json.optLong("bytesPerSec", 0),
            bytes = json.optLong("bytes", 0),
            durationMs = json.optLong("durationMs", 0),
            testedAt = json.optLong("testedAt", 0),
            error = json.optString("error", ""),
        )
    }
}

/** Result of a finished or cancelled bandwidth probe run. */
data class BandwidthProbeResult(
    val results: List<BandwidthProbeItem>,
    val cancelled: Boolean,
    val failed: Int,
) {
    companion object {
        fun from(json: JSONObject): BandwidthProbeResult = BandwidthProbeResult(
            results = json.optJSONArray("results").objects { BandwidthProbeItem.from(it) },
            cancelled = json.optBoolean("cancelled", false),
            failed = json.optInt("failed", 0),
        )
    }
}

/** The whole first screen snapshot. */
data class VaneSnapshot(
    val instanceId: String,
    val revision: Long,
    val version: String,
    val health: String,
    val alerts: List<Alert>,
    val capabilities: PlatformCapabilities,
    val takeover: Takeover,
    val mode: String,
    val entries: List<Entry>,
    val providers: List<Provider>,
    val routes: List<Route>,
    val serviceCatalog: List<ServiceItem> = emptyList(),
    val counters: Counters,
    val speed: List<SpeedSample>,
    val sync: SyncState,
    val devnet: DevNet,
    val tailnet: Tailnet,
    val lockEffective: Boolean,
    val lockWarning: String,
    val importedRouting: String = "",
    val generatedAt: Long = 0,
    val ruleAssets: RuleAssets = RuleAssets.empty,
    val bandwidthProbe: BandwidthProbeStatus = BandwidthProbeStatus.idle,
) {
    companion object {
        val empty = VaneSnapshot(
            instanceId = "",
            revision = 0,
            version = "",
            health = "untaken",
            alerts = emptyList(),
            capabilities = PlatformCapabilities.android,
            takeover = Takeover.stopped,
            mode = "rule",
            entries = emptyList(),
            providers = emptyList(),
            routes = emptyList(),
            serviceCatalog = emptyList(),
            counters = Counters.zero,
            speed = emptyList(),
            sync = SyncState.empty,
            devnet = DevNet.empty,
            tailnet = Tailnet.empty,
            lockEffective = false,
            lockWarning = "",
            importedRouting = "",
            generatedAt = 0,
            ruleAssets = RuleAssets.empty,
            bandwidthProbe = BandwidthProbeStatus.idle,
        )

        fun from(json: JSONObject): VaneSnapshot = VaneSnapshot(
            instanceId = json.optString("instanceId"),
            revision = json.optLong("revision", 0),
            version = json.optString("version", ""),
            health = json.optString("health", "untaken"),
            alerts = json.optJSONArray("alerts").objects { Alert.from(it) },
            capabilities = PlatformCapabilities.from(json.optJSONObject("capabilities")),
            takeover = Takeover.from(json.optJSONObject("takeover")),
            mode = json.optString("mode", "rule"),
            entries = json.optJSONArray("entries").objects { Entry.from(it) },
            providers = json.optJSONArray("providers").objects { Provider.from(it) },
            routes = json.optJSONArray("routes").objects { Route.from(it) },
            serviceCatalog = json.optJSONArray("serviceCatalog").objects { ServiceItem.from(it) },
            counters = Counters.from(json.optJSONObject("counters")),
            speed = json.optJSONArray("speed").objects {
                SpeedSample(it.optLong("ts", 0), it.optLong("downBps", 0), it.optLong("upBps", 0))
            },
            sync = SyncState.from(json.optJSONObject("sync")),
            devnet = DevNet.from(json.optJSONObject("devnet")),
            tailnet = Tailnet.from(json.optJSONObject("tailnet")),
            lockEffective = json.optBoolean("lockEffective", false),
            lockWarning = json.optString("lockWarning", ""),
            importedRouting = json.optString("importedRouting", ""),
            generatedAt = json.optLong("generatedAt", 0),
            ruleAssets = RuleAssets.from(json.optJSONObject("ruleAssets")),
            bandwidthProbe = BandwidthProbeStatus.from(json.optJSONObject("bandwidthProbe")),
        )
    }
}

/** One installed app, as the split-tunnel picker lists it. */
data class InstalledApp(val packageName: String, val label: String, val system: Boolean)

internal inline fun <T> JSONArray?.objects(read: (JSONObject) -> T): List<T> {
    if (this == null) return emptyList()
    val out = ArrayList<T>(length())
    for (index in 0 until length()) {
        optJSONObject(index)?.let { out.add(read(it)) }
    }
    return out
}

internal fun JSONArray?.stringList(): List<String> {
    if (this == null) return emptyList()
    val out = ArrayList<String>(length())
    for (index in 0 until length()) {
        val value = optString(index, "").trim()
        if (value.isNotEmpty()) out.add(value)
    }
    return out
}
