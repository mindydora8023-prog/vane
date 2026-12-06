package dev.vane.vpn

import android.content.Context
import java.io.File

/**
 * Cross-process safe persistence for the boot auto-start toggle.
 *
 * The UI runs in the main process while BootReceiver and VaneVpnService run in `:vpn`.
 * SharedPreferences caches values per process and drifts across process boundaries; a
 * tiny flag file written via temp+rename is always consistent on read.
 */
object BootPrefs {
    private const val FileName = "boot-autostart.flag"

    fun flagFile(context: Context): File = File(context.filesDir, FileName)

    fun isAutoStartEnabled(context: Context): Boolean = readFlag(flagFile(context))

    fun setAutoStartEnabled(context: Context, enabled: Boolean) {
        writeFlag(flagFile(context), enabled)
    }

    internal fun readFlag(file: File): Boolean =
        try {
            file.isFile && file.readText().trim() == "1"
        } catch (_: Throwable) {
            false
        }

    internal fun writeFlag(file: File, enabled: Boolean) {
        file.parentFile?.mkdirs()
        val tmp = File(file.parentFile, "${file.name}.tmp")
        tmp.writeText(if (enabled) "1" else "0")
        if (!tmp.renameTo(file)) {
            file.writeText(if (enabled) "1" else "0")
            tmp.delete()
        }
    }
}
