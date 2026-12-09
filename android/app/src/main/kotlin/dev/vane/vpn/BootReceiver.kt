package dev.vane.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.VpnService
import android.util.Log
import androidx.core.content.ContextCompat

/**
 * Starts Vane's VPN service after device boot when the user enabled boot auto-start and
 * previously granted VPN consent.
 */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action
        if (action != Intent.ACTION_BOOT_COMPLETED && action != Intent.ACTION_MY_PACKAGE_REPLACED) return
        if (!BootPrefs.isAutoStartEnabled(context)) {
            Log.d(Tag, "boot completed; auto-start is disabled")
            return
        }
        if (VpnService.prepare(context) != null) {
            Log.w(Tag, "boot completed; VPN permission not granted, skipping auto-start")
            return
        }
        try {
            val svc = Intent(context, VaneVpnService::class.java)
                .setAction(VaneVpnService.ACTION_START_VPN)
            ContextCompat.startForegroundService(context, svc)
        } catch (error: Throwable) {
            Log.w(Tag, "boot auto-start could not start foreground service", error)
        }
    }

    private companion object {
        const val Tag = "VaneBootReceiver"
    }
}
