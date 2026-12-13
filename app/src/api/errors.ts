// Errors the API client raises, and what the app does about each (api.md §2.2, §2.3, §5).
// Messages never contain a token, a pairing code, a slug or a hostname (ADR 0021).

import type { ErrorCode } from './types';

/** The server answered with a non-2xx status. */
export class ApiError extends Error {
  readonly status: number;
  /** The `error.code` from the JSON body, or `null` when the body had no such shape. */
  readonly code: ErrorCode | null;
  readonly details: Record<string, unknown>;
  /** Seconds from `Retry-After` (429, 503), or `null`. */
  readonly retryAfterSeconds: number | null;

  constructor(
    status: number,
    code: ErrorCode | null,
    message: string,
    details: Record<string, unknown> = {},
    retryAfterSeconds: number | null = null,
  ) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
    this.retryAfterSeconds = retryAfterSeconds;
  }
}

/** No answer: the server is unreachable, or the request timed out. A queued state (§2.3). */
export class NetworkError extends Error {
  readonly reason: 'unreachable' | 'timeout';

  constructor(reason: 'unreachable' | 'timeout') {
    super(reason === 'timeout' ? 'The server did not answer in time.' : 'The server is not reachable.');
    this.name = 'NetworkError';
    this.reason = reason;
  }
}

/** A 2xx answer whose body isn't what api.md specifies. */
export class InvalidResponseError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'InvalidResponseError';
    this.status = status;
  }
}

/** An authenticated call was attempted without a device token for this server. */
export class NotPairedError extends Error {
  constructor() {
    super('This phone is not paired with the configured server.');
    this.name = 'NotPairedError';
  }
}

/**
 * What the app does next (api.md §2.3 "App action", §5).
 * - `retry`: retry with backoff (network errors, 500).
 * - `retry_later`: wait `Retry-After`, then retry (429, 503).
 * - `server_full`: queued state "server is out of space" (507).
 * - `repair`: pause the queue and prompt re-pairing, keep every local item (401).
 * - `retype_code`: let the user retype the pairing code (401 `pairing_code_invalid`).
 * - `restart_upload`: create a new upload of the same file (404 `upload_not_found`,
 *   422 `hash_mismatch`, which the caller allows once).
 * - `resume_upload`: `HEAD`, resume `PATCH`, finalise again (409 `upload_incomplete`).
 * - `permanent`: don't retry this request unchanged.
 */
export type AppAction =
  | 'retry'
  | 'retry_later'
  | 'server_full'
  | 'repair'
  | 'retype_code'
  | 'restart_upload'
  | 'resume_upload'
  | 'permanent';

const ACTION_BY_CODE: Record<string, AppAction> = {
  invalid_request: 'permanent',
  invalid_metadata: 'permanent',
  unauthenticated: 'repair',
  pairing_code_invalid: 'retype_code',
  // An invite link that was used, expired or revoked: ask for a new one (ADR 0023 §2).
  invite_invalid: 'permanent',
  forbidden: 'permanent',
  not_found: 'permanent',
  upload_not_found: 'restart_upload',
  method_not_allowed: 'permanent',
  upload_incomplete: 'resume_upload',
  too_large: 'permanent',
  hash_mismatch: 'restart_upload',
  unsupported_media: 'permanent',
  rate_limited: 'retry_later',
  internal: 'retry',
  unavailable: 'retry_later',
  insufficient_storage: 'server_full',
};

/** Fallback for codes this app doesn't know: act on the HTTP status (§2.2, §2.6). */
function actionForStatus(status: number): AppAction {
  if (status === 401) return 'repair';
  if (status === 429 || status === 503) return 'retry_later';
  if (status === 507) return 'server_full';
  if (status >= 500) return 'retry';
  return 'permanent';
}

export function appActionFor(error: unknown): AppAction {
  if (error instanceof NetworkError) return 'retry';
  if (error instanceof NotPairedError) return 'repair';
  if (error instanceof ApiError) {
    if (error.code !== null && Object.prototype.hasOwnProperty.call(ACTION_BY_CODE, error.code)) {
      return ACTION_BY_CODE[error.code];
    }
    return actionForStatus(error.status);
  }
  if (error instanceof InvalidResponseError) return 'retry';
  return 'permanent';
}
