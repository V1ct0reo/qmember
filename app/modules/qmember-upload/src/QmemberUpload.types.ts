// The interface between the app's JavaScript and the native upload module (ADR 0021).
//
// The module is native on purpose: uploads must keep running while the JS runtime isn't, and
// an over-the-air JS update must never be able to break a 7 GB transfer half-way. JS only
// configures, enqueues and observes. The module owns the queue (its own small database), the
// tus 1.0.0 client (api.md §3.3), finalise (api.md §3.4) and the pickers.
//
// This file is a deliberately self-contained copy of the few API types it needs, so the module
// doesn't import app code.

/** sidecar-schema §1.1, api.md §3.3 `recorded_at_precision`. */
export type RecordedAtPrecision = 'exact' | 'day' | 'month' | 'year' | 'decade' | 'unknown';

/**
 * Which system picker to open. `video`, `image` and `media`: the Photo Picker (videos,
 * photos, or both). `audio` and `document`: the Storage Access Framework, restricted to audio types,
 * or to PDF, plain text, OpenDocument and Office Open XML (ADR 0024). None needs a storage
 * permission.
 */
export type PickKind = 'video' | 'audio' | 'image' | 'document' | 'media';

export interface PickedFile {
  /**
   * A content:// URI. The module takes a persistable read permission on it, so a resumed
   * upload can still read the file after the app was killed, and it never copies the file
   * into the app's cache (ADR 0021).
   */
  uri: string;
  displayName: string | null;
  sizeBytes: number | null;
  mimeType: string | null;
  /**
   * The file's embedded creation time if it has one, otherwise its modification time, as
   * RFC 3339 with the phone's UTC offset (api.md §3.3). `null` if neither is known.
   */
  suggestedRecordedAt: string | null;
}

/**
 * Where to upload, and with which credential. The module keeps its own copy (in native,
 * Keystore-backed storage) because it must upload and finalise while JS isn't running.
 * Passing `null` forgets it, e.g. after the server address changed or the user unpaired.
 */
export interface UploadServerConfig {
  /** The admin plane origin, from the app's `parseServerAddress`. */
  serverOrigin: string;
  /** The device token (`qmd_…`). Never logged, never sent anywhere but `serverOrigin`. */
  deviceToken: string;
  /** api.md §2.1: `qmember-app/<versionName> (android; api v1)`. */
  userAgent: string;
}

export interface EnqueueUploadRequest {
  /** A URI from `pickFile`, or a file the app recorded. */
  fileUri: string;
  /** RFC 3339 with the phone's offset. `null` exactly when the precision is `unknown`. */
  recordedAt: string | null;
  recordedAtPrecision: RecordedAtPrecision;
  /** Sent as the `filename` Upload-Metadata key; owner-only metadata on the server. */
  filename?: string;
  /** Kept in the native queue and sent with finalise. At most 200 characters. */
  title?: string;
  /** Kept in the native queue and sent with finalise. At most 4000 characters. */
  note?: string;
  /**
   * ADR 0016: uploads wait for an unmetered network by default. `true` is the explicit
   * per-item "upload now over mobile data" choice, made after showing the size.
   */
  allowMetered?: boolean;
  /** Album IDs, sent with finalise as `groups` (api.md §3.4). At most 20. */
  groups?: string[];
  /**
   * An album made on the phone (feature `album_ids`): the module creates it with this ID before
   * finalise, so it also works while the server is out of reach. Several uploads may name the
   * same one.
   */
  newAlbum?: { id: string; title: string };
}

/** What another app shared into Qmember (ADR 0026 §7). */
export interface SharedContent {
  /** Readable until they are uploaded or dropped, also after a restart. */
  files: PickedFile[];
  /** What the other app calls it. */
  subject: string | null;
  /** Shared words without a file; they are also in `files`, as a text file. */
  text: string | null;
  /** How many files the other app offered but could not be read. */
  unreadable: number;
  /** How many were left out because only a hundred go at once. */
  tooMany: number;
  /** The phone had no room for a copy; `files` holds what fitted. */
  noSpace: boolean;
}

/** One original to hand to another app (ADR 0026 §8). */
export interface ShareFileItem {
  /** The viewer address of the original, checked by the app's URL rules. */
  url: string;
  name: string;
  mimeType: string;
  sizeBytes: number;
  /** The bytes are checked against it. */
  sha256: string;
}

export interface ShareFilesRequest {
  items: ShareFileItem[];
  /**
   * `true`: as plain files, so that messengers don't re-encode photos and drop their date and
   * place. `false`: as what they are.
   */
  asFile: boolean;
}

export interface PrintHtmlRequest {
  /** A self-contained page: no script runs and nothing is loaded. */
  html: string;
  /** What the print queue calls it. */
  jobName: string;
  widthMm: number;
  heightMm: number;
}

/** `accepted`: Android took the job. It doesn't mean that paper came out. */
export type PrintResult = 'accepted' | 'cancelled' | 'failed';

/**
 * - `hashing`: reading the file once to compute its SHA-256 before creating the upload.
 * - `waiting`: queued; see `waitingReason`. Never an error (ADR 0009, ADR 0016).
 * - `uploading`: tus PATCH in progress.
 * - `finalising`: POST /api/v1/memories sent; can take minutes for a large file.
 * - `uploaded`: the server answered 200 or 201. The local file is kept.
 * - `failed`: permanent; see `failedReason`. The local file is kept.
 * - `cancelled`: the user cancelled; the server upload was terminated.
 */
export type UploadState =
  | 'hashing'
  | 'waiting'
  | 'uploading'
  | 'finalising'
  | 'uploaded'
  | 'failed'
  | 'cancelled';

export type WaitingReason =
  | 'unmetered_network'
  | 'server_unreachable'
  | 'server_out_of_space'
  | 'server_busy'
  | 'not_paired';

export type FailedReason =
  | 'unsupported_media'
  | 'too_large'
  | 'hash_mismatch'
  | 'file_unavailable'
  | 'rejected';

export interface UploadStatus {
  /** Local queue item ID (not the server's upload ID). */
  id: string;
  state: UploadState;
  waitingReason: WaitingReason | null;
  failedReason: FailedReason | null;
  bytesSent: number;
  bytesTotal: number;
  allowMetered: boolean;
  /** Known once hashing finished. */
  sha256: string | null;
  /** The memory's ULID once finalise succeeded; the app's key for it (api.md §3.6). */
  memoryId: string | null;
  /** As enqueued, for the queue list. */
  title: string | null;
  note: string | null;
  groups: string[];
  /** For a preview of a picture that isn't on the server yet. */
  fileUri: string;
  filename: string | null;
  createdAt: string;
  updatedAt: string;
}

/** What the native module exposes. JS polls `listUploads` for progress. */
export interface QmemberUploadModuleType {
  configure(config: UploadServerConfig | null): Promise<void>;
  /** Resolves `null` when the user closes the picker without choosing. */
  pickFile(kind: PickKind): Promise<PickedFile | null>;
  /** Several at once, at most `max` (2 to 100). Resolves `[]` when nothing was chosen. */
  pickFiles(kind: PickKind, max: number): Promise<PickedFile[]>;
  /**
   * Records a video with the phone's own camera app, straight into the shared Movies/Qmember
   * folder (the local copy). Needs the CAMERA permission granted first. Resolves `null` when
   * the user backs out; `suggestedRecordedAt` is the moment recording was started.
   */
  recordVideo(): Promise<PickedFile | null>;
  /**
   * Takes a photo with the phone's own camera app, straight into the shared Pictures/Qmember
   * folder (ADR 0024). Needs the CAMERA permission granted first. Resolves `null` when the
   * user backs out.
   */
  takePhoto(): Promise<PickedFile | null>;
  /**
   * Moves an audio recording from the app's cache (expo-audio's `file://` URI) into the
   * shared Recordings/Qmember folder, so the local copy outlives the cache.
   */
  importRecording(fileUri: string, recordedAt: string | null): Promise<PickedFile>;
  enqueueUpload(request: EnqueueUploadRequest): Promise<UploadStatus>;
  getUploadStatus(id: string): Promise<UploadStatus | null>;
  listUploads(): Promise<UploadStatus[]>;
  /** Terminates the server-side upload (tus DELETE) and keeps the local file. */
  cancelUpload(id: string): Promise<void>;
  /** ADR 0016 per-item override, after the user confirmed the size. */
  allowMeteredUpload(id: string): Promise<void>;
  /** Puts a failed item back in the queue, hashing the file again. */
  retryUpload(id: string): Promise<void>;
  /** Removes a finished (uploaded, failed or cancelled) item from the list. */
  removeUpload(id: string): Promise<void>;
  /**
   * Changes the title and note of a queued item. They still reach finalise if it hasn't been
   * sent; the returned status says whether the memory exists already (then change it there).
   */
  setUploadText(id: string, title: string | null, note: string | null): Promise<UploadStatus | null>;
  /**
   * Points per real millimetre, from the display's own density. Some phones report a rounded
   * value, so the app offers a check with a coin.
   */
  pointsPerMm(): Promise<number>;
  /** The short buzz of a long press. */
  holdFeedback(): Promise<void>;
  /** Android's print dialog. Resolves once it is closed. */
  printHtml(request: PrintHtmlRequest): Promise<PrintResult>;
  /** A new ULID. */
  newId(): Promise<string>;
  /** Whether another app has shared something that takeShared() hasn't given out yet. */
  waitingShare(): Promise<number | null>;
  /** What was shared, once; then `null`. Can take a while: some files have to be copied. */
  takeShared(): Promise<SharedContent | null>;
  /** Nobody waits for `takeShared` any more: it stops copying and hands over what it has. */
  stopTaking(): Promise<void>;
  /** The share isn't wanted: deletes the copies of these URIs. */
  dropShared(uris: string[]): Promise<void>;
  /** Puts Qmember behind the app one came from. */
  leaveApp(): Promise<void>;
  /** A small note for the share screen, for when the server is out of reach. `null` removes it. */
  saveShareTargets(json: string | null): Promise<void>;
  loadShareTargets(): Promise<string | null>;
  /** Fetches the originals and opens Android's share menu. `false`: cancelled before that. */
  shareFiles(request: ShareFilesRequest): Promise<boolean>;
  cancelShare(): Promise<void>;
  /** Asks the module to run the queue now (on app start; while visible on Android 14+). */
  resume(): Promise<void>;
}
