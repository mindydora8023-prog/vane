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
}

fun resolveRegionFlagEmoji(codeOrId: String, fallbackName: String = ""): String? {
    val norm = codeOrId.trim().uppercase()
    when (norm) {
        "HK", "HK-AUTO" -> return "🇭🇰"
        "JP", "JP-AUTO" -> return "🇯🇵"
        "US", "US-AUTO" -> return "🇺🇸"
        "SG", "SG-AUTO" -> return "🇸🇬"
        "TW", "TW-AUTO" -> return "🇹🇼"
        "KR", "KR-AUTO" -> return "🇰🇷"
        "DE", "DE-AUTO" -> return "🇩🇪"
        "GB", "UK", "GB-AUTO", "UK-AUTO" -> return "🇬🇧"
        "CA", "CA-AUTO" -> return "🇨🇦"
        "AU", "AU-AUTO" -> return "🇦🇺"
        "FR", "FR-AUTO" -> return "🇫🇷"
        "NL", "NL-AUTO" -> return "🇳🇱"
        "IN", "IN-AUTO" -> return "🇮🇳"
        "TR", "TR-AUTO" -> return "🇹🇷"
        "RU", "RU-AUTO" -> return "🇷🇺"
    }
    if (fallbackName.isNotBlank()) {
        val hint = fallbackName.uppercase()
        when {
            fallbackName.contains("台湾") || hint.contains("TAIWAN") -> return "🇹🇼"
            fallbackName.contains("香港") || hint.contains("HONG KONG") -> return "🇭🇰"
            fallbackName.contains("日本") || hint.contains("JAPAN") || hint.contains("TOKYO") -> return "🇯🇵"
            fallbackName.contains("美国") || hint.contains("UNITED STATES") -> return "🇺🇸"
            fallbackName.contains("新加坡") || hint.contains("SINGAPORE") -> return "🇸🇬"
            fallbackName.contains("韩国") || hint.contains("KOREA") -> return "🇰🇷"
            fallbackName.contains("德国") || hint.contains("GERMANY") -> return "🇩🇪"
            fallbackName.contains("英国") || hint.contains("LONDON") -> return "🇬🇧"
        }
    }
    return null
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
