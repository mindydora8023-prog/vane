package dev.vane.vpn

import android.content.Context

/**
 * Single-process (:vpn) preference store for boot auto-start and package-upgrade
 * tunnel continuity. Kept exclusively in :vpn and exposed via AIDL RPC so two
 * processes never write the same SharedPreferences file concurrently.
 */
object BootPrefs {
    private const val PREFS_NAME = "vane_v2_vpn_prefs"
    private const val KEY_AUTO_START = "auto_start_on_boot"
    private const val KEY_WAS_ACTIVE = "vpn_was_active"

    fun isAutoStartEnabled(context: Context): Boolean =
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .getBoolean(KEY_AUTO_START, false)

    fun setAutoStartEnabled(context: Context, enabled: Boolean) {
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .edit()
            .putBoolean(KEY_AUTO_START, enabled)
            .apply()
    }

    fun wasVpnActive(context: Context): Boolean =
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .getBoolean(KEY_WAS_ACTIVE, false)

    fun setWasVpnActive(context: Context, active: Boolean) {
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .edit()
            .putBoolean(KEY_WAS_ACTIVE, active)
            .apply()
    }
}
