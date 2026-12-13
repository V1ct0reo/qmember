// check-dependencies.mjs (ADR 0021: no analytics, crash-reporting or telemetry SDK, ever),
// run as CI runs it, against the real files and against small lockfiles written here.

import { spawnSync } from 'node:child_process';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const APP = join(__dirname, '..', '..');
const SCRIPT = join(APP, 'scripts', 'check-dependencies.mjs');

/** A well-formed sha512 integrity value (64 zero bytes). */
const SHA512 = `sha512-${'A'.repeat(86)}==`;

type LockEntry = Record<string, unknown>;

/** A lockfile entry for `name` as npm writes it for a registry package. */
function registryEntry(name: string, version = '1.0.0'): LockEntry {
  const file = name.startsWith('@') ? name.split('/')[1] : name;
  return {
    version,
    resolved: `https://registry.npmjs.org/${name}/-/${file}-${version}.tgz`,
    integrity: SHA512,
  };
}

let dir: string;
let counter = 0;

beforeAll(() => {
  dir = mkdtempSync(join(tmpdir(), 'qmember-check-dependencies-'));
});

afterAll(() => {
  rmSync(dir, { recursive: true, force: true });
});

function write(name: string, value: unknown): string {
  const path = join(dir, `${counter++}-${name}`);
  writeFileSync(path, typeof value === 'string' ? value : JSON.stringify(value, null, 2));
  return path;
}

function run(files: { packageJson?: unknown; lockfile?: unknown; allowlist?: unknown } = {}) {
  const args = [SCRIPT];
  if (files.packageJson !== undefined) args.push('--package-json', write('package.json', files.packageJson));
  if (files.lockfile !== undefined) args.push('--lockfile', write('package-lock.json', files.lockfile));
  if (files.allowlist !== undefined) args.push('--allowlist', write('allowlist.json', files.allowlist));
  const result = spawnSync(process.execPath, args, { encoding: 'utf8' });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

type Fields = Record<string, Record<string, unknown>>;

interface Fixture {
  packageJson: { name: string; dependencies: Record<string, unknown>; devDependencies: Record<string, unknown> };
  allowlist: Fields;
  lockfile: unknown;
}

/** A tiny, valid app: one dependency, one dev dependency, both allowlisted. */
function fixture(extra: Record<string, LockEntry> = {}): Fixture {
  return {
    packageJson: {
      name: 'fixture',
      dependencies: { 'example-lib': '^1.0.0' },
      devDependencies: { 'example-tool': '^1.0.0' },
    },
    allowlist: {
      dependencies: { 'example-lib': 'what the app needs it for' },
      devDependencies: { 'example-tool': 'what the tests need it for' },
    },
    lockfile: {
      name: 'fixture',
      lockfileVersion: 3,
      requires: true,
      packages: {
        '': { name: 'fixture', dependencies: { 'example-lib': '^1.0.0' }, devDependencies: { 'example-tool': '^1.0.0' } },
        'node_modules/example-lib': registryEntry('example-lib'),
        'node_modules/example-tool': { ...registryEntry('example-tool'), dev: true },
        ...extra,
      },
    },
  };
}

describe('the real app', () => {
  test('package.json, package-lock.json and dependency-allowlist.json pass', () => {
    const { status, output } = run();
    expect(output).toContain('check-dependencies: OK');
    expect(status).toBe(0);
  });

  test('a telemetry SDK added to a copy of the real lockfile fails', () => {
    const lock = JSON.parse(readFileSync(join(APP, 'package-lock.json'), 'utf8'));
    lock.packages['node_modules/@sentry/react-native'] = registryEntry('@sentry/react-native', '7.0.0');
    const { status, output } = run({ lockfile: lock });
    expect(status).toBe(1);
    expect(output).toContain('@sentry/react-native is an analytics, crash-reporting or telemetry package (scope @sentry)');
    // It fails for that reason alone: the entry itself is a proper registry tarball.
    expect(output).toContain('check-dependencies: FAILED (1)');
  });
});

describe('allowlist of direct dependencies', () => {
  test('the fixture passes', () => {
    const { status, output } = run(fixture());
    expect(output).toContain('check-dependencies: OK. 2 direct dependencies allowlisted; 2 lockfile packages');
    expect(status).toBe(0);
  });

  test('a direct dependency without an allowlist entry fails', () => {
    const files = fixture({ 'node_modules/left-pad': registryEntry('left-pad') });
    files.packageJson.dependencies = { ...files.packageJson.dependencies, 'left-pad': '^1.0.0' };
    const { status, output } = run(files);
    expect(status).toBe(1);
    expect(output).toContain('package.json dependencies: left-pad is not in dependency-allowlist.json dependencies');
  });

  test('a dev dependency moved into dependencies fails: the allowlist keeps them apart', () => {
    const files = fixture();
    files.packageJson.dependencies = { ...files.packageJson.dependencies, 'example-tool': '^1.0.0' };
    files.packageJson.devDependencies = {};
    const { status, output } = run(files);
    expect(status).toBe(1);
    expect(output).toContain('package.json dependencies: example-tool is not in dependency-allowlist.json dependencies');
    expect(output).toContain('dependency-allowlist.json devDependencies: example-tool is not a direct devDependencies entry');
  });

  test('a stale allowlist entry fails', () => {
    const files = fixture();
    files.allowlist.dependencies = { ...files.allowlist.dependencies, 'removed-lib': 'no longer used' };
    const { status, output } = run(files);
    expect(status).toBe(1);
    expect(output).toContain('dependency-allowlist.json dependencies: removed-lib is not a direct dependencies entry');
  });

  test.each([
    ['an empty reason', ''],
    ['a blank reason', '   '],
    ['a multi-line reason', 'first line\nsecond line'],
    ['a reason that is not a string', 42],
  ])('%s fails', (_label, reason) => {
    const files = fixture();
    files.allowlist.dependencies['example-lib'] = reason;
    const { status, output } = run(files);
    expect(status).toBe(1);
    expect(output).toContain('dependency-allowlist.json dependencies: example-lib needs a one-line reason');
  });

  test('a misspelt field in the allowlist fails', () => {
    const files = fixture();
    const allowlist = { ...files.allowlist, devDependency: {} };
    const { status, output } = run({ ...files, allowlist });
    expect(status).toBe(1);
    expect(output).toContain('unknown field "devDependency"');
  });
});

describe('lockfile sources and integrity', () => {
  test.each([
    ['a git dependency', { resolved: 'git+ssh://git@example.invalid/someone/example-extra.git#0123abcd' }],
    ['another registry', { resolved: 'https://registry.example.invalid/example-extra/-/example-extra-1.0.0.tgz' }],
    ['a look-alike host', { resolved: 'https://registry.npmjs.org.example.invalid/example-extra/-/example-extra-1.0.0.tgz' }],
    ['plain http', { resolved: 'http://registry.npmjs.org/example-extra/-/example-extra-1.0.0.tgz' }],
    ['credentials in the URL', { resolved: 'https://user:secret@registry.npmjs.org/example-extra/-/example-extra-1.0.0.tgz' }],
    ['a local file', { resolved: 'file:../example-extra' }],
    ['no resolved field', { resolved: undefined }],
  ])('%s fails', (_label, change) => {
    const entry = { ...registryEntry('example-extra'), ...change };
    const { status, output } = run(fixture({ 'node_modules/example-extra': entry }));
    expect(status).toBe(1);
    expect(output).toContain('node_modules/example-extra: resolved from');
    expect(output).toContain('not a https://registry.npmjs.org/ tarball');
  });

  test.each([
    ['no integrity', undefined],
    ['an empty integrity', ''],
    ['only a sha1 hash', 'sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk='],
    ['a malformed sha512', 'sha512-not-base64'],
  ])('%s fails', (_label, integrity) => {
    const entry = { ...registryEntry('example-extra'), integrity };
    const { status, output } = run(fixture({ 'node_modules/example-extra': entry }));
    expect(status).toBe(1);
    expect(output).toContain('node_modules/example-extra: no sha512 integrity hash');
  });

  test('a sha512 next to a weaker hash is enough', () => {
    const entry = { ...registryEntry('example-extra'), integrity: `sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk= ${SHA512}` };
    const { status } = run(fixture({ 'node_modules/example-extra': entry }));
    expect(status).toBe(0);
  });

  test('a linked local package fails', () => {
    const { status, output } = run(
      fixture({
        'node_modules/example-local': { resolved: 'modules/example-local', link: true },
        'modules/example-local': { version: '0.0.1' },
      }),
    );
    expect(status).toBe(1);
    expect(output).toContain('node_modules/example-local: a local package');
    expect(output).toContain('modules/example-local: a local package');
  });

  test('a bundled package fails: no integrity hash of its own', () => {
    const { status, output } = run(fixture({ 'node_modules/example-lib/node_modules/inner': { version: '1.0.0', inBundle: true } }));
    expect(status).toBe(1);
    expect(output).toContain('node_modules/example-lib/node_modules/inner: bundled inside another package');
  });

  test("an entry whose tarball is another package's fails", () => {
    const entry = { ...registryEntry('example-extra'), resolved: registryEntry('other-package').resolved };
    const { status, output } = run(fixture({ 'node_modules/example-extra': entry }));
    expect(status).toBe(1);
    expect(output).toContain('names example-extra but resolves to the tarball of other-package');
  });

  test('an npm: alias is fine when the tarball is the aliased package', () => {
    const entry = { ...registryEntry('string-width'), name: 'string-width' };
    const { status } = run(fixture({ 'node_modules/string-width-cjs': entry }));
    expect(status).toBe(0);
  });

  test('an old lockfile without "packages" fails', () => {
    const { status, output } = run({ ...fixture(), lockfile: { name: 'fixture', lockfileVersion: 1, dependencies: {} } });
    expect(status).toBe(1);
    expect(output).toContain('expected lockfileVersion 2 or 3');
  });
});

describe('analytics, crash-reporting and telemetry denylist', () => {
  // Real package names of such SDKs, or close variants of them.
  const denied = [
    '@sentry/react-native',
    '@sentry-internal/tracing',
    'sentry-expo',
    '@bugsnag/expo',
    'bugsnag-react-native',
    'firebase',
    '@firebase/analytics',
    '@react-native-firebase/app',
    '@react-native-firebase/crashlytics',
    'expo-firebase-analytics',
    '@amplitude/analytics-react-native',
    'amplitude-js',
    '@segment/analytics-react-native',
    'analytics-react-native',
    '@datadog/mobile-react-native',
    'dd-trace',
    'posthog-react-native',
    'mixpanel-react-native',
    'newrelic',
    '@newrelic/newrelic-react-native-agent',
    'appcenter',
    'appcenter-crashes',
    '@rudderstack/rudder-sdk-react-native',
    'rudder-sdk-react-native',
    '@expo/rudder-sdk-node',
    '@opentelemetry/api',
    'otel-react-native',
    'expo-insights',
    '@vercel/speed-insights',
    'applicationinsights',
    '@microsoft/applicationinsights-web',
    'react-native-crash-reporter',
    'instabug-reactnative',
    '@embrace-io/react-native',
    'rollbar',
    'raygun4js',
    '@logrocket/react-native',
    '@heap/react-native-heap',
    'react-native-appsflyer',
    'react-native-device-telemetry',
    'new-relic-agent',
    'Some-Analytics-SDK',
  ];

  // Names that contain a denied string but are ordinary packages. The first five are in the
  // app's lockfile today.
  const allowed = [
    'istanbul-reports',
    '@jest/reporters',
    'istanbul-lib-report',
    'metro',
    'react-native-screens',
    'perfect-scrollbar',
    'react-native-scrollbar',
    'segmented-control',
    '@react-native-segmented-control/segmented-control',
    'heap',
    'audio-amplitude',
    'crash-safe-write-file',
    'tracker-lite',
    'process-entry',
    'hotel-booking',
    'array-gunzip',
    'news-relay',
  ];

  let deniedRun: { status: number | null; output: string };
  let allowedRun: { status: number | null; output: string };

  beforeAll(() => {
    const entries = (names: string[]) =>
      Object.fromEntries(names.map((name) => [`node_modules/${name.toLowerCase()}`, registryEntry(name.toLowerCase())]));
    deniedRun = run(fixture(entries(denied)));
    allowedRun = run(fixture(entries(allowed)));
  });

  test.each(denied)('%s is denied', (name) => {
    expect(deniedRun.status).toBe(1);
    expect(deniedRun.output).toContain(`node_modules/${name.toLowerCase()}: ${name.toLowerCase()} is an analytics`);
  });

  test('every denied name is reported, and nothing else', () => {
    expect(deniedRun.output).toContain(`check-dependencies: FAILED (${denied.length})`);
  });

  test.each(allowed)('%s is not a false positive', (name) => {
    expect(allowedRun.output).not.toContain(`${name}:`);
  });

  test('the ordinary names pass as a whole', () => {
    expect(allowedRun.output).toContain('check-dependencies: OK');
    expect(allowedRun.status).toBe(0);
  });

  test('a denied package hidden behind an npm: alias is still found', () => {
    const entry = { ...registryEntry('@sentry/react-native'), name: '@sentry/react-native' };
    const { status, output } = run(fixture({ 'node_modules/innocent-name': entry }));
    expect(status).toBe(1);
    expect(output).toContain('node_modules/innocent-name: @sentry/react-native is an analytics');
  });

  test('a denied tarball behind an innocent lockfile name is still found', () => {
    const entry = { ...registryEntry('innocent-name'), resolved: registryEntry('@bugsnag/expo').resolved };
    const { status, output } = run(fixture({ 'node_modules/innocent-name': entry }));
    expect(status).toBe(1);
    expect(output).toContain('node_modules/innocent-name: @bugsnag/expo is an analytics');
  });

  test('a denied direct dependency fails even when someone allowlists it', () => {
    const files = fixture({ 'node_modules/posthog-react-native': registryEntry('posthog-react-native') });
    files.packageJson.dependencies = { ...files.packageJson.dependencies, 'posthog-react-native': '^4.0.0' };
    files.allowlist.dependencies['posthog-react-native'] = 'product analytics';
    const { status, output } = run(files);
    expect(status).toBe(1);
    expect(output).toContain('posthog-react-native is an analytics, crash-reporting or telemetry package');
  });
});
