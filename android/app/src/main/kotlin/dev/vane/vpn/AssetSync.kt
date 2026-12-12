package dev.vane.vpn

import android.content.Context
import dev.vane.data.VaneJson
import java.io.File

/**
 * Incrementally extracts `assets/vane/manifest.json` and the 20 binary `.srs`
 * rule-sets into `<filesDir>/assets` so Go `core/compiler` can read them from disk.
 */
object AssetSync {
    private const val APK_ASSET_ROOT = "vane"
    private const val DISK_DIR_NAME = "assets"

    fun syncIfNeeded(context: Context): File {
        val targetRoot = File(context.filesDir, DISK_DIR_NAME)
        val targetRulesDir = File(targetRoot, "rules")
        val targetManifest = File(targetRoot, "manifest.json")

        val apkManifestText = context.assets.open("$APK_ASSET_ROOT/manifest.json").bufferedReader().use {
            it.readText()
        }
        val manifestObj = VaneJson.parseObj(apkManifestText)
        val expectedCommit = manifestObj.str("commit")
        val expectedFiles = manifestObj.arr("files")?.objects().orEmpty()

        if (targetManifest.isFile && expectedCommit.isNotEmpty() && expectedFiles.isNotEmpty()) {
            val diskCommit = runCatching {
                VaneJson.parseObj(targetManifest.readText()).str("commit")
            }.getOrDefault("")
            if (diskCommit == expectedCommit) {
                val allPresent = expectedFiles.all { entry ->
                    val name = entry.str("path").substringAfterLast('/')
                    val expectedSize = entry.long("size", -1L)
                    val f = File(targetRulesDir, name)
                    f.isFile && (expectedSize <= 0L || f.length() == expectedSize)
                }
                if (allPresent) {
                    return targetRoot
                }
            }
        }

        targetRulesDir.mkdirs()
        val ruleNames = if (expectedFiles.isNotEmpty()) {
            expectedFiles.map { it.str("path").substringAfterLast('/') }.filter { it.endsWith(".srs") }
        } else {
            context.assets.list("$APK_ASSET_ROOT/rules")?.filter { it.endsWith(".srs") }.orEmpty()
        }

        for (fileName in ruleNames) {
            val outFile = File(targetRulesDir, fileName)
            val tmpFile = File(targetRulesDir, "$fileName.tmp")
            context.assets.open("$APK_ASSET_ROOT/rules/$fileName").use { input ->
                tmpFile.outputStream().use { output ->
                    input.copyTo(output)
                }
            }
            if (outFile.exists()) outFile.delete()
            if (!tmpFile.renameTo(outFile)) {
                tmpFile.copyTo(outFile, overwrite = true)
                tmpFile.delete()
            }
        }

        val tmpManifest = File(targetRoot, "manifest.json.tmp")
        tmpManifest.writeText(apkManifestText, Charsets.UTF_8)
        if (targetManifest.exists()) targetManifest.delete()
        if (!tmpManifest.renameTo(targetManifest)) {
            tmpManifest.copyTo(targetManifest, overwrite = true)
            tmpManifest.delete()
        }

        return targetRoot
    }
}
