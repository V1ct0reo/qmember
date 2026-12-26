// The words of sharing, in and out. Pure functions, tested without the native module.

import type { PickedFile, SharedContent, ShareFileItem } from '../../modules/qmember-upload';
import type { Memory } from '../api';

type Sort = 'photo' | 'video' | 'sound' | 'document';
const PLURAL: Record<Sort, string> = { photo: 'photos', video: 'videos', sound: 'sounds', document: 'documents' };

function sortOf(mimeType: string | null): Sort {
  const family = mimeType?.split('/')[0];
  return family === 'image' ? 'photo' : family === 'video' ? 'video' : family === 'audio' ? 'sound' : 'document';
}

/** "1 photo", "3 photos and 1 video", "2 photos, 1 video and 1 document". */
export function countText(mimeTypes: readonly (string | null)[]): string {
  const counts = new Map<Sort, number>();
  for (const t of mimeTypes) counts.set(sortOf(t), (counts.get(sortOf(t)) ?? 0) + 1);
  const parts = (Object.keys(PLURAL) as Sort[]).flatMap((s) => {
    const n = counts.get(s);
    return n === undefined ? [] : [`${n} ${n === 1 ? s : PLURAL[s]}`];
  });
  return parts.length <= 1 ? (parts[0] ?? 'nothing') : `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`;
}

/** A title to start with: shared words have one (what the other app calls them, or their first line). */
export function firstTitle(content: Pick<SharedContent, 'text' | 'subject'>): string {
  if (content.text === null) return '';
  const line = (content.subject ?? content.text.split(/\r?\n/, 1)[0]).trim();
  return line.length > 80 ? `${line.slice(0, 79).trimEnd()}…` : line;
}

/** What could not be taken over, or null. */
export function lossText({ files, unreadable, tooMany, noSpace }: Pick<SharedContent, 'unreadable' | 'tooMany' | 'noSpace' | 'files'>): string | null {
  const n = files.length;
  if (n === 0) {
    if (noSpace) return 'There is not enough free space on this phone to take this over.';
    return unreadable > 0 ? 'The other app did not let Qmember read this.' : 'There is nothing in it that Qmember can keep.';
  }
  const all = [
    noSpace ? `There is only enough free space on this phone for ${n} of them.` : null,
    unreadable > 0 ? `${unreadable} of them could not be read.` : null,
    tooMany > 0 && !noSpace ? `Only so many go at once: ${tooMany} more ${tooMany === 1 ? 'is' : 'are'} not in here. Share ${tooMany === 1 ? 'it' : 'them'} again afterwards.` : null,
  ].filter((x) => x !== null);
  return all.length > 0 ? all.join(' ') : null;
}

/** "3 photos will be in “Lake” soon." */
export function keptText(files: readonly PickedFile[], album: string | null): string {
  return `${countText(files.map((f) => f.mimeType))} ${files.length === 1 ? 'goes' : 'go'} ${album === null ? 'to your memories' : `into “${album}”`}`;
}

const ENDINGS: Record<string, string> = {
  'image/jpeg': 'jpg', 'image/png': 'png', 'image/webp': 'webp', 'image/gif': 'gif', 'image/heic': 'heic', 'image/avif': 'avif',
  'video/mp4': 'mp4', 'video/webm': 'webm', 'video/ogg': 'ogv',
  'audio/mp4': 'm4a', 'audio/mpeg': 'mp3', 'audio/wav': 'wav', 'audio/flac': 'flac', 'audio/ogg': 'ogg', 'audio/webm': 'weba',
  'application/pdf': 'pdf', 'text/plain': 'txt',
};

/** The file's own name, else one from the date and the title. */
export function fileNameOf(memory: Memory): string {
  const own = memory.original_filename?.trim();
  if (own) return own;
  const day = memory.recorded_at && memory.recorded_at_precision !== 'unknown' ? memory.recorded_at.slice(0, 10) : '';
  const base = [day, memory.title.trim().slice(0, 60)].filter(Boolean).join(' ') || 'Qmember';
  const ending = ENDINGS[memory.content_type.split(';')[0].trim()];
  return ending ? `${base}.${ending}` : base;
}

export function shareItem(memory: Memory, url: string): ShareFileItem {
  return { url, name: fileNameOf(memory), mimeType: memory.content_type, sizeBytes: memory.size_bytes, sha256: memory.sha256 };
}

/** Messengers re-encode photos and videos they recognise; other files they leave alone. */
export const isReencoded = (memory: Memory) => memory.kind === 'image' || memory.kind === 'video';

export function shareProblem(error: unknown): string {
  const code = typeof error === 'object' && error !== null ? (error as { code?: unknown }).code : undefined;
  switch (code) {
    case 'ERR_NO_SPACE':
      return 'There is not enough free space on this phone for the originals.';
    case 'ERR_GONE':
      return 'The server no longer gives this out.';
    case 'ERR_SERVER':
      return 'The server is busy or in trouble. Please try again in a while.';
    case 'ERR_DAMAGED':
      return 'The file arrived damaged. Please try again.';
    case 'ERR_UNREACHABLE':
      return 'The server is not reachable right now, and the originals are there.';
    case 'ERR_BUSY':
      return 'Something else is still being shared.';
    default:
      return 'That did not work. Please try again.';
  }
}
