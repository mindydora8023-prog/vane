package dev.vane.data

// The local API, from the phone.
//
// Everything the UI does goes through this: the pages never touch the Go layer directly and
// never read a config file. That is what makes the phone and the desktop the same client of
// one contract rather than two applications that happen to share a backend.
//
// The endpoint and the token arrive over the binder, not from a file: they are chosen per
// run, so a hard-coded port would be wrong on the second launch. Requests carry the token in
// an Authorization header, which is the same check the desktop makes.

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
import org.json.JSONObject
import java.io.IOException
import java.util.concurrent.TimeUnit

/** A failure the UI can put on screen. */
class VaneApiException(message: String) : IOException(message)

/**
 * One HTTP client per core endpoint.
 *
 * Built once and kept: an OkHttpClient owns a connection pool and a dispatcher, and making
 * one per request would mean a TLS-less handshake and a new socket pool every second. The
 * timeouts are short because the server is on loopback - a request that takes five seconds
 * is a hung core, not a slow network.
 */
class VaneApiClient(endpoint: String, private val token: String) {
    private val base = "http://$endpoint"
    private val wsBase = "ws://$endpoint"
    private val jsonType = "application/json".toMediaType()

    private val http: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(5, TimeUnit.SECONDS)
        .readTimeout(20, TimeUnit.SECONDS)
        .writeTimeout(20, TimeUnit.SECONDS)
        // The client is talking to a socket on this device; a proxy would be someone
        // else's server in the middle of a loopback call.
        .proxy(java.net.Proxy.NO_PROXY)
        .build()

    /**
     * The same client with a longer read timeout, for the calls that wait on the network.
     *
     * A sync test or a pull reaches a WebDAV server, and a subscription refresh downloads
     * from one; 20 seconds is a hung loopback core, not a slow cloud disk. `newBuilder`
     * shares the connection pool and dispatcher, so this is a policy on those calls rather
     * than a second client: the snapshot, the settings and the tick socket keep the short
     * timeout, where a slow answer really does mean a wedged core.
     */
    private val slowHttp: OkHttpClient = http.newBuilder()
        .readTimeout(100, TimeUnit.SECONDS)
        .writeTimeout(30, TimeUnit.SECONDS)
        .build()

    private var socket: WebSocket? = null

    // --- reads -----------------------------------------------------------------

    fun snapshot(): VaneSnapshot = VaneSnapshot.from(get("/v1/snapshot"))

    fun settings(): Settings = Settings.from(get("/v1/settings"))

    fun syncConfig(): SyncConfig = SyncConfig.from(get("/v1/sync/config"))

    fun connections(): Connections = Connections.from(get("/v1/connections"))

    fun logs(level: String, limit: Int = 200): List<LogLine> {
        val query = if (level.isEmpty()) "" else "?level=$level"
        return get("/v1/logs$query").optJSONArray("items").objects { LogLine.from(it) }
    }

    fun testAddress(host: String): RuleTest? =
        RuleTest.from(post("/v1/rules/test", JSONObject().put("host", host)))

    // --- takeover and mode -----------------------------------------------------

    /**
     * Switches the engine's mode.
     *
     * The takeover method is deliberately not sent: on Android there is one, the core
     * coerces it, and a client that sent "system-proxy" would be describing a mechanism the
     * phone does not have.
     */
    fun setMode(mode: String) {
        post("/v1/mode", JSONObject().put("mode", mode))
    }

    // --- providers -------------------------------------------------------------

    fun refreshProvider(id: String) {
        post("/v1/providers/$id/refresh", JSONObject(), slowHttp)
    }

    /**
     * Re-reads the machine's own network.
     *
     * A POST because it can run `tailscale status` and reload the engine when the overlay
     * changed: it is a button, not something that happens on a read.
     */
    fun refreshDevNet() {
        post("/v1/devnet/refresh", "")
    }

    fun addProvider(name: String, url: String, links: List<String>, updateHours: Int) {
        val body = JSONObject()
            .put("name", name)
            .put("kind", if (links.isEmpty()) "subscription" else "inline")
            .put("url", url)
            .put("enabled", true)
            .put("updateHours", updateHours)
        if (links.isNotEmpty()) {
            body.put("links", org.json.JSONArray(links))
        }
        post("/v1/providers", body, slowHttp)
    }

    /**
     * Imports a local file as a file provider.
     *
     * The file is read once by the caller (via the SAF ContentResolver) and never
     * persisted as a content:// URI; only its text reaches here. The core validates
     * it and answers with a provider row or the reason it was refused.
     */
    fun importProvider(name: String, fileName: String, content: String) {
        val body = JSONObject()
            .put("name", name)
            .put("fileName", fileName)
            .put("content", content)
        post("/v1/providers/import", body, slowHttp)
    }

    fun setProviderEnabled(id: String, enabled: Boolean) {
        patch("/v1/providers/$id", JSONObject().put("enabled", enabled))
    }

    fun deleteProvider(id: String) {
        delete("/v1/providers/$id")
    }

    // --- routes ----------------------------------------------------------------

    fun selectNode(groupId: String, node: String) {
        post("/v1/routes/$groupId/select", JSONObject().put("node", node))
    }

    fun setPolicy(groupId: String, policy: String) {
        post("/v1/routes/$groupId/policy", JSONObject().put("policy", policy))
    }

    fun setLock(groupId: String, locked: Boolean) {
        post("/v1/routes/$groupId/lock", JSONObject().put("locked", locked))
    }

    /**
     * Asks the core how many nodes a draft filter would select.
     *
     * A POST because it carries the draft, not the saved state; it changes nothing,
     * so the editor can call it on every debounced keystroke.
     */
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
            .put("selectedNodes", org.json.JSONArray(selectedNodes))
            .put("includeFilter", includeFilter)
            .put("excludeFilter", excludeFilter)
            .put("filterRegex", filterRegex)
            .put("providerFilter", org.json.JSONArray(providerFilter))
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
            .put("selectedNodes", org.json.JSONArray(selectedNodes))
            .put("includeFilter", includeFilter)
            .put("excludeFilter", excludeFilter)
            .put("filterRegex", filterRegex)
            .put("providerFilter", org.json.JSONArray(providerFilter))
        post("/v1/routes/$groupId/filters", body)
    }

    fun addRule(groupId: String, text: String) {
        post("/v1/rules", JSONObject().put("groupId", groupId).put("text", text))
    }

    fun deleteRule(groupId: String, ruleId: String) {
        delete("/v1/rules/$groupId/$ruleId")
    }

    fun probeSpeed(groupId: String?) {
        val body = if (groupId == null) "" else JSONObject().put("groupId", groupId).toString()
        post("/v1/probe/speed", body, slowHttp)
    }

    fun probeExit(node: String) {
        post("/v1/probe/exit", JSONObject().put("node", node), slowHttp)
    }

    // --- connections -----------------------------------------------------------

    fun closeConnection(id: String) {
        delete("/v1/connections/$id")
    }

    fun closeAllConnections() {
        delete("/v1/connections")
    }

    // --- settings --------------------------------------------------------------

    /** Saves the split-tunnel lists. An empty list is a real edit, hence the explicit body. */
    fun saveSplitTunnel(mode: String, apps: List<String>) {
        val list = org.json.JSONArray(apps)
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

    fun setDevNetDisabled(ids: List<String>) {
        patch("/v1/settings/local", JSONObject().put("devnetDisabled", org.json.JSONArray(ids)))
    }

    // --- the built-in tailnet --------------------------------------------------

    /**
     * Reads the tailnet's state, asking the tailnet where this phone is.
     *
     * This is the slow request of the section: the first call starts the client, opens a
     * control connection and waits for MagicDNS, which can take several seconds. It is
     * therefore a request of its own rather than something the snapshot carries.
     */
    fun tailnetStatus(): TailnetStatus =
        TailnetStatus.from(get("/v1/tailnet", slowHttp))

    /** Saves the switch, the node name and the suffix. */
    fun setTailnetPrefs(enabled: Boolean, hostname: String, suffix: String): TailnetStatus {
        val body = JSONObject()
            .put("enabled", enabled)
            .put("hostname", hostname)
            .put("suffix", suffix)
        return TailnetStatus.from(put("/v1/tailnet", body, slowHttp))
    }

    /**
     * Stores the auth key.
     *
     * The key is sent once, over the loopback API, into the :vpn process, which seals it
     * with the Keystore and never returns it. Nothing in this client keeps a copy.
     */
    fun setTailnetKey(authKey: String): TailnetStatus {
        val body = JSONObject().put("authKey", authKey)
        return TailnetStatus.from(put("/v1/tailnet/key", body, slowHttp))
    }

    fun clearTailnetKey(): TailnetStatus =
        TailnetStatus.from(delete("/v1/tailnet/key", slowHttp))

    /** Forgets the node identity as well as the key. The next enrolment is a new node. */
    fun resetTailnetIdentity(): TailnetStatus =
        TailnetStatus.from(post("/v1/tailnet/reset", JSONObject(), slowHttp))

    // --- sync ------------------------------------------------------------------

    fun updateSyncConfig(body: JSONObject): SyncConfig =
        SyncConfig.from(post("/v1/sync/config", body))

    fun testSync() {
        // An empty body tests what is already saved. A "{}" body would be a request to
        // test unsaved fields, which is not what a saved-settings page means by "test".
        post("/v1/sync/test", "", slowHttp)
    }

    fun syncNow() {
        post("/v1/sync/now", JSONObject(), slowHttp)
    }

    fun resolveConflict(choice: String) {
        post("/v1/sync/resolve", JSONObject().put("choice", choice), slowHttp)
    }

    fun undoSync() {
        post("/v1/sync/undo", JSONObject(), slowHttp)
    }

    // --- the event stream ------------------------------------------------------

    /**
     * Opens the snapshot/tick stream.
     *
     * The token goes in the query string rather than in a header because a browser's native
     * WebSocket cannot set one; the Go server accepts both, and the phone is the client that
     * needs the query form.
     *
     * [onClosed] is called for every way the stream can end - a clean close, a failed
     * handshake, a dropped socket - so the view model has one place to decide whether to
     * retry. It is not called when [closeEvents] was the cause.
     */
    fun openEvents(
        onSnapshot: (VaneSnapshot) -> Unit,
        onTick: (downBps: Long, upBps: Long, ts: Long, counters: Counters) -> Unit,
        onClosed: () -> Unit,
    ) {
        closeEvents()
        val request = Request.Builder()
            .url("$wsBase/v1/events?token=$token")
            .build()

        val listener = object : WebSocketListener() {
            override fun onMessage(socket: WebSocket, text: String) {
                try {
                    val event = JSONObject(text)
                    event.optJSONObject("snapshot")?.let { onSnapshot(VaneSnapshot.from(it)) }

                    // A tick nests the rate inside `sample` (monitor.Sample) and the totals
                    // beside it. Reading the rate off the tick itself returns zero, which
                    // draws a flat sparkline under a working tunnel.
                    event.optJSONObject("tick")?.let { tick ->
                        val sample = tick.optJSONObject("sample")
                        onTick(
                            sample?.optLong("downBps", 0) ?: 0L,
                            sample?.optLong("upBps", 0) ?: 0L,
                            sample?.optLong("ts", 0) ?: tick.optLong("ts", 0),
                            Counters.from(tick.optJSONObject("counters")),
                        )
                    }
                } catch (error: Throwable) {
                    Log.w(Tag, "unreadable event", error)
                }
            }

            override fun onFailure(socket: WebSocket, error: Throwable, response: Response?) {
                Log.w(Tag, "the event stream failed", error)
                onClosed()
            }

            override fun onClosed(socket: WebSocket, code: Int, reason: String) {
                onClosed()
            }
        }
        socket = http.newWebSocket(request, listener)
    }

    /** Closes the stream without invoking the closed callback. */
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

    private fun patch(path: String, body: JSONObject): JSONObject {
        val request = Request.Builder()
            .url(base + path)
            .header("Authorization", "Bearer $token")
            .patch(body.toString().toRequestBody(jsonType))
            .build()
        return execute(request)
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

    /**
     * Runs one request and reads its answer.
     *
     * A non-2xx answer is turned into the core's own message, because "400" is not something
     * a settings page can show next to a field. An empty body is a success: PATCH and DELETE
     * answer with nothing.
     */
    private fun execute(request: Request, client: OkHttpClient = http): JSONObject {
        client.newCall(request).execute().use { response ->
            val body = response.body?.string().orEmpty()
            if (!response.isSuccessful) {
                val message = try {
                    JSONObject(body).optString("error", "HTTP ${response.code}")
                } catch (error: Throwable) {
                    if (body.isBlank()) "HTTP ${response.code}" else body.take(200)
                }
                throw VaneApiException(message)
            }
            if (body.isBlank()) return JSONObject()
            return try {
                JSONObject(body)
            } catch (error: Throwable) {
                // A 200 whose body is not JSON is a broken core, and saying so is better
                // than pretending the request worked.
                throw VaneApiException("the core answered with something that is not JSON")
            }
        }
    }

    /** Fire-and-forget form of a call, for a page that only wants the side effect. */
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
