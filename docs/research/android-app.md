# Research: Android App Stack

**Track:** Android app
**Date:** 2026-08-18
**Scope assumption:** this document assumes the **custom Go API described in
`backend-stack.md`** — tus resumable uploads, 128-bit capability slugs, a server-rendered HTML
viewer, opaque per-device bearer tokens. Build-vs-buy and the server language are settled in
other tracks (`existing-solutions.md`, `backend-stack.md`) and are **not relitigated here**.

Where I disagree with `backend-stack.md` §7 (which already sketched a client stack), I say so
explicitly. Two documents the owner reads back-to-back must not diverge silently.

**Verification convention:** claims I could not confirm against a primary source are marked
`unverified`, matching `existing-solutions.md`.

---

## 0. The constraint everything hangs off

`backend-stack.md` anchors on longevity: *a QR printed in 2026 must resolve in 2046.* That is
the right anchor for the server. **It is the wrong anchor for the app**, and pretending
otherwise produces bad decisions.

The app's anchor is different and sharper:

> **The app is the only path by which a memory enters the system. A capture that fails, or an
> upload that silently never completes, means the memory is never recorded at all — and unlike
> a server bug, that is unrecoverable.**

Four rules follow, and every recommendation below is justified against them:

1. **Capture must not lose data, ever.** The local file survives until the server has
   confirmed the bytes *and* the hash. No exceptions, no auto-cleanup on optimism.
2. **Upload must be durable, resumable, and *visible*.** Silence is the failure mode. An
   upload queue the owner can't see is an upload queue that quietly stops working.
3. **The app is the least durable component in this project — and that is fine.** Android
   breaks source compatibility on a rolling basis; an APK from 2026 will not build in 2036
   without work. So the archive must **never** depend on the app. Corollary, and it is
   load-bearing: **a no-app ingest path must exist** (see §6.4). The app is a convenience
   client for a server that works without it.
4. **Ruthless scope.** Two users, a few hundred memories. Every dependency, every screen,
   every abstraction is a thing the solo maintainer must still understand after a two-year
   gap. Feature count is the enemy.

A useful test for any proposal here: *"if the owner picks this phone up after 18 months of not
touching the project, does recording and uploading a 30-minute interview still just work?"*

---

## 1. Decision summary

| # | Decision | Recommendation | Primary reason | Rejected |
|---|---|---|---|---|
| 1 | Language / UI | **Kotlin + Jetpack Compose**, Compose BOM `2026.08.00` | The only actively-invested Android UI toolkit; Views are legacy | XML Views, KMP/CMP (no iOS target ⇒ no payoff) |
| 2 | Module structure | **Single Gradle module**, single Activity, ~5 screens | 2-user app; multi-module buys build times you don't need | `:core:*`/`:feature:*` layering |
| 3 | Dependency injection | **Manual `AppContainer` + custom `WorkerFactory`** | No KSP codegen in the build for one maintainer; mirrors "no migration framework" server-side | Hilt, Koin |
| 4 | Navigation | **Hand-rolled back stack** (`SnapshotStateList<Screen>` + `BackHandler`), ~40 lines | Dodges the Navigation2→Navigation3 migration entirely | Navigation-Compose, Navigation 3 |
| 5 | Video capture | **CameraX `VideoCapture`/`Recorder`** (1.6.1 stable) | Pause/resume + guaranteed output file are *requirements* of the long-interview use case, not conveniences | `ACTION_VIDEO_CAPTURE` intent (kept as documented fallback), Camera2 |
| 6a | Recording **codec** | **Request H.264 + AAC in MP4** at capture time, per-device capability check | Server never has to transcode app-originated video on modest hardware; no generational loss | Accepting the device default (usually HEVC) blindly |
| 6b | Recording **resolution** | **Highest quality the device supports *with AVC*.** If the device only offers 4K in HEVC, prefer **HEVC at full resolution** and let the server remux/transcode | Resolution is unrecoverable; transcode cost is recoverable. Never trade the former for the latter (§3.3) | A default 1080p cap; blanket "always 4K" |
| 7 | Audio capture | **`MediaRecorder` → AAC-LC in `.m4a`**, inside a `microphone`-type foreground service | Exactly the format `backend-stack.md` §4 normalises to ⇒ zero server work; FGS survives screen lock during a 40-min interview | `AudioRecord` + own encoder, audio-capture intents (OEM-unreliable) |
| 8 | Existing files | **`ActivityResultContracts.PickVisualMedia` + `OpenDocument`** | Zero storage permissions — no `READ_MEDIA_*`, no `READ_MEDIA_VISUAL_USER_SELECTED` mess | `READ_MEDIA_VIDEO`/`AUDIO`, custom gallery |
| 9 | Upload transport | **tus**, via `tus-java-client` 0.5.1 — pinned, vendorable, replaceable | Protocol is the contract, not the library; resume-URL persistence is the fiddly part and it's already written | Multipart POST with retry (§4.1), hand-rolled from day one |
| 10 | Upload scheduling | **WorkManager 2.11.2**, one unique `CoroutineWorker` per item, `dataSync` foreground | Survives app kill, Doze and reboot — the only way phone uploads finish | Plain coroutine + `Service`, JobScheduler directly |
| 11 | Network policy | **Default `UNMETERED`, with a per-item "Upload now over mobile" action** and a global override | A 20-min clip is ~1.2 GB at 1080p and ~7 GB at 4K; silent mobile-data burn is a real harm. Explicitly resolves the conflict in `backend-stack.md` §7 (§4.4) | Wi-Fi-only with no override; `CONNECTED` default |
| 12 | Local store | **Room** — one DB holding the upload queue *and* the library mirror | You need a durable transactional queue regardless; the mirror is then free | DataStore + cached JSON, no local store |
| 13 | Playback | **Media3 / ExoPlayer 1.11.0** against `/m/{slug}/media` | Range requests are all it needs; `media3-ui-compose` avoids `AndroidView` glue | `VideoView`, `MediaPlayer`, WebView |
| 14 | QR codes | **Server-rendered, fetched and cached. No client-side generator.** Requires a new `qr.png` endpoint (§5.3) | One generator ⇒ the server's decode-and-route golden test covers every code ever printed | ZXing / any on-device encoder in the print path |
| 15 | Sharing | **Share the URL as `text/plain`**; QR image is on-screen display only | Sharesheet wants bitmaps, printing happens from the browser (`/admin/print`) — no SVG→bitmap pipeline needed | Sharing rendered QR bitmaps, on-device PDF |
| 16 | Device pairing | **Type an 8-character pairing code.** Do *not* scan a QR | Avoids a barcode-*scanner* dependency (ML Kit / Play Services) for a once-per-phone operation | QR-scanned pairing (as floated in `backend-stack.md` §6) |
| 17 | PWA instead of native | **No, for capture. Yes, for viewing — which was never the app's job.** (§6) | Background Fetch is Chromium-only and explicitly not production-ready; long recordings die on screen lock | Full PWA; hybrid WebView shell |
| 18 | Distribution | **GitHub Releases + Obtainium**, plus a **free Limited Distribution Account** registered before 2027 global enforcement | Google verification enforcement is real and dated; the free hobbyist tier fits this project exactly (≤20 devices) | Google Play, F-Droid |
| 19 | Signing | **One long-validity key, offline + password manager**, signed **locally** — never in CI | Keeps the signing key off GitHub entirely; key loss here is annoying, not catastrophic (§7.4) | CI-held keystore, Play App Signing |
| 20 | R8 | **Shrinking on, obfuscation off** (`-dontobfuscate`) | A readable stack trace in 2031 beats 400 KB of APK size | Full obfuscation, R8 disabled |
| 21 | Testing | **Upload-resume test + URL round-trip test + WorkManager tests + a written manual release checklist** | Ranked by "what protects the irreplaceable" (§8) | Instrumented camera/mic tests, screenshot tests, coverage targets |

---

## 2. Baseline: Kotlin + Compose, and how little else

### 2.1 The toolkit choice isn't really a choice

Compose is where Google's investment is; the Views toolkit is in maintenance. Compose BOM
**`2026.08.00`** (Compose 1.12) is current as of this writing. Two hard constraints come with
it: Compose 1.12 **requires `compileSdk 37` and AGP ≥ 9.1.1**
([Aug '26 release notes](https://android-developers.googleblog.com/2026/08/jetpack-compose-august-2026-release.html)).
So the toolchain floor is set by Compose, not by taste.

Recommended toolchain baseline:

| Thing | Version | Note |
|---|---|---|
| Compose BOM | `2026.08.00` | pulls Compose 1.12 |
| compileSdk | **37** (Android 17) | forced by Compose 1.12 |
| targetSdk | **36**, bumped deliberately | see §2.2 |
| minSdk | **29** (Android 10) | see §2.3 |
| AGP | **≥ 9.1.1** (9.3.x current, `unverified` exact latest) | forced by Compose 1.12 |
| Kotlin | **2.2+** | Media3 1.11.0 moved to Kotlin 2.2.0 |
| CameraX | **1.6.1** (2026-05-06) | 1.7.0-alpha03 exists (2026-08-12); stay stable |
| Media3 | **1.11.0** (2026-08-05) | minSdk 23 |
| WorkManager | **2.11.2** (2026-03-25) | 2.12.0-rc01 out 2026-08-12; wait for stable |

Pin every version in `gradle/libs.versions.toml` (version catalog) and use **Gradle
`dependencyLocking` or Renovate with a slow schedule**. Do not float versions. The failure mode
for a project touched twice a year is opening it to find nothing builds.

### 2.2 compileSdk 37, targetSdk 36 — and why the gap is deliberate

`compileSdk` is forced to 37. `targetSdk` is a separate, *behavioural* switch, and Android 17
(API 37, stable 2026-06-16) turns on things you don't want yet:

- **Background audio hardening** — apps targeting 37 must have a foreground service with
  while-in-use capability to touch audio in the background
  ([behaviour changes](https://developer.android.com/about/versions/17/behavior-changes-17)).
  You are going to have that FGS anyway (§3.4), so this one is survivable — but verify it
  before flipping.
- **`ACCESS_LOCAL_NETWORK` is now a mandatory runtime permission** for apps targeting 37.
  This one matters *specifically for this project*: if the server is reached over the LAN
  (`http://nas.local:8080`) or over Tailscale, targeting 37 may add a permission prompt in
  the upload path. Verify against your actual network topology before bumping — it interacts
  directly with open question §10.2.
- Certificate Transparency on by default; ECH on by default. Both fine for a public HTTPS
  server, both worth knowing about if you ever front the API with a private CA.

Since the app is not on Play, **you are not on the Play targetSdk treadmill**. That is a real
freedom: bump `targetSdk` when you have a reason and time to test, not on a deadline.

### 2.3 minSdk 29, and the honest reasoning

The correct rule is: **`minSdk` = the oldest Android version that will ever be used to
*upload*.** Viewers never touch the app (they scan paper and land in a browser), so the usual
"market share" reasoning is worth exactly nothing here.

I recommend **29 (Android 10)** as a floor because it eliminates whole categories of
compatibility code: scoped storage is mandatory (no legacy `WRITE_EXTERNAL_STORAGE` path to
maintain), and pre-10 media-store quirks vanish. If the owner's device is newer, raise it —
every API level you drop is compat branching you never write. Confirm the actual floor
(§10.1).

### 2.4 Architecture: aggressively boring

- **Single module.** Multi-module Gradle exists to make large builds incremental. This build
  is small. The layering discipline it enforces is not worth the Gradle surface area.
- **Single Activity + Compose.** One `MainActivity`, screens as composables.
- **No DI framework.** An `AppContainer` class constructed in `Application.onCreate()`,
  holding the OkHttp client, the Room DB, the API client and the repositories. ViewModels get
  it via a `viewModelFactory { }`. Workers get it via a custom `WorkerFactory` registered
  through `Configuration.Provider` on the `Application` — that is the one piece of wiring
  people reach for Hilt to solve, and it is about 20 lines:

  ```kotlin
  class App : Application(), Configuration.Provider {
      lateinit var container: AppContainer
      override fun onCreate() { super.onCreate(); container = AppContainer(this) }
      override val workManagerConfiguration: Configuration
          get() = Configuration.Builder()
              .setWorkerFactory(AppWorkerFactory { container })
              .build()
  }
  ```

  Hilt would add KSP, generated code, and a build-time failure mode. For one maintainer with
  ~8 injectable objects, it is a net negative.
- **No navigation library.** Four or five screens (Library, Memory detail, Capture, Upload
  queue, Settings). A `SnapshotStateList<Screen>` as the back stack, a `when` over the top
  entry, and a `BackHandler` is ~40 lines you will still understand in 2032. Navigation-Compose
  is fine software; the point is that "Navigation 3 exists and Navigation 2 will eventually be
  deprecated" is a migration you can simply decline to have.
- **State:** `ViewModel` + `StateFlow`, unidirectional. Room `Flow`s as the source of truth for
  the library and the queue, so the UI can't drift from the durable state.
- **Networking:** OkHttp + Retrofit + `kotlinx.serialization`, ~10 hand-written DTOs
  (`backend-stack.md` §7 already reached this; agreed, no changes). Skip OpenAPI codegen — for
  10 DTOs the generator is more moving parts than the code it writes.

---

## 3. Capture: video, audio, existing files

### 3.1 The real question is not "CameraX or Camera2" — it's "why write camera code at all"

`ACTION_VIDEO_CAPTURE` delegates to the device's own camera app: zero camera code, the OEM's
tuned pipeline (stabilisation, HDR, audio processing, thermal management), and it always looks
right. That is genuinely attractive and fits this project's ethos.

**The discriminator is pause/resume on long recordings.** The brief's core use case is
*"memories that don't fit in a photo album"* — and the archetype in `backend-stack.md`'s own
example sidecar is *"Oma erzählt vom Krieg"*, a kitchen-table interview. Those are 20–60
minutes long, with interruptions: someone gets tea, someone cries, the phone rings. Without
pause/resume you get either one enormous unedited file or five fragments the owner must
reassemble later. Secondary discriminators pointing the same way:

- **Guaranteed output location.** With the intent path, OEM camera apps vary in whether they
  honour `EXTRA_OUTPUT`, whether they respect `EXTRA_DURATION_LIMIT`/`EXTRA_SIZE_LIMIT`, and
  what URI they return. You are debugging someone else's app on someone else's device.
- **Codec control.** You cannot tell the system camera app "record H.264, not HEVC". That
  control is worth real money here (§3.3).
- **Long-recording robustness.** Some OEM camera apps still impose 4 GB / 30-minute segment
  behaviour.

**Verdict: CameraX `VideoCapture` + `Recorder`.** But with a hard scope boundary: **you are not
building a camera product.** Viewfinder (`CameraXViewfinder` from `camera-compose`, stable since
1.5), front/back toggle, record / pause / resume / stop, elapsed time, remaining-space warning.
No filters, no zoom UI beyond pinch, no manual controls, no HDR toggle. `Recording.pause()` /
`resume()` are the features you came for.

**Keep the intent path as a documented emergency fallback** — ten lines behind a Settings
toggle ("use system camera"). If CameraX misbehaves on a specific device after an OS update,
the owner has a working capture path the same day instead of waiting for a debugging session.
That hedge is cheap and directly serves rule 1.

CameraX dependency set: `camera-core`, `camera-camera2`, `camera-lifecycle`, `camera-video`,
`camera-compose`. Not `camera-extensions`, not `camera-mlkit-vision`, not `camera-effects`.

### 3.2 Recording to a file, and the SHA-256 detail

Use `FileOutputOptions` into the app's own `filesDir`, **not** `MediaStoreOutputOptions`. The
recording is app-owned data in flight, not a user gallery asset; keeping it private means no
media-store permissions, no scoped-storage edge cases, and no risk of the user's gallery
cleanup app deleting a memory that hasn't uploaded yet.

**One correction to `backend-stack.md` §7**, which says the client "computes SHA-256 while
recording": with CameraX you do not own the output stream, so you cannot wrap it in a
`DigestOutputStream`. **Hash the finished file** in the upload worker before the first byte
goes out, and store the digest in Room. Identical guarantee (the hash covers exactly the bytes
that will be uploaded), just a different place in the flow. For `MediaRecorder` audio the same
applies. For picked existing files, hash on the `InputStream` from the `content://` URI.

### 3.3 Request H.264/AAC — but never buy that with resolution

Two decisions get bundled together here and they must be separated, because **one is reversible
and one is not.**

#### 3.3a Codec: request AVC/AAC

`backend-stack.md` §4 correctly identifies that Android phones frequently record HEVC and that
browser HEVC support is partial-and-device-dependent, so the server conditionally generates an
H.264 web copy. **The app can make that transcode never fire for app-originated video.**

CameraX 1.5.0 added experimental codec-selection APIs — `Recorder.getSupportedVideoMimeTypes()`,
`Recorder.Builder.setVideoMimeType()`, `setAudioMimeType()`, `Recorder.getVideoCapabilities(
CameraInfo, String)` for *codec-specific* capability queries, plus audio bitrate and
channel-count controls
([CameraX release notes](https://developer.android.com/jetpack/androidx/releases/camera)).
So: query supported types, request `video/avc` + `audio/mp4a-latm`, and record which was actually
used.

Why:

1. **Transcoding a 40-minute 4K HEVC file on "modest self-hosted hardware" is brutal** —
   plausibly slower than real-time, pinning the CPU, on a box that is also serving the archive.
   Encoding AVC on the phone uses the handset's hardware encoder, which is free.
2. **Storage goes *down*, not up.** In the HEVC path the server keeps the original *and* an
   H.264 web copy — roughly 1.5–2× the bytes. Recording AVC directly means one file that is both
   the archival original and the web copy.
3. **No generational loss.** This is capture-time encoding, not re-encoding. An AVC capture is a
   first-generation original; an AVC transcode of an HEVC original is not.

#### 3.3b Resolution: take the device maximum that supports AVC — do not cap it

It is tempting to also default to 1080p30, on the grounds that it cuts bytes ~4× versus 4K and
that nobody will perceive the difference watching a relative talk. **Resist that**, and the
reason is structural rather than aesthetic:

> **Resolution is unrecoverable. Transcode cost is recoverable.**

A server that is too slow to transcode today can be a faster box in 2030, or an overnight batch
job, or simply a task that waits. A memory captured at 1080p is 1080p forever — there is no
higher-fidelity master to return to. `backend-stack.md` §0 rule 3 is *"originals are sacred;
everything else is regenerable"*, and a capped original is a permanently degraded original
bought with a regenerable saving. That is the one kind of trade this project is organised around
refusing.

The trade is also often false, which is why the capability query in §3.3a matters:

- Call `Recorder.getVideoCapabilities(cameraInfo, MediaFormat.MIMETYPE_VIDEO_AVC)` and check
  which `Quality` levels the device offers **for AVC specifically** (`UHD`, `QHD` — added in
  CameraX 1.6.0 — `FHD`, `HD`).
- **Many phones' hardware encoders do 4K AVC.** On those devices you get *both* properties: full
  capture fidelity *and* no server transcode. The dilemma simply doesn't exist.
- Some devices restrict 4K to HEVC only. **On those, prefer HEVC at full resolution** and let the
  server remux/transcode — spending recoverable CPU to protect unrecoverable detail is the right
  direction.

So the rule is: **highest quality available with AVC; if the highest quality is HEVC-only, take
the resolution and give up the codec win.** Offer a lower-resolution setting for an owner who
wants smaller uploads on a metered connection — but it must be a conscious choice, not a default
a busy person accepts without reading.

Whether the capture ceiling should ever sit below the device maximum is an owner decision, not a
technical finding (§10.4). What is a technical finding is the asymmetry: getting the resolution
wrong cannot be fixed later, and getting the transcode budget wrong can.

**One thing the server author must know:** `MediaMuxer` (and therefore CameraX) writes the
`moov` atom at the **end** of the file. App-uploaded MP4s are **not** `+faststart`. The
server's faststart check and lossless remux (`backend-stack.md` §4) **will** fire on
app-originated video — it must not assume app uploads are already streamable. This is cheap
(container-only) but it is not "no work". See §9.

### 3.4 Audio: `MediaRecorder`, and the foreground service is not optional

Audio is the format where app and server line up perfectly for free:

```
MediaRecorder:
  setAudioSource(MIC)
  setOutputFormat(MPEG_4)
  setAudioEncoder(AAC)          // AAC-LC
  setAudioSamplingRate(48_000)
  setAudioEncodingBitRate(128_000)
  → output: .m4a
```

That is **exactly** the format `backend-stack.md` §4 normalises audio *to*. So app-recorded
audio needs no server-side derivative at all — the original *is* the web copy. (Contrast with
the alternatives a phone might hand you: AMR in `.3gp`, Opus in Ogg, FLAC.)

`MediaRecorder` supports `pause()`/`resume()` since API 24, so the long-interview requirement
is met without `AudioRecord` + a hand-rolled encoder.

**Run recording inside a foreground service with FGS type `microphone`.** This is a hard
requirement, not polish: a 40-minute interview will outlive the screen timeout, and the owner
*will* put the phone down or switch apps. Without an FGS, the recording dies. Since Android 14
FGS types are mandatory and require the matching permission
(`FOREGROUND_SERVICE_MICROPHONE`), and Android 17's background-audio hardening pushes the same
way (§2.2). The `microphone` type is **not** subject to the `dataSync` daily cap discussed in
§4.5.

Also: a visible level meter and elapsed-time display. A silent recording caused by a covered
mic or a Bluetooth headset stealing the input is a class of loss you only detect at record
time.

### 3.5 "Upload existing files" — the zero-permission path

Use `ActivityResultContracts.PickVisualMedia` for video (system Photo Picker, backported via
Play Services on older devices) and `ActivityResultContracts.OpenDocument` for audio and
everything else. Both hand you a `content://` URI with read access **and require no runtime
permission at all**.

This deliberately avoids `READ_MEDIA_VIDEO` / `READ_MEDIA_AUDIO` and the Android 14+
`READ_MEDIA_VISUAL_USER_SELECTED` partial-access dance. Two payoffs beyond the code you don't
write: the app's total permission set stays tiny (`INTERNET`, `CAMERA`, `RECORD_AUDIO`, two FGS
types, `POST_NOTIFICATIONS`), and a small, obviously-justified permission list makes the
sideloading conversation with a family member (§7) much easier.

**Copy picked files into `filesDir` before enqueuing the upload.** A `content://` URI's
permission grant does not reliably survive process death, and the underlying file can be
deleted or modified while the upload is queued. Copying costs disk temporarily and eliminates
an entire class of "upload failed three days later for no visible reason". Also read
`DocumentsContract` metadata for the original filename and pass it through — `backend-stack.md`'s
sidecar keeps it.

---

## 4. Upload: the load-bearing subsystem

This is where the app earns its existence. Everything else is a UI.

### 4.1 Resumable (tus) vs. multipart with retry — settled, with the reasoning

`backend-stack.md` §7 already chose tus. It's right, and here is the client-side arithmetic that
makes it non-negotiable:

A 20-minute AVC recording is roughly **1.2 GB** at 1080p/8 Mbit/s — and roughly **7 GB** at
4K/45 Mbit/s, which §3.3b argues should be the default. On a typical German mobile uplink of
5–15 Mbit/s that is **10–30 minutes** of continuous transfer for the 1080p case and **over an
hour** for the 4K case. Take the larger figure seriously: it makes resumability
load-bearing rather than nice-to-have, and it is the strongest argument for the metered-network
default in §4.4. Over that
window, on a phone, in a garden or a car: cell handover, a tunnel, Doze, thermal throttling, an
OS-initiated process kill. The probability that *every* byte of a 1.2 GB multipart POST lands
in one attempt is not high, and the failure is all-or-nothing.

Multipart-with-retry means retrying **from zero**. Three failures and you've spent 3.6 GB of
mobile data and an hour to transfer nothing. The user stops using the app; the memory is never
captured. That is rule 1 violated at the system level.

Chunked-multipart (app-defined chunking over plain POSTs) is really "hand-rolled tus with a
worse protocol". If you're going to track offsets, track them with a spec that already handles
the edge cases.

### 4.2 tus client: use the library, but know exactly what you're depending on

`tus-java-client` **0.5.1**, with `tus-android-client` **0.1.12**. Honest assessment of
liveness, since this is a 20-year-horizon project:

- Last actual release of both: **2025-05-12** — 15 months ago.
- Recent commit activity is **Dependabot only** (mockito bumps to 2026-03; AGP bumps to
  2026-07-27 on the Android client). Verified via the GitHub API.
- Interpretation: **alive but dormant / effectively feature-frozen.** Not abandoned, not
  developing. For a stable protocol implementation that is an acceptable state, but it is not
  a project that will adapt to a future Android change for you.
- It is built on **`java.net.HttpURLConnection`** (verified in `TusClient.java`), not OkHttp.
  On Android that is not a second network engine — Android's `HttpURLConnection` is itself
  implemented on a fork of OkHttp — but it *is* a second **configuration surface**: your OkHttp
  interceptors, timeouts, connection pool and any TLS pinning do not apply. Auth headers go in
  via `TusClient.setHeaders()`.

**Recommendation: use it for v1, pinned, and treat it as vendorable.** What you're really
buying is `TusUpload` fingerprinting plus `TusURLStore` — persisting the upload URL keyed to a
file fingerprint so a resume works across process death. `tus-android-client` provides
`TusPreferencesURLStore` for exactly this. That is the fiddly, get-it-wrong-once-and-lose-data
part, and it is already written and field-tested.

**And write down the exit.** If it rots, replacing it is a **bounded** job — roughly 150–200
lines of OkHttp: `POST` create (read `Location`), `HEAD` to get `Upload-Offset`, `PATCH` with
`Content-Type: application/offset+octet-stream` from that offset, retry loop. `backend-stack.md`
§7 already contemplates the symmetric hand-roll on the server. *The protocol is the contract,
not the library* — same reasoning the server doc applies to `ffmpeg`'s CLI. Note it in the repo
so future-you doesn't rediscover it under pressure.

One caveat worth pinning down before committing: verify that `tus-java-client`'s
`TusURLStore` + fingerprint survives your exact flow (`unverified` at this depth) — the
fingerprint is derived from file metadata, and if you copy picked files into `filesDir` (§3.5)
the fingerprint must be stable across that copy. Prefer keying your own Room row by memory ID
and storing the upload URL yourself, using the library's store only as a mechanism.

### 4.3 WorkManager: one worker per memory, unique work, foreground

```
OneTimeWorkRequestBuilder<UploadWorker>()
  .setInputData(workDataOf("memoryId" to id))
  .setConstraints(...)                                  // §4.4
  .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, SECONDS)
  .build()

WorkManager.enqueueUniqueWork("upload-$memoryId", KEEP, request)
```

- **`CoroutineWorker`**, not `Worker` — you want cancellation to propagate into the transfer.
- **`enqueueUniqueWork` keyed by memory ID with `KEEP`** — makes double-enqueue harmless, which
  matters because the UI, a retry button and a connectivity-change handler can all try.
- **One worker per item, not one worker for the queue.** Failures isolate; the `dataSync`
  runtime cap (§4.5) is spread; progress is per-item and reportable.
- **`setForeground()`** with a progress notification: filename, percent, cancel action. This is
  also the *visibility* requirement from rule 2 — the owner can see the memory is still in
  flight.
- **`setProgressAsync`** for percent, but persist durable state (upload URL, byte offset, hash,
  status) in **Room**, not in worker progress. Worker progress is cleared when work finishes;
  your resume state must outlive it.
- Do **not** use `setExpedited`. Expedited quota is for short work; a 25-minute upload is the
  opposite.
- WorkManager survives reboot, which is the whole reason it's here.

### 4.4 Network constraints — resolving the conflict in `backend-stack.md` §7

`backend-stack.md` §7 specifies constraints "unmetered network (user-overridable)" while
justifying tus with *"a 400 MB video uploaded over mobile data from a garden will fail."* Read
literally those pull in opposite directions: an unmetered-only constraint means the garden
upload never starts at all. This document is the right place to settle it.

**Recommendation:**

| Path | Constraint | Trigger |
|---|---|---|
| Default (auto) | `UNMETERED` + `requiresStorageNotLow` | every new memory, automatically |
| Per-item override | `CONNECTED` | explicit **"Upload now over mobile"** button on the queue item, showing the estimated MB |
| Global override | `CONNECTED` | Settings: "Always upload immediately", off by default |

`UNMETERED` is the right *default* because 1.2–7 GB per interview is a real cost the owner should
opt into per file, not discover on a bill. Resumability is not primarily about mobile-vs-Wi-Fi;
it is about any 25-minute transfer on a phone, and Wi-Fi transfers get interrupted too (leaving
the house mid-upload is the common case).

Do **not** set `requiresBatteryNotLow(true)` — set it false explicitly. A blocked upload because
the phone hit 15% is a queue that stalls invisibly, which is worse than the battery cost.

Two UI consequences that make the default honest:
- Show **estimated upload size** before enqueuing, and again on the queue item.
- Show a persistent banner when anything has been pending more than N days: *"3 memories not
  yet backed up (oldest: 6 days)"*. This mirrors `backend-stack.md` §8's insistence that backup
  age be visible — silence is the failure mode on both sides.

### 4.5 Android 15+ foreground-service caps — the constraint most likely to bite

Verified: the system permits an app's **`dataSync` foreground services a total of 6 hours in
any 24-hour period**, after which it calls `Service.onTimeout(int, int)` and the service must
`stopSelf()` within seconds; attempting to start another `dataSync` FGS afterwards throws
`ForegroundServiceStartNotAllowedException`. Bringing the app to the foreground resets the
timer. Google's own documented alternative is "use WorkManager"
([Android 15 behaviour changes](https://developer.android.com/about/versions/15/behavior-changes-15),
[FGS timeouts](https://developer.android.com/develop/background-work/services/fgs/timeout)).
Note carefully: **WorkManager foreground workers using `dataSync` are subject to the same cap** —
using WorkManager does not exempt you, it just handles the plumbing. WorkManager 2.11.x
contains fixes in exactly this area (FGS timeout handling for short-service and `dataSync` on
API 34–35).

Why this matters concretely: **the backlog import.** The realistic first use of this app is
"here are 40 clips and voice memos I've accumulated over the years." At 10 Mbit/s uplink, 40 GB
is ~9 hours of transfer. That exceeds the cap, and the second half of the queue will be blocked
until the owner next opens the app.

Mitigations, all of which you want anyway:

1. **Resumability makes a timeout a non-event.** An `onTimeout` kill mid-transfer resumes at the
   server-reported offset. Design for it rather than against it.
2. **Hold the FGS only while actively transferring.** One item per worker; release between items.
   Don't run a long-lived "queue service".
3. **Handle `ForegroundServiceStartNotAllowedException`** and reschedule with backoff instead of
   crashing. WorkManager 2.11+ mitigates, but catch it.
4. **Document the backlog path**: for a large initial import, use the browser upload page or
   the WebDAV/`scp` ingest path (§6.4) from a desktop over Wi-Fi. This is faster, cheaper and
   cap-free. The phone app is for capturing *new* memories, not for bulk migration.
5. **Two upload modes, because the cap only applies to foreground work.** WorkManager work that
   never calls `setForeground()` is **not** an FGS and is therefore **not subject to the
   `dataSync` daily cap** — it runs under ordinary JobScheduler quotas instead. That's a real
   design axis: *visibility vs. cap exemption.*

   | Mode | FGS? | `dataSync` cap | Use for |
   |---|---|---|---|
   | **Foreground** (`setForeground()`, progress notification) | yes | yes, 6 h/24 h | the item the owner just recorded and is watching |
   | **Deferred background** (no notification) | no | **no** | the queue backlog, overnight catch-up |

   Recommendation: **foreground for the most recent item, deferred background for everything
   behind it.** The owner gets live progress on what they care about, and a 40-item queue drains
   overnight without ever touching the cap. This complements mitigation 4 rather than replacing
   it — a desktop import is still the right answer for a genuinely large backlog.
6. Keep `POST_NOTIFICATIONS` granted — a denied notification permission degrades the FGS
   experience and hides the queue from the owner.

### 4.6 Integrity and never losing the local copy

- **SHA-256 computed before upload, sent at tus creation, verified server-side after assembly**
  (`backend-stack.md` §7). The hash is also the **idempotency key**: a re-upload of identical
  bytes returns the existing memory. The client depends on this contract; see §9.
- **The local file is deleted only after** the finalise call returns success *and* the returned
  hash matches what the client computed. Then the item is marked "safe to delete" and the file
  is deleted **on explicit user action** — never silently, never on a timer, never on low
  storage. Storage is cheap; an irreplaceable file is not. Show "N GB of uploaded memories can
  be freed" and let the owner press the button.
- **Never delete on upload start.** Stated because it's the natural thing to write and it is
  catastrophic.
- Store `recorded_at` **with the device's UTC offset** and send it. The phone knows when and
  where the memory happened; the server does not.

### 4.7 The VPN-only interaction — a concrete UX price

`backend-stack.md` open question #2 asks whether the admin/upload plane should bind to
Tailscale/WireGuard only. That is a strong security recommendation, and this document is where
its cost becomes concrete:

- The phone must be a **Tailscale node**, with the tunnel up, for any upload to proceed.
- When the tunnel is down (Tailscale killed by battery optimisation, re-auth expired, key
  expiry, a captive-portal Wi-Fi), the API host **does not resolve** and every upload fails.
- **The app must treat "server unreachable" as `Result.retry()`, never `failure()`, and must
  never surface it as an error the user has to act on.** The queue simply waits. WorkManager's
  network constraint is satisfied (there *is* a network), so this is your own reachability
  handling, not a constraint.
- Add a Settings health row: *"Server reachable: yes / no (last contact 4 h ago)"*, with an
  explicit hint to check the VPN. Diagnosing this without that row, 18 months later, is a
  miserable evening.
- **Disable battery optimisation for the VPN app** on the capture phone and write it in the
  runbook. This is the single most likely cause of "uploads mysteriously stopped".

My recommendation: **accept the VPN, take the security win, and pay for it with the reachability
UI above.** But it is genuinely the owner's call (§10.2), and the honest cost is "uploads only
progress when the tunnel is up, and the app must never make that look like data loss".

---

## 5. Library / gallery screen and QR codes

### 5.1 The screen, and what it is for

The library screen exists so the owner can answer: *what have I captured, what is its QR code,
and did everything upload?* It is not a media browser for the family — the family uses paper and
a browser.

- **List, grouped by group**, newest first. Poster/waveform thumbnail (server-provided), title,
  duration, date, and a status chip: `pending`, `uploading 43%`, `on server`, `failed`.
- Detail screen: metadata, edit title/description/date/groups (`PATCH /api/v1/memories/{id}`),
  **the QR code**, the short URL as selectable text, a play button, and a share action.
- **A dedicated "Upload queue" screen** with retry, cancel, and "upload over mobile" per item.
  Pending uploads must not be buried inside the library list.
- Groups: create, rename, add/remove members, view the **group** QR (`/g/{slug}`) — that's the
  one most likely to be printed, since one code per album page beats one per clip.

### 5.2 Local mirror: Room, and the justification against the lighter option

`backend-stack.md` §7 says "local Room mirror". Since I'm inclined to strip dependencies
everywhere else, this one needs an argument rather than inheritance.

The lighter alternative is a cached JSON blob (DataStore or a file) holding the whole library.
At a few hundred memories that is genuinely sufficient for *reading*, and it drops the Room
KSP processor from the build.

**Keep Room anyway, for one reason: you need a durable, transactional store for upload-queue
state regardless.** Per-item atomic updates (offset, upload URL, status, hash, retry count),
queried and observed reactively, updated from a background worker while the UI reads —
that is a database, and hand-rolling it over a JSON file is how you corrupt a queue and lose a
memory. Once the DB exists, putting the library mirror in the same file is free and gives you
`Flow`-based UI for nothing. Decision follows the need, not the fashion.

Sync: `GET /api/v1/memories?since=<cursor>` with a monotonic `updated_at` cursor. **Deletions
must be represented explicitly** — see §9. Full re-sync on demand from Settings ("rebuild local
index"), because at this scale that's a one-second operation and it's a better bug-recovery
story than any clever reconciliation logic.

### 5.3 QR codes: server-rendered. Do not generate on the phone.

The task asks: generate client-side with ZXing, or fetch server-rendered? **Server-rendered,
and it isn't close.**

The reason is **one-generator discipline.** `backend-stack.md` §5 makes the QR a carefully
engineered artifact: EC level Q, uppercase URL to hit QR *alphanumeric* mode (measured: one
version smaller, 29×29 vs 33×33 modules), a 4-module quiet zone, a checksum character, a
hyphen-grouped human fallback code — and, crucially, **a golden test that decodes the generated
SVG and asserts the decoded URL actually routes**.

A second generator on the phone would be outside that test. ZXing would happily encode the same
logical URL in byte mode, at EC-M, with a 2-module quiet zone, and produce a *scannable-today*
code that is measurably worse on paper — and the divergence would be invisible until someone
tries to scan a glued-in album page in poor light in 2039. **You cannot reprint the album.**
Every printed code must come from the one code path the golden test covers.

Supporting facts: the original ZXing Java library is in maintenance mode (bug fixes only, no
roadmap; core 3.5.3, Android wrapper maintained by a third party). Adding a maintenance-mode
dependency to the *print path* of a 20-year archive is the wrong direction.

So:

- **Fetch the QR from the server** and cache it on disk keyed by slug. Codes are immutable, so
  the cache never invalidates and the library screen works offline after first sight.
- **Concrete API gap → the server must add a PNG endpoint.** `backend-stack.md` §5 ships
  `GET /api/v1/links/{slug}/qr.svg`, which is correct for print — but Android's `ImageView`/
  Coil and the Android sharesheet consume **bitmaps**, not SVG. Rather than pull an SVG
  rasteriser into the app (Coil's SVG decoder or AndroidSVG — a real dependency, and a second
  rendering path that could diverge), **add
  `GET /api/v1/links/{slug}/qr.png?px=512&ec=Q`, generated by the same encoder as the SVG so
  the existing golden test covers both.**
- **Render the human fallback code beneath the QR in the app too**, hyphen-grouped
  (`7K3Q-9X2M-4VB8-NZ5R`) exactly as `backend-stack.md` §5 specifies for print. The app screen
  is a rehearsal for the printed label; they should look the same.
- **Printing stays in the browser.** `backend-stack.md` §5's `/admin/print` label-sheet endpoint
  is the print path. Do not build Android print-framework support — one printing path, and it's
  the one with the CSS `@page` grid sized to label stock.

### 5.4 Sharing: share the URL, not the image

Share `text/plain` — the short URL plus the title, e.g.
`Oma erzählt vom Krieg — https://qmb.de/M/7K3Q…`. This covers the actual use cases (WhatsApp to
a sibling, paste into an email) with zero rendering work, and the recipient gets something
clickable rather than a picture they must scan with a second phone.

The QR **image** on screen exists for one narrow case: someone standing next to you scans your
phone with their phone. Displaying the cached PNG covers that. `FileProvider` + image sharing
is not worth the manifest surface.

### 5.5 Playback in-app: Media3, minimal

Media3/ExoPlayer **1.11.0** against `/m/{slug}/media`. Range requests are all it needs, which is
exactly what `http.ServeContent` provides. Use `media3-ui-compose` /
`media3-ui-compose-material3` (stable since 1.9.0) to avoid `AndroidView` wrapping of the legacy
player view.

Two notes:

- **Pass the device bearer token** via a custom `DataSource.Factory` with the auth header, or
  play the public capability URL (which needs no auth). Prefer the capability URL — it's a live
  end-to-end check that the thing you're about to print actually works.
- **Also add a "preview local file before upload" playback path.** Confirming a 40-minute
  interview actually recorded audio, *before* deleting anything or trusting the queue, is worth
  more than any server-side playback feature.
- Skip `media3-session`/`MediaSessionService`. Background audio playback, notification controls
  and Android Auto integration are not requirements; adding a media session brings Android 17's
  background-audio hardening into scope for playback too.

---

## 6. The PWA alternative — honest verdict

The task asks for an honest verdict on whether a PWA / responsive web app is enough. It deserves
splitting into two questions, because the answers differ.

### 6.1 The viewer was never the app's job — that question is already settled

`backend-stack.md` §2 decided the public viewer is **server-rendered `html/template` with a plain
`<video>`/`<audio>` tag and no JS framework**, for good longevity reasons. So the *viewing* side
of this project is already a website, reachable by anyone with a browser, with no install. There
is no native app to justify there and never was.

That reframes the question: **the only thing at stake is capture + upload.**

### 6.2 What the web platform genuinely can do in 2026 — steel-manning it

The old dismissals are partly out of date and I should say so:

- **`MediaRecorder` can produce MP4/H.264/AAC in Chrome.** `video/mp4;codecs=avc1.42E01E,mp4a.40.2`
  is supported; MP4 container support for MediaRecorder shipped in Chromium. The classic
  "you only get WebM/Opus, forcing a server transcode" objection is **no longer a blanket
  truth**. Check with `MediaRecorder.isTypeSupported()`.
- **`MediaRecorder.pause()`/`resume()` exist.** The long-interview requirement is not
  automatically fatal.
- **`<input type="file" accept="video/*" capture="camcorder">` hands off to the native camera
  app** — the good OEM pipeline, from a web page, with no camera code. This is a genuinely
  strong option and the best version of the PWA argument.
- **Background Fetch** exists specifically for background uploads that survive page and browser
  restarts, and it is supported in Chrome/Chrome Android (since 74) and Edge — which is the only
  browser family that matters for an Android-only capture client.

### 6.3 Why it still loses, on specifics

1. **Background Fetch is not a foundation you can bet a memory on.** MDN classifies it as
   **limited availability, not Baseline, "experimental technology" that "should not be used in
   production"** — Safari and Firefox have not implemented it, and Firefox has no vendor
   position. In a project whose entire premise is durability, the upload path cannot be an
   experimental single-vendor API.
2. **Background Fetch does not compose with tus.** It retries *whole requests*, not byte offsets.
   A tus transfer is a `POST`-create → `HEAD`-offset → repeated `PATCH` state machine that must
   be orchestrated over 10–30 minutes. Delegating that to Background Fetch means either
   orchestrating multiple sequential fetches from a service worker whose lifetime is explicitly
   not guaranteed over that window, or abandoning resumability and doing one giant `PUT` —
   which reintroduces exactly the all-or-nothing failure §4.1 exists to prevent. WorkManager,
   by contrast, is *designed* to survive process death and reboot, and this is not a close
   comparison.
3. **Long recordings and screen lock.** A browser tab is not a foreground service. Capture stops
   when the page is hidden, and there is no equivalent of an FGS-with-`microphone`-type keeping a
   40-minute interview alive with the screen off. Screen Wake Lock can hold the screen on, at a
   battery cost, but the underlying media-capture lifecycle guarantee simply isn't there.
   (Exact current Chromium behaviour on backgrounding a capturing tab: `unverified` — but the
   platform offers no *guarantee*, and "no guarantee" is disqualifying for a one-shot moment.)
4. **Pending data lives in evictable storage.** A 1.2 GB recording waiting to upload sits in
   OPFS/IndexedDB, subject to quota and to eviction unless `navigator.storage.persist()` is
   granted. "The browser may delete your not-yet-uploaded memory to reclaim space" is a
   sentence that ends the discussion.
5. **No reliable retry-after-reboot.** The phone restarts overnight mid-upload; WorkManager
   resumes, a web page does not.

### 6.4 Verdict, and the part of the PWA argument you should actually take

**Native for capture and upload. Web for viewing (already decided). And — genuinely worth
building — a plain responsive HTML upload page as an interim and permanent hedge.**

That last part is not a consolation prize; it discharges rule 3. Concretely, the server should
offer, behind admin auth:

- an upload form using `<input type="file" capture>` plus a simple tus or single-`PUT` handler,
- title / group / date fields,
- and it should work on a phone browser and on a desktop.

Why this is worth the ~50 server-side lines:

- **It fills the archive before the app exists.** The owner can start capturing this month.
- **It is the right tool for the backlog import** (§4.5) — desktop, Wi-Fi, no FGS cap.
- **It is the hedge against app rot.** In 2034 the APK may not install on a new phone and the
  toolchain may not rebuild without a day of work. A form in a browser will still work. This is
  the same reasoning `existing-solutions.md` §6.4 used to recommend supporting WebDAV ingest,
  and the two hedges reinforce each other.
- **It keeps the API honest.** If the server is usable without the app, the app is genuinely
  replaceable — which is exactly the relationship rule 3 demands.

The one thing to *not* do is a WebView shell around a web app. You'd own an APK, the distribution
problem, *and* the web platform's capture and background limitations. Worst of both.

---

## 7. Distribution, signing, updates

**This section is time-sensitive and was researched rather than recalled — Google's developer
verification programme changes the sideloading answer materially in 2026–2027.**

### 7.1 The verification facts, with dates

- **Developer verification is real and dated.** From **30 September 2026**, only apps registered
  by verified developers can be installed or updated on **certified Android devices** in
  **Brazil, Indonesia, Singapore and Thailand** — including apps distributed **outside** Google
  Play. Google verifies *who the developer is*, not app content.
  ([Google support](https://support.google.com/android-developer-console/answer/16561738),
  [Help Net Security](https://www.helpnetsecurity.com/2026/06/19/android-developer-verification-rollout-markets/),
  [Android Authority](https://www.androidauthority.com/android-sideloading-changes-timeline-3679204/))
- **Global expansion in 2027**, for all apps on certified Android devices. Germany is therefore
  *not* affected in the first wave but *is* affected by the expansion.
- **Account types:** a **Full Distribution Account** ($25, government ID required), and — the
  relevant one — a **free Limited Distribution Account** for hobbyists, students and teachers,
  which requires **no government ID** and permits distribution to **up to 20 devices** that end
  users explicitly authorise, via a QR-code/link handshake plus on-device consent. It **launches
  globally in August 2026**
  ([limited distribution guide](https://developer.android.com/developer-verification/guides/limited-distribution)).
  The 20-device limit is per account across all apps (`unverified` in Google's own wording;
  reported by secondary sources).
- **Unverified installs remain possible via the "advanced flow"** — enable developer mode,
  confirm you're not being coached, reboot and re-authenticate, wait a **one-time 24-hour**
  cooling-off period, then authenticate biometrically; afterwards you may allow unverified
  installs for 7 days or indefinitely. **ADB installs are unaffected.**
  ([The Hacker News](https://thehackernews.com/2026/03/google-adds-24-hour-wait-for-unverified.html))
- **The ecosystem is fighting it.** F-Droid published an [open letter](https://f-droid.org/en/2026/02/24/open-letter-opposing-developer-verification.html)
  on 2026-02-24 calling it an existential threat — it builds and signs apps from pseudonymous
  contributors who will not hand Google a legal identity — and a *Keep Android Open* campaign
  backed by 70+ organisations in 23 countries has asked Google to drop ID checks for
  non-Play apps. **Outcome unresolved as of 2026-08-18** (`unverified` — no decision announced).

### 7.2 Recommendation

**Primary channel: signed APK attached to a GitHub Release, installed and updated via
[Obtainium](https://github.com/ImranR98/Obtainium).** Obtainium polls the GitHub Releases API
and handles update prompts, which gives you a real update channel without building an updater or
publishing to a store. Cheap, reversible, no gatekeeper.

**Also: register a free Limited Distribution Account, and do it well before global enforcement
in 2027.** For this project the fit is almost comical — a hobbyist app for family devices, far
under 20 devices, no commercial intent, no ID required, no fee. It removes the whole question
of whether a relative can install your APK on a certified phone. Register early: the enrolment
handshake, the console flow and the 20-device accounting are all things you want to have
already tested before they're load-bearing.

**Because the outcome is genuinely uncertain, here is the decision tree rather than an
assertion:**

| If, by 2027 | Then |
|---|---|
| Limited Distribution works as documented | Register it. GitHub Releases + Obtainium continues unchanged for installs; the account satisfies verification. **Recommended path.** |
| Verification is walked back after the campaign | Nothing to do; GitHub Releases + Obtainium was already the answer. |
| Verification tightens further / limited tier is unusable | Fall back to the **advanced flow** (one-time 24 h wait per device — annoying once, then fine for years) or **ADB install** from the owner's laptop. Both survive. And the browser upload page (§6.4) means capture never depends on the APK at all. |

**Reject Google Play.** For a two-user app it buys nothing and costs: the targetSdk deadline
treadmill, Data Safety declarations, a privacy policy, review latency on every update, and a
public listing for a private family tool. The $25 is not the objection; the permanent policy
surface is.

**Reject F-Droid.** Inclusion means reproducible builds against their infrastructure, and
F-Droid signs with *its* key rather than yours. It exists to distribute software to strangers;
this app has two users and a server URL that shouldn't be published. Its own future under
verification is also unsettled (§7.1). (Accrescent is sometimes suggested as a modern
alternative store; its 2026 status and policies are `unverified` here and it doesn't change the
recommendation.)

### 7.3 Signing

- **One key, generated once**, RSA 4096 or EC P-256, in a PKCS#12 keystore, with a very long
  validity (`-validity 25000`, ~68 years). There is no key rotation story worth having here.
- **Store it in two places, both of which already exist in this project's plans:** the owner's
  password manager, *and* the offline succession envelope that `backend-stack.md` open question
  #8 already establishes for the domain credentials and `ARCHIVE-README.txt`. Same envelope,
  same reasoning.
- **Sign locally. Never put the keystore in GitHub Actions.** CI builds and runs tests; releases
  are built and signed on the owner's machine with `./gradlew assembleRelease` and published
  with `gh release create`. This is a deliberate simplicity/safety trade: the highest-value key
  hygiene move available is that the key never touches a cloud service.
- Keystore path and password come from `~/.gradle/gradle.properties` (outside the repo), never
  from a checked-in file. If the repo is ever public (`existing-solutions.md` open question #6),
  the **server URL must also be config, not a constant** — a build-time property or a first-run
  setup screen.
- Signature schemes v2/v3 are on by default with modern AGP; nothing to do.
- **R8: `minifyEnabled true` with `-dontobfuscate`.** Shrink the unused code, keep readable class
  and method names. A legible stack trace from a crash in 2031, without needing a `mapping.txt`
  you may have lost, is worth far more than a smaller APK. Also add `isShrinkResources true` and
  keep rules for `kotlinx.serialization` and Room.

### 7.4 Key loss is annoying here, not catastrophic — and that's by design

If the signing key is lost, Android will refuse to install a differently-signed update; the fix
is uninstall + reinstall, which loses app-local data. **In this architecture that is a bad
afternoon, not a disaster**, because the app holds no unique state: the memories, groups, slugs
and QR codes all live on the server, and the local Room DB is a mirror plus a transient upload
queue. The only genuine loss would be **not-yet-uploaded recordings** — which is one more reason
the queue should be short and visible (§4.4).

Worth stating explicitly in the runbook, because it tells future-you how much to panic.

### 7.5 Update flow, and one longevity move

- **No in-app updater.** Obtainium is the channel. Optionally a Settings row that queries the
  GitHub Releases API and says "a newer version exists" — read-only, no self-install.
- **`versionCode` date-based** (`YYYYMMDDn`) so it's monotonic and meaningful without a
  build-number database.
- **Settings must display: app version, `versionCode`, build date, server URL, server API
  version, and last successful server contact.** This is the ground truth a debugging session in
  2031 starts from.
- **Keep the released APK in the backup set.** `backend-stack.md` §8 backs up `/srv/qmember/`
  with restic; add a directory holding **each released APK plus its `mapping.txt` and the
  matching source tag**. If GitHub is gone in 2035, or the toolchain won't rebuild, the last APK
  known to work with the server is still recoverable from the archive. That costs a few MB and
  is exactly the kind of hedge the rest of this project already commits to.

---

## 8. Testing

Rank by what protects the irreplaceable. At two users, most conventional Android testing is
theatre; a small number of tests here are worth a great deal.

### 8.1 Worth real effort

1. **Upload resume correctness — the single most valuable test in the app.** With OkHttp
   `MockWebServer`: serve a tus create (`201` + `Location`), accept a partial `PATCH` then drop
   the connection, answer the subsequent `HEAD` with a *partial* `Upload-Offset`, and assert the
   client resumes **from the server-reported offset** (not from its own optimistic bookkeeping),
   that the reassembled bytes are complete, and that the SHA-256 matches. Add cases for:
   server reports an offset *ahead* of the client's, offset `0` (start over), and `404` on the
   upload URL (upload expired ⇒ re-create). This is the test that means "the memory actually
   arrived".
2. **URL round-trip / no-normalisation test.** Assert the URL the app displays, caches and
   shares is **byte-identical** to what the server returned — that nothing in the app
   lowercases it, strips the uppercase path segment, trims the checksum character, or
   URL-encodes it. This is the client-side pair to `backend-stack.md` §5's golden
   decode-and-route test, and together they protect the unfixable artifact. Include a case
   asserting the uppercase `/M/` form round-trips intact.
3. **WorkManager behaviour**, with `WorkManagerTestInitHelper` (`SynchronousExecutor`) and
   `TestListenableWorkerBuilder`: unique-work dedup under double enqueue, retry-with-backoff on
   a transient failure, `setAllConstraintsMet` releasing constrained work, cancellation
   propagating into the transfer, and — importantly — that a worker restarted after simulated
   process death reads its resume state from Room rather than restarting at zero.
4. **Room migration tests** with `MigrationTestHelper`, for every schema version. A botched
   migration that drops the upload-queue table destroys not-yet-uploaded recordings. Cheap
   insurance against the one local-data loss that is actually possible.
5. **Repository/sync logic** as plain JVM unit tests: cursor handling, tombstone/deletion
   application (§9), idempotent finalise producing no duplicate rows, status transitions.

### 8.2 Worth a little

- **One instrumented smoke test** that launches the app and visits every screen, run on a single
  emulator API level in CI. It catches manifest, DI-wiring and R8-rule breakage — the failures
  that make the app dead-on-arrival. That's its whole job.
- **Robolectric** for anything Android-shaped that is really logic (URI handling, `WorkRequest`
  construction).
- CI: GitHub Actions on push running `./gradlew test lint assembleDebug`. Keep the instrumented
  smoke test on a nightly or pre-release job if emulator flakiness starts costing more than it
  catches.

### 8.3 Not worth it — say it plainly

- **Instrumentation tests against the real camera and microphone.** Slow, flaky, device-specific,
  and they test the OEM's stack. Instead **put capture behind an interface** —
  `interface MemoryRecorder { start(); pause(); resume(); stop(): File }` — with a
  `CameraXRecorder`, a `MediaRecorderAudioRecorder`, and a `FakeRecorder` that writes a fixture
  file. Everything downstream of capture then tests on the JVM. This one design decision is
  worth more than any test in this section.
- **Compose UI tests beyond the smoke test.** The UI has no logic worth asserting and it will
  churn.
- **Screenshot/snapshot tests.** Maintenance cost with no consumer.
- **Coverage targets.** Follow `backend-stack.md`'s posture: high confidence on the upload and
  integrity path, near-zero elsewhere, and no number in a config file pretending to be quality.

### 8.4 The test that actually matters most is a checklist

For a two-user app, a **written, versioned manual release checklist** in the repo
(`RELEASE-CHECKLIST.md`) outperforms any automated suite, because it exercises the real camera,
the real network and the real server:

1. Record 30 s of video; confirm it plays locally *and* on the server after upload.
2. Record 5 minutes of audio; **lock the screen mid-recording**; confirm the recording continues
   and the level meter and duration are correct afterwards.
3. Record 2 minutes with **one pause/resume**; confirm the output is a single continuous file.
4. Pick an existing video from the gallery and an existing audio file via the document picker.
5. Start a large upload; **enable airplane mode for 60 s; re-enable.** Confirm it resumes rather
   than restarting, and that no duplicate memory appears.
6. Force-stop the app mid-upload; reopen. Confirm the upload resumes.
7. Reboot the phone mid-upload. Confirm the upload resumes.
8. Confirm the server-side SHA-256 matches, then confirm local deletion is offered and is
   explicit.
9. Create a group, add two memories, open the group QR **and scan it with a second phone** —
   confirm it plays for a signed-out browser.
10. `ffprobe` one app-recorded video and one app-recorded audio file to confirm the actual
    container and codecs are what the app requested (H.264/AAC, AAC in `.m4a`). Repeat this on
    every **new device** — codec selection is `Recorder`-and-hardware dependent (§3.3).
11. If the upload plane is VPN-only: kill the VPN, enqueue an upload, confirm the app **queues
    quietly** and reports "server unreachable" in Settings rather than failing the item.

---

## 9. Cross-document findings (things the server must add or know)

Collected here because they're the highest-value output of doing the app track *after* the
backend track. Each is small on the server side and expensive to discover later.

1. **`GET /api/v1/links/{slug}/qr.png?px=&ec=` is required.** The app and the sharesheet need a
   bitmap; `qr.svg` alone forces an SVG rasteriser into the app and creates a second rendering
   path outside the golden test. Generate it from the same encoder call. (§5.3)
2. **App-recorded MP4s are NOT `+faststart`.** `MediaMuxer`/CameraX write the `moov` atom at the
   end of the file. `backend-stack.md` §4 must not assume app-originated uploads are already
   streamable — the faststart check and lossless remux will fire on essentially every video the
   app uploads. Cheap, but not free, and it must be in the ingest path from day one.
3. **App-recorded audio needs no derivative at all.** It arrives as AAC-LC in `.m4a`, which is
   exactly the normalisation target. Ingest should detect this and skip the audio web copy
   rather than re-encoding AAC→AAC.
4. **When the app records H.264/AAC (§3.3a), no video web copy is needed either** — only the
   faststart remux. The server must decide this from `ffprobe` output, never from a
   client-declared flag. **But do not assume it:** §3.3b prefers full resolution over codec
   choice, so on devices where 4K is HEVC-only the app will upload large HEVC originals and the
   conditional transcode path **will** run. The server's transcode queue must therefore be sized
   for occasional multi-gigabyte HEVC input, not treated as a rarely-exercised branch.
5. **The list endpoint must expose deletions.** `backend-stack.md` §7 has
   `GET /api/v1/memories?group=&cursor=`; the client mirror needs `?since=<updated_at>` **and
   tombstones in the response** (`deleted: true` entries), or the mirror can never converge after
   a server-side delete. Soft delete is already the server's model, so this is a serialisation
   detail, not a design change.
6. **Make the idempotent-finalise contract explicit and machine-readable.** The client relies on
   "same SHA-256 ⇒ same memory". Return **`201` for created, `200` for existing** so the client
   can distinguish "uploaded" from "already there" without guessing, and document it as a
   contract rather than an implementation detail.
7. **`recorded_at` must accept a client-supplied timestamp with UTC offset.** The phone knows
   when the memory happened; the server's clock and timezone are irrelevant to it.
8. **Return capacity information** — free bytes and max accepted upload size — from the tus
   creation call or `/api/v1/health`. The app should warn *before* a multi-gigabyte upload fails
   at 97%.
9. **Do not use a QR code for device pairing.** `backend-stack.md` §6 floats it as "pleasingly
   on-theme", but scanning requires a barcode *reader* on the phone (ML Kit / Play Services
   code scanner / ZXing) — a substantial dependency, added for a once-per-device operation.
   An 8-character typed pairing code costs the owner ten seconds, once, and costs the app
   nothing. Decline the theme.
10. **Device tokens must survive server migration.** If tokens are stored hashed in SQLite
    (they should be), a DB restore from before pairing silently breaks the app with a `401`. The
    app should handle `401` by prompting re-pairing rather than looking broken, and the server's
    migration runbook should mention it.
11. **Publish a `/api/v1/health`-visible API version** and have the app display it (§7.5). When
    a 2031 debugging session starts, "app 20260901 talking to API v1 on server 1.4.2" is the
    first useful fact.

---

## 10. Open questions for the owner

1. **What is the oldest device that will ever upload?** This sets `minSdk` directly (§2.3).
   Recommendation: 29 unless a specific older phone must work. Every level you drop is compat
   code you don't write, for zero benefit — viewers never install the app.
2. **Is the upload plane VPN-only?** This is `backend-stack.md` open question #2 seen from the
   phone, and it has a concrete price: the phone becomes a Tailscale node, uploads only progress
   while the tunnel is up, and the VPN app must be exempt from battery optimisation. My
   recommendation is still **yes, take the security win** — but the owner should accept the
   reachability UI and the runbook line that comes with it (§4.7).
3. **Default upload network: Wi-Fi-only or any network?** Recommendation: **Wi-Fi (unmetered) by
   default, with an explicit per-item "upload now over mobile"** (§4.4). A 20-minute 1080p clip
   is ~1.2 GB at 1080p and ~7 GB at 4K; that should be an opt-in, not a surprise. If the owner
   has a large data allowance
   and wants memories on the server within minutes, flip the global setting.
4. **Resolution ceiling: should capture ever be set below the device maximum?** Given that
   resolution is unrecoverable and transcode cost is not, my recommendation is **no — record at
   the device maximum, preferring the highest quality that supports AVC** (§3.3b). Capping at
   1080p would save upload bytes, disk and backup bandwidth for 20 years, and it is the only
   argument on that side; it buys those savings with fidelity you can never get back. This is
   the owner's call and it sets the disk and upload budget. (The *codec* question is settled:
   request AVC/AAC where available — §3.3a.)
5. **Register a free Limited Distribution Account now, or rely on the advanced flow?**
   Recommendation: **register**, once it opens globally (August 2026), before the 2027 global
   enforcement makes it urgent. Free, no ID, ≤20 devices, exactly this use case. How many family
   devices will ever install the app? If the answer is 2, the advanced flow alone is survivable.
6. **Should the app be able to delete memories server-side?** `backend-stack.md` §6 scopes device
   tokens to upload/library operations. My recommendation: **the app can edit metadata and
   groups, but cannot delete memories or change link state.** A lost phone should not be able to
   damage the archive; deletion belongs to the web admin plane on a trusted machine.
7. **Is there a second uploader?** A spouse with their own phone changes device-token
   management, and raises "who does this memory belong to" — which the current model has no
   answer for. If yes, decide now whether the server records an uploader identity.
8. **Should the browser upload page (§6.4) be built first?** My recommendation: **yes.** It lets
   the archive start filling this month, it's the right tool for the initial backlog import, and
   it is the permanent hedge against the app rotting. The app is then an ergonomic improvement on
   a working system rather than a prerequisite for one.
9. **Repo visibility for the app** (inherited from `existing-solutions.md` open question #6). If
   public: the server hostname must be runtime config, the keystore stays out of the repo and out
   of CI, and no slug or pairing code may ever appear in a commit, an issue or a test fixture.

---

## Sources

**Android platform & versions**
- [Behaviour changes: apps targeting Android 15+](https://developer.android.com/about/versions/15/behavior-changes-15) ·
  [Foreground service timeouts](https://developer.android.com/develop/background-work/services/fgs/timeout) ·
  [Android 15 `dataSync` 6 h cap in practice (home-assistant/android #5338)](https://github.com/home-assistant/android/issues/5338)
- [Behaviour changes: apps targeting Android 17 (API 37)](https://developer.android.com/about/versions/17/behavior-changes-17) ·
  [Android 17 release notes](https://developer.android.com/about/versions/17/release-notes)

**Libraries (versions as of 2026-08-18)**
- [CameraX release notes](https://developer.android.com/jetpack/androidx/releases/camera) — 1.6.1 stable (2026-05-06), 1.7.0-alpha03 (2026-08-12); codec-selection APIs added in 1.5.0
- [Media3 release notes](https://developer.android.com/jetpack/androidx/releases/media3) — 1.11.0 (2026-08-05), minSdk 23, Kotlin 2.2.0
- [WorkManager release notes](https://developer.android.com/jetpack/androidx/releases/work) — 2.11.2 (2026-03-25), 2.12.0-rc01 (2026-08-12)
- [What's new in Jetpack Compose, August '26](https://android-developers.googleblog.com/2026/08/jetpack-compose-august-2026-release.html) — BOM `2026.08.00`, Compose 1.12, compileSdk 37, AGP ≥ 9.1.1 ·
  [Compose BOM mapping](https://developer.android.com/develop/ui/compose/bom/bom-mapping)

**tus**
- [tus resumable upload protocol 1.0](https://tus.io/protocols/resumable-upload) ·
  [tus-java-client](https://github.com/tus/tus-java-client) ·
  [tus-android-client](https://github.com/tus/tus-android-client)
- Release dates and commit activity verified via the GitHub API on 2026-08-18: `tus-java-client`
  0.5.1 published 2025-05-12 (previous 0.5.0, 2023-03-25); `tus-android-client` 0.1.12 published
  2025-05-12; subsequent commits are Dependabot bumps only (latest 2026-07-27). HTTP stack
  confirmed as `java.net.HttpURLConnection` by reading `TusClient.java`.

**Distribution & developer verification**
- [Understanding Android developer verification (Google support)](https://support.google.com/android-developer-console/answer/16561738) ·
  [Register for limited distribution](https://developer.android.com/developer-verification/guides/limited-distribution) ·
  [Developer verification FAQ](https://developer.android.com/developer-verification/guides/faq) ·
  [Rolling out to all developers (Android Developers Blog, March 2026)](https://android-developers.googleblog.com/2026/03/android-developer-verification-rolling-out-to-all-developers.html)
- [Google sets timeline for enforcement (Help Net Security, 2026-06-19)](https://www.helpnetsecurity.com/2026/06/19/android-developer-verification-rollout-markets/) ·
  [Sideloading changes timeline (Android Authority)](https://www.androidauthority.com/android-sideloading-changes-timeline-3679204/) ·
  [24-hour wait for unverified sideloads (The Hacker News, March 2026)](https://thehackernews.com/2026/03/google-adds-24-hour-wait-for-unverified.html) ·
  [Sept 30 deadline in four countries (The Hacker News, June 2026)](https://thehackernews.com/2026/06/google-sets-sept-30-deadline-for.html)
- [F-Droid open letter opposing developer verification (2026-02-24)](https://f-droid.org/en/2026/02/24/open-letter-opposing-developer-verification.html) ·
  [F-Droid: existential threat (The New Stack)](https://thenewstack.io/f-droid-says-googles-android-developer-verification-plan-is-an-existential-threat-to-alternative-app-stores/) ·
  [Keep Android Open](https://en.wikipedia.org/wiki/Keep_Android_Open) ·
  [Obtainium](https://github.com/ImranR98/Obtainium)

**Web platform (PWA verdict)**
- [Background Fetch API (MDN)](https://developer.mozilla.org/en-US/docs/Web/API/Background_Fetch_API) —
  limited availability, not Baseline, "experimental technology … should not be used in
  production" ·
  [Background Fetch (Chrome for Developers)](https://developer.chrome.com/blog/background-fetch) ·
  [Background Fetch (web-features explorer)](https://web-platform-dx.github.io/web-features-explorer/features/background-fetch/)
- [MediaRecorder.isTypeSupported (MDN)](https://developer.mozilla.org/en-US/docs/Web/API/MediaRecorder/isTypeSupported_static) ·
  [MP4 container support for MediaRecorder (Chrome Status)](https://chromestatus.com/feature/5163469011943424) ·
  [MediaRecorder.pause (MDN)](https://developer.mozilla.org/en-US/docs/Web/API/MediaRecorder/pause)

**QR generation**
- [zxing/zxing](https://github.com/zxing/zxing) — maintenance mode; changes driven by contributed
  patches, no roadmap
