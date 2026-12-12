package dev.vane.ui.theme

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathBuilder
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/** Vane dual-wing brand mark (#FF3D00 + crisp white V-arrow). */
@Composable
fun VaneLogo(size: Dp = 24.dp, modifier: Modifier = Modifier) {
    Canvas(modifier.size(size)) {
        val s = this.size.minDimension / 24f
        val radius = 5.8f * s

        drawRoundRect(
            color = Color(0xFFFF3D00),
            topLeft = Offset.Zero,
            size = Size(24f * s, 24f * s),
            cornerRadius = CornerRadius(radius, radius),
        )

        val leftPillar = Path().apply {
            moveTo(13.35f * s, 18.84f * s)
            lineTo(12.94f * s, 19.04f * s)
            lineTo(12.47f * s, 19.16f * s)
            lineTo(11.79f * s, 19.19f * s)
            lineTo(11.27f * s, 19.11f * s)
            lineTo(10.78f * s, 18.92f * s)
            lineTo(10.41f * s, 18.69f * s)
            lineTo(10.03f * s, 18.34f * s)
            lineTo(9.76f * s, 17.98f * s)
            lineTo(4.26f * s, 6f * s)
            lineTo(4.19f * s, 5.7f * s)
            lineTo(4.21f * s, 5.46f * s)
            lineTo(4.3f * s, 5.23f * s)
            lineTo(4.51f * s, 4.99f * s)
            lineTo(4.76f * s, 4.84f * s)
            lineTo(4.97f * s, 4.79f * s)
            lineTo(7.83f * s, 4.79f * s)
            lineTo(8.23f * s, 4.94f * s)
            lineTo(8.49f * s, 5.2f * s)
            lineTo(13.82f * s, 16.78f * s)
            lineTo(14.09f * s, 17.13f * s)
            lineTo(14.47f * s, 17.44f * s)
            lineTo(14.31f * s, 17.84f * s)
            lineTo(14.05f * s, 18.23f * s)
            lineTo(13.71f * s, 18.59f * s)
            close()
        }
        drawPath(path = leftPillar, color = Color.White)

        val arrow = Path().apply {
            moveTo(19.75f * s, 4.99f * s)
            lineTo(19.79f * s, 5.13f * s)
            lineTo(19.79f * s, 10.22f * s)
            lineTo(19.72f * s, 10.45f * s)
            lineTo(19.55f * s, 10.58f * s)
            lineTo(19.29f * s, 10.55f * s)
            lineTo(18f * s, 9.65f * s)
            lineTo(16.05f * s, 9.98f * s)
            lineTo(15.52f * s, 10.16f * s)
            lineTo(14.98f * s, 10.55f * s)
            lineTo(14.57f * s, 11.09f * s)
            lineTo(13.38f * s, 13.66f * s)
            lineTo(13.34f * s, 13.7f * s)
            lineTo(13.19f * s, 13.41f * s)
            lineTo(12.12f * s, 11.04f * s)
            lineTo(13.35f * s, 8.34f * s)
            lineTo(13.81f * s, 7.78f * s)
            lineTo(14.47f * s, 7.27f * s)
            lineTo(13.2f * s, 6.35f * s)
            lineTo(13.11f * s, 6.16f * s)
            lineTo(13.17f * s, 5.93f * s)
            lineTo(13.38f * s, 5.78f * s)
            lineTo(19.27f * s, 4.8f * s)
            lineTo(19.55f * s, 4.8f * s)
            lineTo(19.66f * s, 4.87f * s)
            close()
        }
        drawPath(path = arrow, color = Color.White)

        val tailWedge = Path().apply {
            moveTo(17.2f * s, 11.13f * s)
            lineTo(17.27f * s, 11.27f * s)
            lineTo(17.24f * s, 11.41f * s)
            lineTo(14.84f * s, 16.66f * s)
            lineTo(14.72f * s, 16.6f * s)
            lineTo(14.6f * s, 16.45f * s)
            lineTo(14.03f * s, 15.21f * s)
            lineTo(14.06f * s, 15.07f * s)
            lineTo(15.56f * s, 11.81f * s)
            lineTo(15.73f * s, 11.53f * s)
            lineTo(15.98f * s, 11.32f * s)
            lineTo(16.27f * s, 11.2f * s)
            lineTo(17.04f * s, 11.06f * s)
            close()
        }
        drawPath(path = tailWedge, color = Color.White)
    }
}

private fun strokeIcon(
    name: String,
    strokeWidth: Float = 2f,
    builder: PathBuilder.() -> Unit,
): ImageVector =
    ImageVector.Builder(
        name = name,
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).path(
        fill = null,
        stroke = SolidColor(Color.Black),
        strokeLineWidth = strokeWidth,
        strokeLineCap = StrokeCap.Round,
        strokeLineJoin = StrokeJoin.Round,
        pathBuilder = builder,
    ).build()

object VaneIcons {
    val Proxy: ImageVector by lazy {
        strokeIcon("Proxy", 1.85f) {
            moveTo(12f, 2.5f)
            arcTo(9.5f, 9.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 21.5f)
            arcTo(9.5f, 9.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2.5f)
            moveTo(2.8f, 12f); lineTo(21.2f, 12f)
            moveTo(12f, 2.5f); quadTo(16.6f, 12f, 12f, 21.5f)
            moveTo(12f, 2.5f); quadTo(7.4f, 12f, 12f, 21.5f)
        }
    }

    val Search: ImageVector by lazy {
        strokeIcon("Search", 2f) {
            moveTo(17.5f, 11f)
            arcTo(6.5f, 6.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 4.5f, 11f)
            arcTo(6.5f, 6.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 17.5f, 11f)
            moveTo(16f, 16f); lineTo(20.5f, 20.5f)
        }
    }

    val Refresh: ImageVector by lazy {
        strokeIcon("Refresh", 1.9f) {
            moveTo(18.55f, 16.59f)
            arcTo(8f, 8f, 0f, isMoreThanHalf = false, isPositiveArc = true, 4f, 12f)
            arcTo(8f, 8f, 0f, isMoreThanHalf = false, isPositiveArc = true, 19.16f, 8.43f)
            moveTo(19.16f, 3.8f)
            lineTo(19.16f, 8.43f)
            lineTo(14.53f, 8.43f)
        }
    }

    val Bolt: ImageVector by lazy {
        strokeIcon("Bolt", 1.9f) {
            moveTo(13f, 2.5f); lineTo(4.5f, 13.8f); lineTo(12f, 13.8f); lineTo(11f, 21.5f); lineTo(19.5f, 10.2f); lineTo(12f, 10.2f); close()
        }
    }

    val Plus: ImageVector by lazy {
        strokeIcon("Plus", 2f) {
            moveTo(12f, 5f); lineTo(12f, 19f)
            moveTo(5f, 12f); lineTo(19f, 12f)
        }
    }

    val Close: ImageVector by lazy {
        strokeIcon("Close", 2f) {
            moveTo(17.5f, 6.5f); lineTo(6.5f, 17.5f)
            moveTo(6.5f, 6.5f); lineTo(17.5f, 17.5f)
        }
    }

    val Check: ImageVector by lazy {
        strokeIcon("Check", 2.3f) {
            moveTo(19.5f, 6.5f); lineTo(9.2f, 17f); lineTo(4.5f, 12.3f)
        }
    }

    val ChevronRight: ImageVector by lazy {
        strokeIcon("ChevronRight", 2.1f) {
            moveTo(9.5f, 6.5f); lineTo(15f, 12f); lineTo(9.5f, 17.5f)
        }
    }

    val Eye: ImageVector by lazy {
        strokeIcon("Eye", 1.9f) {
            moveTo(2f, 12f); quadTo(12f, 4f, 22f, 12f); quadTo(12f, 20f, 2f, 12f); close()
            moveTo(15f, 12f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9f, 12f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 15f, 12f)
        }
    }

    val EyeOff: ImageVector by lazy {
        strokeIcon("EyeOff", 1.9f) {
            moveTo(2f, 12f); quadTo(12f, 4f, 22f, 12f); quadTo(12f, 20f, 2f, 12f); close()
            moveTo(3f, 3f); lineTo(21f, 21f)
        }
    }

    val Direct: ImageVector by lazy {
        strokeIcon("Direct", 1.9f) {
            moveTo(7f, 17f); lineTo(17f, 7f)
            moveTo(8.5f, 7f); lineTo(17f, 7f); lineTo(17f, 15.5f)
        }
    }

    val Block: ImageVector by lazy {
        strokeIcon("Block", 1.9f) {
            moveTo(12f, 21f)
            arcTo(9f, 9f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 3f)
            arcTo(9f, 9f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 21f)
            moveTo(5.7f, 5.7f); lineTo(18.3f, 18.3f)
        }
    }

    val Edit: ImageVector by lazy {
        strokeIcon("Edit", 1.85f) {
            moveTo(16.5f, 3.8f)
            lineTo(20.2f, 7.5f)
            lineTo(8.3f, 19.4f)
            lineTo(4.2f, 20.2f)
            lineTo(5f, 16.1f)
            close()
            moveTo(14.3f, 6f)
            lineTo(18f, 9.7f)
        }
    }

    val MinusCircle: ImageVector by lazy {
        strokeIcon("MinusCircle", 2f) {
            moveTo(12f, 21f)
            arcTo(9f, 9f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 3f)
            arcTo(9f, 9f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 21f)
            moveTo(8f, 12f); lineTo(16f, 12f)
        }
    }

    val Pin: ImageVector by lazy {
        strokeIcon("Pin", 1.9f) {
            // Crisp target-pin ring + center lock dot + bottom anchor stem
            moveTo(12f, 16.5f)
            arcTo(6.5f, 6.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 3.5f)
            arcTo(6.5f, 6.5f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 16.5f)
            moveTo(12f, 12f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 8f)
            arcTo(2f, 2f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 12f)
            moveTo(12f, 16.5f); lineTo(12f, 21f)
        }
    }
}

private val VALID_ISO_REGION_CODES: Set<String> = setOf(
    "AD", "AE", "AF", "AG", "AI", "AL", "AM", "AO", "AQ", "AR",
    "AS", "AT", "AU", "AW", "AX", "AZ", "BA", "BB", "BD", "BE",
    "BF", "BG", "BH", "BI", "BJ", "BL", "BM", "BN", "BO", "BQ",
    "BR", "BS", "BT", "BV", "BW", "BY", "BZ", "CA", "CC", "CD",
    "CF", "CG", "CH", "CI", "CK", "CL", "CM", "CN", "CO", "CR",
    "CU", "CV", "CW", "CX", "CY", "CZ", "DE", "DJ", "DK", "DM",
    "DO", "DZ", "EC", "EE", "EG", "EH", "ER", "ES", "ET", "EU",
    "FI", "FJ", "FK", "FM", "FO", "FR", "GA", "GB", "GD", "GE",
    "GF", "GG", "GH", "GI", "GL", "GM", "GN", "GP", "GQ", "GR",
    "GS", "GT", "GU", "GW", "GY", "HK", "HM", "HN", "HR", "HT",
    "HU", "ID", "IE", "IL", "IM", "IN", "IO", "IQ", "IR", "IS",
    "IT", "JE", "JM", "JO", "JP", "KE", "KG", "KH", "KI", "KM",
    "KN", "KP", "KR", "KW", "KY", "KZ", "LA", "LB", "LC", "LI",
    "LK", "LR", "LS", "LT", "LU", "LV", "LY", "MA", "MC", "MD",
    "ME", "MF", "MG", "MH", "MK", "ML", "MM", "MN", "MO", "MP",
    "MQ", "MR", "MS", "MT", "MU", "MV", "MW", "MX", "MY", "MZ",
    "NA", "NC", "NE", "NF", "NG", "NI", "NL", "NO", "NP", "NR",
    "NU", "NZ", "OM", "PA", "PE", "PF", "PG", "PH", "PK", "PL",
    "PM", "PN", "PR", "PS", "PT", "PW", "PY", "QA", "RE", "RO",
    "RS", "RU", "RW", "SA", "SB", "SC", "SD", "SE", "SG", "SH",
    "SI", "SJ", "SK", "SL", "SM", "SN", "SO", "SR", "SS", "ST",
    "SV", "SX", "SY", "SZ", "TC", "TD", "TF", "TG", "TH", "TJ",
    "TK", "TL", "TM", "TN", "TO", "TR", "TT", "TV", "TW", "TZ",
    "UA", "UG", "UM", "UN", "US", "UY", "UZ", "VA", "VC", "VE",
    "VG", "VI", "VN", "VU", "WF", "WS", "XK", "YE", "YT", "ZA",
    "ZM", "ZW",
)

private val FALLBACK_NAME_REGIONS: List<Pair<String, String>> = listOf(
    "印度尼西亚" to "ID", "印尼" to "ID", "雅加达" to "ID", "INDONESIA" to "ID",
    "马来西亚" to "MY", "吉隆坡" to "MY", "MALAYSIA" to "MY",
    "澳大利亚" to "AU", "澳洲" to "AU", "悉尼" to "AU", "墨尔本" to "AU", "AUSTRALIA" to "AU", "SYDNEY" to "AU",
    "马尔代夫" to "MV", "MALDIVES" to "MV",
    "巴基斯坦" to "PK", "PAKISTAN" to "PK",
    "新加坡" to "SG", "狮城" to "SG", "SINGAPORE" to "SG",
    "新西兰" to "NZ", "奥克兰" to "NZ", "NEW ZEALAND" to "NZ",
    "菲律宾" to "PH", "马尼拉" to "PH", "PHILIPPINES" to "PH",
    "加拿大" to "CA", "多伦多" to "CA", "温哥华" to "CA", "CANADA" to "CA",
    "墨西哥" to "MX", "MEXICO" to "MX",
    "阿根廷" to "AR", "ARGENTINA" to "AR",
    "意大利" to "IT", "米兰" to "IT", "罗马" to "IT", "ITALY" to "IT",
    "西班牙" to "ES", "马德里" to "ES", "SPAIN" to "ES",
    "葡萄牙" to "PT", "PORTUGAL" to "PT",
    "土耳其" to "TR", "伊斯坦布尔" to "TR", "TURKEY" to "TR", "TURKIYE" to "TR",
    "俄罗斯" to "RU", "莫斯科" to "RU", "RUSSIA" to "RU",
    "乌克兰" to "UA", "UKRAINE" to "UA",
    "阿联酋" to "AE", "迪拜" to "AE", "DUBAI" to "AE",
    "柬埔寨" to "KH", "哈萨克" to "KZ", "孟加拉" to "BD", "尼泊尔" to "NP",
    "台湾" to "TW", "台灣" to "TW", "台北" to "TW", "高雄" to "TW", "TAIWAN" to "TW", "TAIPEI" to "TW",
    "香港" to "HK", "HONG KONG" to "HK",
    "澳门" to "MO", "澳門" to "MO", "MACAU" to "MO", "MACAO" to "MO",
    "日本" to "JP", "东京" to "JP", "大阪" to "JP", "JAPAN" to "JP", "TOKYO" to "JP", "OSAKA" to "JP",
    "美国" to "US", "美國" to "US", "洛杉矶" to "US", "圣何塞" to "US", "西雅图" to "US", "纽约" to "US", "硅谷" to "US", "UNITED STATES" to "US",
    "关岛" to "GU", "GUAM" to "GU",
    "韩国" to "KR", "韓國" to "KR", "首尔" to "KR", "KOREA" to "KR", "SEOUL" to "KR",
    "德国" to "DE", "法兰克福" to "DE", "GERMANY" to "DE", "FRANKFURT" to "DE",
    "英国" to "GB", "伦敦" to "GB", "UNITED KINGDOM" to "GB", "LONDON" to "GB",
    "法国" to "FR", "巴黎" to "FR", "FRANCE" to "FR", "PARIS" to "FR",
    "荷兰" to "NL", "阿姆斯特丹" to "NL", "NETHERLANDS" to "NL", "AMSTERDAM" to "NL",
    "泰国" to "TH", "曼谷" to "TH", "THAILAND" to "TH", "BANGKOK" to "TH",
    "越南" to "VN", "胡志明" to "VN", "河内" to "VN", "VIETNAM" to "VN",
    "印度" to "IN", "孟买" to "IN", "INDIA" to "IN", "MUMBAI" to "IN",
    "巴西" to "BR", "圣保罗" to "BR", "BRAZIL" to "BR",
    "智利" to "CL", "CHILE" to "CL",
    "瑞士" to "CH", "苏黎世" to "CH", "SWITZERLAND" to "CH",
    "瑞典" to "SE", "SWEDEN" to "SE",
    "挪威" to "NO", "NORWAY" to "NO",
    "芬兰" to "FI", "FINLAND" to "FI",
    "丹麦" to "DK", "DENMARK" to "DK",
    "波兰" to "PL", "POLAND" to "PL",
    "奥地利" to "AT", "AUSTRIA" to "AT",
    "比利时" to "BE", "BELGIUM" to "BE",
    "爱尔兰" to "IE", "IRELAND" to "IE",
    "冰岛" to "IS", "ICELAND" to "IS",
    "捷克" to "CZ", "匈牙利" to "HU", "罗马尼亚" to "RO", "希腊" to "GR",
    "以色列" to "IL", "沙特" to "SA", "卡塔尔" to "QA", "南非" to "ZA", "埃及" to "EG", "尼日利亚" to "NG",
)

private fun isoCodeToFlagEmoji(iso2: String): String {
    val first = 0x1F1E6 + (iso2[0] - 'A')
    val second = 0x1F1E6 + (iso2[1] - 'A')
    return String(intArrayOf(first, second), 0, 2)
}

private fun extractFirstUnicodeFlagEmoji(text: String): String? {
    var idx = 0
    var prevRi = -1
    while (idx < text.length) {
        val cp = Character.codePointAt(text, idx)
        idx += Character.charCount(cp)
        if (cp in 0x1F1E6..0x1F1FF) {
            if (prevRi in 0x1F1E6..0x1F1FF) {
                var code = String(
                    charArrayOf(
                        ('A'.code + (prevRi - 0x1F1E6)).toChar(),
                        ('A'.code + (cp - 0x1F1E6)).toChar(),
                    ),
                )
                if (code == "UK") code = "GB"
                if (VALID_ISO_REGION_CODES.contains(code)) {
                    return isoCodeToFlagEmoji(code)
                }
                prevRi = -1
                continue
            }
            prevRi = cp
            continue
        }
        if (cp == 0xFE0F) continue
        prevRi = -1
    }
    return null
}

fun resolveRegionFlagEmoji(codeOrId: String, fallbackName: String = ""): String? {
    var norm = codeOrId.trim().uppercase().removeSuffix("-AUTO")
    if (norm == "UK") norm = "GB"
    if (norm.length == 2 && VALID_ISO_REGION_CODES.contains(norm)) {
        // Guard against user strategy group ID "ai" ("AI 服务") matching Anguilla (AI).
        val isAiStrategyGroup = norm == "AI" &&
            !fallbackName.contains("安圭拉") &&
            !fallbackName.contains("ANGUILLA", ignoreCase = true)
        if (!isAiStrategyGroup) {
            return isoCodeToFlagEmoji(norm)
        }
    }
    if (fallbackName.isNotBlank()) {
        extractFirstUnicodeFlagEmoji(fallbackName)?.let { return it }

        val upper = fallbackName.uppercase()
        var bestIdx = Int.MAX_VALUE
        var bestLen = 0
        var bestCode: String? = null
        for ((kw, iso) in FALLBACK_NAME_REGIONS) {
            val pos = upper.indexOf(kw)
            if (pos >= 0 && (pos < bestIdx || (pos == bestIdx && kw.length > bestLen))) {
                bestIdx = pos
                bestLen = kw.length
                bestCode = iso
            }
        }
        if (bestCode != null) {
            return isoCodeToFlagEmoji(bestCode)
        }

        // Tokenize contiguous ASCII letter runs [A-Za-z]+ so labels like "GCP TW",
        // "GCP-TPE", or "US-West" match cleanly without false positives on "network"/"plus".
        for (word in extractAsciiTokensUpper(upper)) {
            val iso = FALLBACK_ASCII_WORD_REGIONS[word]
            if (iso != null) {
                return isoCodeToFlagEmoji(iso)
            }
        }
    }
    return null
}

private val FALLBACK_ASCII_WORD_REGIONS: Map<String, String> = mapOf(
    "HK" to "HK", "HKG" to "HK", "HONGKONG" to "HK",
    "MO" to "MO", "MAC" to "MO",
    "TW" to "TW", "TWN" to "TW", "TPE" to "TW",
    "JP" to "JP", "JPN" to "JP", "TYO" to "JP", "NRT" to "JP", "KIX" to "JP", "OSA" to "JP",
    "KR" to "KR", "KOR" to "KR", "ICN" to "KR", "SEL" to "KR",
    "SG" to "SG", "SGP" to "SG", "SIN" to "SG",
    "US" to "US", "USA" to "US", "LAX" to "US", "SJC" to "US", "SEA" to "US", "NYC" to "US", "ORD" to "US", "DFW" to "US",
    "GU" to "GU", "GUM" to "GU",
    "CA" to "CA", "CAN" to "CA", "YYZ" to "CA", "YVR" to "CA",
    "MX" to "MX", "MEX" to "MX",
    "DE" to "DE", "DEU" to "DE", "FRA" to "DE",
    "GB" to "GB", "GBR" to "GB", "UK" to "GB", "LON" to "GB", "LHR" to "GB",
    "FR" to "FR", "CDG" to "FR",
    "NL" to "NL", "NLD" to "NL", "AMS" to "NL",
    "AU" to "AU", "AUS" to "AU", "SYD" to "AU", "MEL" to "AU",
    "NZ" to "NZ", "NZL" to "NZ", "AKL" to "NZ",
    "TH" to "TH", "THA" to "TH", "BKK" to "TH",
    "MYS" to "MY", "KUL" to "MY",
    "VN" to "VN", "VNM" to "VN", "SGN" to "VN", "HAN" to "VN",
    "IDN" to "ID", "CGK" to "ID",
    "PH" to "PH", "PHL" to "PH", "MNL" to "PH",
    "IND" to "IN", "BOM" to "IN",
    "PK" to "PK", "PAK" to "PK",
    "MV" to "MV", "MDV" to "MV",
    "ITA" to "IT",
    "ES" to "ES", "ESP" to "ES",
    "PT" to "PT", "PRT" to "PT",
    "CH" to "CH", "CHE" to "CH", "ZRH" to "CH",
    "SE" to "SE", "SWE" to "SE",
    "FI" to "FI", "FIN" to "FI",
    "DK" to "DK", "DNK" to "DK",
    "PL" to "PL", "POL" to "PL",
    "UA" to "UA", "UKR" to "UA",
    "RU" to "RU", "RUS" to "RU",
    "TR" to "TR", "TUR" to "TR", "IST" to "TR",
    "AE" to "AE", "UAE" to "AE", "DXB" to "AE",
    "IL" to "IL", "ISR" to "IL",
    "ZA" to "ZA", "ZAF" to "ZA",
    "BR" to "BR", "BRA" to "BR", "GRU" to "BR",
    "AR" to "AR", "ARG" to "AR", "EZE" to "AR",
    "CL" to "CL", "CHL" to "CL",
    "CO" to "CO", "COL" to "CO",
)

private fun extractAsciiTokensUpper(upperText: String): List<String> {
    val out = ArrayList<String>(6)
    var start = -1
    for (i in upperText.indices) {
        val c = upperText[i]
        if (c in 'A'..'Z') {
            if (start < 0) start = i
        } else if (start >= 0) {
            out.add(upperText.substring(start, i))
            start = -1
        }
    }
    if (start >= 0) {
        out.add(upperText.substring(start))
    }
    return out
}

/**
 * Fixed 18.dp leading slot for node & strategy group rows in the bottom sheet:
 * renders region flag emoji when available, or a clean 16.dp semantic icon so
 * every row title and inset hairline starts on the exact same vertical axis.
 */
@Composable
fun RegionOrSemanticLead(
    codeOrId: String,
    fallbackName: String = "",
    tint: Color = VaneTheme.colors.textSecondary,
) {
    val flag = resolveRegionFlagEmoji(codeOrId, fallbackName)
    Box(
        modifier = Modifier.size(18.dp),
        contentAlignment = Alignment.Center,
    ) {
        if (flag != null) {
            Text(text = flag, fontSize = 14.sp)
        } else {
            val icon = when (codeOrId.lowercase()) {
                "auto" -> VaneIcons.Bolt
                "pin" -> VaneIcons.Pin
                "direct" -> VaneIcons.Direct
                "block", "reject" -> VaneIcons.Block
                else -> VaneIcons.Proxy
            }
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = tint,
                modifier = Modifier.size(15.dp),
            )
        }
    }
}
