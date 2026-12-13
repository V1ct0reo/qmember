// The merged-manifest mode of check-permissions.mjs, against fixtures. The config mode needs
// `expo config` and the installed node_modules; it runs as `npm run check:permissions`.

import { spawnSync } from 'node:child_process';
import { join } from 'node:path';

const SCRIPT = join(__dirname, '..', 'check-permissions.mjs');
const FIXTURES = join(__dirname, '..', 'fixtures');

function check(fixture: string) {
  const result = spawnSync(process.execPath, [SCRIPT, '--manifest-only', join(FIXTURES, fixture)], {
    encoding: 'utf8',
  });
  return { status: result.status, output: `${result.stdout}${result.stderr}` };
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
