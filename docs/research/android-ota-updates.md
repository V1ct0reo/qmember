# Research: updating an Android app without reinstalling it (2026-12-12)

Input to [ADR 0021](../architecture/decisions/0021-android-app-expo-signed-ota.md). Web
research against primary sources (official docs, package source, npm, GitHub) as of
2026-12-12. Items that could not be verified are marked *unverified*.

## Question

Android-only, sideloaded (no Play) family app that records video/audio, picks existing media
and uploads multi-GB files (tus, resumable, background) to a self-hosted server. Requirement:
app logic/UI updatable over the air from the owner's own server, securely (signed: a
compromised server or network must not be able to push code into an app holding camera,
microphone and file access).

## Findings

### Expo / expo-updates

- Latest Expo **SDK 58** (2026-10-15) bundles **React Native 0.88.2** and React 19.3.0;
  upstream RN is at 0.89.0. Expo shipped four major SDKs in 2026 (55–58).
  [npm](https://registry.npmjs.org/expo/latest) · [SDK 58](https://expo.dev/changelog/sdk-58) · [SDK 57](https://expo.dev/changelog/sdk-57)
- expo-updates works against **any server implementing the open Expo Updates protocol**.
  [protocol spec](https://docs.expo.dev/technical-specs/expo-updates-1/). Reference server:
  [expo/custom-expo-updates-server](https://github.com/expo/custom-expo-updates-server)
  (demo, unsupported, last updated for SDK 54). Maintained option:
  [xprem](https://github.com/mercuretechnologies/xprem) (formerly expo-open-ota; MIT core,
  scope of its commercial `ee/` part unverified).
- **Code signing works without EAS.** "Requires the Production plan" refers to Expo's hosted
  service only. `npx expo-updates codesigning:generate` creates key and certificate; the
  certificate is embedded in the APK. The client verifies the manifest signature before
  applying, and the manifest pins asset hashes.
  [code signing](https://docs.expo.dev/eas-update/code-signing/)
- **Key rotation:** a new key means a new certificate, a new runtime version and a new APK.
  An expired certificate stops installed APKs from applying updates.
- **The important catch:** both ready-made self-hosted servers sign at request time with the
  **private key on the server** (`manifest.ts` in the reference server; xprem likewise). The
  protocol has no per-request nonce, so manifests can be signed offline and served as stored
  files with stored signatures. That's an inference from the spec, and it needs a small
  custom endpoint. The client only loads updates newer than the one it runs
  ([source](https://github.com/expo/expo/blob/main/packages/expo-updates/android/src/main/java/expo/modules/updates/selectionpolicy/LoaderSelectionPolicyFilterAware.kt));
  whether that fully prevents replaying an older signed update is *unverified*.
- **The update URL is fixed at build time** (`app.json`). A runtime override exists,
  `Updates.setUpdateURLAndRequestHeadersOverride(...)`, but it requires
  `disableAntiBrickingMeasures: true` and is documented as "use at your own risk".
  The protocol spec defines an asset `url` only as "location at which the file may be
  fetched", and doesn't say whether it may be relative. The signature (`expo-signature`
  header, or part header in multipart responses) covers the manifest body; assets are covered
  through their `hash` fields, which are optional in the spec, so the publish step must always
  set them. Debug builds load JS from the dev server and ignore published updates.
  [Updates API](https://docs.expo.dev/versions/latest/sdk/updates/) · [protocol](https://docs.expo.dev/technical-specs/expo-updates-1/)
- **Builds and publishing need no EAS:** `npx expo prebuild` + Gradle
  ([local production builds](https://docs.expo.dev/guides/local-app-production/)); bundles
  via `npx expo export`.
- **Runtime versions:** set manually, or derived from the app version or a native fingerprint.
  [runtime versions](https://docs.expo.dev/eas-update/runtime-versions/)
- **Error recovery:** an update that crashes before its first render, on its first launch, is
  marked failed and the app rolls back to the last working update. After that it only moves
  forward. Crashes later than 10 s after render are not caught, and Expo says this may change.
  [error recovery](https://docs.expo.dev/eas-update/error-recovery/)

### React Native without Expo

- App Center/CodePush retired 2025-03-31. Microsoft's server and client are archived, and the
  client doesn't support the now-mandatory New Architecture.
  [code-push-server](https://github.com/microsoft/code-push-server). Codemagic's fork is
  frozen. Revopush is hosted.
- [hot-updater](https://github.com/gronxb/hot-updater) is the active self-hosted option. It
  signs bundles at publish time with the CLI, so the server never holds the key, and the app
  rejects unverified bundles. Its docs say signing doesn't prevent replaying an older signed
  bundle, and key rotation needs a new APK.
  [bundle signing](https://hot-updater.dev/docs/guides/bundle-signing)

### Capacitor

- Ionic Appflow: no new sales since Feb 2025, end of life **2027-12-31**. [announcement](https://ionic.io/blog/important-announcement-the-future-of-ionics-commercial-products)
- [@capgo/capacitor-updater](https://github.com/Cap-go/capacitor-updater) (MPL-2.0)
  supports a simple self-hosted JSON endpoint. Keys are generated and bundles signed on the
  developer's machine, and unsigned bundles are rejected once a public key is configured.
  [encryption docs](https://capgo.app/docs/live-updates/encryption/) (its docs disagree with
  themselves on the algorithm; *unverified*).
- `@capacitor/camera` gained `recordVideo()` (system camera) in 8.1.0.
  [@capgo/capacitor-uploader](https://github.com/Cap-go/capacitor-uploader) does plain
  PUT/POST with retry, no tus/resume, so a custom native upload module is needed anyway.

### Native modules for capture, picking and upload

- Video: `expo-camera` `recordAsync` (simplest); VisionCamera v5 (Apr 2026) for more control.
- Audio: `expo-audio`; its `enableBackgroundRecording` option wires the Android background
  service.
- Picking: `expo-image-picker` uses the Photo Picker but **copies every picked video into the
  app cache** ([MediaHandler.kt](https://github.com/expo/expo/blob/main/packages/expo-image-picker/android/src/main/java/expo/modules/imagepicker/MediaHandler.kt)),
  which doubles storage for a 7 GB file. `expo-document-picker` with
  `copyToCacheDirectory: false` uses SAF (`ACTION_OPEN_DOCUMENT`) but doesn't persist the URI
  permission, so native code must call `takePersistableUriPermission`. Otherwise a resumed
  upload loses access after the app was killed.
- Uploads: no maintained React Native tus client with a native implementation
  (`react-native-tus-client` last published 2022). Usual approach: a small Kotlin Expo module
  around `tus-java-client` 0.5.1 / `tus-android-client` 0.1.12, persisting upload URLs.
- Android 14+: **user-initiated data transfer jobs** (notification required, must start while
  the app is visible, not subject to normal job quotas).
  [UIDT](https://developer.android.com/develop/background-work/background-tasks/uidt).
  Older versions: WorkManager with a `dataSync` foreground service.
- Android 15+ `dataSync` foreground services: 6 h per 24 h, reset when the user opens the app.
  [FGS timeout](https://developer.android.com/develop/background-work/services/fgs/timeout).
  Android 16: WorkManager jobs running alongside a foreground service count against job
  quotas. [Android 16 changes](https://developer.android.com/about/versions/16/behavior-changes-all)

### Policy

- **Developer verification:** enforced since 2026-09-30 only in Brazil, Indonesia, Singapore
  and Thailand. Global rollout in 2027.
  [developer verification](https://developer.android.com/developer-verification).
  The free **limited distribution account**: no ID, **up to 50 devices**, each authorised via
  QR code or link. [guide](https://developer.android.com/developer-verification/guides/limited-distribution).
  Unregistered apps install only via ADB or the "advanced flow" (developer mode plus a one-time
  24 h wait). [FAQ](https://developer.android.com/developer-verification/guides/faq)
- **OTA JS updates are not package installs**, so verification doesn't apply to them. Every
  APK install or update (including an in-app updater) is checked.
- Google's "no downloading executable code" rule applies explicitly to apps distributed via
  Google Play, and interpreted code is exempt there anyway.
  [policy](https://support.google.com/googleplay/android-developer/answer/9888379). No
  platform rule against it for sideloaded apps was found.
- Silent APK self-update is possible with `UPDATE_PACKAGES_WITHOUT_USER_ACTION` while the
  target SDK stays recent; otherwise the user confirms each install.
  [setRequireUserAction](https://developer.android.com/reference/android/content/pm/PackageInstaller.SessionParams#setRequireUserAction(int))

## Recommendation (adopted in ADR 0021)

Expo/React Native with **offline-signed** updates served by a minimal static endpoint on the
Qmember server, fingerprint runtime versions, all permission-bearing code in one small Kotlin
module with a narrow API, plus an in-app APK updater for native changes, registered under the
limited distribution account. Upgrade Expo once or twice a year, not every SDK. Fallback if
low maintenance ever outweighs OTA: native Kotlin/Compose with only the in-app APK updater
(ADR 0013).
