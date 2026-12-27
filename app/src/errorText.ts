// User-facing wording for the client's errors. Never includes a token, code, slug or host.

import {
  ApiError,
  InvalidResponseError,
  NetworkError,
  NotPairedError,
  ServerAddressError,
  ViewerUrlError,
  appActionFor,
} from './api';

export function describeError(error: unknown): string {
  if (error instanceof ServerAddressError || error instanceof ViewerUrlError) {
    return error.message;
  }
  if (error instanceof NetworkError) {
    return error.reason === 'timeout'
      ? 'The server did not answer in time. Try again.'
      : 'The server is not reachable right now. Check that this phone is on the same network, or that NetBird is connected.';
  }
  if (error instanceof NotPairedError) {
    return 'This phone is not paired with the server yet.';
  }
  if (error instanceof InvalidResponseError) {
    return 'The server answered in a way this app does not understand (API v1).';
  }
  if (error instanceof ApiError) {
    if (error.code === 'invite_invalid') {
      return 'This invite link no longer works: it was already used, has expired or was withdrawn. Ask for a new one.';
    }
    if (error.code === 'forbidden') {
      return 'Only the album’s owner can do that.';
    }
    if (error.code === 'processing_unavailable') {
      return 'The processing service is off right now.';
    }
    if (error.code === 'processing_failed') {
      return `The model didn’t manage it: ${error.message}`;
    }
    if (error.code === 'task_off') {
      return 'This is switched off on the server.';
    }
    if (error.status === 404) {
      return 'That is not (or no longer) available to you.';
    }
    switch (appActionFor(error)) {
      case 'repair':
        return 'This phone is no longer paired with the server. Pair it again.';
      case 'retype_code':
        return 'That code did not work. Check it and try again, or create a new code on the admin page.';
      case 'retry_later':
        return error.retryAfterSeconds !== null
          ? `Too many attempts. Wait ${error.retryAfterSeconds} seconds, then try again.`
          : 'The server is busy. Try again later.';
      case 'server_full':
        return 'The server is out of space.';
      case 'retry':
        return 'The server had a problem. Try again.';
      default:
        return `The server refused the request (HTTP ${error.status}${error.code ? `, ${error.code}` : ''}).`;
    }
  }
  return 'Something went wrong.';
}
