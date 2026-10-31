# Qmember: where the project stands

**Snapshot:** 2026-10-31, repo at `d346987` ("Rebrand q-memb-r → Qmember").
**Method:** I read every file in the repo (README, STATUS, BRIEF, ROADMAP, ENGINEERING,
OPEN-QUESTIONS, FEEDBACK.md/.json, 01–03 architecture, sidecar schema, ADRs 0001–0019, the
three reviews, the four research docs and the three ops runbooks). Citations are `path:line` or
`path §section`. Each claim is labelled as one of:

- **[DOC]**: what the documents say
- **[OWNER]**: what the owner has actually decided
- **[ME]**: my own assessment or proposal

---

## 0. TL;DR

1. **The owner hasn't decided anything yet. Every architecture decision is a proposal.**
   `docs/FEEDBACK.json:2-4` is `{"answers": {}, "annotations": [], "general_notes": ""}`, and
   `docs/FEEDBACK.md:9,13` says "_None yet._" for both answers and annotations. I checked on 2026-10-31 that the main checkout is clean too: `~/q-memb-r/docs/FEEDBACK.json`, the file the review site writes to (`site/server.py:20,186`), is also empty and was last modified 2026-08-18. So no answers are sitting uncommitted. STATUS says to
   "treat it as the owner's decisions" (`STATUS.md:85-87`), but there is nothing in it. All 19
   ADRs are `proposed` (`README.md:18-19`, `STATUS.md:26-29`).
2. **The planning is unusually good and almost entirely about the server side.** It has a
   frozen-as-proposed URL contract, a sidecar schema, backup legs, drills and monitoring. Three
   adversarial reviews have already been folded in (`STATUS.md:26-29`). The data model and the
   user-facing experience are much thinner. A memory is "one media file plus a title and a
   note" (`sidecar-schema.md §1`). No document describes screens or the viewer's journey beyond
   a sequence diagram (`03-key-flows.md §(c)`).
3. **Nothing has been built.** There is no code, no GitHub remote, no domain and no hardware
   (`STATUS.md:30-33`, `README.md:91`).
4. **Calendar:** kickoff was 2026-08-18. Since then the only commit is a rename (2026-09-10).
   After 10 weeks the bottleneck is owner decision time, not design. A review site to collect
   those decisions already exists (`STATUS.md:77-86`, `site/server.py`) and hasn't been used.
5. **[ME] Next step:** one 60–90 minute M0 session on the review site to answer five questions
   (OQ #13, #4, #1, #7, #2). Then start M1 on `example.invalid`. Run three paper prototypes
   (below) in parallel, because they cost almost nothing and de-risk the one artifact that can't
   be changed later.

---

## 1. Status of each decision

### 1a. Decided by the owner [OWNER]

There are only two kinds of owner input.

| Item | Source |
|---|---|
| The brief: an Android capture app (no iOS), a self-hosted server, an admin plane, QR codes "per memory (or per group/batch)", easy hardware migration, easy 3-2-1 backups, link longevity, sensible security | `docs/BRIEF.md` (commit `80cf0b3`, owner-authored, co-written with an assistant) |
| The source will live in a GitHub repo (visibility still undecided) | `docs/BRIEF.md:59` |
| The project is named **Qmember** (formerly q-memb-r) | commit `d346987` |
| The project should be a family-scale, one-admin system that favours longevity over features | `docs/BRIEF.md:16-19` |

Nothing else counts as an owner decision. No ADR has an owner sign-off. FEEDBACK is empty.

### 1b. Proposed by the architect and internally reviewed, not signed off [DOC]

Everything in `docs/architecture/decisions/` is proposed. The content is consistent and
well-argued:

- **Build, don't adopt.** The two deciding reasons are that audio is treated as a first-class
  asset and that the project must own the URL scheme (ADR 0001).
- **URL.** `HTTPS://<short-domain>/M/<SLUG>`, with a 128-bit slug, uppercase base32 and a
  checksum character (ADR 0002/0003).
- **Server.** Go, a single static binary, stdlib only (ADR 0004).
- **Data.** The filesystem plus JSON sidecars is the system of record. SQLite is only a
  rebuildable index. Link state lives in the sidecar (ADR 0005, `sidecar-schema.md`).
- **Media.** Range serving, never HLS. A conditional H.264/AAC web copy that is backed up
  (ADR 0006).
- **Auth.** Capability URLs, states `active`/`removed` only, no PIN, and enforcement in
  middleware on every byte route (ADR 0007).
- **Uploads.** tus. The browser upload page ships before the app (ADR 0008).
- **Network.** A public GET-only viewer plane and a Tailscale-only admin plane, separated by
  socket binding (ADR 0009).
- **Operations.** systemd only (ADR 0010). restic, provider snapshots and a plain-file leg
  (ADR 0011). Manual updates with forward-only migrations (ADR 0012). Kotlin/Compose app
  distributed via GitHub plus Obtainium (ADR 0013). One server-side QR encoder (ADR 0014).
- **Smaller items.** Typed pairing code (ADR 0015). Wi-Fi-default uploads (ADR 0016). Hosted
  monitors plus dead-man switches on rituals (ADR 0017). btrfs raid1 (ADR 0018). LUKS+TPM on
  the box (ADR 0019).

**[ME]** I would sign off on almost all of this as it stands. I disagree in only three places,
all at the edges:

- the plain-leg filesystem (see PORTABILITY §3, R7)
- the lack of a viewer-only resurrection mode (PORTABILITY §4)
- the data model (UX.md)

### 1c. Open: the 17 owner questions [DOC]

All 17 in `docs/OPEN-QUESTIONS.md` are unanswered. By what they block:

| OQ | Topic | Blocks | Can it start in parallel? |
|---|---|---|---|
| **#13** | Go on the server | "all server code; the first commit's decision" (`OPEN-QUESTIONS.md:240`) | **No. This is first.** |
| **#4** | Repo visibility | "decide before the first push" (`:92`) | **No. This is first.** |
| **#7** | Second disk in the box | "the first thing done to the box" (`:158`) | Yes for code, no for the box |
| **#2** | CGNAT / static IPv4 | the whole exposure setup, and whether a VPS exists (`:59-60`) | Yes for code |
| **#1** | Domain | the first printed label, Caddy/DNS, the canary (`:40-41`) | Yes. Development uses `example.invalid` |
| #3 | Exposure split | listener design (`:76-77`) | Yes. A "no" would mean rewriting ADR 0009 |
| #5, #6 | Offsite target, plain-leg encryption | backup configuration, ARCHIVE-README | Yes, until M4 |
| #8 | Expiry / removal / PIN / robots | copy for the removed page | Yes |
| #9 | Storage ~2×, QuickSync CPU | box purchase | Yes for code |
| #10, #11, #12, #14, #15 | Build order, minSdk, second uploader, LDA, volume | app scope only | Yes |
| #16 | Drill cadence | healthz thresholds | Yes |
| **#17** | Second person | "blocks calling the project done" (`:294-295`). The ROADMAP makes it a criterion "no later than M1 going live for real" (`ROADMAP.md:235-241`) | Non-technical, but it gates "real" memories |

---

## 2. Contradictions and inconsistencies I verified

Severity is my assessment. Research documents are explicitly superseded by the architecture
(`01-context.md:5-7`), so I only list research/architecture differences where something
**dropped silently** that should have been kept.

### Substantive (affect behaviour or data)

1. **The plain-file leg says it carries no DB, but the rsync command ships `db/`.**
   - The claim: "No SQLite DB ships on this leg" (`ADR 0011:87`), plus "no DB, no TLS keys, no
     secrets" (`02-containers.md:152`) and "does NOT ship: … DB (auth hashes)"
     (`03-key-flows.md:201`).
   - The command excludes only `var/incoming/ var/snapshots/ var/caddy/ var/log/`
     (`ADR 0011:81-82`, `03-key-flows.md:198-199`). The data-root layout keeps the live index
     under `db/` (`02-containers.md:87`).
   - As written, the command copies `db/qmember.db`, including the admin Argon2 hash and the
     device-token hashes, onto the relative's disk.
   - Fix: add `--exclude db/`, and add a CI test that lists the plain-leg manifest.
2. **The worked-example slug isn't valid in the specified alphabet.** ADR 0003:16-17 specifies
   RFC 4648 base32 (`A–Z`, `2–7`). The example slug `7K3QM2XW9PL4T6VB8N0DZRHJ5F2`
   (`sidecar-schema.md:68`) contains `9`, `8` and `0`, so it isn't RFC 4648. It contains `L`,
   so it isn't Crockford either. The checksum algorithm isn't specified anywhere ("+1 checksum
   char", ADR 0003:17). Successors are told they can rewrite the server against this contract
   (`02-containers.md:80`), so the contract has to be exact.
3. **"Archive the label-sheet PDF into the data root" has no mechanism.**
   - The requirement appears at `03-key-flows.md:95`, `ADR 0014:24-25` and `ROADMAP.md:118`.
   - Printing is done by the browser from `@page` HTML (`ADR 0014:22`), so the server never
     sees a PDF.
   - The research deliberately avoids a server-side PDF library (`backend-stack.md` §5, "Print
     to PDF from the browser … no PDF library to maintain").
   - **[ME]** Archive the rendered label-sheet HTML plus the per-label SVGs plus a
     `labels.json` holding the exact encoded strings instead (PORTABILITY §4, M6).
4. **The brief's "anything else a phone can capture" / "potentially other media" doesn't fit
   schema v1.** README.md:7-8 and BRIEF.md:6 say that. The schema allows `kind ∈ {video,
   audio}` (`sidecar-schema.md:27`) and the ffprobe whitelist rejects everything else
   (`ADR 0006 §3`). That may be the right scope for v1, but nobody has said so to the owner.
   Adding photos later means a new `kind`, which may require `memory/v2` because unknown
   *values* aren't covered by the ignore-unknown-*fields* rule (`sidecar-schema.md §3`). It's
   cheaper to decide before the schema freezes. See UX.md §2.
5. **The domain-length limit is implied but never stated.**
   - The QR-density measurement assumes `QMB.DE` (6 characters) and a 44-character URL
     (`backend-stack.md` §5 table).
   - OQ #1 only says "QR density still favours short" (`OPEN-QUESTIONS.md:25`).
   - **[ME, from the standard QR capacity table; confirm with the golden test]** Version 3-Q
     holds 47 alphanumeric characters. `HTTPS://` + domain + `/M/` + 27 = 38 + domain, so
     **the domain must be ≤ 9 characters including the TLD**, or the code grows to version 4.
   - The documented lowercase fallback (version 4-Q, byte mode, 46 bytes —
     `PRINT-CHECKLIST.md:24-26`) only fits a domain of **≤ 8 characters**.
   - This is a hard criterion for OQ #1, and it should be written into OQ #1.
6. **OQ #1(b)'s example breaks OQ #1's own rules.** `m.vision4quality.de` (`:30-31`) is a
   ccTLD, identifies the owner's business, and is 19 characters long. That breaks the
   "non-identifying" and "avoid ccTLDs" criteria (`:23-24,34`) and the density limit above. The
   research's `qmb.de` / `.de` advice (`backend-stack.md` §5, "URL stability") was correctly
   superseded by ADR 0002, but the OQ example wasn't updated.
7. **Group ordering was dropped.** The research's group manifest held "ordering, and the file
   list" (`existing-solutions.md §5.1`). `group.json` has no order field
   (`sidecar-schema.md §2`), and membership lives only in each memory's `groups` array. So the
   order of a printed group page (an album page with three clips in story order) is undefined.

### Status and labelling inconsistencies (cosmetic, but they mislead)

8. **ADR 0018 is called "decided" but is `proposed`.** The filename is
   `0018-btrfs-raid1-decided.md`, the title says "decided now", 01-context.md:173 says
   "btrfs raid1 — decided", and OQ #7 says "no longer open" (`OPEN-QUESTIONS.md:147`). The
   status line says `proposed` (`ADR 0018:3`) and the owner hasn't said anything. The
   architect closed this question unilaterally.
9. **ADR 0010's filename is stale.** It is
   `0010-systemd-primary-compose-tested-alternative.md`, but the decision demotes Compose to
   "a documented afternoon, not a maintained artifact" (`ADR 0010:33-38`).
10. **ADR 0004 is stale after ADR 0010.** Its fallback consequence still mentions "scratch-thin
    images" (`ADR 0004:35`), but ADR 0010 removed images.
11. **The README links a path that no longer exists.**
    `docs/review/durability-ops-review.md` appears at `README.md:158`. The file is in
    `docs/reviews/`. `STATUS.md:89-90` says the tidy-up "is done", and `STATUS.md:69-72` still
    describes the old state.
12. **Branch name.** `ENGINEERING.md:19-21` says trunk is `main`, with the rename pending. The
    repo's default branch is still `master` (`git worktree list`: `~/q-memb-r
    [master]`).
13. **The README says code waits on all open questions. The ROADMAP says it doesn't.**
    - README.md:19-20: "Nothing gets built until the open questions are answered."
    - ROADMAP.md:47-50: M1 can start "in parallel with M0's slower items … as long as" OQ #13
      and #4 are settled.
    - **[ME]** The ROADMAP is right. Only #13 and #4 gate the first commit.
14. **The reviews say they covered "all 17 ADRs".** (`durability-ops-review.md:6`,
    `security-privacy-review.md:4`). There are 19. ADRs 0018 and 0019 were created *from* the
    reviews, so 0018/0019 have never been reviewed adversarially themselves.
15. **The album index sheet was lost.** The research suggests pasting "a printed index on the
    album's last page mapping fallback codes to titles … the final analogue backstop"
    (`backend-stack.md` §5, last bullet). It isn't in ADR 0014 or `PRINT-CHECKLIST.md`.
    **[ME]** Restore it (PORTABILITY M9).
16. **Root page `/` is unspecified, and the label points people at it.** The label's fallback
    shows the code plus "provenance line (bare domain only)" (`ADR 0002:49-51`,
    `03-key-flows.md:105-107`). Someone who types the bare domain lands on `/`, whose behaviour
    isn't defined. Only `/m/` and `/g/` are "never-404" (`ADR 0007:47-49`). A form on `/`
    would also be blocked by the specified CSP `form-action 'none'` (`02-containers.md` §2.3).
    **[ME]** Print the full fallback URL (`DOMAIN/m/7K3Q-…`) on the label, and make `/` a
    static page explaining "type the code printed under the QR". No form is needed.

**Not contradictions** (superseded research, and the architecture says so): the PIN POST
route (`backend-stack.md` §7), `?since=` sync (`android-app.md` §5.2), `derived/` excluded
from backup (`backend-stack.md` §3), the VPS/Kuma monitor (`selfhost-ops.md` §8), the envelope
at the relative's house (`selfhost-ops.md` §5.6 vs ADR 0019), `redirects.json`
(`selfhost-ops.md` §6.1 vs ADR 0002:45-48), and DDNS credentials in `config/`
(`selfhost-ops.md` §6.5 vs `02-containers.md` §2.2). The revision pass handled all of these
consistently.

---

## 3. Gaps (not contradictions, but implementation will hit them)

- **Successor-side items the docs mark as frozen haven't been written.**
  - `ARCHIVE-README.txt` content is "frozen at ADR level" (`02-containers.md:87`), but the text
    doesn't exist.
  - The `INDEX.csv` columns appear only as a review suggestion (`durability-ops-review.md`
    m2).
  - `docs/ops/MIGRATION.md` and `DRILL-LOG.md` don't exist (`README.md:162-165`).
- **There is no admin-credential bootstrap or reset command.** ADR 0005 classifies the admin
  credential as "re-creatable by a human" (`ADR 0005:48`). The CLI list is `verify`,
  `reindex`, `regenerate`, `healthcheck`, `ritual` (`02-containers.md:78`). There is no
  `qmember admin set-password`. A plain-leg restore (which has no DB) would leave nobody able
  to log in.
- **Placement isn't recorded.** Nothing records *where* a printed code was glued (which album
  and page). Print batches record *what* was printed (`sidecar-schema.md:39`), not where it
  went. UX.md §4 explains why placement matters more.
- **`recorded_at` is required and must be an exact ISO timestamp** (`sidecar-schema.md:33`).
  Digitised tapes and old recordings ("Christmas, probably 1987") can't honestly supply that.
  An approximate-date model is needed before the schema freezes (UX.md §3).
- **Viewer UX is a sequence diagram, not a design.** `03-key-flows.md §(c)` fixes the security
  properties, such as no OpenGraph tags and no memory→group link. It says nothing about copy,
  language (the family is German-speaking, judging by the research examples such as "Oma
  erzählt vom Krieg", `android-app.md` §5.4), elderly-friendly sizing, or what the removed and
  unknown pages say. The removed-page copy is OQ #8 (`OPEN-QUESTIONS.md:181`).

---

## 4. Real blockers to starting implementation

In order:

1. **OQ #13 (Go) and OQ #4 (repo visibility).** These are the only hard gates for the first
   commit (`ROADMAP.md:22-29,47-50`).
2. **Freeze the sidecar schema for real.** It must exist "before the first line of ingest
   code" (`sidecar-schema.md:4-5`). **[ME]** It isn't ready to freeze:
   - It lacks approximate dates.
   - It lacks people, place and placement fields.
   - Its example slug is invalid and its checksum algorithm is unspecified.
   - It has no group ordering.
   - It has no decision on non-AV kinds.

   These are cheap to add now and impossible to change once real memories are ingested.
   UX.md §3 proposes the additions.
3. **The plain-leg exclude bug (item 2.1).** Fix it on paper before writing `deploy/`.
4. **For the first *real* memory, not the first commit:**
   - OQ #17 (second person), per ROADMAP.md:235-241
   - OQ #1 (domain) before any label is printed

   The hardware decisions (#7, #2, #9) block the box but not the code.

There are **no technical blockers**. The open risk is that "everything is proposed" stays
that way.

---

## 5. What I would do next (ordered)

1. **M0 session (≈90 minutes, on the existing review site).**
   - Answer OQ #13, #4, #1, #7 and #2. Accept the recommendations unless there's a reason not
     to.
   - Add one line to each ADR: "accepted 2026-11-xx".
   - Write those answers into `FEEDBACK.json` so the next session has evidence.
2. **Choose the domain under hard constraints:**
   - .com/.net/.org
   - non-identifying
   - **≤ 9 characters including the TLD**
   - at a registrar with scoped DNS API tokens

   Register it for the maximum term now. It's cheap, and it removes the only irreversible
   dependency from the critical path.
3. **Schema v1 review (half a day).** Fold in the UX.md §3 additions:
   - `recorded_at_precision`
   - `people`, `place`, `placements`
   - group `order`
   - an explicit statement that photos are out of v1 (or define `kind: "photo"` now)

   Fix the slug example and specify the checksum. Write `ARCHIVE-README.txt` v0 and the
   `INDEX.csv` columns now, as documents. They are the successor's interface and should exist
   before the code that generates them.
4. **Fix the doc inconsistencies above.** It's one commit. Include the plain-leg `--exclude
   db/`.
5. **Run three cheap paper prototypes before M1, since they protect the unfixable artifact:**
   - (a) print sample labels at 18 and 22 mm for a candidate domain using any QR tool
   - (b) run them through the PRINT-CHECKLIST device matrix to settle uppercase vs lowercase
     early
   - (c) glue one into a real album page under a sleeve
6. **M1 walking skeleton** (ROADMAP M1). Add one item: `qmember serve --viewer-only`
   (PORTABILITY M2). It is also the simplest dev loop, so it doesn't cost extra.
7. **Name the second person (OQ #17)** before the first memory that matters is ingested.
8. Create the GitHub repo, rename `master` → `main`, and apply the ENGINEERING §4 checklist.
