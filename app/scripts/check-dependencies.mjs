#!/usr/bin/env node
// Enforces the dependency rule of ADR 0021 ("Security invariants"): no analytics,
// crash-reporting or telemetry SDK, ever (ADR 0013), CI-enforced by a dependency allowlist
// over package-lock.json. The Gradle dependency tree is checked once CI builds the APK.
// Fails (exit 1) when:
//
//   1. a direct dependency in package.json has no entry in dependency-allowlist.json under
//      the same field (dependencies, devDependencies, ...), an allowlist entry names no
//      direct dependency, or a reason is not a single non-empty line;
//   2. a lockfile entry is not a tarball from https://registry.npmjs.org/ (git, file:,
//      link, bundled or another registry), has no sha512 integrity hash, or its tarball
//      belongs to a different package than the entry names;
//   3. any package name in the lockfile, direct or transitive, is an analytics,
//      crash-reporting or telemetry package (DENIED_* below). The real name behind an
//      npm: alias and the name in the tarball URL are checked too.
//
// Usage (from app/):
//   node scripts/check-dependencies.mjs [--package-json <path>] [--lockfile <path>]
//                                       [--allowlist <path>]
//
// It reads JSON only and imports nothing from node_modules, so CI runs it before `npm ci`:
// the install scripts of a denied package never get to run.

import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const APP_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..');

const DEPENDENCY_FIELDS = ['dependencies', 'devDependencies', 'optionalDependencies', 'peerDependencies'];

const REGISTRY = 'https://registry.npmjs.org';

/** A tarball URL: /<name>/-/<file>.tgz or /@<scope>/<name>/-/<file>.tgz. */
const TARBALL_PATH = /^\/((?:@[^/]+\/)?[^/@]+)\/-\/[^/]+\.tgz$/;

/** One sha512 Subresource Integrity hash: 64 bytes in base64. */
const SHA512 = /^sha512-[A-Za-z0-9+/]{86}==$/;

// The denylist. Package names are matched three ways, to catch the vendors without flagging
// ordinary packages (the tests list both). Extend it whenever a new vendor turns up.

/** npm scopes that belong to analytics, crash-reporting or telemetry vendors. */
const DENIED_SCOPES = new Set([
  '@amplitude',
  '@appcenter',
  '@appdynamics',
  '@appsflyer',
  '@braze',
  '@bugsnag',
  '@clevertap',
  '@datadog',
  '@dynatrace',
  '@embrace-io',
  '@firebase',
  '@fullstory',
  '@heap',
  '@honeybadger-io',
  '@instabug',
  '@logrocket',
  '@mixpanel',
  '@newrelic',
  '@opentelemetry',
  '@posthog',
  '@raygun',
  '@react-native-firebase',
  '@rollbar',
  '@rudderstack',
  '@segment',
  '@sentry',
  '@sentry-internal',
  '@smartlook',
  '@statsig',
]);

// A name is split into words at `@`, `/`, `-`, `_` and `.`: `@react-native-firebase/app` is
// react, native, firebase, app.

/**
 * Distinctive strings, matched inside each word: `raygun4js`, `newrelic`, `crashreporter`.
 * Only strings that no ordinary word contains belong here: `rollbar` would match `scrollbar`,
 * `otel` would match `hotel`, `segment` would match `segmented`, so those are scopes or whole
 * words instead. Never matched across words, or `process-entry` would contain `sentry`.
 */
const DENIED_SUBSTRINGS = [
  'analytics',
  'appcenter',
  'appdynamics',
  'appmetrica',
  'appsflyer',
  'applicationinsights',
  'bugfender',
  'bugsnag',
  'clevertap',
  'crashlytics',
  'crashreport',
  'datadog',
  'dynatrace',
  'firebase',
  'fullstory',
  'instabug',
  'kochava',
  'logrocket',
  'mixpanel',
  'newrelic',
  'posthog',
  'raygun',
  'rudderstack',
  'segmentio',
  'sentry',
  'smartlook',
  'telemetry',
];

/** Two adjacent words that spell a denied string together: `crash-reporter`, `new-relic`. */
const DENIED_PHRASES = ['appcenter', 'crashreport', 'newrelic', 'rudderstack'];

/** Whole words that are too short or too common to match inside other words. */
const DENIED_WORDS = new Set(['countly', 'honeybadger', 'insights', 'matomo', 'otel', 'rollbar', 'rudder']);

/** Exact names whose words alone are too generic to deny. */
const DENIED_NAMES = new Set(['amplitude', 'amplitude-js', 'dd-trace', 'expo-insights']);

/** Why `name` is denied, or null. */
function deniedBecause(name) {
  const lower = name.toLowerCase();
  if (DENIED_NAMES.has(lower)) return `name ${lower}`;
  if (lower.startsWith('@')) {
    const scope = lower.split('/')[0];
    if (DENIED_SCOPES.has(scope)) return `scope ${scope}`;
  }
  const words = lower.split(/[@/._-]+/).filter(Boolean);
  for (const word of words) {
    if (DENIED_WORDS.has(word)) return `word "${word}"`;
    const fragment = DENIED_SUBSTRINGS.find((f) => word.includes(f));
    if (fragment !== undefined) return `contains "${fragment}"`;
  }
  for (let i = 0; i + 1 < words.length; i++) {
    const pair = words[i] + words[i + 1];
    const phrase = DENIED_PHRASES.find((p) => pair.startsWith(p) && p.startsWith(words[i]));
    if (phrase !== undefined) return `contains "${words[i]}-${words[i + 1]}"`;
  }
  return null;
}

const failures = [];
const fail = (message) => failures.push(message);

function readJson(path, what) {
  try {
    return JSON.parse(readFileSync(path, 'utf8'));
  } catch (error) {
    console.error(`check-dependencies: cannot read ${what} ${path} (${error.message})`);
    process.exit(2);
  }
}

function isObject(value) {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** 1. Every direct dependency has an allowlist entry with a reason, and nothing else does. */
function checkAllowlist(pkg, allowlist) {
  let count = 0;
  for (const key of Object.keys(allowlist)) {
    if (key !== '$comment' && !DEPENDENCY_FIELDS.includes(key)) {
      fail(`dependency-allowlist.json: unknown field "${key}" (expected ${DEPENDENCY_FIELDS.join(', ')})`);
    }
  }
  for (const field of DEPENDENCY_FIELDS) {
    const declared = isObject(pkg[field]) ? pkg[field] : {};
    const allowed = allowlist[field] ?? {};
    if (!isObject(allowed)) {
      fail(`dependency-allowlist.json: "${field}" must be an object of name: reason`);
      continue;
    }
    for (const name of Object.keys(declared)) {
      count++;
      if (!Object.prototype.hasOwnProperty.call(allowed, name)) {
        fail(`package.json ${field}: ${name} is not in dependency-allowlist.json ${field}`);
      }
    }
    for (const [name, reason] of Object.entries(allowed)) {
      if (!Object.prototype.hasOwnProperty.call(declared, name)) {
        fail(`dependency-allowlist.json ${field}: ${name} is not a direct ${field} entry of package.json`);
      }
      if (typeof reason !== 'string' || reason.trim() === '' || /[\r\n]/.test(reason)) {
        fail(`dependency-allowlist.json ${field}: ${name} needs a one-line reason`);
      }
    }
  }
  return count;
}

/** The package name a lockfile path installs: what follows the last `node_modules/`. */
function nameFromPath(path) {
  const at = path.lastIndexOf('node_modules/');
  return at < 0 ? null : path.slice(at + 'node_modules/'.length);
}

/** The package name in a registry tarball URL, or null when it isn't one. */
function nameFromTarball(resolved) {
  if (typeof resolved !== 'string' || !resolved.startsWith(`${REGISTRY}/`)) return null;
  let url;
  try {
    url = new URL(resolved);
  } catch {
    return null;
  }
  if (url.origin !== REGISTRY || url.username !== '' || url.password !== '' || url.search !== '' || url.hash !== '') {
    return null;
  }
  const match = TARBALL_PATH.exec(url.pathname);
  return match ? match[1] : null;
}

/** 2 and 3. Every lockfile entry: source, integrity and name. */
function checkLockfile(lock) {
  if (!isObject(lock) || ![2, 3].includes(lock.lockfileVersion) || !isObject(lock.packages)) {
    fail('package-lock.json: expected lockfileVersion 2 or 3 with a "packages" map (npm 7 or later)');
    return { count: 0 };
  }
  let count = 0;
  for (const [path, entry] of Object.entries(lock.packages)) {
    if (path === '') continue; // The app itself.
    count++;
    const installedAs = nameFromPath(path);
    const names = new Set();
    if (installedAs !== null) names.add(installedAs);
    if (isObject(entry) && typeof entry.name === 'string') names.add(entry.name); // npm: alias

    if (!isObject(entry)) {
      fail(`package-lock.json ${path}: not an object`);
      continue;
    }
    if (installedAs === null || entry.link === true) {
      fail(`package-lock.json ${path}: a local package (link or workspace), not a registry tarball`);
    } else if (entry.inBundle === true) {
      fail(`package-lock.json ${path}: bundled inside another package, so not verified by its own integrity hash`);
    } else {
      const tarballName = nameFromTarball(entry.resolved);
      if (tarballName === null) {
        fail(`package-lock.json ${path}: resolved from ${entry.resolved ?? '(nowhere)'}, not a ${REGISTRY}/ tarball`);
      } else {
        names.add(tarballName);
        const realName = typeof entry.name === 'string' ? entry.name : installedAs;
        if (tarballName !== realName) {
          fail(`package-lock.json ${path}: names ${realName} but resolves to the tarball of ${tarballName}`);
        }
      }
      const hashes = typeof entry.integrity === 'string' ? entry.integrity.trim().split(/\s+/) : [];
      if (!hashes.some((hash) => SHA512.test(hash))) {
        fail(`package-lock.json ${path}: no sha512 integrity hash (${entry.integrity ?? 'none'})`);
      }
    }

    for (const name of names) {
      const because = deniedBecause(name);
      if (because !== null) {
        fail(
          `package-lock.json ${path}: ${name} is an analytics, crash-reporting or telemetry package (${because}); ADR 0021 rules these out`,
        );
      }
    }
  }
  return { count };
}

function parseArgs(argv) {
  const options = {
    packageJson: resolve(APP_ROOT, 'package.json'),
    lockfile: resolve(APP_ROOT, 'package-lock.json'),
    allowlist: resolve(APP_ROOT, 'dependency-allowlist.json'),
  };
  const flags = { '--package-json': 'packageJson', '--lockfile': 'lockfile', '--allowlist': 'allowlist' };
  for (let i = 0; i < argv.length; i++) {
    const key = flags[argv[i]];
    if (argv[i] === '--help' || key === undefined || i + 1 >= argv.length) {
      console.log(
        'usage: node scripts/check-dependencies.mjs [--package-json <path>] [--lockfile <path>] [--allowlist <path>]',
      );
      process.exit(argv[i] === '--help' ? 0 : 2);
    }
    options[key] = resolve(argv[++i]);
  }
  return options;
}

function main() {
  const options = parseArgs(process.argv.slice(2));
  const pkg = readJson(options.packageJson, 'package.json');
  const lock = readJson(options.lockfile, 'lockfile');
  const allowlist = readJson(options.allowlist, 'allowlist');

  let direct = 0;
  if (isObject(allowlist)) direct = checkAllowlist(pkg, allowlist);
  else fail('dependency-allowlist.json: not an object');
  const { count } = checkLockfile(lock);

  if (failures.length > 0) {
    console.error(`check-dependencies: FAILED (${failures.length})`);
    for (const message of failures) console.error(`  - ${message}`);
    process.exit(1);
  }
  console.log(
    `check-dependencies: OK. ${direct} direct dependencies allowlisted; ${count} lockfile packages, ` +
      `all sha512-pinned tarballs from ${REGISTRY}/, none on the analytics, crash-reporting or telemetry denylist.`,
  );
}

main();
