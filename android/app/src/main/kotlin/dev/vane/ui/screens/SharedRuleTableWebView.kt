package dev.vane.ui.screens

import android.annotation.SuppressLint
import android.graphics.Color
import android.webkit.JavascriptInterface
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import dev.vane.data.RpcEnvelope
import kotlinx.coroutines.runBlocking

/**
 * Thin Android host for the SAME React RuleTableView bundled into the desktop
 * frontend. Layout, CSS, pagination, search, add/delete/retarget/move and all
 * interaction logic live in desktop/frontend/src/components/RuleTableView.tsx.
 * This class only forwards the allow-listed transport RPCs to the Go core.
 */
private class RuleTableJsBridge(
    private val onRequest: suspend (method: String, payloadJson: String) -> RpcEnvelope,
) {
    @JavascriptInterface
    fun request(method: String?, payloadJson: String?): String {
        val name = method?.trim().orEmpty()
        val payload = payloadJson?.trim().orEmpty().ifEmpty { "{}" }
        return runBlocking { onRequest(name, payload) }.toJson()
    }
}

@SuppressLint("SetJavaScriptEnabled", "JavascriptInterface")
@Composable
internal fun SharedRuleTableWebView(
    onRuleRequest: suspend (method: String, payloadJson: String) -> RpcEnvelope,
    modifier: Modifier = Modifier,
) {
    val configuration = LocalConfiguration.current
    key(configuration.screenWidthDp, configuration.screenHeightDp) {
        AndroidView(
            modifier = modifier.fillMaxWidth().height(520.dp),
            factory = { context ->
                WebView(context).apply {
                    setBackgroundColor(Color.TRANSPARENT)
                    settings.javaScriptEnabled = true
                    settings.domStorageEnabled = false
                    settings.allowFileAccess = true
                    settings.textZoom = 100
                    webViewClient = WebViewClient()
                    addJavascriptInterface(RuleTableJsBridge(onRuleRequest), "VaneRuleTable")
                    loadUrl("file:///android_asset/rule-table/rule-table.html")
                }
            },
        )
    }
}
