import type { PickedFile, UploadStatus } from '../../../modules/qmember-upload';
import {
  buildRequest,
  canUseMobileData,
  filenameOf,
  formatBytes,
  formatDateInput,
  parseDateInput,
  statusText,
  toLocalRfc3339,
} from '../uploads';

const RFC3339 = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}[+-]\d{2}:\d{2}$/;

function status(over: Partial<UploadStatus>): UploadStatus {
  return {
    id: 'a',
    state: 'waiting',
    waitingReason: null,
    failedReason: null,
    bytesSent: 0,
    bytesTotal: 0,
    allowMetered: false,
    sha256: null,
    memoryId: null,
    title: null,
    filename: null,
    createdAt: '2026-12-14T10:00:00+01:00',
    updatedAt: '2026-12-14T10:00:00+01:00',
    ...over,
  };
}

const file: PickedFile = {
  uri: 'content://media/external/video/media/42',
  displayName: 'VID_20261212_150412.mp4',
  sizeBytes: 6_913_442_816,
  mimeType: 'video/mp4',
  suggestedRecordedAt: '2026-12-12T15:04:12+01:00',
};

describe('toLocalRfc3339', () => {
  test('whole seconds with the phone offset (api.md §2.1)', () => {
    const value = toLocalRfc3339(new Date(2026, 11, 12, 15, 4, 12, 999));
    expect(value).toMatch(RFC3339);
    expect(value.startsWith('2026-12-12T15:04:12')).toBe(true);
  });
});

describe('parseDateInput', () => {
  test('exact needs a time', () => {
    expect(parseDateInput('2026-12-12', 'exact')).toBeNull();
    expect(parseDateInput('2026-12-12 15:04', 'exact')).toBe(toLocalRfc3339(new Date(2026, 11, 12, 15, 4, 0)));
  });

  test('approximate dates send the earliest instant of the period (api.md §3.3)', () => {
    expect(parseDateInput('1987-06', 'month')).toBe(toLocalRfc3339(new Date(1987, 5, 1)));
    expect(parseDateInput('1987', 'year')).toBe(toLocalRfc3339(new Date(1987, 0, 1)));
    expect(parseDateInput('1987', 'decade')).toBe(toLocalRfc3339(new Date(1980, 0, 1)));
    expect(parseDateInput('1987-06-14', 'day')).toBe(toLocalRfc3339(new Date(1987, 5, 14)));
    // A more precise input than needed is cut to the period.
    expect(parseDateInput('1987-06-14 10:30', 'month')).toBe(toLocalRfc3339(new Date(1987, 5, 1)));
  });

  test('unknown has no date; malformed and impossible dates are refused', () => {
    expect(parseDateInput('', 'unknown')).toBeNull();
    expect(parseDateInput('June 1987', 'month')).toBeNull();
    expect(parseDateInput('1987-13', 'month')).toBeNull();
    expect(parseDateInput('2026-02-30', 'day')).toBeNull();
    expect(parseDateInput('2026-12', 'day')).toBeNull();
  });
});

describe('formatDateInput', () => {
  test('shows the suggestion at the chosen precision', () => {
    const local = toLocalRfc3339(new Date(2026, 11, 12, 15, 4, 12));
    expect(formatDateInput(local, 'exact')).toBe('2026-12-12 15:04');
    expect(formatDateInput(local, 'day')).toBe('2026-12-12');
    expect(formatDateInput(local, 'month')).toBe('2026-12');
    expect(formatDateInput(local, 'year')).toBe('2026');
    expect(formatDateInput(local, 'decade')).toBe('2020');
    expect(formatDateInput(local, 'unknown')).toBe('');
    expect(formatDateInput(null, 'exact')).toBe('');
    expect(formatDateInput('not a date', 'exact')).toBe('');
  });

  test('round-trips through parseDateInput', () => {
    const local = toLocalRfc3339(new Date(2026, 11, 12, 15, 4, 0));
    expect(parseDateInput(formatDateInput(local, 'exact'), 'exact')).toBe(local);
  });
});

describe('buildRequest', () => {
  test('a complete request', () => {
    const check = buildRequest(file, { title: ' Grandpa ', note: '', date: '2026-12-12 15:04', precision: 'exact' }, false);
    expect(check).toEqual({
      ok: true,
      request: {
        fileUri: file.uri,
        recordedAt: toLocalRfc3339(new Date(2026, 11, 12, 15, 4, 0)),
        recordedAtPrecision: 'exact',
        allowMetered: false,
        filename: 'VID_20261212_150412.mp4',
        title: 'Grandpa',
      },
    });
  });

  test('unknown precision sends no date', () => {
    const check = buildRequest(file, { title: '', note: 'n', date: 'whatever', precision: 'unknown' }, true);
    expect(check.ok && check.request.recordedAt).toBeNull();
    expect(check.ok && check.request.allowMetered).toBe(true);
    expect(check.ok && check.request.note).toBe('n');
  });

  test('names the wrong field', () => {
    expect(buildRequest(file, { title: 'x'.repeat(201), note: '', date: '2026', precision: 'year' }, false)).toMatchObject({ ok: false, field: 'title' });
    expect(buildRequest(file, { title: '', note: 'x'.repeat(4001), date: '2026', precision: 'year' }, false)).toMatchObject({ ok: false, field: 'note' });
    expect(buildRequest(file, { title: '', note: '', date: '12.12.2026', precision: 'day' }, false)).toMatchObject({ ok: false, field: 'date' });
  });
});

describe('filenameOf', () => {
  test('last path segment, at most 255 characters, none when empty', () => {
    expect(filenameOf({ ...file, displayName: 'a/b/clip.mp4' })).toBe('clip.mp4');
    expect(filenameOf({ ...file, displayName: 'x'.repeat(300) })).toHaveLength(255);
    expect(filenameOf({ ...file, displayName: null })).toBeUndefined();
    expect(filenameOf({ ...file, displayName: '  ' })).toBeUndefined();
  });
});

describe('statusText', () => {
  test('waiting is a queued state, never an error (ADR 0009, ADR 0016)', () => {
    expect(statusText(status({ waitingReason: 'unmetered_network', bytesTotal: 2048 }))).toBe('Waiting for Wi-Fi · 2.0 KB');
    expect(statusText(status({ waitingReason: 'server_unreachable' }))).toMatch(/^Queued/);
    expect(statusText(status({ waitingReason: 'server_out_of_space' }))).toMatch(/out of space/);
    expect(statusText(status({ waitingReason: 'not_paired' }))).toMatch(/pair/);
  });

  test('progress and outcomes', () => {
    expect(statusText(status({ state: 'uploading', bytesSent: 512, bytesTotal: 2048 }))).toBe('Uploading · 25% of 2.0 KB');
    expect(statusText(status({ state: 'uploaded' }))).toBe('Uploaded');
    expect(statusText(status({ state: 'failed', failedReason: 'unsupported_media' }))).toMatch(/file type/);
    expect(statusText(status({ state: 'failed', failedReason: 'file_unavailable' }))).toMatch(/can no longer be read/);
  });
});

test('canUseMobileData only for unfinished items without the override', () => {
  expect(canUseMobileData(status({}))).toBe(true);
  expect(canUseMobileData(status({ allowMetered: true }))).toBe(false);
  expect(canUseMobileData(status({ state: 'uploaded' }))).toBe(false);
});

test('formatBytes', () => {
  expect(formatBytes(0)).toBe('0 B');
  expect(formatBytes(1536)).toBe('1.5 KB');
  expect(formatBytes(6_913_442_816)).toBe('6.4 GB');
  expect(formatBytes(null)).toBe('');
});
