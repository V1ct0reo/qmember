/**
 * Which build type this binary is (ADR 0021 "Build types", amended 2026-12-13), and the
 * network policy that follows from it (api.md §1.2).
 *
 * - `debug`: a development build that loads JS from Metro (`__DEV__` is true).
 * - `dev`: the M1 test APK built by CI on every pull request. Release-mode with the JS
 *   bundled, so it runs without Metro, under its own application ID (`….dev`).
 * - `production`: everything else. The safe default for anything unrecognised.
 */
export type BuildProfile = 'debug' | 'dev' | 'production';

/** `extra` is `Constants.expoConfig?.extra`, written by app.config.ts at build time. */
export function buildProfileOf(extra: unknown, isDevRuntime: boolean): BuildProfile {
  if (isDevRuntime) return 'debug';
  if (typeof extra === 'object' && extra !== null && (extra as { buildProfile?: unknown }).buildProfile === 'dev') {
    return 'dev';
  }
  return 'production';
}

/**
 * Plain http:// is allowed in debug and dev builds only, and src/api/url.ts limits it to the
 * one server address the user entered. Production builds refuse it (ADR 0021).
 */
export function allowsCleartext(profile: BuildProfile): boolean {
  return profile === 'debug' || profile === 'dev';
}
