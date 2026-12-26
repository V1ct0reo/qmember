package io.github.v1ct0reo.qmember.upload

import android.app.Activity
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.media.ExifInterface
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.os.Build
import android.os.ext.SdkExtensions
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.view.HapticFeedbackConstants
import expo.modules.kotlin.Promise
import expo.modules.kotlin.exception.CodedException
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import expo.modules.kotlin.records.Field
import expo.modules.kotlin.records.Record
import java.io.File
import java.io.IOException
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import java.util.UUID
import java.util.concurrent.atomic.AtomicBoolean

/**
 * The native upload module (ADR 0021). The TypeScript interface is
 * `modules/qmember-upload/src/QmemberUpload.types.ts`.
 *
 * - Pickers: the Photo Picker (videos, photos) or the Storage Access Framework (audio,
 *   documents), with a persistable read permission; no storage permission and no copy into
 *   the cache.
 * - Recording: video and photos through the phone's own camera app, straight into the shared
 *   Movies or Pictures folder; audio is recorded by expo-audio in JS and moved here into the Music folder, so
 *   the local copy outlives the app's cache.
 * - The queue: UploadDatabase; the transfer: UploadEngine, run by UploadJobService (Android
 *   14+) or UploadWorker (Android 10 to 13).
 * - Sharing: takes what other apps share (SharedIn) and hands originals to them (ShareOut).
 * - Never logs a token, slug, pairing code or hostname.
 */
class QmemberUploadModule : Module() {
  private var pending: Pair<Int, Promise>? = null
  private var pendingMany = false
  private var recordingUri: Uri? = null
  private var recordingStartedMs: Long = 0
  @Volatile private var incoming: Intent? = null
  @Volatile private var sharing: AtomicBoolean? = null

  private val context: Context
    get() = appContext.reactContext ?: throw CodedException("ERR_NO_CONTEXT", "No Android context", null)

  override fun definition() = ModuleDefinition {
    Name("QmemberUpload")

    Events(EVENT_SHARED, EVENT_SHARE_PROGRESS)

    // Shared into the running app. JS then asks for it with takeShared().
    OnNewIntent { intent ->
      if (SharedIn.isShare(intent)) {
        incoming = intent
        sendEvent(EVENT_SHARED, emptyMap<String, Any?>())
      }
    }

    OnCreate {
      // A queue left over from a killed process continues as soon as the app is opened.
      appContext.reactContext?.let { ctx ->
        Thread {
          UploadRunner.kick(ctx)
          SharedIn.sweep(ctx, UploadDatabase.get(ctx).all().filter { it.state != UploadItem.UPLOADED && it.state != UploadItem.CANCELLED }.map { it.fileUri }.toSet())
          ShareOut(ShareOut.root(ctx)).sweep()
        }.start()
      }
    }

    AsyncFunction("configure") { config: UploadServerConfig?, promise: Promise ->
      val ctx = context
      val store = ConfigStore(ctx)
      val previous = store.load()
      val next = config?.let { ServerConfig(it.serverOrigin.trimEnd('/'), it.deviceToken, it.userAgent) }
      if (next != null && !Origins.allowed(next.origin)) {
        // Never upload there; the queue pauses as "not paired" until a usable configuration.
        store.save(null)
        return@AsyncFunction promise.reject(
          CodedException("ERR_CLEARTEXT_PUBLIC_HOST", "Plain http:// only to a private host (ADR 0023 §7)", null),
        )
      }
      store.save(next)
      if (previous?.origin != next?.origin) {
        // Upload URLs belong to the old server: start those uploads afresh on the new one.
        val db = UploadDatabase.get(ctx)
        for (item in db.all().filter { !it.isTerminal && it.uploadUrl != null }) {
          db.update(item.copy(uploadUrl = null, bytesSent = 0))
        }
      }
      if (next != null) {
        val db = UploadDatabase.get(ctx)
        for (item in db.all().filter { !it.isTerminal && it.waitingReason == UploadItem.W_NOT_PAIRED }) {
          db.update(item.copy(waitingReason = null))
        }
        UploadRunner.kick(ctx)
      }
      promise.resolve(null)
    }

    AsyncFunction("pickFile") { kind: String, promise: Promise ->
      pick(kind, 1, promise)
    }

    // Up to `max` pictures and videos (or files) at once, in the system's own picker.
    AsyncFunction("pickFiles") { kind: String, max: Int, promise: Promise -> pick(kind, max.coerceIn(2, 100), promise) }

    AsyncFunction("printHtml") { request: PrintHtmlRequest, promise: Promise ->
      val activity = appContext.currentActivity ?: return@AsyncFunction promise.reject(CodedException("ERR_NO_ACTIVITY", "No activity", null))
      activity.runOnUiThread { HtmlPrinter.print(activity, request, promise) }
    }

    // How many density-independent pixels make a real millimetre on this screen (labels in real size).
    AsyncFunction("pointsPerMm") { promise: Promise ->
      val m = context.resources.displayMetrics
      promise.resolve((m.xdpi / 25.4f / m.density).toDouble())
    }

    // The short buzz that says a hold was taken. Through the view, so it needs no VIBRATE
    // permission and follows the phone's own setting.
    AsyncFunction("holdFeedback") { promise: Promise ->
      val activity = appContext.currentActivity
      activity?.runOnUiThread { activity.window.decorView.performHapticFeedback(HapticFeedbackConstants.LONG_PRESS) }
      promise.resolve(null)
    }

    AsyncFunction("setUploadText") { id: String, title: String?, note: String?, promise: Promise ->
      promise.resolve(UploadDatabase.get(context).setText(id, title?.take(200), note?.take(4000))?.let { status(it) })
    }

    AsyncFunction("recordVideo") { promise: Promise -> capture(promise, photo = false) }

    AsyncFunction("takePhoto") { promise: Promise -> capture(promise, photo = true) }

    AsyncFunction("importRecording") { fileUri: String, recordedAt: String?, promise: Promise ->
      // An expo-audio recording in the app's cache: move it into the shared Music folder.
      val ctx = context
      val source = File(Uri.parse(fileUri).path ?: return@AsyncFunction promise.reject(CodedException("ERR_FILE", "Not a file URI", null)))
      if (!source.isFile) return@AsyncFunction promise.reject(CodedException("ERR_FILE", "The recording is missing", null))
      val name = "Qmember_" + SimpleDateFormat("yyyyMMdd_HHmmss", Locale.ROOT).format(Date(source.lastModified())) + ".m4a"
      val values = ContentValues().apply {
        put(MediaStore.MediaColumns.DISPLAY_NAME, name)
        put(MediaStore.MediaColumns.MIME_TYPE, "audio/mp4")
        put(MediaStore.MediaColumns.RELATIVE_PATH, if (Build.VERSION.SDK_INT >= 31) "Recordings/Qmember" else "Music/Qmember")
        put(MediaStore.MediaColumns.IS_PENDING, 1)
      }
      val resolver = ctx.contentResolver
      val uri = resolver.insert(MediaStore.Audio.Media.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY), values)
        ?: return@AsyncFunction promise.reject(CodedException("ERR_STORAGE", "Could not create the audio file", null))
      try {
        resolver.openOutputStream(uri)!!.use { out -> source.inputStream().use { it.copyTo(out, 256 * 1024) } }
        resolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
        source.delete()
      } catch (e: Exception) {
        resolver.delete(uri, null, null)
        return@AsyncFunction promise.reject(CodedException("ERR_STORAGE", "Could not save the recording", e))
      }
      promise.resolve(describe(ctx, uri, recordedAt))
    }

    AsyncFunction("enqueueUpload") { request: EnqueueUploadRequest, promise: Promise ->
      val ctx = context
      val now = Time.now()
      val item = UploadItem(
        id = UUID.randomUUID().toString(),
        fileUri = request.fileUri,
        filename = request.filename?.takeIf { it.isNotEmpty() },
        recordedAt = if (request.recordedAtPrecision == "unknown") null else request.recordedAt,
        recordedAtPrecision = request.recordedAtPrecision,
        title = request.title?.take(200),
        note = request.note?.take(4000),
        allowMetered = request.allowMetered,
        state = UploadItem.WAITING,
        waitingReason = null,
        failedReason = null,
        bytesSent = 0,
        bytesTotal = 0,
        sha256 = null,
        uploadUrl = null,
        memoryId = null,
        hashMismatches = 0,
        createdAt = now,
        updatedAt = now,
        groups = request.groups.take(20),
        newAlbum = request.newAlbum?.takeIf { it.id.isNotEmpty() && it.title.isNotBlank() }?.let { NewAlbum(it.id, it.title.trim().take(200)) },
      )
      UploadDatabase.get(ctx).insert(item)
      UploadRunner.kick(ctx)
      promise.resolve(status(item))
    }

    AsyncFunction("getUploadStatus") { id: String, promise: Promise ->
      promise.resolve(UploadDatabase.get(context).get(id)?.let { status(it) })
    }

    AsyncFunction("listUploads") { promise: Promise ->
      promise.resolve(UploadDatabase.get(context).all().map { status(it) })
    }

    AsyncFunction("cancelUpload") { id: String, promise: Promise ->
      val ctx = context
      val db = UploadDatabase.get(ctx)
      val item = db.get(id) ?: return@AsyncFunction promise.resolve(null)
      if (item.isTerminal) return@AsyncFunction promise.resolve(null)
      db.update(item.copy(state = UploadItem.CANCELLED, waitingReason = null))
      SharedIn.release(ctx, item.fileUri)
      val url = item.uploadUrl
      val config = ConfigStore(ctx).load()
      if (url != null && config != null) {
        // Frees the server's disk (api.md §3.3). Best effort; the server expires it anyway.
        Thread {
          try {
            TusApi(config.origin, config.token, config.userAgent).terminate(url)
          } catch (_: Exception) {
          }
        }.start()
      }
      promise.resolve(null)
    }

    AsyncFunction("allowMeteredUpload") { id: String, promise: Promise ->
      val ctx = context
      val db = UploadDatabase.get(ctx)
      db.get(id)?.takeIf { !it.isTerminal }?.let { db.update(it.copy(allowMetered = true)) }
      UploadRunner.kick(ctx)
      promise.resolve(null)
    }

    AsyncFunction("retryUpload") { id: String, promise: Promise ->
      val ctx = context
      val db = UploadDatabase.get(ctx)
      db.get(id)?.takeIf { it.state == UploadItem.FAILED }?.let {
        db.update(it.copy(state = UploadItem.WAITING, failedReason = null, hashMismatches = 0, sha256 = null, uploadUrl = null, bytesSent = 0))
      }
      UploadRunner.kick(ctx)
      promise.resolve(null)
    }

    AsyncFunction("removeUpload") { id: String, promise: Promise ->
      val db = UploadDatabase.get(context)
      db.get(id)?.takeIf { it.isTerminal }?.let {
        db.delete(it.id)
        SharedIn.release(context, it.fileUri)
      }
      promise.resolve(null)
    }

    AsyncFunction("newId") { promise: Promise -> promise.resolve(Ulid.new()) }

    // Whether something waits for takeShared().
    AsyncFunction("hasShared") { promise: Promise ->
      val intent = appContext.currentActivity?.intent
      promise.resolve(incoming != null || (SharedIn.isShare(intent) && intent?.getBooleanExtra(TAKEN, false) == false))
    }

    // What another app shared, once; null when nothing (more) was. Copies what wouldn't stay
    // readable, which can take a while for a long video.
    AsyncFunction("takeShared") { promise: Promise ->
      val ctx = context
      val activity = appContext.currentActivity
      val intent = incoming ?: activity?.intent?.takeIf { SharedIn.isShare(it) && !it.getBooleanExtra(TAKEN, false) }
      incoming = null
      if (intent == null) return@AsyncFunction promise.resolve(null)
      // The activity keeps its intent: the same one must not come up again after a reload.
      intent.putExtra(TAKEN, true)
      activity?.intent?.takeIf { SharedIn.isShare(it) }?.putExtra(TAKEN, true)
      Thread {
        val content = SharedIn.contentOf(intent, ctx.packageName)
        val files = ArrayList<Map<String, Any?>>()
        var unreadable = 0
        var noSpace = false
        for (uri in content.uris) {
          try {
            val about = describe(ctx, uri, null)
            files += about + ("uri" to SharedIn.keep(ctx, uri, (about["sizeBytes"] as? Double)?.toLong()).toString())
          } catch (_: SharedIn.NoSpaceException) {
            noSpace = true
            break
          } catch (_: Exception) {
            unreadable += 1
          }
        }
        if (content.uris.isEmpty() && content.text != null) {
          try {
            files += mapOf(
              "uri" to SharedIn.keepText(ctx, content.text).toString(),
              "displayName" to "Shared text.txt",
              "sizeBytes" to content.text.toByteArray(Charsets.UTF_8).size.toDouble(),
              "mimeType" to "text/plain",
              "suggestedRecordedAt" to Time.now(),
            )
          } catch (_: Exception) {
            unreadable += 1
          }
        }
        promise.resolve(mapOf("files" to files, "subject" to content.subject, "text" to content.text.takeIf { content.uris.isEmpty() }, "unreadable" to unreadable, "noSpace" to noSpace))
      }.start()
    }

    // The share isn't wanted: our copies go.
    AsyncFunction("dropShared") { uris: List<String>, promise: Promise ->
      val ctx = context
      val inUse = UploadDatabase.get(ctx).all().filter { !it.isTerminal }.map { it.fileUri }.toSet()
      uris.filter { it !in inUse }.forEach { SharedIn.release(ctx, it) }
      promise.resolve(null)
    }

    // Back to the app the share came from.
    AsyncFunction("leaveApp") { promise: Promise ->
      val activity = appContext.currentActivity
      activity?.runOnUiThread { activity.moveTaskToBack(true) }
      promise.resolve(null)
    }

    // A few words the share screen needs before the server has answered (the albums' names).
    AsyncFunction("saveShareTargets") { json: String?, promise: Promise ->
      context.getSharedPreferences("qmember-share", Context.MODE_PRIVATE).edit().apply { if (json == null) remove("targets") else putString("targets", json) }.apply()
      promise.resolve(null)
    }
    AsyncFunction("loadShareTargets") { promise: Promise ->
      promise.resolve(context.getSharedPreferences("qmember-share", Context.MODE_PRIVATE).getString("targets", null))
    }

    AsyncFunction("shareFiles") { request: ShareFilesRequest, promise: Promise -> shareOut(request, promise) }
    AsyncFunction("cancelShare") { promise: Promise ->
      sharing?.set(true)
      promise.resolve(null)
    }

    AsyncFunction("resume") { promise: Promise ->
      UploadRunner.kick(context)
      promise.resolve(null)
    }

    OnActivityResult { _, payload ->
      val (code, promise) = pending ?: return@OnActivityResult
      if (payload.requestCode != code) return@OnActivityResult
      pending = null
      val ctx = appContext.reactContext ?: return@OnActivityResult promise.resolve(null)
      when (code) {
        REQ_PICK -> {
          val many = pendingMany
          val clip = payload.data?.clipData
          val uris = if (many && clip != null) List(clip.itemCount) { clip.getItemAt(it).uri } else listOfNotNull(payload.data?.data)
          if (payload.resultCode != Activity.RESULT_OK || uris.isEmpty()) {
            return@OnActivityResult promise.resolve(if (many) emptyList<Any>() else null)
          }
          // Reading a hundred files' dates takes a moment: not on the main thread.
          Thread {
            val files = uris.map { uri ->
              try {
                ctx.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
              } catch (_: SecurityException) {
                // Some providers don't offer persistable grants; the upload still works while the
                // app keeps the temporary grant, and fails with file_unavailable otherwise.
              }
              describe(ctx, uri, null)
            }
            promise.resolve(if (many) files else files.first())
          }.start()
        }
        REQ_RECORD -> {
          val uri = recordingUri
          recordingUri = null
          if (uri == null) return@OnActivityResult promise.resolve(null)
          val recordedAt = Time.ofEpochMs(recordingStartedMs)
          if (payload.resultCode != Activity.RESULT_OK) {
            ctx.contentResolver.delete(uri, null, null)
            return@OnActivityResult promise.resolve(null)
          }
          // The camera app writes through a file descriptor; MediaStore's size column may not
          // be updated yet, so the file itself is measured.
          if ((sizeOf(ctx, uri) ?: 0L) > 0L) {
            return@OnActivityResult promise.resolve(describe(ctx, uri, recordedAt))
          }
          ctx.contentResolver.delete(uri, null, null)
          // A camera app that ignored EXTRA_OUTPUT and saved the video itself.
          val own = payload.data?.data
          if (own != null && (sizeOf(ctx, own) ?: 0L) > 0L) {
            return@OnActivityResult promise.resolve(describe(ctx, own, recordedAt))
          }
          promise.resolve(null)
        }
      }
    }
  }

  /** Fetches the originals and opens Android's share menu. One at a time. */
  private fun shareOut(request: ShareFilesRequest, promise: Promise) {
    val ctx = context
    val activity = appContext.currentActivity ?: return promise.reject(CodedException("ERR_NO_ACTIVITY", "No activity", null))
    val items = request.items.map { ShareItem(it.url, it.name, it.mimeType, it.sizeBytes.toLong(), it.sha256) }
    if (items.isEmpty()) return promise.resolve(false)
    val stop = AtomicBoolean(false)
    synchronized(this) {
      if (sharing != null) return promise.reject(CodedException("ERR_BUSY", "Something is already being shared", null))
      sharing = stop
    }
    Thread {
      var last = 0L
      try {
        val files = ShareOut(ShareOut.root(ctx)).fetch(items, request.asFile, { got ->
          val now = System.currentTimeMillis()
          if (now - last >= 200) {
            last = now
            sendEvent(EVENT_SHARE_PROGRESS, mapOf("bytes" to got.toDouble()))
          }
        }, stop::get)
        val chooser = ShareOut.intent(ctx, files, items.map { it.mimeType }, request.asFile)
        // Not into Qmember itself.
        chooser.putExtra(Intent.EXTRA_EXCLUDE_COMPONENTS, arrayOf(activity.componentName))
        activity.runOnUiThread {
          try {
            activity.startActivity(chooser)
            promise.resolve(true)
          } catch (e: Exception) {
            promise.reject(CodedException("ERR_SHARE", "The share menu did not open", e))
          }
        }
      } catch (_: ShareOut.CancelledException) {
        promise.resolve(false)
      } catch (e: Exception) {
        val code = when (e) {
          is ShareOut.NoSpaceException -> "ERR_NO_SPACE"
          is ShareOut.NotAllowedException -> "ERR_ADDRESS"
          is ShareOut.DamagedException -> "ERR_DAMAGED"
          is ShareOut.HttpException -> "ERR_GONE"
          is IOException -> "ERR_UNREACHABLE"
          else -> "ERR_SHARE"
        }
        // Without the cause: its message could hold the address, which has the slug in it.
        promise.reject(CodedException(code, "The originals could not be fetched", null))
      } finally {
        synchronized(this) { sharing = null }
      }
    }.start()
  }

  private fun pick(kind: String, max: Int, promise: Promise) {
    val activity = appContext.currentActivity ?: return promise.reject(CodedException("ERR_NO_ACTIVITY", "No activity", null))
    if (pending != null) return promise.reject(CodedException("ERR_BUSY", "A picker is already open", null))
    pendingMany = max > 1
    val intent = if ((kind == "video" || kind == "image" || kind == "media") && photoPickerAvailable()) {
      Intent(MediaStore.ACTION_PICK_IMAGES).apply {
        // "media": photos and videos together, which is the picker's own default.
        if (kind != "media") setType(if (kind == "video") "video/*" else "image/*")
        if (max > 1) putExtra(MediaStore.EXTRA_PICK_IMAGES_MAX, max.coerceAtMost(MediaStore.getPickImagesMaxLimit()))
      }
    } else {
      Intent(Intent.ACTION_OPEN_DOCUMENT)
        .addCategory(Intent.CATEGORY_OPENABLE)
        .apply {
          when (kind) {
            "video" -> setType("video/*")
            "image" -> setType("image/*")
            "media" -> setType("*/*").putExtra(Intent.EXTRA_MIME_TYPES, arrayOf("image/*", "video/*"))
            // The server decides from the bytes (ADR 0024); this only narrows the list.
            "document" -> setType("*/*").putExtra(Intent.EXTRA_MIME_TYPES, DOCUMENT_TYPES)
            else -> setType("audio/*")
          }
        }
        .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, max > 1)
        .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
    }
    pending = REQ_PICK to promise
    activity.startActivityForResult(intent, REQ_PICK)
  }

  /**
   * Records a video or takes a photo with the phone's own camera app, straight into the shared
   * Movies/Qmember or Pictures/Qmember folder: the phone keeps its own copy (ADR 0021, ADR 0024).
   */
  private fun capture(promise: Promise, photo: Boolean) {
    val activity = appContext.currentActivity ?: return promise.reject(CodedException("ERR_NO_ACTIVITY", "No activity", null))
    if (pending != null) return promise.reject(CodedException("ERR_BUSY", "The camera is already open", null))
    val ctx = context
    val stamp = SimpleDateFormat("yyyyMMdd_HHmmss", Locale.ROOT).format(Date())
    val values = ContentValues().apply {
      put(MediaStore.MediaColumns.DISPLAY_NAME, "Qmember_" + stamp + if (photo) ".jpg" else ".mp4")
      put(MediaStore.MediaColumns.MIME_TYPE, if (photo) "image/jpeg" else "video/mp4")
      put(MediaStore.MediaColumns.RELATIVE_PATH, if (photo) "Pictures/Qmember" else "Movies/Qmember")
    }
    val collection = if (photo) {
      MediaStore.Images.Media.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY)
    } else {
      MediaStore.Video.Media.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY)
    }
    val uri = ctx.contentResolver.insert(collection, values)
      ?: return promise.reject(CodedException("ERR_STORAGE", "Could not create the file", null))
    val intent = Intent(if (photo) MediaStore.ACTION_IMAGE_CAPTURE else MediaStore.ACTION_VIDEO_CAPTURE)
      .putExtra(MediaStore.EXTRA_OUTPUT, uri)
      .addFlags(Intent.FLAG_GRANT_WRITE_URI_PERMISSION or Intent.FLAG_GRANT_READ_URI_PERMISSION)
    // Started directly: since Android 11, resolveActivity() can't see the camera app without
    // a <queries> entry, and the start itself says whether there is one.
    recordingUri = uri
    recordingStartedMs = System.currentTimeMillis()
    pending = REQ_RECORD to promise
    try {
      activity.startActivityForResult(intent, REQ_RECORD)
    } catch (e: android.content.ActivityNotFoundException) {
      pending = null
      recordingUri = null
      ctx.contentResolver.delete(uri, null, null)
      promise.reject(CodedException("ERR_NO_CAMERA", "No camera app on this phone", e))
    } catch (e: SecurityException) {
      pending = null
      recordingUri = null
      ctx.contentResolver.delete(uri, null, null)
      promise.reject(CodedException("ERR_CAMERA_PERMISSION", "Camera permission is needed", e))
    }
  }

  private fun photoPickerAvailable(): Boolean =
    Build.VERSION.SDK_INT >= 33 || (Build.VERSION.SDK_INT >= 30 && SdkExtensions.getExtensionVersion(Build.VERSION_CODES.R) >= 2)

  /** The file's real size, from its descriptor (MediaStore's column can lag behind). */
  private fun sizeOf(ctx: Context, uri: Uri): Long? =
    try {
      ctx.contentResolver.openFileDescriptor(uri, "r")?.use { it.statSize.takeIf { s -> s >= 0 } }
    } catch (_: Exception) {
      null
    }

  /** A PickedFile for JS: name, size, type and the best date the file itself offers. */
  private fun describe(ctx: Context, uri: Uri, knownRecordedAt: String?): Map<String, Any?> {
    var name: String? = null
    var size: Long? = null
    var modifiedMs: Long? = null
    try {
      ctx.contentResolver.query(uri, null, null, null, null)?.use { c ->
        if (c.moveToFirst()) {
          c.getColumnIndex(OpenableColumns.DISPLAY_NAME).takeIf { it >= 0 && !c.isNull(it) }?.let { name = c.getString(it) }
          c.getColumnIndex(OpenableColumns.SIZE).takeIf { it >= 0 && !c.isNull(it) }?.let { size = c.getLong(it) }
          c.getColumnIndex(MediaStore.MediaColumns.DATE_TAKEN).takeIf { it >= 0 && !c.isNull(it) }?.let { modifiedMs = c.getLong(it).takeIf { v -> v > 0 } }
          if (modifiedMs == null) {
            c.getColumnIndex(DocumentsContract.Document.COLUMN_LAST_MODIFIED).takeIf { it >= 0 && !c.isNull(it) }
              ?.let { modifiedMs = c.getLong(it).takeIf { v -> v > 0 } }
          }
          if (modifiedMs == null) {
            c.getColumnIndex(MediaStore.MediaColumns.DATE_MODIFIED).takeIf { it >= 0 && !c.isNull(it) }
              ?.let { modifiedMs = c.getLong(it).takeIf { v -> v > 0 }?.times(1000) }
          }
        }
      }
    } catch (_: Exception) {
    }
    if (size == null || size == 0L) size = sizeOf(ctx, uri)
    val recordedAt = knownRecordedAt ?: exifDate(ctx, uri) ?: embeddedDate(ctx, uri)?.let { Time.ofEpochMs(it) } ?: modifiedMs?.let { Time.ofEpochMs(it) }
    return mapOf(
      "uri" to uri.toString(),
      "displayName" to name,
      "sizeBytes" to size?.toDouble(),
      "mimeType" to ctx.contentResolver.getType(uri),
      "suggestedRecordedAt" to recordedAt,
    )
  }

  /** When a photo was taken, from its EXIF data. Without an offset it is the phone's own time zone. */
  private fun exifDate(ctx: Context, uri: Uri): String? {
    if (ctx.contentResolver.getType(uri)?.startsWith("image/") != true) return null
    return try {
      val exif = ctx.contentResolver.openInputStream(uri)?.use { ExifInterface(it) } ?: return null
      val raw = exif.getAttribute(ExifInterface.TAG_DATETIME_ORIGINAL) ?: return null
      val parser = SimpleDateFormat("yyyy:MM:dd HH:mm:ss", Locale.ROOT)
      exif.getAttribute(ExifInterface.TAG_OFFSET_TIME_ORIGINAL)?.let { parser.timeZone = TimeZone.getTimeZone("GMT$it") }
      val ms = parser.parse(raw)?.time ?: return null
      if (ms > 0) Time.ofEpochMs(ms) else null
    } catch (_: Exception) {
      null
    }
  }

  /** The container's creation time (MP4 `mvhd`), e.g. "20261212T150412.000Z". */
  private fun embeddedDate(ctx: Context, uri: Uri): Long? {
    val retriever = MediaMetadataRetriever()
    return try {
      retriever.setDataSource(ctx, uri)
      val raw = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DATE) ?: return null
      val formats = listOf("yyyyMMdd'T'HHmmss.SSS'Z'", "yyyyMMdd'T'HHmmss'Z'", "yyyyMMdd'T'HHmmss")
      for (f in formats) {
        try {
          val parser = SimpleDateFormat(f, Locale.ROOT).apply { timeZone = TimeZone.getTimeZone("UTC") }
          val ms = parser.parse(raw)?.time ?: continue
          // 1904-01-01 (an unset mvhd) and similar placeholders are not dates.
          return ms.takeIf { it > 315_532_800_000L } // after 1980-01-01
        } catch (_: Exception) {
        }
      }
      null
    } catch (_: Exception) {
      null
    } finally {
      try { retriever.release() } catch (_: Exception) {}
    }
  }

  private fun status(item: UploadItem): Map<String, Any?> = mapOf(
    "id" to item.id,
    "state" to item.state,
    "waitingReason" to item.waitingReason,
    "failedReason" to item.failedReason,
    "bytesSent" to item.bytesSent.toDouble(),
    "bytesTotal" to item.bytesTotal.toDouble(),
    "allowMetered" to item.allowMetered,
    "sha256" to item.sha256,
    "memoryId" to item.memoryId,
    "title" to item.title,
    "note" to item.note,
    "groups" to item.groups,
    "fileUri" to item.fileUri,
    "filename" to item.filename,
    "createdAt" to item.createdAt,
    "updatedAt" to item.updatedAt,
  )

  companion object {
    private const val REQ_PICK = 0x5155
    private const val REQ_RECORD = 0x5156
    private const val EVENT_SHARED = "onShared"
    private const val EVENT_SHARE_PROGRESS = "onShareProgress"
    private const val TAKEN = "io.github.v1ct0reo.qmember.TAKEN"

    /** The document picker's types (ADR 0024): PDF, plain text, OpenDocument, Office Open XML. */
    private val DOCUMENT_TYPES = arrayOf(
      "application/pdf",
      "text/plain",
      "application/vnd.oasis.opendocument.text",
      "application/vnd.oasis.opendocument.spreadsheet",
      "application/vnd.oasis.opendocument.presentation",
      "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
      "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
      "application/vnd.openxmlformats-officedocument.presentationml.presentation",
    )
  }
}

/** Mirrors `UploadServerConfig` in QmemberUpload.types.ts. */
class UploadServerConfig : Record {
  @Field val serverOrigin: String = ""
  @Field val deviceToken: String = ""
  @Field val userAgent: String = ""
}

/** Mirrors `EnqueueUploadRequest` in QmemberUpload.types.ts. */
class EnqueueUploadRequest : Record {
  @Field val fileUri: String = ""
  @Field val recordedAt: String? = null
  @Field val recordedAtPrecision: String = "exact"
  @Field val filename: String? = null
  @Field val title: String? = null
  @Field val note: String? = null
  @Field val allowMetered: Boolean = false
  @Field val groups: List<String> = emptyList()
  @Field val newAlbum: NewAlbumRequest? = null
}

/** Mirrors `EnqueueUploadRequest.newAlbum`. */
class NewAlbumRequest : Record {
  @Field val id: String = ""
  @Field val title: String = ""
}

/** Mirrors `ShareFilesRequest` in QmemberUpload.types.ts. */
class ShareFilesRequest : Record {
  @Field val items: List<ShareFileItem> = emptyList()
  @Field val asFile: Boolean = false
}

class ShareFileItem : Record {
  @Field val url: String = ""
  @Field val name: String = ""
  @Field val mimeType: String = ""
  @Field val sizeBytes: Double = 0.0
  @Field val sha256: String = ""
}

/** Mirrors `PrintHtmlRequest` in QmemberUpload.types.ts. */
class PrintHtmlRequest : Record {
  @Field val html: String = ""
  @Field val jobName: String = "Qmember"
  @Field val widthMm: Double = 210.0
  @Field val heightMm: Double = 297.0
}
