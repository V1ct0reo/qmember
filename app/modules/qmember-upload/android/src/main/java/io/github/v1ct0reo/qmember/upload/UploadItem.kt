package io.github.v1ct0reo.qmember.upload

/**
 * One queue item. States and reasons mirror `UploadState`, `WaitingReason` and `FailedReason`
 * in QmemberUpload.types.ts; the strings are the wire values.
 */
data class UploadItem(
  val id: String,
  val fileUri: String,
  val filename: String?,
  val recordedAt: String?,
  val recordedAtPrecision: String,
  val title: String?,
  val note: String?,
  val allowMetered: Boolean,
  val state: String,
  val waitingReason: String?,
  val failedReason: String?,
  val bytesSent: Long,
  val bytesTotal: Long,
  val sha256: String?,
  /** The tus upload URL on the configured server; null until created. */
  val uploadUrl: String?,
  val memoryId: String?,
  /** How many fresh uploads a hash mismatch has caused (api.md §5: one, then fail). */
  val hashMismatches: Int,
  val createdAt: String,
  val updatedAt: String,
  /** Albums finalise puts the memory into (api.md §3.4 `groups`). */
  val groups: List<String> = emptyList(),
  /** An album that may not exist yet: created with this ID before finalise (api.md §3.10 `id`). */
  val newAlbum: NewAlbum? = null,
) {
  val isTerminal: Boolean get() = state == UPLOADED || state == FAILED || state == CANCELLED

  companion object {
    const val HASHING = "hashing"
    const val WAITING = "waiting"
    const val UPLOADING = "uploading"
    const val FINALISING = "finalising"
    const val UPLOADED = "uploaded"
    const val FAILED = "failed"
    const val CANCELLED = "cancelled"

    const val W_UNMETERED = "unmetered_network"
    const val W_UNREACHABLE = "server_unreachable"
    const val W_OUT_OF_SPACE = "server_out_of_space"
    const val W_BUSY = "server_busy"
    const val W_NOT_PAIRED = "not_paired"

    const val F_UNSUPPORTED = "unsupported_media"
    const val F_TOO_LARGE = "too_large"
    const val F_HASH = "hash_mismatch"
    const val F_FILE = "file_unavailable"
    const val F_REJECTED = "rejected"
  }
}

/** An album made on the phone, maybe while the server was out of reach (ADR 0026 §7). */
data class NewAlbum(val id: String, val title: String)

/** The queue's storage. SQLite on the phone (UploadDatabase), a map in the unit tests. */
interface UploadStore {
  fun all(): List<UploadItem>
  fun get(id: String): UploadItem?
  fun insert(item: UploadItem)
  /** Replaces the item with the same id; sets `updatedAt`. Returns the stored item. */
  fun update(item: UploadItem): UploadItem
  /**
   * Changes only the words of an item, at any time: an engine that holds an older copy of the
   * item never writes them back.
   */
  fun setText(id: String, title: String?, note: String?): UploadItem?
  fun delete(id: String)
}
