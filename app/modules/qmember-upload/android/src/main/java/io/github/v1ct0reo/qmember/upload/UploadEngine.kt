package io.github.v1ct0reo.qmember.upload

import java.io.FileNotFoundException
import java.io.IOException
import java.io.InputStream
import java.security.MessageDigest

/** Read access to the files in the queue (content:// URIs on the phone, plain files in tests). */
interface FileSource {
  /** Opens the file positioned at `offset`. Throws FileNotFoundException or SecurityException when it is gone. */
  fun open(uri: String, offset: Long): InputStream
}

/** Where to upload. `null` in the engine means "not paired". */
data class ServerConfig(val origin: String, val token: String, val userAgent: String)

/**
 * Runs the queue (api.md §5, "The app sees / It does"). One call works through every item
 * that isn't finished and says what the scheduler should do next. Everything it learns is
 * written to the store first, so a killed process resumes where it stopped: the upload URL
 * survives, and the server's offset is asked again with HEAD.
 */
class UploadEngine(
  private val store: UploadStore,
  private val files: FileSource,
  private val isMetered: () -> Boolean,
  private val apiFor: (ServerConfig) -> TusApi = { TusApi(it.origin, it.token, it.userAgent) },
  private val sleep: (Long) -> Unit = { Thread.sleep(it) },
  private val nowMs: () -> Long = { System.currentTimeMillis() },
) {
  enum class Result {
    /** Nothing left to do. */
    IDLE,
    /** Some items wait for an unmetered network; run again when there is one. */
    WAIT_UNMETERED,
    /** The server was unreachable, busy or full; run again later with backoff. */
    RETRY,
    /** 401, or no pairing: wait until JS configures the module again. */
    UNAUTHORIZED,
    /** The system stopped the run; run again later. */
    STOPPED,
  }

  private enum class Outcome { DONE, WAIT_NETWORK, RETRY, UNAUTH, STOPPED }

  /** Items that aren't finished, oldest first. */
  fun pending(): List<UploadItem> = store.all().filter { !it.isTerminal }.sortedBy { it.createdAt }

  fun run(config: ServerConfig?, stopped: () -> Boolean, onChange: (UploadItem) -> Unit): Result {
    var waitNetwork = false
    var retry = false
    // Re-read the queue after each item: JS may have added or cancelled items meanwhile.
    val seen = HashSet<String>()
    while (true) {
      val item = pending().firstOrNull { it.id !in seen } ?: break
      seen += item.id
      if (stopped()) return Result.STOPPED
      if (config == null) {
        markNotPaired(onChange)
        return Result.UNAUTHORIZED
      }
      when (process(item, config, stopped, onChange)) {
        Outcome.DONE -> {}
        Outcome.WAIT_NETWORK -> waitNetwork = true
        Outcome.RETRY -> retry = true
        Outcome.UNAUTH -> {
          markNotPaired(onChange)
          return Result.UNAUTHORIZED
        }
        Outcome.STOPPED -> {
          // Show it as queued, with its progress, until the next run picks it up.
          store.get(item.id)?.takeIf { !it.isTerminal }?.let {
            onChange(store.update(it.copy(state = UploadItem.WAITING, waitingReason = null)))
          }
          return Result.STOPPED
        }
      }
    }
    return when {
      retry -> Result.RETRY
      waitNetwork -> Result.WAIT_UNMETERED
      else -> Result.IDLE
    }
  }

  private fun markNotPaired(onChange: (UploadItem) -> Unit) {
    for (item in pending()) {
      onChange(store.update(item.copy(state = UploadItem.WAITING, waitingReason = UploadItem.W_NOT_PAIRED)))
    }
  }

  private fun save(item: UploadItem, onChange: (UploadItem) -> Unit): UploadItem {
    val stored = store.update(item)
    onChange(stored)
    return stored
  }

  private fun fail(item: UploadItem, reason: String, onChange: (UploadItem) -> Unit): Outcome {
    save(item.copy(state = UploadItem.FAILED, failedReason = reason, waitingReason = null, uploadUrl = null), onChange)
    return Outcome.DONE
  }

  private fun waitFor(item: UploadItem, reason: String, onChange: (UploadItem) -> Unit): UploadItem =
    save(item.copy(state = UploadItem.WAITING, waitingReason = reason), onChange)

  /** True when the user cancelled this item since it was read. */
  private fun cancelledByUser(id: String): Boolean = store.get(id)?.state == UploadItem.CANCELLED

  /** SHA-256 and size of the whole file, read once (ADR 0008). */
  private fun hash(uri: String, stopped: () -> Boolean): Pair<String, Long> {
    val digest = MessageDigest.getInstance("SHA-256")
    var size = 0L
    files.open(uri, 0).use { input ->
      val buffer = ByteArray(256 * 1024)
      while (true) {
        if (stopped()) throw TusApi.CancelledException()
        val n = input.read(buffer)
        if (n < 0) break
        digest.update(buffer, 0, n)
        size += n
      }
    }
    return digest.digest().joinToString("") { "%02x".format(it) } to size
  }

  private fun process(
    start: UploadItem,
    config: ServerConfig,
    stopped: () -> Boolean,
    onChange: (UploadItem) -> Unit,
  ): Outcome {
    var item = start
    val halt = { stopped() || cancelledByUser(item.id) }

    if (item.sha256 == null) {
      item = save(item.copy(state = UploadItem.HASHING, waitingReason = null, bytesSent = 0), onChange)
      try {
        val (sha, size) = hash(item.fileUri, halt)
        if (cancelledByUser(item.id)) return Outcome.DONE
        if (size == 0L) return fail(item, UploadItem.F_REJECTED, onChange)
        item = save(item.copy(sha256 = sha, bytesTotal = size, state = UploadItem.WAITING), onChange)
      } catch (_: TusApi.CancelledException) {
        return if (cancelledByUser(item.id)) Outcome.DONE else Outcome.STOPPED
      } catch (_: FileNotFoundException) {
        return fail(item, UploadItem.F_FILE, onChange)
      } catch (_: SecurityException) {
        return fail(item, UploadItem.F_FILE, onChange)
      } catch (_: IOException) {
        return fail(item, UploadItem.F_FILE, onChange)
      }
    }

    if (!item.allowMetered && isMetered()) {
      waitFor(item, UploadItem.W_UNMETERED, onChange)
      return Outcome.WAIT_NETWORK
    }

    val api = apiFor(config)
    var networkFailures = 0
    var restarts = 0
    var conflicts = 0
    val sha = item.sha256!!

    while (true) {
      if (cancelledByUser(item.id)) return Outcome.DONE
      if (stopped()) return Outcome.STOPPED
      try {
        if (item.uploadUrl == null) {
          val metadata = linkedMapOf("sha256" to sha)
          if (item.recordedAtPrecision != "unknown" && item.recordedAt != null) metadata["recorded_at"] = item.recordedAt!!
          metadata["recorded_at_precision"] = item.recordedAtPrecision
          item.filename?.takeIf { it.isNotEmpty() }?.let { metadata["filename"] = it }
          val created = api.create(item.bytesTotal, metadata)
          item = save(item.copy(uploadUrl = created.uploadUrl, state = UploadItem.UPLOADING, waitingReason = null, bytesSent = 0), onChange)
        }
        val url = item.uploadUrl!!
        val offset = api.offset(url).offset
        if (offset < item.bytesTotal) {
          item = save(item.copy(state = UploadItem.UPLOADING, waitingReason = null, bytesSent = offset), onChange)
          var lastSave = nowMs()
          var lastCheck = nowMs()
          var userCancelled = false
          val newOffset = files.open(item.fileUri, offset).use { input ->
            api.patch(url, offset, item.bytesTotal - offset, input, { sent ->
              val now = nowMs()
              if (now - lastSave >= 500) {
                lastSave = now
                item = save(item.copy(bytesSent = sent), onChange)
              }
            }, {
              val now = nowMs()
              if (now - lastCheck >= 500) {
                lastCheck = now
                userCancelled = cancelledByUser(item.id)
              }
              userCancelled || stopped()
            })
          }
          item = save(item.copy(bytesSent = newOffset), onChange)
          networkFailures = 0
          continue // HEAD again: the server's offset is the truth.
        }
        item = save(item.copy(state = UploadItem.FINALISING, waitingReason = null, bytesSent = item.bytesTotal), onChange)
        // The words as they are now: they may have been written while the bytes were on their way.
        val words = store.get(item.id) ?: item
        val album = item.newAlbum
        if (album != null) {
          try {
            api.createAlbum(album.id, album.title)
          } catch (e: TusApi.HttpError) {
            // Not paired, busy or in trouble: like any failed request, tried again later. Any
            // other answer means the server will never take this album. The memory counts more:
            // it goes in, and finalise ignores an album the server doesn't know.
            if (e.status == 401 || e.status == 429 || e.status >= 500) throw e
          }
        }
        val done = api.finalise(TusApi.uploadIdOf(url), sha, words.title, words.note, item.groups + listOfNotNull(album?.id))
        save(item.copy(state = UploadItem.UPLOADED, memoryId = done.memoryId, uploadUrl = null, waitingReason = null), onChange)
        return Outcome.DONE
      } catch (_: TusApi.CancelledException) {
        return if (cancelledByUser(item.id)) Outcome.DONE else Outcome.STOPPED
      } catch (e: TusApi.HttpError) {
        when {
          e.status == 401 -> return Outcome.UNAUTH
          e.status == 404 || e.status == 410 || e.code == "foreign_upload_url" -> {
            // The upload is gone (expired, cancelled, finalised, another device's): start a
            // new one. If the memory exists after all, finalise answers 200 (api.md §5).
            if (++restarts > 3) {
              waitFor(item, UploadItem.W_BUSY, onChange)
              return Outcome.RETRY
            }
            item = save(item.copy(uploadUrl = null, bytesSent = 0), onChange)
          }
          e.status == 409 -> {
            // Offset mismatch or upload_incomplete: HEAD, resume, finalise again.
            if (++conflicts > 5) {
              waitFor(item, UploadItem.W_BUSY, onChange)
              return Outcome.RETRY
            }
          }
          e.status == 413 -> return fail(item, UploadItem.F_TOO_LARGE, onChange)
          e.status == 422 && e.code == "hash_mismatch" -> {
            if (item.hashMismatches >= 1) return fail(item, UploadItem.F_HASH, onChange)
            // One fresh upload, hashing the file again in case it changed.
            item = save(item.copy(hashMismatches = item.hashMismatches + 1, sha256 = null, uploadUrl = null, bytesSent = 0), onChange)
            return process(item, config, stopped, onChange)
          }
          e.status == 422 -> return fail(item, UploadItem.F_UNSUPPORTED, onChange)
          e.status == 400 || e.status == 403 -> return fail(item, UploadItem.F_REJECTED, onChange)
          e.status == 507 -> {
            waitFor(item, UploadItem.W_OUT_OF_SPACE, onChange)
            return Outcome.RETRY
          }
          else -> {
            // 429, 5xx, anything unexpected: queued, retried with backoff.
            waitFor(item, UploadItem.W_BUSY, onChange)
            return Outcome.RETRY
          }
        }
      } catch (_: FileNotFoundException) {
        return fail(item, UploadItem.F_FILE, onChange)
      } catch (_: SecurityException) {
        return fail(item, UploadItem.F_FILE, onChange)
      } catch (_: IOException) {
        // A dropped connection or a timeout. Retry a few times now, then leave it queued.
        if (++networkFailures > 3) {
          waitFor(item, UploadItem.W_UNREACHABLE, onChange)
          return Outcome.RETRY
        }
        sleep(2_000L * networkFailures)
      }
    }
  }
}
