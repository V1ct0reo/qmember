// check-permissions.mjs against fixtures: the merged-manifest mode (check 4), and check 1 on
// app.config.ts and variants of it. The full config mode needs `expo config` and the installed
// node_modules; it runs as `npm run check:permissions`.

import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import type { ExpoConfig } from 'expo/config';

import appConfig from '../../app.config';

const SCRIPT = join(__dirname, '..', 'check-permissions.mjs');
const FIXTURES = join(__dirname, '..', 'fixtures');

function run(args: string[]) {
  const result = spawnSync(process.execPath, [SCRIPT, ...args], { encoding: 'utf8' });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
}

function check(fixture: string) {
  return run(['--manifest-only', join(FIXTURES, fixture)]);
}

describe('check-permissions.mjs --manifest-only', () => {
  test('a release manifest with exactly the ceiling passes', () => {
    const { status, output } = check('merged-release-ok.xml');
    expect(output).toContain('check-permissions: OK');
    expect(status).toBe(0);
  });

  test('an extra storage or location permission fails, including uses-permission-sdk-23', () => {
    const { status, output } = check('merged-release-extra.xml');
    expect(status).toBe(1);
    expect(output).toContain('android.permission.READ_EXTERNAL_STORAGE is not in the ADR 0021 ceiling');
    expect(output).toContain('android.permission.ACCESS_FINE_LOCATION is not in the ADR 0021 ceiling');
  });

  test('a missing ceiling permission fails ("any difference")', () => {
    const { status, output } = check('merged-release-missing.xml');
    expect(status).toBe(1);
    expect(output).toContain('android.permission.RECORD_AUDIO from the ADR 0021 ceiling is missing');
  });

  test('a debug manifest fails with a hint to check the release build', () => {
    const { status, output } = check('merged-debug.xml');
    expect(status).toBe(1);
    expect(output).toContain('SYSTEM_ALERT_WINDOW');
    expect(output).toContain('debug manifest');
  });

  test("only the app's own DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION is exempt", () => {
    const { status, output } = check('merged-release-foreign-receiver.xml');
    expect(status).toBe(1);
    expect(output).toContain('com.example.other.DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION');
  });

  test('a missing file fails', () => {
    const { status } = check('does-not-exist.xml');
    expect(status).toBe(1);
  });
});

describe('check-permissions.mjs --config-only (check 1, the declared config)', () => {
  let dir: string;
  beforeAll(() => {
    dir = mkdtempSync(join(tmpdir(), 'qmember-check-permissions-'));
  });
  afterAll(() => {
    rmSync(dir, { recursive: true, force: true });
  });

  const declared = appConfig.android?.permissions ?? [];
  const blocked = appConfig.android?.blockedPermissions ?? [];

  /** Writes app.config.ts's android permissions, changed as given, in the `expo config` shape. */
  function checkConfig(name: string, android: { permissions: string[]; blockedPermissions: string[] }) {
    const path = join(dir, `${name}.json`);
    const config: Partial<ExpoConfig> = { ...appConfig, android: { ...appConfig.android, ...android } };
    writeFileSync(path, JSON.stringify(config));
    return run(['--config-only', path]);
  }

  test('app.config.ts as written passes', () => {
    expect(declared).toContain('android.permission.ACCESS_NETWORK_STATE');
    const { status, output } = checkConfig('ok', { permissions: declared, blockedPermissions: blocked });
    expect(output).toContain('check-permissions: OK');
    expect(status).toBe(0);
  });

  test('a permission both declared and blocked fails (introspection would hide it)', () => {
    const { status, output } = checkConfig('declared-and-blocked', {
      permissions: [...declared, 'android.permission.READ_EXTERNAL_STORAGE'],
      blockedPermissions: blocked,
    });
    expect(status).toBe(1);
    expect(output).toContain(
      'declares android.permission.READ_EXTERNAL_STORAGE in android.permissions and also blocks it',
    );
    expect(output).toContain('android.permission.READ_EXTERNAL_STORAGE is not in the ADR 0021 ceiling');
  });

  test('a ceiling permission that is also blocked fails', () => {
    const { status, output } = checkConfig('ceiling-blocked', {
      permissions: declared,
      blockedPermissions: [...blocked, 'android.permission.ACCESS_NETWORK_STATE'],
    });
    expect(status).toBe(1);
    expect(output).toContain('declares android.permission.ACCESS_NETWORK_STATE in android.permissions and also blocks it');
    expect(output).toContain('blocks android.permission.ACCESS_NETWORK_STATE, which the ceiling needs');
  });

  test('a permission declared outside the ceiling fails, also in its short form', () => {
    const { status, output } = checkConfig('outside-ceiling', {
      permissions: [...declared, 'BLUETOOTH_CONNECT'],
      blockedPermissions: blocked,
    });
    expect(status).toBe(1);
    expect(output).toContain('android.permission.BLUETOOTH_CONNECT is not in the ADR 0021 ceiling');
  });

  test('a missing ceiling permission fails', () => {
    const { status, output } = checkConfig('missing', {
      permissions: declared.filter((p) => p !== 'android.permission.RECORD_AUDIO'),
      blockedPermissions: blocked,
    });
    expect(status).toBe(1);
    expect(output).toContain('android.permission.RECORD_AUDIO from the ADR 0021 ceiling is missing');
  });

  test('contacts, location, storage and media must stay blocked', () => {
    const { status, output } = checkConfig('unblocked', {
      permissions: declared,
      blockedPermissions: blocked.filter((p) => p !== 'android.permission.READ_CONTACTS'),
    });
    expect(status).toBe(1);
    expect(output).toContain('must block android.permission.READ_CONTACTS');
  });
});
