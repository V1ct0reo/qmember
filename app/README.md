# Qmember Android app

React Native and Expo (TypeScript), as decided in
[ADR 0021](../docs/architecture/decisions/0021-android-app-expo-signed-ota.md). The app shares
nothing with the Go server except the HTTP contract in
[`docs/architecture/api.md`](../docs/architecture/api.md).

**Status: the Quilt design (ADR 0025).** The app connects to a server and pairs with a typed
code or an invite link. Then:
- **Memories, Years, Albums, QR codes:** one overview component with four layouts, the colour of
  each decade behind its memories, choosing a range by holding and dragging, picture size by
  two fingers. Years shows only the time that has memories, in rows of
  decades, years, seasons or months (two fingers or the switch). (The code calls the Memories tab
  `library`.)
- **One memory:** a card that turns over; title, date, people, tags and story are handwritten on
  its back and changed there.
- **Albums**, shared ones and those that stand for real ones on the shelf (ADR 0023, 0025).
- **QR codes:** the server draws every label; the app collects them on a sheet, changes their
  look, and hands the page to Android's print dialog.
- **Adding:** record a voice, take photos and films, choose many pictures at once, sound files and
  documents. The native module uploads them: resumable, in the background, Wi-Fi by default with
  a per-item mobile-data override.

Expo SDK 58 (React Native 0.88). There is no EAS project, no `expo-updates` (over-the-air
updates arrive in M2), and no analytics, crash-reporting or telemetry SDK, ever (ADR 0013,
kept by ADR 0021).

## Layout

```
app/
├── app.config.ts            app config: name, package, permission ceiling, plugins
├── dependency-allowlist.json  every direct dependency, with the reason it is there
├── index.ts                 entry point
├── jest.contract.config.js  Jest config of the live contract test (see below)
├── assets/fonts/            Figtree, Fraunces, Kalam (static, subset) with their OFL licences
├── assets/icon/             the app icon: SVGs, and the PNGs rendered from them (scripts/render-icons.sh)
├── src/
│   ├── App.tsx              providers and navigation (React Navigation native stack)
│   ├── theme.ts, ui.tsx     the design's tokens and shared controls
│   ├── api/                 typed /api/v1 client, written by hand from api.md, plus tests
│   ├── model/               pure logic with tests: time, layouts and ranges, search, cards, sheet
│   ├── state/               server address and pairing, the mirror of the archive, view settings
│   ├── components/          overview, quilt, pictures, icons, album and selection sheets
│   ├── memory/              front and back of a card, and the three editors
│   ├── labels/              label previews, the flow of making and printing codes
│   ├── uploads/             queue labels, adding files, the queue polling hook
│   ├── albums/              who may do what with an album, names and sharing labels
│   └── screens/             one file per screen or tab
├── modules/qmember-upload/  local Expo module: the native upload queue (Kotlin) and its TS interface
└── scripts/
    ├── check-permissions.mjs   enforces the ADR 0021 permission ceiling
    ├── check-dependencies.mjs  enforces the ADR 0021 dependency allowlist
    └── fixtures/               merged-manifest fixtures for the permission check's tests
```

## Commands

Telemetry stays off. The npm scripts that run the Expo CLI (`npm start`, `npm run android`)
set `EXPO_NO_TELEMETRY=1` themselves, and a test fails on any that doesn't. For `npx expo` by
hand, set it in your shell profile; CI sets it too. Use `npx expo install <package>` to add
dependencies, so versions match the SDK, give each new direct dependency a line in
`dependency-allowlist.json`, and commit `package-lock.json`.

```sh
export EXPO_NO_TELEMETRY=1
npm ci                      # install exactly what package-lock.json says
npm run typecheck           # tsc --noEmit
npm test                    # Jest (jest-expo preset)
npm run check:permissions   # ADR 0021 permission ceiling, see below
npm run check:dependencies  # ADR 0021 dependency allowlist, see below
npx expo config --type public   # the resolved config, including android.permissions
```

`.github/workflows/app.yml` runs all but the last on every push and pull request, the
dependency check first, before `npm ci`.

### The contract test against a real server

The unit tests in `src/api/__tests__/` check the client against `api.md` with a mocked
`fetch`. `src/api/__tests__/contract.live.test.ts` checks it against a real qmember server:
health, pairing, a tus upload in two parts (plain `fetch`, as the native module will speak
tus), finalise and its idempotent retry, the list, playback with a `Range` request, and the
error shape. `npm test` skips it (it runs only when `QMEMBER_CONTRACT_ADMIN_URL` is set). Run
it from the repository root, after `npm ci` here, with Go and ffmpeg installed:

```sh
scripts/contract-test.sh
```

The script builds and starts the server on a temporary data root, mints a pairing code, makes
a clip with ffmpeg, runs the file with `jest.contract.config.js`, and always stops the server.
That config is the jest-expo preset without its setup files, because they replace `fetch` with
Expo's native fetch, a stub under Jest; the client then uses Node's `fetch`. CI runs the script
in `.github/workflows/contract.yml` (docs/ENGINEERING.md §2).

## Test APK from CI (the dev build profile)

Every pull request to `main` that touches `app/` runs `.github/workflows/app-build.yml`. It
builds a release-mode APK with the JavaScript bundled (no Metro needed), checks the merged
release manifest against the permission ceiling, and attaches the APK to the run as an
artifact named `qmember-dev-<commit>-devkey`. On the phone: open the pull request's checks,
then the `app-build` run, download the artifact, unzip it, and install the APK (allow
installs from the browser or file manager once).

- It installs as **Qmember Dev** (`io.github.v1ct0reo.qmember.dev`), next to any other build
  type, never over it.
- It is signed with the project's **dev key** (GitHub secret `QMEMBER_DEV_KEYSTORE_B64`; the
  owner keeps the keystore outside the repository). Each new dev APK therefore installs over
  the previous one and keeps the pairing. The production key is a separate key, created in M3,
  and never used by CI.
- Plain HTTP works as in debug builds: only to the one server address you enter.
- Build it locally the same way: `QMEMBER_BUILD_PROFILE=dev npx expo prebuild --platform
  android`, copy the dev keystore to `android/app/debug.keystore`, then
  `(cd android && ./gradlew :app:assembleRelease)`. Or install directly over USB/ADB with
  `adb install -r android/app/build/outputs/apk/release/app-release.apk`.

## How development will work

1. **Server.** Run it from source on the dev box (ADR 0022 §3, `server/README.md`): from
   `server/`, `go run ./cmd/qmember serve --plane=all --data ../dev-data --admin-listen
   <address>:8781`. The admin plane (API) listens on port 8781 and the viewer plane
   (playback, printed codes) on 8780.
2. **Debug build.** Generate the Android project locally and build a debug APK:
   `npx expo prebuild --platform android`, then Gradle `assembleDebug` (or
   `npm run android`, which runs `expo run:android`). The generated `android/` folder is git-ignored and regenerated
   whenever the config changes. Install the APK on a phone over USB or as a file. No Expo
   cloud service is involved.
3. **Metro.** `npm start` runs the Metro dev server, and the debug build loads its JavaScript
   from there with live reload. Metro listens on port 8081 by default; if that port is taken,
   start it with `npm start -- --port <port>`. Over USB, `adb reverse tcp:8081 tcp:<port>`
   lets the phone reach it; over the network, set the bundler address in React Native's dev
   menu.
4. **Server address.** In the app, open **Server** and enter the admin plane's base URL, for
   example `http://100.64.12.34:8781`: the dev box's NetBird name or address, or a LAN
   address if the admin plane is bound to one. Prefer NetBird: WireGuard encrypts the plain
   HTTP, while over the bare LAN the device token travels unencrypted. **Check connection**
   calls `GET /api/v1/health` and shows the server's version next to the app's.
5. **Pairing.** Create a pairing code on the server's admin page and type it into **Pair**
   (ADR 0015), or open an invite link (below). The device token is stored with
   `expo-secure-store` (Android Keystore) and is only ever sent to that one server. Changing
   the server address forgets the pairing.
6. **Memories and playback.** Memories shows the full list from `GET /api/v1/memories`.
   Playback goes through the viewer plane (`viewer_base_url` + `paths.media`, no token), the
   same path a printed QR code uses (api.md §3.7).

### Plain HTTP

Only debug builds and the dev profile may use `http://`, only to the one configured host
(api.md §1.2, ADR 0021), and only when that host is private (ADR 0023 §7, OQ #28):
`localhost`, an IP literal in 127/8, 10/8, 172.16/12, 192.168/16, 100.64/10 (NetBird), `::1`
or fc00::/7, or a name ending in `.local`, `.lan`, `.home.arpa`, `.internal` or
`.netbird.cloud`. Any other name needs `https://`. The upload module checks the same rule
again before it sends the token (`Origins.kt`). Android can't pin a host the user types in at runtime: the generated
debug manifest, and the dev profile's `usesCleartextTraffic`, allow cleartext for every host.
So `src/api/url.ts` enforces the rule (`src/state/buildProfile.ts` decides which builds may).
Production builds accept only `https://` there, and Android itself refuses cleartext in them,
because `usesCleartextTraffic` is never switched on for production. The viewer address the server
reports is accepted over `http://` only on the same host as the admin address. Preview
builds with their one baked cleartext hostname are M2.

## Navigation: React Navigation, not Expo Router

The app uses React Navigation's native stack, configured in code (`src/App.tsx`):

- **One incoming link, nothing else.** Expo Router makes every screen a route that other
  apps and web pages can open with parameters. This app holds the camera, the microphone and
  a device token. The only link it answers is an invite (ADR 0023 §2):
  `qmember-dev://join?server=<admin address>&invite=qmi_…` (`qmember://` in production; the
  server's `invite_app_scheme` must match). `src/App.tsx` hands such a link to the **Join**
  screen and ignores every other URL. Join shows the server address and does nothing until
  the user taps Join; the address goes through the same plain-HTTP rule as a typed one. The
  landing page's own address (`http://<admin address>/invite/qmi_…`) can also be pasted on
  the Pair screen. There is no linking configuration, so no other screen can be opened from
  outside. Scanning a printed code (ADR 0020 §6) happens inside the app.
- **Fewer moving parts.** A dozen screens don't need file-based routing or its build-time route
  generation. Expo Router is built on React Navigation anyway, so moving to it later would
  be a small step.

## The permission ceiling (ADR 0021)

`app.config.ts` declares exactly the permissions in ADR 0021's table. Its
`android.blockedPermissions` list strips everything else that Expo's template or a library
would merge in. In particular, the app has no storage or media-library permission at all:
the pickers grant access file by file.

| Permission | Why |
|---|---|
| `CAMERA` | record video; scan a printed code |
| `RECORD_AUDIO` | record video and audio |
| `FOREGROUND_SERVICE_MICROPHONE` | long audio recordings |
| `RUN_USER_INITIATED_JOBS`, `FOREGROUND_SERVICE`, `FOREGROUND_SERVICE_DATA_SYNC`, `POST_NOTIFICATIONS` | resumable uploads (qmember-upload) |
| `REQUEST_INSTALL_PACKAGES` | in-app APK updater |
| `INTERNET` | network access: the server, and Metro in development |
| `ACCESS_NETWORK_STATE` | the upload module's unmetered-by-default constraint (ADR 0016) |
| `WAKE_LOCK`, `RECEIVE_BOOT_COMPLETED` | WorkManager on Android 10 to 13; the upload queue continues after a reboot |

`npm run check:permissions` fails on any difference. It checks:

1. the declared config, via `expo config --type public`: the declared list is exactly the
   ceiling; nothing is both declared and blocked; nothing in the ceiling is blocked; storage,
   media, location and contacts are blocked. It reads the public config on purpose:
   `--type introspect` has already dropped blocked entries from `android.permissions`, so a
   permission that is declared and also blocked would not show up there;
2. the `AndroidManifest.xml` that `expo prebuild` would generate, after every config plugin
   ran (`expo config --type introspect`). This is an **approximation**: introspection runs
   the plugins' manifest changes on Expo's template without generating the project, and it
   sees no library or Maven manifest;
3. every Android library manifest in `node_modules/` and `modules/`, including the prebuilt
   `.aar` files Expo ships: each permission is either in the ceiling or blocked.

Given a path, it also checks a manifest that Gradle merged, which is the check ADR 0021 asks
CI to run on the release build. Once CI builds an APK, this merged-manifest check is the
**authoritative** one; checks 2 and 3 only predict its result:

```sh
npm run check:permissions -- android/app/build/intermediates/merged_manifests/release/<task>/AndroidManifest.xml
```

Only this merged-manifest check sees permissions from Maven dependencies (androidx, media3,
and later WorkManager). Debug builds add `SYSTEM_ALERT_WINDOW` and `ACCESS_LOCAL_NETWORK`
for React Native's dev tools, so check the release manifest.

The ceiling is written down twice on purpose: in `app.config.ts` and in
`scripts/check-permissions.mjs`. Changing it means amending the ADR and editing both files.

## The dependency allowlist (ADR 0021)

No analytics, crash-reporting or telemetry SDK, ever. `npm run check:dependencies` enforces
that over `package-lock.json` and fails when:

1. a direct dependency in `package.json` has no entry in `dependency-allowlist.json` under the
   same field (`dependencies`, `devDependencies`), or an entry there is no longer a
   dependency. Each entry is one line saying why the package is there;
2. a lockfile entry is not a tarball from `https://registry.npmjs.org/` (git, `file:`, a link,
   a bundled package, another registry), has no sha512 integrity hash, or its tarball belongs
   to a different package than the entry names;
3. any package name in the lockfile, direct or transitive (including the real name behind an
   `npm:` alias), is on the denylist of analytics, crash-reporting and telemetry vendors in
   `scripts/check-dependencies.mjs`: Sentry, Bugsnag, Firebase and Crashlytics, Amplitude,
   Segment, Datadog, PostHog, Mixpanel, New Relic, App Center, RudderStack, OpenTelemetry,
   `expo-insights` and similar. It matches scopes, whole words and distinctive strings, so
   that `scrollbar` doesn't trip `rollbar` and `segmented-control` doesn't trip Segment.

The check reads JSON only, so CI runs it before `npm ci`, and a denied package's install
scripts never run. The Gradle dependency tree (Maven artifacts of native modules) is checked
once CI builds the APK.

## The native upload module

`modules/qmember-upload/` is a local Expo module, autolinked from `modules/`. Uploads are
native on purpose: they must keep running while the JavaScript runtime isn't, and an
over-the-air update must never break a transfer half-way (ADR 0021).

- `src/QmemberUpload.types.ts` is the interface the app calls: `configure`, `pickFile`,
  `recordVideo`, `importRecording`, `enqueueUpload`, `getUploadStatus`, `listUploads`,
  `cancelUpload`, `allowMeteredUpload`, `retryUpload`, `removeUpload` and `resume`. JS polls
  `listUploads` once a second while the Uploads screen is open.
- **Kotlin** (`android/src/main/java/…/upload/`):
  - `UploadEngine.kt`: the queue's state machine, following api.md §5's table: hash once,
    tus creation, `HEAD` and `PATCH` from the server's offset, finalise, and what each
    status means (401 pauses everything, 507 and 5xx stay queued, 413 and
    `unsupported_media` fail, one fresh upload after a `hash_mismatch`).
  - `TusApi.kt`: the module's own tus 1.0.0 client and finalise (10-minute read timeout),
    over `HttpURLConnection`. Every upload URL must be on the configured origin.
  - `UploadDatabase.kt`: the queue in its own SQLite file; `Support.kt`: the server address
    and token, encrypted with a Keystore key, so uploads continue while JS isn't running.
  - `Scheduling.kt`: a user-initiated data transfer job on Android 14+, WorkManager with a
    `dataSync` foreground service on Android 10 to 13; network type unmetered unless an
    item allows mobile data (ADR 0016); one progress notification without names or hosts.
  - `QmemberUploadModule.kt`: the JS functions, the pickers (Photo Picker for videos and
    photos, the Storage Access Framework for audio and documents, all with a persistable read
    grant), video recording and photos through the camera app into Movies/Qmember and
    Pictures/Qmember, and moving an `expo-audio` recording into Recordings/Qmember.
- **Tests:** `TusApiTest.kt` checks that a stopped run and a stalled socket write both end
  the PATCH; `OriginsTest.kt` checks the plain-HTTP rule; `UploadEngineTest.kt` runs the engine and the tus client
  against a fake server (MockWebServer): resume after a dropped connection and after a
  process kill, a vanished upload, Wi-Fi only, 401, 507, unreachable, 413, unsupported
  media, the hash mismatch retry, a missing file, a finalise retry, cancellation, and an
  upload URL on another host. From `android/` after a prebuild:
  `./gradlew :qmember-upload:testDebugUnitTest`.
- In Jest, or a build without the module, calls reject with `ERR_UPLOAD_MODULE_UNAVAILABLE`.

### Building on Windows

The Gradle build compiles C++ (React Native's CMake projects), and their object paths include
the full source path. Under a deep checkout they exceed Windows' 260-character limit and
`ninja` fails with "mkdir … No such file or directory". Build from a copy of `app/` at a
short path (for example `C:\qb\app`, kept in sync with `robocopy /MIR` excluding
`node_modules` and `android`). A `subst` drive does not work: Node resolves it back to the
long path, and Gradle then sees two roots. Even at a short path some generated codegen
paths stay long: with `LongPathsEnabled` set, replace the SDK's
`cmake/3.22.1/bin/ninja.exe` (1.10.2) with ninja 1.12 or later, which supports long paths.
For the emulator,
`-PreactNativeArchitectures=x86_64` builds one ABI only. The server itself runs on Linux
(it fsyncs directories); on Windows, run a Linux build in WSL.

## Sharing (ADR 0026 §7, §8)

- **In:** the intent filters are in `app.config.ts` (`SHARED_TYPES`). The module takes the intent
  (`waitingShare`, `takeShared`; `SharedIntents.kt` catches it before React Native runs), copies what Android wouldn't let it read later (`SharedIn.kt`), and
  `src/screens/ShareScreen.tsx` asks where it goes. A new album's ID is made on the phone and the
  upload module creates the album before finalise.
- **Out:** `src/share/ShareOut.tsx` asks how, `ShareOut.kt` fetches the originals from the viewer,
  checks their SHA-256 and opens Android's share menu. `ShareProvider` gives out only
  `cache/shared-out`; under `file/` it calls everything `application/octet-stream`, so that
  messengers don't re-encode photos.

## Not built yet

- Background audio recording (screen off): expo-audio's config plugin with the microphone
  foreground service. Recording works while the Record audio screen is open.
- An in-app video recorder (ADR 0021 amendment of 2026-12-14: the camera app records).
- The global "any network" upload setting (ADR 0016); the per-item override exists.
- A persistent library mirror. The list lives in memory and is fetched again on every visit.
- Local-copy deletion gated on `backed_up_at`. The server reports `null` until M3.
- The shared ADR 0003 slug test vectors (one JSON fixture for both test suites) and
  "scan a printed code".
- Albums: deleting one, ordering memories by hand, the album's own page and printing (M2,
  api.md §3.10). Editing a memory's title or date after upload.
- A self-hosted NetBird domain for plain HTTP. Only `*.netbird.cloud` counts as private; a
  different overlay domain needs the app's and the server's suffix lists changed together
  (OQ #28).
- OTA updates (`expo-updates`, code signing, the Qmember update endpoint) and the in-app APK
  updater (M2), plus preview and production build types.
- CI: the network-security-config check per build type and the dependency allowlist over the
  Gradle tree. (The dev APK build with the merged-manifest permission check runs in
  `app-build.yml`; the allowlist over `package-lock.json` runs in `app.yml`.)

## Open points

These are reported to the owner, not decided here:

- **`MODIFY_AUDIO_SETTINGS` stays blocked.** `expo-audio` declares it. Recording and playback
  work without it (checked on an Android 16 emulator); only routing playback through the
  earpiece would need it, and the app doesn't do that.
- **`ACCESS_LOCAL_NETWORK`.** React Native's debug manifest adds it. If a future Android
  version requires it for LAN access, a release build talking to a LAN address would need it
  too, which would be another gap in the table. The overlay (NetBird) is the preferred path
  anyway.
- **`expo` autolinks `@expo/dom-webview`,** a WebView module for DOM components. The app
  doesn't use it, and nothing loads remote content, but it ships in the APK. Excluding it
  from autolinking can be considered once builds are verified.
