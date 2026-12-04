package dev.vane.ui

import android.app.Activity
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.net.VpnService
import android.os.Bundle
import android.os.IBinder
import android.os.RemoteException
import android.util.Log
import android.view.ViewGroup
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import dev.vane.vpn.IVaneControl
import dev.vane.vpn.VaneVpnService
import org.json.JSONObject
import java.io.BufferedReader
import java.net.HttpURLConnection
import java.net.URL
import java.util.concurrent.Executors

/**
 * The Phase 3A debug shell.
 *
 * This is not the product's UI - the five-page shell comes in 3B. What it is: the smallest
 * screen that can prove the pieces of Phase 3A fit on a real device. It binds the service,
 * shows the endpoint the core published, starts and stops the tunnel, and prints the
 * snapshot the whole future UI is built from. If this screen works, the bridge, the API,
 * the token and the tunnel are all real.
 *
 * The layout is built in code rather than XML because it is throwaway. An XML file would
 * have to be deleted in 3B, and debugging a layout you are about to discard is time spent
 * on the wrong thing.
 */
class MainActivity : AppCompatActivity() {

    companion object {
        private const val Tag = "VaneMain"
    }

    private val io = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "vane-ui-io").apply { isDaemon = true }
    }

    private lateinit var statusView: TextView
    private lateinit var snapshotView: TextView
    private lateinit var startButton: Button
    private lateinit var stopButton: Button
    private lateinit var refreshButton: Button

    /** The service's control interface, or null when it is not bound. */
    @Volatile
    private var control: IVaneControl? = null

    /** The last endpoint and token, kept so a refresh reads one consistent pair. */
    @Volatile
    private var endpoint: String = ""

    @Volatile
    private var token: String = ""

    private var bound = false

    private val connection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName?, service: IBinder?) {
            control = IVaneControl.Stub.asInterface(service)
            bound = true
            Log.i(Tag, "bound to the core")
            refresh()
        }

        override fun onServiceDisconnected(name: ComponentName?) {
            control = null
            bound = false
            Log.i(Tag, "the core is gone")
            render(connected = false)
        }
    }

    /**
     * The VPN permission prompt.
     *
     * `VpnService.prepare` returns an Intent when permission has not been granted, and null
     * when it already has. If the user declined, the screen says so; the service would
     * refuse the tunnel anyway and its last error is the honest report.
     */
    private val permissionPrompt = registerForActivityResult(
        ActivityResultContracts.StartActivityForResult(),
    ) { result ->
        if (result.resultCode == Activity.RESULT_OK) {
            sendToService(VaneVpnService.ACTION_START_VPN)
            delayedRefresh()
        } else {
            runOnUiThread { snapshotView.text = "VPN permission was declined" }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContentView(buildLayout())
    }

    override fun onStart() {
        super.onStart()
        // BIND_AUTO_CREATE is what makes this call start :vpn and boot the core. Without it
        // the bind succeeds only if something else already started the service, and the
        // Phase 3A requirement - a core that answers before the VPN is on - would depend on
        // the user having pressed a button first.
        bindService(
            Intent(this, VaneVpnService::class.java).setAction(VaneVpnService.ACTION_BIND_CONTROL),
            connection,
            Context.BIND_AUTO_CREATE or Context.BIND_IMPORTANT,
        )
    }

    override fun onStop() {
        if (bound) {
            unbindService(connection)
            bound = false
        }
        control = null
        super.onStop()
    }

    override fun onDestroy() {
        io.shutdown()
        super.onDestroy()
    }

    // --- Layout ----------------------------------------------------------------

    private fun buildLayout(): ViewGroup {
        val padding = (16 * resources.displayMetrics.density).toInt()

        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(padding, padding, padding, padding)
        }

        val buttons = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
        }

        startButton = Button(this).apply {
            text = "Start VPN"
            setOnClickListener { requestStart() }
        }
        stopButton = Button(this).apply {
            text = "Stop VPN"
            setOnClickListener { requestStop() }
        }
        refreshButton = Button(this).apply {
            text = "Refresh"
            setOnClickListener { refresh() }
        }

        buttons.addView(startButton, weighted())
        buttons.addView(stopButton, weighted())
        buttons.addView(refreshButton, weighted())
        root.addView(buttons)

        statusView = TextView(this).apply {
            setPadding(0, padding, 0, padding)
            textSize = 13f
            typeface = android.graphics.Typeface.MONOSPACE
        }
        root.addView(statusView)

        snapshotView = TextView(this).apply {
            textSize = 11f
            typeface = android.graphics.Typeface.MONOSPACE
        }
        root.addView(
            ScrollView(this).apply {
                addView(snapshotView)
                layoutParams = LinearLayout.LayoutParams(
                    ViewGroup.LayoutParams.MATCH_PARENT,
                    0,
                    1f,
                )
            },
        )
        return root
    }

    private fun weighted(): LinearLayout.LayoutParams {
        return LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f).apply {
            marginEnd = (4 * resources.displayMetrics.density).toInt()
        }
    }

    // --- Actions ---------------------------------------------------------------

    /** Asks for VPN permission if needed, then starts the tunnel. */
    private fun requestStart() {
        val prepare = VpnService.prepare(this)
        if (prepare != null) {
            permissionPrompt.launch(prepare)
            return
        }
        sendToService(VaneVpnService.ACTION_START_VPN)
        delayedRefresh()
    }

    /**
     * Stops the tunnel.
     *
     * Through the Binder, not through `startForegroundService`: a stop needs no foreground
     * state, and asking the system for one on a service that is about to remove its
     * notification is how Android 12 throws ForegroundServiceDidNotStartInTimeException.
     */
    private fun requestStop() {
        io.execute {
            try {
                control?.stopVpn()
            } catch (error: RemoteException) {
                Log.w(Tag, "cannot ask the core to stop", error)
            }
            Thread.sleep(500)
            refresh()
        }
    }

    /**
     * Sends a start action to the service.
     *
     * `startForegroundService` is required from Android 8 for a start that has to run while
     * the activity is not visible, and the service enters the foreground immediately so the
     * system's window is not missed.
     */
    private fun sendToService(action: String) {
        val intent = Intent(this, VaneVpnService::class.java).setAction(action)
        if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.O) {
            startForegroundService(intent)
        } else {
            startService(intent)
        }
    }

    /** Refreshes once the engine has had time to apply the change. */
    private fun delayedRefresh() {
        io.execute {
            Thread.sleep(1_500)
            refresh()
        }
    }

    /** Reads the service's state and the snapshot, off the main thread. */
    private fun refresh() {
        io.execute {
            val service = control
            if (service == null) {
                render(connected = false)
                return@execute
            }

            val ep = try {
                service.getApiEndpoint().orEmpty()
            } catch (error: RemoteException) {
                ""
            }
            val tok = try {
                service.getApiToken().orEmpty()
            } catch (error: RemoteException) {
                ""
            }
            endpoint = ep
            token = tok

            val snapshot = if (ep.isNotEmpty() && tok.isNotEmpty()) {
                fetchSnapshot(ep, tok)
            } else {
                "the core has not published an endpoint yet"
            }
            render(connected = true, snapshot = snapshot)
        }
    }

    /**
     * Draws the state.
     *
     * The snapshot is passed in rather than read back from the view: reading a view's text
     * from this worker thread is a thread-safety bug that shows up as a rare crash. Pass
     * null to leave the previous snapshot in place.
     */
    private fun render(connected: Boolean, snapshot: String? = null) {
        val vpnState = read("isVpnRunning") { it.isVpnRunning() }
        val dns = read("getUnderlyingDns") { it.getUnderlyingDns() }.orEmpty()
        val error = read("getLastError") { it.getLastError() }.orEmpty()

        val status = if (!connected) {
            "service: not bound\nThe core is started by binding to :vpn."
        } else {
            buildString {
                appendLine("service: bound")
                appendLine("endpoint: ${endpoint.ifEmpty { "(not published)" }}")
                appendLine("token: ${if (token.isEmpty()) "(none)" else "****" + token.takeLast(4)}")
                appendLine("vpn: $vpnState")
                appendLine("dns: ${dns.ifEmpty { "(none reported)" }}")
                appendLine("error: ${error.ifEmpty { "(none)" }}")
            }.trimEnd()
        }
        runOnUiThread {
            statusView.text = status
            if (snapshot != null) {
                snapshotView.text = snapshot
            }
            startButton.isEnabled = connected
            stopButton.isEnabled = connected
            refreshButton.isEnabled = connected
        }
    }

    /** Reads one value from the binder, treating a dead process as absent. */
    private fun <T> read(what: String, block: (IVaneControl) -> T): T? {
        val service = control ?: return null
        return try {
            block(service)
        } catch (error: RemoteException) {
            Log.w(Tag, "cannot read $what", error)
            null
        }
    }

    // --- Snapshot --------------------------------------------------------------

    /**
     * Fetches `GET /v1/snapshot` from the local API.
     *
     * Loopback over plain HTTP, with the token as a bearer credential: the port is chosen
     * per run and the token is only readable through the Binder, so the API is not
     * reachable by another app. This is the same call every page of the real UI makes.
     */
    private fun fetchSnapshot(endpoint: String, token: String): String {
        var connection: HttpURLConnection? = null
        return try {
            val url = URL("http://$endpoint/v1/snapshot")
            connection = (url.openConnection() as HttpURLConnection).apply {
                requestMethod = "GET"
                connectTimeout = 5_000
                readTimeout = 10_000
                setRequestProperty("Authorization", "Bearer $token")
            }
            val code = connection.responseCode
            if (code != HttpURLConnection.HTTP_OK) {
                val body = connection.errorStream?.bufferedReader()?.use(BufferedReader::readText).orEmpty()
                "GET /v1/snapshot = $code\n$body"
            } else {
                val body = connection.inputStream.bufferedReader().use(BufferedReader::readText)
                summarize(body)
            }
        } catch (error: Throwable) {
            "GET /v1/snapshot failed: ${error.message}"
        } finally {
            connection?.disconnect()
        }
    }

    /**
     * Prints the fields a person debugging Phase 3A needs, then the document itself.
     *
     * The summary is what makes the screen readable on a phone; the full body is there
     * because a field the UI does not use yet is exactly what a reader is looking for when
     * something is wrong.
     */
    private fun summarize(body: String): String {
        return try {
            val json = JSONObject(body)
            buildString {
                appendLine("snapshot ok")
                appendLine("instanceId: ${json.optString("instanceId")}")
                appendLine("version: ${json.optString("version")}")
                appendLine("health: ${json.optString("health")}")
                appendLine("mode: ${json.optString("mode")}")
                val takeover = json.optJSONObject("takeover")
                appendLine(
                    "takeover: enabled=${takeover?.optBoolean("enabled")} " +
                        "method=${takeover?.optString("method")}",
                )
                appendLine("routes: ${json.optJSONArray("routes")?.length() ?: 0}")
                appendLine("alerts: ${json.optJSONArray("alerts")?.length() ?: 0}")
                appendLine()
                appendLine(body)
            }
        } catch (error: Throwable) {
            "the snapshot is not JSON: ${error.message}\n$body"
        }
    }
}
