package io.github.v1ct0reo.qmember.upload

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Parcelable
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.util.UUID

/**
 * Files other apps share into Qmember (ADR 0026 §7).
 *
 * Android lets us read a shared file only while the screen that received it lives, unless the
 * other app offers a lasting permission, which few do. The upload runs later, maybe after a
 * restart, so without a lasting permission the file is copied into the app's own storage. The
 * copy goes when the upload is in, was cancelled, or nobody wants it.
 */
object SharedIn {
  /** One go, like the pickers. */
  const val AT_ONCE = 100

  /** Free space that stays free after copying. */
  private const val RESERVE_BYTES = 200L * 1024 * 1024

  class NoSpaceException : IOException("not enough free space")

  fun isShare(intent: Intent?): Boolean =
    (intent?.action == Intent.ACTION_SEND || intent?.action == Intent.ACTION_SEND_MULTIPLE) &&
      // Reopened from the list of recent apps: that share was dealt with.
      (intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY) == 0

  /** What was shared: the files, or the words when there is no file. And how many files are left out: not to be read by us, or beyond AT_ONCE. */
  data class Content(val uris: List<Uri>, val refused: Int, val tooMany: Int, val text: String?, val subject: String?)

  fun contentOf(intent: Intent, packageName: String): Content {
    val streams: List<Uri> = if (intent.action == Intent.ACTION_SEND_MULTIPLE) extras(intent) else listOfNotNull(extra(intent))
    val all = streams.distinct()
    val uris = all.filter { acceptable(it.scheme, it.authority, packageName) }
    val text = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()?.trim()?.takeIf { it.isNotEmpty() }
    return Content(uris.take(AT_ONCE), all.size - uris.size, maxOf(0, uris.size - AT_ONCE), text, intent.getStringExtra(Intent.EXTRA_SUBJECT)?.trim()?.takeIf { it.isNotEmpty() })
  }

  /**
   * Only what a content provider of another app offers. Another app could otherwise name a file
   * that only Qmember can read (its own storage, its own provider) and have it uploaded.
   */
  fun acceptable(scheme: String?, authority: String?, packageName: String): Boolean {
    if (scheme?.lowercase() != "content" || authority.isNullOrEmpty()) return false
    // "user@authority" names another profile's provider.
    val name = authority.substringAfterLast('@').lowercase()
    val own = packageName.lowercase()
    return name != own && !name.startsWith("$own.")
  }

  private fun folder(context: Context) = File(context.filesDir, "shared-in")

  /** A URI that is still readable after a restart: the given one, or that of our own copy. */
  fun keep(context: Context, uri: Uri, size: Long?, stopped: () -> Boolean): Uri {
    try {
      context.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
      return uri
    } catch (_: Exception) {
      // The usual case: the permission doesn't last.
    }
    val dir = folder(context).apply { mkdirs() }
    if (size != null && dir.usableSpace < size + RESERVE_BYTES) throw NoSpaceException()
    val file = File(dir, UUID.randomUUID().toString())
    try {
      val input = context.contentResolver.openInputStream(uri) ?: throw IOException("nothing to read")
      input.use { from ->
        FileOutputStream(file).use { to ->
          copy(from, to, { dir.usableSpace }, stopped)
          to.fd.sync()
        }
      }
    } catch (e: Exception) {
      file.delete()
      if (dir.usableSpace < RESERVE_BYTES) throw NoSpaceException()
      throw e
    }
    return Uri.fromFile(file)
  }

  /** The size another app gives may be wrong or missing, so the free space is looked at on the way too. */
  fun copy(from: InputStream, to: OutputStream, free: () -> Long, stopped: () -> Boolean) {
    val buffer = ByteArray(256 * 1024)
    var sinceLook = 0L
    while (true) {
      if (stopped()) throw IOException("not wanted any more")
      val n = from.read(buffer)
      if (n < 0) return
      to.write(buffer, 0, n)
      sinceLook += n
      if (sinceLook >= 16L * 1024 * 1024) {
        sinceLook = 0
        if (free() < RESERVE_BYTES) throw NoSpaceException()
      }
    }
  }

  /** Shared words become a text file of their own. */
  fun keepText(context: Context, text: String): Uri {
    val dir = folder(context).apply { mkdirs() }
    val file = File(dir, UUID.randomUUID().toString())
    FileOutputStream(file).use {
      it.write(text.toByteArray(Charsets.UTF_8))
      it.fd.sync()
    }
    return Uri.fromFile(file)
  }

  /** Deletes our copy. Anything that isn't one is left alone. */
  fun release(context: Context, uri: String) {
    copyOf(folder(context), uri)?.delete()
  }

  /** The file behind `uri` if it lies directly in `dir`, else null. */
  fun copyOf(dir: File, uri: String): File? {
    if (!uri.startsWith("file:")) return null
    val path = try {
      java.net.URI(uri).path
    } catch (_: Exception) {
      return null
    } ?: return null
    val file = File(path).canonicalFile
    return file.takeIf { it.parentFile == dir.canonicalFile }
  }

  /** At start: copies that no unfinished upload needs (a share that was never answered, a crash). */
  fun sweep(context: Context, needed: Set<String>, olderThanMs: Long = System.currentTimeMillis() - 60 * 60 * 1000) {
    val keep = needed.mapNotNull { copyOf(folder(context), it)?.name }.toSet()
    folder(context).listFiles()?.forEach { if (it.name !in keep && it.lastModified() < olderThanMs) it.delete() }
  }

  @Suppress("DEPRECATION")
  private fun extra(intent: Intent): Uri? =
    if (Build.VERSION.SDK_INT >= 33) intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
    else intent.getParcelableExtra<Parcelable>(Intent.EXTRA_STREAM) as? Uri

  @Suppress("DEPRECATION")
  private fun extras(intent: Intent): List<Uri> =
    (if (Build.VERSION.SDK_INT >= 33) intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
    else intent.getParcelableArrayListExtra<Parcelable>(Intent.EXTRA_STREAM)?.filterIsInstance<Uri>()).orEmpty().filterNotNull()
}
