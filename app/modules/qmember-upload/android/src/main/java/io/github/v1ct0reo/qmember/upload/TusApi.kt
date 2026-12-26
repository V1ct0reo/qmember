package io.github.v1ct0reo.qmember.upload

import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL
import java.util.Base64

/**
 * The few HTTP calls the upload module makes (api.md §3.3, §3.4): tus 1.0.0 creation, offset,
 * bytes and termination, and finalise. Plain HttpURLConnection, so the module has no HTTP
 * dependency and the JVM unit tests can run it against MockWebServer.
 *
 * It never logs: not the token, not a URL (it holds the host and the upload ID), not a slug.
 */
class TusApi(
  private val origin: String,
  private val token: String,
  private val userAgent: String,
  private val connectTimeoutMs: Int = 15_000,
  private val readTimeoutMs: Int = 60_000,
  /** api.md §3.4: at least 10 minutes for finalise. */
  private val finaliseTimeoutMs: Int = 11 * 60_000,
) {
  /** A non-2xx answer. `code` is the JSON error code when the server sent one. */
  class HttpError(val status: Int, val code: String?) : IOException("HTTP $status${code?.let { " $it" } ?: ""}")

  data class Created(val uploadUrl: String)
  data class Offset(val offset: Long, val length: Long?)
  data class Finalised(val status: Int, val memoryId: String?)

  private fun open(url: String, method: String, readTimeout: Int = readTimeoutMs): HttpURLConnection {
    val conn = URL(url).openConnection() as HttpURLConnection
    setMethod(conn, method)
    conn.connectTimeout = connectTimeoutMs
    conn.readTimeout = readTimeout
    conn.instanceFollowRedirects = false
    conn.useCaches = false
    conn.setRequestProperty("Authorization", "Bearer $token")
    conn.setRequestProperty("User-Agent", userAgent)
    return conn
  }

  /** The upload URL must be on the configured origin: the token is never sent anywhere else. */
  private fun checkSameOrigin(url: String) {
    val u = URL(url)
    val o = URL(origin)
    val port = { x: URL -> if (x.port == -1) x.defaultPort else x.port }
    if (u.protocol != o.protocol || !u.host.equals(o.host, ignoreCase = true) || port(u) != port(o)) {
      throw HttpError(0, "foreign_upload_url")
    }
  }

  private fun errorOf(conn: HttpURLConnection, status: Int): HttpError {
    val code = try {
      val body = conn.errorStream?.use { it.readBytes().toString(Charsets.UTF_8) } ?: ""
      JSONObject(body).optJSONObject("error")?.optString("code")?.takeIf { it.isNotEmpty() }
    } catch (_: Exception) {
      null
    }
    return HttpError(status, code)
  }

  /** POST /api/v1/uploads (tus creation). Returns the absolute upload URL. */
  fun create(length: Long, metadata: Map<String, String>): Created {
    val conn = open("$origin/api/v1/uploads", "POST")
    try {
      conn.setRequestProperty("Tus-Resumable", "1.0.0")
      conn.setRequestProperty("Upload-Length", length.toString())
      conn.setRequestProperty("Upload-Metadata", encodeMetadata(metadata))
      conn.doOutput = true
      conn.setFixedLengthStreamingMode(0)
      conn.outputStream.close()
      val status = conn.responseCode
      if (status != 201) throw errorOf(conn, status)
      val location = conn.getHeaderField("Location") ?: throw HttpError(status, "no_location")
      val absolute = URL(URL("$origin/api/v1/uploads"), location).toString()
      checkSameOrigin(absolute)
      return Created(absolute)
    } finally {
      conn.disconnect()
    }
  }

  /** HEAD on the upload: how many bytes the server has. */
  fun offset(uploadUrl: String): Offset {
    checkSameOrigin(uploadUrl)
    val conn = open(uploadUrl, "HEAD")
    try {
      conn.setRequestProperty("Tus-Resumable", "1.0.0")
      val status = conn.responseCode
      if (status !in 200..299) throw errorOf(conn, status)
      val offset = conn.getHeaderField("Upload-Offset")?.toLongOrNull() ?: throw HttpError(status, "no_offset")
      return Offset(offset, conn.getHeaderField("Upload-Length")?.toLongOrNull())
    } finally {
      conn.disconnect()
    }
  }

  /**
   * PATCH the bytes from `offset` to `offset + count` out of `body`, which must be positioned
   * at `offset`. `onProgress` gets the absolute offset sent so far. `cancelled` is polled
   * between buffers. Returns the server's new offset.
   */
  fun patch(
    uploadUrl: String,
    offset: Long,
    count: Long,
    body: InputStream,
    onProgress: (Long) -> Unit,
    cancelled: () -> Boolean,
  ): Long {
    checkSameOrigin(uploadUrl)
    val conn = open(uploadUrl, "PATCH")
    try {
      conn.setRequestProperty("Tus-Resumable", "1.0.0")
      conn.setRequestProperty("Upload-Offset", offset.toString())
      conn.setRequestProperty("Content-Type", "application/offset+octet-stream")
      conn.doOutput = true
      conn.setFixedLengthStreamingMode(count)
      val buffer = ByteArray(256 * 1024)
      var sent = 0L
      // A socket write has no timeout, and a vanished network can leave it blocked for a long
      // time. The watchdog closes the connection when the run is stopped or nothing has moved
      // for the read timeout; the blocked write then fails, and the engine resumes with HEAD.
      val lastMove = java.util.concurrent.atomic.AtomicLong(System.currentTimeMillis())
      val stoppedByWatchdog = java.util.concurrent.atomic.AtomicBoolean(false)
      val done = java.util.concurrent.atomic.AtomicBoolean(false)
      val watchdog = Thread {
        while (!done.get()) {
          try { Thread.sleep(500) } catch (_: InterruptedException) { break }
          if (done.get()) break
          if (cancelled() || System.currentTimeMillis() - lastMove.get() > readTimeoutMs) {
            stoppedByWatchdog.set(true)
            conn.disconnect()
            break
          }
        }
      }.apply { isDaemon = true; name = "qmember-upload-watchdog"; start() }
      try {
        conn.outputStream.use { out ->
          while (sent < count) {
            if (cancelled()) throw CancelledException()
            val want = minOf(buffer.size.toLong(), count - sent).toInt()
            val n = body.read(buffer, 0, want)
            if (n < 0) throw IOException("the file ended early")
            out.write(buffer, 0, n)
            sent += n
            lastMove.set(System.currentTimeMillis())
            onProgress(offset + sent)
          }
        }
      } catch (e: IOException) {
        if (stoppedByWatchdog.get() && cancelled()) throw CancelledException()
        throw e
      } finally {
        done.set(true)
        watchdog.interrupt()
      }
      val status = conn.responseCode
      if (status !in 200..299) throw errorOf(conn, status)
      return conn.getHeaderField("Upload-Offset")?.toLongOrNull() ?: (offset + count)
    } finally {
      conn.disconnect()
    }
  }

  /** DELETE on the upload (tus termination). 404/410 count as done. */
  fun terminate(uploadUrl: String) {
    checkSameOrigin(uploadUrl)
    val conn = open(uploadUrl, "DELETE")
    try {
      conn.setRequestProperty("Tus-Resumable", "1.0.0")
      val status = conn.responseCode
      if (status !in 200..299 && status != 404 && status != 410) throw errorOf(conn, status)
    } finally {
      conn.disconnect()
    }
  }

  /**
   * POST /api/v1/groups with our own ID (feature `album_ids`). 201: made; 200: it was there
   * already, so sending it again for every file of a share is fine.
   */
  fun createAlbum(id: String, title: String) {
    val conn = open("$origin/api/v1/groups", "POST")
    try {
      val bytes = JSONObject().put("id", id).put("title", title).toString().toByteArray(Charsets.UTF_8)
      conn.setRequestProperty("Content-Type", "application/json")
      conn.doOutput = true
      conn.setFixedLengthStreamingMode(bytes.size)
      conn.outputStream.use { it.write(bytes) }
      val status = conn.responseCode
      if (status != 200 && status != 201) throw errorOf(conn, status)
    } finally {
      conn.disconnect()
    }
  }

  /** POST /api/v1/memories. 200 and 201 both mean "the archive has these bytes". */
  fun finalise(uploadId: String, sha256: String, title: String?, note: String?, groups: List<String> = emptyList()): Finalised {
    val conn = open("$origin/api/v1/memories", "POST", finaliseTimeoutMs)
    try {
      val json = JSONObject()
      json.put("upload_id", uploadId)
      json.put("sha256", sha256)
      if (!title.isNullOrEmpty()) json.put("title", title)
      if (!note.isNullOrEmpty()) json.put("note", note)
      if (groups.isNotEmpty()) json.put("groups", JSONArray(groups))
      val bytes = json.toString().toByteArray(Charsets.UTF_8)
      conn.setRequestProperty("Content-Type", "application/json")
      conn.doOutput = true
      conn.setFixedLengthStreamingMode(bytes.size)
      conn.outputStream.use { it.write(bytes) }
      val status = conn.responseCode
      if (status != 200 && status != 201) throw errorOf(conn, status)
      val body = conn.inputStream.use { it.readBytes().toString(Charsets.UTF_8) }
      val id = try {
        JSONObject(body).optJSONObject("memory")?.optString("id")?.takeIf { it.isNotEmpty() }
      } catch (_: Exception) {
        null
      }
      return Finalised(status, id)
    } finally {
      conn.disconnect()
    }
  }

  class CancelledException : IOException("cancelled")

  companion object {
    /**
     * Android's HttpURLConnection accepts PATCH. The desktop JVM's (the unit tests) refuses
     * it, so there the field is set directly (the tests run with java.net opened). The server
     * strips X-HTTP-Method-Override, so a real PATCH it must be.
     */
    internal fun setMethod(conn: HttpURLConnection, method: String) {
      try {
        conn.requestMethod = method
      } catch (e: java.net.ProtocolException) {
        val field = HttpURLConnection::class.java.getDeclaredField("method")
        field.isAccessible = true
        field.set(conn, method)
      }
    }

    /** tus `Upload-Metadata`: `key base64(value)` pairs, standard base64 with padding. */
    fun encodeMetadata(metadata: Map<String, String>): String =
      metadata.entries.joinToString(",") { (k, v) ->
        k + " " + Base64.getEncoder().encodeToString(v.toByteArray(Charsets.UTF_8))
      }

    /** The opaque upload ID: the last path segment of the upload URL (api.md §3.3). */
    fun uploadIdOf(uploadUrl: String): String = URL(uploadUrl).path.trimEnd('/').substringAfterLast('/')
  }
}
