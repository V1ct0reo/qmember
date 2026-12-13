// The build profile switch in app.config.ts (ADR 0021 build types, amended 2026-12-13).
import type { ExpoConfig } from 'expo/config';

function loadConfig(profile: string | undefined): ExpoConfig {
  const saved = process.env.QMEMBER_BUILD_PROFILE;
  if (profile === undefined) delete process.env.QMEMBER_BUILD_PROFILE;
  else process.env.QMEMBER_BUILD_PROFILE = profile;
  try {
    let config: ExpoConfig | undefined;
    jest.isolateModules(() => {
      config = (require('../../app.config') as { default: ExpoConfig }).default;
    });
    return config as ExpoConfig;
  } finally {
    if (saved === undefined) delete process.env.QMEMBER_BUILD_PROFILE;
    else process.env.QMEMBER_BUILD_PROFILE = saved;
  }
}

function buildProperties(config: ExpoConfig): { android?: Record<string, unknown> } {
  const entry = (config.plugins ?? []).find(
    (p): p is [string, { android?: Record<string, unknown> }] => Array.isArray(p) && p[0] === 'expo-build-properties',
  );
  if (!entry) throw new Error('expo-build-properties is not configured');
  return entry[1];
}

describe('app.config.ts build profiles', () => {
  it.each([undefined, 'production'])('production (%s) keeps the permanent ID and no cleartext', (profile) => {
    const config = loadConfig(profile);
    expect(config.android?.package).toBe('io.github.v1ct0reo.qmember');
    expect(config.name).toBe('Qmember');
    expect(config.extra).toEqual({ buildProfile: 'production' });
    expect(buildProperties(config).android?.usesCleartextTraffic).toBeUndefined();
  });

  it('dev gets its own ID and name, the runtime marker and cleartext', () => {
    const config = loadConfig('dev');
    expect(config.android?.package).toBe('io.github.v1ct0reo.qmember.dev');
    expect(config.name).toBe('Qmember Dev');
    expect(config.extra).toEqual({ buildProfile: 'dev' });
    expect(buildProperties(config).android?.usesCleartextTraffic).toBe(true);
  });

  it('keeps the same permission ceiling in both profiles', () => {
    const prod = loadConfig(undefined);
    const dev = loadConfig('dev');
    expect(dev.android?.permissions).toEqual(prod.android?.permissions);
    expect(dev.android?.blockedPermissions).toEqual(prod.android?.blockedPermissions);
  });

  it('refuses an unknown profile instead of silently building production', () => {
    expect(() => loadConfig('preview')).toThrow(/QMEMBER_BUILD_PROFILE/);
  });
});
