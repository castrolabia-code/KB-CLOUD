package com.castrolabs.kbcloud.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import com.castrolabs.kbcloud.core.TokenStore
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * Refresh tokens encrypted with an AES-256-GCM key that lives in the Android
 * Keystore (the key never leaves it; on most phones it is hardware-backed).
 * The ciphertext sits in private preferences, bound to the server id as
 * associated data. If the key is lost (restore to another phone, reset), the
 * token simply cannot be read and the user signs in again: nothing is
 * stored in a form that works anywhere else.
 */
class KeystoreTokenStore(context: Context) : TokenStore {
    private val prefs = context.getSharedPreferences("tokens", Context.MODE_PRIVATE)

    @Synchronized
    override fun load(serverId: String): String? {
        val stored = prefs.getString(serverId, null) ?: return null
        return try {
            val (iv, ct) = stored.split(':').map { Base64.decode(it, Base64.NO_WRAP) }
            val c = Cipher.getInstance(TRANSFORMATION)
            c.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, iv))
            c.updateAAD(serverId.toByteArray())
            String(c.doFinal(ct), Charsets.UTF_8)
        } catch (e: Exception) {
            prefs.edit().remove(serverId).apply() // unreadable: sign in again
            null
        }
    }

    @Synchronized
    override fun save(serverId: String, refreshToken: String) {
        val c = Cipher.getInstance(TRANSFORMATION)
        c.init(Cipher.ENCRYPT_MODE, key())
        c.updateAAD(serverId.toByteArray())
        val ct = c.doFinal(refreshToken.toByteArray(Charsets.UTF_8))
        val enc = { b: ByteArray -> Base64.encodeToString(b, Base64.NO_WRAP) }
        prefs.edit().putString(serverId, enc(c.iv) + ":" + enc(ct)).apply()
    }

    @Synchronized
    override fun clear(serverId: String) {
        prefs.edit().remove(serverId).apply()
    }

    private fun key(): SecretKey {
        val ks = KeyStore.getInstance(KEYSTORE).apply { load(null) }
        (ks.getKey(ALIAS, null) as? SecretKey)?.let { return it }
        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE)
        gen.init(
            KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build(),
        )
        return gen.generateKey()
    }

    private companion object {
        const val KEYSTORE = "AndroidKeyStore"
        const val ALIAS = "kbcloud-refresh-tokens"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
    }
}
