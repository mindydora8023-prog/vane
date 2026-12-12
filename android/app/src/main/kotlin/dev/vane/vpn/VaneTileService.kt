package dev.vane.vpn

import android.app.PendingIntent
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import dev.vane.ui.MainActivity

/**
 * Quick Settings tile running in `:vpn` so it reads tunnel state directly in-process
 * without cross-process lag, supporting Inactive, Connecting/Stopping transition,
 * and Active states.
 */
class VaneTileService : TileService() {

    override fun onStartListening() {
        super.onStartListening()
        refreshTile()
    }

    override fun onClick() {
        super.onClick()
        if (VaneVpnService.isTransitioning()) {
            refreshTile()
            return
        }
        if (VaneVpnService.isTunnelUp()) {
            val stopIntent = Intent(this, VaneVpnService::class.java).apply {
                action = VaneVpnService.ACTION_STOP_VPN
            }
            startService(stopIntent)
            refreshTile(forceTransitionLabel = "断开中…")
            return
        }

        if (VpnService.prepare(this) != null) {
            openMainActivity()
            return
        }

        val startIntent = Intent(this, VaneVpnService::class.java).apply {
            action = VaneVpnService.ACTION_START_VPN
        }
        startForegroundService(startIntent)
        refreshTile(forceTransitionLabel = "连接中…")
    }

    private fun openMainActivity() {
        val intent = Intent(this, MainActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            val pi = PendingIntent.getActivity(
                this,
                2001,
                intent,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
            startActivityAndCollapse(pi)
        } else {
            @Suppress("DEPRECATION")
            startActivityAndCollapse(intent)
        }
    }

    private fun refreshTile(forceTransitionLabel: String? = null) {
        val tile = qsTile ?: return
        val transitioning = forceTransitionLabel != null || VaneVpnService.isTransitioning()
        val running = VaneVpnService.isTunnelUp()

        when {
            transitioning -> {
                tile.state = Tile.STATE_UNAVAILABLE
                tile.subtitle = forceTransitionLabel ?: "处理中…"
            }
            running -> {
                tile.state = Tile.STATE_ACTIVE
                tile.subtitle = VaneVpnService.currentOutboundSummary().ifBlank { "已连接" }
            }
            else -> {
                tile.state = Tile.STATE_INACTIVE
                tile.subtitle = "未连接"
            }
        }
        tile.updateTile()
    }

    companion object {
        fun requestRefresh(context: Context) {
            runCatching {
                requestListeningState(context, ComponentName(context, VaneTileService::class.java))
            }
        }
    }
}
