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
  // ADR 0025:
  | 'memory_edit'
  | 'posters'
  | 'shelves'
  | 'labels'
  // ADR 0026:
  | 'album_ids'
  // ADR 0027:
  | 'ai'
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
  | 'conflict'
  | 'not_backed_up'
  | 'unsafe_label'
  | 'task_off'
  | 'no_picture'
  | 'processing_unavailable'
  | 'processing_failed'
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
  /** With the feature `labels` (ADR 0025). */
  printing?: {
    /** `backup`: nothing is printed before it is in the offsite backup. */
    gate: Extensible<'backup' | 'off'>;
    /** False: the address in the codes is a test address. */
    permanent: boolean;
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
  /** Stands for a real album on somebody's shelf (feature `shelves`). */
  shelf?: boolean;
  /** The shared album a shelf album was made from. */
  source_id?: string;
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

/** §3.10 `POST /groups`. */
export interface NewAlbum {
  title: string;
  description?: string;
  shelf?: boolean;
  source_id?: string;
  /** Feature `album_ids`: a ULID made by the app, which makes the call repeatable. */
  id?: string;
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
  /** Albums to put it into (feature `shelves`). */
  groups?: string[];
}

/** §3.12 `PATCH /memories/{id}`. Sending the precision replaces the whole date. */
export interface MemoryPatch {
  title?: string;
  note?: string;
  recorded_at?: string;
  recorded_at_precision?: RecordedAtPrecision;
  date_label?: string;
  people?: string[];
  tags?: string[];
}

/** §3.14: what a code points to. */
export interface Target {
  scope: 'memory' | 'group';
  id: string;
}

export type LabelFormat = 'pocket' | 'mini' | 'square' | 'roll' | 'a4-24' | 'a4-12' | 'a4-8';

/** §3.14: how a label looks. Every field is optional for the server. */
export interface Look {
  template?: string;
  dots: 'square' | 'soft' | 'round';
  eyes: 'square' | 'round' | 'circle';
  icon: '' | 'heart' | 'flower' | 'note' | 'play' | 'star';
  /** `#rrggbb` or `decade`. */
  ink: string;
  paper: string;
  frame: 'none' | 'line' | 'stitch' | 'soft' | 'band';
  font: 'sans' | 'serif';
  layout: 'auto' | 'side' | 'stack' | 'only';
  size: number;
  radius: number;
  show_date: boolean;
  show_code: boolean;
}

export interface LabelSpec {
  target: Target;
  title?: string;
  line?: string;
  format: LabelFormat;
  look: Look;
}

export interface RenderedLabel {
  svg: string;
  width_mm: number;
  height_mm: number;
  code_mm: number;
  module_mm: number;
  problem: Extensible<'contrast' | 'too_small'> | null;
}

export interface SheetItem {
  target: Target;
  title?: string;
  line?: string;
  /** The album on the shelf it is meant for. */
  shelf_id?: string;
}

/** §3.15: the sheet in progress, one per member. */
export interface Sheet {
  items: SheetItem[];
  format: LabelFormat;
  look: Look | null;
  paper: LabelFormat;
  last_look: Look | null;
}

export interface PrintRequest {
  items: SheetItem[];
  format: LabelFormat;
  look: Look;
}

export interface PrintPage {
  html: string;
  slugs: string[];
  pages: number;
}

/** §3.16: one print run, as recorded. */
export interface Print {
  id: string;
  printed_at: string;
  printed_by: string;
  note?: string;
  format: LabelFormat;
  look: Look;
  items: (Omit<SheetItem, 'target'> & { target: Target & { slug: string } })[];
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
  /** Still pictures (feature `posters`), present when `poster` is not null. */
  poster?: string;
  thumb?: string;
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
  /** The title began as a model's draft that somebody accepted (§3.17). */
  title_origin?: { model: string; at: string; changed?: boolean };
  note?: string;
  /** `null` exactly when the precision is `unknown`. */
  recorded_at: string | null;
  recorded_at_precision: RecordedAtPrecision;
  date_label?: string;
  people?: string[];
  /** Free words, lower case. */
  tags?: string[];
  /** Who last wrote `note`; absent: the uploader. */
  note_by?: string;
  /** The original's size as shown (feature `posters`); null when there is no still picture. */
  poster?: { width: number; height: number } | null;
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

/* ---------- §3.17: processing (feature `ai`) ---------- */

export type AiTask = 'embed' | 'faces' | 'describe';

export interface AiTaskSettings {
  on: boolean;
  model: string;
  /** Models that look at everything as well, to be compared. */
  compare: string[];
}

export interface AiSettings {
  embed: AiTaskSettings;
  faces: AiTaskSettings;
  describe: AiTaskSettings;
  /** What titles are drafted in. */
  language: Extensible<'en' | 'de'>;
}

/** The benchmark that came with the service. Everything is optional: show what is there. */
export interface AiMeasured {
  /** Milliseconds per picture on the graphics card and without one. */
  gpu_ms?: number;
  cpu_ms?: number;
  /** Video memory in use while it runs, in megabytes. */
  vram_mb?: number;
  /** The part of the model that fitted on the card, 0 to 1. */
  on_gpu?: number;
  /** How often the right one of 1,000 pictures came first, 0 to 1. */
  found_en?: number;
  found_de?: number;
  /** Faces: the share put with the right person, and the share of pairs in a group that belong together. */
  recall?: number;
  precision?: number;
}

export interface AiModel {
  id: string;
  task: Extensible<AiTask>;
  name: string;
  licence: string;
  needs_gb: number;
  note: string;
  version: string;
  installed: boolean;
  measured?: AiMeasured;
  done: number;
  failed: number;
  median_ms: number;
  drafts: number;
  picked: number;
}

export interface AiStatus {
  reachable: boolean;
  gpu: { name: string; total_mb: number; used_mb: number } | null;
  measured_on?: string;
  settings: AiSettings;
  may_change: boolean;
  my_faces: boolean;
  pictures: number;
  face_pictures: number;
  waiting_drafts: number;
  models: AiModel[];
}

export interface AiHits {
  model: string;
  searched: number;
  /** The mean score of all: about that of a picture that has nothing to do with the words. */
  mean?: number;
  encode_ms: number;
  search_ms: number;
  results: { memory_id: string; score: number }[];
}

/** x, y, width and height, in parts of the still picture. */
export type FaceBox = [number, number, number, number];

export interface AiFace {
  id: string;
  memory_id: string;
  box: FaceBox;
  score: number;
}

export interface AiGroup {
  person: { id: string; name: string } | null;
  faces: AiFace[];
}

export interface AiPeople {
  model: string;
  max_distance: number;
  min_faces: number;
  faces: number;
  pictures: number;
  unsure: number;
  conflicts: number;
  groups: AiGroup[];
}

export type DraftState = Extensible<'waiting' | 'running' | 'open' | 'accepted' | 'changed' | 'dismissed' | 'failed'>;

export interface Draft {
  id: string;
  memory_id: string;
  model: string;
  state: DraftState;
  language: string;
  longest: number;
  facts_used: boolean;
  asked_at: string;
  title?: string;
  description?: string;
  tags?: string[];
  device?: string;
  ms?: number;
  load_ms?: number;
  memory_mb?: number;
  on_gpu?: number;
  error?: string;
}

export interface DraftRequest {
  models?: string[];
  language?: string;
  longest?: number;
  temperature?: number;
  facts?: boolean;
  device?: 'cpu' | 'cuda';
}
