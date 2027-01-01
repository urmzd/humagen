package com.withhumagen.app

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import androidx.core.content.edit
import com.withhumagen.core.Api
import com.withhumagen.core.Server
import com.withhumagen.core.SignIn
import java.security.GeneralSecurityException
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/**
 * What the app keeps on this device: the server, the person's token, and a
 * sign-in under way. A secret is written only encrypted, by a key that never
 * leaves the device's keystore.
 */
class Keep(context: Context) {
    private val prefs = context.getSharedPreferences("humagen", Context.MODE_PRIVATE)

    val server: Server?
        get() = prefs.getString("server", null)?.let { runCatching { Server.read(it) }.getOrNull() }

    /** The person's way in, or nothing when they have to connect first. */
    fun api(): Api? = server?.let { Api(it, secret("token")) }

    fun connect(server: Server, token: String?) {
        prefs.edit {
            putString("server", server.url)
            if (token == null) remove("token") else putString("token", seal(token))
            remove("sign-in")
        }
    }

    /** Ends the sign-in and keeps the address, so it need not be typed again. */
    fun signedOut() = prefs.edit { remove("token") }

    fun forget() = prefs.edit { clear() }

    /** A sign-in under way. The system may end the app while the browser is open. */
    var signIn: SignIn?
        get() = secret("sign-in")?.split("\n")?.takeIf { it.size == 3 }
            ?.let { (server, verifier, state) -> SignIn(Server.read(server), verifier, state) }
        set(value) = prefs.edit {
            if (value == null) remove("sign-in")
            else putString("sign-in", seal(listOf(value.server.url, value.verifier, value.state).joinToString("\n")))
        }

    /** The updates a person was told of, newest last. */
    var told: List<String>
        get() = prefs.getString("told", null).orEmpty().split(',').filter { it.isNotEmpty() }
        set(value) = prefs.edit { putString("told", value.takeLast(200).joinToString(",")) }

    private fun secret(name: String): String? = prefs.getString(name, null)?.let { sealed ->
        try {
            val bytes = Base64.decode(sealed, Base64.NO_WRAP)
            val cipher = Cipher.getInstance(CIPHER)
            cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, bytes, 0, IV))
            cipher.doFinal(bytes, IV, bytes.size - IV).decodeToString()
        } catch (_: GeneralSecurityException) {
            // The keystore was cleared, as after a restore: the person signs in again.
            null
        } catch (_: IllegalArgumentException) {
            null
        }
    }

    private fun seal(text: String): String {
        val cipher = Cipher.getInstance(CIPHER)
        cipher.init(Cipher.ENCRYPT_MODE, key())
        return Base64.encodeToString(cipher.iv + cipher.doFinal(text.toByteArray()), Base64.NO_WRAP)
    }

    private fun key(): SecretKey {
        val store = KeyStore.getInstance(STORE).apply { load(null) }
        (store.getKey(KEY, null) as? SecretKey)?.let { return it }
        val purposes = KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, STORE).run {
            init(
                KeyGenParameterSpec.Builder(KEY, purposes)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .build(),
            )
            generateKey()
        }
    }

    private companion object {
        const val STORE = "AndroidKeyStore"
        const val KEY = "humagen"
        const val CIPHER = "AES/GCM/NoPadding"
        const val IV = 12
    }
}
