#!/usr/bin/env node
// Enforces the Android permission ceiling of ADR 0021 ("Native capabilities, and the
// permission ceiling"). Fails (exit 1) on any difference.
//
// Usage (from app/):
//   node scripts/check-permissions.mjs [path/to/merged/AndroidManifest.xml]
//   node scripts/check-permissions.mjs --manifest-only path/to/merged/AndroidManifest.xml
//   node scripts/check-permissions.mjs --config-only path/to/public-config.json
//
// Without --manifest-only it checks, without building anything:
//   1. the declared app config (`expo config --type public`): android.permissions is exactly
//      the ceiling; nothing is both declared and blocked; blockedPermissions blocks nothing in
//      the ceiling and does block the families ADR 0021 rules out (storage, media, location,
//      contacts). The public config is used on purpose: `--type introspect` has already
//      dropped blocked entries from android.permissions, so a permission that is declared
//      and also blocked would be invisible there.
//   2. the AndroidManifest.xml that `expo prebuild` would generate (`expo config --type
//      introspect`): its active <uses-permission> entries are exactly the ceiling. This is
//      an APPROXIMATION: introspection runs the config plugins' manifest mods on Expo's
//      template without generating the project, and it sees no library or Maven manifest.
//   3. every Android library manifest in node_modules and modules/ (source manifests and the
//      prebuilt .aar files Expo ships): each permission it declares is either in the ceiling
//      or blocked, so Gradle's manifest merge can't add one silently.
// With a path, it also checks:
//   4. a merged manifest produced by Gradle (app/build/intermediates/merged_manifests/
//      release/.../AndroidManifest.xml): its permissions are exactly the ceiling. This is the
//      check ADR 0021 asks CI to run on the release build, and it is AUTHORITATIVE: checks 2
//      and 3 only predict its result. Pass the RELEASE manifest; debug builds add
//      SYSTEM_ALERT_WINDOW for React Native's dev tools.
// --config-only runs check 1 alone on a saved `expo config --type public --json` output
// (the tests use it on variants of app.config.ts).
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
  ['android.permission.INTERNET', 'network access: the server, and Metro in development'],
  ['android.permission.ACCESS_NETWORK_STATE', 'unmetered-by-default upload constraint (ADR 0016)'],
  ['android.permission.WAKE_LOCK', 'WorkManager upload on Android 10-13 (qmember-upload; ADR 0023 §9)'],
  ['android.permission.RECEIVE_BOOT_COMPLETED', 'upload queue survives a reboot (qmember-upload; ADR 0023 §9)'],
]);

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

function loadExpoConfig(type) {
  const require = createRequire(join(APP_ROOT, 'package.json'));
  let cli;
  try {
    cli = require.resolve('expo/bin/cli');
  } catch {
    console.error('check-permissions: expo is not installed. Run `npm ci` in app/ first.');
    process.exit(2);
  }
  const result = spawnSync(process.execPath, [cli, 'config', '--type', type, '--json'], {
    cwd: APP_ROOT,
    encoding: 'utf8',
    env: { ...process.env, EXPO_NO_TELEMETRY: '1' },
    maxBuffer: 64 * 1024 * 1024,
  });
  if (result.status !== 0) {
    console.error(result.stderr);
    console.error(`check-permissions: \`expo config --type ${type}\` failed.`);
    process.exit(2);
  }
  return JSON.parse(result.stdout);
}

function loadConfigFile(path) {
  try {
    return JSON.parse(readFileSync(path, 'utf8'));
  } catch (error) {
    console.error(`check-permissions: cannot read ${path} (${error.message})`);
    process.exit(2);
  }
}

function compareExact(label, actual, allowed) {
  for (const name of actual) {
    if (!allowed.has(name)) fail(`${label}: ${name} is not in the ADR 0021 ceiling`);
  }
  for (const name of allowed.keys()) {
    if (!actual.has(name)) fail(`${label}: ${name} from the ADR 0021 ceiling is missing`);
  }
}

/** Check 1: the declared config (`expo config --type public`), before any entry is dropped. */
function checkDeclaredConfig(config) {
  const android = config.android ?? {};
  const declared = new Set((android.permissions ?? []).map(normalise));
  const blocked = new Set((android.blockedPermissions ?? []).map(normalise));

  for (const name of declared) {
    if (blocked.has(name)) {
      fail(`app config declares ${name} in android.permissions and also blocks it in android.blockedPermissions`);
    }
  }
  compareExact('app config android.permissions', declared, CEILING);
  for (const name of blocked) {
    if (CEILING.has(name)) fail(`app config android.blockedPermissions blocks ${name}, which the ceiling needs`);
  }
  for (const name of MUST_BE_BLOCKED) {
    if (!blocked.has(name)) fail(`app config android.blockedPermissions must block ${name} (ADR 0021)`);
  }
  return { declared, blocked };
}

/**
 * Check 2: the manifest `expo prebuild` would write, after every config plugin ran. An
 * approximation of the real build; the merged-manifest check (4) is authoritative.
 */
function checkGeneratedManifest(introspected) {
  const manifest = introspected._internal?.modResults?.android?.manifest?.manifest;
  if (!manifest) {
    fail('expo config --type introspect returned no AndroidManifest.xml');
    return;
  }
  const generated = new Set();
  for (const element of ['uses-permission', 'uses-permission-sdk-23', 'uses-permission-sdk-m']) {
    for (const entry of manifest[element] ?? []) {
      const name = entry.$?.['android:name'];
      if (name && entry.$['tools:node'] !== 'remove') generated.add(name);
    }
  }
  compareExact('generated AndroidManifest.xml', generated, CEILING);
}

/** Check 3: library manifests that Gradle would merge. Returns how many were scanned. */
function checkLibraryManifests(blocked) {
  const libraries = libraryManifests();
  for (const { rel, xml } of libraries) {
    for (const entry of manifestPermissions(xml)) {
      if (entry.removed) continue;
      const name = normalise(entry.name);
      if (!CEILING.has(name) && !blocked.has(name)) {
        fail(`${rel} declares ${name}: neither in the ceiling nor in android.blockedPermissions`);
      }
    }
  }
  return libraries.length;
}

function printDeclared(declared, blocked) {
  console.log('Android permissions declared by the app config:');
  for (const name of [...declared].sort()) {
    let note = CEILING.has(name) ? `  (${CEILING.get(name)})` : '  NOT IN THE CEILING';
    if (blocked.has(name)) note += '  ALSO BLOCKED';
    console.log(`  ${name}${note}`);
  }
  console.log(`Blocked (tools:node="remove"): ${blocked.size} permissions`);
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
  compareExact(`merged manifest ${path}`, actual, CEILING);
  if (actual.has('android.permission.SYSTEM_ALERT_WINDOW')) {
    fail('hint: SYSTEM_ALERT_WINDOW usually means this is a debug manifest; ADR 0021 checks the release build');
  }
  return actual;
}

const USAGE = [
  'usage: node scripts/check-permissions.mjs [merged AndroidManifest.xml]',
  '       node scripts/check-permissions.mjs --manifest-only <merged AndroidManifest.xml>',
  '       node scripts/check-permissions.mjs --config-only <expo config --type public --json output>',
].join('\n');

function main() {
  const args = process.argv.slice(2);
  const manifestOnly = args.includes('--manifest-only');
  const configOnly = args.includes('--config-only');
  const help = args.includes('--help');
  const unknown = args.filter((a) => a.startsWith('--') && !['--manifest-only', '--config-only', '--help'].includes(a));
  const paths = args.filter((a) => !a.startsWith('--'));
  if (
    help ||
    unknown.length > 0 ||
    paths.length > 1 ||
    (manifestOnly && configOnly) ||
    ((manifestOnly || configOnly) && paths.length !== 1)
  ) {
    console.log(USAGE);
    process.exit(help ? 0 : 2);
  }

  if (configOnly) {
    const { declared, blocked } = checkDeclaredConfig(loadConfigFile(resolve(paths[0])));
    printDeclared(declared, blocked);
  } else {
    if (!manifestOnly) {
      const { declared, blocked } = checkDeclaredConfig(loadExpoConfig('public'));
      checkGeneratedManifest(loadExpoConfig('introspect'));
      const libraryCount = checkLibraryManifests(blocked);
      printDeclared(declared, blocked);
      console.log(`Library manifests scanned: ${libraryCount}`);
    }
    if (paths.length === 1) {
      const actual = checkMergedManifest(resolve(paths[0]));
      if (actual !== null) console.log(`Merged manifest permissions: ${[...actual].sort().join(', ')}`);
    }
  }

  if (failures.length > 0) {
    console.error(`\ncheck-permissions: FAILED (${failures.length})`);
    for (const message of failures) console.error(`  - ${message}`);
    process.exit(1);
  }
  console.log('\ncheck-permissions: OK, within the ADR 0021 ceiling.');
}

main();
