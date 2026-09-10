# Adversarial Review — Simplicity & Maintainability (YAGNI lens)

**Reviewer stance:** one person hosting family memories. Every standing service, every second
code path, every "optional" mechanism is a 20-year maintenance debt. This review attacks the
kickoff architecture (`docs/architecture/*`, `docs/architecture/decisions/*`,
`docs/OPEN-QUESTIONS.md`) for (a) over-engineering that survived the project's own admirable
refusal list, and (b) corners cut that will genuinely hurt.

**Date:** 2026-08-18. **Status:** findings only; no files edited.

**Overall verdict first, to be fair:** this is one of the most YAGNI-disciplined architectures
I have reviewed. HLS, Postgres, IdPs, Kubernetes, WAFs, Prometheus, auto-updates and on-device
QR generation are all correctly refused *and recorded*. The findings below are where the
discipline slipped — mostly places where the design added a second copy of something (a second
server, a second runtime wrapper, a second sync protocol, a second link state) that the first
copy already covers.

---

## Findings

### F1 (BLOCKER) — The "SQLite is only a rebuildable index" claim is false as specified, and the sidecar schema freeze will bake the lie in

**What's wrong.** The load-bearing durability claim, repeated in 01-context §4, 02 §2.2 and
ADR 0005, is: *filesystem + sidecars are the system of record; DB loss = `qmember reindex`,
not a disaster.* But the same documents put **authoritative, non-rebuildable state only in
SQLite**:

- **Link state** (active / gated / removed, plus gate PINs) — ADR 0005: "SQLite … holds …
  link state"; ADR 0007 makes link state the *entire* revocation model. After a
  `reindex` (or a restore from the plain-file rsync leg, which carries sidecars + a DB
  snapshot of unknown age), every "removed" memory silently resurrects as active. The one
  admin action the brief's privacy story depends on does not survive the recovery path the
  whole architecture brags about.
- **Deletion tombstones** for the app's `?since=` sync (ADR 0013: "server must serialise
  deletions") — DB-only, gone after reindex, leaving paired apps with stale mirrors and no
  signal.
- Device tokens and sessions are genuinely re-creatable (re-pair) — fine, but nothing in the
  docs distinguishes "re-creatable" (tokens) from "lost forever" (link state). ADR 0005
  hand-waves both as "rebuildable or re-creatable".

This is exactly the class of corner-cut the project exists to avoid, and it is about to be
frozen: OPEN-QUESTIONS #12 treats the sidecar schema v1 freeze as imminent.

**Suggestion.** Before any data lands: make link state (and its `removed_at` /
`gated_pin_hash` fields) part of `memory.json` / `group.json`, written through on every admin
state change; the DB row is a cache of it. Then `reindex` truly rebuilds everything a printed
code depends on, and the plain-file leg carries the removal decisions too. Explicitly
enumerate in ADR 0005 which DB tables are (a) rebuilt from sidecars, (b) re-creatable by a
human action (tokens, sessions), (c) discardable (job queue). Tombstones disappear as a
problem via F5 below. This must land before the sidecar schema v1 freeze — it is a schema
change now and a migration + a false archived promise later.

### F2 (MAJOR) — The €4 VPS is a second pet server that contradicts the project's own rules; drop it (unless CGNAT forces a relay)

**What's wrong.** ADR 0017 rejects a self-hosted observability stack and deliberately chooses
*hosted* Healthchecks.io because "a monitor on the monitored host reports nothing" and extra
daemons are debt. Then it self-hosts **Uptime Kuma on a VPS** — a full second Linux box with
its own OS patching, SSH keys, unattended-upgrades, Kuma's own upgrade treadmill (2.x majors),
Kuma's own auth and its own backup story, plus a **fourth restic repo** (metadata-only) with
its own credentials, checks and dead-man switch. That is a standing fleet member acquired to
run a status dashboard for one host. The "three jobs, one €4 dependency" defence in ADR 0009
is backwards: two of the three jobs exist only because the VPS does.

The ~30 min/month ops-budget claim (01-context §6, ADR 0017) is only plausible if the fleet
is *one* box. A second box quietly costs: monthly patching, Kuma updates, cert/auth upkeep,
repo checks, and one more thing the successor must understand.

**Suggestion.** Default architecture: **no VPS.** External checks (canary slug 200, keyword,
TLS expiry) go to a hosted monitor — the project already trusts hosted Healthchecks.io, and
services like UptimeRobot/Healthchecks-class checkers are equally fail-safe by the
architecture's own classification. The DNS-vs-WAN and range-request checks become a tiny
script on the home box pinging a Healthchecks.io check (an on-box check of *external* facts
is still useful; total-outage detection is the hosted monitor's job). Delete the VPS
metadata-only restic leg — it duplicates db+sidecars already in the Hetzner repo and the
plain-file leg; run the nightly metadata restore-to-scratch on the home box from the *offsite*
repo (still proves credentials, password and repo readability). The VPS returns to the design
only in the CGNAT contingency of ADR 0009, where it is genuinely load-bearing. Rewrite ADR
0017 and the 02 diagram accordingly.

### F3 (MAJOR) — Maintaining two runtime wrappers "forever" (systemd + Compose, alternating drills, GHCR, Trivy, SBOM, provenance, docker-save tarballs) is a permanent second code path with no realized benefit

**What's wrong.** ADR 0010's stated reason to keep Docker Compose as a drill-tested *equal*
is ffmpeg version pinning — but the **primary path uses distro ffmpeg anyway**, so the pinning
benefit is never realized in production; it exists only inside CI and inside a fallback nobody
runs. The price is permanent and larger than "~30 lines of compose": a multi-arch image build,
GHCR publishing, digest management, Trivy scans, SBOM + provenance attestation, `docker save`
tarballs curated into the backup set, a Docker engine on the restore scratch box, and restore
drills that must **alternate wrappers** — doubling drill variants for the scarcest resource in
the project (the owner's two half-days per year). Supply-chain attestation for a two-user
family binary is corporate ceremony.

**Suggestion.** One wrapper: systemd + static binary (the ADR's own "rule 1: an untested
fallback is a rumour" argues for having *one* exercised path, not two). Keep raw binaries +
`SHA256SUMS` + APK as the release artifacts in `var/releases/`. Handle ffmpeg drift with what
ADR 0010 already has: CI transcode tests against pinned ffmpeg + ffmpeg version recorded in
sidecars + review on distro majors — and since `derived/` is regenerable by design, drift is
recoverable by `qmember regenerate`, never data loss. Delete the image, GHCR, Trivy, SBOM,
provenance, tarballs, and the alternating-drill rule. If the owner later prefers containers,
ADR 0010's equivalence constraint means writing a Dockerfile then is an afternoon — build it
then, not maintain it for 20 years now.

### F4 (MAJOR) — The persisted transcode job queue duplicates a mechanism the design already requires; the missing derivative *is* the queue

**What's wrong.** ADR 0006 / 02 §2.1 specify a bounded transcode queue with jobs persisted in
SQLite that "survive restart" — worker state machine, job table, restart recovery, requeue
logic. But ADR 0005 already mandates `qmember regenerate`, which must be able to rebuild *all*
of `derived/` from scratch (restores exclude it). That means "which derivatives are missing?"
is already answerable idempotently by walking the tree. A persisted queue is a second,
divergence-prone answer to the same question.

**Suggestion.** Delete the job table. Ingest appends to an in-memory work channel; a startup
and periodic (e.g. hourly) sweep runs the same code as `regenerate` in
missing-derivatives-only mode. Crash-safety is by construction (temp-file + rename for
derivative output), a killed transcode leaves a temp file that the next sweep redoes, and the
queue can never disagree with the filesystem because the filesystem is the queue. Same 1–2
workers, same `nice`, ~a table, a schema migration surface, and a recovery path removed.

### F5 (MAJOR) — Tombstoned incremental `?since=` sync is a distributed-systems protocol for a library of a few hundred rows

**What's wrong.** ADR 0013 obligates the server to serialise deletions and maintain tombstones
so the app's Room mirror can sync incrementally. OPEN-QUESTIONS #15 sizes the archive at "low
hundreds" of memories over ten years. Metadata for 500 memories is a few hundred KB — one
HTTPS response over the tailnet. For that payload, incremental sync buys nothing and costs:
tombstone rows (which live only in the DB — see F1), a since-cursor contract, ordering
guarantees, and a whole class of stale-mirror bugs on a two-device system.

**Suggestion.** Full-list sync: `GET /api/v1/memories` returns everything; the app replaces
its mirror transactionally. Deletions, state changes and edits propagate by simply not being
in (or being different in) the list. This deletes the tombstone mechanism, the server
obligation, and one of the F1 hazards in a single stroke. Revisit only if the answer to
OPEN-QUESTIONS #15 ever becomes "many thousands".

### F6 (MAJOR) — The most load-bearing artifact in the system, the sidecar JSON schema, has no document

**What's wrong.** 02 §2.1 names exactly two contracts a stranger could rewrite the server
against: the URL scheme (ADR 0002/0003 — thoroughly specified) and **the sidecar JSON schema —
which is specified nowhere**. It exists only as a scattered field list in ADR 0005 ("slug,
SHA-256, title, dates, codec info, original filename, group refs") plus obligations implied
elsewhere (ffmpeg version per ADR 0010, `uploaded_by` per OPEN-QUESTIONS #12, link state per
F1). This is the one file format that must be readable in 2046 with no running software; it is
also the thing OPEN-QUESTIONS #12 wants to "freeze" — there is currently nothing to freeze.

**Suggestion.** Write `docs/architecture/sidecar-schema.md` (and the corresponding section of
`ARCHIVE-README.txt`) *before the first line of ingest code*: every field, types, required vs
optional, the `qmember/memory/v1` versioning rule and how a v2 would coexist on disk, plus one
complete annotated example of `memory.json` and `group.json`. Resolve F1 and OPEN-QUESTIONS
#12 in it. This is a half-day that de-risks the only unfixable format decision.

### F7 (MINOR) — The PIN-gated link state should be cut from v1, and it currently contradicts the "GET-only public plane" claim

**What's wrong.** OPEN-QUESTIONS #8 calls shipping the PIN-gate mechanism "cheap", default
off, for a need nobody has asserted. It is not cheap: a third link state, a PIN entry page,
PIN hashing and storage (DB-only — F1 again), guess rate-limiting, a grant cookie/session for
gated viewers, admin UI, and `POST /m/{slug}/pin` — a write endpoint on the public plane that
01-context §4 and ADR 0009 repeatedly describe as "GET-only". The security posture's best
sentence ("a Go binary answering GET requests for unguessable URLs") is quietly falsified by a
default-off feature.

**Suggestion.** v1 link states: **active / removed**. Delete the PIN page, the POST endpoint,
and the gated state from the state machine; note in ADR 0007 that a gated state can be added
later (states are extensible; slugs and pages don't change). If a real "this group is
sensitive" need ever materialises, build it then with an actual requirement in hand.
Update OPEN-QUESTIONS #8(iii) from "ship it, default off" to "don't ship it".

### F8 (MINOR) — Delete the copyparty "emergency file browser" from the architecture

**What's wrong.** 01-context §5 and 02 §2.6 keep copyparty as an optional tailnet-only
fallback admin browser — a third-party service with an acknowledged sharing-code CVE history,
"optional" in exactly the way that becomes permanently installed. The emergency it hedges
("the custom admin UI breaks") is already covered twice: SSH + any file manager over the
deliberately human-readable tree, and the archive's whole design goal of being intelligible
without software.

**Suggestion.** Remove the mention from both documents. If the admin UI ever breaks, `ssh` +
`ls` + `sshfs`/`scp` is the emergency browser, and it needs zero patching.

### F9 (MINOR) — Speculative machinery: `migrate-layout` subcommand and `redirects.json` are built for changes the ADRs declare will never happen

**What's wrong.** ADR 0002 freezes the URL path shape "forever"; ADR 0005 freezes the on-disk
layout as write-once. Yet ADR 0004/0012 pre-commit to a `migrate-layout` subcommand and 02
§2.2 reserves `redirects.json` — code and contract surface for hypothetical future changes to
things the same documents promise not to change. Classic speculative generality; each is also
a thing CI and the runbooks must then cover.

**Suggestion.** Drop both from the v1 spec. Record one line in ADR 0002/0005: "if the shape
ever must change, add a redirect map / a resumable layout-migration subcommand *then*". The
escape hatch is the note, not pre-built machinery.

### F10 (MINOR) — Per-link daily byte budgets are a metering subsystem for an incident you can notice more cheaply

**What's wrong.** ADR 0007 / 03(c) require per-link daily byte accounting with a hot-link
alert. That means per-slug counters, persistence, thresholds, and alert plumbing — a small
metering feature — to detect "a link leaked and is being hammered", on an archive whose links
are 128-bit and deliberately never expire. The stated goal is merely *noticing*.

**Suggestion.** Notice more cheaply: one total-egress / requests-per-hour threshold on the
public listener (a couple of counters, one alert), plus the Caddy access log that already
exists for forensics. Add per-link accounting only after the first real incident shows the
coarse alarm is insufficient.

---

## What this review deliberately does NOT attack

For the record, as a YAGNI zealot I looked hard at these and they survive:

- **Building custom instead of adopting Immich/Nextcloud (ADR 0001).** The audio gap and URL
  ownership arguments are structural, and the upgrade treadmill of adopted platforms is the
  *larger* maintenance bill. Correct call.
- **tus resumable uploads (ADR 0008).** Multi-GB files over residential links; a failed
  capture is an unrecoverable loss. The complexity is bought by the one failure mode that
  matters, and the browser-page-first ordering is exactly right.
- **The conditional transcode itself (ADR 0006).** HEVC-only playback failure on a relative's
  phone violates the core promise; one-time ingest transcode with H.264/AAC is the boring,
  correct hedge. (Only the *queue's persistence* is over-built — F4.)
- **The backup plane's breadth (ADR 0011).** Five legs sounds baroque, but each survives a
  distinct named failure, the plain-file leg is the single best longevity idea in the design,
  and the *verification* schedule (drills ending with a phone scanning real paper) is the part
  most architectures fatally omit. Cut only the VPS leg (F2).
- **SQLite at all.** Tempting to say "load the sidecars into memory", but the index, sessions
  and (post-F4) nothing else is a fine, zero-daemon use of SQLite. Keep it — as the *cache*
  F1 demands it be.
- **Go + stdlib, no frameworks (ADR 0004); server-side single QR encoder (ADR 0014); typed
  pairing code (ADR 0015); manual updates + forward-only tested migrations (ADR 0012).** All
  are the simple option, and 0012's migration-fixture CI is a corner *not* cut that most
  hobby projects fatally do cut.

## Summary table

| # | Severity | Finding | One-line fix |
|---|---|---|---|
| F1 | Blocker | Link state / tombstones live only in the "rebuildable" DB | Link state into sidecars before schema v1 freeze |
| F2 | Major | VPS + self-hosted Kuma = second pet server | Hosted monitor + on-box check scripts; VPS only under CGNAT |
| F3 | Major | Dual wrappers + image/Trivy/SBOM/tarballs forever | systemd-only; Dockerfile is an afternoon later if ever needed |
| F4 | Major | Persisted transcode queue duplicates `regenerate` | Missing-derivative sweep; filesystem is the queue |
| F5 | Major | Tombstoned incremental sync for ~hundreds of rows | Full-list sync, replace mirror |
| F6 | Major | Sidecar schema — the #1 contract — undocumented | Write sidecar-schema.md before ingest code |
| F7 | Minor | PIN-gate state ships "default off"; breaks GET-only claim | Cut from v1; active/removed only |
| F8 | Minor | copyparty emergency browser | Delete; SSH is the emergency browser |
| F9 | Minor | `migrate-layout` + `redirects.json` pre-built for frozen things | Replace with a one-line ADR note |
| F10 | Minor | Per-link byte metering | One coarse egress alarm + existing logs |

Net effect if F2–F5 are adopted: the standing fleet drops from two servers to one, CI drops an
image pipeline, the drill matrix halves, two sync/queue mechanisms disappear, and the ops
budget claim of ~30 min/month becomes honest instead of optimistic — with zero loss to the
2046 promise. F1 and F6 are the two places where the corner was cut on the wrong side, and
both must land before the first real memory is ingested.
