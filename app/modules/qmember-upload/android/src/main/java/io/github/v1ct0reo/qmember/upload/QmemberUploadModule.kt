package io.github.v1ct0reo.qmember.upload

import expo.modules.kotlin.Promise
import expo.modules.kotlin.exception.CodedException
import expo.modules.kotlin.modules.Module
import expo.modules.kotlin.modules.ModuleDefinition
import expo.modules.kotlin.records.Field
import expo.modules.kotlin.records.Record

/**
 * Skeleton of the native upload module (ADR 0021). The TypeScript interface it will implement
 * is `modules/qmember-upload/src/QmemberUpload.types.ts`. Every function rejects with
 * ERR_NOT_IMPLEMENTED for now.
 *
 * What comes next (ROADMAP M1, app scope):
 * - pickFile: the Photo Picker (videos) or the Storage Access Framework (audio), taking a
 *   persistable URI permission; no storage permission, no copy into the cache.
 * - enqueueUpload: hash the file once (SHA-256), create the tus upload with Upload-Metadata
 *   (api.md §3.3), store the upload URL, hash, title and note in the module's own queue.
 * - Transfer: pinned tus-java-client; a user-initiated data transfer job on Android 14+,
 *   WorkManager with a dataSync foreground service on Android 10 to 13. Unmetered by
 *   default, per-item metered override (ADR 0016).
 * - Finalise right after the last PATCH (api.md §3.4), with a read timeout of at least
 *   10 minutes, retried freely; 200 and 201 both mean "uploaded".
 * - Never log a token, slug, pairing code or hostname.
 */
class QmemberUploadModule : Module() {
  override fun definition() = ModuleDefinition {
    Name("QmemberUpload")

    AsyncFunction("configure") { _: UploadServerConfig?, promise: Promise ->
      promise.reject(NotImplementedException("configure"))
    }

    AsyncFunction("pickFile") { _: String, promise: Promise ->
      promise.reject(NotImplementedException("pickFile"))
    }

    AsyncFunction("enqueueUpload") { _: EnqueueUploadRequest, promise: Promise ->
      promise.reject(NotImplementedException("enqueueUpload"))
    }

    AsyncFunction("getUploadStatus") { _: String, promise: Promise ->
      promise.reject(NotImplementedException("getUploadStatus"))
    }

    AsyncFunction("listUploads") { promise: Promise ->
      promise.reject(NotImplementedException("listUploads"))
    }

    AsyncFunction("cancelUpload") { _: String, promise: Promise ->
      promise.reject(NotImplementedException("cancelUpload"))
    }

    AsyncFunction("allowMeteredUpload") { _: String, promise: Promise ->
      promise.reject(NotImplementedException("allowMeteredUpload"))
    }
  }
}

internal class NotImplementedException(function: String) :
  CodedException("ERR_NOT_IMPLEMENTED", "QmemberUpload.$function is not implemented yet", null)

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
}
