package dev.vane.data

// The snapshot, as the Android UI reads it.
//
// One set of data classes for the whole app, parsed once per message. The shapes mirror
// core/api, and the desktop's types.ts mirrors the same document - the three are meant to
// say the same thing, and the Go contract test is what keeps two of them honest.
//
// Everything the UI must distinguish is non-nullable: a missing health or a missing list is
// a bug in the core, not a state a page should have to render. The two places where absence
// means something real - a conflict that is not happening, a subscription that never
// reported a quota - carry their own explicit shapes.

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
        /** The conservative default before the first snapshot arrives: nothing claimed. */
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
) {
    companion object {
        val stopped = Takeover(false, "tun", false, "", 0, "vpn")

        fun from(json: JSONObject?): Takeover {
            if (json == null) return stopped
            return Takeover(
                enabled = json.optBoolean("enabled", false),
                // Android has one mechanism. A missing method reads as tun rather than as
                // the Windows default, because "system-proxy" on this device is never a
                // fact.
                method = json.optString("method", "tun").ifEmpty { "tun" },
                engineRunning = json.optBoolean("engineRunning", false),
                engineError = json.optString("engineError", ""),
                mixedPort = json.optInt("mixedPort", 0),
                proxyBackend = json.optString("proxyBackend", "vpn"),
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
    val nodeCount: Int,
    val used: Long,
    val total: Long,
    val remaining: Long,
    val expireAt: Long,
    val fetchedAt: Long,
    val lastError: String,
    val updateHours: Int,
) {
    /** 0 when the server reported no quota, which the bar draws as empty rather than full. */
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
                nodeCount = json.optInt("nodeCount", 0),
                used = usage?.optLong("used", 0) ?: 0,
                total = usage?.optLong("total", 0) ?: 0,
                remaining = usage?.optLong("remaining", -1) ?: -1,
                expireAt = usage?.optLong("expireAt", 0) ?: 0,
                fetchedAt = json.optLong("fetchedAt", 0),
                lastError = json.optString("lastError", ""),
                updateHours = json.optInt("updateHours", 0),
            )
        }
    }
}

/** One node a route group can choose from. */
data class Node(
    val name: String,
    val selected: Boolean,
    val delay: Int,
    val failed: Boolean,
    val refused: Boolean,
    val httpStatus: Int,
    val exitCountry: String,
    val exitColo: String,
) {
    companion object {
        fun from(json: JSONObject): Node = Node(
            name = json.optString("name"),
            selected = json.optBoolean("selected", false),
            delay = json.optInt("delay", 0),
            failed = json.optBoolean("failed", false),
            refused = json.optBoolean("refused", false),
            httpStatus = json.optInt("httpStatus", 0),
            exitCountry = json.optString("exitCountry", ""),
            exitColo = json.optString("exitColo", ""),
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
) {
    companion object {
        fun from(json: JSONObject): Rule = Rule(
            id = json.optString("id"),
            text = json.optString("text"),
            type = json.optString("type", ""),
            value = json.optString("value", ""),
            disabled = json.optBoolean("disabled", false),
            shadowedReason = json.optString("shadowedReason", ""),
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
    val rules: List<Rule>,
    val targetUrl: String,
    val selectionMode: String = "all",
    val selectedNodes: List<String> = emptyList(),
    val poolNodes: List<Node> = emptyList(),
    val includeFilter: String = "",
    val excludeFilter: String = "",
    val filterRegex: Boolean = false,
    val providerFilter: List<String> = emptyList(),
    val matchedNodes: Int = 0,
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
            rules = json.optJSONArray("rules").objects { Rule.from(it) },
            targetUrl = json.optString("targetUrl", ""),
            selectionMode = json.optString("selectionMode", "all").ifEmpty { "all" },
            selectedNodes = json.optJSONArray("selectedNodes").stringList(),
            poolNodes = json.optJSONArray("poolNodes").objects { Node.from(it) },
            includeFilter = json.optString("includeFilter", ""),
            excludeFilter = json.optString("excludeFilter", ""),
            filterRegex = json.optBoolean("filterRegex", false),
            providerFilter = json.optJSONArray("providerFilter").stringList(),
            matchedNodes = json.optInt("matchedNodes", 0),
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
    /** A known zero-hit result is the state the editor must refuse to save. */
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

/** One throughput sample. The core names the fields ts/upBps/downBps. */
data class SpeedSample(val ts: Long, val downBps: Long, val upBps: Long)

/** Today's totals and the live connection count. */
data class Counters(val upToday: Long, val downToday: Long, val activeConns: Int) {
    companion object {
        val zero = Counters(0, 0, 0)

        fun from(json: JSONObject?): Counters = Counters(
            upToday = json?.optLong("upToday", 0) ?: 0,
            downToday = json?.optLong("downToday", 0) ?: 0,
            activeConns = json?.optInt("activeConns", 0) ?: 0,
        )
    }
}

/** An alert. The core sends a code, a severity and a sentence, plus an action code. */
data class Alert(
    val code: String,
    val severity: String,
    val message: String,
    val action: String,
) {
    companion object {
        fun from(json: JSONObject): Alert = Alert(
            code = json.optString("code"),
            severity = json.optString("severity", "info"),
            message = json.optString("message"),
            action = json.optString("action", ""),
        )
    }
}

/** A sync conflict, which the user settles by keeping one side. */
data class SyncConflict(val remoteDevice: String, val remoteTime: Long)

/** The WebDAV sync state. */
data class SyncState(
    val configured: Boolean,
    val status: String,
    val message: String,
    val lastSyncAt: Long,
    val canUndo: Boolean,
    val conflict: SyncConflict?,
) {
    companion object {
        val empty = SyncState(false, "not-configured", "", 0, false, null)

        fun from(json: JSONObject?): SyncState {
            if (json == null) return empty
            val conflictJson = json.optJSONObject("conflict")
            return SyncState(
                configured = json.optBoolean("configured", false),
                status = json.optString("status", "not-configured"),
                // The core emits "lastMessage"; the older spelling is kept as a fallback so
                // a page talking to an older build still shows something rather than nothing.
                message = json.optString("lastMessage", "").ifEmpty { json.optString("message", "") },
                lastSyncAt = json.optLong("lastSyncAt", 0),
                canUndo = json.optBoolean("canUndo", false),
                conflict = conflictJson?.let {
                    SyncConflict(
                        remoteDevice = it.optString("remoteDevice", ""),
                        remoteTime = it.optLong("remoteTime", 0),
                    )
                },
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

/** One built-in "keep this network direct" scenario. */
data class DevNetScenario(val id: String, val name: String, val disabled: Boolean)

/** The machine's own network, kept direct. */
data class DevNet(val scenarios: List<DevNetScenario>) {    companion object {
        val empty = DevNet(emptyList())

        fun from(json: JSONObject?): DevNet {
            if (json == null) return empty
            val list = json.optJSONArray("scenarios").objects {
                DevNetScenario(
                    id = it.optString("id"),
                    name = it.optString("name", ""),
                    disabled = it.optBoolean("disabled", false),
                )
            }
            return DevNet(list)
        }
    }
}

/**
 * The phone's own Tailscale client, as the snapshot carries it.
 *
 * No credential field, by construction: [credentialStored] is the whole answer, and the
 * key itself only ever travels into the core, through [VaneApiClient.setTailnetKey].
 */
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

/** The tailnet plus the answer to "where is this phone", which costs a DNS round trip. */
data class TailnetStatus(
    val tailnet: Tailnet,
    val status: String,
    val selfIp: String,
    val needsTunnelRebuild: Boolean,
) {
    /** Whether the last probe found a working node. */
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
    val themeOverride: String,
    val splitTunnelMode: String,
    val excludedApps: List<String>,
    val includedApps: List<String>,
) {
    /** The list the current mode acts on, which is what the picker edits. */
    val activeApps: List<String>
        get() = if (splitTunnelMode == "include") includedApps else excludedApps

    companion object {
        val defaults = LocalSettings(
            mixedPort = 17890,
            allowLan = false,
            mode = "rule",
            themeOverride = "system",
            splitTunnelMode = "exclude",
            excludedApps = emptyList(),
            includedApps = emptyList(),
        )

        fun from(json: JSONObject?): LocalSettings {
            if (json == null) return defaults
            return LocalSettings(
                mixedPort = json.optInt("mixedPort", 17890),
                allowLan = json.optBoolean("allowLan", false),
                mode = json.optString("mode", "rule"),
                themeOverride = json.optString("themeOverride", "system"),
                splitTunnelMode = json.optString("splitTunnelMode", "exclude").ifEmpty { "exclude" },
                excludedApps = json.optJSONArray("excludedApps").stringList(),
                includedApps = json.optJSONArray("includedApps").stringList(),
            )
        }
    }
}

/** The synced preferences. */
data class GeneralPrefs(val speedTestConcurrency: Int, val logLevel: String, val theme: String) {
    companion object {
        val defaults = GeneralPrefs(speedTestConcurrency = 4, logLevel = "info", theme = "system")

        fun from(json: JSONObject?): GeneralPrefs {
            if (json == null) return defaults
            return GeneralPrefs(
                speedTestConcurrency = json.optInt("speedTestConcurrency", 4),
                logLevel = json.optString("logLevel", "info"),
                theme = json.optString("theme", "system"),
            )
        }
    }
}

/** Both settings documents, as the settings page sees them. */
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

/** One live connection. Field names are the core's: upload/download, chains, rule. */
data class Connection(
    val id: String,
    val host: String,
    val rule: String,
    val chain: String,
    val down: Long,
    val up: Long,
    val process: String,
    val network: String,
) {
    companion object {
        fun from(json: JSONObject): Connection {
            // chains is a list of outbound names; the UI shows it as one line, outermost
            // first, because that is the order traffic actually takes.
            val chains = json.optJSONArray("chains").stringList()
            return Connection(
                id = json.optString("id"),
                host = json.optString("host", ""),
                rule = json.optString("rule", ""),
                chain = chains.joinToString(" → "),
                down = json.optLong("download", 0),
                up = json.optLong("upload", 0),
                process = json.optString("process", ""),
                network = json.optString("network", ""),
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

/** One log line. The core names the text payload. */
data class LogLine(val level: String, val payload: String) {
    companion object {
        fun from(json: JSONObject): LogLine = LogLine(
            level = json.optString("level", "info"),
            payload = json.optString("payload", ""),
        )
    }

    /** The text the log view shows. */
    fun render(): String = if (level.isEmpty()) payload else "[$level] $payload"
}

/** Where a hostname would go. */
data class RuleTest(
    val host: String,
    val groupName: String,
    val action: String,
    val outbound: String,
    val matchedRule: String,
    val note: String,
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
            )
        }
    }
}

/** The whole first screen. */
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
    val counters: Counters,
    val speed: List<SpeedSample>,
    val sync: SyncState,
    val devnet: DevNet,
    val tailnet: Tailnet,
    val lockEffective: Boolean,
    val lockWarning: String,
) {
    companion object {
        /** What the UI shows before any snapshot arrives. */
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
            counters = Counters.zero,
            speed = emptyList(),
            sync = SyncState.empty,
            devnet = DevNet.empty,
            tailnet = Tailnet.empty,
            lockEffective = false,
            lockWarning = "",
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
            counters = Counters.from(json.optJSONObject("counters")),
            speed = json.optJSONArray("speed").objects {
                SpeedSample(it.optLong("ts", 0), it.optLong("downBps", 0), it.optLong("upBps", 0))
            },
            sync = SyncState.from(json.optJSONObject("sync")),
            devnet = DevNet.from(json.optJSONObject("devnet")),
            tailnet = Tailnet.from(json.optJSONObject("tailnet")),
            lockEffective = json.optBoolean("lockEffective", false),
            lockWarning = json.optString("lockWarning", ""),
        )
    }
}

/** One installed app, as the split-tunnel picker lists it. */
data class InstalledApp(val packageName: String, val label: String, val system: Boolean)

// --- JSON helpers ------------------------------------------------------------
//
// The snapshot carries many short arrays of objects and of strings. These turn each into a
// list without a hand-written loop at every call site, and they tolerate a null element or
// a null array rather than throwing on a document that a future core might send.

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
