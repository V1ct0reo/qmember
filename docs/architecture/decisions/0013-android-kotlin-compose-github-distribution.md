# ADR 0013: Android app — Kotlin + Compose, boring architecture, GitHub Releases + Obtainium distribution

**Status:** superseded on 2026-12-12 by [ADR 0021](0021-android-app-expo-signed-ota.md).
The owner wants the app updatable without reinstalling it (OPEN-QUESTIONS #13). A purely
native app can only update by installing a new APK. ADR 0021 carries over the product
decisions below that don't depend on the UI toolkit: full-list sync, backup-gated local
deletion, the no-telemetry invariant, GitHub distribution and the Limited Distribution
Account. Earlier history: proposed (revised 2026-08-18: tombstoned `?since=` sync replaced by
full-list sync; local-copy deletion gated on backup state, not ingest; no-telemetry invariant
made explicit and CI-enforced)

## Context

The app is the only rich capture path, yet the least durable component (toolchain churn,
store policy, OS changes) — hence ADR 0008's browser-page hedge. Google's developer
verification is real (global 2027, applies to sideloading); the free Limited Distribution
Account (≤20 devices, no government ID) fits a family app exactly. Android 15 caps dataSync
foreground services at 6 h/24 h — a 40-clip backlog import would hit it. A PWA was
steel-manned and loses for capture (Background Fetch is Chromium-only, non-Baseline, and
doesn't compose with tus resume).

Two revision-pass corrections. The original sync design (incremental `?since=` with server-
serialised deletions and tombstone rows) was a distributed-systems protocol for what
OPEN-QUESTIONS #15 sizes at low hundreds of rows — and its tombstones lived only in the
"rebuildable" DB, a resurrection hazard. And "local copy deleted only after confirmed hash
match" allowed the most foreseeable actual loss in the design: hash match means the server
has the file **on one filesystem, in zero backups**; a disk failure that evening loses the
memory outright if the user tidied their phone that afternoon.

## Decision

- **Kotlin + Jetpack Compose** (BOM 2026.08), single module, no Hilt, no navigation library;
  minSdk 29, targetSdk 36 (deliberately not 37), compileSdk 37.
- **Capture:** CameraX VideoCapture (pause/resume; system-camera intent behind a Settings
  toggle as fallback); request AVC/AAC but never trade resolution for codec — prefer
  full-resolution HEVC and let the server transcode (hardware budget: ADR 0006 §6).
  Audio: MediaRecorder → AAC/.m4a in a microphone-type foreground service. Existing files via
  zero-permission Photo Picker.
- **Uploads:** WorkManager + pinned tus-java-client; resume state (upload URL, offset,
  SHA-256) in Room; just-recorded item runs foreground, backlog drains as non-foreground
  work. All traffic to the admin plane over HTTPS (`tailscale cert` base URL, ADR 0009);
  `cleartextTrafficPermitted` stays `false`.
- **Local copy deletion is gated on the archive's backup state, not on ingest.** The nightly
  backup job stamps which memories are in the last successful offsite snapshot
  (`backed_up_at`); `/api/v1` exposes it; the app shows **"safe to delete — in 2 backups"**
  vs **"on the server only"** and offers the delete affordance only in the former state,
  only on explicit user action, never auto-delete. A few lines that close an up-to-24 h
  window where the phone was the last second copy of an irreplaceable memory.
- **Library sync is full-list replacement, not incremental:** `GET /api/v1/memories` returns
  everything (a few hundred KB at realistic scale); the app transactionally replaces its Room
  mirror. Deletions and state changes propagate by absence/difference — no tombstones, no
  since-cursor contract, no stale-mirror bug class. Revisit only if volume ever reaches many
  thousands. Media3 playback against `/m/{slug}/media`; QR bitmaps fetched from the server
  and cached (ADR 0014); URLs shared as `text/plain`.
- **Distribution:** GitHub Releases + Obtainium; register the Limited Distribution Account
  before 2027 enforcement; reject Play and F-Droid. Sign locally; keystore in the password
  manager + succession envelope, never in CI (provably absent — 02 §2.10). R8 `minifyEnabled`
  with `-dontobfuscate`; every released APK + mapping.txt goes into the backup set.
- **Invariant: no analytics, crash-reporting, or telemetry SDK ever ships in the APK** — a
  Crashlytics-class dependency would exfiltrate device tokens, server hostnames and
  capability URLs via breadcrumbs and stack traces. Enforced by a CI dependency-allowlist
  check, because this regresses by transitive dependency, not by decision.
- **Testing:** MockWebServer resume-after-disconnect test; never-normalise-URL-case test;
  Room migration tests; capture behind a faked `MemoryRecorder` interface; a versioned manual
  RELEASE-CHECKLIST instead of instrumented camera tests.

## Consequences

- App loss costs nothing unique (no state lives only in the app; key loss = new pairing).
- The server obligations discovered by this track, updated: `qr.png` endpoint, faststart
  remux on every app video, **full-list memories endpoint**, 201/200 finalise contract,
  capacity info, client `recorded_at`, **`backed_up_at` exposure**.
- Effective RPO for freshly ingested media becomes "phone keeps its copy until the archive
  has backups" instead of "up to 24 h with the phone as unstated mitigation".
