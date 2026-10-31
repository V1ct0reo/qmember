# Qmember — Roadmap

**Status:** proposed, 2026-08-18; revised 2026-10-31 after the review round (ADR 0020 —
slug as identity, `/c`, share links; viewer/admin process split; print ledger; source in
every release; `RESURRECTION.md`). This is the path from "architecture drafted" to "a QR code
is glued into a real photo album, backed by a system that will still serve it in 2046." Phases
are ordered by dependency, not by calendar month — a solo maintainer should read each phase's
acceptance criteria as a literal go/no-go gate before starting the next.

This roadmap does not restate the architecture. Every acceptance criterion below points at the
document that actually specifies it (`docs/architecture/03-key-flows.md`, ADRs, or
`docs/OPEN-QUESTIONS.md`) — treat this file as the sequencing layer on top of settled decisions,
not a second copy of them.

---

## M0 — Settle the open questions

**Goal:** every decision `docs/OPEN-QUESTIONS.md` says blocks something gets an answer, before
a line of production code is written. This phase has no code deliverable; it exists because
several of the architecture's own ADRs are marked "proposed (owner sign-off requested)" and
the durability claims are conditional on answers that only the owner can give.

**Why first:** three of the twenty-two questions are explicitly the *first thing* done to
anything —

- OQ #13 (Go vs. Kotlin-everywhere on the server) — "blocks all server code; this is the first
  commit's decision."
- OQ #4 (repo visibility) — "decide before the first push."
- OQ #7 (second disk in the box) — "blocks server provisioning — this is the first thing done
  to the box."

Getting these wrong after code exists means reworking ADRs 0004, 0009, 0010, and the CI
discipline in `02-containers.md` §2.10 — cheap now, expensive later.

**Acceptance criteria:**
- [ ] All 22 questions in `docs/OPEN-QUESTIONS.md` have a recorded owner decision (even if the
      decision is "accept the recommendation as-is" — write it down anyway, the ADRs reference
      question numbers, not answers).
- [ ] Every ADR whose status line says "proposed (owner sign-off requested…)" is updated to
      "accepted" or superseded by a revised ADR, per the answer given.
- [ ] GitHub repository created (OQ #4), with the visibility and license (OQ #18) decided.
- [ ] Sidecar schema v1 frozen as revised 2026-10-31 (`sidecar-schema.md`, incl.
      `qmember/label/v1`) and slug format confirmed opaque (OQ #19) — the freeze must precede
      the first ingest code.
- [x] Document fixes from the review round applied (2026-10-31, branch
      `plan/review-round-1`; see `STATUS.md`).
- [ ] Domain registered or a firm target date set (OQ #1) — this alone gates M1's "share link"
      slice from being tested against anything but `example.invalid`.
- [ ] `docs/ops/MIGRATION.md` written (content is already fully specified in
      `03-key-flows.md` §(e) — this is a transcription task) and `docs/ops/DRILL-LOG.md`
      created as an empty log with column/section headers, ready for the first drill entry.
- [x] `docs/ops/RESURRECTION.md` written (2026-10-31) — its §2 becomes the procedure section
      of `ARCHIVE-README.txt`.

**Not blocked on M0:** slug format, QR encoding, and CI test fixtures are all domain-independent
by design (OQ #1: "Development does not block… CI uses `example.invalid`"). M1 engineering work
can start in parallel with M0's slower items (domain registration, second-disk purchase)
as long as the *first commit's* decision (Go) and repo visibility are settled first.

---

## M1 — Walking skeleton: upload → store → share link → playback

**Goal:** the smallest possible end-to-end slice that proves the architecture, not the feature
set. One memory, uploaded once, playable from a stable URL. This is the phase that turns every
ADR from prose into running code, on a throwaway domain if `example.invalid`/a temporary
subdomain is all that's available yet.

**Scope** (see `03-key-flows.md` §(a), (c) for the full sequence):
- `qmember` binary: public listener (GET-only) + admin listener (Tailscale-bound), socket-separated
  **and process-separated** per ADR 0009 — two systemd units (`--plane=viewer`,
  `--plane=admin`) from day one, plus `serve --viewer-only` (no DB/secrets/Tailscale).
- tus-based upload finalise: SHA-256 verify, ffprobe type-whitelist gate, fsync-ordered
  write → rename → sidecar (ADR 0005/0006/0008).
- Slug minting (128-bit, uppercase base32 + Luhn-mod-32 check char with the ADR 0003 test
  vectors) and the link-state middleware in front of `/m/<slug>` (page + media + original
  routes), states `active`/`removed` (ADR 0007), link state read from the sidecar per request.
- `/` and the typed-code route `/c` (ADR 0020 §4); the server answers on every host in
  `printed_hosts`.
- Server-rendered player page: native `<video>`/`<audio>`, range-request serving via
  `http.ServeContent`, external stylesheet, security headers + CSP (ADR 0006, Caddy config in
  `02-containers.md` §2.3).
- SQLite index + `INDEX.csv`/`INDEX.html` writer; `qmember reindex` and `qmember verify` CLI
  subcommands.
- Browser upload page (`/admin/upload`) — **ships before the Android app**, per ADR 0008/0013
  and OQ #10; this is the ingest path M1 is tested against.
- Minimal admin auth (local session, Argon2id) — enough to reach `/admin/upload`, nothing more.

**Explicitly out of scope for M1:** grouping, QR generation/printing, the Android app,
transcoding derivatives (an original-only playback path is acceptable here — ADR 0006's
transcode pipeline lands in M2), backup automation (a manual `restic backup` run is enough to
prove the data root is backupable; the scheduled/verified pipeline is M4).

**Acceptance criteria** (pulled directly from the CI non-negotiables in `02-containers.md`
§2.10 and `03-key-flows.md` §(f) — these become the first CI jobs, not just manual checks):
- [ ] Ingest crash-ordering test: a crash between rename and sidecar-write never yields a
      sidecar without durable media.
- [ ] `qmember reindex` rebuilds the SQLite index from sidecars alone, on every commit.
- [ ] Uppercase-path routing test: `GET /M/<UPPERCASE-SLUG>` resolves identically to lowercase.
- [ ] ffprobe type-whitelist rejection test (an unidentifiable upload is rejected, not silently
      accepted).
- [ ] A real phone, over Tailscale, records or uploads a clip via the browser upload page, and
      a second device (any browser, any network) opens the resulting `/m/<slug>` URL and plays
      it back with working seek (range requests).
- [ ] `/admin` and `/healthz` verified unreachable from outside the tailnet.
- [ ] **Cold-start test:** a data root containing only sidecars + media (no DB, no config
      beyond data path and listen address) served by `serve --viewer-only` resolves a slug with
      the right bytes and the right link state (ADR 0009).
- [ ] **Split-plane test:** with the admin unit stopped or its bind failing, the viewer unit
      keeps serving; a removal made via the admin plane stops viewer bytes on the next request.
- [ ] Checksum test vectors (ADR 0003) and `/c` normalisation tests green.
- [ ] Release job writes `qmember-src.tar.gz` (with `vendor/`) next to the binaries and builds
      it offline (ADR 0011).

---

## M2 — QR codes, grouping, and print production

**Goal:** the artifact the whole project exists to produce: a QR code that decodes to a URL
that plays a memory, printable at album scale. Split deliberately into a domain-independent
slice and a real-print slice, because they have different gates (OQ #1: QR/slug work does not
block on the domain being registered; the first physical print does).

**M2a — encoder and grouping (no real domain required):**
- Groups: `POST /api/v1/groups`, `group.json` sidecars, own 128-bit slug, `/g/<slug>` route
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

**M2b — first real print (gated on OQ #1: domain registered, Caddy + lego DNS-01 live):**
- [ ] `docs/ops/PRINT-CHECKLIST.md` device matrix executed in full — iOS Camera, 2 Android OEM
      cameras, 1 third-party scanner app, 1 old/cheap phone, real domain, final print size —
      **before gluing anything**, per `03-key-flows.md` §(b).
- [ ] Every subsequent print run: scan the printed page with a second phone before gluing (the
      permanent per-run check, not just the first-run device matrix).
- [ ] One physically printed QR code, glued into a real album page, scanned and played back
      successfully.

**M2 acceptance criteria (a + b combined):**
- [ ] Golden QR + link-state matrix tests green in CI — matrix includes `/s/` share links,
      expired and revoked shares.
- [ ] `qmember check-printed` reports 0 failures against the live domain.
- [ ] Print checklist passed once (first production run) and the procedure for every run after
      is documented and followed.
- [ ] At least one real memory, in a real group, has a printed and glued QR code.

---

## M3 — Android capture and library

**Goal:** the ergonomic upgrade over the browser upload page — record in-app, browse the
library and QR codes offline, without ever becoming a dependency the archive relies on (per
ADR 0013, "it holds no unique state — total app loss loses nothing").

**Why after M1/M2, not before:** ADR 0008 and OQ #10 fix this build order explicitly — "the
archive starts filling this month" via the browser page, and the app follows "as an ergonomic
upgrade," not a prerequisite. Building the app first would mean testing the ingest pipeline
against a moving target instead of a working system.

**Scope** (`02-containers.md` §2.4, ADR 0013):
- Kotlin + Compose scaffold, single module, minSdk 29 (confirm against OQ #11 — "day one of
  app work, not before" — before writing the manifest), targetSdk 36, compileSdk 37.
- CameraX video capture, MediaRecorder audio capture (microphone foreground service), Photo
  Picker for existing files.
- Room upload queue + WorkManager + pinned `tus-java-client`; resumable uploads matching the
  server's tus contract from M1.
- Device pairing via typed code (ADR 0015), opaque device token in Android Keystore.
- **"Scan a printed code"** (ADR 0020 §6): decode-only scanner (ZXing core + CameraX, no Play
  Services); recognises any `…/M|G/<27-char slug>` with a valid check character regardless
  of host and opens it from the configured server; same screen accepts typed codes.
- Create, list and revoke share links (ADR 0020 §5); client-side filter over title, people,
  place and year on the synced list.
- Library mirror: full-list-replace sync (no tombstones, no `?since=` protocol — ADR 0013).
- "Safe to delete" affordance gated on `backed_up_at` from the server, never on mere ingest.
- No-telemetry invariant, enforced by a CI dependency-allowlist check.
- Distribution: GitHub Releases + Obtainium.

**Acceptance criteria:**
- [ ] Mid-PATCH disconnect resumes at the server-reported offset with a matching final hash
      (the required test from ADR 0008, exercised via MockWebServer).
- [ ] A backlog of existing clips (the "40-clip import" case ADR 0013 is sized against) uploads
      via the app without hitting the 6 h/24 h foreground-service cap.
- [ ] Local-copy delete option only appears once the server reports `backed_up_at`, verified by
      test, not just by inspection.
- [ ] APK dependency-allowlist CI check passes (no analytics/crash-reporting/telemetry SDK).
- [ ] Signing key confirmed absent from CI (grep or secret-scan check, not a memory of having
      removed it).
- [ ] A printed code whose host is unknown to DNS (test fixture) is scanned by the app and
      resolves via its slug.

---

## M4 — Backup, restore, and migration drills; hardening

**Goal:** turn every durability claim in the architecture from a design intent into a measured
number. This phase is "done" only when the annual drill has actually happened once, end to
end, on a scratch box — not when the scripts exist.

**Scope** (`03-key-flows.md` §(d), (e); ADR 0011/0012/0017/0018/0019; `docs/ops/CALENDAR.md`):
- Automated nightly backup: `VACUUM INTO` snapshot → btrfs read-only snapshot → restic to
  Hetzner Storage Box (+ USB disk if plugged) → `forget` (no prune) → `backed_up_at` stamps →
  dead-man ping.
- `bootstrap.sh` (idempotent provisioning: packages, uid 2000, btrfs raid1, systemd units from
  `deploy/`) and `update.sh` (manual, deliberate update ritual per ADR 0012) written and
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
- Secret scanning (gitleaks + push protection) as required CI checks, if the repo is public
  (OQ #4).

**Acceptance criteria — the annual drill's own definition of done** (verbatim from
`03-key-flows.md` §(d), not paraphrased, because a partial drill is a false-confidence drill):
1. `bootstrap.sh` provisions a scratch box (spare mini-PC/VM) from nothing.
2. `restic restore latest` populates it from the **offsite** backup, not the live box.
3. `qmember verify` reports 0 mismatches, 0 dangling rows, and **removed memories are still
   removed** (link state survived because it lives in sidecars, not the DB).
4. `qmember regenerate` gap-fills derivatives; a full `--force regenerate` is timed once and
   published as the honest worst-case RTO.
5. **A phone, on the tailnet with a split-DNS override, scans a physically printed QR code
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
  which the archive starts holding memories that matter (i.e., no later than M1 going live for
  real).
- **The ranked survival list** (`docs/ops/CALENDAR.md`): keep the domain registered, confirm
  the offsite backup nightly, run one restore drill a year. Everything else in this roadmap
  makes the system better; these three keep it alive, forever, past the last milestone here.

## Cross-cutting: what runs alongside every phase from M1 onward

- CI (build/test/lint per `docs/ENGINEERING.md`) starts with M1's first commit and gains the
  named non-negotiable tests as each phase introduces the feature they cover — it is not a
  separate phase.
- `docs/ops/CALENDAR.md`'s recurring items (nightly backup, monthly session, ~6-week USB
  rotation) start as soon as there is a data root worth protecting, i.e., from M1, even before
  M4 formalizes the automation.
