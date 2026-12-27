# Qmember — Status

## 2026-12-27 — Search by meaning, faces, drafted titles, and comparing models (ADR 0027, app 0.5.0)

**Owner direction:** a first version of ADR 0026's processing on the machine at hand (RTX 3060 Laptop,
6 GB), with models that would also run on an RTX 3050, and a way to compare models and settings in the
app, to see what better hardware is worth.

**The service** (`ai/`, new): a small Python program with ONNX Runtime for search and faces, and Ollama
for titles. Optional, stateless, private addresses only. Models are pinned and all freely licensed.

**Server:** `ai_url` in the config switches the feature on (`ai`, api.md §3.17). A background worker, the
results per model in SQLite (migration 0005), search over the vectors in memory, faces in groups, names as
files (`people/<ULID>/person.json`), drafts with their verdicts, `title_origin` in the sidecar. Everything is
off at first; faces also need each member's own yes.

**App:**
- Search has a second way, "By what is in the picture"; it stops where pictures no longer fit.
- "People": faces in groups, to name. The name goes onto the backs of the memories.
- "Propose a title" where one writes the title.
- "What the server recognises" (from "You and your server"): switches, models, progress.
- "Compare models": the same search, titles, faces and speed, side by side; titles also without the graphics
  card, with other picture sizes, and with the model's name hidden.

**Measured** (ADR 0027 §6): search and faces are as good with the smallest models and hardly need a graphics card.
Titles are four to ten times faster with one, and get better with the model's size: 9B on a card with 8 GB, or Gemma 4 26B
on 6 GB with 15 GB of free ordinary memory.

**Checked:** server tests (new ones for visibility, consent, names, drafts and a service that is off),
the contract test, Jest (473), the service's tests (17); on an Android 16 emulator with 255 public photos:
searching in German and English, naming a person, taking a proposed title, all four comparisons.

**Not checked:** a real phone; a library of tens of thousands (grouping compares every face with every
other on each request).

**First run on the owner's 56 pictures** (ADR 0027 §6): the face models kept a child in one group from birth to
nearly two. Fixed on the way: a face at the edge of two of the detector's quarters counted twice; Ollama kept old
prompts, which made Gemma eight times slower over a long run.

### Next actions

1. **Owner:** compare titles and people on your own pictures. Which title model do you take most often?
2. ADR 0026 step 2: the library on the server. The processing tables are ready for it.
3. Add the CI job for `ai/` (branch `ci/ai-tests`): the GitHub login on the machine may not add workflows yet.

## 2026-12-26 — The Years page zooms: decades, years, seasons, months (app 0.4.3)

**Owner direction:** the overview of the years can be zoomed, with decades, years, seasons or
months as its rows.

- Two fingers, or the switch above, go closer or farther. The time between the fingers stays in view.
- Each step shows the next one inside its rows: a decade its years, a year its months, a season its
  three months, a month its days, a few together. Only stretches with memories have a row.
- What is known less closely is never put into a month it may not belong to: it has a patch or a
  row of its own ("some time").
- New Year parts a winter (owner's decision): its December is a row in one year, January and February
  are a row in the next, both marked ’18/19. So every month lies under its own year. "Winter 1987" on
  the back of a memory still means the winter that starts in 1987.
- The label at the start of a row stands for the whole row. Rows that don't fit scroll.
- All steps share one layout: a row for each stretch, and what is inside it on the same grid, in two
  lines for decades and years. A thin line, broken by the year (or the decade, over years), parts the
  rows. It stays at the top while they scroll, and a tap on it picks the whole year.
- The newest row comes first, also in the year sheet in Memories, like everything else in the app.
  Within a row time goes from left to right.
- No counts of memories any more, also not in Memories, on albums and in the search field (only what one
  has found, chosen or is sharing is counted). The marks
  under the patches are only hints: years in short (’98), and the 1st, 10th, 20th and 30th of a month.
- Closer than decades the colour is the year's, not the decade's: eight hues, always different for the
  next years.
- The rule for which row a memory is in is in `app/src/model/quilt.ts`, with its tests.

**Checked:** Jest (456) and an Android 16 emulator with 164 pictures from 1974 to 2026: pinching both ways,
tapping, sliding, scrolling, "Open", and the year sheet in Memories. **Not checked:** a real phone.

## 2026-12-26 — A photo library of our own (ADR 0026); sharing in and out (app 0.4.0)

**Owner direction:** Qmember replaces Immich and builds the library itself instead of putting
Immich behind it. A member's library is private, it gets its own tab, and the app may ask for all
photos when somebody turns it on. ADR 0026 has the plan in six steps; this is the first.

**Sharing in:** Qmember is in Android's share menu for photos, videos, sounds, documents and
text. One tap puts them into the memories, an album or a new album, and one is back in the other
app. It works without the server: the queue waits, and a new album is made with the first
upload.

**Sharing out:** the share button on a memory and on a selection. "As a photo" for chats, "As a
file" for the unchanged original with its date and place. The bytes are checked against the
SHA-256 before they leave.

**Server:** `POST /api/v1/groups` takes an `id` from the app and can be repeated (feature
`album_ids`).

**App:** the list also refreshes when one comes back to the app.

**After the review (0.4.3):**
- a share is no longer lost, nor last time's share shown instead, when Android had ended the process
  but kept the task (`SharedIntents.kt`);
- the share screen says so when files are left out (more than 100 at once, or not readable);
- nobody can leave it while the files go into the queue;
- copying stops when the phone gets full;
- repeating the creation of an album also repairs its index row.

**Checked:**
- server tests, the contract test (17, one new), Jest (427), the upload module's JVM tests (36, 12
  of them new), the permission ceiling on the merged manifest;
- on an Android 16 emulator: sharing from Google Photos (one, and two photos with a video) and
  shared text into a stopped app; a new album while the server was off, which appeared with its
  photo once the server was back; the photos arrived byte for byte, GPS position included;
  cancelling leaves no copy; a share that names one of Qmember's own files is refused; a photo
  goes out unchanged, as a photo and as a file;
- on the same emulator with 0.4.3: shares into a running app, a stopped one, and one whose process had
  been ended, whether it was first opened from the launcher or by another share.

**Not checked:** a real phone; WhatsApp, in either direction; other galleries (they may hand over
photos without their position); files of several gigabytes; Android 10 to 15.

### Next actions

1. **Owner:** on a phone, share from the gallery and from WhatsApp into Qmember, and share a photo
   to WhatsApp both ways. Does "As a file" arrive as a document with its date?
2. ADR 0026 step 2: the library on the server, and the list by cursor.
3. Decide on the face model (ADR 0026 §9) before step 5.

## 2026-12-25 — The icon; "Memories"; only years with memories

**Owner direction:** one icon for the app and every web page, chosen from two rounds of drafts: a
printed photo, a little tilted, that is a QR code with the family (father, mother, daughter) as its
three corners. The "Library" section is called "Memories". The Years page shows only periods that
have memories.

**Icon:**
- The sources are the SVGs in `app/assets/icon/`. `scripts/render-icons.sh` renders the PNGs and
  copies the web icons to the server's static files.
- `small.svg` is drawn separately for 16 to 72 px, with few large squares: at browser-tab size the
  full pattern is only noise.
- App: launcher icon with adaptive and one-colour (themed) layers, the same for Qmember Dev. The
  upload notification has a white version of its own. The start screen has the app's background
  colour instead of Expo's placeholder picture.
- Web: browser-tab and home-screen icons on all pages of both planes; the picture itself on the
  viewer's start page, in the admin header and on the invite page.

**App 0.3.0:**
- "Memories" in the tab bar, the heading and the sentences. The code keeps the name `library`.
- Years draws a row only for a decade that has memories; "No date" appears only when something is
  undated. An empty year inside a decade that is shown keeps its place.

**Not checked:** a real phone; the start screen on Android 10 and 11.

## 2026-12-24 — The Quilt design in the app; editing, posters, shelf albums, labels (ADR 0025)

**Owner direction:** after three rounds of clickable mocks the owner chose the design and asked
for all of it to be built. The owner's answers are recorded in ADR 0025. They decide
OPEN-QUESTIONS #21 (a printed album code shows the album as it is today).

**Server:**
- `PATCH /api/v1/memories/{id}`: everyone who can see a memory may write on its back.
- Posters and thumbnails for photos and videos, without metadata, made in the background.
- Albums that stand for real ones on the shelf (`shelf`), shared like every album.
- The public album page `/g/{slug}`.
- Labels: the server draws each one as an SVG in millimetres, styled within fixed limits. The
  sheet in progress is kept per member; prints are recorded with a note in the ledger.
- `print_gate` in the config, on by default: nothing is printed before the offsite backup exists
  (M3). A test server sets it to `"off"`.

**App 0.2.0:** every screen is new.
- Library, search, years, albums, QR codes; a card per memory that turns over, handwritten and
  edited on its back; hold and drag to choose a range, two fingers for the size of the pictures.
- The sheet of labels, the label editor, printing through Android's print dialog.
- Many photos at once from the system picker, straight into an album.
- New: `react-native-svg`, `react-native-gesture-handler`, `expo-font`, three OFL fonts. No new
  permission.

**Simplified against the design:**
- Pictures of the phone are chosen in Android's own picker, not in a grid of the app's (that would
  need a media permission the ceiling forbids).
- No "send a link" and no bin in the app: share links are M2, and removing stays on the admin page.
- Documents show a plain page with "Open it", not their own first page.
- The app has no copy of the archive on the phone yet: without the server it starts empty.
- Recording needs the screen to stay on.

**Checked:** see the pull request.

### Next actions

1. **Owner:** try it on a phone against the test server, print one sheet on real paper, and write down
   what to change.
2. A web copy of photos without location data before the viewer is public (OPEN-QUESTIONS #29).
3. An offline copy of the list and thumbnails in the app.

## 2026-12-21 — Photos and documents (ADR 0024); a UX study

**Owner direction (2026-12-21):** memories may be audio, video, photos **or other documents**.
That decides OPEN-QUESTIONS #22, against its recommendation (a). ADR 0024 records it.

**Branch `m1b/media-kinds`:**
- **Docs first.** ADR 0024; `sidecar-schema.md` §1.2 gets the photo and document rows;
  `api.md` §2.5, §3.4, §3.6, §3.7 and §4.5 change; OPEN-QUESTIONS #22 is decided and #29
  (location data in photos before the viewer is public) is new.
- **Server.**
  - The type gate checks the file's signature before ffprobe. That covers PDF, OpenDocument
    and Office Open XML (by their ZIP entries), HEIC and AVIF (by the `ftyp` brand, which
    ffprobe would report as MP4), and plain UTF-8 text. ffprobe confirms JPEG, PNG, WebP and
    GIF.
  - New kinds `image` and `document`. Each type is inline (JPEG, PNG, WebP, GIF, AVIF, PDF,
    text) or download-only (HEIC, office files).
  - The viewer page shows an `<img>`, an "Open the document" link, or the format's name and
    the download.
  - `/health` lists `images` and `documents`.
- **App.**
  - "Take a photo" uses the camera app and saves to Pictures/Qmember. "Choose a photo" uses
    the Photo Picker. "Choose a document" uses the Storage Access Framework. All three appear
    only when the server lists the features.
  - The player shows photos with `Image`, opens documents in the browser, and offers the
    download for the rest. The library labels each memory video, audio, photo or document.
  - No new permission and no new dependency.
- **Checked:**
  - server tests with real ffmpeg, including signature tests and an import of every image
    format; a mutation check showed the import test fails when the signature check is off;
  - `go vet`;
  - Jest (346 tests), `tsc`, the dependency allowlist;
  - the contract test, now 12 tests. The new one uploads a JPEG and a PDF through the API
    and fetches them from the viewer, and `qmember verify` passes on the result.
  - the upload module's JVM tests (23, none new) after the Kotlin changes;
  - a dev APK from this branch: `check:permissions` passes on the merged manifest, and
    `apksigner` shows the dev key.
- **Not checked:** the new pickers and "Take a photo" on a real phone (no unit test reaches
  the intent code); HEIC and AVIF from a real phone (only synthetic `ftyp` boxes); whether the
  Photo Picker really strips location data (OPEN-QUESTIONS #29); `staticcheck` and
  `govulncheck` (not installed on this box; CI runs them).

**UX study** (not in the repo): five independent design directions (Claude Sonnet 5.5,
Opus 5.5, Fable 5.2, Sonnet 5.6 and Opus 5.6) answer the same ten stories as clickable phone
mocks with a design language each. They live in the owner's artifact folder
(`qmember-ux-studie`), with a gallery to compare them story by story. The brief deliberately
freed them from the current UI and flows.

### Next actions

1. **Owner:** try photos and documents on a phone against the dev server, and look through
   the UX study; pick a direction (or parts of several) for the real frontend.
2. M1b step 4: thumbnails (now for photos and PDFs too), editing title, note and date,
   sorting and grouping.
3. Before M3: OPEN-QUESTIONS #29, a web copy of each photo without location data.

## 2026-12-14 — M1b steps 1–3: native uploads, members and invites, shared albums

Built on a Windows machine (WSL for the server, an Android 16 emulator for the app).
**Family members can be invited now**: per-member visibility is on every `/api/v1` route.

**Owner decisions (2026-12-13):**
- OQ #28: plain HTTP to host names only for the private suffixes `.local`, `.lan`,
  `.home.arpa`, `.internal` and `.netbird.cloud`; any other name needs HTTPS.
- OQ #27: `golang.org/x/exp` accepted.
- `WAKE_LOCK` and `RECEIVE_BOOT_COMPLETED` added to the app's permission ceiling.
- Testing: functionality against the API; the emulator only for layout and screenshots
  (`docs/DEVELOPMENT.md`, "How to test").

**Merged:**
- PR #4, server: members and invites (`qmi_` tokens, `/invite/<token>` landing page with the
  app link and a QR code on the admin page, `qmember admin invite|members`), per-member
  visibility, `/me`, `/members`, the album API on `/api/v1/groups`, `also_uploaded_by`.
- PR #5, app step 1: the native upload module (Kotlin, own tus client, user-initiated job on
  Android 14+, WorkManager below), recording (camera app for video, expo-audio for audio), the
  upload screens.
- This PR, app steps 2–3: invite links (`qmember-dev://join`, the Join screen, pasting the
  landing page's address), the private-host rule in the app and again in the upload module,
  the member's name, and albums: create, rename, share, add your own uploads, take out.

**Checked on the emulator:** record, upload and play; a 151 MB upload that survived the network
going away and a SIGKILL of the process; joining from the invite page in Chrome; a used invite
refused; a member sees only their own uploads and the albums shared with them; the same file
from two members.

**Not checked:** the WorkManager path (Android 10–13); a real phone.

### Next actions

1. **Owner:** install the dev APK from this PR's CI run (or the next `main` build), run the
   server on the home machine (`server/README.md`), set `admin_base_url` to its NetBird or
   LAN address, and invite one family member with `qmember admin invite <handle>`.
2. **An API test client** (`docs/DEVELOPMENT.md`): a CLI that does what the app does against
   a dev server, so scenarios run as scripts.
3. **CI:** run the upload module's JVM tests in `app-build.yml`, after the Gradle build, as
   a step with `working-directory: app/android` running
   `./gradlew --no-daemon :qmember-upload:testDebugUnitTest`. It isn't in yet because the
   GitHub login on the Windows machine lacks the `workflow` scope needed to push workflow
   files (`gh auth refresh -s workflow` adds it).
4. **M1b step 4:** thumbnails, editing title, note and date, and sorting and grouping the
   library.

## 2026-12-13 (night) — Owner direction: family testing first; development moves to another machine

The owner wants to try uploading, organising, browsing and viewing in the app with the family
soon, on the LAN or NetBird, without HTTPS and before any domain exists. Permanent URLs and
printing can wait. Four answers, recorded in **ADR 0023 (accepted)**:

| Question | Answer |
|---|---|
| How does a new phone get access? | An **invite link** (a QR code on the admin page) that sets up the app, plus a per-phone token as built. Not key pairs. |
| What do family members see? | **Their own uploads plus albums shared with them.** The owner sees everything. |
| First upload path | The **native background uploader** (ADR 0021), not a temporary foreground upload. |
| Where does development continue? | **On another machine**, after this planning step is merged. |

Also from the owner's own suggestion: plain HTTP only to `localhost` and to private or
overlay IP addresses (LAN ranges, NetBird's `100.64.0.0/10`). Still open: whether host names
may use plain HTTP too (**OPEN-QUESTIONS #28**). That covers a NetBird DNS name, a `.lan`
name or a `.local` name.

**Docs:**
- **ADR 0023:** members, invite links, visibility, albums (as groups), the same file from two
  members, the cleartext rule, the order of work.
- New open question **#28**: plain HTTP to host names.
- Amendment notes in ADRs 0007, 0015 and 0021.
- OPEN-QUESTIONS #12 decided.
- New ROADMAP phase **M1b, family testing**, between M1 and M2. It takes albums and editing
  from M2 and adds acceptance criteria.
- api.md reserves the M1b paths.
- New `docs/DEVELOPMENT.md`: setting up a machine and moving the work between machines.

This entry reaches `main` together with slice 2 (PR #3). Nothing of M1b is built yet. Until
M1b step 3 (albums and visibility) is merged, every paired phone acts as the owner, so **don't
invite family members before then**.

### Next actions (on the new machine)

1. **Set it up** with `docs/DEVELOPMENT.md`. Copy the dev keystore over an encrypted channel.
   Test on a phone with wireless debugging, or on an emulator.
2. **M1b step 1:** the native background upload module (Kotlin, tus, user-initiated job or
   WorkManager) and recording.
   - Its pull request adds `WAKE_LOCK` and `RECEIVE_BOOT_COMPLETED` to the permission ceiling;
     the owner approves them by merging it.
   - First, run M1's "real thing": record on the phone, upload, play in a browser.
3. **M1b steps 2–4:**
   - members and invites;
   - albums and visibility;
   - browsing polish: thumbnails, editing title, note and date.

   Each step is one branch, with `api.md` changes first.
4. **Owner, not blocking:**
   - OPEN-QUESTIONS #28 (plain HTTP to host names). It is needed before M1b step 2.
   - OPEN-QUESTIONS #27 (`golang.org/x/exp`).
   - The ADR 0007 cookie amendment.
   - ADR 0022 review.
   - Dependabot PR #2: the same `actions/checkout` pin the other workflows use.
   - Four medium npm alerts in test and build tooling (`glob`, `minimatch`); none of it ships
     in the APK.
   - Deleting the local pre-rewrite history backup on the first dev box.

The known gaps of the slice-2 entry below still apply.

---

## 2026-12-13 (evening) — Public repository and CI; M1 slice 2: pairing, uploads, the list, verify

**Public repository** `V1ct0reo/qmember`, created on the owner's go (ENGINEERING §4):
- secret scanning and push protection on;
- `main` protected: linear history, no force pushes, admins included, required checks
  `secret-scan`, `server`, `app` and, since its first green run on this slice's PR, `contract`;
- Dependabot for Actions and Go monthly, npm security updates only.

PR #1 (slice 1) is merged. Its CI run was the first on GitHub. It found that `go 1.27`
resolved to a toolchain with standard-library vulnerabilities, so `go.mod` now pins
`toolchain go1.27.5`. `app-build` makes the installable dev APK (ADR 0021 build types, signed
with the project's dev key) for every pull request that touches `app/`.

**M1 slice 2** is on branch `m1/api` (PR #3). It was built by a workflow: auth, uploads,
contract test, then an independent review and a fix round.

| Area | What exists | Verified |
|---|---|---|
| Auth (ADR 0007, 0015) | Admin password (Argon2id) via `qmember admin set-password`; `/admin/` page with session cookie, CSRF tokens and login rate limit; pairing code (page or `qmember admin pairing-code`); `POST /api/v1/devices/pair`; `qmd_` device tokens stored as SHA-256; revoke | Uniform 401 for every bad code, single use under concurrency, revoked tokens refused, cookies ignored by the API; 11 mutation checks |
| Uploads (ADR 0008) | tus 1.0.0 at `/api/v1/uploads` (tusd v2.10.4 as a library): creation and termination; per-device ownership; 7-day expiry; free-space guard at creation | Ownership on HEAD/PATCH/DELETE/finalise; a foreign storage path is never touched |
| Finalise, list (api.md §3.4–3.5) | Idempotent by SHA-256 (index first, then the sidecars); finishes when the client has gone; undoes a failed ingest so the upload is kept; `GET /api/v1/memories` | The review's blocker (a dropped connection could create a duplicate memory) reproduced, fixed, and tested |
| `qmember verify` | Read-only scrub: hashes, missing originals, interrupted ingests, unreadable sidecars, absolute paths, duplicate SHA-256 | Opens no database, writes nothing |
| Contract test | `scripts/contract-test.sh`, CI job `contract`: the app's real API client against a real server: pair, upload in two parts with resume, finalise and retry, list, ranged playback, error shape | 11 tests pass, locally and in three time zones |
| Viewer | Non-GET on an unclean path now gets 404/405, not a 307 (slice 1's known gap) | Test |

All of the above ran here as well as in the workflow: `gofmt`, `go vet`, `staticcheck`,
`govulncheck`, every server test with real ffmpeg, the static build, the contract test,
and on the app side `tsc`, 239 Jest tests and both ADR 0021 checks.

**Docs aligned with the code:**
- api.md: finalise's rare failure cases, the tus JSON errors and `details.declared`.
- ADR 0007: amended for the admin cookie (`SameSite=Strict`; `Secure` only over TLS). Still
  needs the owner's confirmation.
- ROADMAP: M1 progress.
- ENGINEERING §2: the contract job.
- New open question **#27**: `golang.org/x/exp`.

**Known gaps:**
- If the database fails to open for *any* reason, `reindex` and startup set it aside, and the
  admin password and paired devices go with it. That includes a transient error. Older code;
  `reindex` now warns. Fix: set it aside only for a newer schema or real corruption.
- `verify` does not cross-check the index ("0 dangling rows" in the drill, M4).
- The remove/restore action on the admin page is not built yet, so the second half of the
  split-plane test is still open.
- Two intermediate commits fail one `cmd/qmember` assertion: "server: tus uploads, finalise
  and the memory list on the admin plane" and "server: qmember verify, the read-only archive
  scrub". The first changes the health features, and the test catches up in "server:
  end-to-end test of the app's upload path". This only matters for bisecting.
- Nothing has run on a phone or emulator yet.

### Next actions

1. **Owner:**
   - #27 (`x/exp`).
   - Confirm the ADR 0007 cookie amendment.
   - `WAKE_LOCK` and `RECEIVE_BOOT_COMPLETED` for the native upload module.
   - Review ADR 0022.
2. **App (needs a phone or emulator):** the native upload module (tus, user-initiated job /
   WorkManager), recording, and the first end-to-end run on the owner's phone with the dev
   APK. That is ROADMAP M1's "real thing".
3. **Server:**
   - The admin page's remove/restore action, which completes the split-plane test.
   - The `verify` index cross-check.
   - The narrower set-aside rule.

---

## 2026-12-13 (later) — M1 slice 1: server foundations and app scaffold

First product code, on branch `m1/foundations`, cut from `main` after the planning merge. It
was built by a small agent workflow:
1. The contract came first: `api.md` drafted and the sidecar schema frozen as v1.
2. The server and app tracks were built in parallel worktrees.
3. Each track got an independent review, and a fix round addressed the findings, including one
   blocker: full slugs in the viewer access log.
4. Everything was re-verified on the merged branch.

| Area | What exists | Verified |
|---|---|---|
| Server (`server/`, Go 1.27, `CGO_ENABLED=0`) | Slug mint/validate/normalise (ADR 0003 vectors verbatim); data root + `config.toml` + atomic writes + free-space guard; v1 sidecars; ingest core with ffprobe type gate and ADR 0005 fsync order; SQLite index + `INDEX.csv` + `reindex`; `serve --plane=viewer\|admin\|all` and `--viewer-only`; `/`, `/c`, `/m/{slug}` page + `/media` + `/original` with range requests, CSP and link state read per request; admin `/api/v1/health`, fail-closed bind; `qmember import` for development | `gofmt`, `go vet`, `staticcheck`, `govulncheck`, all tests with real ffmpeg, static build. Fsync order, redaction, link state and routing tests were each shown to fail on a deliberate regression. End-to-end smoke on the dev box: import → page → ranged media → identical bytes; no slug in the log, no absolute path in the data root. |
| App (`app/`, Expo SDK 58, RN 0.88, TypeScript) | Server, Pair, Library, Player screens; Record placeholder; typed API client; token in `expo-secure-store`; cleartext only to the configured dev host; `qmember-upload` module skeleton (TS interface, Kotlin stubs); permission-ceiling and dependency-allowlist checks; no telemetry | `tsc`, 224 Jest tests, `check:permissions`, `check:dependencies`. Nothing has run on a device yet, and no Gradle build has been done. |
| CI | `server.yml`, `app.yml` next to `secret-scan.yml`; actions pinned by commit SHA | Never run on GitHub (no repository yet). |

**Docs aligned with the code:** api.md (dev command, features, viewer methods, inline
playability, log redaction); ADR 0021 amendment (INTERNET and ACCESS_NETWORK_STATE in the
ceiling; native-module permissions and the camera library decided with the module); ADR 0022
(data root via `--data` only); 03-key-flows defers to api.md for M1; ENGINEERING CI and test
policy for Expo; ROADMAP M1 progress, with re-minting on date correction moved to M2;
`.gitleaks.toml` gained a rule for device tokens. New open question **#26** covers the
permanent names: the repository, the Go module path and the Android application ID.

### Next actions

1. **Owner:** go-ahead to create the public GitHub repository (ENGINEERING §4 checklist), #26
   names, ADR 0022 review.
2. **M1 slice 2, server:** pairing (ADR 0015) with the admin session page, tus uploads +
   finalise on the existing ingest core, the memory list, `qmember verify`.
3. **M1 slice 2, app (needs an emulator or phone):** the first Gradle debug build, the native
   upload module (tus, user-initiated job / WorkManager), recording, and the merged-manifest
   permission check in CI. The emulator is planned on another machine via T3 Connect.

---

## 2026-12-13 — App stack accepted; history rewritten for the public push

| Item | Result | Where |
|---|---|---|
| #25 App stack | **Accepted:** React Native + Expo with offline-signed OTA from the Qmember server | ADR 0021 **accepted**; OPEN-QUESTIONS #25 |
| History rewrite | **Done once, before any push.** Every commit on `main` and `plan/review-round-1` now carries the GitHub noreply address; home-directory paths replaced throughout; tip tree unchanged. Verified on a fresh clone: only noreply identities, no personal strings, gitleaks clean. Repo-local `user.email` set to the noreply address. All commit SHAs changed. | ENGINEERING.md §4 |

**Merged into `main` locally** at the owner's request (2026-12-13), not through a PR: there is
no GitHub repository yet. It was a fast-forward, so the commit IDs above stay valid. The API
contract and the sidecar freeze move to the first M1 branch, ahead of any ingest code.

No open question gates M1 code any more. Of 22 ADRs, 3 are accepted (0003, 0004 and 0021),
0013 is superseded and 18 are proposed.

### Next actions

1. Owner review of ADR 0022 (portability), not blocking. #23 and #24 can wait until M3.
2. First M1 branch: `docs/architecture/api.md` and the sidecar freeze first, then server
   foundations and the app scaffold (ROADMAP M1). Go 1.27.5 and JDK 17 are installed in the
   user's home on the dev box (no sudo needed).
3. On the owner's go: create the public GitHub repo with push protection and branch
   protection, and push `main` and the implementation branch by name.
4. An Android emulator for app testing runs on another machine on the private network once
   T3 can link to it (T3 Connect).

---

## 2026-12-12 — First owner decisions; dev-first plan; repo ready to go public

The owner answered the four questions that gated code and set the direction for hosting and
process (`docs/FEEDBACK.md`). All of it is on `plan/review-round-1`.

### Decisions recorded

| Question | Decision | Where |
|---|---|---|
| #13 Server language | Server and app are **independent stacks**. Go for the server. The app must be **updatable without reinstalling**, securely. | ADR 0004 **accepted**; new **ADR 0021** |
| #4 Repo visibility | **Public**, once secret protection is actually in place | ENGINEERING.md §4 checklist |
| #18 License | **Apache-2.0** | `LICENSE` |
| #19 Slug | **Readable date + generated identifier** → `20261212-7Q2M9XHP4RT0M` | ADR 0003 **rewritten, accepted** |

### What changed in the plan

| Change | Where |
|---|---|
| **Slug** = `YYYYMMDD-` + 12 random Crockford base32 chars (60 bits) + Luhn-mod-32 check. The date is the memory's recorded date (`00` for unknown month/day) and can be corrected until first print. Measured: with a domain up to 14 chars it fits the smallest QR (18.5 mm), *smaller* than the old 27-char slug. Guessing it takes millions of years at 1000 tries/s, even knowing the date. New checksum vectors; share tokens become 24 random chars, no date. | ADR 0003, 0007, 0020, sidecar-schema, 01/03 docs |
| **App: React Native + Expo** with **offline-signed OTA updates served by the Qmember server** (no Expo cloud; the server never holds the signing key). A local Kotlin module does picking and resumable multi-GB uploads (user-initiated data transfer jobs on Android 14+). An in-app APK updater handles native changes. Permission ceiling enforced in CI. | **New ADR 0021** (supersedes 0013's stack), research in `docs/research/android-ota-updates.md` |
| **Portability first.** Dev runs from source on this Ubuntu box (`go run … --plane=all`, ports 8780/8781, NetBird). The NAS comes later. The data root is the unit of portability, with no absolute paths inside. The server assumes only POSIX files, and redundancy comes from the host. A container becomes the NAS wrapper. Planned `export`/`import`. Free-space guard. | **New ADR 0022**; amendment notes on ADRs 0009, 0010, 0018 and 02-containers |
| **Roadmap re-sequenced:** M1 = server from source + an app that connects to it. M2 = features on the dev box (groups, QR, print sheets, share links, signed OTA). M3 = permanent home (NAS, domain, releases, backups, first real print). M4 = drills. Questions are gated per milestone. | ROADMAP.md |
| Open questions: #4/#13/#18/#19 marked decided, #10 superseded, #7/#9 re-scoped to the NAS, #14 updated (50 devices, enforcement dates). **New: #23 NAS, #24 NetBird vs Tailscale, #25 confirm the app stack.** | OPEN-QUESTIONS.md |
| **Public-repo safety in place:** Apache-2.0 `LICENSE`; `.gitleaks.toml`; fail-closed pre-commit hook (installed, verified to block a staged keystore); CI secret scan over full history, pinned by digest; `.gitignore` for keys/env/dev data. Full-history scan: no leaks. Home-dir paths scrubbed from two exploration files. | ENGINEERING.md §4, `.github/workflows/secret-scan.yml`, `scripts/` |
| **Branch cleanup:** the three `docs/*-exploration` branches deleted (their content was byte-identical to `explorations/` here; their T3 worktrees removed). `master` renamed to `main`. | git |

The 2026-10-31 entry below says "no commit has been made yet". That was out of date: the
review round was committed as `bf76938` and `ee83f4c` (SHAs after the 2026-12-13 history rewrite).

### Next actions

1. **Owner review:** ADR 0021 (app stack) → answer **#25**; ADR 0022 (portability). #23 and #24
   can wait until M3.
2. **Owner decision before the first push:** rewrite the never-pushed history to replace the
   personal author e-mail (9 commits) and old home-dir paths (ENGINEERING.md §4)? Then create
   the GitHub repo with push protection and branch protection on.
3. Finish M0 on this branch: freeze sidecar schema v1 with the new slug; draft
   `docs/architecture/api.md` (the M1 endpoints).
4. **One PR `plan/review-round-1` → `main`** with everything above. Implementation branches
   start from `main`.
5. M1 setup on the dev box: install the Go toolchain and a JDK (both missing). Node 24,
   Docker, ffmpeg 6.1 and an Android SDK are present.

---

## 2026-10-31 — Review round folded into the plan

Three independent explorations of the same brief (Opus 5.5, DeepSeek V4.1 Flash, GLM-5.3
Flash) assessed the project state, portability/link longevity and a mobile UX, each with a
clickable prototype. Outputs and an interactive comparison live in `explorations/`
(`explorations/compare/index.html`). The strongest findings, plus the owner's direction on
printed codes and sharing (recorded in `docs/FEEDBACK.md`), are now in the plan on branch
`plan/review-round-1`. **Still no product code; all ADRs remain `proposed`.**

### What changed in the plan

| Change | Where |
|---|---|
| **The slug is the identity of a printed code; the domain is its best-known address.** QR codes keep a real browser link; any Qmember server resolves any printed slug; the owner's app resolves scanned codes by slug even if the domain is gone; `/c` typed-code route and a defined `/` page; every printed host is a permanent commitment | **New ADR 0020**; amendments to ADRs 0002, 0003 |
| **Share links** separate from printed codes: own token `/s/<token>`, revocable, optional expiry, any configured share host, same link-state middleware, not durable | ADR 0020 §5, ADR 0007 |
| Viewer and admin run as **two systemd units**, so an admin/Tailscale failure can't take printed codes down (it could before); the viewer unit doubles as `serve --viewer-only` for resurrection; link state read from the sidecar per request | ADR 0009, 0010, 02-containers, 01-context |
| **Source travels with the data**: vendored source tarball in every release, built offline in CI | ADR 0011 |
| **Print ledger** (`labels/*/label.json`: exact encoded URL, host, manifest, placement) + `check-printed` replaces the label-sheet PDF that had no mechanism; print gated on verified offsite backup; printed groups sealed | ADR 0014, sidecar-schema §3, PRINT-CHECKLIST |
| Slug checksum specified (Luhn mod 32, test vectors); valid example slug; **QR density re-measured**: domain length is a label-size cost (≤ 9 chars → v3, ≤ 29 → v4, ≈2 mm more), not a limit; slugs explicitly opaque | ADR 0003 |
| Sidecar schema v1 (before freeze): approximate dates + `date_label`, `people`, `place`, owner-only `source`/`owner_note`, a visibility rule, group `description`/`order`/`sealed_at`, `qmember/label/v1` | sidecar-schema.md |
| App gains a decode-only "Scan a printed code" (ZXing core, no Play Services); pairing stays typed | ADR 0015, 0014, ROADMAP M3 |
| Plain-leg rsync now really excludes `db/` (the "no DB on this leg" promise was false as written); readability without Linux raised | ADR 0011, OQ #6(d) |
| New runbook for "found the source/disk after a long outage" | `docs/ops/RESURRECTION.md` |
| Drill gains: successor proves registrar access (TXT record); resurrection path walked from the plain disk | ROADMAP M4 |
| New open questions **#18 license, #19 slug semantics, #20 printing before the permanent domain, #21 default print unit + sealed vs frozen, #22 entry types beyond AV**; #1, #6, #8 updated | OPEN-QUESTIONS.md |
| Tidy-ups: README review link fixed; ADR 0018 title no longer reads as owner-decided; README/ROADMAP M1 gate harmonised; `.pyc` untracked + `.gitignore` | various |

### Next actions (supersede items 1 and 6 below where they overlap)

1. **Owner decisions, smallest set that unblocks code:** OQ #13 (Go), #4 (visibility) +
   #18 (license), #19 (slug opaque). Then #1 (domain) before any real print; #20/#21 before
   the first print run; #7/#2 before provisioning; #17 before real memories.
2. Review this branch's diff; merge when content is accepted (no commit has been made yet).
3. Write `docs/ops/MIGRATION.md` and `docs/ops/DRILL-LOG.md` (unchanged M0 items).
4. Begin M1 with the process split, `/c`, checksum vectors and the cold-start test included
   from the first commit.

---

## 2026-08-18 — Kickoff

The kickoff phase is complete: the project has a brief, a researched architecture at three
granularities, 19 recorded ADRs, a post-review pass that revised several of them, and an
explicit list of decisions still waiting on the owner. **No code exists yet.** This entry
records what was produced today and what happens next.

### What was produced today (2026-08-18)

Project-facing documentation, written against the settled (as-*proposed*) architecture:

| Artifact | Path |
|---|---|
| Top-level README: what Qmember is, architecture summary, proposed repo layout, doc map | [`README.md`](README.md) |
| Phased roadmap, M0–M4 plus the archive's ongoing survival criteria | [`docs/ROADMAP.md`](docs/ROADMAP.md) |
| Engineering practices: branch strategy, CI, coverage policy, release/update process, versioning, migration policy | [`docs/ENGINEERING.md`](docs/ENGINEERING.md) |
| This status log | [`STATUS.md`](STATUS.md) |

These sit on top of the pre-existing kickoff documentation (brief, architecture, ADRs, ops
runbooks, research, reviews) — see `README.md`'s documentation map for the full set.

### Where things stand

- Architecture: drafted and internally reviewed (durability/ops, security/privacy,
  simplicity/maintainability passes all folded into the ADRs). All 19 ADRs are recorded as
  `proposed`, several explicitly `proposed (owner sign-off requested)` — none are `accepted`
  yet.
- Code: none. `server/`, `android/`, `deploy/`, `.github/workflows/` described in `README.md`
  do not exist on disk yet — they're the target layout for M1 onward (`docs/ROADMAP.md`).
- Repository: local git repo only, default branch `master`, no remote configured, no GitHub
  repo created yet.

### Next actions

Ranked — the first two are explicitly the highest-leverage items per the architecture itself:

1. **Answer `docs/OPEN-QUESTIONS.md`.** All 17 questions, owner decisions required. Three of
   them are named in the ADRs as blocking the very first steps of implementation (Go vs.
   Kotlin-everywhere on the server — OQ #13, "the first commit's decision"; repo visibility —
   OQ #4, "decide before the first push"; the second disk — OQ #7, "the first thing done to
   the box"). Nothing in M1 of `docs/ROADMAP.md` should start before at least these three are
   answered.
2. **Create the GitHub repository**, once OQ #4 (visibility) and OQ #13 (Go) are answered.
   Set the default branch to `main` (rename from the current local `master` — tracked as a
   tidy-up in `docs/ENGINEERING.md` §1) and apply the repo settings checklist in
   `docs/ENGINEERING.md` §4 (branch protection, gitleaks + push protection, `govulncheck`)
   before the first push if the repo will be public.
3. **Register the domain** (OQ #1) or set a firm target date — this gates the first real
   printed QR code (`docs/ROADMAP.md` M2b) but not earlier engineering work, which is tested
   against `example.invalid` throughout.
4. **Buy the second disk** for the box (OQ #7) and confirm the static-IPv4/CGNAT situation
   (OQ #2) — both are provisioning-time decisions, cheaper to get right before the box is
   set up than after.
5. **Name the second person** (OQ #17) and start the sealed-envelope plan (ADR 0019). The
   architecture is explicit that the project's 20-year durability claim "is dishonest until
   this has an answer" — track it, don't let it slide because it isn't a code task.
6. **Write `docs/ops/MIGRATION.md`** — content is already fully specified in
   `docs/architecture/03-key-flows.md` §(e); this is a transcription task, not new design, and
   is called out as an M0 deliverable in `docs/ROADMAP.md`.
7. **Create `docs/ops/DRILL-LOG.md`** as an empty log with headers, ready for the first annual
   drill entry (M4 in `docs/ROADMAP.md`).
8. **Begin M1** (`docs/ROADMAP.md`) — the walking skeleton (upload → store → share link →
   playback) — once items 1–2 above are settled.

### Known documentation tidy-ups (non-blocking)

- `docs/review/durability-ops-review.md` lives in a singular `review/` directory while
  `docs/reviews/security-privacy-review.md` and
  `docs/reviews/simplicity-maintainability-review.md` live in a plural `reviews/` directory.
  Both are linked correctly from `README.md` as they exist today; consider normalizing to one
  directory name during M0/M1 cleanup.

---

## Kickoff review site (added 2026-08-18, post-workflow)

A local review site serves all kickoff docs for annotation and lets the owner answer
`docs/OPEN-QUESTIONS.md` inline:

- **Run:** `python3 site/server.py 8791` (stdlib only; binds 0.0.0.0)
- **Owner input is persisted to** `docs/FEEDBACK.json` (source of truth) and
  `docs/FEEDBACK.md` (generated, human-readable).
- **For the next working session:** read `docs/FEEDBACK.md` first — it contains the
  owner's answers to the open questions, inline annotations on every kickoff document,
  and general notes. Treat it as the owner's decisions; update ADR statuses accordingly.

The `docs/review/` vs `docs/reviews/` tidy-up mentioned above is done (all three
reviews now live in `docs/reviews/`).
