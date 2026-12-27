# Qmember — Roadmap

**Status:** proposed, 2026-08-18; revised 2026-10-31 after the review round (ADR 0020 —
slug as identity, `/c`, share links; viewer/admin process split; print ledger; source in
every release; `RESURRECTION.md`); **re-sequenced 2026-12-12** after the owner's first
decisions: a development state comes first (server from source on the existing Ubuntu box,
an Android app connecting to it), and everything production-shaped moves to the milestone
where the archive gets its permanent home (ADR 0022); **re-sequenced again 2026-12-13** on the
owner's direction: family members try uploading, organising and browsing in the app (M1b)
before anything is printed (ADR 0023). Phases are ordered by dependency, not
by calendar month. A solo maintainer should read each phase's acceptance criteria as a
literal go/no-go gate before starting the next.

This roadmap does not restate the architecture. Every acceptance criterion below points at the
document that actually specifies it (`docs/architecture/03-key-flows.md`, ADRs, or
`docs/OPEN-QUESTIONS.md`) — treat this file as the sequencing layer on top of settled decisions,
not a second copy of them.

| Phase | Where it runs | What it proves |
|---|---|---|
| M0 Decide | — | The decisions code depends on are written down |
| **M1 Dev skeleton** | Ubuntu dev box, from source | Upload from the app → stored → plays in any browser on the LAN/overlay |
| M1b Family testing | Ubuntu dev box, from source | Family members invited by link upload, organise into shared albums, browse and play: the app's user experience |
| M2 Features in dev | Ubuntu dev box, from source | Groups, QR codes, print sheets, share links, scanner, signed OTA updates |
| M3 Permanent home | NAS (OQ #23) | Production wrapper, domain + public viewer, releases, backups, **first real print** |
| M4 Drills | NAS + scratch box | Every durability claim measured once |

---

## M0 — Settle the open questions

**Goal:** every decision `docs/OPEN-QUESTIONS.md` says blocks *the next milestone* has an
answer. Since 2026-12-12 the questions are gated per milestone instead of all up front: the
owner wants a running dev state first, and most questions (domain, NAS, backups, successor)
only gate the production milestone.

**Done 2026-12-12:** #4 public repo, #13 Go server with an independent app stack, #18
Apache-2.0, #19 date + random slug (ADR 0003 accepted, ADR 0004 accepted). #10 superseded.
Repo safety measures in place (ENGINEERING.md §4). Branches cleaned up; `master` → `main`.

**Acceptance criteria (gate for M1):**
- [x] OQ #13 and #19 answered: the first server commit's language and the slug format.
- [x] OQ #4 and #18 answered; LICENSE, secret scanning, pre-commit hook in place.
- [x] Document fixes from the review round applied (2026-10-31).
- [x] `docs/ops/RESURRECTION.md` written (2026-10-31).
- [x] OQ #25 answered (2026-12-13): ADR 0021 (app stack) accepted.
- [ ] ADR 0022 (portability) reviewed and accepted, or revised. Not blocking: M1 follows it
      as proposed.
- [x] The planning branch is merged into `main` (2026-12-13, a local fast-forward at the
      owner's request; there is no GitHub repository yet). Implementation branches start
      from there.

**Moved to the first M1 branch** (the owner chose to merge before these were done). They are
still the first commits there, ahead of any ingest code:
- [ ] Sidecar schema v1 frozen as revised (slug format from ADR 0003). The freeze must
      precede the first ingest code.
- [ ] `docs/architecture/api.md` drafted: the M1 endpoints (pairing, tus upload, finalise,
      memory list, media) as the one contract between server and app (ADR 0004).

**Gates for later milestones** (answer before that milestone starts, not now):
- Before **M2**: #21 (printed unit, sealed vs frozen), #22 (entry types), #11 (minSdk; default 29).
- Before **M3**: #1 domain, #2 CGNAT, #5 offsite target, #6 plain-file leg, #7/#9 NAS
  hardware, #20 printing before the domain, #23 NAS, #24 overlay, the public GitHub repository set up per the
  publishing checklist (the history rewrite is done), `docs/ops/MIGRATION.md` and
  `docs/ops/DRILL-LOG.md` written.
- Before **real memories are trusted to it**: #17 (the second person), #16 (drill cadence).
- Anytime: #3, #8, #12, #14 (time-sensitive: Google's Limited Distribution Account), #15.

---

## M1 — Dev skeleton: server from source, an app that connects to it

**Goal:** the owner's stated starting point. A server runs from the source tree on the
existing Ubuntu box, an Android app pairs with it over the LAN or NetBird, uploads a recorded
or picked clip, and the clip plays back from a `/m/<slug>` URL in any browser on the same
network. No domain, no TLS, no Caddy, no systemd, no public exposure (ADR 0022 §3, §5).
Correctness properties that are cheap now and expensive later are in from the first commit.

**Server scope** (`03-key-flows.md` §(a), (c); ADR 0022):
- `go run ./cmd/qmember serve --plane=all --data ./dev-data` with a minimal
  `config/config.toml`: viewer on :8780, admin on :8781, bound to the configured LAN/NetBird
  addresses (fail-closed for admin, ADR 0009). `--plane=viewer|admin` exist from day one;
  `--plane=all` is the dev convenience.
- tus-based upload with finalise: SHA-256 verify, ffprobe type-whitelist gate, fsync-ordered
  write → rename → sidecar (ADR 0005/0006/0008). Free-space guard (`min_free_gb`, ADR 0022 §5).
- Slug minting (`YYYYMMDD-` + 60 random bits Crockford base32 + Luhn-mod-32 check char, with
  the ADR 0003 test vectors); date derived from `recorded_at` at its precision. Re-minting
  on a date correction comes with date editing in M2 (api.md §6).
- Link-state middleware in front of `/m/<slug>` (page + media + original routes), states
  `active`/`removed` (ADR 0007), link state read from the sidecar per request.
- Server-rendered player page: native `<video>`/`<audio>`, range requests via
  `http.ServeContent`, security headers + CSP (ADR 0006). Original-only playback
  (`transcode = "off"`).
- `/` and `/c` (ADR 0020 §4).
- SQLite index + `INDEX.csv`; `qmember reindex`, `qmember verify`.
- Device pairing via typed code (ADR 0015) and the minimal `/api/v1`: memory list (full-list
  sync, ADR 0013/0021), finalise contract, health/version.
- A minimal admin page behind a local session (Argon2id) to show the pairing code and the
  memory list.

**App scope** (ADR 0021):
- Expo / React Native (TypeScript) project in `app/`, built locally (`expo prebuild` +
  Gradle) as a **debug build** installed over USB or as an APK. A Metro dev server gives live
  reload during development, so OTA isn't needed yet.
- Settings: server address (LAN or NetBird IP), pairing with the typed code; device token in
  the Android Keystore (`expo-secure-store`).
- Record a video or audio clip, or pick an existing file. The picker is opened by the native
  module and keeps a persistable URI permission; no storage permission, no copy into the cache.
- Upload through the native upload module (Kotlin, `tus-java-client`; user-initiated data
  transfer job on Android 14+, WorkManager + `dataSync` service below) with progress and resume
  after a dropped connection or an app kill.
- Library list (full-list sync) and playback of a memory from the server.
- Debug builds and the dev profile may use cleartext HTTP to the one configured host, and only
  to a private or overlay IP address; host names are open (ADR 0023 §7, OQ #28). Release
  builds can't.

**Explicitly out of scope for M1:** groups, QR codes, printing, share links, the browser upload
page, transcoding, OTA update publishing, backups, Caddy/domain/TLS, systemd/container
wrappers.

**Progress (2026-12-13):** the first slice (branch `m1/foundations`) built the server
foundations and the app scaffold (STATUS.md). The second (branch `m1/api`) adds pairing, the
admin session page, tus uploads with finalise, the memory list and `qmember verify`, and a
contract test of the app's API client against a real server (`scripts/contract-test.sh`).
Ticked items have a test in `server/`. An independent review checked both slices' tests
for vacuous assertions, and the safety tests (fsync order, link state, fail-closed admin,
pairing, ownership, idempotency, the finalise undo) were shown to fail on a deliberate
regression. CI builds an installable dev APK for every pull request that touches `app/`
(`app-build`). Not built yet: in the app, recording and the native upload module; on the
server, the admin page's remove/restore action and `verify`'s cross-check of the index
(the "0 dangling rows" of the drill below).

**Acceptance criteria** (the first CI jobs, not just manual checks):
- [x] Ingest crash-ordering test: a crash between rename and sidecar-write never yields a
      sidecar without durable media. Plus a test of the exact fsync sequence (ADR 0005).
- [x] `qmember reindex` rebuilds the SQLite index from sidecars alone.
- [x] Uppercase-path routing test: `GET /M/<UPPERCASE-SLUG>` resolves identically to
      lowercase, with and without the hyphen.
- [x] Slug: ADR 0003 checksum vectors green; date derivation per precision; `/c`
      normalisation (Crockford look-alikes) green.
- [x] ffprobe type-whitelist rejection test (an unidentifiable upload is rejected, not silently
      accepted). Tested through `qmember import` and through tus finalise.
- [x] **Cold-start test:** a data root containing only sidecars + media, copied to a different
      path, served by `serve --viewer-only` resolves a slug with the right bytes and link state
      (ADR 0009, ADR 0022 §1).
- [x] **No absolute paths** anywhere in a generated data root (ADR 0022 §1).
- [ ] **Split-plane test:** with `--plane=viewer` and `--plane=admin` as separate processes, a
      stopped admin keeps the viewer serving; a removal via admin stops viewer bytes on the next
      request. (The first half passes; the removal is written to the sidecar directly until the
      admin has a removal action.)
- [x] Admin listener refuses to start without an explicit bind address (fail-closed).
- [ ] **The real thing:** the owner's phone, on NetBird or the LAN, records a clip in the app,
      it uploads (surviving one forced Wi-Fi drop mid-upload), and a second device opens the
      resulting `/m/<slug>` URL in a browser and plays it with working seek.

---

## M1b — Family testing on the dev box: members, invites, shared albums

**Goal:** the owner's direction of 2026-12-13 (ADR 0023). Family members join with an invite
link, upload from their phones, organise memories into albums, and browse and play their
own and shared memories. The point is to get a feel for the app's user experience and refine
it. Everything runs on the LAN or NetBird with plain HTTP. There is still no domain and no
printing, and slugs exist but the app doesn't show them.

**Development moves** to another machine from here on (STATUS.md; `docs/DEVELOPMENT.md` sets
one up).

**Order** (ADR 0023 §9). Each step is a branch, with `api.md` changes first:
1. Finish M1's app side: the native background upload module (Kotlin, tus; ADR 0021) and
   recording. Its pull request adds `WAKE_LOCK` and `RECEIVE_BOOT_COMPLETED` to the permission
   ceiling for the owner's approval.
2. **Members and invites:**
   - Server: members (handle, display name), invite tokens (`qmi_`), the `/invite/<token>`
     landing page, the invite QR code on the admin page (ADR 0014's encoder, server-side),
     and pairing with an invite.
   - App: the `qmember-dev://join` link handler, and the private-address cleartext rule (ADR
     0023 §7).
   - `uploaded_by` = the member's handle.
3. **Albums and visibility:**
   - `group.json` with `owner` and `shared_with`, and the album API.
   - Per-member authorisation on every `/api/v1` route.
   - `also_uploaded_by` for the same file from two members.
   - App: create albums, share them, add your own uploads.
4. **Browsing polish** (done 2026-12-24 as part of ADR 0025, which also brought the design, shelf
   albums, the album page and labels forward from M2):
   - Thumbnails: a poster frame per video, made with ffmpeg.
   - Editing title, note and date. A date change re-mints the slug, which is allowed because
     nothing is printed yet.
   - The library sorted and grouped by date, uploader and album.

**Do not invite family members before step 3 is merged:** until then every paired phone acts
as the owner.

**Acceptance criteria:**
- [x] An invite link opened on a phone without the app explains what to install. Opened with
      the app, it pairs without anything to type. Used a second time, or after its expiry, it
      fails. (2026-12-14: server tests, and on the emulator.)
- [x] Visibility × route matrix test: for two members and the owner, every `/api/v1` route
      that names or lists a memory returns only what ADR 0023 §4 allows. A memory a member
      may not see is a 404. (`TestVisibilityMatrix`, PR #4.)
- [x] Revoking a member revokes all their phones on the next request.
      (`TestRevokeMemberKillsDevices`, PR #4.)
- [x] Cleartext rule tests in the app: private and overlay IP literals are accepted, and
      public IP addresses over `http://` are refused, also in an invite link. Host names
      behave as OQ #28 decides. (`url.test.ts`, `invite.test.ts`, `OriginsTest.kt`.)
- [ ] The owner and at least one family member have used it for real and written down
      what to change. That list drives the next round.

---

## The photo library (ADR 0026)

Runs next to M2 and M3, in the six steps of ADR 0026 "Order of work". Step 1, sharing in and out,
is built (2026-12-26). First versions of step 5 (search by meaning, faces) and of step 6 (titles) are built
ahead of the library, for memories (2026-12-27, ADR 0027). **Gate:** the library is nobody's only copy, and nothing is deleted from a
phone, before M3's offsite backups work.

---

## M2 — Features on the dev box: groups, QR codes, print sheets, share links, OTA

**Goal:** everything the archive needs to produce printed codes, built and tested against the
dev server. Fixtures use `example.invalid`; real labels are printed only in M3.

**Server:**
- **Already built with ADR 0025:** memory editing, `/g/<slug>`, the encoder with styles, its golden test,
  the print ledger, printing from the phone and the print gate. Left for M2: `/admin/print`,
  `qmember check-printed`, share links, the browser upload page and what follows.
- (Albums, which are groups without printing, and editing title, note and date move to M1b,
  ADR 0023.) Memory editing (`PATCH /api/v1/memories/{id}`, reserved in api.md §6): a date correction
  re-mints the slug until the first print, and is refused after it (ADR 0003 test).
- Groups: `POST /api/v1/groups`, `group.json` sidecars, own dated slug, `/g/<slug>` route
  that re-evaluates each member's link state independently (never lists removed members) —
  `03-key-flows.md` §(b), (c).
- QR generation: the one vendored encoder (ADR 0014), server-side only — the Android app never
  generates codes on-device.
- Golden QR test: generate SVG/PNG → decode it → assert the decoded URL routes through the
  real mux, fixtures on `example.invalid`.
- Link-state × route matrix test: `{active, removed} × {page, media, original, poster}` +
  group page + member listing (revocation stops bytes, not just HTML) — `02-containers.md`
  §2.10.
- Admin print UI: label-sheet rendering (`/admin/print`, `@page` CSS), group-scope warning
  ("printing this code shares all N memories"), print-batch recording (the bulk-revocation
  unit, ADR 0007), **print ledger** (`labels/*/label.json` + `sheet.html` and SVGs per batch,
  ADR 0014) and `qmember check-printed`.
- Print gate on verified offsite backup; sealed printed groups (OQ #21); label layout with
  caption, hyphen-grouped slug and `<domain>/c` (ADR 0014).
- Share links: `/s/<token>`, expiry/revoke, configurable share host(s), in the link-state
  matrix (ADR 0020 §5).
- Browser upload page (`/admin/upload`): the permanent app-free ingest path (ADR 0008; OQ #10
  superseded only in order, not in substance).
- Transcode pipeline (ADR 0006) in `"qsv"` or `"software"` mode, exercised on the dev box's
  Quick Sync where the codec allows it.

**App** (ADR 0021; carries over ADR 0013's still-valid product decisions):
- **"Scan a printed code"** (ADR 0020 §6): decode-only scanner, recognises any
  `…/M|G/<dated slug>` (ADR 0003 recognition pattern) with a valid check character regardless
  of host and opens it from the configured server; the same screen accepts typed codes.
- Groups: create, order, add memories; view a group's QR code (server-rendered, ADR 0014).
- Create, list and revoke share links (ADR 0020 §5); client-side filter over title, people,
  place and year.
- Editing title, date (with precision), people, place before printing; a date correction
  re-mints the slug until the first print (ADR 0003).
- "Safe to delete" affordance gated on `backed_up_at` (stays hidden until M3 backups exist).
- **Signed OTA updates** from the Qmember server (ADR 0021): a static endpoint on the admin
  plane serving manifests **signed offline** (the key never touches the server), fingerprint
  runtime versions, launch-crash rollback; plus the in-app APK updater for native-layer changes.
- Package registered under Google's limited distribution account before the 2027 rollout
  (OQ #14).
- No-telemetry invariant, enforced by a CI dependency-allowlist check.

**Acceptance criteria:**
- [ ] Golden QR test and link-state × route matrix green in CI. The matrix includes `/g/`
      group pages, `/s/` share links, expired and revoked shares.
- [ ] A label sheet prints on paper (test print, `example.invalid` or the dev host) and three
      phones scan it to the dev server.
- [ ] Mid-upload disconnect resumes at the server-reported offset with a matching final hash.
- [ ] A backlog of existing clips (the "40-clip import" case) uploads without hitting
      Android's foreground-service time cap.
- [ ] Using a **preview build** (ADR 0021: release-mode, development update certificate,
      cleartext only to the baked dev hostname), an OTA update published to the dev server is
      applied on next launch. A bundle signed with the wrong key is **refused**, and an update
      that crashes before its first screen rolls back (ADR 0021 tests). Production builds
      repeat this over TLS in M3.
- [ ] APK dependency-allowlist CI check passes (no analytics/crash-reporting/telemetry SDK).
      The npm half (`app/scripts/check-dependencies.mjs`) runs in CI since M1; the Gradle
      half needs the APK build in CI.
- [ ] A printed code whose host is unknown to DNS (test fixture) is scanned by the app and
      resolves via its slug.

---

## M3 — The permanent home: NAS, domain, releases, backups, first real print

**Goal:** move from "runs on my laptop from source" to a system a printed album can depend on.
Gated on the M3 questions in M0 (domain, NAS, overlay, backups, printing before the domain).

**Hosting and portability** (ADR 0022):
- NAS provisioned (OQ #23) with redundant storage (OQ #7) and Quick Sync (OQ #9); storage
  adapter for `/healthz`.
- Production wrapper: container image (NAS) or systemd units (plain Linux host), two planes
  split, same config file and data root as in development.
- `qmember export` / `qmember import`: the dev box's kept memories move to the NAS; the
  migration is verified with `qmember verify` and, once labels exist, `check-printed`.
- `docs/ops/MIGRATION.md` written and walked once (the dev box → NAS move is the first real
  migration).

**Exposure** (ADR 0009, 0022 §4):
- Domain registered (OQ #1); Caddy on the public plane; `lego` DNS-01 for the public
  certificate and the admin hostname's certificate; DDNS or static IPv4 (OQ #2).
- Admin plane on the chosen overlay (OQ #24) with neglect-proofing applied.
- Hosted monitor's negative check: `/admin` and `/healthz` return 404 from the internet.

**Releases and updates** (ENGINEERING.md §4, ADR 0011, ADR 0021):
- CI: build, test, `govulncheck`, secret scan as required checks; release job writes binaries,
  `SHA256SUMS`, `qmember-src.tar.gz` (with `vendor/`, built offline), the container image if
  used, the APK, and the signed OTA bundle (signed outside CI or with a key CI can't read,
  ADR 0021).
- A documented install path and update ritual for the server (ADR 0012), and for the app
  (OTA for JS, in-app updater or Obtainium for APKs).

**Backups** (moved forward from M4 because printing is gated on them, ADR 0014):
- Automated nightly backup: `VACUUM INTO` snapshot → host snapshot if available → restic to
  the offsite target (OQ #5) → `forget` (no prune) → `backed_up_at` stamps → dead-man ping.
- On-box healthcheck timer evaluating `/healthz` and pinging the dead-man service (ADR 0017).

**First real print** (needs the domain live and a verified offsite backup):
- [ ] `docs/ops/PRINT-CHECKLIST.md` device matrix executed in full — iOS Camera, 2 Android OEM
      cameras, 1 third-party scanner app, 1 old/cheap phone, real domain, final print size —
      **before gluing anything**, per `03-key-flows.md` §(b).
- [ ] Every subsequent print run: scan the printed page with a second phone before gluing (the
      permanent per-run check, not just the first-run device matrix).
- [ ] One physically printed QR code, glued into a real album page, scanned and played back
      successfully.

**Acceptance criteria:**
- [ ] The NAS serves every memory moved from the dev box; `qmember verify` reports 0
      mismatches after the move.
- [ ] The public viewer answers on the domain over HTTPS; the negative check passes.
- [ ] One full release cut by CI and installed by following the written update ritual.
- [ ] Nightly offsite backup has succeeded at least 7 nights in a row before the first print.
- [ ] `qmember check-printed` reports 0 failures against the live domain.
- [ ] At least one real memory, in a real group, has a printed and glued QR code.

---

## M4 — Backup, restore, and migration drills; hardening

**Goal:** turn every durability claim in the architecture from a design intent into a measured
number. This phase is "done" only when the annual drill has actually happened once, end to
end, on a scratch box — not when the scripts exist.

**Scope** (`03-key-flows.md` §(d), (e); ADR 0011/0012/0017/0018/0019; `docs/ops/CALENDAR.md`):
- The backup automation from M3, hardened: USB/plain-file legs, nightly metadata restore-to-scratch.
- `bootstrap.sh` (idempotent provisioning for a plain Linux host: packages, uid 2000, btrfs raid1,
  systemd units from `deploy/`; on a NAS, the Compose file plus a short host checklist) and `update.sh` (manual, deliberate update ritual per ADR 0012) written and
  installed via `config/host/`.
- On-box healthcheck timer evaluating `/healthz` assertions (backup ages, `fs_degraded`,
  `domain_expires_days`, `offsite_repo_usage_pct`, `os_support_ends_days`, transcode backlog,
  DNS-vs-WAN, ritual ages) and pinging Healthchecks.io.
- Hosted uptime monitor: canary page + media fetch, TLS expiry, negative check (`/admin` and
  `/healthz` return 404 from the internet).
- Quarterly plain-file leg rotation to the relative's house (rsync, no `--delete`, scrub at
  every rotation) — needs OQ #6 answered (encryption of that disk) before the first rotation.
- Hardware migration runbook drilled at least once (target: <10 minutes downtime, zero
  printed-code impact — `docs/ops/MIGRATION.md`).
- Sandboxed transcode unit hardening (`media/` read-only, no network, syscall filter,
  `MemoryMax`/`CPUQuota` — ADR 0006 §9).

**Acceptance criteria — the annual drill's own definition of done** (verbatim from
`03-key-flows.md` §(d), not paraphrased, because a partial drill is a false-confidence drill):
1. `bootstrap.sh` provisions a scratch box (spare mini-PC/VM) from nothing.
2. `restic restore latest` populates it from the **offsite** backup, not the live box.
3. `qmember verify` reports 0 mismatches, 0 dangling rows, and **removed memories are still
   removed** (link state survived because it lives in sidecars, not the DB).
4. `qmember regenerate` gap-fills derivatives; a full `--force regenerate` is timed once and
   published as the honest worst-case RTO.
5. **A phone, on the private overlay with a split-DNS override, scans a physically printed QR code
   from a real album against the restored scratch box — and it plays and seeks.** This is the
   one step that cannot be faked or approximated; everything above it exists to make this step
   possible.
6. One mirror disk is pulled and the box boots degraded (`docs/ops/DISK-FAILURE.md`); the LUKS
   recovery passphrase from the sealed envelope is tested for real.
7. A single memory is panic-restored from the offsite repo alone; wall-clock time recorded.
8. Verdict and findings appended to `docs/ops/DRILL-LOG.md`; `qmember ritual done drill` run so
   `/healthz` reflects it.
9. *(added 2026-10-31)* The **successor** logs into the registrar and changes a TXT record;
   the healthcheck verifies it (`successor_dns_verified_age_days`). Proves the envelope works
   for the person it is for, not only for the maintainer.
10. *(added 2026-10-31)* The `docs/ops/RESURRECTION.md` path is walked once from the plain-file
    disk alone: `serve --viewer-only` + `check-printed` → 0 failures.

**Additional M4 acceptance criteria:**
- [ ] `last_verified_restore_age_days` on `/healthz`, alerting at >400 days.
- [ ] Nightly metadata-only restore-to-scratch from the offsite repo running and dead-man
      switched.
- [ ] The alert path itself tested monthly (a deliberately failing check traverses both
      channels).
- [ ] One real hardware migration executed (or convincingly rehearsed on a scratch box if a
      real migration isn't due yet), meeting the <10-minute-downtime target.

---

## Ongoing / no fixed phase — the archive's actual finish line

Two things never "complete" in the sense the phases above do, and the architecture is
explicit that the project's 20-year claim is not honest until they exist:

- **OQ #17 — the second person.** A trusted, minimally-technical successor is named, holds the
  sealed envelope (in a third location), is a registrar account contact, and the envelope is
  verified annually. `docs/OPEN-QUESTIONS.md` states this "blocks nothing technical — but the
  architecture's 20-year claim is dishonest until this has an answer, so it blocks calling the
  project 'done'." Treat it as a literal, non-negotiable acceptance criterion for the phase in
  which the archive starts holding memories that matter (i.e., no later than M3, when the archive gets its permanent home).
- **The ranked survival list** (`docs/ops/CALENDAR.md`): keep the domain registered, confirm
  the offsite backup nightly, run one restore drill a year. Everything else in this roadmap
  makes the system better; these three keep it alive, forever, past the last milestone here.

## Cross-cutting: what runs alongside every phase from M1 onward

- CI (build/test/lint per `docs/ENGINEERING.md`) starts with M1's first commit and gains the
  named non-negotiable tests as each phase introduces the feature they cover — it is not a
  separate phase.
- `docs/ops/CALENDAR.md`'s recurring items (nightly backup, monthly session, ~6-week USB
  rotation) start as soon as there is a data root worth protecting. On the dev box that is a manual
  restic run after uploading anything you'd miss; M3 automates it.
