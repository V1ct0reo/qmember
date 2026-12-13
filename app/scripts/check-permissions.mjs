#!/usr/bin/env node
// Enforces the Android permission ceiling of ADR 0021 ("Native capabilities, and the
// permission ceiling"). Fails (exit 1) on any difference.
//
// Usage (from app/):
//   node scripts/check-permissions.mjs [path/to/merged/AndroidManifest.xml]
//   node scripts/check-permissions.mjs --manifest-only path/to/merged/AndroidManifest.xml
//
// Without --manifest-only it checks, without building anything:
//   1. the resolved app config (`expo config --type introspect`): android.permissions is
//      exactly the ceiling; blockedPermissions blocks nothing in the ceiling and does block
//      the families ADR 0021 rules out (storage, media, location, contacts);
//   2. the AndroidManifest.xml that `expo prebuild` would generate (the same introspection):
//      its active <uses-permission> entries are exactly the ceiling;
//   3. every Android library manifest in node_modules and modules/ (source manifests and the
//      prebuilt .aar files Expo ships): each permission it declares is either in the ceiling
//      or blocked, so Gradle's manifest merge can't add one silently.
// With a path, it also checks:
//   4. a merged manifest produced by Gradle (app/build/intermediates/merged_manifests/
//      release/.../AndroidManifest.xml): its permissions are exactly the ceiling. This is the
//      check ADR 0021 asks CI to run on the release build. Pass the RELEASE manifest; debug
//      builds add SYSTEM_ALERT_WINDOW for React Native's dev tools.
//
// Maven dependencies of native modules (androidx, media3, later WorkManager) are only visible
// to check 4.
//
// The ceiling below is a copy of the ADR table, kept here on purpose and not imported from
// app.config.ts: changing it must be a deliberate edit of the ADR, the config and this file.

import { spawnSync } from 'node:child_process';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { inflateRawSync } from 'node:zlib';

const APP_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..');

/** ADR 0021, permission column of the "Native capabilities" table. */
const CEILING = new Map([
  ['android.permission.CAMERA', 'record video; scan a printed code (ADR 0020 §6)'],
  ['android.permission.RECORD_AUDIO', 'record video and audio'],
  ['android.permission.FOREGROUND_SERVICE_MICROPHONE', 'long audio recordings (expo-audio)'],
  ['android.permission.RUN_USER_INITIATED_JOBS', 'upload job on Android 14+ (qmember-upload)'],
  ['android.permission.FOREGROUND_SERVICE', 'upload foreground service (qmember-upload)'],
  ['android.permission.FOREGROUND_SERVICE_DATA_SYNC', 'upload on Android 10-13 (qmember-upload)'],
  ['android.permission.POST_NOTIFICATIONS', 'upload progress notification (qmember-upload)'],
  ['android.permission.REQUEST_INSTALL_PACKAGES', 'in-app APK updater (PackageInstaller)'],
]);

/**
 * Not in the ADR table, which lists native capabilities only, but required for any network
 * access (the server, and Metro in development). Reported as a gap in the ADR's table.
 */
const BASELINE = new Map([['android.permission.INTERNET', 'network access (not in the ADR table)']]);

const ALLOWED = new Map([...CEILING, ...BASELINE]);

/** ADR 0021: "No storage permission at all, no MANAGE_EXTERNAL_STORAGE, no location, no contacts." */
const MUST_BE_BLOCKED = [
  'android.permission.READ_EXTERNAL_STORAGE',
  'android.permission.WRITE_EXTERNAL_STORAGE',
  'android.permission.MANAGE_EXTERNAL_STORAGE',
  'android.permission.READ_MEDIA_IMAGES',
  'android.permission.READ_MEDIA_VIDEO',
  'android.permission.READ_MEDIA_AUDIO',
  'android.permission.READ_MEDIA_VISUAL_USER_SELECTED',
  'android.permission.ACCESS_MEDIA_LOCATION',
  'android.permission.ACCESS_FINE_LOCATION',
  'android.permission.ACCESS_COARSE_LOCATION',
  'android.permission.ACCESS_BACKGROUND_LOCATION',
  'android.permission.READ_CONTACTS',
  'android.permission.WRITE_CONTACTS',
];

/**
 * androidx.core declares `<applicationId>.DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION`, a
 * signature-level permission of the app itself, and every modern merged manifest uses it.
 * Allowed in check 4 for the manifest's own package only.
 */
const DYNAMIC_RECEIVER_SUFFIX = '.DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION';

const failures = [];
const fail = (message) => failures.push(message);

function normalise(name) {
  return name.includes('.') ? name : `android.permission.${name}`;
}

function parseAttributes(source) {
  const attributes = {};
  for (const match of source.matchAll(/([\w:.-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')/g)) {
    attributes[match[1]] = match[2] ?? match[3];
  }
  return attributes;
}

/** `<uses-permission>`, `<uses-permission-sdk-23>` and `<uses-permission-sdk-m>` entries. */
function manifestPermissions(xml) {
  const text = xml.replace(/<!--[\s\S]*?-->/g, '');
  const entries = [];
  for (const match of text.matchAll(/<(uses-permission(?:-sdk-23|-sdk-m)?)\b([^>]*)>/g)) {
    const attributes = parseAttributes(match[2]);
    const name = attributes['android:name'];
    if (!name) continue;
    entries.push({ element: match[1], name, removed: attributes['tools:node'] === 'remove' });
  }
  return entries;
}

function manifestPackage(xml) {
  const match = /<manifest\b[^>]*\bpackage\s*=\s*["']([^"']+)["']/.exec(xml);
  return match ? match[1] : null;
}

/** Reads one entry from a zip file (an .aar). Stored and deflated entries; no zip64. */
function readZipEntry(buffer, entryName) {
  let eocd = -1;
  for (let i = buffer.length - 22; i >= Math.max(0, buffer.length - 65557); i--) {
    if (buffer.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd < 0) throw new Error('not a zip file');
  const count = buffer.readUInt16LE(eocd + 10);
  let p = buffer.readUInt32LE(eocd + 16);
  for (let n = 0; n < count; n++) {
    if (buffer.readUInt32LE(p) !== 0x02014b50) throw new Error('corrupt zip central directory');
    const method = buffer.readUInt16LE(p + 10);
    const compressedSize = buffer.readUInt32LE(p + 20);
    const nameLength = buffer.readUInt16LE(p + 28);
    const extraLength = buffer.readUInt16LE(p + 30);
    const commentLength = buffer.readUInt16LE(p + 32);
    const localOffset = buffer.readUInt32LE(p + 42);
    const name = buffer.toString('utf8', p + 46, p + 46 + nameLength);
    if (name === entryName) {
      const start =
        localOffset + 30 + buffer.readUInt16LE(localOffset + 26) + buffer.readUInt16LE(localOffset + 28);
      const data = buffer.subarray(start, start + compressedSize);
      if (method === 0) return data.toString('utf8');
      if (method === 8) return inflateRawSync(data).toString('utf8');
      throw new Error(`unsupported zip compression method ${method}`);
    }
    p += 46 + nameLength + extraLength + commentLength;
  }
  return null;
}

function* walk(dir) {
  let entries;
  try {
    entries = readdirSync(dir, { withFileTypes: true });
  } catch {
    return;
  }
  for (const entry of entries) {
    const path = join(dir, entry.name);
    // Symlinks are neither: skipped, which also avoids cycles through node_modules/.bin.
    if (entry.isDirectory()) yield* walk(path);
    else if (entry.isFile()) yield path;
  }
}

/** Release-relevant Android library manifests: `src/main` source sets and prebuilt .aar files. */
function libraryManifests() {
  const found = [];
  for (const root of ['node_modules', 'modules']) {
    for (const path of walk(join(APP_ROOT, root))) {
      const rel = relative(APP_ROOT, path).split('\\').join('/');
      if (rel.endsWith('/src/main/AndroidManifest.xml')) {
        found.push({ rel, xml: readFileSync(path, 'utf8') });
      } else if (rel.endsWith('.aar')) {
        let xml = null;
        try {
          xml = readZipEntry(readFileSync(path), 'AndroidManifest.xml');
        } catch (error) {
          fail(`${rel}: cannot read its AndroidManifest.xml (${error.message})`);
        }
        if (xml !== null) found.push({ rel: `${rel}!/AndroidManifest.xml`, xml });
      }
    }
  }
  return found;
}

function loadIntrospectedConfig() {
  const require = createRequire(join(APP_ROOT, 'package.json'));
  let cli;
  try {
    cli = require.resolve('expo/bin/cli');
  } catch {
    console.error('check-permissions: expo is not installed. Run `npm ci` in app/ first.');
    process.exit(2);
  }
  const result = spawnSync(process.execPath, [cli, 'config', '--type', 'introspect', '--json'], {
    cwd: APP_ROOT,
    encoding: 'utf8',
    env: { ...process.env, EXPO_NO_TELEMETRY: '1' },
    maxBuffer: 64 * 1024 * 1024,
  });
  if (result.status !== 0) {
    console.error(result.stderr);
    console.error('check-permissions: `expo config --type introspect` failed.');
    process.exit(2);
  }
  return JSON.parse(result.stdout);
}

function compareExact(label, actual, allowed) {
  for (const name of actual) {
    if (!allowed.has(name)) fail(`${label}: ${name} is not in the ADR 0021 ceiling`);
  }
  for (const name of allowed.keys()) {
    if (!actual.has(name)) fail(`${label}: ${name} from the ADR 0021 ceiling is missing`);
  }
}

function checkConfig() {
  const config = loadIntrospectedConfig();
  const android = config.android ?? {};
  const declared = new Set((android.permissions ?? []).map(normalise));
  const blocked = new Set((android.blockedPermissions ?? []).map(normalise));

  // 1. The config itself.
  compareExact('app config android.permissions', declared, ALLOWED);
  for (const name of blocked) {
    if (ALLOWED.has(name)) fail(`app config android.blockedPermissions blocks ${name}, which the ceiling needs`);
  }
  for (const name of MUST_BE_BLOCKED) {
    if (!blocked.has(name)) fail(`app config android.blockedPermissions must block ${name} (ADR 0021)`);
  }

  // 2. The manifest `expo prebuild` would write, after every config plugin ran.
  const manifest = config._internal?.modResults?.android?.manifest?.manifest;
  if (!manifest) {
    fail('expo config --type introspect returned no AndroidManifest.xml');
  } else {
    const generated = new Set();
    for (const element of ['uses-permission', 'uses-permission-sdk-23', 'uses-permission-sdk-m']) {
      for (const entry of manifest[element] ?? []) {
        const name = entry.$?.['android:name'];
        if (name && entry.$['tools:node'] !== 'remove') generated.add(name);
      }
    }
    compareExact('generated AndroidManifest.xml', generated, ALLOWED);
  }

  // 3. Library manifests that Gradle would merge.
  const libraries = libraryManifests();
  for (const { rel, xml } of libraries) {
    for (const entry of manifestPermissions(xml)) {
      if (entry.removed) continue;
      const name = normalise(entry.name);
      if (!ALLOWED.has(name) && !blocked.has(name)) {
        fail(`${rel} declares ${name}: neither in the ceiling nor in android.blockedPermissions`);
      }
    }
  }

  return { config, declared, blocked, libraryCount: libraries.length };
}

function checkMergedManifest(path) {
  if (!existsSync(path)) {
    fail(`${path}: no such file`);
    return null;
  }
  const xml = readFileSync(path, 'utf8');
  if (!xml.trimStart().startsWith('<')) {
    fail(`${path}: not a text XML manifest (pass Gradle's merged manifest, not an APK)`);
    return null;
  }
  const pkg = manifestPackage(xml);
  const actual = new Set();
  for (const entry of manifestPermissions(xml)) {
    if (entry.removed) continue;
    const name = normalise(entry.name);
    if (pkg !== null && name === `${pkg}${DYNAMIC_RECEIVER_SUFFIX}`) continue;
    actual.add(name);
  }
  compareExact(`merged manifest ${path}`, actual, ALLOWED);
  if (actual.has('android.permission.SYSTEM_ALERT_WINDOW')) {
    fail('hint: SYSTEM_ALERT_WINDOW usually means this is a debug manifest; ADR 0021 checks the release build');
  }
  return actual;
}

function main() {
  const args = process.argv.slice(2);
  const manifestOnly = args.includes('--manifest-only');
  const paths = args.filter((a) => !a.startsWith('--'));
  if (args.includes('--help') || paths.length > 1 || (manifestOnly && paths.length !== 1)) {
    console.log('usage: node scripts/check-permissions.mjs [--manifest-only] [merged AndroidManifest.xml]');
    process.exit(args.includes('--help') ? 0 : 2);
  }

  if (!manifestOnly) {
    const { declared, blocked, libraryCount } = checkConfig();
    console.log('Android permissions declared by the app config:');
    for (const name of [...declared].sort()) {
      console.log(`  ${name}${ALLOWED.has(name) ? `  (${ALLOWED.get(name)})` : '  NOT ALLOWED'}`);
    }
    console.log(`Blocked (tools:node="remove"): ${blocked.size} permissions`);
    console.log(`Library manifests scanned: ${libraryCount}`);
  }
  if (paths.length === 1) {
    const actual = checkMergedManifest(resolve(paths[0]));
    if (actual !== null) console.log(`Merged manifest permissions: ${[...actual].sort().join(', ')}`);
  }

  if (failures.length > 0) {
    console.error(`\ncheck-permissions: FAILED (${failures.length})`);
    for (const message of failures) console.error(`  - ${message}`);
    process.exit(1);
  }
  console.log('\ncheck-permissions: OK, within the ADR 0021 ceiling.');
}

main();
