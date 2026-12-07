package dev.vane.ui.theme

// Crisp vector region flags & name resolution matching desktop/src/components/RegionFlag.tsx.
// Renders crisp 20x14 geometric Canvas flags (plus clean theme-aware fallback pills) at 440dpi.

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

private val REGION_KEYWORDS: List<Pair<Regex, String>> = listOf(
    Regex("香港|hong\\s*kong|\\bhk\\b|\\bhkg\\b", RegexOption.IGNORE_CASE) to "HK",
    Regex("台湾|台灣|taiwan|taipei|\\btw\\b|\\btpe\\b", RegexOption.IGNORE_CASE) to "TW",
    Regex("日本|东京|大阪|japan|tokyo|osaka|\\bjp\\b|\\bnrt\\b|\\bkix\\b", RegexOption.IGNORE_CASE) to "JP",
    Regex("新加坡|狮城|singapore|\\bsg\\b|\\bsin\\b", RegexOption.IGNORE_CASE) to "SG",
    Regex("美国|洛杉矶|圣何塞|硅谷|西雅图|纽约|芝加哥|达拉斯|united\\s*states|america|\\bus\\b|\\busa\\b|\\blax\\b|\\bsjc\\b|\\bsea\\b|\\bord\\b|\\bjfk\\b", RegexOption.IGNORE_CASE) to "US",
    Regex("英国|伦敦|united\\s*kingdom|britain|london|\\buk\\b|\\bgb\\b|\\blhr\\b", RegexOption.IGNORE_CASE) to "GB",
    Regex("德国|法兰克福|germany|frankfurt|\\bde\\b|\\bfra\\b", RegexOption.IGNORE_CASE) to "DE",
    Regex("韩国|首尔|korea|seoul|\\bkr\\b|\\bicn\\b", RegexOption.IGNORE_CASE) to "KR",
    Regex("加拿大|多伦多|温哥华|canada|toronto|vancouver|\\bca\\b|\\byyz\\b|\\byvr\\b", RegexOption.IGNORE_CASE) to "CA",
    Regex("澳大利亚|澳洲|悉尼|墨尔本|australia|sydney|melbourne|\\bau\\b|\\bsyd\\b", RegexOption.IGNORE_CASE) to "AU",
    Regex("法国|巴黎|france|paris|\\bfr\\b|\\bcdg\\b", RegexOption.IGNORE_CASE) to "FR",
    Regex("荷兰|阿姆斯特丹|netherlands|amsterdam|\\bnl\\b|\\bams\\b", RegexOption.IGNORE_CASE) to "NL",
    Regex("印度|孟买|india|mumbai|\\bin\\b|\\bbom\\b", RegexOption.IGNORE_CASE) to "IN",
    Regex("土耳其|伊斯坦布尔|turkey|türkiye|istanbul|\\btr\\b|\\bist\\b", RegexOption.IGNORE_CASE) to "TR",
    Regex("阿根廷|argentina|\\bar\\b|\\beze\\b", RegexOption.IGNORE_CASE) to "AR",
    Regex("俄罗斯|莫斯科|russia|moscow|\\bru\\b|\\bsvo\\b", RegexOption.IGNORE_CASE) to "RU",
    Regex("巴西|圣保罗|brazil|sao\\s*paulo|\\bbr\\b|\\bgru\\b", RegexOption.IGNORE_CASE) to "BR",
    Regex("马来西亚|吉隆坡|malaysia|kuala\\s*lumpur|\\bmy\\b|\\bkul\\b", RegexOption.IGNORE_CASE) to "MY",
    Regex("泰国|曼谷|thailand|bangkok|\\bth\\b|\\bbkk\\b", RegexOption.IGNORE_CASE) to "TH",
    Regex("越南|胡志明|河内|vietnam|\\bvn\\b|\\bsgn\\b", RegexOption.IGNORE_CASE) to "VN",
    Regex("菲律宾|马尼拉|philippines|manila|\\bph\\b|\\bmnl\\b", RegexOption.IGNORE_CASE) to "PH",
    Regex("印尼|印度尼西亚|雅加达|indonesia|jakarta|\\bid\\b|\\bcgk\\b", RegexOption.IGNORE_CASE) to "ID",
    Regex("瑞士|苏黎世|switzerland|zurich|\\bch\\b|\\bzrh\\b", RegexOption.IGNORE_CASE) to "CH",
    Regex("瑞典|斯德哥尔摩|sweden|stockholm|\\bse\\b|\\barn\\b", RegexOption.IGNORE_CASE) to "SE",
    Regex("芬兰|赫尔辛基|finland|helsinki|\\bfi\\b|\\bhel\\b", RegexOption.IGNORE_CASE) to "FI",
    Regex("挪威|奥斯陆|norway|oslo|\\bno\\b|\\bosl\\b", RegexOption.IGNORE_CASE) to "NO",
    Regex("意大利|米兰|罗马|italy|milan|rome|\\bit\\b|\\bmxp\\b", RegexOption.IGNORE_CASE) to "IT",
    Regex("西班牙|马德里|spain|madrid|\\bes\\b|\\bmad\\b", RegexOption.IGNORE_CASE) to "ES",
    Regex("波兰|华沙|poland|warsaw|\\bpl\\b|\\bwaw\\b", RegexOption.IGNORE_CASE) to "PL",
    Regex("乌克兰|基辅|ukraine|kyiv|\\bua\\b", RegexOption.IGNORE_CASE) to "UA",
    Regex("爱尔兰|都柏林|ireland|dublin|\\bie\\b|\\bdub\\b", RegexOption.IGNORE_CASE) to "IE",
    Regex("阿联酋|迪拜|uae|dubai|\\bae\\b|\\bdxb\\b", RegexOption.IGNORE_CASE) to "AE",
    Regex("中国|回国|大陆|china|beijing|shanghai|\\bcn\\b", RegexOption.IGNORE_CASE) to "CN",
)

val COUNTRY_NAMES: Map<String, String> = mapOf(
    "HK" to "香港",
    "TW" to "台湾",
    "JP" to "日本",
    "SG" to "新加坡",
    "US" to "美国",
    "GB" to "英国",
    "DE" to "德国",
    "KR" to "韩国",
    "CA" to "加拿大",
    "AU" to "澳洲",
    "FR" to "法国",
    "NL" to "荷兰",
    "IN" to "印度",
    "TR" to "土耳其",
    "AR" to "阿根廷",
    "RU" to "俄罗斯",
    "BR" to "巴西",
    "MY" to "马来",
    "TH" to "泰国",
    "VN" to "越南",
    "PH" to "菲律宾",
    "ID" to "印尼",
    "CH" to "瑞士",
    "SE" to "瑞典",
    "FI" to "芬兰",
    "NO" to "挪威",
    "IT" to "意大利",
    "ES" to "西班牙",
    "PL" to "波兰",
    "UA" to "乌克兰",
    "IE" to "爱尔兰",
    "AE" to "阿联酋",
    "CN" to "中国",
)

fun countryName(code: String): String =
    if (code.isBlank()) "其他" else COUNTRY_NAMES[code.uppercase()] ?: code.uppercase()

private fun extractEmojiFlagCode(name: String): String? {
    var i = 0
    while (i < name.length) {
        val c1 = name.codePointAt(i)
        val step1 = Character.charCount(c1)
        if (i + step1 < name.length) {
            val c2 = name.codePointAt(i + step1)
            if (c1 in 0x1F1E6..0x1F1FF && c2 in 0x1F1E6..0x1F1FF) {
                val a = ('A'.code + (c1 - 0x1F1E6)).toChar()
                val b = ('A'.code + (c2 - 0x1F1E6)).toChar()
                val code = "$a$b"
                return if (code == "UK") "GB" else code
            }
        }
        i += step1
    }
    return null
}

/** Strips regional-indicator emoji flags from display names without mutating underlying node IDs. */
fun cleanNodeDisplayName(name: String): String {
    val sb = StringBuilder(name.length)
    var i = 0
    while (i < name.length) {
        val cp = name.codePointAt(i)
        val count = Character.charCount(cp)
        if (cp !in 0x1F1E6..0x1F1FF) {
            sb.appendCodePoint(cp)
        }
        i += count
    }
    return sb.toString()
        .replace(Regex("\\s+·\\s+[0-9a-f]{4,8}$", RegexOption.IGNORE_CASE), "")
        .replace(Regex("^[\\s|·\\-–—/]+"), "")
        .replace(Regex("\\s{2,}"), " ")
        .trim()
        .ifEmpty { name }
}

fun resolveCountryCode(name: String, exitCountry: String = ""): String {
    val measured = exitCountry.trim().uppercase()
    if (measured.length == 2 && measured[0] in 'A'..'Z' && measured[1] in 'A'..'Z') {
        return if (measured == "UK") "GB" else measured
    }
    extractEmojiFlagCode(name)?.let { return it }
    for ((pattern, code) in REGION_KEYWORDS) {
        if (pattern.containsMatchIn(name)) return code
    }
    return ""
}

private val VECTOR_SUPPORTED_FLAGS = setOf(
    "HK", "TW", "JP", "SG", "US", "GB", "DE", "FR", "KR", "NL",
    "CA", "AU", "RU", "IN", "TR", "CH", "SE", "FI", "NO", "IT",
    "ES", "PL", "UA", "IE", "AE", "TH", "VN", "ID", "MY", "PH",
    "BR", "AR", "CN",
)

/** Crisp 20x14 geometric vector flag matching Desktop's RegionFlag.tsx. */
@Composable
fun RegionFlag(code: String, width: Dp = 20.dp, modifier: Modifier = Modifier) {
    val colors = LocalVaneColors.current
    val norm = code.trim().uppercase().let { if (it == "UK") "GB" else it }
    val height = width * 0.7f
    val shape = RoundedCornerShape(3.dp)

    if (norm !in VECTOR_SUPPORTED_FLAGS) {
        Box(
            modifier = modifier
                .size(width, height)
                .clip(shape)
                .background(colors.raised, shape)
                .border(1.dp, colors.borderStrong, shape),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = if (norm.length == 2) norm else "GL",
                style = VaneMono.copy(fontSize = 7.5.sp, lineHeight = 9.sp, fontWeight = FontWeight.Bold),
                color = colors.textMuted,
                maxLines = 1,
            )
        }
        return
    }

    Box(
        modifier = modifier
            .size(width, height)
            .clip(shape)
            .border(0.75.dp, colors.borderStrong.copy(alpha = 0.7f), shape),
    ) {
        Canvas(Modifier.matchParentSize()) {
            drawFlag(norm)
        }
    }
}

private fun DrawScope.drawFlag(code: String) {
    val w = size.width
    val h = size.height
    fun rect(color: Color, x: Float = 0f, y: Float = 0f, rw: Float = w, rh: Float = h) {
        drawRect(color = color, topLeft = Offset(x, y), size = Size(rw, rh))
    }

    when (code) {
        "HK" -> {
            rect(Color(0xFFDE2910))
            // Crisp 5-petal Bauhinia emblem
            val cx = w * 0.5f
            val cy = h * 0.5f
            val r = h * 0.14f
            for (i in 0 until 5) {
                val angle = Math.toRadians((i * 72 - 90).toDouble())
                drawCircle(
                    color = Color.White,
                    radius = r,
                    center = Offset(
                        cx + (kotlin.math.cos(angle) * h * 0.22f).toFloat(),
                        cy + (kotlin.math.sin(angle) * h * 0.22f).toFloat(),
                    ),
                )
            }
            drawCircle(color = Color(0xFFDE2910), radius = h * 0.08f, center = Offset(cx, cy))
        }
        "TW" -> {
            rect(Color(0xFFFE0000))
            rect(Color(0xFF000095), 0f, 0f, w * 0.5f, h * 0.5f)
            drawCircle(color = Color.White, radius = h * 0.14f, center = Offset(w * 0.25f, h * 0.25f))
        }
        "JP" -> {
            rect(Color.White)
            drawCircle(color = Color(0xFFBC002D), radius = h * 0.28f, center = Offset(w * 0.5f, h * 0.5f))
        }
        "SG" -> {
            rect(Color(0xFFEF3340), 0f, 0f, w, h * 0.5f)
            rect(Color.White, 0f, h * 0.5f, w, h * 0.5f)
            drawCircle(color = Color.White, radius = h * 0.17f, center = Offset(w * 0.24f, h * 0.25f))
            drawCircle(color = Color(0xFFEF3340), radius = h * 0.14f, center = Offset(w * 0.28f, h * 0.25f))
        }
        "US" -> {
            val stripeH = h / 7f
            for (i in 0 until 7) {
                rect(if (i % 2 == 0) Color(0xFFB22234) else Color.White, 0f, i * stripeH, w, stripeH + 0.5f)
            }
            rect(Color(0xFF3C3B6E), 0f, 0f, w * 0.45f, h * 4f / 7f)
            drawCircle(color = Color.White, radius = h * 0.045f, center = Offset(w * 0.15f, h * 0.2f))
            drawCircle(color = Color.White, radius = h * 0.045f, center = Offset(w * 0.30f, h * 0.2f))
            drawCircle(color = Color.White, radius = h * 0.045f, center = Offset(w * 0.225f, h * 0.36f))
        }
        "GB" -> {
            rect(Color(0xFF012169))
            drawLine(Color.White, Offset(0f, 0f), Offset(w, h), strokeWidth = h * 0.18f)
            drawLine(Color.White, Offset(w, 0f), Offset(0f, h), strokeWidth = h * 0.18f)
            drawLine(Color(0xFFC8102E), Offset(0f, 0f), Offset(w, h), strokeWidth = h * 0.08f)
            drawLine(Color(0xFFC8102E), Offset(w, 0f), Offset(0f, h), strokeWidth = h * 0.08f)
            rect(Color.White, w * 0.5f - h * 0.16f, 0f, h * 0.32f, h)
            rect(Color.White, 0f, h * 0.34f, w, h * 0.32f)
            rect(Color(0xFFC8102E), w * 0.5f - h * 0.1f, 0f, h * 0.2f, h)
            rect(Color(0xFFC8102E), 0f, h * 0.4f, w, h * 0.2f)
        }
        "DE" -> {
            rect(Color(0xFF111111), 0f, 0f, w, h / 3f + 0.5f)
            rect(Color(0xFFDD0000), 0f, h / 3f, w, h / 3f + 0.5f)
            rect(Color(0xFFFFCE00), 0f, h * 2f / 3f, w, h / 3f + 0.5f)
        }
        "FR" -> {
            rect(Color(0xFF002395), 0f, 0f, w / 3f + 0.5f, h)
            rect(Color.White, w / 3f, 0f, w / 3f + 0.5f, h)
            rect(Color(0xFFED2939), w * 2f / 3f, 0f, w / 3f + 0.5f, h)
        }
        "IT" -> {
            rect(Color(0xFF009246), 0f, 0f, w / 3f + 0.5f, h)
            rect(Color.White, w / 3f, 0f, w / 3f + 0.5f, h)
            rect(Color(0xFFCE2B37), w * 2f / 3f, 0f, w / 3f + 0.5f, h)
        }
        "IE" -> {
            rect(Color(0xFF169B62), 0f, 0f, w / 3f + 0.5f, h)
            rect(Color.White, w / 3f, 0f, w / 3f + 0.5f, h)
            rect(Color(0xFFFF883E), w * 2f / 3f, 0f, w / 3f + 0.5f, h)
        }
        "NL" -> {
            rect(Color(0xFFAE1C28), 0f, 0f, w, h / 3f + 0.5f)
            rect(Color.White, 0f, h / 3f, w, h / 3f + 0.5f)
            rect(Color(0xFF21468B), 0f, h * 2f / 3f, w, h / 3f + 0.5f)
        }
        "RU" -> {
            rect(Color.White, 0f, 0f, w, h / 3f + 0.5f)
            rect(Color(0xFF0039A6), 0f, h / 3f, w, h / 3f + 0.5f)
            rect(Color(0xFFD52B1E), 0f, h * 2f / 3f, w, h / 3f + 0.5f)
        }
        "KR" -> {
            rect(Color.White)
            val cx = w * 0.5f
            val cy = h * 0.5f
            val r = h * 0.25f
            drawArc(Color(0xFFCD2E3A), 180f, 180f, useCenter = true, topLeft = Offset(cx - r, cy - r), size = Size(r * 2, r * 2))
            drawArc(Color(0xFF0047A0), 0f, 180f, useCenter = true, topLeft = Offset(cx - r, cy - r), size = Size(r * 2, r * 2))
            drawCircle(Color(0xFFCD2E3A), r * 0.5f, Offset(cx - r * 0.5f, cy))
            drawCircle(Color(0xFF0047A0), r * 0.5f, Offset(cx + r * 0.5f, cy))
        }
        "CA" -> {
            rect(Color(0xFFFF0000))
            rect(Color.White, w * 0.25f, 0f, w * 0.5f, h)
            drawCircle(Color(0xFFFF0000), h * 0.2f, Offset(w * 0.5f, h * 0.48f))
        }
        "AU" -> {
            rect(Color(0xFF00008B))
            rect(Color.White, w * 0.22f, 0f, w * 0.06f, h * 0.5f)
            rect(Color.White, 0f, h * 0.22f, w * 0.5f, h * 0.06f)
            rect(Color(0xFFFF0000), w * 0.23f, 0f, w * 0.04f, h * 0.5f)
            rect(Color(0xFFFF0000), 0f, h * 0.23f, w * 0.5f, h * 0.04f)
            drawCircle(Color.White, h * 0.06f, Offset(w * 0.72f, h * 0.3f))
            drawCircle(Color.White, h * 0.06f, Offset(w * 0.8f, h * 0.65f))
            drawCircle(Color.White, h * 0.06f, Offset(w * 0.65f, h * 0.7f))
        }
        "IN" -> {
            rect(Color(0xFFFF9933), 0f, 0f, w, h / 3f + 0.5f)
            rect(Color.White, 0f, h / 3f, w, h / 3f + 0.5f)
            rect(Color(0xFF138808), 0f, h * 2f / 3f, w, h / 3f + 0.5f)
            drawCircle(Color(0xFF000080), h * 0.13f, Offset(w * 0.5f, h * 0.5f), style = Stroke(1.2f))
        }
        "TR" -> {
            rect(Color(0xFFE30A17))
            drawCircle(Color.White, h * 0.22f, Offset(w * 0.38f, h * 0.5f))
            drawCircle(Color(0xFFE30A17), h * 0.17f, Offset(w * 0.43f, h * 0.5f))
            drawCircle(Color.White, h * 0.08f, Offset(w * 0.63f, h * 0.5f))
        }
        "CH" -> {
            rect(Color(0xFFFF0000))
            rect(Color.White, w * 0.43f, h * 0.2f, w * 0.14f, h * 0.6f)
            rect(Color.White, w * 0.29f, h * 0.4f, w * 0.42f, h * 0.2f)
        }
        "SE" -> {
            rect(Color(0xFF006AA7))
            rect(Color(0xFFFECC00), w * 0.28f, 0f, w * 0.12f, h)
            rect(Color(0xFFFECC00), 0f, h * 0.4f, w, h * 0.2f)
        }
        "FI" -> {
            rect(Color.White)
            rect(Color(0xFF003580), w * 0.28f, 0f, w * 0.14f, h)
            rect(Color(0xFF003580), 0f, h * 0.38f, w, h * 0.24f)
        }
        "NO" -> {
            rect(Color(0xFFBA0C2F))
            rect(Color.White, w * 0.26f, 0f, w * 0.16f, h)
            rect(Color.White, 0f, h * 0.36f, w, h * 0.28f)
            rect(Color(0xFF00205B), w * 0.29f, 0f, w * 0.10f, h)
            rect(Color(0xFF00205B), 0f, h * 0.42f, w, h * 0.16f)
        }
        "ES" -> {
            rect(Color(0xFFAA151B), 0f, 0f, w, h * 0.25f)
            rect(Color(0xFFF1BF00), 0f, h * 0.25f, w, h * 0.5f)
            rect(Color(0xFFAA151B), 0f, h * 0.75f, w, h * 0.25f)
        }
        "PL" -> {
            rect(Color.White, 0f, 0f, w, h * 0.5f)
            rect(Color(0xFFDC143C), 0f, h * 0.5f, w, h * 0.5f)
        }
        "UA" -> {
            rect(Color(0xFF005BBB), 0f, 0f, w, h * 0.5f)
            rect(Color(0xFFFFD500), 0f, h * 0.5f, w, h * 0.5f)
        }
        "ID" -> {
            rect(Color(0xFFCE1126), 0f, 0f, w, h * 0.5f)
            rect(Color.White, 0f, h * 0.5f, w, h * 0.5f)
        }
        "TH" -> {
            rect(Color(0xFFA51931))
            rect(Color.White, 0f, h / 6f, w, h * 4f / 6f)
            rect(Color(0xFF2D2A4A), 0f, h * 2f / 6f, w, h * 2f / 6f)
        }
        "VN" -> {
            rect(Color(0xFFDA251D))
            drawCircle(Color(0xFFFFFF00), h * 0.22f, Offset(w * 0.5f, h * 0.5f))
        }
        "MY" -> {
            val sh = h / 7f
            for (i in 0 until 7) rect(if (i % 2 == 0) Color(0xFFCC0001) else Color.White, 0f, i * sh, w, sh + 0.5f)
            rect(Color(0xFF010066), 0f, 0f, w * 0.5f, h * 4f / 7f)
            drawCircle(Color(0xFFFFCC00), h * 0.16f, Offset(w * 0.24f, h * 0.28f))
        }
        "PH" -> {
            rect(Color(0xFF0038A8), 0f, 0f, w, h * 0.5f)
            rect(Color(0xFFCE1126), 0f, h * 0.5f, w, h * 0.5f)
            val tri = Path().apply { moveTo(0f, 0f); lineTo(w * 0.45f, h * 0.5f); lineTo(0f, h); close() }
            drawPath(tri, Color.White)
            drawCircle(Color(0xFFFCD116), h * 0.1f, Offset(w * 0.16f, h * 0.5f))
        }
        "AE" -> {
            rect(Color(0xFF00732F), 0f, 0f, w, h / 3f + 0.5f)
            rect(Color.White, 0f, h / 3f, w, h / 3f + 0.5f)
            rect(Color.Black, 0f, h * 2f / 3f, w, h / 3f + 0.5f)
            rect(Color(0xFFFF0000), 0f, 0f, w * 0.26f, h)
        }
        "BR" -> {
            rect(Color(0xFF009C3B))
            val diamond = Path().apply {
                moveTo(w * 0.5f, h * 0.14f)
                lineTo(w * 0.86f, h * 0.5f)
                lineTo(w * 0.5f, h * 0.86f)
                lineTo(w * 0.14f, h * 0.5f)
                close()
            }
            drawPath(diamond, Color(0xFFFFDF00))
            drawCircle(Color(0xFF002776), h * 0.2f, Offset(w * 0.5f, h * 0.5f))
        }
        "AR" -> {
            rect(Color(0xFF74ACDF), 0f, 0f, w, h / 3f + 0.5f)
            rect(Color.White, 0f, h / 3f, w, h / 3f + 0.5f)
            rect(Color(0xFF74ACDF), 0f, h * 2f / 3f, w, h / 3f + 0.5f)
            drawCircle(Color(0xFFF6B40E), h * 0.13f, Offset(w * 0.5f, h * 0.5f))
        }
        "CN" -> {
            rect(Color(0xFFDE2910))
            drawCircle(Color(0xFFFFDE00), h * 0.14f, Offset(w * 0.22f, h * 0.32f))
            drawCircle(Color(0xFFFFDE00), h * 0.045f, Offset(w * 0.36f, h * 0.2f))
            drawCircle(Color(0xFFFFDE00), h * 0.045f, Offset(w * 0.38f, h * 0.36f))
        }
    }
}
