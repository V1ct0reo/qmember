// What the app shows about the native upload queue, and how it fills in an upload's facts.
// Pure functions, so they are tested without the native module.

import type {
  EnqueueUploadRequest,
  PickedFile,
  RecordedAtPrecision,
  UploadStatus,
} from '../../modules/qmember-upload';

export const PRECISIONS: { value: RecordedAtPrecision; label: string }[] = [
  { value: 'exact', label: 'Exact time' },
  { value: 'day', label: 'Day' },
  { value: 'month', label: 'Month' },
  { value: 'year', label: 'Year' },
  { value: 'decade', label: 'Decade' },
  { value: 'unknown', label: 'Unknown' },
];

/** Human-readable size: "512 KB", "1.2 GB". */
export function formatBytes(bytes: number | null | undefined): string {
  if (bytes === null || bytes === undefined || !Number.isFinite(bytes) || bytes < 0) return '';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value >= 100 ? Math.round(value) : value.toFixed(1)} ${units[unit]}`;
}

/** One line saying where an item stands. Waiting is never an error (ADR 0009, ADR 0016). */
export function statusText(status: UploadStatus): string {
  const progress =
    status.bytesTotal > 0 ? ` · ${Math.floor((status.bytesSent / status.bytesTotal) * 100)}% of ${formatBytes(status.bytesTotal)}` : '';
  switch (status.state) {
    case 'hashing':
      return 'Preparing (reading the file once)';
    case 'uploading':
      return `Uploading${progress}`;
    case 'finalising':
      return 'Saving on the server';
    case 'uploaded':
      return 'Uploaded';
    case 'cancelled':
      return 'Cancelled';
    case 'failed':
      switch (status.failedReason) {
        case 'unsupported_media':
          return 'Failed: the server does not accept this file type';
        case 'too_large':
          return 'Failed: the file is larger than the server allows';
        case 'hash_mismatch':
          return 'Failed: the file arrived damaged twice';
        case 'file_unavailable':
          return 'Failed: the file can no longer be read on this phone';
        default:
          return 'Failed: the server refused the file';
      }
    case 'waiting':
    default:
      switch (status.waitingReason) {
        case 'unmetered_network':
          return `Waiting for Wi-Fi${status.bytesTotal > 0 ? ` · ${formatBytes(status.bytesTotal)}` : ''}`;
        case 'server_unreachable':
          return 'Queued: the server is not reachable right now';
        case 'server_out_of_space':
          return 'Queued: the server is out of space';
        case 'server_busy':
          return 'Queued: the server is busy, trying again later';
        case 'not_paired':
          return 'Paused: pair this phone again to continue';
        default:
          return `Queued${progress}`;
      }
  }
}

export function isFinished(status: UploadStatus): boolean {
  return status.state === 'uploaded' || status.state === 'failed' || status.state === 'cancelled';
}

/** The ADR 0016 per-item override is offered while an item waits for Wi-Fi. */
export function canUseMobileData(status: UploadStatus): boolean {
  return !isFinished(status) && !status.allowMetered;
}

const OFFSET = /([+-])(\d{2}):(\d{2})$|Z$/;

/**
 * RFC 3339 with the phone's offset, whole seconds (api.md §2.1, §3.3):
 * `2026-12-12T15:04:12+01:00`.
 */
export function toLocalRfc3339(date: Date): string {
  const pad = (n: number) => String(Math.trunc(Math.abs(n))).padStart(2, '0');
  const offsetMin = -date.getTimezoneOffset();
  const sign = offsetMin >= 0 ? '+' : '-';
  return (
    `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}` +
    `T${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}` +
    `${sign}${pad(offsetMin / 60)}:${pad(offsetMin % 60)}`
  );
}

/**
 * The date as typed in the form: `YYYY`, `YYYY-MM`, `YYYY-MM-DD` or `YYYY-MM-DD HH:MM`,
 * read in the phone's time zone. For an approximate date the earliest instant of the period
 * is sent (api.md §3.3). Returns null if it can't be read.
 */
export function parseDateInput(input: string, precision: RecordedAtPrecision): string | null {
  if (precision === 'unknown') return null;
  const m = /^\s*(\d{4})(?:-(\d{1,2})(?:-(\d{1,2})(?:[ T](\d{1,2}):(\d{2})(?::(\d{2}))?)?)?)?\s*$/.exec(input);
  if (!m) return null;
  const year = Number(m[1]);
  let month = m[2] ? Number(m[2]) : 1;
  let day = m[3] ? Number(m[3]) : 1;
  let hour = m[4] ? Number(m[4]) : 0;
  let minute = m[5] ? Number(m[5]) : 0;
  let second = m[6] ? Number(m[6]) : 0;
  if (precision === 'exact' && !m[4]) return null;
  if ((precision === 'day' || precision === 'exact') && !m[3]) return null;
  if (precision === 'month' && !m[2]) return null;
  if (precision === 'decade') {
    month = 1;
    day = 1;
  }
  if (precision !== 'exact') {
    hour = 0;
    minute = 0;
    second = 0;
  }
  if (precision === 'year' || precision === 'decade') {
    month = 1;
    day = 1;
  }
  if (precision === 'month') day = 1;
  const y = precision === 'decade' ? year - (year % 10) : year;
  if (month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 || second > 59) return null;
  const date = new Date(y, month - 1, day, hour, minute, second);
  if (date.getMonth() !== month - 1 || date.getDate() !== day) return null;
  return toLocalRfc3339(date);
}

/** How a suggested RFC 3339 instant is shown in the date field at a precision. */
export function formatDateInput(rfc3339: string | null, precision: RecordedAtPrecision): string {
  if (rfc3339 === null || precision === 'unknown') return '';
  const date = new Date(rfc3339);
  if (Number.isNaN(date.getTime()) || !OFFSET.test(rfc3339)) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  const ymd = `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
  switch (precision) {
    case 'exact':
      return `${ymd} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
    case 'day':
      return ymd;
    case 'month':
      return ymd.slice(0, 7);
    case 'year':
      return ymd.slice(0, 4);
    case 'decade':
      return String(date.getFullYear() - (date.getFullYear() % 10));
    default:
      return '';
  }
}

/** The file name sent as `filename` (owner-only metadata): the last segment, at most 255 bytes. */
export function filenameOf(file: PickedFile): string | undefined {
  const name = file.displayName?.split('/').pop()?.trim();
  return name ? name.slice(0, 255) : undefined;
}

export interface UploadForm {
  title: string;
  note: string;
  date: string;
  precision: RecordedAtPrecision;
}

export type FormCheck = { ok: true; request: EnqueueUploadRequest } | { ok: false; field: 'title' | 'note' | 'date'; message: string };

/** Turns the form into the module's request, or says which field is wrong. */
export function buildRequest(file: PickedFile, form: UploadForm, allowMetered: boolean): FormCheck {
  if (form.title.length > 200) return { ok: false, field: 'title', message: 'The title can be at most 200 characters.' };
  if (form.note.length > 4000) return { ok: false, field: 'note', message: 'The note can be at most 4000 characters.' };
  const recordedAt = parseDateInput(form.date, form.precision);
  if (form.precision !== 'unknown' && recordedAt === null) {
    const hint: Record<RecordedAtPrecision, string> = {
      exact: 'YYYY-MM-DD HH:MM',
      day: 'YYYY-MM-DD',
      month: 'YYYY-MM',
      year: 'YYYY',
      decade: 'YYYY (any year of the decade)',
      unknown: '',
    };
    return { ok: false, field: 'date', message: `Enter the date as ${hint[form.precision]}.` };
  }
  const request: EnqueueUploadRequest = {
    fileUri: file.uri,
    recordedAt,
    recordedAtPrecision: form.precision,
    allowMetered,
  };
  const filename = filenameOf(file);
  if (filename) request.filename = filename;
  if (form.title.trim()) request.title = form.title.trim();
  if (form.note.trim()) request.note = form.note.trim();
  return { ok: true, request };
}
