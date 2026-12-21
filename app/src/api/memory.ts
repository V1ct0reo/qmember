// How the app interprets a memory object, including the extensible enums (api.md §2.6, §3.6).

import type { Memory } from './types';

/**
 * How the app shows a memory: played (`video`, `audio`), shown (`image`), opened in the
 * phone's browser (`document`), or offered as a download only (`download`: a HEIC photo or
 * an office file, archived but not shown in place, ADR 0024 §4).
 */
export type PlaybackKind = 'video' | 'audio' | 'image' | 'document' | 'download';

/** The inline rows of the sidecar-schema §1.2 whitelist for photos and documents. */
const INLINE_IMAGE_TYPES = new Set(['image/jpeg', 'image/png', 'image/webp', 'image/gif', 'image/avif']);
const INLINE_DOCUMENT_TYPES = new Set(['application/pdf', 'text/plain; charset=utf-8']);

/** `null` for a kind this app doesn't know (shown as "unsupported type"). */
export function playbackKind(memory: Pick<Memory, 'kind' | 'content_type'>): PlaybackKind | null {
  switch (memory.kind) {
    case 'video':
      return 'video';
    case 'audio':
      return 'audio';
    case 'image':
      return INLINE_IMAGE_TYPES.has(memory.content_type) ? 'image' : 'download';
    case 'document':
      return INLINE_DOCUMENT_TYPES.has(memory.content_type) ? 'document' : 'download';
    default:
      return null;
  }
}

/** A short word for lists: "video", "audio", "photo", "document"; `null` for an unknown kind. */
export function kindLabel(memory: Pick<Memory, 'kind'>): string | null {
  switch (memory.kind) {
    case 'video':
      return 'video';
    case 'audio':
      return 'audio';
    case 'image':
      return 'photo';
    case 'document':
      return 'document';
    default:
      return null;
  }
}

/**
 * Only `active` memories are played. `removed` answers 410, and an unknown link state is
 * treated like `removed` (api.md §3.6, sidecar-schema §1.4: fail closed).
 */
export function isActive(memory: Pick<Memory, 'link_state'>): boolean {
  return memory.link_state.state === 'active';
}

export function isPlayable(memory: Pick<Memory, 'kind' | 'content_type' | 'link_state'>): boolean {
  return isActive(memory) && playbackKind(memory) !== null;
}

const MONTHS = [
  'January', 'February', 'March', 'April', 'May', 'June',
  'July', 'August', 'September', 'October', 'November', 'December',
];

/**
 * The date at its precision (sidecar-schema §1.1). The calendar date is read from the
 * string itself, in `recorded_at`'s own offset, never converted to the phone's time zone:
 * that is the date the slug carries. `date_label`, when present, wins.
 */
export function formatRecordedDate(
  memory: Pick<Memory, 'recorded_at' | 'recorded_at_precision' | 'date_label'>,
): string {
  if (memory.date_label) return memory.date_label;
  if (memory.recorded_at_precision === 'unknown' || memory.recorded_at === null) {
    return 'Date unknown';
  }
  const match = /^(\d{4})-(\d{2})-(\d{2})(?:T(\d{2}):(\d{2}))?/.exec(memory.recorded_at);
  if (!match) return 'Date unknown';
  const [, year, month, day, hour, minute] = match;
  const monthName = MONTHS[Number(month) - 1] ?? month;
  switch (memory.recorded_at_precision) {
    case 'exact':
      return hour !== undefined ? `${year}-${month}-${day} ${hour}:${minute}` : `${year}-${month}-${day}`;
    case 'day':
      return `${year}-${month}-${day}`;
    case 'month':
      return `${monthName} ${year}`;
    case 'decade':
      return `${year.slice(0, 3)}0s`;
    case 'year':
    default:
      // `year`, and any precision a newer server may add (shown at year precision, §3.6).
      return year;
  }
}

/** The title, or the date for an untitled memory (as the viewer page does). */
export function displayTitle(memory: Pick<Memory, 'title' | 'recorded_at' | 'recorded_at_precision' | 'date_label'>): string {
  return memory.title !== '' ? memory.title : formatRecordedDate(memory);
}

/** `1187.4` becomes `19:47`; an hour or more becomes `1:02:03`. */
export function formatDuration(seconds: number | undefined): string {
  if (seconds === undefined || !Number.isFinite(seconds) || seconds < 0) return '';
  const total = Math.round(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const ss = String(s).padStart(2, '0');
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`;
}
