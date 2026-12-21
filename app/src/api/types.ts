// Types for HTTP API v1, written by hand from docs/architecture/api.md (draft for M1).
// api.md is the only contract between the server and the app (ADR 0004). When it changes,
// change this file in the same pull request. Section numbers below refer to api.md.

/**
 * An extensible enum (§2.6): the values this app knows, plus any other string a newer v1
 * server may send. Code that switches on one MUST handle the unknown case explicitly.
 */
export type Extensible<Known extends string> = Known | (string & {});

/** §2.5. The app enables UI by feature presence, never by comparing versions. */
export type Feature = Extensible<
  | 'pairing'
  | 'uploads'
  | 'memories'
  // Reserved for later milestones:
  | 'groups'
  | 'invites'
  | 'members'
  | 'albums'
  | 'memory_edit'
  | 'qr'
  | 'shares'
  | 'app_updates'
  | 'apk_updates'
>;

/** §3.6, ADR 0024. Unknown kinds are shown as "unsupported type" and never played. */
export type MemoryKind = Extensible<'video' | 'audio' | 'image' | 'document'>;

/** §3.6, sidecar-schema §1.1. Unknown values are shown at year precision. */
export type RecordedAtPrecision = Extensible<
  'exact' | 'day' | 'month' | 'year' | 'decade' | 'unknown'
>;

/** §3.6. An unknown state is treated like `removed`, i.e. not playable. */
export type LinkStateName = Extensible<'active' | 'removed'>;

/** §2.3. Unknown codes are handled by their HTTP status. */
export type ErrorCode = Extensible<
  | 'invalid_request'
  | 'invalid_metadata'
  | 'unauthenticated'
  | 'pairing_code_invalid'
  | 'invite_invalid'
  | 'forbidden'
  | 'not_found'
  | 'upload_not_found'
  | 'method_not_allowed'
  | 'upload_incomplete'
  | 'too_large'
  | 'hash_mismatch'
  | 'unsupported_media'
  | 'rate_limited'
  | 'internal'
  | 'unavailable'
  | 'insufficient_storage'
>;

/** §3.4, `details.reason` of `unsupported_media`. */
export type UnsupportedMediaReason = Extensible<
  'unrecognised' | 'container_not_allowed' | 'no_audio_or_video'
>;

/** §2.2: the body of every error the server itself generates. */
export interface ApiErrorBody {
  error: {
    code: ErrorCode;
    /** English, for logs. The app never parses it. */
    message: string;
    details?: Record<string, unknown>;
  };
}

/** §3.1 `GET /api/v1/health` (no auth). */
export interface Health {
  /** `"ok"` whenever the server answers. Any other value is treated like `"ok"`. */
  status: Extensible<'ok'>;
  /** `"v1"`. */
  api_version: string;
  /** Informational only, e.g. `0.1.0-dev`. The app MUST NOT switch behaviour on it. */
  server_version: string;
  features: Feature[];
  /** Base for the viewer paths in memory objects. No trailing slash. */
  viewer_base_url: string;
  uploads: {
    accepting: boolean;
    max_upload_bytes: number;
    available_bytes: number;
  };
}

/**
 * §3.2 `POST /api/v1/devices/pair` request (no auth; the code or invite is the credential).
 * Exactly one of `code` (the typed 8-character code) and `invite` (the `qmi_…` token from an
 * invite link) is sent (ADR 0023 §2).
 */
export interface PairRequest {
  /** As typed. The server normalises it like a slug. */
  code?: string;
  /** `qmi_` + 43 base64url characters, from an invite link. Never logged. */
  invite?: string;
  /** Label for the admin's device list, at most 64 characters. */
  device_name?: string;
}

export interface Device {
  id: string;
  name: string;
  paired_at: string;
}

export type MemberRole = Extensible<'owner' | 'member'>;

/** A person (ADR 0023 §3). The handle is immutable; the display name may change. */
export interface Member {
  handle: string;
  display_name: string;
  role: MemberRole;
}

/** §3.2 `201` response. */
export interface PairResponse {
  /** `qmd_` + 43 base64url characters. Opaque to the app. Shown once. */
  token: string;
  device: Device;
  viewer_base_url: string;
  /** From M1b (feature `members`); absent from older servers. */
  member?: Member;
}

/** `GET /api/v1/me`. */
export interface Me {
  member: Member;
  device: Device;
}

/** An album: a group with an owner and the members it is shared with (ADR 0023 §5). */
export interface Album {
  id: string;
  slug: string;
  title: string;
  description?: string;
  /** The creator's handle. */
  owner: string;
  shared_with: string[];
  created_at: string;
  /** Memory IDs in display order. */
  memory_ids: string[];
  link_state: LinkState;
}

export interface AlbumList {
  count: number;
  groups: Album[];
}

export interface AlbumPatch {
  title?: string;
  description?: string;
  shared_with?: string[];
}

/** §3.3 `Upload-Metadata` keys for tus creation. Sent by the native upload module. */
export interface UploadMetadata {
  /** 64 hex characters. */
  sha256: string;
  /** RFC 3339 with the device's local offset. Absent exactly when the precision is `unknown`. */
  recorded_at?: string;
  recorded_at_precision?: RecordedAtPrecision;
  filename?: string;
}

/** §3.4 `POST /api/v1/memories` (finalise) request. */
export interface FinaliseRequest {
  upload_id: string;
  /** Same value as the `sha256` in `Upload-Metadata`: the idempotency key. */
  sha256: string;
  /** At most 200 characters. Default `""`. */
  title?: string;
  /** At most 4000 characters. */
  note?: string;
}

/** §3.6 `link_state`. */
export interface LinkState {
  state: LinkStateName;
  changed_at: string;
  notice_text?: string;
}

/** §3.6 `paths`: viewer paths relative to `viewer_base_url`. */
export interface MemoryPaths {
  page: string;
  media: string;
  original: string;
}

/** §3.6 the memory object. Field names and meanings match the sidecar. */
export interface Memory {
  /** ULID. Stable forever: the app's key. */
  id: string;
  /** Canonical slug. May change before the first print (M2), so never a key. */
  slug: string;
  kind: MemoryKind;
  content_type: string;
  /** May be `""`. */
  title: string;
  note?: string;
  /** `null` exactly when the precision is `unknown`. */
  recorded_at: string | null;
  recorded_at_precision: RecordedAtPrecision;
  date_label?: string;
  people?: string[];
  place?: string;
  source?: string;
  owner_note?: string;
  duration_seconds?: number;
  size_bytes: number;
  /** Lowercase hex. */
  sha256: string;
  original_filename?: string;
  ingested_at: string;
  /** The uploader's handle (ADR 0023 §3); `"owner"` for uploads before members existed. */
  uploaded_by: string;
  /** Other members who uploaded the same bytes (ADR 0023 §6). */
  also_uploaded_by?: string[];
  /** IDs of the albums this memory is in, as far as the caller can see them. */
  groups: string[];
  link_state: LinkState;
  /** Always `null` until backups exist (M3). Local deletion is offered only when set. */
  backed_up_at: string | null;
  paths: MemoryPaths;
}

/** §3.4 `200` (already existed) and `201` (created) response body. */
export interface FinaliseResponse {
  memory: Memory;
}

/** §3.5 `GET /api/v1/memories`: every memory, removed ones included, ordered by id. */
export interface MemoryList {
  count: number;
  memories: Memory[];
}
