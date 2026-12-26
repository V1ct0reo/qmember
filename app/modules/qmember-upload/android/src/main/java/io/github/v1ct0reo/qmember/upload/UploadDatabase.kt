package io.github.v1ct0reo.qmember.upload

import android.content.ContentValues
import android.content.Context
import android.database.Cursor
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper

/**
 * The module's own small queue database (ADR 0021): one row per item, in the app's private
 * storage, outside the JS runtime. Holds the upload URL, hash, title and note, so finalise can
 * run while JS isn't running. No token: that lives in ConfigStore.
 */
class UploadDatabase private constructor(context: Context) :
  SQLiteOpenHelper(context.applicationContext, "qmember-upload.db", null, 3), UploadStore {

  override fun onCreate(db: SQLiteDatabase) {
    db.execSQL(
      """
      CREATE TABLE uploads (
        id TEXT PRIMARY KEY,
        file_uri TEXT NOT NULL,
        filename TEXT,
        recorded_at TEXT,
        recorded_at_precision TEXT NOT NULL,
        title TEXT,
        note TEXT,
        allow_metered INTEGER NOT NULL,
        state TEXT NOT NULL,
        waiting_reason TEXT,
        failed_reason TEXT,
        bytes_sent INTEGER NOT NULL,
        bytes_total INTEGER NOT NULL,
        sha256 TEXT,
        upload_url TEXT,
        memory_id TEXT,
        hash_mismatches INTEGER NOT NULL,
        created_at TEXT NOT NULL,
        updated_at TEXT NOT NULL,
        album_ids TEXT NOT NULL DEFAULT '',
        new_album_id TEXT,
        new_album_title TEXT
      )
      """.trimIndent(),
    )
  }

  override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) {
    // Migrates forward, never drops the queue.
    if (oldVersion < 2) db.execSQL("ALTER TABLE uploads ADD COLUMN album_ids TEXT NOT NULL DEFAULT ''")
    if (oldVersion < 3) {
      db.execSQL("ALTER TABLE uploads ADD COLUMN new_album_id TEXT")
      db.execSQL("ALTER TABLE uploads ADD COLUMN new_album_title TEXT")
    }
  }

  private fun values(item: UploadItem) = ContentValues().apply {
    put("id", item.id)
    put("file_uri", item.fileUri)
    put("filename", item.filename)
    put("recorded_at", item.recordedAt)
    put("recorded_at_precision", item.recordedAtPrecision)
    put("title", item.title)
    put("note", item.note)
    put("allow_metered", if (item.allowMetered) 1 else 0)
    put("state", item.state)
    put("waiting_reason", item.waitingReason)
    put("failed_reason", item.failedReason)
    put("bytes_sent", item.bytesSent)
    put("bytes_total", item.bytesTotal)
    put("sha256", item.sha256)
    put("upload_url", item.uploadUrl)
    put("memory_id", item.memoryId)
    put("hash_mismatches", item.hashMismatches)
    put("created_at", item.createdAt)
    put("updated_at", item.updatedAt)
    // ULIDs hold no space.
    put("album_ids", item.groups.joinToString(" "))
    put("new_album_id", item.newAlbum?.id)
    put("new_album_title", item.newAlbum?.title)
  }

  private fun Cursor.str(name: String): String? = getColumnIndexOrThrow(name).let { if (isNull(it)) null else getString(it) }
  private fun Cursor.long(name: String): Long = getLong(getColumnIndexOrThrow(name))

  private fun read(c: Cursor) = UploadItem(
    id = c.str("id")!!,
    fileUri = c.str("file_uri")!!,
    filename = c.str("filename"),
    recordedAt = c.str("recorded_at"),
    recordedAtPrecision = c.str("recorded_at_precision")!!,
    title = c.str("title"),
    note = c.str("note"),
    allowMetered = c.long("allow_metered") != 0L,
    state = c.str("state")!!,
    waitingReason = c.str("waiting_reason"),
    failedReason = c.str("failed_reason"),
    bytesSent = c.long("bytes_sent"),
    bytesTotal = c.long("bytes_total"),
    sha256 = c.str("sha256"),
    uploadUrl = c.str("upload_url"),
    memoryId = c.str("memory_id"),
    hashMismatches = c.long("hash_mismatches").toInt(),
    createdAt = c.str("created_at")!!,
    updatedAt = c.str("updated_at")!!,
    groups = c.str("album_ids").orEmpty().split(' ').filter { it.isNotEmpty() },
    newAlbum = c.str("new_album_id")?.let { NewAlbum(it, c.str("new_album_title").orEmpty()) },
  )

  @Synchronized
  override fun all(): List<UploadItem> =
    readableDatabase.query("uploads", null, null, null, null, null, "created_at, id").use { c ->
      val list = ArrayList<UploadItem>()
      while (c.moveToNext()) list += read(c)
      list
    }

  @Synchronized
  override fun get(id: String): UploadItem? =
    readableDatabase.query("uploads", null, "id = ?", arrayOf(id), null, null, null).use { c ->
      if (c.moveToFirst()) read(c) else null
    }

  @Synchronized
  override fun insert(item: UploadItem) {
    writableDatabase.insertOrThrow("uploads", null, values(item))
  }

  /**
   * Writes the engine's view of an item, except that a cancellation the user made meanwhile
   * wins: the engine never overwrites `cancelled`. Nor does it overwrite the words: only
   * setText changes them.
   */
  @Synchronized
  override fun update(item: UploadItem): UploadItem {
    val current = get(item.id) ?: return item
    if (current.state == UploadItem.CANCELLED && item.state != UploadItem.CANCELLED) return current
    val stored = item.copy(updatedAt = Time.now(), title = current.title, note = current.note)
    writableDatabase.update("uploads", values(stored), "id = ?", arrayOf(item.id))
    return stored
  }

  @Synchronized
  override fun setText(id: String, title: String?, note: String?): UploadItem? {
    val values = ContentValues().apply {
      put("title", title)
      put("note", note)
    }
    writableDatabase.update("uploads", values, "id = ?", arrayOf(id))
    return get(id)
  }

  @Synchronized
  override fun delete(id: String) {
    writableDatabase.delete("uploads", "id = ?", arrayOf(id))
  }

  companion object {
    @Volatile private var instance: UploadDatabase? = null

    fun get(context: Context): UploadDatabase =
      instance ?: synchronized(this) { instance ?: UploadDatabase(context).also { instance = it } }
  }
}
