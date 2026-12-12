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
    fun humanizeRouteMatch(matchList: List<String>): HumanizedRoute {
        val cleaned = matchList.map { it.trim() }.filter { it.isNotEmpty() }
        if (cleaned.isEmpty()) {
            return HumanizedRoute(title = "未命名规则", kindLabel = "", detailSubtitle = "")
        }
        val parsed = cleaned.map { humanizeSingleToken(it) }
        val detail = parsed.joinToString(" · ") { "${it.first} (${it.second})" }

        val lowerValues = parsed.map { it.first.lowercase(Locale.ROOT) }
        fun hasAnySub(vararg needles: String): Boolean =
            lowerValues.any { v -> needles.any { n -> v.contains(n) } }

        val allRulesets = cleaned.all {
            val k = it.substringBefore(':').trim().lowercase(Locale.ROOT)
            k == "ruleset" || k == "geosite" || k == "geoip"
        }

        val smartGroupTitle: String? = when {
            hasAnySub("steamcontent.com", "steamserver.net", "steamstatic.com") ->
                "Steam 下载节点"
            cleaned.size >= 2 && hasAnySub(
                "chatgpt.com",
                "arkoselabs.com",
                "oaistatic.com",
                "oaiusercontent.com",
                "sora.com",
            ) -> "OpenAI & ChatGPT 补充"
            hasAnySub("claude.ai", "anthropic.com", "claudeusercontent.com", "clau.de") &&
                (cleaned.size >= 3 || hasAnySub(
                    "160.79.104.0/21",
                    "2607:6bc0::/48",
                    "153.61.208.0/20",
                    "153.61.224.0/22",
                    "claudeusercontent.com",
                )) -> "Claude & Anthropic 专线"
            cleaned.size >= 2 && hasAnySub(
                "gemini.google",
                "aistudio.google.com",
                "notebooklm.google",
                "makersuite.google.com",
                "generativelanguage.googleapis.com",
                "deepmind.com",
                "deepmind.google",
                "antigravity.google",
            ) -> "Gemini & AI Studio"
            cleaned.size >= 2 && hasAnySub(
                "cursor.com",
                "cursor.sh",
                "cursorapi.com",
                "windsurf.com",
                "codeium.com",
                "grok.com",
                "x.ai",
                "perplexity.ai",
                "pplx.ai",
                "openrouter.ai",
                "poe.com",
                "githubcopilot.com",
                "copilot.microsoft.com",
                "huggingface.co",
                "midjourney.com",
                "elevenlabs.io",
            ) -> "Cursor · Grok · Perplexity 等"
            cleaned.size >= 2 && allRulesets -> {
                val names = parsed.map { it.first }.distinct()
                when {
                    names.size == 1 -> names.first()
                    names.size == 2 -> "${names[0]} & ${names[1]}"
                    else -> "${names[0]} · ${names[1]} 等"
                }
            }
            else -> null
        }

        if (smartGroupTitle != null) {
            val smartKind = when {
                allRulesets -> if (parsed.size > 1) "${parsed.size} 个规则集" else "规则集"
                parsed.size > 1 -> "${parsed.size} 项"
                else -> parsed.first().second
            }
            return HumanizedRoute(
                title = smartGroupTitle,
                kindLabel = smartKind,
                detailSubtitle = detail,
            )
        }

        val (firstTitle, firstKind) = parsed.first()
        val extraCount = parsed.size - 1
        val kindWithCount = if (extraCount > 0) "$firstKind +$extraCount" else firstKind
        return HumanizedRoute(
            title = firstTitle,
            kindLabel = kindWithCount,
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
            "auto" -> return "自动优选"
            "proxy" -> return "主出口"
        }
        snapshot.groups.firstOrNull { it.id.equals(t, ignoreCase = true) }?.let { grp ->
            return if (grp.id.equals("auto", ignoreCase = true)) "自动优选" else grp.name
        }
        snapshot.nodes.firstOrNull { it.tag.equals(t, ignoreCase = true) || it.id.equals(t, ignoreCase = true) }
            ?.let { node ->
                return VaneFormatters.stripLeadingFlagEmoji(node.name)
            }
        val strippedPrefix = if (t.contains(':')) t.substringAfter(':') else t
        return VaneFormatters.stripLeadingFlagEmoji(strippedPrefix)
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
            val flag = resolveRegionFlagEmoji(directNode.region, "${directNode.name} $providerName")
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
        val flag = resolveRegionFlagEmoji(targetId, group?.name.orEmpty())
            ?: winningNode?.let { resolveRegionFlagEmoji(it.region, it.name) }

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

    fun displayConnectionOutbound(snapshot: SnapshotDto, conn: ConnectionRecordDto): String {
        val leaf = conn.outbound.ifBlank { conn.chains.lastOrNull().orEmpty() }.ifBlank { "direct" }
        return displayOutboundName(snapshot, leaf)
    }

    fun formatProviderSubtitle(
        provider: ProviderViewDto,
        nowEpochSec: Long = System.currentTimeMillis() / 1000L,
    ): String {
        val origin = VaneFormatters.redactUrlToOrigin(provider.url)
        if (!provider.enabled) {
            return listOfNotNull(
                origin.takeIf { it.isNotEmpty() },
                "已停用",
            ).joinToString(" · ")
        }
        val quotaOrNodes = when {
            provider.usage.hasTrafficQuota -> {
                val remaining = (provider.usage.total - provider.usage.used).coerceAtLeast(0L)
                "剩余 ${VaneFormatters.formatBytes(remaining)}"
            }
            provider.nodeCount > 0 -> VaneFormatters.formatNodeCountCn(provider.nodeCount)
            else -> null
        }
        val updated = VaneFormatters.formatRelativeTimeCn(provider.updatedAtEpochSec, nowEpochSec)
        return listOfNotNull(
            origin.takeIf { it.isNotEmpty() },
            quotaOrNodes,
            updated,
        ).joinToString(" · ")
    }

    /** Formats the secondary summary line for user-defined strategy groups (`3 个节点 · 自动优选` / `已排除 7 个节点`). */
    fun formatCustomGroupSubtitle(group: GroupViewDto): String {
        return if (group.mode.equals("exclude", ignoreCase = true)) {
            "已排除 ${group.configuredNodes.size} 个节点"
        } else {
            val count = if (group.members.isNotEmpty()) group.members.size else group.configuredNodes.size
            "$count 个节点 · 自动优选"
        }
    }

    /** Maps persisted `configuredNodes` (matching node `tag`, `id`, or `name`) to current pool `node.tag`s. */
    fun resolveMatchedNodeTags(nodes: List<NodeStatusDto>, configuredNodes: List<String>): Set<String> {
        if (configuredNodes.isEmpty() || nodes.isEmpty()) return emptySet()
        val tokens = configuredNodes.map { it.trim() }.filter { it.isNotEmpty() }.toHashSet()
        if (tokens.isEmpty()) return emptySet()
        val matched = LinkedHashSet<String>()
        for (n in nodes) {
            if (tokens.contains(n.tag) || tokens.contains(n.id) || tokens.contains(n.name.trim())) {
                matched.add(n.tag)
            }
        }
        return matched
    }
}
