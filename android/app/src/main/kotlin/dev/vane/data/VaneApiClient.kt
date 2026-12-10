package dev.vane.data

// The local API client from Android, aligned 1:1 with core/api & desktop/src/api/client.ts.

import android.util.Log
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.net.URLEncoder
import java.util.concurrent.TimeUnit

class VaneApiException(message: String, val statusCode: Int = 0) : IOException(message)

class VaneApiClient(endpoint: String, private val token: String) {
    private val base = "http://$endpoint"
    private val wsBase = "ws://$endpoint"
    private val jsonType = "application/json".toMediaType()

    private val http: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(5, TimeUnit.SECONDS)
        .readTimeout(20, TimeUnit.SECONDS)
        .writeTimeout(20, TimeUnit.SECONDS)
        .proxy(java.net.Proxy.NO_PROXY)
        .build()

    private val slowHttp: OkHttpClient = http.newBuilder()
        .readTimeout(180, TimeUnit.SECONDS)
        .writeTimeout(30, TimeUnit.SECONDS)
        .build()

    private val longHttp: OkHttpClient = http.newBuilder()
        .readTimeout(15, TimeUnit.MINUTES)
        .writeTimeout(30, TimeUnit.SECONDS)
        .build()

    @Volatile
    private var socket: WebSocket? = null

    private fun enc(segment: String): String =
        URLEncoder.encode(segment, "UTF-8").replace("+", "%20")

    // --- reads -----------------------------------------------------------------

    fun snapshot(): VaneSnapshot = VaneSnapshot.from(get("/v1/snapshot"))

    fun settings(): Settings = Settings.from(get("/v1/settings"))

    fun syncConfig(): SyncConfig = SyncConfig.from(get("/v1/sync/config"))

    fun connections(): Connections = Connections.from(get("/v1/connections"))

    fun connectionHistory(): List<ConnectionHistoryItem> =
        get("/v1/connections/history").optJSONArray("items").objects { ConnectionHistoryItem.from(it) }

    fun clearConnectionHistory() {
        delete("/v1/connections/history")
    }

    fun logs(level: String): List<LogLine> {
        val query = if (level.isEmpty()) "" else "?level=${enc(level)}"
        return get("/v1/logs$query").optJSONArray("items").objects { LogLine.from(it) }
    }

    fun clearLogs() {
        delete("/v1/logs")
    }

    fun testAddress(host: String): RuleTest? =
        RuleTest.from(post("/v1/rules/test", JSONObject().put("host", host)))

    fun queryDns(name: String, type: String = "A"): DNSQueryResult? {
        val qs = "?name=${enc(name)}&type=${enc(type)}"
        return DNSQueryResult.from(get("/v1/dns/query$qs"))
    }

    // --- takeover and mode -----------------------------------------------------

    fun setMode(mode: String) {
        post("/v1/mode", JSONObject().put("mode", mode))
    }

    // --- providers -------------------------------------------------------------

    fun refreshProvider(id: String) {
        val resp = post("/v1/providers/${enc(id)}/refresh", JSONObject(), slowHttp)
        val err = resp.optString("lastError", "")
        if (err.isNotBlank()) throw VaneApiException(err)
    }

    fun refreshDevNet() {
        post("/v1/devnet/refresh", "")
    }

    fun addProvider(
        name: String,
        url: String,
        links: List<String>,
        updateHours: Int,
        dialerProxy: String = "",
    ) {
        val body = JSONObject()
            .put("name", name)
            .put("kind", if (links.isEmpty()) "subscription" else "inline")
            .put("url", url)
            .put("enabled", true)
            .put("updateHours", updateHours)
        if (links.isNotEmpty()) {
            body.put("links", JSONArray(links))
        }
        if (dialerProxy.isNotBlank()) {
            body.put("dialerProxy", dialerProxy)
        }
        post("/v1/providers", body, slowHttp)
    }

    fun importProvider(name: String, fileName: String, content: String, dialerProxy: String = "") {
        val body = JSONObject()
            .put("name", name)
            .put("fileName", fileName)
            .put("content", content)
        if (dialerProxy.isNotBlank()) {
            body.put("dialerProxy", dialerProxy)
        }
        post("/v1/providers/import", body, slowHttp)
    }

    fun patchProvider(id: String, body: JSONObject) {
        patch("/v1/providers/${enc(id)}", body, slowHttp)
    }

    fun setProviderEnabled(id: String, enabled: Boolean) {
        patch("/v1/providers/${enc(id)}", JSONObject().put("enabled", enabled))
    }

    fun deleteProvider(id: String) {
        delete("/v1/providers/${enc(id)}")
    }

    fun useImportedRouting(id: String) {
        post("/v1/providers/${enc(id)}/use-imported", JSONObject(), slowHttp)
    }

    // --- routes ----------------------------------------------------------------

    fun reorderRoutes(ids: List<String>) {
        post("/v1/routes/reorder", JSONObject().put("ids", JSONArray(ids)))
    }

    fun selectNode(groupId: String, node: String) {
        post("/v1/routes/${enc(groupId)}/select", JSONObject().put("node", node))
    }

    fun setPolicy(groupId: String, policy: String) {
        post("/v1/routes/${enc(groupId)}/policy", JSONObject().put("policy", policy))
    }

    fun setLock(groupId: String, locked: Boolean): String {
        val resp = post("/v1/routes/${enc(groupId)}/lock", JSONObject().put("locked", locked))
        return resp.optString("warning", "")
    }

    fun setRejectDrop(groupId: String, rejectDrop: Boolean) {
        post("/v1/routes/${enc(groupId)}/reject-drop", JSONObject().put("rejectDrop", rejectDrop))
    }

    fun setRouteServices(groupId: String, services: List<String>) {
        post("/v1/routes/${enc(groupId)}/services", JSONObject().put("services", JSONArray(services)))
    }

    fun previewRouteFilter(
        groupId: String,
        selectionMode: String,
        selectedNodes: List<String>,
        includeFilter: String,
        excludeFilter: String,
        filterRegex: Boolean,
        providerFilter: List<String>,
    ): RouteFilterPreview {
        val body = JSONObject()
            .put("groupId", groupId)
            .put("selectionMode", selectionMode)
            .put("selectedNodes", JSONArray(selectedNodes))
            .put("includeFilter", includeFilter)
            .put("excludeFilter", excludeFilter)
            .put("filterRegex", filterRegex)
            .put("providerFilter", JSONArray(providerFilter))
        return RouteFilterPreview.from(post("/v1/routes/filter-preview", body))
    }

    fun setRouteFilters(
        groupId: String,
        selectionMode: String,
        selectedNodes: List<String>,
        includeFilter: String,
        excludeFilter: String,
        filterRegex: Boolean,
        providerFilter: List<String>,
    ) {
        val body = JSONObject()
            .put("selectionMode", selectionMode)
            .put("selectedNodes", JSONArray(selectedNodes))
            .put("includeFilter", includeFilter)
            .put("excludeFilter", excludeFilter)
            .put("filterRegex", filterRegex)
            .put("providerFilter", JSONArray(providerFilter))
        post("/v1/routes/${enc(groupId)}/filters", body)
    }

    fun addRule(groupId: String, text: String, drop: Boolean = false) {
        val body = JSONObject().put("groupId", groupId).put("text", text)
        if (drop) body.put("drop", true)
        post("/v1/rules", body)
    }

    fun setRuleDrop(groupId: String, ruleId: String, drop: Boolean) {
        patch("/v1/rules/${enc(groupId)}/${enc(ruleId)}", JSONObject().put("drop", drop))
    }

    fun deleteRule(groupId: String, ruleId: String) {
        delete("/v1/rules/${enc(groupId)}/${enc(ruleId)}")
    }

    fun addRuleSet(name: String, groupId: String, url: String, content: String = "") {
        val body = JSONObject()
            .put("name", name)
            .put("groupId", groupId)
            .put("enabled", true)
        if (url.isNotBlank()) body.put("url", url)
        if (content.isNotBlank()) body.put("content", content)
        post("/v1/rulesets", body, slowHttp)
    }

    fun deleteRuleSet(id: String) {
        delete("/v1/rulesets/${enc(id)}")
    }

    fun refreshRuleSet(id: String) {
        val resp = post("/v1/rulesets/${enc(id)}/refresh", JSONObject(), slowHttp)
        val err = resp.optString("lastError", "")
        if (err.isNotBlank()) throw VaneApiException(err)
    }

    fun addAppRule(groupId: String, process: String) {
        post("/v1/app-rules", JSONObject().put("groupId", groupId).put("process", process))
    }

    fun deleteAppRule(process: String) {
        delete("/v1/app-rules/${enc(process)}")
    }

    fun probeSpeed(groupId: String?) {
        val body = if (groupId == null) "" else JSONObject().put("groupId", groupId).toString()
        post("/v1/probe/speed", body, slowHttp)
    }

    fun probeExit(node: String): ExitProbeResult =
        ExitProbeResult.from(post("/v1/probe/exit", JSONObject().put("node", node), slowHttp))

    fun probeExitBatch(
        groupId: String? = null,
        nodes: List<String>? = null,
        force: Boolean = false,
    ): ExitBatchResult {
        val body = JSONObject().put("force", force)
        if (!groupId.isNullOrBlank()) body.put("groupId", groupId)
        if (!nodes.isNullOrEmpty()) body.put("nodes", JSONArray(nodes))
        return ExitBatchResult.from(post("/v1/probe/exit/batch", body, slowHttp))
    }

    fun probeBandwidth(node: String? = null, groupId: String? = null): BandwidthProbeResult {
        val body = JSONObject()
        if (!node.isNullOrBlank()) body.put("node", node)
        if (!groupId.isNullOrBlank()) body.put("groupId", groupId)
        return BandwidthProbeResult.from(post("/v1/probe/bandwidth", body, longHttp))
    }

    fun cancelBandwidthProbe() {
        delete("/v1/probe/bandwidth")
    }

    fun flushCache() {
        post("/v1/cache/flush", JSONObject())
    }

    fun updateRuleAssets(): RuleAssetsUpdateResult =
        RuleAssetsUpdateResult.from(post("/v1/assets/update", JSONObject(), longHttp))

    // --- connections -----------------------------------------------------------

    fun closeConnection(id: String) {
        delete("/v1/connections/${enc(id)}")
    }

    fun closeAllConnections() {
        delete("/v1/connections")
    }

    // --- settings --------------------------------------------------------------

    fun saveSplitTunnel(mode: String, apps: List<String>) {
        val list = JSONArray(apps)
        val body = JSONObject().put("splitTunnelMode", mode)
        if (mode == "include") {
            body.put("includedApps", list)
        } else {
            body.put("excludedApps", list)
        }
        patch("/v1/settings/local", body)
    }

    fun patchLocal(body: JSONObject) {
        patch("/v1/settings/local", body)
    }

    fun patchShared(body: JSONObject) {
        patch("/v1/settings/shared", body)
    }

    // --- the built-in tailnet --------------------------------------------------

    fun tailnetStatus(): TailnetStatus =
        TailnetStatus.from(get("/v1/tailnet", slowHttp))

    fun setTailnetPrefs(enabled: Boolean, hostname: String, suffix: String): TailnetStatus {
        val body = JSONObject()
            .put("enabled", enabled)
            .put("hostname", hostname)
            .put("suffix", suffix)
        return TailnetStatus.from(put("/v1/tailnet", body, slowHttp))
    }

    fun setTailnetKey(authKey: String): TailnetStatus {
        val body = JSONObject().put("authKey", authKey)
        return TailnetStatus.from(put("/v1/tailnet/key", body, slowHttp))
    }

    fun clearTailnetKey(): TailnetStatus =
        TailnetStatus.from(delete("/v1/tailnet/key", slowHttp))

    fun resetTailnetIdentity(): TailnetStatus =
        TailnetStatus.from(post("/v1/tailnet/reset", JSONObject(), slowHttp))

    // --- sync ------------------------------------------------------------------

    fun updateSyncConfig(body: JSONObject): SyncConfig =
        SyncConfig.from(post("/v1/sync/config", body))

    fun clearSyncConfig() {
        delete("/v1/sync/config")
    }

    fun testSync(draft: JSONObject? = null) {
        val payload = draft?.toString() ?: ""
        post("/v1/sync/test", payload, slowHttp)
    }

    fun syncNow(): SyncRunReply =
        SyncRunReply.from(post("/v1/sync/now", JSONObject(), slowHttp))

    fun backupSync() {
        post("/v1/sync/backup", JSONObject(), slowHttp)
    }

    fun previewRestoreSync(): SyncRestorePreview =
        SyncRestorePreview.from(get("/v1/sync/preview", slowHttp))

    fun restoreSync(mode: String): SyncRestoreReply =
        SyncRestoreReply.from(post("/v1/sync/restore", JSONObject().put("mode", mode), slowHttp))

    fun resolveConflict(choice: String): SyncRunReply =
        SyncRunReply.from(post("/v1/sync/resolve", JSONObject().put("choice", choice), slowHttp))

    fun undoSync() {
        post("/v1/sync/undo", JSONObject(), slowHttp)
    }

    // --- the event stream ------------------------------------------------------

    fun openEvents(
        onSnapshot: (VaneSnapshot) -> Unit,
        onTick: (downBps: Long, upBps: Long, ts: Long, counters: Counters, routeNodes: Map<String, TickRoute>) -> Unit,
        onClosed: () -> Unit,
        onNotice: (kind: String, text: String) -> Unit = { _, _ -> },
    ) {
        closeEvents()
        val request = Request.Builder()
            .url("$wsBase/v1/events?token=${enc(token)}")
            .build()

        val listener = object : WebSocketListener() {
            override fun onMessage(socket: WebSocket, text: String) {
                if (this@VaneApiClient.socket !== socket) return
                try {
                    val event = JSONObject(text)
                    event.optJSONObject("snapshot")?.let { onSnapshot(VaneSnapshot.from(it)) }
                    event.optJSONObject("notice")?.let { notice ->
                        val text = notice.optString("text", "")
                        if (text.isNotEmpty()) onNotice(notice.optString("kind", "info"), text)
                    }

                    event.optJSONObject("tick")?.let { tick ->
                        val sample = tick.optJSONObject("sample")
                        val routesJson = tick.optJSONObject("routeNodes")
                        val routeMap = if (routesJson != null) {
                            buildMap {
                                val keys = routesJson.keys()
                                while (keys.hasNext()) {
                                    val key = keys.next()
                                    routesJson.optJSONObject(key)?.let { put(key, TickRoute.from(it)) }
                                }
                            }
                        } else {
                            emptyMap()
                        }
                        onTick(
                            sample?.optLong("downBps", 0) ?: 0L,
                            sample?.optLong("upBps", 0) ?: 0L,
                            sample?.optLong("ts", 0) ?: tick.optLong("ts", 0),
                            Counters.from(tick.optJSONObject("counters")),
                            routeMap,
                        )
                    }
                } catch (error: Throwable) {
                    Log.w(Tag, "unreadable event", error)
                }
            }

            override fun onFailure(socket: WebSocket, error: Throwable, response: Response?) {
                if (this@VaneApiClient.socket !== socket) return
                Log.w(Tag, "the event stream failed", error)
                onClosed()
            }

            override fun onClosed(socket: WebSocket, code: Int, reason: String) {
                if (this@VaneApiClient.socket !== socket) return
                onClosed()
            }
        }
        socket = http.newWebSocket(request, listener)
    }

    fun closeEvents() {
        socket?.let { current ->
            socket = null
            try {
                current.close(1000, "background")
            } catch (error: Throwable) {
                Log.w(Tag, "cannot close the event stream", error)
            }
        }
    }

    fun shutdown() {
        closeEvents()
        http.dispatcher.executorService.shutdown()
        http.connectionPool.evictAll()
    }

    // --- transport -------------------------------------------------------------

    private fun get(path: String): JSONObject = get(path, http)

    private fun get(path: String, client: OkHttpClient): JSONObject {
        val request = Request.Builder()
            .url(base + path)
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        return execute(request, client)
    }

    private fun put(path: String, body: JSONObject, client: OkHttpClient = http): JSONObject {
        val request = Request.Builder()
            .url(base + path)
            .header("Authorization", "Bearer $token")
            .put(body.toString().toRequestBody(jsonType))
            .build()
        return execute(request, client)
    }

    private fun post(path: String, body: JSONObject, client: OkHttpClient = http): JSONObject =
        post(path, body.toString(), client)

    private fun post(path: String, body: String, client: OkHttpClient = http): JSONObject {
        val request = Request.Builder()
            .url(base + path)
            .header("Authorization", "Bearer $token")
            .post(body.toRequestBody(jsonType))
            .build()
        return execute(request, client)
    }

    private fun patch(path: String, body: JSONObject, client: OkHttpClient = http): JSONObject {
        val request = Request.Builder()
            .url(base + path)
            .header("Authorization", "Bearer $token")
            .patch(body.toString().toRequestBody(jsonType))
            .build()
        return execute(request, client)
    }

    private fun delete(path: String): JSONObject = delete(path, http)

    private fun delete(path: String, client: OkHttpClient): JSONObject {
        val request = Request.Builder()
            .url(base + path)
            .header("Authorization", "Bearer $token")
            .delete()
            .build()
        return execute(request, client)
    }

    private fun execute(request: Request, client: OkHttpClient = http): JSONObject {
        client.newCall(request).execute().use { response ->
            val body = response.body?.string().orEmpty()
            if (response.code == 401) {
                throw VaneApiException("本地 API 拒绝了访问令牌；核心可能已重启。", 401)
            }
            if (!response.isSuccessful) {
                val message = try {
                    JSONObject(body).optString("error", "HTTP ${response.code}")
                } catch (error: Throwable) {
                    if (body.isBlank()) "HTTP ${response.code}" else body.take(200)
                }
                throw VaneApiException(message, response.code)
            }
            if (body.isBlank()) return JSONObject()
            return try {
                JSONObject(body)
            } catch (error: Throwable) {
                throw VaneApiException("the core answered with something that is not JSON")
            }
        }
    }

    fun enqueue(request: Request, onDone: (Throwable?) -> Unit) {
        http.newCall(request).enqueue(object : Callback {
            override fun onFailure(call: Call, error: IOException) = onDone(error)

            override fun onResponse(call: Call, response: Response) {
                response.use {
                    onDone(if (it.isSuccessful) null else VaneApiException("HTTP ${it.code}"))
                }
            }
        })
    }

    private companion object {
        const val Tag = "VaneApi"
    }
}
