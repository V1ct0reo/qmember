# Qmember — Research exploration: where does the project stand?

**Status:** exploration output (this file only; nothing outside `explorations/out/` was touched).
**Method:** read the entire repository: `README.md`, `STATUS.md`, `docs/BRIEF.md`,
`docs/ROADMAP.md`, `docs/ENGINEERING.md`, `docs/OPEN-QUESTIONS.md`, all of
`docs/architecture/` (incl. all 19 ADRs and `sidecar-schema.md`), `docs/research/`,
`docs/reviews/`, `docs/ops/`, and `docs/FEEDBACK.md` / `docs/FEEDBACK.json`.
Conventions: **(docs)** = what the documents say, with `path:line` citations; **(owner)** =
what the owner has actually decided; **(proposal)** = my own opinion in this exploration.

---

## 1. Headline

The kickoff is complete and of unusually high quality: a full architecture at three
granularities, 19 ADRs, three adversarial review passes already folded back into the ADRs, ops
runbooks, and a roadmap — but **zero of it has the owner's signature**, the owner-feedback file
is empty, and no system code exists. The project is a well-finished design waiting on a human.

## 2. What actually exists on disk (docs)

| Category | Reality |
|---|---|
| Planning docs | Complete and internally cross-referenced. Brief (`docs/BRIEF.md`), context/containers/flows (`docs/architecture/01…03`), frozen sidecar schema (`docs/architecture/sidecar-schema.md`), 19 ADRs (`docs/architecture/decisions/`), 3 review passes (`docs/reviews/`), 3 ops runbooks (`docs/ops/`), 4 research inputs (`docs/research/`) |
| Roadmap & process | `docs/ROADMAP.md` (M0–M4 + "ongoing"), `docs/ENGINEERING.md` (solo-maintainer practices, §1–6), `STATUS.md` (kickoff log with ranked next actions) |
| Code | **Almost none.** The claim "No code exists yet" (`README.md:18`, `STATUS.md:7,30-31`) is true for the product (no `server/`, `android/`, `deploy/`) but slightly false for the repo as a whole: the kickoff review site (`site/server.py`, stdlib, plus vendored `marked`/`mermaid`) exists and works — `STATUS.md:82-84`. A nuance worth knowing, not a problem. |
| Owner feedback | `docs/FEEDBACK.json` is literally `{"answers": {}, "annotations": [], "general_notes": ""}`; `docs/FEEDBACK.md` says "None yet." under both headings (`docs/FEEDBACK.md:9,13`). |
| Git | Local repo only, branch `t3/2bf8715a` (this worktree), no remote configured (`STATUS.md:32-33` says default branch `master` — this worktree is on an experiment branch, consistent with a not-yet-created GitHub repo). |

## 3. The decision ledger (docs)

### 3.1 What the owner has decided (owner)

**Nothing.** The one file designed to hold owner decisions (`docs/FEEDBACK.json`) is empty.
Every ADR status line in the repo reads `proposed` (`README.md:17-20`; confirmed across all 19
ADR status lines). The architect's recommendations are written to be *easy to accept*: every
open question carries a recommendation, and accepting the recommendation as-is is explicitly
counted as a valid recorded decision (`docs/ROADMAP.md:35-37`).

### 3.2 What the architect has settled internally (docs, "proposed")

Practically everything structural. The spine:

- **Build, not buy/adopt** — thin custom layer; audio first-class; own the URL
  (`docs/architecture/decisions/0001-build-thin-custom-layer.md:25-29`).
- **Own the printed URL scheme** — dedicated short domain, `/m/<SLUG>`, rolling max-term
  registration, RDAP monitoring, registrar in the succession envelope
  (`docs/architecture/decisions/0002-own-the-printed-url-scheme.md:33-53`).
- **Slug = 128-bit uppercase base32 + checksum**; whole URL uppercased; resolver
  case/hyphen-normalises (`docs/architecture/decisions/0003-slug-date-prefix-crockford-base32.md:14-21`).
- **Go single static binary** (pending owner sign-off, OQ #13)
  (`docs/architecture/decisions/0004-go-single-static-binary.md:14-31`).
- **Filesystem + JSON sidecars = system of record; SQLite rebuildable index; link state lives
  in sidecars** (`docs/architecture/decisions/0005-filesystem-sidecars-sqlite-index.md:19-33`,
  `docs/architecture/sidecar-schema.md:19-60`).
- **Two-plane exposure**: public GET-only viewer plane; Tailscale-only admin plane, split by
  socket binding, fail-closed (`docs/architecture/decisions/0009-two-plane-exposure-socket-binding.md`).
- **Capability URLs, no PIN gate, active/removed only**; link-state middleware in front of
  every byte route (`docs/architecture/decisions/0007-auth-capability-urls-local-admin.md:27-62`).
- **btrfs raid1** (titled "decided", `docs/architecture/decisions/0018-btrfs-raid1-decided.md`).
- Backup: restic from btrfs snapshots to Hetzner (immutability = provider snapshots — the
  delete-less-credential claim was honestly retracted) + USB + plain-file leg
  (`docs/architecture/decisions/0011-backup-restic-snapshots-plain-leg.md`).
- Build order: browser upload page first, Android app second, no capture PWA
  (`docs/architecture/decisions/0008-tus-resumable-uploads-browser-page-first.md`).

### 3.3 What is genuinely open (docs)

All 17 owner questions (`docs/OPEN-QUESTIONS.md:12-295`), of which the sequence-critical ones:

| # | Question | Why it gates |
|---|---|---|
| 13 | Go on the server | "first commit's decision" (`docs/OPEN-QUESTIONS.md:238-240`) |
| 4 | Repo visibility (public/private) | "decide before the first push" (`:92`) |
| 7 | Second disk | "first thing done to the box" (`:158`) |
| 1 | Domain choice + registrar | gates the first real print (`:40-41`) |
| 2 | CGNAT / static IPv4 | whole network branch (`:59-60`) |
| 9 | ~2× web-copy storage + QuickSync CPU | box purchase (`:197`) |
| 8 | retention/expiry/removal copy | removed-page wording + admin UX (`:181`) |
| 10/11/12 | build order, minSdk, second uploader | M1/M3 scope (`:210,219,230`) |
| 15/16 | volume, drill cadence | sync + cal thresholds (`:258,278`) |
| 17 | the second person | "blocks calling the project done" (`:294-295`) |

Plus two gaps **not** in the open-questions list (see contradictions below): the **license**
(`README.md:167-169` defers it to OQ #4, but OQ #4 asks only visibility — the question does not
actually exist anywhere) and, implicitly, Android signing-key custody beyond "keystore in the
password manager + succession envelope" (`docs/architecture/decisions/0013-android-kotlin-compose-github-distribution.md`, distribution section).

## 4. Contradictions found (docs vs docs; docs vs owner)

None of these are architectural — the review passes already reconciled the big ones (PIN gate
cut, link state moved to sidecars, VPS cut, Compose demoted). What remains:

1. **README doc-map is stale on one path.** `README.md:158` still links the durability review
   at `docs/review/…` (singular) while the file lives at `docs/reviews/durability-ops-review.md`
   and `STATUS.md:89-90` claims that tidy-up "is done". Cosmetic.
2. **The license question doesn't exist where the repo says it does.** `README.md:167-169`
   says license is "tracked alongside repo visibility in `docs/OPEN-QUESTIONS.md` #4"; OQ #4
   (`docs/OPEN-QUESTIONS.md:79-92`) contains only visibility. Meanwhile `docs/ROADMAP.md:40`
   requires "the visibility and license decided" as an M0 gate. **The license is untracked but
   blocking.** (Proposal: add it as OQ #18 — for a family archive the sensible answer is a
   permissive license with a no-warranty spirit, e.g. MIT/Apache-2.0, so a stranger in 2040 can
   legally rebuild from the public repo.)
3. **ADR 0018's status says `proposed` while its title says "decided".**
   `docs/architecture/decisions/0018-btrfs-raid1-decided.md` resolves OQ #7's filesystem half
   but its own status line is still `proposed`. Technically correct (owner sign-off pending)
   but the README's blanket "all 19 ADRs recorded as `proposed`" (`README.md:18`) and this
   title are easy to misread as inconsistent confidence levels.
4. **The task framing ("no code", repo contains only planning) vs `site/`.** The review-site
   server is real, working code (`site/server.py`; `STATUS.md:77-84`). Harmless, but anyone
   auditing "what runs" should know a stdlib web server on port 8791 is part of this repo.
5. **OWNER-driven tension, not contradiction:** the schema-freeze documents are written as if
   v1 will be built soon, but nothing is accepted yet — and the *first* open question the
   review passes fixed (link state in sidecars) is already baked into the frozen schema
   (`docs/architecture/sidecar-schema.md:37-60`). If the owner's answers overturn any
   load-bearing ADR (unlikely but possible, e.g. rejecting Go ⇒ ADR 0004's fallback reworks
   deployment ADRs, `docs/OPEN-QUESTIONS.md:236-238`), the frozen parts mostly survive; they
   were deliberately designed domain- and runtime-independent.

## 5. Real blockers to implementation (docs)

Not many, and they are all human/asset decisions, not design holes:

- **Owner sign-off on the 17 OQs** — the ADRs themselves say M0 precedes a line of production
  code (`docs/ROADMAP.md:15-37`); three questions gate the very first actions (above, §3.3).
- **A domain actually registered** — blocks only real printing (M2b), not engineering: slug
  format, QR pipeline and CI are domain-independent via `example.invalid`
  (`docs/OPEN-QUESTIONS.md:40-41`).
- **`docs/ops/MIGRATION.md` and `docs/ops/DRILL-LOG.md`** — referenced by the architecture but
  not yet written; content is already fully specified as a transcription task in
  `docs/architecture/03-key-flows.md:235-274` (`README.md:162-165`).
- **GitHub repo + branch protection + secret scanning** — mechanical, gated on OQ #4
  (`docs/ENGINEERING.md:115-125`).
- **The second person** — nothing technical, but the architecture says its own 20-year claim
  is "dishonest until this has an answer" (`docs/OPEN-QUESTIONS.md:294-295`).

## 6. What I would do next (proposal)

Ordered, concrete, and mostly identical in spirit to `STATUS.md:36-65` with two additions:

1. **Record the owner's answers now, trivially.** Run the review site, answer the 17 questions
   (most are "accept the recommendation"), save `FEEDBACK.json`, flip affected ADR statuses to
   `accepted`. This costs an hour and removes the single biggest inertia. For any answer that
   is "accept all recommendations", write that as one line per question — the ADRs reference
   *question numbers*, not answers (`docs/OPEN-QUESTIONS.md:36-37`).
2. **Add OQ #18: license** (close the tracking gap; propose MIT or Apache-2.0).
3. Answer the three "first-thing" items first: #13 (Go), #4 (visibility), #7 (second disk).
4. **Fix the two doc defects** (README `docs/review/` link; MIGRATION.md + DRILL-LOG.md
   transcription) — an afternoon.
5. **Start the M1 walking skeleton** in parallel with M0's slow items (the roadmap itself
   allows this, `docs/ROADMAP.md:47-50`): ingest fsync ordering, slug minting, link-state
   middleware, reindex, browser upload page — all testable on `example.invalid`.
6. **Treat OQ #17 as a real M1-done criterion**, not a someday item: name the second person
   before the archive holds anything that matters (`docs/ROADMAP.md:235-241`).
7. Before first print: execute `docs/ops/PRINT-CHECKLIST.md` (device matrix on the real
   domain). This is the only step that later cannot be undone.

## 7. Overall assessment (proposal)

This is a project where the paperwork is an order of magnitude ahead of the code, and the
paperwork is good: the review passes are genuine adversarial passes, their fixes are already
in the ADRs (most visibly ADRs 0007/0011/0017/0018), and the failure-first framing ("slug must
survive", "two years of neglect") is consistently applied across documents
(`docs/architecture/01-context.md §1`). The risk is not design quality — it is that the owner
never signs, the questions stay open, and momentum dies in review. The whole plan reduces, at
its weakest point, to one empty JSON file and one unnamed person. Answering `FEEDBACK.json`
and naming the successor are worth more than any further architecture work.
