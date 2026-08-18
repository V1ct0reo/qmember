# q-memb-r — Status

## 2026-08-18 — Kickoff

The kickoff phase is complete: the project has a brief, a researched architecture at three
granularities, 19 recorded ADRs, a post-review pass that revised several of them, and an
explicit list of decisions still waiting on the owner. **No code exists yet.** This entry
records what was produced today and what happens next.

### What was produced today (2026-08-18)

Project-facing documentation, written against the settled (as-*proposed*) architecture:

| Artifact | Path |
|---|---|
| Top-level README: what q-memb-r is, architecture summary, proposed repo layout, doc map | [`README.md`](README.md) |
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
