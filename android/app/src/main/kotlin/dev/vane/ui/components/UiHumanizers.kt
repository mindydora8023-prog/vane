package dev.vane.ui.components

import dev.vane.data.ConnectionRecordDto
import dev.vane.data.GroupViewDto
import dev.vane.data.NodeStatusDto
import dev.vane.data.ProviderViewDto
import dev.vane.data.SnapshotDto
import dev.vane.data.VaneFormatters
import dev.vane.ui.theme.resolveRegionFlagEmoji
import java.util.Locale

data class HumanizedRoute(
    val title: String,
    val kindLabel: String,
    val detailSubtitle: String,
)

data class ActiveOutboundSummary(
    val label: String,
    val flagEmoji: String?,
    val latencyMs: Int,
)

object UiHumanizers {

    private val reservedProviderIds = setOf(
        "proxy", "auto", "direct", "block", "reject",
        "hk-auto", "jp-auto", "us-auto", "sg-auto", "tw-auto", "kr-auto", "de-auto", "gb-auto",
    )

    private val knownRulesetNames = mapOf(
        "ads" to "广告拦截",
        "category-ads-all" to "广告拦截",
        "geosite-category-ads-all" to "广告拦截",
        "ai" to "AI 服务",
        "category-ai-!cn" to "AI 服务",
        "geosite-category-ai-!cn" to "AI 服务",
        "anthropic" to "Anthropic",
        "claude" to "Claude",
        "geosite-anthropic" to "Anthropic",
        "openai" to "OpenAI",
        "geosite-openai" to "OpenAI",
        "gemini" to "Google Gemini",
        "google-gemini" to "Google Gemini",
        "geosite-google-gemini" to "Google Gemini",
        "google" to "Google 服务",
        "geosite-google" to "Google 服务",
        "youtube" to "YouTube",
        "geosite-youtube" to "YouTube",
        "telegram" to "Telegram",
        "geosite-telegram" to "Telegram",
        "geoip-telegram" to "Telegram",
        "github" to "GitHub",
        "geosite-github" to "GitHub",
        "apple" to "Apple 服务",
        "geosite-apple" to "Apple 服务",
        "microsoft" to "Microsoft 服务",
        "geosite-microsoft" to "Microsoft 服务",
        "netflix" to "Netflix",
        "geosite-netflix" to "Netflix",
        "disney" to "Disney+",
        "geosite-disney" to "Disney+",
        "spotify" to "Spotify",
        "geosite-spotify" to "Spotify",
        "steam" to "Steam",
        "geosite-steam" to "Steam",
        "steam-cn" to "Steam 下载节点",
        "cn" to "中国大陆",
        "geosite-cn" to "中国大陆",
        "geoip-cn" to "中国大陆",
        "private" to "局域网",
        "lan" to "局域网",
        "geosite-private" to "局域网",
        "geoip-private" to "局域网",
    )

    /** True only when [text] is non-empty and consists strictly of printable 7-bit ASCII characters. */
    fun isPureAscii(text: String): Boolean =
        text.isNotEmpty() && text.all { it.code in 0x20..0x7E }

    /**
     * Automatically derives a collision-free, non-reserved ASCII provider ID from [name] or [url],
     * eliminating the need to expose internal engineering IDs in the subscription form.
     */
    fun generateProviderId(name: String, url: String, existingIds: Set<String>): String {
        val lowerExisting = existingIds.map { it.lowercase(Locale.ROOT) }.toHashSet()
        val fromName = slugifyAscii(name)
        val origin = VaneFormatters.redactUrlToOrigin(url)
        val hostPart = origin.substringAfter("://", "").substringBefore(':').trim('[', ']')
        val fromHost = slugifyAscii(hostPart.substringBefore('.').ifBlank { hostPart })

        var base = when {
            fromName.isNotEmpty() && !reservedProviderIds.contains(fromName) -> fromName
            fromHost.isNotEmpty() && !reservedProviderIds.contains(fromHost) -> fromHost
            fromName.isNotEmpty() -> "sub-$fromName"
            fromHost.isNotEmpty() -> "sub-$fromHost"
            else -> "sub"
        }
        if (reservedProviderIds.contains(base)) {
            base = "sub-$base"
        }
        if (!lowerExisting.contains(base)) return base
        var seq = 2
        while (lowerExisting.contains("$base-$seq")) {
            seq++
        }
        return "$base-$seq"
    }

    fun defaultProviderName(name: String, url: String, fallbackId: String): String {
        val trimmed = name.trim()
        if (trimmed.isNotEmpty()) return trimmed
        val origin = VaneFormatters.redactUrlToOrigin(url)
        val host = origin.substringAfter("://", "").substringBefore(':')
        return if (host.isNotBlank() && origin != "<redacted>") host else fallbackId
    }

    private fun slugifyAscii(raw: String): String {
        val sb = StringBuilder()
        var prevDash = false
        for (ch in raw.lowercase(Locale.ROOT)) {
            if (ch in 'a'..'z' || ch in '0'..'9') {
                sb.append(ch)
                prevDash = false
            } else if (!prevDash && sb.isNotEmpty()) {
                sb.append('-')
                prevDash = true
            }
            if (sb.length >= 20) break
        }
        return sb.toString().trim('-')
    }

    fun humanizeSingleToken(rawToken: String): Pair<String, String> {
        val t = rawToken.trim()
        val colonIdx = t.indexOf(':')
        if (colonIdx <= 0) return t to "规则"
        val kind = t.substring(0, colonIdx).trim().lowercase()
        val value = t.substring(colonIdx + 1).trim()
        if (value.isEmpty()) return t to "规则"

        return when (kind) {
            "ruleset", "geosite", "geoip" -> {
                val friendly = knownRulesetNames[value.lowercase()]
                    ?: value.replace('-', ' ').replaceFirstChar { it.uppercase() }
                friendly to "规则集"
            }
            "suffix", "domain_suffix" -> value to "后缀"
            "domain", "full" -> value to "域名"
            "keyword", "domain_keyword" -> value to "关键词"
            "regex", "domain_regex" -> value to "正则"
            "cidr", "ip", "ip_cidr" -> value to "网段"
            "app", "package", "package_name", "process", "process_name" -> value to "应用"
            "port" -> "端口 $value" to "端口"
            else -> value to kind
        }
    }

    /**
     * Converts raw route match tokens (e.g. `ruleset:ads`, `suffix:claude.ai`, `cidr:160.79.104.0/21`)
     * into clean human-friendly titles with subtle secondary kind labels, stripping raw code prefixes
     * and recognizing multi-domain/CIDR service bundles (OpenAI, Claude, Gemini, emerging AI tools, Steam CDN).
     */
    private fun isRulesetToken(rawToken: String): Boolean {
        val k = rawToken.substringBefore(':', "").trim().lowercase(Locale.ROOT)
        return k == "ruleset" || k == "geosite" || k == "geoip"
    }

    fun humanizeRouteMatch(
        matchList: List<String>,
        excludeList: List<String> = emptyList(),
    ): HumanizedRoute {
        val cleaned = matchList.map { it.trim() }.filter { it.isNotEmpty() }
        val cleanedExcludes = excludeList.map { it.trim() }.filter { it.isNotEmpty() }
        if (cleaned.isEmpty()) {
            return HumanizedRoute(title = "未命名规则", kindLabel = "", detailSubtitle = "")
        }
        val parsed = cleaned.map { humanizeSingleToken(it) }
        val detail = parsed.joinToString(" · ") { "${it.first} (${it.second})" }
        val exclCount = cleanedExcludes.size

        // When a route is anchored on >=1 built-in ruleset (e.g. ruleset:ai + optional custom additions/exemptions),
        // keep the primary ruleset title stable on the home screen and summarize overrides cleanly in kindLabel.
        val rulesetIndices = cleaned.indices.filter { isRulesetToken(cleaned[it]) }
        if (rulesetIndices.isNotEmpty()) {
            val rsNames = rulesetIndices.map { parsed[it].first }.distinct()
            val rsTitle = when {
                rsNames.size == 1 -> rsNames.first()
                rsNames.size == 2 -> "${rsNames[0]} & ${rsNames[1]}"
                else -> "${rsNames[0]} · ${rsNames[1]} 等"
            }
            val baseKind = if (rulesetIndices.size > 1) "${rulesetIndices.size} 个规则集" else "规则集"
            val addedCount = cleaned.size - rulesetIndices.size
            val suffixParts = buildList {
                if (addedCount > 0) add("+$addedCount")
                if (exclCount > 0) add("豁免 $exclCount")
            }
            val kindLabel = if (suffixParts.isEmpty()) {
                baseKind
            } else {
                "$baseKind · ${suffixParts.joinToString(" / ")}"
            }
            return HumanizedRoute(
                title = rsTitle,
                kindLabel = kindLabel,
                detailSubtitle = detail,
            )
        }

        val lowerValues = parsed.map { it.first.lowercase(Locale.ROOT) }
        fun hasAnySub(vararg needles: String): Boolean =
            lowerValues.any { v -> needles.any { n -> v.contains(n) } }

        if (hasAnySub("steamcontent.com", "steamserver.net", "steamstatic.com", "steamchina.com", "wmsjsteam.com")) {
            val baseKind = if (parsed.size > 1) "${parsed.size} 项" else parsed.first().second
            val kindLabel = if (exclCount > 0) "$baseKind · 豁免 $exclCount" else baseKind
            return HumanizedRoute(
                title = "Steam 下载节点",
                kindLabel = kindLabel,
                detailSubtitle = detail,
            )
        }

        val (firstTitle, firstKind) = parsed.first()
        val extraCount = parsed.size - 1
        val baseWithCount = if (extraCount > 0) "$firstKind +$extraCount" else firstKind
        val kindWithExcl = if (exclCount > 0) "$baseWithCount · 豁免 $exclCount" else baseWithCount
        return HumanizedRoute(
            title = firstTitle,
            kindLabel = kindWithExcl,
            detailSubtitle = detail,
        )
    }

    /** Clean human-readable target name without provider hash prefixes like `p-23e53a60:`. */
    fun displayOutboundName(snapshot: SnapshotDto, targetId: String): String {
        val t = targetId.trim()
        if (t.isEmpty()) return "直连"
        when (t.lowercase()) {
            "direct" -> return "直连"
            "block", "reject" -> return "拦截"
            "auto" -> return "自动选择"
            "proxy" -> return "主出口"
        }
        snapshot.groups.firstOrNull { it.id.equals(t, ignoreCase = true) }?.let { grp ->
            return if (grp.id.equals("auto", ignoreCase = true)) "自动选择" else grp.name
        }
        snapshot.nodes.firstOrNull { it.tag.equals(t, ignoreCase = true) || it.id.equals(t, ignoreCase = true) }
            ?.let { node ->
                return VaneFormatters.stripLeadingFlagEmoji(node.name)
            }
        val strippedPrefix = if (t.contains(':')) t.substringAfter(':') else t
        return VaneFormatters.stripLeadingFlagEmoji(strippedPrefix)
    }

    /**
     * Returns the effective ISO region code for [node], upgrading `OTHER`/blank to the
     * live-probed `exit.country` (e.g. `TW` on `GCP-Hy2` / `GCP-Reality` after `ProbeExit`).
     */
    fun effectiveNodeRegion(node: NodeStatusDto): String {
        val exitCountry = node.exit?.country?.trim().orEmpty()
        if ((node.region.isBlank() || node.region.equals("OTHER", ignoreCase = true)) && exitCountry.isNotEmpty()) {
            return exitCountry
        }
        return node.region
    }

    /** Resolves the leading flag emoji for [node] using region, name/provider hints, and probed `exit.country`. */
    fun resolveNodeFlagEmoji(node: NodeStatusDto, providerName: String = ""): String? {
        val effRegion = effectiveNodeRegion(node)
        resolveRegionFlagEmoji(effRegion, "${node.name} ${node.sourceBadge} $providerName")?.let { return it }
        val exitCountry = node.exit?.country?.trim().orEmpty()
        if (exitCountry.isNotEmpty()) {
            return resolveRegionFlagEmoji(exitCountry)
        }
        return null
    }

    /**
     * Resolves the currently active main outbound into `[Flag] Clean Name · 120 ms` for the Hero card.
     */
    fun resolveActiveOutboundSummary(snapshot: SnapshotDto, targetId: String): ActiveOutboundSummary {
        val label = displayOutboundName(snapshot, targetId)

        val directNode = snapshot.nodes.firstOrNull {
            it.tag.equals(targetId, ignoreCase = true) || it.id.equals(targetId, ignoreCase = true)
        }
        if (directNode != null) {
            val providerName = snapshot.providers.firstOrNull { it.id == directNode.sourceId }?.name.orEmpty()
            val flag = resolveNodeFlagEmoji(directNode, providerName)
            return ActiveOutboundSummary(
                label = label,
                flagEmoji = flag,
                latencyMs = directNode.latencyMs,
            )
        }

        val group = snapshot.groups.firstOrNull { it.id.equals(targetId, ignoreCase = true) }
        val winningNodeTag = group?.node?.ifBlank { group.selected }.orEmpty()
        val winningNode = if (winningNodeTag.isNotEmpty()) {
            snapshot.nodes.firstOrNull {
                it.tag.equals(winningNodeTag, ignoreCase = true) || it.id.equals(winningNodeTag, ignoreCase = true)
            }
        } else {
            null
        }
        val winningProviderName = winningNode?.let { wn ->
            snapshot.providers.firstOrNull { it.id == wn.sourceId }?.name.orEmpty()
        }.orEmpty()
        val flag = resolveRegionFlagEmoji(targetId, group?.name.orEmpty())
            ?: winningNode?.let { resolveNodeFlagEmoji(it, winningProviderName) }

        return ActiveOutboundSummary(
            label = label,
            flagEmoji = flag,
            latencyMs = winningNode?.latencyMs ?: 0,
        )
    }

    fun displayConnectionHost(conn: ConnectionRecordDto): String {
        if (conn.domain.isNotBlank()) return conn.domain.trim()
        if (conn.ip.isNotBlank()) {
            return if (conn.port > 0 && conn.port != 443 && conn.port != 80) {
                "${conn.ip}:${conn.port}"
            } else {
                conn.ip
            }
        }
        return conn.destination.ifBlank { "未知目标" }
    }

    /**
     * Penetrates intermediate group IDs (`proxy`, `auto`, `ai`, etc.) via
     * `group.node || group.selected || group.members[0]` (up to 8 hops, cycle-safe)
     * until a concrete leaf node in `snapshot.nodes` (or `direct`/`block`/`reject`) is reached.
     */
    fun resolveConnectionLeafTag(snapshot: SnapshotDto, conn: ConnectionRecordDto): String {
        var cur = conn.outbound.trim()
            .ifEmpty { conn.chains.lastOrNull { it.isNotBlank() }?.trim().orEmpty() }
            .ifEmpty { "direct" }
        val visited = HashSet<String>()
        for (hop in 0 until 8) {
            val lower = cur.lowercase(Locale.ROOT)
            if (lower == "direct" || lower == "block" || lower == "reject") return cur
            if (!visited.add(lower)) break
            if (snapshot.nodes.any { it.tag.equals(cur, ignoreCase = true) || it.id.equals(cur, ignoreCase = true) }) {
                return cur
            }
            val grp = snapshot.groups.firstOrNull { it.id.equals(cur, ignoreCase = true) } ?: break
            val next = grp.node.trim()
                .ifEmpty { grp.selected.trim() }
                .ifEmpty { grp.members.firstOrNull { it.isNotBlank() }?.trim().orEmpty() }
            if (next.isEmpty()) break
            cur = next
        }
        return cur
    }

    fun displayConnectionOutbound(snapshot: SnapshotDto, conn: ConnectionRecordDto): String {
        val leafTag = resolveConnectionLeafTag(snapshot, conn)
        return displayOutboundName(snapshot, leafTag)
    }

    /**
     * Formats `conn.chains` into a human-readable top-down route path joined by ` → `,
     * deduplicating adjacent labels and ensuring the final item is the resolved concrete leaf node.
     */
    fun formatConnectionChain(snapshot: SnapshotDto, conn: ConnectionRecordDto): String {
        val parts = ArrayList<String>()
        for (raw in conn.chains) {
            val trimmed = raw.trim()
            if (trimmed.isEmpty()) continue
            val label = displayOutboundName(snapshot, trimmed)
            if (label.isNotEmpty() && parts.lastOrNull() != label) {
                parts.add(label)
            }
        }
        val leafLabel = displayConnectionOutbound(snapshot, conn)
        if (leafLabel.isNotEmpty() && parts.lastOrNull() != leafLabel) {
            parts.add(leafLabel)
        }
        return if (parts.isEmpty()) "直连" else parts.joinToString(" → ")
    }

    /** Unified cross-platform WebDAV row status formula. */
    fun formatWebDavSyncStatus(
        snapshot: SnapshotDto,
        syncing: Boolean,
        hasConflict: Boolean = false,
        nowEpochSec: Long = System.currentTimeMillis() / 1000L,
    ): String = when {
        syncing -> "同步中…"
        hasConflict -> "待处理冲突"
        !snapshot.sync.configured -> "未配置"
        snapshot.local.webdav.autoSync -> {
            if (snapshot.sync.lastSyncAt > 0L) {
                "自动 · ${VaneFormatters.formatRelativeTimeCn(snapshot.sync.lastSyncAt, nowEpochSec)}"
            } else {
                "自动同步"
            }
        }
        snapshot.sync.lastSyncAt > 0L -> VaneFormatters.formatRelativeTimeCn(snapshot.sync.lastSyncAt, nowEpochSec)
        else -> "已配置"
    }

    /** Unified cross-platform Config footer text with single-space middle-dot separator. */
    fun formatConfigFooter(snapshot: SnapshotDto): String = buildString {
        append("Vane ${snapshot.version} · 本地端口 ${snapshot.local.mixedPort}")
        if (snapshot.local.tailscale.enabled) {
            append(" · Tailscale 已启用")
        }
    }

    fun formatProviderSubtitle(
        provider: ProviderViewDto,
        nowEpochSec: Long = System.currentTimeMillis() / 1000L,
    ): String {
        val origin = VaneFormatters.redactUrlToOrigin(provider.url)
        val compactHost = when {
            origin.isEmpty() || origin == "<redacted>" -> ""
            origin.startsWith("https://", ignoreCase = true) -> origin.substring(8)
            origin.startsWith("http://", ignoreCase = true) -> origin.substring(7)
            else -> origin
        }
        if (!provider.enabled) {
            return listOfNotNull(
                compactHost.takeIf { it.isNotEmpty() },
                "已停用",
            ).joinToString(" · ")
        }
        val nodeCountText = if (provider.nodeCount > 0) "${provider.nodeCount} 节点" else null
        val updated = VaneFormatters.formatRelativeTimeCn(provider.updatedAtEpochSec, nowEpochSec)
        return listOfNotNull(
            compactHost.takeIf { it.isNotEmpty() },
            nodeCountText,
            updated,
        ).joinToString(" · ")
    }

    /**
     * Reports whether [group] is a user-defined single-node pinned strategy group
     * (`type == "selector"`, non-builtin, non-exclude, locking strictly 1 node).
     */
    fun isPinnedSingleNodeGroup(group: GroupViewDto): Boolean {
        if (group.builtin || group.id.equals("proxy", ignoreCase = true) || group.id.equals("auto", ignoreCase = true)) {
            return false
        }
        if (!group.isSelector) return false
        if (group.mode.equals("exclude", ignoreCase = true)) return false
        val hasSingleConfigured = group.configuredNodes.size == 1 && group.members.size <= 1
        val hasSingleMemberOnly = group.configuredNodes.isEmpty() && group.members.size == 1
        return hasSingleConfigured || hasSingleMemberOnly
    }

    /** Formats the secondary summary line for user-defined strategy groups (`3 个节点 · 自动选择` / `已排除 7 个节点` / `固定单节点 · 美国 01`). */
    fun formatCustomGroupSubtitle(group: GroupViewDto, snapshot: SnapshotDto? = null): String {
        if (group.type.equals("chain", ignoreCase = true)) {
            val refs = if (group.members.isNotEmpty()) group.members else group.configuredNodes
            val path = refs.map { ref ->
                if (snapshot != null) {
                    displayOutboundName(snapshot, ref)
                } else {
                    val stripped = if (ref.contains(':')) ref.substringAfter(':') else ref
                    VaneFormatters.stripLeadingFlagEmoji(stripped)
                }
            }.filter { it.isNotBlank() }
            return if (path.isNotEmpty()) "链式代理 · ${path.joinToString(" → ")}" else "链式代理"
        }
        if (isPinnedSingleNodeGroup(group)) {
            val pinRef = group.members.firstOrNull()?.takeIf { it.isNotBlank() }
                ?: group.configuredNodes.firstOrNull()?.takeIf { it.isNotBlank() }
                .orEmpty()
            val cleanTarget = if (pinRef.isEmpty()) {
                ""
            } else if (snapshot != null) {
                displayOutboundName(snapshot, pinRef)
            } else {
                val stripped = if (pinRef.contains(':')) pinRef.substringAfter(':') else pinRef
                VaneFormatters.stripLeadingFlagEmoji(stripped)
            }
            return if (cleanTarget.isNotBlank()) "固定单节点 · $cleanTarget" else "固定单节点"
        }
        return if (group.mode.equals("exclude", ignoreCase = true)) {
            "已排除 ${group.configuredNodes.size} 个节点"
        } else {
            val count = if (group.members.isNotEmpty()) group.members.size else group.configuredNodes.size
            "$count 个节点 · 自动选择"
        }
    }

    /** Maps persisted `configuredNodes` (matching node `tag`, `id`, or `name`) to current pool `node.tag`s. */
    fun resolveMatchedNodeTags(nodes: List<NodeStatusDto>, configuredNodes: List<String>): Set<String> {
        if (configuredNodes.isEmpty() || nodes.isEmpty()) return emptySet()
        val tokens = configuredNodes.map { it.trim() }.filter { it.isNotEmpty() }.toHashSet()
        if (tokens.isEmpty()) return emptySet()
        val matched = LinkedHashSet<String>()
        for (n in nodes) {
            val cleanName = VaneFormatters.stripLeadingFlagEmoji(n.name)
            if (tokens.contains(n.tag) || tokens.contains(n.id) || tokens.contains(n.name.trim()) || tokens.contains(cleanName)) {
                matched.add(n.tag)
            }
        }
        return matched
    }
}
