package io.github.v1ct0reo.qmember.upload

import android.content.ClipData
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.content.FileProvider
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

/** One original to hand to another app. */
data class ShareItem(val url: String, val name: String, val mimeType: String, val sizeBytes: Long, val sha256: String)

/**
 * Hands originals to other apps (ADR 0026 §8): the file as it was kept, byte for byte, so its
 * date and place are still in it. The original comes from the viewer plane, is checked against
 * its SHA-256 and lies in the cache until a day later, because the other app reads it when it
 * likes.
 */
class ShareOut(private val root: File, private val allowed: (String) -> Boolean = Origins::allowed) {
  class NotAllowedException : IOException("address not allowed")
  class NoSpaceException : IOException("not enough free space")
  class DamagedException : IOException("the bytes are not the original's")
  class HttpException(val status: Int) : IOException("HTTP $status")
  class CancelledException : IOException("cancelled")

  /** Fetches all of them. `onProgress` gets the bytes so far. Leaves nothing behind when it fails. */
  fun fetch(items: List<ShareItem>, asFile: Boolean, onProgress: (Long) -> Unit, cancelled: () -> Boolean): List<File> {
    val dir = File(root, (if (asFile) AS_FILE else AS_MEDIA) + "/" + java.util.UUID.randomUUID())
    if (!dir.mkdirs()) throw IOException("no folder")
    try {
      val need = items.sumOf { it.sizeBytes }
      if (dir.usableSpace < need + RESERVE_BYTES) throw NoSpaceException()
      val names = uniqueNames(items.map { it.name })
      var before = 0L
      return items.mapIndexed { i, item ->
        val file = File(dir, names[i])
        fetchOne(item, file, { onProgress(before + it) }, cancelled)
        before += file.length()
        file
      }
    } catch (e: Exception) {
      dir.deleteRecursively()
      throw e
    }
  }

  private fun fetchOne(item: ShareItem, file: File, onProgress: (Long) -> Unit, cancelled: () -> Boolean) {
    if (!allowed(item.url)) throw NotAllowedException()
    val conn = URL(item.url).openConnection() as HttpURLConnection
    try {
      conn.connectTimeout = 15_000
      conn.readTimeout = 60_000
      // A redirect could lead anywhere; the viewer never sends one for an original.
      conn.instanceFollowRedirects = false
      conn.setRequestProperty("Accept-Encoding", "identity")
      val status = conn.responseCode
      if (status != 200) throw HttpException(status)
      val digest = MessageDigest.getInstance("SHA-256")
      conn.inputStream.use { input ->
        FileOutputStream(file).use { out ->
          val buffer = ByteArray(256 * 1024)
          var got = 0L
          while (true) {
            if (cancelled()) throw CancelledException()
            val n = input.read(buffer)
            if (n < 0) break
            digest.update(buffer, 0, n)
            out.write(buffer, 0, n)
            got += n
            onProgress(got)
          }
        }
      }
      if (digest.digest().joinToString("") { "%02x".format(it) } != item.sha256) throw DamagedException()
    } finally {
      conn.disconnect()
    }
  }

  fun sweep(olderThanMs: Long = System.currentTimeMillis() - 24 * 60 * 60 * 1000) {
    for (kind in listOf(AS_FILE, AS_MEDIA)) {
      File(root, kind).listFiles()?.forEach { if (it.lastModified() < olderThanMs) it.deleteRecursively() }
    }
  }

  companion object {
    const val AS_FILE = "file"
    const val AS_MEDIA = "media"
    private const val RESERVE_BYTES = 100L * 1024 * 1024

    fun root(context: Context) = File(context.cacheDir, "shared-out")

    /** Two "IMG_1.jpg" in one go: the second is "IMG_1 (2).jpg". */
    fun uniqueNames(names: List<String>): List<String> {
      val used = HashSet<String>()
      return names.map { given ->
        val name = cleanName(given)
        val dot = name.lastIndexOf('.').takeIf { it > 0 } ?: name.length
        var candidate = name
        var n = 2
        while (!used.add(candidate.lowercase())) candidate = "${name.substring(0, dot)} (${n++})${name.substring(dot)}"
        candidate
      }
    }

    /** A file name and nothing else: no path, no control characters, at most 120 characters with its ending. */
    fun cleanName(given: String): String {
      val name = given.map { if (it < ' ' || it in "/\\:*?\"<>|\u007f") '_' else it }.joinToString("").trim().trimStart('.')
      if (name.isEmpty()) return "Qmember"
      if (name.length <= 120) return name
      val ending = name.substringAfterLast('.', "").take(10)
      return if (ending.isEmpty()) name.take(120) else name.take(119 - ending.length) + "." + ending
    }

    /** One type for all of them: `image/jpeg`, else `image/ *`, else anything. */
    fun commonType(types: List<String>): String {
      val plain = types.map { it.substringBefore(';').trim() }.distinct()
      if (plain.size == 1) return plain[0]
      val families = plain.map { it.substringBefore('/') }.distinct()
      return if (families.size == 1) families[0] + "/*" else "*/*"
    }

    fun intent(context: Context, files: List<File>, types: List<String>, asFile: Boolean): Intent {
      val uris = files.map { FileProvider.getUriForFile(context, "${context.packageName}.qmember.share", it) }
      val send = if (uris.size == 1) {
        Intent(Intent.ACTION_SEND).putExtra(Intent.EXTRA_STREAM, uris[0])
      } else {
        Intent(Intent.ACTION_SEND_MULTIPLE).putParcelableArrayListExtra(Intent.EXTRA_STREAM, ArrayList(uris))
      }
      send.type = if (asFile) PLAIN_FILE else commonType(types)
      // The permission to read travels with the clip, also to the preview in the share menu.
      send.clipData = ClipData.newUri(context.contentResolver, "Qmember", uris[0]).apply {
        for (u in uris.drop(1)) addItem(ClipData.Item(u))
      }
      send.addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
      return Intent.createChooser(send, null)
    }

    const val PLAIN_FILE = "application/octet-stream"
  }
}

/**
 * Serves the fetched originals to the app that was chosen. Under `file/` every type is "just a
 * file": messengers re-encode what they know to be a photo, and that loses its date and place.
 */
class ShareProvider : FileProvider() {
  override fun getType(uri: Uri): String? =
    if (uri.pathSegments.firstOrNull() == ShareOut.AS_FILE) ShareOut.PLAIN_FILE else super.getType(uri)
}
