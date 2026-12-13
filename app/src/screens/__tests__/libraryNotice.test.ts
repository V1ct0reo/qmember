import { ApiError, InvalidResponseError, NetworkError, NotPairedError } from '../../api';
import { libraryNotice } from '../libraryNotice';

describe('libraryNotice', () => {
  test('an unreachable server is a neutral offline state, not an error (api.md §1.2)', () => {
    expect(libraryNotice(new NetworkError('unreachable'), true)).toEqual({
      kind: 'offline',
      text: 'Offline, showing the last list. Pull down to try again.',
    });
  });

  test('a timeout is offline too', () => {
    expect(libraryNotice(new NetworkError('timeout'), true).kind).toBe('offline');
  });

  test('offline with no list yet does not claim to show one', () => {
    const notice = libraryNotice(new NetworkError('unreachable'), false);
    expect(notice.kind).toBe('offline');
    expect(notice.text).not.toContain('last list');
  });

  test('a server error is an error, even though the app retries it', () => {
    const notice = libraryNotice(new ApiError(500, 'internal', 'x'), true);
    expect(notice).toEqual({ kind: 'error', text: 'The server had a problem. Try again.', repair: false });
  });

  test('a response the app does not understand is an error', () => {
    expect(libraryNotice(new InvalidResponseError(200, 'x'), true).kind).toBe('error');
  });

  test('401 and a missing token offer re-pairing', () => {
    expect(libraryNotice(new ApiError(401, 'unauthenticated', 'x'), true)).toMatchObject({ kind: 'error', repair: true });
    expect(libraryNotice(new NotPairedError(), false)).toMatchObject({ kind: 'error', repair: true });
  });
});
