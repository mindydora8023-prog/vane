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

private fun strokeIcon(name: String, builder: PathBuilder.() -> Unit): ImageVector =
    ImageVector.Builder(
        name = name,
        defaultWidth = 24.dp,
        defaultHeight = 24.dp,
        viewportWidth = 24f,
        viewportHeight = 24f,
    ).path(
        fill = null,
        stroke = SolidColor(Color.Black),
        strokeLineWidth = 2f,
        strokeLineCap = StrokeCap.Round,
        strokeLineJoin = StrokeJoin.Round,
        pathBuilder = builder,
    ).build()

object VaneIcons {
    val Proxy: ImageVector by lazy {
        strokeIcon("Proxy") {
            moveTo(12f, 2f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 22f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2f)
            moveTo(2f, 12f); lineTo(22f, 12f)
            moveTo(12f, 2f); quadTo(17f, 12f, 12f, 22f)
            moveTo(12f, 2f); quadTo(7f, 12f, 12f, 22f)
        }
    }

    val Connections: ImageVector by lazy {
        strokeIcon("Connections") {
            moveTo(22f, 12f); lineTo(18f, 12f); lineTo(15f, 20f); lineTo(9f, 4f); lineTo(6f, 12f); lineTo(2f, 12f)
        }
    }

    val Config: ImageVector by lazy {
        strokeIcon("Config") {
            moveTo(4f, 6f); lineTo(20f, 6f)
            moveTo(4f, 12f); lineTo(20f, 12f)
            moveTo(4f, 18f); lineTo(20f, 18f)
            moveTo(9f, 4f); lineTo(9f, 8f)
            moveTo(15f, 10f); lineTo(15f, 14f)
            moveTo(10f, 16f); lineTo(10f, 20f)
        }
    }

    val Search: ImageVector by lazy {
        strokeIcon("Search") {
            moveTo(18f, 11f)
            arcTo(7f, 7f, 0f, isMoreThanHalf = true, isPositiveArc = true, 4f, 11f)
            arcTo(7f, 7f, 0f, isMoreThanHalf = true, isPositiveArc = true, 18f, 11f)
            moveTo(16.5f, 16.5f); lineTo(21f, 21f)
        }
    }

    val Refresh: ImageVector by lazy {
        strokeIcon("Refresh") {
            moveTo(21f, 4f); lineTo(21f, 10f); lineTo(15f, 10f)
            moveTo(20.49f, 15f)
            arcTo(9f, 9f, 0f, isMoreThanHalf = true, isPositiveArc = true, 18.36f, 5.64f)
            lineTo(21f, 10f)
        }
    }

    val Bolt: ImageVector by lazy {
        strokeIcon("Bolt") {
            moveTo(13f, 2f); lineTo(4f, 14f); lineTo(12f, 14f); lineTo(11f, 22f); lineTo(20f, 10f); lineTo(12f, 10f); close()
        }
    }

    val Plus: ImageVector by lazy {
        strokeIcon("Plus") {
            moveTo(12f, 5f); lineTo(12f, 19f)
            moveTo(5f, 12f); lineTo(19f, 12f)
        }
    }

    val Close: ImageVector by lazy {
        strokeIcon("Close") {
            moveTo(18f, 6f); lineTo(6f, 18f)
            moveTo(6f, 6f); lineTo(18f, 18f)
        }
    }

    val Check: ImageVector by lazy {
        strokeIcon("Check") {
            moveTo(20f, 6f); lineTo(9f, 17f); lineTo(4f, 12f)
        }
    }

    val ChevronRight: ImageVector by lazy {
        strokeIcon("ChevronRight") {
            moveTo(9f, 6f); lineTo(15f, 12f); lineTo(9f, 18f)
        }
    }

    val Eye: ImageVector by lazy {
        strokeIcon("Eye") {
            moveTo(2f, 12f); quadTo(12f, 4f, 22f, 12f); quadTo(12f, 20f, 2f, 12f); close()
            moveTo(15f, 12f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9f, 12f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 15f, 12f)
        }
    }

    val EyeOff: ImageVector by lazy {
        strokeIcon("EyeOff") {
            moveTo(2f, 12f); quadTo(12f, 4f, 22f, 12f); quadTo(12f, 20f, 2f, 12f); close()
            moveTo(3f, 3f); lineTo(21f, 21f)
        }
    }

    val Direct: ImageVector by lazy {
        strokeIcon("Direct") {
            moveTo(12f, 22f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 22f)
            moveTo(8.5f, 15.5f); lineTo(15.5f, 8.5f)
            moveTo(9.5f, 8.5f); lineTo(15.5f, 8.5f); lineTo(15.5f, 14.5f)
        }
    }

    val Block: ImageVector by lazy {
        strokeIcon("Block") {
            moveTo(12f, 22f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 22f)
            moveTo(5f, 5f); lineTo(19f, 19f)
        }
    }

    val Code: ImageVector by lazy {
        strokeIcon("Code") {
            moveTo(16f, 18f); lineTo(22f, 12f); lineTo(16f, 6f)
            moveTo(8f, 6f); lineTo(2f, 12f); lineTo(8f, 18f)
        }
    }

    /**
     * Craft Playbook §3: Solid filled circles (radius 1.65f on 24f viewport) —
     * NEVER 0.01f tiny stroke segments.
     */
    val MoreHorizontal: ImageVector by lazy {
        ImageVector.Builder(
            name = "MoreHorizontal",
            defaultWidth = 24.dp,
            defaultHeight = 24.dp,
            viewportWidth = 24f,
            viewportHeight = 24f,
        ).path(
            fill = SolidColor(Color.Black),
            stroke = null,
        ) {
            listOf(5f, 12f, 19f).forEach { cx ->
                moveTo(cx + 1.65f, 12f)
                arcTo(1.65f, 1.65f, 0f, isMoreThanHalf = true, isPositiveArc = true, cx - 1.65f, 12f)
                arcTo(1.65f, 1.65f, 0f, isMoreThanHalf = true, isPositiveArc = true, cx + 1.65f, 12f)
                close()
            }
        }.build()
    }
}

/**
 * Fixed 20.dp leading slot for node & group lists (Craft Playbook §4):
 * renders region flag emoji when available, or an equal-width 18.dp semantic icon
 * so every row title starts on the exact same left vertical axis.
 */
@Composable
fun RegionOrSemanticLead(
    codeOrId: String,
    tint: Color = VaneTheme.colors.textSecondary,
) {
    val flag = when (codeOrId.uppercase()) {
        "HK", "HK-AUTO" -> "🇭🇰"
        "JP", "JP-AUTO" -> "🇯🇵"
        "US", "US-AUTO" -> "🇺🇸"
        "SG", "SG-AUTO" -> "🇸🇬"
        "TW", "TW-AUTO" -> "🇹🇼"
        "KR", "KR-AUTO" -> "🇰🇷"
        "DE", "DE-AUTO" -> "🇩🇪"
        "GB", "GB-AUTO" -> "🇬🇧"
        else -> null
    }
    Box(
        modifier = Modifier.size(20.dp),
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
                modifier = Modifier.size(17.dp),
            )
        }
    }
}
