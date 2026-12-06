package dev.vane.vpn

import android.content.Context
import android.util.Log
import org.json.JSONObject
import java.io.File

/**
 * Copies the rule data out of the APK and keeps it in step with the build.
 *
 * The engine opens rule sets by path. A path inside the APK cannot be opened - assets are
 * entries in a zip, not files - so the data has to exist on disk before the first launch
 * of the engine, not when a rule first needs it.
 *
 * The manifest that ships beside the data is the only thing trusted here. It names every
 * file and carries a digest over all of them, so a bundle that was assembled wrong is
 * detected on the phone rather than by a rule that mysteriously matches nothing. The check
 * is cheap - it reads one small file and stats a handful of others - and it runs once per
 * process, not once per connection.
 */
internal object AssetSync {
    private const val Tag = "VaneAssetSync"

    private const val AssetRoot = "vane"
    private const val ManifestName = "manifest.json"
    private const val DigestName = ".bundle.sha256"

    /**
     * Returns the directory holding the extracted rule data, syncing it if needed.
     *
     * Blocking: it reads and writes files. Called from the service's worker thread.
     */
    fun sync(context: Context): File {
        val target = File(context.filesDir, "assets")
        val expectedDigest = readBundleDigest(context)
            ?: throw IllegalStateException("the APK carries no asset manifest")

        if (isCurrent(target, expectedDigest)) {
            return target
        }

        Log.i(Tag, "extracting the bundled rule data")
        extract(context, target)

        // The digest is written last, and only after every file is in place. A process
        // killed mid-extraction therefore finds no digest and starts over, rather than
        // trusting a half-copied bundle.
        File(target, DigestName).writeText(expectedDigest)
        return target
    }

    /** Reads the digest from the bundle manifest, or null when the APK has none. */
    private fun readBundleDigest(context: Context): String? {
        return try {
            context.assets.open("$AssetRoot/$ManifestName").use { stream ->
                val text = stream.readBytes().toString(Charsets.UTF_8)
                val json = JSONObject(text)
                json.optString("bundleSha256").takeIf { it.isNotEmpty() }
            }
        } catch (error: Throwable) {
            Log.e(Tag, "cannot read $AssetRoot/$ManifestName", error)
            null
        }
    }

    /**
     * Whether the extracted copy is the one this APK carries.
     *
     * Both halves matter. The digest catches an updated build; the per-file check catches
     * a directory that was partly deleted - by the system's cache eviction, by a user
     * clearing storage, or by an earlier failed extraction - where the digest file survived
     * but a rule set did not.
     */
    private fun isCurrent(target: File, expectedDigest: String): Boolean {
        val marker = File(target, DigestName)
        if (!marker.isFile || marker.readText().trim() != expectedDigest) {
            return false
        }
        return try {
            val manifest = JSONObject(File(target, ManifestName).readText())
            val files = manifest.optJSONArray("files") ?: return false
            for (index in 0 until files.length()) {
                val obj = files.getJSONObject(index)
                val path = obj.optString("path")
                if (path.isEmpty()) {
                    return false
                }
                val file = File(target, path)
                if (!file.isFile) {
                    return false
                }
                val expectedSize = obj.optLong("size", -1L)
                if (expectedSize >= 0L && file.length() != expectedSize) {
                    return false
                }
            }
            true
        } catch (error: Throwable) {
            Log.w(Tag, "the extracted manifest is unreadable, re-extracting", error)
            false
        }
    }

    /** Copies every file the manifest names, atomically per file. */
    private fun extract(context: Context, target: File) {
        context.assets.open("$AssetRoot/$ManifestName").use { stream ->
            val manifest = JSONObject(stream.readBytes().toString(Charsets.UTF_8))
            copyAsset(context, target, ManifestName)

            val files = manifest.optJSONArray("files")
                ?: throw IllegalStateException("the asset manifest names no files")
            val keep = HashSet<String>(files.length() + 2).apply {
                add(ManifestName)
                add(DigestName)
            }
            for (index in 0 until files.length()) {
                val path = files.getJSONObject(index).optString("path")
                if (path.isEmpty()) {
                    continue
                }
                keep.add(path.replace('\\', '/'))
                copyAsset(context, target, path)
            }
            pruneObsolete(target, target, keep)
        }
    }

    private fun pruneObsolete(root: File, dir: File, keep: Set<String>) {
        val children = dir.listFiles() ?: return
        for (child in children) {
            if (child.isDirectory) {
                pruneObsolete(root, child, keep)
                if (child.listFiles()?.isEmpty() == true) {
                    child.delete()
                }
            } else {
                val rel = child.relativeTo(root).path.replace('\\', '/')
                if (rel !in keep) {
                    child.delete()
                }
            }
        }
    }

    /**
     * Copies one asset, replacing the destination only when the copy is complete.
     *
     * A partial file at the final path is worse than no file: the digest check would pass
     * on the next launch and the engine would read a truncated rule set. So the bytes go
     * to a temporary name and are renamed into place, which is atomic on the same
     * filesystem.
     */
    private fun copyAsset(context: Context, target: File, relative: String) {
        val destination = File(target, relative)
        val parent = destination.parentFile
        if (parent != null && !parent.isDirectory && !parent.mkdirs()) {
            throw IllegalStateException("cannot create ${parent.absolutePath}")
        }

        val temporary = File(destination.absolutePath + ".part")
        context.assets.open("$AssetRoot/$relative").use { input ->
            temporary.outputStream().use { output ->
                input.copyTo(output, bufferSize = 1 shl 16)
                output.flush()
            }
        }
        if (!temporary.renameTo(destination)) {
            temporary.delete()
            throw IllegalStateException("cannot move ${temporary.name} into place")
        }
    }
}
