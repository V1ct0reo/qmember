# ADR 0021: Android app — React Native + Expo, signed over-the-air updates from the Qmember server

**Status:** accepted by the owner on 2026-12-13 (OPEN-QUESTIONS #25). It is the architect's choice
on the owner's delegation from 2026-12-12 (#13). Supersedes ADR 0013's technology choice and keeps
its product decisions.

> **Amended 2026-12-13 by ADR 0023 §7 (plain HTTP).** The dev profile and debug builds accept
> `http://` only to `localhost` and to IP literals in loopback, private (RFC 1918, `fc00::/7`)
> and overlay (`100.64.0.0/10`, NetBird) ranges. Whether host names, such as NetBird DNS
> names, may use plain HTTP too is open (OPEN-QUESTIONS #28). The production profile is
> unchanged: HTTPS only.

## Context

The owner's requirements for the app (OPEN-QUESTIONS #13, 2026-12-12):

- **Independent of the server** in stack and language. The only contract is the HTTP API.
- **Updatable without reinstalling.** App logic and UI must be replaceable over the air,
  from the owner's own infrastructure, without a paid cloud service as a hard dependency.
- **Secure**, because the app holds camera, microphone and file access, and an update
  mechanism is a way to ship new code into a process that has them.

The constraints from ADR 0013 still hold. Android only, no Google Play (GitHub Releases +
Obtainium), Google's developer verification for sideloaded apps from 2027 (OQ #14).
Multi-gigabyte resumable uploads (tus) must survive app restarts, and Android caps
`dataSync` foreground services at 6 h per 24 h. The app holds no unique state and is never
load-bearing. One maintainer, not an Android specialist.

How Android apps update code without a new APK: the native part (Kotlin/Java, the manifest,
the permission list) can only change through an APK install. Code that runs **inside** an
interpreter the APK ships (JavaScript in React Native's Hermes engine, or web code in a
WebView) can be swapped by downloading a new bundle. Every "OTA" system works this way, so the
design question is which interpreter, and how the downloaded code is authenticated.

## Options considered

| Option | OTA of logic/UI | Capture + background upload | Verdict |
|---|---|---|---|
| **(a) React Native + Expo**, `expo-updates` against a self-hosted endpoint, code signing on | Yes: JS bundle + assets; signed manifests verified against a certificate built into the APK | Native modules for camera/mic/picker; background upload as a small local Kotlin module | **Chosen** |
| (b) Capacitor (web app in a WebView) + self-hosted live updates (`@capgo/capacitor-updater`, signed offline by default) | Yes: web bundle, offline signing built in | Video recording via the system camera only; the available upload plugin has no tus/resume, so the same custom Kotlin upload module is needed | Second place: simpler update server, weaker capture, slower UI, fast-moving plugin vendor. Ionic's own Appflow is end-of-life (Dec 2027). |
| (c) Kotlin + Compose (ADR 0013) + in-app APK self-updater | No: every change is an APK install (one tap, but still a reinstall of the native code) | Best: first-party CameraX, WorkManager | Fails the owner's main requirement |
| (d) Native shell loading the server's web UI live in a WebView with a JS bridge | Yes, instantly | As (b) | **Rejected:** remote, unsigned code with a bridge to camera and microphone. A compromised server or DNS hijack takes over the phone's sensors. No offline use. |
| (e) PWA | Yes | No reliable background upload; worse recorder | Rejected (OQ #10, ADR 0013) |

## Decision

### Stack

- **Expo on React Native, TypeScript.** At the time of writing that is Expo SDK 58 with React
  Native 0.88 (October 2026); use the current stable SDK at scaffold time. It's the
  mainstream, documented path for React Native: the SDK bundles maintained native modules
  for everything below, and its "continuous native generation" (`npx expo prebuild`)
  generates the `android/` project from `app.json`, so the native layer is configuration,
  not code the owner maintains by hand.
- **No hard dependency on Expo's cloud (EAS).** Builds run locally or in GitHub Actions:
  `npx expo prebuild` then Gradle `assembleRelease`. The generated `android/` folder is
  git-ignored and regenerated. EAS Build/Update may be used for convenience, never required.
- Lives in `app/` with its own `package.json` and lockfile. It shares nothing with the Go
  server except the documented API (`docs/architecture/api.md`) and, as **data**, the
  ADR 0003 slug test vectors (one JSON fixture both test suites read).

### Native capabilities, and the permission ceiling

| Need | Module | Android permission |
|---|---|---|
| Record video | The phone's own camera app (`MediaStore.ACTION_VIDEO_CAPTURE`), writing straight into the shared Movies/Qmember folder; amended 2026-12-14, below. `expo-camera` or `react-native-vision-camera` stays the option for an in-app recorder. | `CAMERA`, `RECORD_AUDIO` |
| Record audio | `expo-audio` (AAC/.m4a; its background-recording option adds the microphone foreground service for long recordings) | `RECORD_AUDIO`, `FOREGROUND_SERVICE_MICROPHONE` |
| Pick existing videos/audio | System Photo Picker (videos) and Storage Access Framework (audio), **opened by the native upload module**, which takes a persistable URI permission so a resumed upload still has access after the app was killed. Not `expo-image-picker`, which copies every picked video into the app cache (a 7 GB clip would need 7 GB more). | **none** |
| Store the device token | `expo-secure-store` (Android Keystore-backed) | none |
| Play a memory | `expo-video` / `expo-audio` against `/m/<slug>/media` | none |
| Resumable multi-GB upload, survives app kill and reboot | **Local Expo module `qmember-upload` (Kotlin):** its own small tus 1.0.0 client (amended 2026-12-14, below); on Android 14+ a **user-initiated data transfer job** (started while the app is visible, shows a notification, exempt from normal job quotas and from the 6 h `dataSync` cap); on Android 10–13 WorkManager with a `dataSync` foreground service. Queue state and upload URLs in its own small database. | `RUN_USER_INITIATED_JOBS`, `FOREGROUND_SERVICE`, `FOREGROUND_SERVICE_DATA_SYNC`, `POST_NOTIFICATIONS`, `WAKE_LOCK`, `RECEIVE_BOOT_COMPLETED` |
| Scan a printed code (ADR 0020 §6) | Barcode scanning of the camera module in use (on-device, no Play Services) | `CAMERA` |
| Install a new APK (below) | `PackageInstaller` session in the same local module | `REQUEST_INSTALL_PACKAGES` |
| Reach the server at all (added 2026-12-13) | every network call | `INTERNET` |
| Wait for an unmetered network before uploading (ADR 0016; added 2026-12-13) | the upload module's job network constraint | `ACCESS_NETWORK_STATE` |

- **This list is the ceiling.** The app config (`app/app.config.ts`) blocks every other permission the dependencies
  would add (`android.blockedPermissions`). CI compares the merged release manifest's
  permission list against this table and fails on any difference. (Debug builds add React
  Native's development permissions, and every merged manifest carries androidx.core's
  `<applicationId>.DYNAMIC_RECEIVER_NOT_EXPORTED_PERMISSION`; the check exempts exactly those.) No storage permission at
  all (pickers grant per-file access), no `MANAGE_EXTERNAL_STORAGE`, no location, no contacts.
- The upload module is native on purpose. Uploads are the one thing that must keep working
  while the JS runtime is not running, and the one thing an OTA bundle must never be able to
  break half-way through a 7 GB transfer. Its queue lives in native storage, and JS only
  enqueues and observes.

> **Amendment 2026-12-13 (first M1 slice, `app/`).** `INTERNET` and `ACCESS_NETWORK_STATE`
> were missing from the table; both are normal install-time permissions the accepted design
> already needs. Still open and decided when the native module lands, not before:
> `WAKE_LOCK` and `RECEIVE_BOOT_COMPLETED` (WorkManager merges them; needed for the Android
> 10–13 path and resuming after a reboot) and `MODIFY_AUDIO_SETTINGS` (expo-audio's recording
> mode). They stay blocked until then. The camera library choice ("decided at scaffold") moves
> to the recording slice: it hinges on a full-resolution HEVC test on a real device. The
> `expo` package autolinks `@expo/dom-webview` (a WebView for DOM components) that the app
> doesn't use; the first Gradle build checks whether it can be excluded from the APK.

> **Amendment 2026-12-14 (M1b step 1, the native upload module).**
> - **`WAKE_LOCK` and `RECEIVE_BOOT_COMPLETED` are in the ceiling**, approved by the owner on
>   2026-12-14 (ADR 0023 §9). WorkManager (the Android 10–13 path) holds a wake lock while it
>   runs; the Android 14+ job is persisted, which needs `RECEIVE_BOOT_COMPLETED`, so the queue
>   continues after a reboot.
> - **The tus client is the module's own** (`TusApi.kt`, about 200 lines over
>   `HttpURLConnection`) instead of `tus-java-client`. The module needs exactly creation,
>   `HEAD`, `PATCH` from an offset, termination and finalise, with its own handling of each
>   status code (api.md §5) and a check that every upload URL stays on the configured origin,
>   so the token never goes elsewhere. `tus-java-client` would add a dependency and still
>   need that wrapping. Its JVM tests run against MockWebServer.
> - **Video is recorded by the phone's own camera app** (`ACTION_VIDEO_CAPTURE`, output into
>   a MediaStore entry in Movies/Qmember that the app owns). The full-resolution HEVC test that
>   was to decide between `expo-camera` and `react-native-vision-camera` is thereby moot: the
>   phone records exactly as its camera is set up, and the APK carries no camera library. The
>   cost is leaving the app while recording. An in-app recorder can come later (with "scan a
>   printed code", which needs a camera library anyway).
> - **Audio** is recorded with `expo-audio` in the foreground, then moved by the module into
>   Recordings/Qmember, so the local copy outlives the app's cache. Its config plugin is still
>   not listed; background recording (screen off) needs it and `FOREGROUND_SERVICE_MICROPHONE`.
>   Recording works without `MODIFY_AUDIO_SETTINGS`, which stays blocked.
> - Recordings live in shared storage, which an app may write to without any storage
>   permission since Android 10. Picked files are read through a persistable URI grant.

> **Amendment 2026-12-26 (ADR 0026 §4, §9; the owner agreed).** `READ_MEDIA_IMAGES`,
> `READ_MEDIA_VIDEO` and `ACCESS_MEDIA_LOCATION` join the table with the photo library. The app
> asks for them only when somebody turns the library on. Until that branch, CI keeps them
> blocked. Sharing in and out needs no permission.

### Over-the-air updates (the owner's requirement)

- **What updates over the air:** the JavaScript bundle and assets: screens, flows, API
  client, validation, texts. **What needs an APK:** anything in the native layer (new
  native module, permission, Expo SDK upgrade). `runtimeVersion` uses Expo's fingerprint
  policy, so an update is only ever offered to binaries whose native layer it was built
  against.
- **Served by the Qmember server itself** on the admin plane, implementing the open "Expo
  Updates" protocol (manifest + assets). This is deliberately **not** one of the existing
  self-hosted update servers. Both Expo's reference server and xprem (formerly
  expo-open-ota) sign each manifest on request with the private key **on the server**, which
  defeats the point. The protocol has no per-request nonce, so a manifest signed in advance can
  be served as a stored file with its stored signature. The Qmember endpoint is therefore a
  small static-file handler, not a signing service. The app checks on launch over the private overlay.
  An update never travels over the public internet, and Expo's servers are never involved.
  Bundles live in the data root (`app-updates/<runtimeVersion>/<updateId>/`) and are backed
  up with everything else.
- **Every update is signed, and the server can't sign.** `expo-updates` code signing is
  enabled. The APK embeds the update **certificate**; the matching **private key** lives in
  the password manager and the succession envelope (ADR 0019), next to the APK signing key.
  The publish step (`app/scripts/publish-update`) runs on the maintainer's machine: it
  builds the bundle, signs the manifest, and uploads the signed artifacts to the server. The
  server stores and serves files and never holds the key. So a compromised server, a
  compromised overlay or a DNS mistake **cannot push new code into the app**: the app refuses
  any manifest whose signature doesn't verify against the embedded certificate, and the
  signed manifest pins every asset's hash (the publish step always sets `hash`, which the
  protocol leaves optional). What a compromised server *can* do is withhold
  updates, or offer an older update that was legitimately signed. The client only moves to
  updates newer than the one it runs, but whether that fully prevents replaying an old one
  to a fresh install isn't verified. So don't leave a signed update with a known security bug
  lying around: delete it from the server *and* rotate past it with a newer one.
- **The app finds its update server by a stable hostname baked into the APK**, not by
  the server address entered at pairing. In expo-updates the update URL comes from `app.json`
  at build time. The runtime override (`Updates.setUpdateURLAndRequestHeadersOverride`)
  requires turning off `expo-updates`' anti-bricking safeguards, and its docs say "at your
  own risk", so it isn't used. The protocol doesn't say whether asset URLs may be relative,
  so signed manifests carry absolute asset URLs on that same hostname. Consequences:
  - The hostname must outlive host moves (ADR 0022). Production uses an admin hostname under
    the project domain (e.g. `admin.<domain>`, resolving to the server's overlay address,
    ADR 0022 §4). Moving the server from the dev box to the NAS is then a DNS change, not an
    APK change.
  - Before the domain exists (M1–M2), the dev hostname is the dev box's NetBird DNS name.
    Changing it means a new preview APK, which is acceptable while only the owner's phone
    runs one.
  - Changing the hostname later means re-running the publish step (manifests are re-signed
    with the new asset URLs) and shipping an APK with the new URL.
- **Build types:**
  - **Debug:** loads JS live from the Metro dev server. Published updates are ignored
    (expo-updates' default in debug builds). Cleartext allowed. Used in M1.
  - **Preview:** a release-mode build for the owner's phone. Updates enabled against the dev
    hostname, embedding a **development update certificate**, so the production key never
    touches dev. Cleartext allowed for exactly that one baked hostname
    (network security config). Used to test OTA in M2.
  - **Production:** production update certificate, production hostname, no cleartext.
    From M3.
  - **Dev (added 2026-12-13, M1 only until preview exists):** the test APK CI builds for
    every pull request (`app-build.yml`). Release-mode with the JS bundled, so it runs without
    Metro; its own application ID (`….dev`) and name; signed with a dev key kept as a CI
    secret, so new dev APKs install over old ones. No OTA. Its network policy is the debug
    build's: cleartext allowed at the network layer, limited in JS to the one server address
    the user entered. It exists so the owner can test on a phone without USB or Metro.
- **The certificate is generated with a long validity** (`npx expo-updates
  codesigning:generate`, validity in years). An expired certificate makes installed APKs
  stop applying updates. Changing the key means a new certificate, a new runtime version
  and a new APK.
- **Rollback covers launch crashes only.** If a new update crashes before its first screen
  renders on its first launch, `expo-updates` marks it failed and falls back to the last
  working update (ultimately the bundle embedded in the APK). Crashes later than that are
  not caught: after the first render the app only moves forward. So a bad update that
  renders but breaks a flow is fixed by publishing a newer one, which is a minute's work.
  Every APK embeds a complete, working bundle, so a phone that never reaches the server
  still runs.
- **The blast radius of a bad update is bounded by the APK.** OTA code runs with exactly the
  permissions the installed APK declares and the user granted. It can't add permissions,
  native code or new capabilities. That is why the permission ceiling above is enforced in CI.

### Native-layer updates without the browser

- A **small in-app APK updater**: the app reads `GET /api/v1/app/apk` (version, SHA-256,
  size) from the server, downloads the APK over the overlay, checks the hash, and hands it to
  Android's `PackageInstaller`. Android itself refuses an APK signed with a different key,
  and the user confirms the install. It's one tap, data stays intact, and this is how native
  changes reach family phones. GitHub Releases + Obtainium remain the second channel.
- From 2027, Google's developer verification applies to **every APK install or update
  outside Play**, including this updater; JS updates are not installs and are unaffected.
  Hence registering the package under the free **limited distribution account** (no ID,
  up to 50 devices, each authorised by QR code or link; OQ #14). Silent APK updates
  (`UPDATE_PACKAGES_WITHOUT_USER_ACTION`) are possible but not used: one confirmation per
  native update is a fair price.

### Security invariants (carried over and extended)

- No WebView loads remote content. If a WebView is ever used, it loads bundled assets only
  and gets no native bridge beyond what a screen strictly needs.
- **Production builds refuse cleartext HTTP.** Debug builds may speak plain HTTP (dev only).
  Preview builds may speak it to the one baked dev hostname (ADR 0022 §4). CI checks each
  build type's merged network security config.
- **No analytics, crash-reporting or telemetry SDK, ever** (ADR 0013), CI-enforced by a
  dependency allowlist over `package-lock.json` and the Gradle dependency tree.
  `expo-updates` reports nothing to anyone except the configured Qmember server.
- No slug, token or hostname in any log the app writes.
- Signing material, both the APK keystore and the update key, is never in the repository or
  CI (ENGINEERING.md §4 publishing checklist; the secret scan has rules for both).

### Product decisions kept from ADR 0013

Full-list library sync (no tombstones), local-copy deletion offered only for memories the
server reports in an offsite backup (`backed_up_at`) and never automatic, typed-code
pairing (ADR 0015), unmetered-by-default uploads (ADR 0016), minSdk 29 (OQ #11; React
Native itself supports older), GitHub Releases + Obtainium, the Limited Distribution
Account before 2027 enforcement (OQ #14).

### Testing

- Jest: API client against a fake server, slug recognition and `/c`-style normalisation from
  the shared ADR 0003 vectors, upload-queue state handling.
- JUnit + MockWebServer in the native upload module: resume after a mid-PATCH disconnect at
  the server-reported offset, final hash matches.
- OTA, against the dev server: a correctly signed update applies; **a wrongly signed one is
  refused**; a deliberately crashing one rolls back. These three are the security and safety
  claims of this ADR, so they are tests, not inspections.
- A manual release checklist for capture on a real phone, as ADR 0013 planned.

## Consequences

- **The owner's requirement is met.** Most changes to the app reach every paired phone on
  the next launch, signed by a key only the owner holds.
- **Churn is the price.** Expo shipped four major SDKs in 2026 and the JavaScript ecosystem
  moves fast. Plan on **one deliberate Expo upgrade a year** (each one is a new APK), not
  every release. Mitigations: the app is never load-bearing (the browser upload page and the
  public viewer need no app); the native layer only changes when an SDK upgrade is chosen,
  not on a schedule; outside Google Play there is no forced `targetSdk` treadmill; lockfiles
  are committed and released APKs are kept in the backup set (ADR 0011).
- **Server obligations added:** the update manifest and asset endpoints (static files plus
  the protocol's headers) and `GET /api/v1/app/apk`, all on the admin plane. Plus the
  `backed_up_at`, full-list and pairing endpoints ADR 0013 already required.
- **A new secret:** the update signing key. It joins the succession envelope (ADR 0019).
  Losing it means shipping a new APK with a new certificate. That's inconvenient, never data
  loss.
- If a future maintainer abandons React Native, the server doesn't change: ADR 0004's
  independence rule means the app can be rewritten against `docs/architecture/api.md` in any
  stack.

## Sources

Research with primary-source links: [`docs/research/android-ota-updates.md`](../../research/android-ota-updates.md)
(2026-12-12).
