// What the app shows about the native upload queue, and small facts about files.
// Pure functions, so they are tested without the native module.

import type { PickedFile, UploadStatus } from '../../modules/qmember-upload';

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

/** The file name sent as `filename` (owner-only metadata): the last segment, at most 255 bytes. */
export function filenameOf(file: PickedFile): string | undefined {
  const name = file.displayName?.split('/').pop()?.trim();
  return name ? name.slice(0, 255) : undefined;
}
