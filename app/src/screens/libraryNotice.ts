// What the library says after a refresh failed. Kept out of the component so it can be tested
// without rendering.

import { NetworkError, appActionFor } from '../api';
import { describeError } from '../errorText';

export type LibraryNotice =
  /** The server is unreachable or timed out: a neutral note, never an error. */
  | { kind: 'offline'; text: string }
  /** The server answered, and the answer is a problem. `repair`: offer to pair again. */
  | { kind: 'error'; text: string; repair: boolean };

/**
 * An unreachable server is a queued state, never an error (api.md §1.2, §2.3): the library
 * keeps the list it has and says so neutrally. Everything else is shown as an error; a 401
 * also offers re-pairing.
 */
export function libraryNotice(error: unknown, hasList: boolean): LibraryNotice {
  if (error instanceof NetworkError) {
    return {
      kind: 'offline',
      text: hasList
        ? 'Offline, showing the last list. Pull down to try again.'
        : 'Offline. Pull down to try again once the server is reachable.',
    };
  }
  return { kind: 'error', text: describeError(error), repair: appActionFor(error) === 'repair' };
}
