package dev.vane.vpn

import android.app.PendingIntent
import android.content.Intent
import android.graphics.drawable.Icon
import android.net.VpnService
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import android.util.Log
import android.widget.Toast
import dev.vane.R
import dev.vane.ui.MainActivity

/**
 * The quick-settings tile.
 *
 * It runs in `:vpn` rather than in the UI process, because the state it shows is the
 * tunnel's and the tunnel only exists there. Asking the UI process over the binder would
 * add a round-trip to a control the system redraws often, and would be wrong for the moment
 * between a tap and the engine's answer.
 *
 * Two things here are not obvious:
 *
 * **The tile never starts a VPN without consent.** Android requires the user to approve a
 * VPN once, and there is no API to grant that approval programmatically. When [VpnService]
 * says consent is missing, the tap is forwarded to [MainActivity], which runs the standard
 * consent flow. On Android 14+ that means `startActivityAndCollapse(PendingIntent)`: the
 * `Intent` overload was deprecated in API 34 and the platform now refuses it while the
 * shade is open, which is exactly when a tile is tapped.
 *
 * **The tile's state comes from [VaneVpnService], not from this class.** The service owns
 * the descriptor, so it is the only thing that knows. This class reads that state on
 * `onStartListening` and redraws; the service calls `requestListeningState` whenever it
 * changes, which is what makes the tile correct while the shade is closed.
 */
class VaneTileService : TileService() {

    companion object {
        private const val Tag = "VaneTile"
    }

    /** Redraws from the service's current state. */
    override fun onStartListening() {
        super.onStartListening()
        render()
    }

    /** A tap on the tile. */
    override fun onClick() {
        super.onClick()

        if (VaneVpnService.isTunnelActive()) {
            stop()
            return
        }

        // Consent is the platform's to grant. If it is missing, the honest answer is to
        // open the app rather than to fail silently or to try to bypass the dialog.
        val consent = try {
            VpnService.prepare(this)
        } catch (error: Throwable) {
            Log.e(Tag, "cannot read the VPN consent state", error)
            openConsentFlow()
            return
        }

        if (consent == null) {
            start()
            return
        }
        openConsentFlow()
    }

    /**
     * Turns the tunnel off.
     *
     * Through `startService`, not the binder: the tile has no binder, and this service is
     * already running as a foreground service, so no foreground start is required.
     */
    private fun stop() {
        try {
            startService(
                Intent(this, VaneVpnService::class.java).setAction(VaneVpnService.ACTION_STOP_VPN),
            )
        } catch (error: Throwable) {
            Log.e(Tag, "cannot ask the tunnel to stop", error)
            toast("无法关闭 VPN")
        }
        // The service flips its own flag and asks for a redraw; this makes the tile look
        // right even if that request was refused by the ROM.
        render()
    }

    /** Turns the tunnel on, consent having already been granted. */
    private fun start() {
        render(connecting = true)
        try {
            startForegroundService(
                Intent(this, VaneVpnService::class.java).setAction(VaneVpnService.ACTION_START_VPN),
            )
        } catch (error: Throwable) {
            Log.e(Tag, "cannot ask the tunnel to start", error)
            toast("无法启动 VPN")
            render()
        }
    }

    /**
     * Sends the user to the app to approve the VPN.
     *
     * The extra tells [MainActivity] what to do once the approval comes back: without it the
     * user would approve the VPN and then have to find the switch themselves, which is the
     * kind of half-finished flow a tile exists to avoid.
     */
    private fun openConsentFlow() {
        val intent = Intent(this, MainActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
            putExtra(MainActivity.EXTRA_REQUEST_VPN_START, true)
        }

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            // API 34 deprecated the Intent overload and refuses it for an app that is not
            // in the foreground, which a tile never is.
            val pending = PendingIntent.getActivity(
                this,
                0,
                intent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
            startActivityAndCollapse(pending)
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(intent)
        }
    }

    /** Draws the tile from the service's state. */
    private fun render(connecting: Boolean = false) {
        val tile = qsTile ?: return
        val active = VaneVpnService.isTunnelActive()

        tile.state = when {
            active -> Tile.STATE_ACTIVE
            connecting -> Tile.STATE_ACTIVE
            else -> Tile.STATE_INACTIVE
        }
        tile.label = getString(R.string.app_name)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            tile.subtitle = when {
                active -> "已接管 · VPN"
                connecting -> "正在连接…"
                else -> "未接管"
            }
        }
        // The icon is the same vector the notification uses: one mark, two places, no
        // chance of the two drifting apart.
        tile.icon = Icon.createWithResource(this, R.drawable.ic_vpn_notification)
        tile.updateTile()
    }

    /** A short message, because a tile has no room to explain itself. */
    private fun toast(message: String) {
        Toast.makeText(this, message, Toast.LENGTH_SHORT).show()
    }
}
