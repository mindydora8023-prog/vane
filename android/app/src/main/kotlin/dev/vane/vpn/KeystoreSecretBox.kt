package dev.vane.vpn

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.nio.ByteBuffer
import java.security.GeneralSecurityException
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Hardware-backed Android Keystore AES-256-GCM sealer for Go core `SecretBox`
 * (sealing WebDAV credentials, E2EE passphrases, and embedded Tailscale AuthKeys),
 * with transparent read-fallback to Vane v1's Keystore key alias during in-place upgrades.
 */
class KeystoreSecretBox(
    private val keyAlias: String = "vane_v2_secret_box_aes256",
    private val legacyKeyAlias: String = LEGACY_V1_KEY_ALIAS,
) {
    private val lock = Any()

    fun seal(plain: ByteArray): ByteArray = synchronized(lock) {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, getOrCreateSecretKey())
        val iv = cipher.iv
        require(iv.size == GCM_IV_BYTES) { "Unexpected GCM IV length ${iv.size}" }
        val cipherBytes = cipher.doFinal(plain)
        ByteBuffer.allocate(1 + iv.size + cipherBytes.size)
            .put(ENVELOPE_VERSION)
            .put(iv)
            .put(cipherBytes)
            .array()
    }

    fun open(sealed: ByteArray): ByteArray = synchronized(lock) {
        require(sealed.size > 1 + GCM_IV_BYTES) { "Sealed secret payload too short" }
        require(sealed[0] == ENVELOPE_VERSION) { "Unsupported Keystore envelope version ${sealed[0]}" }
        val iv = sealed.copyOfRange(1, 1 + GCM_IV_BYTES)
        val cipherBytes = sealed.copyOfRange(1 + GCM_IV_BYTES, sealed.size)
        try {
            decryptWithKey(getOrCreateSecretKey(), iv, cipherBytes)
        } catch (primaryErr: GeneralSecurityException) {
            val fallbackKey = if (legacyKeyAlias.isNotBlank() && legacyKeyAlias != keyAlias) {
                getExistingSecretKey(legacyKeyAlias)
            } else {
                null
            }
            if (fallbackKey != null) {
                decryptWithKey(fallbackKey, iv, cipherBytes)
            } else {
                throw primaryErr
            }
        }
    }

    private fun decryptWithKey(secretKey: SecretKey, iv: ByteArray, cipherBytes: ByteArray): ByteArray {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, secretKey, GCMParameterSpec(GCM_TAG_BITS, iv))
        return cipher.doFinal(cipherBytes)
    }

    private fun getExistingSecretKey(alias: String): SecretKey? {
        return runCatching {
            val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
            (ks.getEntry(alias, null) as? KeyStore.SecretKeyEntry)?.secretKey
        }.getOrNull()
    }

    private fun getOrCreateSecretKey(): SecretKey {
        getExistingSecretKey(keyAlias)?.let { return it }

        val keyGen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        val spec = KeyGenParameterSpec.Builder(
            keyAlias,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build()
        keyGen.init(spec)
        return keyGen.generateKey()
    }

    companion object {
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val GCM_IV_BYTES = 12
        private const val GCM_TAG_BITS = 128
        private const val ENVELOPE_VERSION: Byte = 1
        internal const val LEGACY_V1_KEY_ALIAS = "vane_sync_master_key_v1"
    }
}
