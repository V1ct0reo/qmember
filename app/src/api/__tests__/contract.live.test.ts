// Live contract test: src/api, the app's real API client, against a real qmember server.
// docs/architecture/api.md is the one contract between server/ and app/ (ADR 0004); the unit
// tests next to this file check the client against api.md's examples with a mocked fetch, the
// server's tests check the server against api.md, and this test checks that the two agree.
//
// Skipped unless QMEMBER_CONTRACT_ADMIN_URL is set. Run it with scripts/contract-test.sh at the
// repository root: it builds and starts the server on a temporary data root, mints a pairing
// code with the admin CLI, makes a clip with ffmpeg, and runs this file with
// jest.contract.config.js, which keeps Node's fetch (the default config's jest-expo setup
// replaces fetch with a stub).
//
//   QMEMBER_CONTRACT_ADMIN_URL     the admin plane's origin, e.g. http://127.0.0.1:41234
//   QMEMBER_CONTRACT_PAIRING_CODE  an unused pairing code, as `qmember admin pairing-code` prints it
//   QMEMBER_CONTRACT_CLIP          path to a small MP4 (video + audio) that ffprobe accepts
//   QMEMBER_CONTRACT_PHOTO         path to a small JPEG (ADR 0024)
//
// The tus requests (api.md §3.3) are plain fetch calls: in the app, the native upload module
// speaks tus, not this client. The tests run in order and share state, like the app's path in
// api.md §5.

import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';

import {
  ApiError,
  appActionFor,
  createApiClient,
  formatRecordedDate,
  isPlayable,
  playbackKind,
  normalisePairingCode,
  parseServerAddress,
  resolveViewerUrl,
  userAgentFor,
  type ApiClient,
  type Health,
  type Memory,
} from '..';
import { addItems, INKS, keyOf, LABEL_COLOURS, latestPrints, TEMPLATES } from '../../model/sheet';
import { datePatch, draftLabel, draftOf } from '../../model/time';
import { TOKEN as UNKNOWN_TOKEN } from './fixtures';

const ADMIN_URL = process.env.QMEMBER_CONTRACT_ADMIN_URL ?? '';
const describeLive = ADMIN_URL !== '' ? describe : describe.skip;

/** A debug build: plain HTTP to the one configured host (api.md §1.2). */
const DEV = { allowCleartext: true };

const RECORDED_AT = '2026-12-12T15:04:12+01:00';
// Not ASCII, and with a comma: Upload-Metadata values are base64 of UTF-8 text (§3.3).
const FILENAME = 'Winterabend, Großvater – 1963.mp4';
const TITLE = 'Grandpa tells the 1963 winter story';
const NOTE = 'Recorded in the garden after Sunday lunch.';

const ULID = /^[0-9A-HJKMNP-TV-Z]{26}$/;
const TIMESTAMP = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[+-]\d{2}:\d{2}$/; // §2.1, as emitted

jest.setTimeout(60_000);

function sha256Hex(bytes: Uint8Array): string {
  return createHash('sha256').update(bytes).digest('hex');
}

function b64(text: string): string {
  return Buffer.from(text, 'utf8').toString('base64');
}

function requiredEnv(name: string): string {
  const value = process.env[name];
  if (!value) throw new Error(`${name} is not set: run scripts/contract-test.sh`);
  return value;
}

/** The still pictures appear in the background, whenever they are ready (§3.13). */
function withoutPoster(m: Memory): Memory {
  const { poster: _poster, paths: { poster: _p, thumb: _t, ...paths }, ...rest } = m;
  return { ...rest, paths };
}

/** Awaits a rejection and returns it as an ApiError. */
async function apiError(promise: Promise<unknown>): Promise<ApiError> {
  try {
    await promise;
  } catch (error) {
    if (error instanceof ApiError) return error;
    throw error;
  }
  throw new Error('expected an ApiError');
}

describeLive('contract: the app client against a real server (api.md)', () => {
  let origin: string;
  let clip: Uint8Array<ArrayBuffer>;
  let sha: string;
  let token: string | null = null;
  let client: ApiClient;
  let health: Health;
  let uploadUrl: string;
  let uploadId: string;
  let half: number;
  let memory: Memory;

  /** A tus request (§3.3) with the device token. The body is read, so the socket is freed. */
  async function tus(
    method: string,
    url: string,
    headers: Record<string, string> = {},
    body?: Uint8Array<ArrayBuffer>,
  ): Promise<Response> {
    const response = await fetch(url, {
      method,
      headers: { Authorization: `Bearer ${token}`, 'Tus-Resumable': '1.0.0', ...headers },
      body,
      redirect: 'error',
    });
    await response.arrayBuffer();
    return response;
  }

  /** tus creation of the whole clip; returns the upload URL, resolved against the request. */
  async function createUpload(): Promise<string> {
    const creationUrl = `${origin}/api/v1/uploads`;
    const response = await tus('POST', creationUrl, {
      'Upload-Length': String(clip.length),
      'Upload-Metadata': [
        `sha256 ${b64(sha)}`,
        `recorded_at ${b64(RECORDED_AT)}`,
        `recorded_at_precision ${b64('exact')}`,
        `filename ${b64(FILENAME)}`,
      ].join(','),
    });
    expect(response.status).toBe(201);
    expect(response.headers.get('Tus-Resumable')).toBe('1.0.0');
    const location = response.headers.get('Location');
    expect(location).toBeTruthy();
    // §3.3: Location may be absolute or relative; the app resolves it against the request URL.
    return new URL(location as string, creationUrl).href;
  }

  async function patch(url: string, offset: number, end: number): Promise<Response> {
    return tus(
      'PATCH',
      url,
      { 'Content-Type': 'application/offset+octet-stream', 'Upload-Offset': String(offset) },
      clip.slice(offset, end),
    );
  }

  beforeAll(async () => {
    // The app's own parsing of the server address the user types in.
    origin = parseServerAddress(ADMIN_URL, DEV);
    // Under the default Jest config, fetch is jest-expo's stub and every call "fails"
    // confusingly. Say so up front.
    const probe = await fetch(`${origin}/api/v1/health`);
    await probe.arrayBuffer();
    if (probe.status !== 200) {
      throw new Error(
        `GET /api/v1/health gave status ${String(probe.status)}. Run this file with ` +
          'jest.contract.config.js (scripts/contract-test.sh), whose fetch is Node\'s.',
      );
    }
    clip = new Uint8Array(readFileSync(requiredEnv('QMEMBER_CONTRACT_CLIP')));
    sha = sha256Hex(clip);
    half = Math.floor(clip.length / 2);
    expect(half).toBeGreaterThan(100);
    client = createApiClient({
      baseUrl: origin,
      getToken: async () => token,
      userAgent: userAgentFor('0.0.0-contract'),
    });
  });

  test('health (§3.1): a complete M1 server, and a viewer address the app accepts', async () => {
    health = await client.health();

    expect(health.status).toBe('ok');
    expect(health.api_version).toBe('v1');
    expect(health.server_version).not.toBe('');
    expect(health.features).toEqual(expect.arrayContaining(['pairing', 'uploads', 'memories']));
    expect(health.uploads.accepting).toBe(true);
    expect(health.uploads.max_upload_bytes).toBeGreaterThanOrEqual(clip.length);
    expect(health.uploads.available_bytes).toBeGreaterThanOrEqual(clip.length);
    // §1.2: derived from the request's Host, so the same host as the admin plane, the viewer
    // port, and no trailing slash. The app's same-host cleartext rule must accept it.
    const viewer = new URL(health.viewer_base_url);
    expect(viewer.hostname).toBe(new URL(origin).hostname);
    expect(viewer.port).not.toBe(new URL(origin).port);
    expect(health.viewer_base_url.endsWith('/')).toBe(false);
    expect(() => resolveViewerUrl(health.viewer_base_url, '/m/x/media', origin, DEV)).not.toThrow();
  });

  test('pairing (§3.2) with the code from the admin CLI; the code is single-use', async () => {
    const code = requiredEnv('QMEMBER_CONTRACT_PAIRING_CODE');
    // The app's normalisation accepts what the admin CLI shows.
    expect(normalisePairingCode(code)).not.toBeNull();

    const paired = await client.pair({ code, device_name: 'Contract test' });
    expect(paired.token).toMatch(/^qmd_[A-Za-z0-9_-]{43}$/);
    expect(paired.device.id).toMatch(ULID);
    expect(paired.device.name).toBe('Contract test');
    expect(paired.device.paired_at).toMatch(TIMESTAMP);
    expect(paired.viewer_base_url).toBe(health.viewer_base_url);
    token = paired.token;

    const again = await apiError(client.pair({ code, device_name: 'Contract test' }));
    expect(again.status).toBe(401);
    expect(again.code).toBe('pairing_code_invalid');
    expect(appActionFor(again)).toBe('retype_code');
  });

  test('tus discovery (§3.3): OPTIONS without a token', async () => {
    const response = await fetch(`${origin}/api/v1/uploads`, { method: 'OPTIONS' });
    await response.arrayBuffer();
    expect([200, 204]).toContain(response.status);
    expect(response.headers.get('Tus-Version')?.split(',').map((v) => v.trim())).toContain('1.0.0');
    const extensions = (response.headers.get('Tus-Extension') ?? '').split(',').map((v) => v.trim());
    expect(extensions).toEqual(expect.arrayContaining(['creation', 'termination']));
    expect(response.headers.get('Tus-Max-Size')).toBe(String(health.uploads.max_upload_bytes));
  });

  test('tus creation (§3.3) with the file facts in Upload-Metadata', async () => {
    uploadUrl = await createUpload();
    uploadId = new URL(uploadUrl).pathname.split('/').pop() ?? '';
    // Opaque, URL-safe, at most 64 characters.
    expect(uploadId).toMatch(/^[A-Za-z0-9._~-]{1,64}$/);
    expect(new URL(uploadUrl).origin).toBe(origin);
  });

  test('first PATCH, HEAD for the offset; finalise before the end is 409 upload_incomplete', async () => {
    const first = await patch(uploadUrl, 0, half);
    expect(first.status).toBe(204);
    expect(first.headers.get('Upload-Offset')).toBe(String(half));

    const head = await tus('HEAD', uploadUrl);
    expect(head.status).toBe(200);
    expect(head.headers.get('Upload-Offset')).toBe(String(half));
    expect(head.headers.get('Upload-Length')).toBe(String(clip.length));
    expect(head.headers.get('Cache-Control')).toContain('no-store');

    // §2.3: the error carries the offset, and the app resumes.
    const early = await apiError(client.finalise({ upload_id: uploadId, sha256: sha }));
    expect(early.status).toBe(409);
    expect(early.code).toBe('upload_incomplete');
    expect(early.details).toEqual(expect.objectContaining({ offset: half, length: clip.length }));
    expect(appActionFor(early)).toBe('resume_upload');
  });

  test('second PATCH from the offset HEAD reported completes the upload', async () => {
    const head = await tus('HEAD', uploadUrl);
    const offset = Number(head.headers.get('Upload-Offset'));
    expect(offset).toBe(half);

    const rest = await patch(uploadUrl, offset, clip.length);
    expect(rest.status).toBe(204);
    expect(rest.headers.get('Upload-Offset')).toBe(String(clip.length));
  });

  test('finalise (§3.4) through the client: 201 and the memory object of §3.6', async () => {
    const result = await client.finalise({ upload_id: uploadId, sha256: sha, title: TITLE, note: NOTE });
    expect(result.created).toBe(true);
    memory = result.memory;

    const slug = memory.slug;
    expect(slug).toMatch(/^20261212-[0-9A-HJKMNP-TV-Z]{13}$/); // the date in recorded_at's offset
    expect(memory).toEqual({
      poster: null, // made shortly after (§3.13)
      id: expect.stringMatching(ULID),
      slug,
      kind: 'video',
      content_type: 'video/mp4',
      title: TITLE,
      note: NOTE,
      recorded_at: RECORDED_AT,
      recorded_at_precision: 'exact',
      duration_seconds: expect.any(Number),
      size_bytes: clip.length,
      sha256: sha,
      original_filename: FILENAME,
      ingested_at: expect.stringMatching(TIMESTAMP),
      uploaded_by: 'owner',
      groups: [],
      link_state: { state: 'active', changed_at: expect.stringMatching(TIMESTAMP) },
      backed_up_at: null,
      paths: { page: `/m/${slug}`, media: `/m/${slug}/media`, original: `/m/${slug}/original` },
    });
    expect(isPlayable(memory)).toBe(true);
    expect(formatRecordedDate(memory)).toBe('12 December 2026');

    // Finalise consumed the upload (§3.3: 404 or 410 means it is gone).
    expect([404, 410]).toContain((await tus('HEAD', uploadUrl)).status);
  });

  test('the list (§3.5) holds the new memory, unchanged', async () => {
    const list = await client.listMemories();
    expect(list.count).toBe(list.memories.length);
    const ids = list.memories.map((m) => m.id);
    expect([...ids].sort()).toEqual(ids); // ordered by id
    expect(withoutPoster(list.memories.find((m) => m.id === memory.id)!)).toEqual(withoutPoster(memory));
  });

  test('playback (§3.7): viewer_base_url + paths.media, no token, Range requests', async () => {
    const url = resolveViewerUrl(health.viewer_base_url, memory.paths.media, client.baseUrl, DEV);

    const whole = await fetch(url);
    expect(whole.status).toBe(200);
    expect(whole.headers.get('Content-Type')).toBe('video/mp4');
    expect(whole.headers.get('Accept-Ranges')).toBe('bytes');
    expect(whole.headers.get('ETag')).toBe(`"${sha}"`);
    expect(sha256Hex(new Uint8Array(await whole.arrayBuffer()))).toBe(sha);

    // A range across the boundary of the two PATCHes.
    const from = half - 50;
    const to = half + 49;
    const ranged = await fetch(url, { headers: { Range: `bytes=${from}-${to}` } });
    expect(ranged.status).toBe(206);
    expect(ranged.headers.get('Content-Range')).toBe(`bytes ${from}-${to}/${clip.length}`);
    expect(new Uint8Array(await ranged.arrayBuffer())).toEqual(clip.slice(from, to + 1));
  });

  test('finalise is idempotent by sha256 (§3.4 step 2): a retry, and a second upload of the same bytes', async () => {
    // A retry after a timeout: the upload is already consumed. 200, the same memory; the new
    // title is ignored.
    const retry = await client.finalise({ upload_id: uploadId, sha256: sha, title: 'Another title' });
    expect(retry.created).toBe(false);
    expect(withoutPoster(retry.memory)).toEqual(withoutPoster(memory));

    // The same file uploaded again (e.g. after HEAD said the upload was gone): 200, the same
    // memory, and the server deletes the new upload.
    const secondUrl = await createUpload();
    expect(secondUrl).not.toBe(uploadUrl);
    expect((await patch(secondUrl, 0, clip.length)).status).toBe(204);
    const secondId = new URL(secondUrl).pathname.split('/').pop() ?? '';
    const second = await client.finalise({ upload_id: secondId, sha256: sha, title: 'Another title' });
    expect(second.created).toBe(false);
    expect(withoutPoster(second.memory)).toEqual(withoutPoster(memory));
    expect([404, 410]).toContain((await tus('HEAD', secondUrl)).status);

    const list = await client.listMemories();
    expect(list.memories.filter((m) => m.sha256 === sha).map(withoutPoster)).toEqual([withoutPoster(memory)]);
  });

  test('photos and documents (ADR 0024): a JPEG and a PDF become image and document memories', async () => {
    expect(health.features).toEqual(expect.arrayContaining(['images', 'documents']));
    const pdf = new TextEncoder().encode('%PDF-1.4\n1 0 obj << >> endobj\ntrailer << >>\n%%EOF\n');
    const files = [
      { bytes: new Uint8Array(readFileSync(requiredEnv('QMEMBER_CONTRACT_PHOTO'))), name: 'IMG_0001.jpg', kind: 'image', type: 'image/jpeg', shown: 'image' },
      { bytes: pdf, name: 'Letter from 1952.pdf', kind: 'document', type: 'application/pdf', shown: 'document' },
    ];
    for (const f of files) {
      const fileSha = sha256Hex(f.bytes);
      const creationUrl = `${origin}/api/v1/uploads`;
      const created = await tus('POST', creationUrl, {
        'Upload-Length': String(f.bytes.length),
        'Upload-Metadata': [`sha256 ${b64(fileSha)}`, `recorded_at_precision ${b64('unknown')}`, `filename ${b64(f.name)}`].join(','),
      });
      expect(created.status).toBe(201);
      const url = new URL(created.headers.get('Location') as string, creationUrl).href;
      const sent = await tus('PATCH', url, { 'Content-Type': 'application/offset+octet-stream', 'Upload-Offset': '0' }, f.bytes);
      expect(sent.status).toBe(204);
      const id = new URL(url).pathname.split('/').pop() ?? '';
      const result = await client.finalise({ upload_id: id, sha256: fileSha, title: f.name });
      expect(result.created).toBe(true);
      const m = result.memory;
      expect(m.kind).toBe(f.kind);
      expect(m.content_type).toBe(f.type);
      expect(m.duration_seconds).toBeUndefined();
      expect(playbackKind(m)).toBe(f.shown);

      const media = await fetch(resolveViewerUrl(health.viewer_base_url, m.paths.media, client.baseUrl, DEV));
      expect(media.status).toBe(200);
      expect(media.headers.get('Content-Type')).toBe(f.type);
      expect(sha256Hex(new Uint8Array(await media.arrayBuffer()))).toBe(fileSha);
    }
  });

  test('writing on the back (ADR 0025, §3.12): words, a season, people and tags; the slug follows the date', async () => {
    expect(health.features).toEqual(expect.arrayContaining(['memory_edit', 'posters', 'shelves', 'labels']));
    const draft = { level: 'season' as const, year: 1987, month: 5, day: 1, season: 1 };
    const changed = await client.updateMemory(memory.id, {
      title: 'The green canoe', note: 'Paul paddled.', people: ['Ruth', 'Paul'], tags: ['Lake', 'boat'], ...datePatch(draft),
    });
    expect(changed).toMatchObject({
      id: memory.id, title: 'The green canoe', note: 'Paul paddled.', note_by: 'owner', people: ['Ruth', 'Paul'], tags: ['lake', 'boat'],
      recorded_at_precision: 'month', date_label: 'Summer 1987',
    });
    expect(draftLabel(draftOf(changed))).toBe('Summer 1987');
    // Never printed yet: a new slug with the new date, and the old address is gone.
    expect(changed.slug).toMatch(/^19870600-/);
    expect(changed.paths.media).toContain(changed.slug);
    expect((await fetch(resolveViewerUrl(health.viewer_base_url, memory.paths.page, client.baseUrl, DEV))).status).toBe(404);
    // Only what is sent changes.
    const again = await client.updateMemory(memory.id, { title: 'Low tide' });
    expect(withoutPoster(again)).toEqual({ ...withoutPoster(changed), title: 'Low tide' });
    const bad = await apiError(client.updateMemory(memory.id, { title: 'x'.repeat(201) }));
    expect([bad.status, bad.code]).toEqual([400, 'invalid_request']);
    memory = again;
  });

  test('posters (§3.13): made after the upload, with the size the tiles are laid out by', async () => {
    let ready: Memory | undefined;
    for (let i = 0; i < 100 && !ready; i++) {
      ready = (await client.listMemories()).memories.find((m) => m.id === memory.id && m.poster);
      if (!ready) await new Promise((r) => setTimeout(r, 200));
    }
    expect(ready?.poster).toEqual({ width: 160, height: 120 });
    for (const path of [ready!.paths.poster, ready!.paths.thumb]) {
      const picture = await fetch(resolveViewerUrl(health.viewer_base_url, path!, client.baseUrl, DEV));
      expect([picture.status, picture.headers.get('Content-Type')]).toEqual([200, 'image/jpeg']);
    }
    memory = ready!;
  });

  test('albums on the shelf, and one QR code for a whole album (§3.10, §4.10)', async () => {
    const shared = await client.createAlbum({ title: 'Summers at the lake' });
    expect(shared.shelf).toBeFalsy();
    const shelf = await client.createAlbum({ title: 'The blue album', description: 'Second shelf', shelf: true, source_id: shared.id });
    expect(shelf).toMatchObject({ shelf: true, source_id: shared.id, description: 'Second shelf' });
    await client.addToAlbum(shared.id, memory.id);
    const page = await fetch(`${health.viewer_base_url}/g/${shared.slug}`);
    expect(page.status).toBe(200);
    expect(await page.text()).toContain('Low tide');
  });

  test('an album made on the phone can be sent again (§3.10 `id`), and the original leaves unchanged (ADR 0026)', async () => {
    expect(health.features).toContain('album_ids');
    const id = `01M9QBZ3K4D7N8P2R5S6${String(Date.now() % 1_000_000).padStart(6, '0')}`;
    const made = await client.createAlbum({ title: 'Shared from the gallery', id });
    expect(made).toMatchObject({ id, title: 'Shared from the gallery', memory_ids: [] });
    await client.addToAlbum(id, memory.id);
    expect(await client.createAlbum({ title: 'Shared from the gallery', id })).toMatchObject({ slug: made.slug, memory_ids: [memory.id] });
    expect((await client.listAlbums()).groups.filter((g) => g.id === id)).toHaveLength(1);

    // What sharing to another app fetches: the bytes the archive vouches for.
    const original = await fetch(resolveViewerUrl(health.viewer_base_url, memory.paths.original, client.baseUrl, DEV), { redirect: 'manual' });
    expect(original.status).toBe(200);
    const bytes = Buffer.from(await original.arrayBuffer());
    expect(bytes.length).toBe(memory.size_bytes);
    expect(createHash('sha256').update(bytes).digest('hex')).toBe(memory.sha256);
  });

  test('labels, the sheet and a print (§3.14–§3.16): what the server draws is what is printed and recorded', async () => {
    const target = { scope: 'memory' as const, id: memory.id };
    const looks = TEMPLATES.map((t) => t.look);
    const drawn = await client.renderLabels(looks.map((look) => ({ target, format: 'pocket' as const, look, line: 'He was twelve.' })));
    drawn.forEach((l) => {
      expect(l).toMatchObject({ width_mm: 50, height_mm: 76, problem: null });
      expect(l.svg).toMatch(/^<svg /);
      expect(l.svg).not.toMatch(/<script|<text|href=|url\(/);
    });
    // Every ink on every colour the editor offers has to pass.
    const pairs = INKS.flatMap(([ink]) => LABEL_COLOURS.map(([paper]) => ({ target, format: 'pocket' as const, look: { ...looks[4], ink, paper } })));
    for (let i = 0; i < pairs.length; i += 48) {
      const some = await client.renderLabels(pairs.slice(i, i + 48));
      expect(some.map((l, j) => [l.problem, pairs[i + j].look.ink, pairs[i + j].look.paper]).filter(([problem]) => problem !== null)).toEqual([]);
    }

    const { sheet, added } = addItems(await client.getSheet(), [{ target }]);
    expect(added).toEqual([target]);
    expect(await client.putSheet(sheet)).toEqual(sheet);
    expect(await client.getSheet()).toEqual(sheet);

    const shelf = (await client.listAlbums()).groups.find((g) => g.shelf)!;
    const job = { items: sheet.items, format: sheet.format, look: sheet.look! };
    const page = await client.renderPrint(job);
    expect(page).toMatchObject({ slugs: [memory.slug], pages: 1 });
    expect(await client.listPrints()).toEqual([]); // rendering records nothing
    const stale = await apiError(client.recordPrint({ ...job, slugs: ['20261212-7Q2M9XHP4RT0M'] }));
    expect([stale.status, stale.code]).toEqual([409, 'conflict']);
    const print = await client.recordPrint({ ...job, slugs: page.slugs, note: 'Next to the canoe', shelf_id: shelf.id });
    expect(print).toMatchObject({ note: 'Next to the canoe', printed_by: 'owner', format: 'a4-12' });
    expect(latestPrints(await client.listPrints()).get(keyOf(target))?.print).toEqual(print);
    expect(await client.printHtml(print.id)).toBe(page.html);
    expect((await client.getAlbum(shelf.id)).memory_ids).toEqual([memory.id]);

    // Printed: from now on the date may change, the code may not.
    const later = await client.updateMemory(memory.id, datePatch({ level: 'year', year: 1988, month: 0, day: 1, season: 0 }));
    expect(later.slug).toBe(memory.slug);
    expect(later.date_label).toBeUndefined();
    expect((await client.updatePrint(print.id, { note: '' })).note).toBeUndefined();
  });

  test('errors have the §2.2 shape, and the client maps them to the app action of §2.3', async () => {
    // An unknown device token (the fixtures' made-up one): 401 unauthenticated, re-pair.
    const stranger = createApiClient({ baseUrl: origin, getToken: async () => UNKNOWN_TOKEN });
    const denied = await apiError(stranger.listMemories());
    expect(denied.status).toBe(401);
    expect(denied.code).toBe('unauthenticated');
    expect(denied.message).not.toBe('');
    expect(appActionFor(denied)).toBe('repair');

    // The same request on the wire: JSON, WWW-Authenticate, exactly the §2.2 body.
    const raw = await fetch(`${origin}/api/v1/memories`, {
      headers: { Authorization: `Bearer ${UNKNOWN_TOKEN}` },
    });
    expect(raw.status).toBe(401);
    expect(raw.headers.get('Content-Type')).toMatch(/^application\/json/);
    expect(raw.headers.get('WWW-Authenticate')).toMatch(/^Bearer/);
    const body: unknown = await raw.json();
    expect(body).toEqual({ error: { code: 'unauthenticated', message: expect.any(String) } });

    // Finalise of an upload the server doesn't know, for bytes it doesn't have: start over.
    const unknown = await apiError(
      client.finalise({ upload_id: 'no-such-upload', sha256: sha256Hex(new TextEncoder().encode('absent')) }),
    );
    expect(unknown.status).toBe(404);
    expect(unknown.code).toBe('upload_not_found');
    expect(appActionFor(unknown)).toBe('restart_upload');
  });
});
