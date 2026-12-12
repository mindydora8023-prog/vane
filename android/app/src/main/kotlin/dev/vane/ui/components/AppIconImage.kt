package dev.vane.ui.components

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.util.LruCache
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.vane.ui.theme.VaneTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.util.Collections

private const val ICON_BITMAP_PX = 96

private object AppIconMemoryCache {
    private val cache = object : LruCache<String, ImageBitmap>(180) {}
    private val missing = Collections.synchronizedSet(HashSet<String>())

    fun get(packageName: String): ImageBitmap? = synchronized(cache) {
        cache.get(packageName)
    }

    fun isKnownMissing(packageName: String): Boolean = missing.contains(packageName)

    fun loadOrNull(context: Context, packageName: String): ImageBitmap? {
        get(packageName)?.let { return it }
        if (missing.contains(packageName)) return null
        val loaded = runCatching {
            val drawable = context.packageManager.getApplicationIcon(packageName)
            val bmp = Bitmap.createBitmap(ICON_BITMAP_PX, ICON_BITMAP_PX, Bitmap.Config.ARGB_8888)
            val canvas = Canvas(bmp)
            drawable.setBounds(0, 0, ICON_BITMAP_PX, ICON_BITMAP_PX)
            drawable.draw(canvas)
            bmp.asImageBitmap()
        }.getOrNull()
        if (loaded != null) {
            synchronized(cache) {
                cache.put(packageName, loaded)
            }
        } else {
            missing.add(packageName)
        }
        return loaded
    }
}

/**
 * Renders an installed application's launcher icon with synchronous process-wide [LruCache]
 * lookup on composition (0ms zero-flicker hit during fast 120Hz LazyColumn scrolling) and
 * off-main-thread rasterization on cache miss.
 */
@Composable
fun AppIconImage(
    packageName: String,
    contentDescription: String?,
    modifier: Modifier = Modifier,
    size: Dp = 36.dp,
    cornerRadius: Dp = 9.dp,
) {
    val context = LocalContext.current
    val colors = VaneTheme.colors
    var bitmap by remember(packageName) {
        mutableStateOf(AppIconMemoryCache.get(packageName))
    }

    LaunchedEffect(packageName) {
        if (bitmap == null && !AppIconMemoryCache.isKnownMissing(packageName)) {
            bitmap = withContext(Dispatchers.Default) {
                AppIconMemoryCache.loadOrNull(context.applicationContext, packageName)
            }
        }
    }

    val shape = RoundedCornerShape(cornerRadius)
    Box(
        modifier = modifier
            .size(size)
            .clip(shape)
            .background(if (bitmap == null) colors.groove.copy(alpha = 0.5f) else Color.Transparent),
    ) {
        val current = bitmap
        if (current != null) {
            Image(
                bitmap = current,
                contentDescription = contentDescription,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize(),
            )
        }
    }
}
