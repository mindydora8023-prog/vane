package dev.vane.vpn

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.nio.ByteBuffer
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Hardware-backed Android Keystore AES-256-GCM sealer for Go core `SecretBox`
 * (sealing WebDAV credentials, E2EE passphrases, and embedded Tailscale AuthKeys).
 */
class KeystoreSecretBox(
    private val keyAlias: String = "vane_v2_secret_box_aes256",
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
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, getOrCreateSecretKey(), GCMParameterSpec(GCM_TAG_BITS, iv))
        cipher.doFinal(cipherBytes)
    }

    private fun getOrCreateSecretKey(): SecretKey {
        val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        val existing = ks.getEntry(keyAlias, null) as? KeyStore.SecretKeyEntry
        if (existing != null) return existing.secretKey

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
    }
}
