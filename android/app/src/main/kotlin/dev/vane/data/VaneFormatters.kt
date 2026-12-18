package dev.vane.data

import java.util.Locale

object VaneFormatters {

    /**
     * Scrubs subscription and WebDAV URLs down to `scheme://host[:port]` (omitting
     * default ports :80 and :443, userinfo, path tokens, query strings, and fragments).
     */
    fun redactUrlToOrigin(raw: String): String {
        val s = raw.trim()
        if (s.isEmpty()) return ""
        val schemeIdx = s.indexOf("://")
        if (schemeIdx <= 0) return "<redacted>"
        val scheme = s.substring(0, schemeIdx).lowercase(Locale.ROOT)
        if (!scheme.all { it.isLetterOrDigit() || it == '+' || it == '-' || it == '.' } || !scheme[0].isLetter()) {
            return "<redacted>"
        }
        val rest = s.substring(schemeIdx + 3)
        if (rest.isEmpty()) return "<redacted>"

        val cutIdx = rest.indexOfAny(charArrayOf('/', '?', '#'))
        val authority = if (cutIdx >= 0) rest.substring(0, cutIdx) else rest
        if (authority.isEmpty()) return "<redacted>"

        val atIdx = authority.lastIndexOf('@')
        val hostPort = if (atIdx >= 0) authority.substring(atIdx + 1) else authority
        if (hostPort.isEmpty()) return "<redacted>"

        var host: String
        var port = ""
        if (hostPort.startsWith("[")) {
            val closeIdx = hostPort.indexOf(']')
            if (closeIdx <= 1) return "<redacted>"
            host = hostPort.substring(0, closeIdx + 1)
            val after = hostPort.substring(closeIdx + 1)
            if (after.isNotEmpty()) {
                if (!after.startsWith(":")) return "<redacted>"
                port = after.substring(1)
                if (!isValidPort(port)) return "<redacted>"
            }
        } else {
            val colonIdx = hostPort.lastIndexOf(':')
            if (colonIdx >= 0) {
                if (hostPort.indexOf(':') != colonIdx) return "<redacted>"
                host = hostPort.substring(0, colonIdx)
                port = hostPort.substring(colonIdx + 1)
                if (port.isNotEmpty() && !isValidPort(port)) return "<redacted>"
            } else {
                host = hostPort
            }
        }

        if (host.isBlank() || host.any { it.isWhitespace() || it.code >= 0x7f }) {
            return "<redacted>"
        }

        val isDefPort = (port == "80" && (scheme == "http" || scheme == "ws" || scheme == "webdav")) ||
            (port == "443" && (scheme == "https" || scheme == "wss" || scheme == "webdavs"))
        return if (port.isEmpty() || isDefPort) {
            "$scheme://$host"
        } else {
            "$scheme://$host:$port"
        }
    }

    private fun isValidPort(p: String): Boolean {
        if (p.isEmpty() || p.length > 5 || !p.all { it.isDigit() }) return false
        val n = p.toIntOrNull() ?: return false
        return n in 1..65535
    }

    /** Formats byte counts without floating-point precision artifacts (`12.4 GB`, `850 KB`). */
    fun formatBytes(bytes: Long): String {
        val v = bytes.coerceAtLeast(0L)
        if (v < 1024L) return "$v B"
        val kb = v / 1024.0
        if (kb < 1024.0) return formatUnit(kb, "KB")
        val mb = kb / 1024.0
        if (mb < 1024.0) return formatUnit(mb, "MB")
        val gb = mb / 1024.0
        if (gb < 1024.0) return formatUnit(gb, "GB")
        val tb = gb / 1024.0
        return formatUnit(tb, "TB")
    }

    /** Formats bytes/sec rates cleanly (`0 B/s`, `420 KB/s`, `15.2 MB/s`). */
    fun formatRate(bps: Long): String = "${formatBytes(bps)}/s"

    private fun formatUnit(value: Double, unit: String): String {
        return when {
            value >= 10.0 -> trimTrailingZero(String.format(Locale.US, "%.1f", value)) + " $unit"
            else -> trimTrailingZero(String.format(Locale.US, "%.2f", value)) + " $unit"
        }
    }

    private fun trimTrailingZero(num: String): String {
        if (!num.contains('.')) return num
        var s = num.trimEnd('0')
        if (s.endsWith('.')) s = s.dropLast(1)
        return s
    }

    /**
     * Formats relative time in Chinese with mandatory space between digits and unit
     * (`刚刚`, `18 秒前`, `5 分钟前`, `6 小时前`, `3 天前`).
     */
    fun formatRelativeTimeCn(epochSeconds: Long, nowEpochSeconds: Long = System.currentTimeMillis() / 1000L): String {
        if (epochSeconds <= 0L) return "尚未同步"
        val diff = (nowEpochSeconds - epochSeconds).coerceAtLeast(0L)
        return when {
            diff < 10L -> "刚刚"
            diff < 60L -> "$diff 秒前"
            diff < 3600L -> "${diff / 60L} 分钟前"
            diff < 86400L -> "${diff / 3600L} 小时前"
            else -> "${diff / 86400L} 天前"
        }
    }

    /** Formats subscription expiration with mandatory space (`13 天后到期`, `已过期`). */
    fun formatExpireDaysCn(expireEpochSeconds: Long, nowEpochSeconds: Long = System.currentTimeMillis() / 1000L): String {
        if (expireEpochSeconds <= 0L) return "长期有效"
        val diff = expireEpochSeconds - nowEpochSeconds
        if (diff <= 0L) return "已过期"
        val days = diff / 86400L
        return if (days < 1L) "不足 1 天到期" else "$days 天后到期"
    }

    /**
     * Formats subscription remaining days (`剩余 24 天`, `今日到期`, `已过期`),
     * or returns `null` when [expireEpochSeconds] <= 0L (no expiration header).
     */
    fun formatExpireRemainingCn(
        expireEpochSeconds: Long,
        nowEpochSeconds: Long = System.currentTimeMillis() / 1000L,
    ): String? {
        if (expireEpochSeconds <= 0L) return null
        val diff = expireEpochSeconds - nowEpochSeconds
        if (diff <= 0L) return "已过期"
        val days = diff / 86400L
        return if (days < 1L) "今日到期" else "剩余 $days 天"
    }

    fun formatNodeCountCn(count: Int): String = "$count 个节点"

    /** Strips trailing Chinese period `。` and trims whitespace from backend messages. */
    fun cleanBackendDetail(raw: String): String {
        var s = raw.trim()
        while (s.endsWith("。")) {
            s = s.dropLast(1).trimEnd()
        }
        return s
    }

    /**
     * Strips leading Unicode Regional Indicator flag emojis (e.g. `🇹🇼 台湾 01` -> `台湾 01`)
     * when rendered beside `RegionOrSemanticLead` so flags are never duplicated on node cards.
     */
    fun stripLeadingFlagEmoji(raw: String): String {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return ""
        var idx = 0
        while (idx < trimmed.length) {
            val cp = Character.codePointAt(trimmed, idx)
            if (cp in 0x1F1E6..0x1F1FF || cp == 0xFE0F) {
                idx += Character.charCount(cp)
            } else if (idx > 0 && Character.isWhitespace(cp)) {
                idx += Character.charCount(cp)
            } else {
                break
            }
        }
        if (idx <= 0) return trimmed
        val stripped = trimmed.substring(idx).trimStart()
        return stripped.ifEmpty { trimmed }
    }

    /** Extracts a registrable root suffix (e.g. `api.anthropic.com` -> `anthropic.com`). */
    fun extractRootDomain(domain: String): String {
        val clean = domain.trim().trim('.').lowercase(Locale.ROOT)
        if (clean.isEmpty()) return ""
        val parts = clean.split('.').filter { it.isNotEmpty() }
        if (parts.size <= 2) return clean
        val multiPartSuffixes = setOf("co.uk", "org.uk", "com.cn", "net.cn", "org.cn", "com.hk", "com.tw", "co.jp")
        val lastTwo = "${parts[parts.size - 2]}.${parts[parts.size - 1]}"
        return if (multiPartSuffixes.contains(lastTwo) && parts.size >= 3) {
            "${parts[parts.size - 3]}.$lastTwo"
        } else {
            lastTwo
        }
    }

    /** Parses a user-entered TCP/UDP port, returning null unless it is a plain integer in 1..65535. */
    fun parseLocalPort(raw: String): Int? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.length > 5 || trimmed.any { it !in '0'..'9' }) return null
        return trimmed.toIntOrNull()?.takeIf { it in 1..65535 }
    }

    /** Compact settings-row value for the device-local mixed inbound. */
    fun formatLocalPortSummary(port: Int, allowLan: Boolean): String =
        "$port · ${if (allowLan) "允许局域网" else "仅本机"}"
}
