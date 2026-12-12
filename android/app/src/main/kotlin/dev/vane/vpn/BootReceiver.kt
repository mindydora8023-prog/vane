package dev.vane.vpn

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.VpnService

/**
 * Restores Vane 2.0 VPN tunnel automatically on device boot (when user enabled
 * boot auto-start) or seamlessly after an APK upgrade (`MY_PACKAGE_REPLACED`
 * when the tunnel was active prior to installation).
 */
class BootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action ?: return
        val shouldStart = when (action) {
            Intent.ACTION_BOOT_COMPLETED -> BootPrefs.isAutoStartEnabled(context)
            Intent.ACTION_MY_PACKAGE_REPLACED -> BootPrefs.wasVpnActive(context)
            else -> false
        }
        if (!shouldStart) return
        if (VpnService.prepare(context) != null) return

        val vpnIntent = Intent(context, VaneVpnService::class.java).apply {
            this.action = VaneVpnService.ACTION_START_VPN
            if (action == Intent.ACTION_MY_PACKAGE_REPLACED) {
                putExtra(VaneVpnService.EXTRA_FLUSH_DNS_CACHE, true)
            }
        }
        context.startForegroundService(vpnIntent)
    }
}
