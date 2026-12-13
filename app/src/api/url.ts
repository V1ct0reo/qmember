// Server addresses and viewer URLs (api.md §1.2, §3.7; ADR 0021 security invariants).
//
// The rule: plain `http:` only in development builds, only to the one configured server
// host, and only when that host is private (ADR 0023 §7, OPEN-QUESTIONS #28 decided (b)):
// `localhost`, a loopback, LAN or overlay IP literal, or a name with a private suffix. Debug builds allow cleartext at the Android level for every host (the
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
  | 'cleartext_public_host'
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
 * Name suffixes that may be used over plain HTTP (OPEN-QUESTIONS #28 (b)): mDNS, router and
 * home-network names, the reserved private TLD, and NetBird's default DNS domain.
 */
export const PRIVATE_NAME_SUFFIXES = ['.local', '.lan', '.home.arpa', '.internal', '.netbird.cloud'] as const;

function ipv4Of(host: string): number[] | null {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host);
  if (!m) return null;
  const parts = m.slice(1).map(Number);
  return parts.every((n) => n <= 255) ? parts : null;
}

/**
 * True for a host that plain `http://` may reach (ADR 0023 §7): `localhost`; an IP literal in
 * 127.0.0.0/8, ::1, 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, fc00::/7 or 100.64.0.0/10
 * (NetBird and other overlays); or a name ending in one of PRIVATE_NAME_SUFFIXES. `host` is a
 * URL hostname (lowercase; IPv6 in brackets).
 */
export function isPrivateHost(host: string): boolean {
  const h = host.toLowerCase().replace(/\.$/, '');
  if (h === 'localhost' || h.endsWith('.localhost')) return true;
  if (h.startsWith('[') && h.endsWith(']')) {
    const v6 = h.slice(1, -1);
    if (v6 === '::1') return true;
    // fc00::/7: the first 16-bit group starts with fc or fd (written in full, 4 hex digits).
    return /^f[cd][0-9a-f]{2}:/.test(v6);
  }
  const v4 = ipv4Of(h);
  if (v4 !== null) {
    const [a, b] = v4;
    return (
      a === 127 ||
      a === 10 ||
      (a === 172 && b >= 16 && b <= 31) ||
      (a === 192 && b === 168) ||
      (a === 100 && b >= 64 && b <= 127)
    );
  }
  if (/^[0-9.]+$/.test(h)) return false; // a malformed or shortened IPv4 literal
  return PRIVATE_NAME_SUFFIXES.some((suffix) => h.endsWith(suffix) && h.length > suffix.length);
}

/**
 * Parses what the user typed as the server address: the admin plane's base URL, e.g.
 * `http://dev.example.internal:8781` (api.md §1.2). Returns the canonical origin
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
  if (url.protocol === 'http:' && !isPrivateHost(url.hostname)) {
    throw new ServerAddressError(
      'cleartext_public_host',
      'Plain http:// only works with a LAN or NetBird address (such as 192.168.x.x or 100.x.x.x) or a name ending in .local, .lan, .home.arpa, .internal or .netbird.cloud. Use https:// for anything else.',
    );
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
    if (base.hostname !== hostnameOf(serverOrigin) || !isPrivateHost(base.hostname)) {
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
