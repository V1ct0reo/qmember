// Server addresses and viewer URLs (api.md §1.2, §3.7; ADR 0021 security invariants).
//
// The rule: plain `http:` only in development builds, and only to the one configured
// server host. Debug builds allow cleartext at the Android level for every host (the
// generated debug manifest sets usesCleartextTraffic), and the host is typed in at runtime,
// so a network security config can't pin it. This module is where "exactly one host" is
// enforced. Release builds refuse cleartext natively as well (no usesCleartextTraffic).

export interface UrlPolicy {
  /** True only in development builds (`__DEV__`). */
  allowCleartext: boolean;
}

export type ServerAddressProblem =
  | 'empty'
  | 'invalid'
  | 'unsupported_scheme'
  | 'cleartext_not_allowed'
  | 'credentials_not_allowed'
  | 'path_not_allowed';

export class ServerAddressError extends Error {
  readonly problem: ServerAddressProblem;

  constructor(problem: ServerAddressProblem, message: string) {
    super(message);
    this.name = 'ServerAddressError';
    this.problem = problem;
  }
}

export type ViewerUrlProblem =
  | 'invalid'
  | 'unsupported_scheme'
  | 'cleartext_not_allowed'
  | 'cleartext_other_host'
  | 'invalid_path';

export class ViewerUrlError extends Error {
  readonly problem: ViewerUrlProblem;

  constructor(problem: ViewerUrlProblem, message: string) {
    super(message);
    this.name = 'ViewerUrlError';
    this.problem = problem;
  }
}

const HAS_SCHEME = /^[a-z][a-z0-9+.-]*:\/\//i;

/**
 * Parses what the user typed as the server address: the admin plane's base URL, e.g.
 * `http://dev.example.invalid:8781` (api.md §1.2). Returns the canonical origin
 * (scheme, host and port, no trailing slash), which is the only place the app sends its
 * device token to.
 *
 * Without a scheme, `http://` is assumed in development builds and `https://` otherwise.
 */
export function parseServerAddress(input: string, policy: UrlPolicy): string {
  const trimmed = input.trim();
  if (trimmed === '') {
    throw new ServerAddressError('empty', 'Enter the server address.');
  }
  const withScheme = HAS_SCHEME.test(trimmed)
    ? trimmed
    : `${policy.allowCleartext ? 'http' : 'https'}://${trimmed}`;

  let url: URL;
  try {
    url = new URL(withScheme);
  } catch {
    throw new ServerAddressError('invalid', 'This is not a valid address.');
  }
  if (url.protocol !== 'http:' && url.protocol !== 'https:') {
    throw new ServerAddressError('unsupported_scheme', 'The address must start with https:// or http://.');
  }
  if (url.protocol === 'http:' && !policy.allowCleartext) {
    throw new ServerAddressError('cleartext_not_allowed', 'This build only connects over https://.');
  }
  if (url.username !== '' || url.password !== '') {
    throw new ServerAddressError('credentials_not_allowed', 'The address must not contain a user name or password.');
  }
  if ((url.pathname !== '' && url.pathname !== '/') || url.search !== '' || url.hash !== '') {
    throw new ServerAddressError(
      'path_not_allowed',
      'Enter only the scheme, host and port, for example http://dev.example.invalid:8781.',
    );
  }
  if (url.hostname === '') {
    throw new ServerAddressError('invalid', 'This is not a valid address.');
  }
  return url.origin;
}

/** Hostname of a canonical origin from `parseServerAddress`. */
function hostnameOf(origin: string): string {
  return new URL(origin).hostname;
}

/**
 * Builds the playback URL `viewer_base_url` + `paths.media` (api.md §3.7). The result is
 * fetched without any `Authorization` header.
 *
 * `viewer_base_url` comes from the server. A cleartext one is accepted only in development
 * builds and only on the same host as the configured admin server, so a debug build still
 * speaks plain HTTP to exactly one host (api.md §1.2).
 */
export function resolveViewerUrl(
  viewerBaseUrl: string,
  path: string,
  serverOrigin: string,
  policy: UrlPolicy,
): string {
  let base: URL;
  try {
    base = new URL(viewerBaseUrl);
  } catch {
    throw new ViewerUrlError('invalid', 'The server sent an invalid viewer address.');
  }
  if (base.protocol !== 'http:' && base.protocol !== 'https:') {
    throw new ViewerUrlError('unsupported_scheme', 'The viewer address must use https:// or http://.');
  }
  if (base.username !== '' || base.password !== '' || base.search !== '' || base.hash !== '') {
    throw new ViewerUrlError('invalid', 'The server sent an invalid viewer address.');
  }
  if (base.protocol === 'http:') {
    if (!policy.allowCleartext) {
      throw new ViewerUrlError('cleartext_not_allowed', 'This build only plays over https://.');
    }
    if (base.hostname !== hostnameOf(serverOrigin)) {
      throw new ViewerUrlError(
        'cleartext_other_host',
        'Plain http:// playback is only allowed on the configured server host.',
      );
    }
  }
  // Viewer paths are absolute paths such as /m/<slug>/media. Reject anything that could
  // change the host (`//other`) or escape the base:
  // - dot segments, literal or percent-encoded: URL parsers (WHATWG's, and OkHttp's on the
  //   phone) treat `%2e%2e` exactly like `..`;
  // - backslashes and encoded separators (`%2f`, `%5c`), which servers may decode;
  // - control characters, which WHATWG parsers silently drop (`.<tab>.` becomes `..`).
  // None of these occur in a real viewer path.
  if (
    !path.startsWith('/') ||
    path.startsWith('//') ||
    path.includes('\\') ||
    /%(2e|2f|5c)/i.test(path) ||
    /[\u0000-\u001f\u007f]/.test(path) ||
    /(^|\/)\.\.?(\/|$)/.test(path)
  ) {
    throw new ViewerUrlError('invalid_path', 'The server sent an invalid viewer path.');
  }
  const basePath = base.pathname.replace(/\/+$/, '');
  // Second line of defence: whatever the parser made of it, the result must stay on the
  // viewer origin and under its base path.
  let resolved: URL;
  try {
    resolved = new URL(`${base.origin}${basePath}${path}`);
  } catch {
    throw new ViewerUrlError('invalid_path', 'The server sent an invalid viewer path.');
  }
  if (resolved.origin !== base.origin || !resolved.pathname.startsWith(`${basePath}/`)) {
    throw new ViewerUrlError('invalid_path', 'The server sent an invalid viewer path.');
  }
  return resolved.href;
}
