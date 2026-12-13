package io.github.v1ct0reo.qmember.upload

import android.content.Context
import android.net.Uri
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import org.json.JSONObject
import java.io.FileInputStream
import java.io.FileNotFoundException
import java.io.FilterInputStream
import java.io.InputStream
import java.security.KeyStore
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** RFC 3339 with the phone's own offset and whole seconds (api.md §2.1). */
object Time {
  private val format = DateTimeFormatter.ofPattern("yyyy-MM-dd'T'HH:mm:ssXXX")

  fun now(): String = ofEpochMs(System.currentTimeMillis())

  fun ofEpochMs(ms: Long): String =
    OffsetDateTime.ofInstant(java.time.Instant.ofEpochMilli(ms), ZoneId.systemDefault())
      .truncatedTo(ChronoUnit.SECONDS)
      .format(format)
}

/**
 * The module's copy of the server address and device token (QmemberUpload.types.ts
 * `UploadServerConfig`): it must upload and finalise while JS isn't running. The JSON is
 * encrypted with an AES-GCM key that never leaves the Android Keystore, like expo-secure-store
 * does for the app's own copy. Never logged.
 */
class ConfigStore(context: Context) {
  private val prefs = context.applicationContext.getSharedPreferences("qmember-upload", Context.MODE_PRIVATE)

  private fun key(): SecretKey {
    val ks = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
    (ks.getEntry(ALIAS, null) as? KeyStore.SecretKeyEntry)?.let { return it.secretKey }
    val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore")
    gen.init(
      KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
        .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
        .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
        .setKeySize(256)
        .build(),
    )
    return gen.generateKey()
  }

  @Synchronized
  fun save(config: ServerConfig?) {
    if (config == null) {
      prefs.edit().remove(PREF).commit()
      return
    }
    val json = JSONObject()
      .put("origin", config.origin)
      .put("token", config.token)
      .put("userAgent", config.userAgent)
      .toString()
    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
    cipher.init(Cipher.ENCRYPT_MODE, key())
    val sealed = cipher.iv + cipher.doFinal(json.toByteArray(Charsets.UTF_8))
    prefs.edit().putString(PREF, Base64.encodeToString(sealed, Base64.NO_WRAP)).commit()
  }

  @Synchronized
  fun load(): ServerConfig? {
    val stored = prefs.getString(PREF, null) ?: return null
    return try {
      val sealed = Base64.decode(stored, Base64.NO_WRAP)
      val cipher = Cipher.getInstance("AES/GCM/NoPadding")
      cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, sealed, 0, 12))
      val json = JSONObject(String(cipher.doFinal(sealed, 12, sealed.size - 12), Charsets.UTF_8))
      ServerConfig(json.getString("origin"), json.getString("token"), json.getString("userAgent"))
    } catch (_: Exception) {
      // Unreadable (a Keystore reset, a restore): treat as not paired. JS configures again.
      null
    }
  }

  companion object {
    private const val ALIAS = "qmember-upload-config"
    private const val PREF = "config"
  }
}

/** content:// and file:// URIs through the ContentResolver, seeking with the file channel. */
class ContentFileSource(context: Context) : FileSource {
  private val resolver = context.applicationContext.contentResolver

  override fun open(uri: String, offset: Long): InputStream {
    val pfd = resolver.openFileDescriptor(Uri.parse(uri), "r") ?: throw FileNotFoundException("no descriptor")
    val input = FileInputStream(pfd.fileDescriptor)
    try {
      input.channel.position(offset)
    } catch (e: Exception) {
      // Not seekable (a pipe): skip instead.
      var left = offset
      while (left > 0) {
        val n = input.skip(left)
        if (n <= 0) {
          input.close(); pfd.close()
          throw FileNotFoundException("cannot seek")
        }
        left -= n
      }
    }
    return object : FilterInputStream(input) {
      override fun close() {
        try { super.close() } finally { pfd.close() }
      }
    }
  }
}
