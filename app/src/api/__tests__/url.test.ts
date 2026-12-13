import { ServerAddressError, ViewerUrlError, isPrivateHost, parseServerAddress, resolveViewerUrl } from '..';

const DEV = { allowCleartext: true };
const RELEASE = { allowCleartext: false };

function problemOf(fn: () => unknown): string {
  try {
    fn();
  } catch (error) {
    if (error instanceof ServerAddressError || error instanceof ViewerUrlError) return error.problem;
    throw error;
  }
  throw new Error('expected an error');
}

// jest-expo installs the same URL class the app gets on the phone (expo/src/winter/url, built
// on whatwg-url-minimum), so these cases exercise the device's URL parser, not Node's.
test('the URL class under test is the one Expo installs in the app runtime', () => {
  const expoUrl = require('expo/src/winter/url') as { URL: typeof URL };
  expect(globalThis.URL).toBe(expoUrl.URL);
});

describe('parseServerAddress', () => {
  test('development build: plain http to the configured host is accepted', () => {
    expect(parseServerAddress('http://dev.example.internal:8781', DEV)).toBe('http://dev.example.internal:8781');
  });

  test('release build: plain http is refused, https accepted', () => {
    expect(problemOf(() => parseServerAddress('http://dev.example.internal:8781', RELEASE))).toBe(
      'cleartext_not_allowed',
    );
    expect(parseServerAddress('https://admin.example.invalid', RELEASE)).toBe('https://admin.example.invalid');
  });

  test('without a scheme: http in development builds, https otherwise', () => {
    expect(parseServerAddress('dev.example.internal:8781', DEV)).toBe('http://dev.example.internal:8781');
    expect(parseServerAddress('admin.example.invalid', RELEASE)).toBe('https://admin.example.invalid');
  });

  test('canonical origin: trimmed, host lowercased, trailing slash and default port dropped', () => {
    expect(parseServerAddress('  HTTP://DEV.Example.Internal:8781/  ', DEV)).toBe('http://dev.example.internal:8781');
    expect(parseServerAddress('https://admin.example.invalid:443/', RELEASE)).toBe('https://admin.example.invalid');
  });

  test('IP addresses work', () => {
    expect(parseServerAddress('http://127.0.0.1:8781', DEV)).toBe('http://127.0.0.1:8781');
  });

  test.each([
    ['', 'empty'],
    ['   ', 'empty'],
    ['ftp://dev.example.invalid', 'unsupported_scheme'],
    ['http://user:secret@dev.example.invalid:8781', 'credentials_not_allowed'],
    ['http://dev.example.internal:8781/api/v1', 'path_not_allowed'],
    ['http://dev.example.internal:8781/?x=1', 'path_not_allowed'],
    ['http://dev.example.internal:8781/#frag', 'path_not_allowed'],
    ['http://', 'invalid'],
    ['http://dev.example.internal:99999', 'invalid'],
  ])('%j is refused (%s)', (input, problem) => {
    expect(problemOf(() => parseServerAddress(input, DEV))).toBe(problem);
  });
});

describe('resolveViewerUrl', () => {
  const server = 'http://dev.example.internal:8781';
  const media = '/m/20261212-7Q2M9XHP4RT0M/media';

  test('development: cleartext viewer on the same host, other port (api.md §1.2)', () => {
    expect(resolveViewerUrl('http://dev.example.internal:8780', media, server, DEV)).toBe(
      'http://dev.example.internal:8780/m/20261212-7Q2M9XHP4RT0M/media',
    );
  });

  test('development: cleartext viewer on another host is refused (exactly one cleartext host)', () => {
    expect(problemOf(() => resolveViewerUrl('http://other.example.invalid:8780', media, server, DEV))).toBe(
      'cleartext_other_host',
    );
  });

  test('release: cleartext viewer is refused; https on the public domain is fine', () => {
    expect(problemOf(() => resolveViewerUrl('http://example.invalid', media, 'https://admin.example.invalid', RELEASE))).toBe(
      'cleartext_not_allowed',
    );
    expect(resolveViewerUrl('https://example.invalid', media, 'https://admin.example.invalid', RELEASE)).toBe(
      'https://example.invalid/m/20261212-7Q2M9XHP4RT0M/media',
    );
  });

  test('a base path is kept, without doubling the slash', () => {
    expect(resolveViewerUrl('https://example.invalid/archive/', media, server, RELEASE)).toBe(
      'https://example.invalid/archive/m/20261212-7Q2M9XHP4RT0M/media',
    );
  });

  test.each([
    ['//evil.example.invalid/m/x/media', 'invalid_path'],
    ['m/20261212-7Q2M9XHP4RT0M/media', 'invalid_path'],
    ['/m/../admin', 'invalid_path'],
    ['/m/x/\\evil', 'invalid_path'],
    // Percent-encoded dot segments: the URL parser resolves %2e%2e like "..".
    ['/m/%2e%2e/admin', 'invalid_path'],
    ['/m/%2E%2E/admin', 'invalid_path'],
    ['/m/.%2e/admin', 'invalid_path'],
    ['/m/%2e./admin', 'invalid_path'],
    ['/m/x/%2e%2e/%2e%2e/admin', 'invalid_path'],
    ['/m/%2e/media', 'invalid_path'],
    ['/%2e%2e', 'invalid_path'],
    // Encoded separators, and control characters the parser would drop (".\t." is "..").
    ['/m/..%2f..%2fadmin', 'invalid_path'],
    ['/m/x/%5C..%5Cadmin', 'invalid_path'],
    ['/m/.\t./admin', 'invalid_path'],
    ['/m/x/media\n', 'invalid_path'],
  ])('path %j is refused', (path, problem) => {
    expect(problemOf(() => resolveViewerUrl('http://dev.example.internal:8780', path, server, DEV))).toBe(problem);
  });

  test.each([
    '/%2e%2e/admin',
    '/m/%2e%2e/%2e%2e/admin',
    '/m/x/%2E%2E/%2E%2E/%2E%2E/admin',
    '/m/.%2e/.%2e/admin',
    '/..',
  ])('below a base path, %j cannot climb out of it', (path) => {
    expect(problemOf(() => resolveViewerUrl('https://example.invalid/archive', path, server, RELEASE))).toBe(
      'invalid_path',
    );
  });

  test('percent-encoding that is not a dot or a separator is kept as is', () => {
    expect(resolveViewerUrl('https://example.invalid/archive', '/m/a%20b/media', server, RELEASE)).toBe(
      'https://example.invalid/archive/m/a%20b/media',
    );
  });

  test('a malformed or credentialled viewer base is refused', () => {
    expect(problemOf(() => resolveViewerUrl('not a url', media, server, DEV))).toBe('invalid');
    expect(problemOf(() => resolveViewerUrl('http://u:p@dev.example.invalid:8780', media, server, DEV))).toBe('invalid');
    expect(problemOf(() => resolveViewerUrl('javascript:alert(1)', media, server, DEV))).toBe('unsupported_scheme');
  });
});

describe('plain http only to private hosts (ADR 0023 §7, OPEN-QUESTIONS #28 (b))', () => {
  test.each([
    'localhost',
    '127.0.0.1',
    '127.9.9.9',
    '10.0.2.2',
    '172.16.0.1',
    '172.31.255.254',
    '192.168.1.20',
    '100.64.0.1',
    '100.127.255.254',
    '[::1]',
    '[fd12:3456::1]',
    '[fc00::1]',
    'nas.local',
    'box.lan',
    'dev.home.arpa',
    'dev.example.internal',
    'odin.netbird.cloud',
    'NAS.LOCAL',
  ])('%s is private', (host) => {
    expect(isPrivateHost(host)).toBe(true);
  });

  test.each([
    '8.8.8.8',
    '172.32.0.1',
    '172.15.0.1',
    '192.169.0.1',
    '100.63.255.255',
    '100.128.0.1',
    '11.0.0.1',
    '[2001:db8::1]',
    '[fe80::1]',
    'example.com',
    'dev.example.invalid',
    'local',
    '.local',
    'evil-local',
    'netbird.cloud',
    'mylan',
    'internal',
    '1.2.3',
  ])('%s is not', (host) => {
    expect(isPrivateHost(host)).toBe(false);
  });

  test('a typed public address over http is refused, over https accepted', () => {
    expect(problemOf(() => parseServerAddress('http://8.8.8.8:8781', DEV))).toBe('cleartext_public_host');
    expect(problemOf(() => parseServerAddress('http://dev.example.com:8781', DEV))).toBe('cleartext_public_host');
    expect(problemOf(() => parseServerAddress('example.com:8781', DEV))).toBe('cleartext_public_host');
    expect(parseServerAddress('https://dev.example.com:8781', DEV)).toBe('https://dev.example.com:8781');
    expect(parseServerAddress('http://100.64.12.34:8781', DEV)).toBe('http://100.64.12.34:8781');
    expect(parseServerAddress('http://[fd00::5]:8781', DEV)).toBe('http://[fd00::5]:8781');
  });
});
