# Qmember

> A QR code printed on paper in 2026 and glued into a photo album must, when scanned by a
> relative's phone in 2046, play the memory it points to.

Qmember is a small, self-hosted system for preserving the memories that don't fit on a
printed photo-album page: video clips, audio recordings, and anything else a phone can
capture. The owner uploads or records a memory, the server stores it and mints a stable
capability URL, and a QR code encoding that URL is printed and glued into the physical album
next to the related photos. Decades later, scanning the code opens a page that plays or
downloads the memory — no account, no app, no login required on the viewer's side.

It is a personal/family project, not a product: one admin, a small circle of viewers, and a
design that optimizes for **longevity and one-person maintainability** over features. See
`docs/BRIEF.md` for the full brief.

**Project status: architecture drafted and revised after a review round (2026-10-31) — see
[`docs/OPEN-QUESTIONS.md`](docs/OPEN-QUESTIONS.md).** No product code exists yet. All 20 ADRs
below are recorded as `proposed`: they are the architect's recommendation, not yet the owner's
sign-off (ADR 0020 follows explicit owner direction). Server code starts once OQ #13 (Go) and
OQ #4 (repo visibility) are answered (`docs/ROADMAP.md` M0); the other questions gate later
steps — see `STATUS.md` for what's next.

---

## Why this exists, and why it's a build, not an adopt

The project was scoped by comparing a from-scratch build against extending an existing
self-hosted gallery (Immich, PhotoPrism, Nextcloud+Memories, …) or buying a SaaS QR/share-link
product. All three lose, for structural reasons, not feature-counting:

- **Audio is a first-class asset here and an afterthought everywhere else.** The category's
  entire data model assumes photo/video; audio-only memories are explicitly out of scope for
  the market leaders.
- **A printed QR code is a 20-year promise about a URL**, and no existing platform lets you
  own that URL — you'd be welding unreprintable paper to a third party's routing table and
  survival (and both surveyed platforms have shipped breaking migrations in 2026 alone).
  Pre-signed object-storage links cap out at days, not decades.
- **The custom part is genuinely small**: a slug resolver, a JSON-sidecar reader, a
  server-rendered player page with native `<video>`/`<audio>`, range-request file serving, QR
  generation, and a minimal upload API — a weekend-sized core, versus a permanent upgrade
  treadmill on someone else's platform.

Full reasoning: [`docs/architecture/decisions/0001-build-thin-custom-layer.md`](docs/architecture/decisions/0001-build-thin-custom-layer.md).

## Architecture, in brief

Two sentences drive every decision (full version:
[`docs/architecture/01-context.md`](docs/architecture/01-context.md)):

1. **The printed URL must survive.** The domain, the slug format, and the mapping from slug
   to bytes on disk are the load-bearing components — everything else (server code, DB,
   Android app, host hardware, even the maintainer) must be replaceable without invalidating a
   single printed code.
2. **The design must survive two years of total neglect.** Every mechanism that assumes a
   maintainer remembers something has an off-box alarm on its age.

The shape that follows:

- **`qmember`** — a single static Go binary (stdlib `net/http`, `html/template`,
  `modernc.org/sqlite`, embedded `tus/tusd`, vendored QR encoder). No web framework, no SPA.
  Runs as two systemd units: a **public, GET-only viewer plane** (`/m/<slug>`, `/g/<slug>`,
  share links `/s/<token>`, the typed-code page `/c`, media bytes, behind Caddy) and a
  **Tailscale-only admin plane** (`/admin`, `/api/v1`, uploads, `/healthz`), separated by
  socket binding *and* process, so a proxy misconfiguration cannot expose the admin surface
  and an admin-side failure cannot take the viewer down. `qmember serve --viewer-only` runs
  the viewer from a bare data copy — the resurrection path.
- **Printed codes**: the QR code holds a real link (`HTTPS://<domain>/M/<SLUG>`) that opens in
  any phone's browser with no app. The **slug is the identity**, the domain is its best-known
  address: any Qmember server holding the data resolves any printed slug, the owner's app
  resolves scanned codes by slug even if the printed domain is gone, and anyone can type the
  printed code at `<address>/c`. Disposable, revocable, optionally expiring **share links**
  are separate from printed codes. ([ADR 0020](docs/architecture/decisions/0020-slug-is-identity-url-is-address-share-links.md))
- **`/srv/qmember`** — the actual system of record: plain files (`media/YYYY/MM/<ULID>/`) with
  a JSON sidecar per memory (schema in [`docs/architecture/sidecar-schema.md`](docs/architecture/sidecar-schema.md)),
  a human-readable `INDEX.csv`/`INDEX.html`, and SQLite as a **rebuildable index only** — link
  state, the printed slug, and every fact needed to recover live in the sidecars, not the DB.
- **Android app** — Kotlin + Jetpack Compose, minSdk 29: record video/audio or upload existing
  files, browse the library, view QR codes, scan a printed code, create share links. It holds
  no unique state and is never load-bearing; losing the app loses nothing. A **plain browser upload page ships first** and remains the permanent, app-free
  hedge (`/admin/upload`, tailnet-only).
- **Network**: public HTTPS for the viewer plane only; the admin/upload plane is
  Tailscale-only. No login form or POST endpoint exists on the public surface at all.
- **Storage & backup**: btrfs raid1 on the box (bit-rot self-healing), restic to a Hetzner
  Storage Box with provider-side snapshots as the immutability layer, a rotated local USB
  disk, and a quarterly plain-file copy at a relative's house that needs no software to read.
  Full 3-2-1(-plus) design: [`docs/architecture/decisions/0011-backup-restic-snapshots-plain-leg.md`](docs/architecture/decisions/0011-backup-restic-snapshots-plain-leg.md).
- **Runtime**: systemd only, no containers, no Kubernetes, no observability stack. Updates are
  **manual and deliberate**, never automatic, with forward-only expand/contract schema
  migrations. Monitoring is two hosted, fail-safe external services (uptime monitor +
  Healthchecks.io dead-man switches) — no self-hosted monitoring server.

Deliberately absent, and recorded so it stays absent: Postgres/Redis/MinIO, HLS or any JS
video player, an IdP, Kubernetes, fail2ban/CrowdSec, a persisted transcode job table, link
expiry by default, a PIN gate, and a standing VPS (it exists only as a CGNAT contingency). See
[`docs/architecture/02-containers.md`](docs/architecture/02-containers.md) §3 for the full list
and the ADR behind each refusal.

## Repository layout (proposed)

No code has been written yet; this is the monorepo shape the architecture implies. The repo
is **authoritative** for everything under `deploy/` — `bootstrap.sh` and `update.sh` install
or refresh the on-box copy at `/srv/qmember/config/host/` (never the reverse; the box's copy of
these scripts is a deployed artifact, not a source of truth, and the CI-vs-box drift is a
check worth adding once both exist).

```
Qmember/
├── server/                      # the qmember Go module
│   ├── cmd/qmember/             # main package: server, plus CLI subcommands
│   │                            #   (verify, reindex, regenerate, healthcheck, ritual,
│   │                            #    check-printed, admin reset-password, serve --plane/--viewer-only)
│   ├── internal/
│   │   ├── ingest/              # tus finalise, fsync ordering, ffprobe type gate (ADR 0005/0006/0008)
│   │   ├── slug/                # slug mint, checksum, case normalization (ADR 0003)
│   │   ├── linkstate/           # the one middleware in front of every /m/, /g/, /s/ route (ADR 0007)
│   │   ├── labels/              # print ledger + check-printed (ADR 0014)
│   │   ├── shares/              # share links: tokens, expiry, revoke (ADR 0020)
│   │   ├── sidecar/             # JSON sidecar read/write, schema versioning
│   │   ├── index/               # SQLite rebuildable index + INDEX.csv/html writer
│   │   ├── transcode/           # in-memory channel, sandboxed ffmpeg invocation (ADR 0006)
│   │   ├── qr/                  # the one vendored QR encoder (ADR 0014)
│   │   └── admin/               # session auth, pairing, admin handlers
│   ├── migrations/               # sequential SQL, embed.FS, PRAGMA user_version (ADR 0012)
│   ├── web/                      # html/template pages + one external stylesheet (CSP: no inline)
│   ├── vendor/                   # committed — no module proxy dependency in 2040 (ADR 0004)
│   └── testdata/                 # golden-QR fixtures (example.invalid only), per-schema-version DB fixtures
├── android/                      # single Gradle module, Kotlin + Compose (ADR 0013)
├── deploy/                       # authoritative source for on-box config (installed by bootstrap.sh)
│   ├── bootstrap.sh               # idempotent provisioning: packages, uid 2000, btrfs, units, timers
│   ├── update.sh                  # manual update ritual (ADR 0012)
│   ├── systemd/                   # unit + timer files
│   ├── Caddyfile
│   ├── restic-excludes.txt
│   ├── ddns/                       # DDNS updater script
│   └── wireguard-fallback.conf
├── docs/                         # architecture, ADRs, ops runbooks, research, reviews (see below)
├── .github/workflows/            # CI: server (Go) and app (Gradle) as separate jobs
├── README.md
└── STATUS.md
```

## Documentation map

**Start here if you're new to the project:** `docs/BRIEF.md` →
`docs/architecture/01-context.md` → `docs/OPEN-QUESTIONS.md`.

| Doc | What it covers |
|---|---|
| [`docs/BRIEF.md`](docs/BRIEF.md) | The original project brief: vision, scale, hard requirements. |
| [`docs/OPEN-QUESTIONS.md`](docs/OPEN-QUESTIONS.md) | **The 22 owner decisions** (#18–#22 added 2026-10-31). Each with options and a recommendation. Answer these before touching code. |
| [`docs/ROADMAP.md`](docs/ROADMAP.md) | Phased milestones from here to a QR code glued into a real album. |
| [`docs/ENGINEERING.md`](docs/ENGINEERING.md) | GitHub workflow, CI, test-coverage policy, release/update process, versioning, migration policy. |
| [`STATUS.md`](STATUS.md) | Status log: what exists today and the immediate next actions. |
| [`explorations/`](explorations/) | 2026-10-31 review round: three independent model runs (state, portability, mobile UX + prototypes) and an interactive comparison (`explorations/compare/index.html`). Inputs; folded into the ADRs. |
| **Architecture** | |
| [`docs/architecture/01-context.md`](docs/architecture/01-context.md) | System context: actors, external dependencies, trust boundaries, build/buy verdict, non-functional priorities. |
| [`docs/architecture/02-containers.md`](docs/architecture/02-containers.md) | Containers/components: the qmember binary, data root, Caddy, Android app, backup plane, monitoring, CI/release plane, what's deliberately absent. |
| [`docs/architecture/03-key-flows.md`](docs/architecture/03-key-flows.md) | Sequence-level walkthroughs: upload, group+print, viewer playback, backup+restore, hardware migration, software update. |
| [`docs/architecture/sidecar-schema.md`](docs/architecture/sidecar-schema.md) | The frozen JSON sidecar schema — the real system of record. |
| [`docs/architecture/decisions/`](docs/architecture/decisions/) | 20 ADRs (0001–0020), each a settled-as-proposed decision with context and consequences. |
| **Research** (inputs, superseded by architecture where they conflict) | |
| [`docs/research/existing-solutions.md`](docs/research/existing-solutions.md) | Why Immich/PhotoPrism/Nextcloud/SaaS were rejected. |
| [`docs/research/backend-stack.md`](docs/research/backend-stack.md) | Server language/stack evaluation. |
| [`docs/research/android-app.md`](docs/research/android-app.md) | Android capture/upload evaluation. |
| [`docs/research/selfhost-ops.md`](docs/research/selfhost-ops.md) | Network exposure, backup, and monitoring evaluation. |
| **Ops runbooks** | |
| [`docs/ops/CALENDAR.md`](docs/ops/CALENDAR.md) | The honest recurring-maintenance calendar (~1–1.5 h/month + one drill day/year) and the "if you only do three things" survival list. |
| [`docs/ops/DISK-FAILURE.md`](docs/ops/DISK-FAILURE.md) | Degraded-mirror and disk-replacement procedure. |
| [`docs/ops/PRINT-CHECKLIST.md`](docs/ops/PRINT-CHECKLIST.md) | First-production-run device matrix before gluing any QR code into a real album. |
| [`docs/ops/RESURRECTION.md`](docs/ops/RESURRECTION.md) | Bringing the archive back after a long outage from a disk and/or the source alone; its procedure is copied into `ARCHIVE-README.txt`. |
| **Reviews** (post-kickoff review pass; findings are folded into the ADRs above) | |
| [`docs/reviews/durability-ops-review.md`](docs/reviews/durability-ops-review.md) | Durability/ops review pass. |
| [`docs/reviews/security-privacy-review.md`](docs/reviews/security-privacy-review.md) | Security/privacy review pass. |
| [`docs/reviews/simplicity-maintainability-review.md`](docs/reviews/simplicity-maintainability-review.md) | Simplicity/maintainability review pass. |

Two runbooks are referenced by the architecture but not yet written —
`docs/ops/MIGRATION.md` (hardware migration; content already specified in
`03-key-flows.md` §(e)) and `docs/ops/DRILL-LOG.md` (the annual restore-drill log). Tracked as
near-term work in `docs/ROADMAP.md` and `STATUS.md`.

## License

Not yet decided — `docs/OPEN-QUESTIONS.md` #18 (recommendation: Apache-2.0 if public, with #4).
