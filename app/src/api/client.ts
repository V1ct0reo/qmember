// Typed client for the admin plane's /api/v1 (docs/architecture/api.md §2, §3).
//
// - Every request goes to `baseUrl` (the configured server origin) and nowhere else, so the
//   device token can only ever reach that server (api.md §2.4). Viewer URLs are built in
//   url.ts and are fetched by the players, never through this client.
// - `Authorization: Bearer` is sent only on endpoints that need it: never on health or pair.
// - Errors become ApiError (with the §2.2 shape when the server sent it), NetworkError
//   (unreachable or timed out: a queued state) or InvalidResponseError. See errors.ts.
// - Nothing here logs. No token, pairing code, slug or hostname may end up in a log (ADR 0021).
//
// The tus upload endpoints (§3.3) are not here: the native upload module speaks tus.

import {
  ApiError,
  InvalidResponseError,
  NetworkError,
  NotPairedError,
} from './errors';
import type {
  AiHits,
  AiPeople,
  AiSettings,
  AiStatus,
  Album,
  AlbumList,
  AlbumPatch,
  Draft,
  DraftRequest,
  FinaliseRequest,
  Health,
  LabelSpec,
  Me,
  Member,
  Memory,
  MemoryList,
  MemoryPatch,
  NewAlbum,
  PairRequest,
  PairResponse,
  Print,
  PrintPage,
  PrintRequest,
  RenderedLabel,
  Sheet,
} from './types';

export const API_PREFIX = '/api/v1';

// Timeouts are enforced here with an AbortController. Expo's fetch runs on React Native's
// OkHttp client, whose connect, read and write timeouts are 0 (none), so these are the only ones.

/** Default timeout for ordinary calls. */
export const DEFAULT_TIMEOUT_MS = 30_000;

/** api.md §3.4: the app MUST use a read timeout of at least 10 minutes for finalise. */
export const FINALISE_TIMEOUT_MS = 10 * 60_000;

/** Searches and people: a model may have to be loaded first. */
export const AI_TIMEOUT_MS = 90_000;

export interface ApiClientOptions {
  /** The server origin, as returned by `parseServerAddress` (no trailing slash). */
  baseUrl: string;
  /** Returns the device token for `baseUrl`, or null when this phone isn't paired with it. */
  getToken?: () => Promise<string | null>;
  /** Injected for tests. Defaults to the global fetch. */
  fetchImpl?: typeof fetch;
  /** api.md §2.1: `qmember-app/<versionName> (android; api v1)`. See `userAgentFor`. */
  userAgent?: string;
  timeoutMs?: number;
  /** Never set below FINALISE_TIMEOUT_MS outside tests. */
  finaliseTimeoutMs?: number;
}

export interface FinaliseResult {
  /** True for 201 (a new memory), false for 200 (the archive already had these bytes). */
  created: boolean;
  memory: Memory;
}

export interface ApiClient {
  readonly baseUrl: string;
  /** §3.1, no auth. */
  health(): Promise<Health>;
  /** §3.2, no auth. Send the code as typed or normalised; never log it. */
  pair(request: PairRequest): Promise<PairResponse>;
  /** §3.5, bearer auth. Every memory, removed ones included. */
  listMemories(): Promise<MemoryList>;
  /** §3.4, bearer auth. Safe to retry with the same body. */
  finalise(request: FinaliseRequest): Promise<FinaliseResult>;
  /** Who this phone belongs to (feature `members`). */
  me(): Promise<Me>;
  /** Every active member, for sharing an album (feature `members`). */
  listMembers(): Promise<Member[]>;
  /** Albums the caller can see (feature `albums`). */
  listAlbums(): Promise<AlbumList>;
  createAlbum(album: NewAlbum): Promise<Album>;
  getAlbum(id: string): Promise<Album>;
  updateAlbum(id: string, patch: AlbumPatch): Promise<Album>;
  addToAlbum(albumId: string, memoryId: string): Promise<Album>;
  removeFromAlbum(albumId: string, memoryId: string): Promise<Album>;
  /** §3.12, feature `memory_edit`: writing on the back. */
  updateMemory(id: string, patch: MemoryPatch): Promise<Memory>;
  /** §3.14, feature `labels`: the server draws every label (ADR 0014). 1 to 48 at a time. */
  renderLabels(labels: LabelSpec[]): Promise<RenderedLabel[]>;
  /** §3.15: this member's sheet in progress. */
  getSheet(): Promise<Sheet>;
  putSheet(sheet: Sheet): Promise<Sheet>;
  /** §3.16: the page to hand to the printer; records nothing. */
  renderPrint(request: PrintRequest): Promise<PrintPage>;
  /** §3.16: it came out of the printer. Freezes the slugs. */
  recordPrint(request: PrintRequest & { slugs: string[]; note?: string; shelf_id?: string }): Promise<Print>;
  listPrints(): Promise<Print[]>;
  updatePrint(id: string, patch: { note?: string; shelf_id?: string }): Promise<Print>;
  /** The stored page of an earlier print, to print it again. */
  printHtml(id: string): Promise<string>;
  /** §3.17, feature `ai`: what is processed, by which models, how far it is. */
  aiStatus(): Promise<AiStatus>;
  /** The archive's owner only. */
  saveAiSettings(settings: AiSettings): Promise<AiStatus>;
  /** Whether faces may be found in what this member uploaded; off also deletes them. */
  setMyFaces(on: boolean): Promise<AiStatus>;
  /** Search by meaning, or what looks like a memory (`like`). */
  aiSearch(query: { q: string } | { like: string }, options?: { model?: string; limit?: number }): Promise<AiHits>;
  aiPeople(options?: { model?: string; maxDistance?: number; minFaces?: number }): Promise<AiPeople>;
  /** Says who these faces are; answers with the memories that now carry the name. */
  namePerson(name: string, faces: string[]): Promise<Memory[]>;
  unnamePerson(id: string): Promise<void>;
  /** Asks for one title per model. They arrive in `listDrafts`. */
  askDrafts(memoryId: string, request: DraftRequest): Promise<Draft[]>;
  listDrafts(memoryId: string): Promise<Draft[]>;
  /** Accepting writes the title, as it is or as changed. */
  decideDraft(memoryId: string, draftId: string, verdict: { state: 'accepted' | 'dismissed'; title?: string }): Promise<Memory>;
}

export function userAgentFor(appVersion: string): string {
  return `qmember-app/${appVersion} (android; api v1)`;
}

interface RequestOptions {
  auth: boolean;
  body?: unknown;
  timeoutMs: number;
}

interface RawResponse {
  status: number;
  data: unknown;
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function parseRetryAfter(value: string | null): number | null {
  if (value === null) return null;
  const trimmed = value.trim();
  return /^\d+$/.test(trimmed) ? Number.parseInt(trimmed, 10) : null;
}

/** §2.2. Falls back to a code-less ApiError when the body isn't the JSON error shape. */
function toApiError(status: number, bodyText: string, retryAfter: string | null): ApiError {
  let code: string | null = null;
  let message = `HTTP ${status}`;
  let details: Record<string, unknown> = {};
  try {
    const body: unknown = JSON.parse(bodyText);
    if (isObject(body) && isObject(body.error) && typeof body.error.code === 'string') {
      code = body.error.code;
      if (typeof body.error.message === 'string') message = body.error.message;
      if (isObject(body.error.details)) details = body.error.details;
    }
  } catch {
    // Not JSON, e.g. a text/plain answer from a proxy. Act on the status code.
  }
  return new ApiError(status, code, message, details, parseRetryAfter(retryAfter));
}

function invalid(status: number, what: string): InvalidResponseError {
  return new InvalidResponseError(status, `The server's ${what} response does not match API v1.`);
}

function checkHealth(status: number, data: unknown): Health {
  if (
    !isObject(data) ||
    typeof data.api_version !== 'string' ||
    typeof data.server_version !== 'string' ||
    typeof data.viewer_base_url !== 'string' ||
    !Array.isArray(data.features) ||
    !data.features.every((f) => typeof f === 'string') ||
    !isObject(data.uploads) ||
    typeof data.uploads.accepting !== 'boolean' ||
    typeof data.uploads.max_upload_bytes !== 'number' ||
    typeof data.uploads.available_bytes !== 'number'
  ) {
    throw invalid(status, 'health');
  }
  return data as unknown as Health;
}

function checkPair(status: number, data: unknown): PairResponse {
  if (
    !isObject(data) ||
    typeof data.token !== 'string' ||
    data.token === '' ||
    !isObject(data.device) ||
    typeof data.device.id !== 'string' ||
    typeof data.viewer_base_url !== 'string' ||
    (data.member !== undefined && !isMember(data.member))
  ) {
    throw invalid(status, 'pairing');
  }
  return data as unknown as PairResponse;
}

function isMemory(value: unknown): value is Memory {
  return (
    isObject(value) &&
    typeof value.id === 'string' &&
    typeof value.slug === 'string' &&
    typeof value.kind === 'string' &&
    typeof value.title === 'string' &&
    typeof value.sha256 === 'string' &&
    isObject(value.link_state) &&
    typeof value.link_state.state === 'string' &&
    isObject(value.paths) &&
    typeof value.paths.media === 'string'
  );
}

function isMember(value: unknown): value is Member {
  return isObject(value) && typeof value.handle === 'string' && typeof value.display_name === 'string' && typeof value.role === 'string';
}

function isAlbum(value: unknown): value is Album {
  return (
    isObject(value) &&
    typeof value.id === 'string' &&
    typeof value.title === 'string' &&
    typeof value.owner === 'string' &&
    Array.isArray(value.shared_with) &&
    value.shared_with.every((h) => typeof h === 'string') &&
    Array.isArray(value.memory_ids) &&
    value.memory_ids.every((m) => typeof m === 'string')
  );
}

function checkAlbum(status: number, data: unknown): Album {
  if (!isObject(data) || !isAlbum(data.group)) throw invalid(status, 'album');
  return data.group;
}

function isPrint(value: unknown): value is Print {
  return (
    isObject(value) &&
    typeof value.id === 'string' &&
    typeof value.printed_at === 'string' &&
    Array.isArray(value.items) &&
    value.items.every((i) => isObject(i) && isObject(i.target) && typeof i.target.id === 'string')
  );
}

function checkPrint(status: number, data: unknown): Print {
  if (!isObject(data) || !isPrint(data.print)) throw invalid(status, 'print');
  return data.print;
}

function checkSheet(status: number, data: unknown): Sheet {
  if (
    !isObject(data) ||
    !Array.isArray(data.items) ||
    !data.items.every((i) => isObject(i) && isObject(i.target) && typeof i.target.id === 'string') ||
    typeof data.format !== 'string' ||
    typeof data.paper !== 'string'
  ) {
    throw invalid(status, 'sheet');
  }
  return data as unknown as Sheet;
}

function checkAiStatus(status: number, data: unknown): AiStatus {
  const task = (t: unknown) => isObject(t) && typeof t.on === 'boolean' && typeof t.model === 'string' && Array.isArray(t.compare);
  if (
    !isObject(data) ||
    typeof data.reachable !== 'boolean' ||
    !isObject(data.settings) ||
    !task(data.settings.embed) ||
    !task(data.settings.faces) ||
    !task(data.settings.describe) ||
    !Array.isArray(data.models) ||
    !data.models.every((m) => isObject(m) && typeof m.id === 'string' && typeof m.task === 'string' && typeof m.name === 'string')
  ) {
    throw invalid(status, 'processing');
  }
  return data as unknown as AiStatus;
}

function checkDrafts(status: number, data: unknown): Draft[] {
  if (!isObject(data) || !Array.isArray(data.drafts) || !data.drafts.every((d) => isObject(d) && typeof d.id === 'string' && typeof d.model === 'string' && typeof d.state === 'string')) {
    throw invalid(status, 'draft list');
  }
  return data.drafts as unknown as Draft[];
}

/** A query string from what is set; built by hand, because React Native's URLSearchParams is incomplete. */
function queryOf(values: Record<string, string | number | undefined>): string {
  return Object.entries(values)
    .filter(([, v]) => v !== undefined)
    .map(([k, v]) => `${k}=${encodeURIComponent(String(v))}`)
    .join('&');
}

/** Path segments from the server (IDs) are encoded, so an odd value can't change the route. */
function seg(value: string): string {
  return encodeURIComponent(value);
}

function checkMemoryList(status: number, data: unknown): MemoryList {
  if (!isObject(data) || !Array.isArray(data.memories) || !data.memories.every(isMemory)) {
    throw invalid(status, 'memory list');
  }
  return data as unknown as MemoryList;
}

export function createApiClient(options: ApiClientOptions): ApiClient {
  const baseUrl = options.baseUrl.replace(/\/+$/, '');
  const fetchImpl = options.fetchImpl ?? fetch;
  const timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS;
  const finaliseTimeoutMs = options.finaliseTimeoutMs ?? FINALISE_TIMEOUT_MS;

  async function request(method: string, path: string, opts: RequestOptions): Promise<RawResponse> {
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (options.userAgent) headers['User-Agent'] = options.userAgent;
    if (opts.auth) {
      const token = options.getToken ? await options.getToken() : null;
      if (!token) throw new NotPairedError();
      headers.Authorization = `Bearer ${token}`;
    }
    let body: string | undefined;
    if (opts.body !== undefined) {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(opts.body);
    }

    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), opts.timeoutMs);
    try {
      let response: Response;
      let text: string;
      try {
        response = await fetchImpl(`${baseUrl}${API_PREFIX}/${path}`, {
          method,
          headers,
          body,
          signal: controller.signal,
          // Expo's native fetch supports both: no cookie jar, and a redirect fails the request.
          credentials: 'omit',
          // No /api/v1 endpoint redirects. Refusing redirects keeps the token on this origin.
          redirect: 'error',
        });
        text = await response.text();
      } catch {
        throw new NetworkError(controller.signal.aborted ? 'timeout' : 'unreachable');
      }
      if (!response.ok) {
        throw toApiError(response.status, text, response.headers.get('Retry-After'));
      }
      let data: unknown;
      try {
        data = text === '' ? undefined : JSON.parse(text);
      } catch {
        throw new InvalidResponseError(response.status, 'The server sent a response that is not JSON.');
      }
      return { status: response.status, data };
    } finally {
      clearTimeout(timer);
    }
  }

  return {
    baseUrl,

    async health() {
      const { status, data } = await request('GET', 'health', { auth: false, timeoutMs });
      return checkHealth(status, data);
    },

    async pair(pairRequest) {
      const { status, data } = await request('POST', 'devices/pair', {
        auth: false,
        body: pairRequest,
        timeoutMs,
      });
      return checkPair(status, data);
    },

    async listMemories() {
      const { status, data } = await request('GET', 'memories', { auth: true, timeoutMs });
      return checkMemoryList(status, data);
    },

    async finalise(finaliseRequest) {
      const { status, data } = await request('POST', 'memories', {
        auth: true,
        body: finaliseRequest,
        timeoutMs: finaliseTimeoutMs,
      });
      if (!isObject(data) || !isMemory(data.memory)) {
        throw invalid(status, 'finalise');
      }
      return { created: status === 201, memory: data.memory };
    },

    async me() {
      const { status, data } = await request('GET', 'me', { auth: true, timeoutMs });
      if (!isObject(data) || !isMember(data.member) || !isObject(data.device)) throw invalid(status, 'me');
      return data as unknown as Me;
    },

    async listMembers() {
      const { status, data } = await request('GET', 'members', { auth: true, timeoutMs });
      if (!isObject(data) || !Array.isArray(data.members) || !data.members.every(isMember)) {
        throw invalid(status, 'member list');
      }
      return data.members;
    },

    async listAlbums() {
      const { status, data } = await request('GET', 'groups', { auth: true, timeoutMs });
      if (!isObject(data) || !Array.isArray(data.groups) || !data.groups.every(isAlbum)) {
        throw invalid(status, 'album list');
      }
      return { count: data.groups.length, groups: data.groups };
    },

    async createAlbum(album) {
      const { status, data } = await request('POST', 'groups', { auth: true, body: album, timeoutMs });
      return checkAlbum(status, data);
    },

    async getAlbum(id) {
      const { status, data } = await request('GET', `groups/${seg(id)}`, { auth: true, timeoutMs });
      return checkAlbum(status, data);
    },

    async updateAlbum(id, patch) {
      const { status, data } = await request('PATCH', `groups/${seg(id)}`, { auth: true, body: patch, timeoutMs });
      return checkAlbum(status, data);
    },

    async addToAlbum(albumId, memoryId) {
      const { status, data } = await request('PUT', `groups/${seg(albumId)}/memories/${seg(memoryId)}`, {
        auth: true,
        timeoutMs,
      });
      return checkAlbum(status, data);
    },

    async removeFromAlbum(albumId, memoryId) {
      const { status, data } = await request('DELETE', `groups/${seg(albumId)}/memories/${seg(memoryId)}`, {
        auth: true,
        timeoutMs,
      });
      return checkAlbum(status, data);
    },

    async updateMemory(id, patch) {
      const { status, data } = await request('PATCH', `memories/${seg(id)}`, { auth: true, body: patch, timeoutMs });
      if (!isObject(data) || !isMemory(data.memory)) throw invalid(status, 'memory');
      return data.memory;
    },

    async renderLabels(labels) {
      const { status, data } = await request('POST', 'labels/render', { auth: true, body: { labels }, timeoutMs });
      if (
        !isObject(data) ||
        !Array.isArray(data.labels) ||
        data.labels.length !== labels.length ||
        !data.labels.every((l) => isObject(l) && typeof l.svg === 'string' && typeof l.width_mm === 'number' && typeof l.height_mm === 'number')
      ) {
        throw invalid(status, 'label');
      }
      return data.labels as unknown as RenderedLabel[];
    },

    async getSheet() {
      const { status, data } = await request('GET', 'me/sheet', { auth: true, timeoutMs });
      return checkSheet(status, data);
    },

    async putSheet(sheet) {
      const { status, data } = await request('PUT', 'me/sheet', { auth: true, body: sheet, timeoutMs });
      return checkSheet(status, data);
    },

    async renderPrint(print) {
      const { status, data } = await request('POST', 'prints/render', { auth: true, body: print, timeoutMs });
      if (!isObject(data) || typeof data.html !== 'string' || !Array.isArray(data.slugs)) throw invalid(status, 'print page');
      return data as unknown as PrintPage;
    },

    async recordPrint(print) {
      const { status, data } = await request('POST', 'prints', { auth: true, body: print, timeoutMs });
      return checkPrint(status, data);
    },

    async listPrints() {
      const { status, data } = await request('GET', 'prints', { auth: true, timeoutMs });
      if (!isObject(data) || !Array.isArray(data.prints) || !data.prints.every(isPrint)) throw invalid(status, 'print list');
      return data.prints;
    },

    async updatePrint(id, patch) {
      const { status, data } = await request('PATCH', `prints/${seg(id)}`, { auth: true, body: patch, timeoutMs });
      return checkPrint(status, data);
    },

    async printHtml(id) {
      const { status, data } = await request('GET', `prints/${seg(id)}/html`, { auth: true, timeoutMs });
      if (!isObject(data) || typeof data.html !== 'string') throw invalid(status, 'print page');
      return data.html;
    },

    async aiStatus() {
      const { status, data } = await request('GET', 'ai', { auth: true, timeoutMs });
      return checkAiStatus(status, data);
    },

    async saveAiSettings(settings) {
      const { status, data } = await request('PUT', 'ai/settings', { auth: true, body: settings, timeoutMs });
      return checkAiStatus(status, data);
    },

    async setMyFaces(on) {
      const { status, data } = await request('PUT', 'ai/me', { auth: true, body: { faces: on }, timeoutMs });
      return checkAiStatus(status, data);
    },

    async aiSearch(query, options = {}) {
      // The first search after a pause loads a model from disk.
      const { status, data } = await request('GET', `ai/search?${queryOf({ ...query, model: options.model, limit: options.limit })}`, { auth: true, timeoutMs: Math.max(timeoutMs, AI_TIMEOUT_MS) });
      if (!isObject(data) || !Array.isArray(data.results) || !data.results.every((r) => isObject(r) && typeof r.memory_id === 'string' && typeof r.score === 'number')) {
        throw invalid(status, 'search');
      }
      return data as unknown as AiHits;
    },

    async aiPeople(options = {}) {
      const query = queryOf({ model: options.model, max_distance: options.maxDistance, min_faces: options.minFaces });
      const { status, data } = await request('GET', `ai/people${query === '' ? '' : `?${query}`}`, { auth: true, timeoutMs: Math.max(timeoutMs, AI_TIMEOUT_MS) });
      const face = (f: unknown) => isObject(f) && typeof f.id === 'string' && typeof f.memory_id === 'string' && Array.isArray(f.box) && f.box.length === 4 && f.box.every((x) => typeof x === 'number');
      if (!isObject(data) || !Array.isArray(data.groups) || !data.groups.every((g) => isObject(g) && Array.isArray(g.faces) && g.faces.length > 0 && g.faces.every(face))) {
        throw invalid(status, 'people');
      }
      return data as unknown as AiPeople;
    },

    async namePerson(name, faces) {
      const { status, data } = await request('POST', 'ai/people', { auth: true, body: { name, faces }, timeoutMs: Math.max(timeoutMs, AI_TIMEOUT_MS) });
      return checkMemoryList(status, data).memories;
    },

    async unnamePerson(id) {
      await request('DELETE', `ai/people/${seg(id)}`, { auth: true, timeoutMs });
    },

    async askDrafts(memoryId, draft) {
      const { status, data } = await request('POST', `memories/${seg(memoryId)}/drafts`, { auth: true, body: draft, timeoutMs });
      return checkDrafts(status, data);
    },

    async listDrafts(memoryId) {
      const { status, data } = await request('GET', `memories/${seg(memoryId)}/drafts`, { auth: true, timeoutMs });
      return checkDrafts(status, data);
    },

    async decideDraft(memoryId, draftId, verdict) {
      const { status, data } = await request('PUT', `memories/${seg(memoryId)}/drafts/${seg(draftId)}/verdict`, { auth: true, body: verdict, timeoutMs });
      if (!isObject(data) || !isMemory(data.memory)) throw invalid(status, 'memory');
      return data.memory;
    },
  };
}
