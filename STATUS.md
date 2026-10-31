# Qmember — Status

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
