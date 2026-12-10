package dev.vane.ui.theme

// Hand-crafted 24dp linear vector icons + VaneLogo matching Desktop's Lucide style
// (2dp stroke, round caps & joins). Built directly so the APK pays zero dependency bloat.

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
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

private fun strokeIcon(name: String, block: PathBuilder.() -> Unit): ImageVector =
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
        pathBuilder = block,
    ).build()

/** Brand mark: Vane red-orange (#FF3D00) & white V-arrow mark matching Desktop & Launcher icon. */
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

object VaneIcons {
    val Overview: ImageVector by lazy {
        strokeIcon("Overview") {
            moveTo(3f, 4f); lineTo(10f, 4f); lineTo(10f, 11f); lineTo(3f, 11f); close()
            moveTo(14f, 4f); lineTo(21f, 4f); lineTo(21f, 9f); lineTo(14f, 9f); close()
            moveTo(14f, 13f); lineTo(21f, 13f); lineTo(21f, 20f); lineTo(14f, 20f); close()
            moveTo(3f, 15f); lineTo(10f, 15f); lineTo(10f, 20f); lineTo(3f, 20f); close()
        }
    }

    val Activity: ImageVector by lazy {
        strokeIcon("Activity") {
            moveTo(22f, 12f); lineTo(18f, 12f); lineTo(15f, 21f); lineTo(9f, 3f); lineTo(6f, 12f); lineTo(2f, 12f)
        }
    }

    val Providers: ImageVector by lazy {
        strokeIcon("Providers") {
            moveTo(12f, 2f); lineTo(2f, 7f); lineTo(12f, 12f); lineTo(22f, 7f); close()
            moveTo(2f, 12f); lineTo(12f, 17f); lineTo(22f, 12f)
            moveTo(2f, 17f); lineTo(12f, 22f); lineTo(22f, 17f)
        }
    }

    val Routes: ImageVector by lazy {
        strokeIcon("Routes") {
            moveTo(6f, 3f); lineTo(6f, 15f)
            moveTo(18f, 9f); lineTo(18f, 21f)
            moveTo(6f, 9f); lineTo(18f, 15f)
            moveTo(4f, 3f); lineTo(8f, 3f)
            moveTo(16f, 21f); lineTo(20f, 21f)
        }
    }

    val Settings: ImageVector by lazy {
        strokeIcon("Settings") {
            moveTo(4f, 6f); lineTo(20f, 6f)
            moveTo(4f, 12f); lineTo(20f, 12f)
            moveTo(4f, 18f); lineTo(20f, 18f)
            moveTo(9f, 4f); lineTo(9f, 8f)
            moveTo(15f, 10f); lineTo(15f, 14f)
            moveTo(10f, 16f); lineTo(10f, 20f)
        }
    }

    val Power: ImageVector by lazy {
        strokeIcon("Power") {
            moveTo(12f, 2f); lineTo(12f, 12f)
            moveTo(18.36f, 6.64f)
            arcTo(9f, 9f, 0f, isMoreThanHalf = true, isPositiveArc = true, 5.64f, 6.64f)
        }
    }

    val Zap: ImageVector by lazy {
        strokeIcon("Zap") {
            moveTo(13f, 2f); lineTo(3f, 14f); lineTo(12f, 14f); lineTo(11f, 22f); lineTo(21f, 10f); lineTo(12f, 10f); close()
        }
    }

    val Refresh: ImageVector by lazy {
        strokeIcon("Refresh") {
            moveTo(21f, 12f)
            arcTo(9f, 9f, 0f, isMoreThanHalf = true, isPositiveArc = true, 18.36f, 5.64f)
            lineTo(21f, 8f)
            moveTo(21f, 3f); lineTo(21f, 8f); lineTo(16f, 8f)
        }
    }

    val Plus: ImageVector by lazy {
        strokeIcon("Plus") {
            moveTo(12f, 5f); lineTo(12f, 19f)
            moveTo(5f, 12f); lineTo(19f, 12f)
        }
    }

    val Upload: ImageVector by lazy {
        strokeIcon("Upload") {
            moveTo(21f, 15f); lineTo(21f, 19f); lineTo(3f, 19f); lineTo(3f, 15f)
            moveTo(17f, 8f); lineTo(12f, 3f); lineTo(7f, 8f)
            moveTo(12f, 3f); lineTo(12f, 15f)
        }
    }

    val Search: ImageVector by lazy {
        strokeIcon("Search") {
            moveTo(11f, 19f)
            arcTo(8f, 8f, 0f, isMoreThanHalf = true, isPositiveArc = true, 11f, 3f)
            arcTo(8f, 8f, 0f, isMoreThanHalf = true, isPositiveArc = true, 11f, 19f)
            moveTo(21f, 21f); lineTo(16.65f, 16.65f)
        }
    }

    val Lock: ImageVector by lazy {
        strokeIcon("Lock") {
            moveTo(5f, 11f); lineTo(19f, 11f); lineTo(19f, 21f); lineTo(5f, 21f); close()
            moveTo(7f, 11f); lineTo(7f, 7f)
            arcTo(5f, 5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 17f, 7f)
            lineTo(17f, 11f)
        }
    }

    val Check: ImageVector by lazy {
        strokeIcon("Check") {
            moveTo(20f, 6f); lineTo(9f, 17f); lineTo(4f, 12f)
        }
    }

    val Close: ImageVector by lazy {
        strokeIcon("Close") {
            moveTo(18f, 6f); lineTo(6f, 18f)
            moveTo(6f, 6f); lineTo(18f, 18f)
        }
    }

    val Trash: ImageVector by lazy {
        strokeIcon("Trash") {
            moveTo(3f, 6f); lineTo(21f, 6f)
            moveTo(8f, 6f); lineTo(8f, 4f); lineTo(16f, 4f); lineTo(16f, 6f)
            moveTo(19f, 6f); lineTo(18f, 20f); lineTo(6f, 20f); lineTo(5f, 6f)
        }
    }

    val Copy: ImageVector by lazy {
        strokeIcon("Copy") {
            moveTo(9f, 9f); lineTo(20f, 9f); lineTo(20f, 20f); lineTo(9f, 20f); close()
            moveTo(5f, 15f); lineTo(4f, 15f); lineTo(4f, 4f); lineTo(15f, 4f); lineTo(15f, 5f)
        }
    }

    val ChevronRight: ImageVector by lazy {
        strokeIcon("ChevronRight") {
            moveTo(9f, 18f); lineTo(15f, 12f); lineTo(9f, 6f)
        }
    }

    val ArrowBack: ImageVector by lazy {
        strokeIcon("ArrowBack") {
            moveTo(19f, 12f); lineTo(5f, 12f)
            moveTo(12f, 19f); lineTo(5f, 12f); lineTo(12f, 5f)
        }
    }

    val ArrowUp: ImageVector by lazy {
        strokeIcon("ArrowUp") {
            moveTo(12f, 19f); lineTo(12f, 5f)
            moveTo(6f, 11f); lineTo(12f, 5f); lineTo(18f, 11f)
        }
    }

    val ArrowDown: ImageVector by lazy {
        strokeIcon("ArrowDown") {
            moveTo(12f, 5f); lineTo(12f, 19f)
            moveTo(6f, 13f); lineTo(12f, 19f); lineTo(18f, 13f)
        }
    }

    val Globe: ImageVector by lazy {
        strokeIcon("Globe") {
            moveTo(12f, 22f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 22f)
            moveTo(2f, 12f); lineTo(22f, 12f)
            moveTo(12f, 2f); quadTo(16f, 12f, 12f, 22f)
            moveTo(12f, 2f); quadTo(8f, 12f, 12f, 22f)
        }
    }

    val Sort: ImageVector by lazy {
        strokeIcon("Sort") {
            moveTo(3f, 8f); lineTo(7f, 4f); lineTo(11f, 8f)
            moveTo(7f, 4f); lineTo(7f, 20f)
            moveTo(21f, 16f); lineTo(17f, 20f); lineTo(13f, 16f)
            moveTo(17f, 20f); lineTo(17f, 4f)
        }
    }

    val Gauge: ImageVector by lazy {
        strokeIcon("Gauge") {
            moveTo(12f, 14f); lineTo(16f, 10f)
            moveTo(3.34f, 17f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 20.66f, 17f)
        }
    }

    val Shield: ImageVector by lazy {
        strokeIcon("Shield") {
            moveTo(12f, 22f); quadTo(20f, 18f, 20f, 11f); lineTo(20f, 5f); lineTo(12f, 2f); lineTo(4f, 5f); lineTo(4f, 11f); quadTo(4f, 18f, 12f, 22f); close()
        }
    }

    val Cloud: ImageVector by lazy {
        strokeIcon("Cloud") {
            moveTo(17.5f, 19f); lineTo(7f, 19f)
            arcTo(4.5f, 4.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 6.5f, 10.1f)
            arcTo(5.5f, 5.5f, 0f, isMoreThanHalf = false, isPositiveArc = true, 17f, 8.5f)
            arcTo(4f, 4f, 0f, isMoreThanHalf = false, isPositiveArc = true, 17.5f, 19f)
            close()
        }
    }

    val Apps: ImageVector by lazy {
        strokeIcon("Apps") {
            moveTo(4f, 4f); lineTo(10f, 4f); lineTo(10f, 10f); lineTo(4f, 10f); close()
            moveTo(14f, 4f); lineTo(20f, 4f); lineTo(20f, 10f); lineTo(14f, 10f); close()
            moveTo(4f, 14f); lineTo(10f, 14f); lineTo(10f, 20f); lineTo(4f, 20f); close()
            moveTo(14f, 14f); lineTo(20f, 14f); lineTo(20f, 20f); lineTo(14f, 20f); close()
        }
    }

    val Network: ImageVector by lazy {
        strokeIcon("Network") {
            moveTo(12f, 3f); lineTo(12f, 9f)
            moveTo(5f, 15f); lineTo(19f, 15f)
            moveTo(5f, 15f); lineTo(5f, 20f)
            moveTo(12f, 9f); lineTo(12f, 15f)
            moveTo(19f, 15f); lineTo(19f, 20f)
            moveTo(9f, 3f); lineTo(15f, 3f)
        }
    }

    val Warning: ImageVector by lazy {
        ImageVector.Builder(
            name = "Warning",
            defaultWidth = 24.dp,
            defaultHeight = 24.dp,
            viewportWidth = 24f,
            viewportHeight = 24f,
        ).apply {
            path(
                fill = null,
                stroke = SolidColor(Color.Black),
                strokeLineWidth = 1.9f,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
            ) {
                moveTo(12f, 3f); lineTo(22f, 20f); lineTo(2f, 20f); close()
                moveTo(12f, 9f); lineTo(12f, 13.5f)
            }
            path(fill = SolidColor(Color.Black)) {
                moveTo(12f, 15.8f)
                arcTo(1.2f, 1.2f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 18.2f)
                arcTo(1.2f, 1.2f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 15.8f)
                close()
            }
        }.build()
    }

    val Compass: ImageVector by lazy {
        strokeIcon("Compass") {
            moveTo(12f, 22f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 22f)
            moveTo(16.2f, 7.8f); lineTo(14.1f, 14.1f); lineTo(7.8f, 16.2f); lineTo(9.9f, 9.9f); close()
        }
    }

    val Pause: ImageVector by lazy {
        strokeIcon("Pause") {
            moveTo(9f, 5f); lineTo(9f, 19f)
            moveTo(15f, 5f); lineTo(15f, 19f)
        }
    }

    val Play: ImageVector by lazy {
        strokeIcon("Play") {
            moveTo(6f, 4f); lineTo(20f, 12f); lineTo(6f, 20f); close()
        }
    }

    val Link: ImageVector by lazy {
        strokeIcon("Link") {
            moveTo(10f, 13f); quadTo(12f, 15f, 14.5f, 12.5f); lineTo(17.5f, 9.5f)
            arcTo(3.5f, 3.5f, 0f, isMoreThanHalf = false, isPositiveArc = false, 12.5f, 4.5f)
            lineTo(10.5f, 6.5f)
            moveTo(14f, 11f); quadTo(12f, 9f, 9.5f, 11.5f); lineTo(6.5f, 14.5f)
            arcTo(3.5f, 3.5f, 0f, isMoreThanHalf = false, isPositiveArc = false, 11.5f, 19.5f)
            lineTo(13.5f, 17.5f)
        }
    }

    val Filter: ImageVector by lazy {
        strokeIcon("Filter") {
            moveTo(3f, 5f); lineTo(21f, 5f); lineTo(14f, 13f); lineTo(14f, 19f); lineTo(10f, 21f); lineTo(10f, 13f); close()
        }
    }

    val Eye: ImageVector by lazy {
        strokeIcon("Eye") {
            moveTo(2f, 12f)
            quadTo(12f, 3f, 22f, 12f)
            quadTo(12f, 21f, 2f, 12f)
            close()
            moveTo(15f, 12f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 9f, 12f)
            arcTo(3f, 3f, 0f, isMoreThanHalf = true, isPositiveArc = true, 15f, 12f)
        }
    }

    val EyeOff: ImageVector by lazy {
        strokeIcon("EyeOff") {
            moveTo(2f, 12f)
            quadTo(12f, 3f, 22f, 12f)
            quadTo(12f, 21f, 2f, 12f)
            close()
            moveTo(3f, 3f); lineTo(21f, 21f)
        }
    }

    val ChevronDown: ImageVector by lazy {
        strokeIcon("ChevronDown") {
            moveTo(6f, 9f); lineTo(12f, 15f); lineTo(18f, 9f)
        }
    }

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
                moveTo(cx + 1.6f, 12f)
                arcTo(1.6f, 1.6f, 0f, isMoreThanHalf = true, isPositiveArc = true, cx - 1.6f, 12f)
                arcTo(1.6f, 1.6f, 0f, isMoreThanHalf = true, isPositiveArc = true, cx + 1.6f, 12f)
                close()
            }
        }.build()
    }

    val Ban: ImageVector by lazy {
        strokeIcon("Ban") {
            moveTo(12f, 22f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 22f)
            moveTo(4.93f, 4.93f); lineTo(19.07f, 19.07f)
        }
    }

    val ArrowUpRight: ImageVector by lazy {
        strokeIcon("ArrowUpRight") {
            moveTo(6f, 18f); lineTo(18f, 6f)
            moveTo(8f, 6f); lineTo(18f, 6f); lineTo(18f, 16f)
        }
    }

    /** Circled direct-arrow matching Ban's exact 20dp optical diameter. */
    val ArrowUpRightCircle: ImageVector by lazy {
        strokeIcon("ArrowUpRightCircle") {
            moveTo(12f, 22f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 22f)
            moveTo(8.5f, 15.5f); lineTo(15.5f, 8.5f)
            moveTo(9.5f, 8.5f); lineTo(15.5f, 8.5f); lineTo(15.5f, 14.5f)
        }
    }

    val ArrowDownUp: ImageVector by lazy {
        strokeIcon("ArrowDownUp") {
            moveTo(3f, 16f); lineTo(7f, 20f); lineTo(11f, 16f)
            moveTo(7f, 20f); lineTo(7f, 4f)
            moveTo(21f, 8f); lineTo(17f, 4f); lineTo(13f, 8f)
            moveTo(17f, 4f); lineTo(17f, 20f)
        }
    }

    val Crosshair: ImageVector by lazy {
        strokeIcon("Crosshair") {
            moveTo(12f, 22f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 2f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 12f, 22f)
            moveTo(22f, 12f); lineTo(18f, 12f)
            moveTo(6f, 12f); lineTo(2f, 12f)
            moveTo(12f, 6f); lineTo(12f, 2f)
            moveTo(12f, 22f); lineTo(12f, 18f)
        }
    }

    val CheckCircle: ImageVector by lazy {
        strokeIcon("CheckCircle") {
            moveTo(22f, 11.08f); lineTo(22f, 12f)
            arcTo(10f, 10f, 0f, isMoreThanHalf = true, isPositiveArc = true, 16.07f, 2.86f)
            moveTo(22f, 4f); lineTo(12f, 14.01f); lineTo(9f, 11.01f)
        }
    }

    val Edit: ImageVector by lazy {
        strokeIcon("Edit") {
            moveTo(11f, 4f); lineTo(4f, 4f)
            curveTo(2.9f, 4f, 2f, 4.9f, 2f, 6f); lineTo(2f, 20f)
            curveTo(2f, 21.1f, 2.9f, 22f, 4f, 22f); lineTo(18f, 22f)
            curveTo(19.1f, 22f, 20f, 21.1f, 20f, 20f); lineTo(20f, 13f)
            moveTo(18.5f, 2.5f)
            curveTo(19.33f, 1.67f, 20.67f, 1.67f, 21.5f, 2.5f)
            curveTo(22.33f, 3.33f, 22.33f, 4.67f, 21.5f, 5.5f)
            lineTo(12f, 15f); lineTo(8f, 16f); lineTo(9f, 12f); close()
        }
    }
}
