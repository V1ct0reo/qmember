# Qmember — State of the Project

**Independent read, 2026-10-31.** Every tracked file in the repository was read: 46 files,
40 Markdown documents (8,144 lines), 19 ADRs, 3 architecture documents, 4 research documents,
3 adversarial reviews, 3 ops runbooks, the sidecar schema, and the kickoff review site
(`site/`). No file outside `explorations/out/` was modified.

**Citation convention.** `path:line` points at a specific line; `path §section` points at a
whole section. Every factual claim below is traceable to one of them. Three kinds of statement
are kept visibly separate:

- **(D)** what the documents say;
- **(O)** what the owner has actually decided;
- **(M)** my own judgement.

---

## 0. The short answer

Qmember is a **pre-decision architecture**, not a project in progress. The thinking is
unusually good — better than most funded projects get — but **no owner decision exists**
(§2), **no product code exists** (`STATUS.md:30-31`), and **19 of 19 ADRs are still
`proposed`** (`README.md:18-20`). The repository is blocked on roughly **six owner answers and
five document defects**, not on engineering risk. The most consequential defect is
architectural, not editorial: the admin plane's fail-closed bind can take the *viewer* plane
down with it (C1, §5).

---

## 1. What actually exists

| Layer | State | Evidence |
|---|---|---|
| Product code | **None.** `server/`, `android/`, `deploy/`, `.github/workflows/` do not exist | `STATUS.md:30-31`; `README.md:91` |
| Architecture | Complete draft, internally reviewed, revised once | `docs/architecture/01-context.md`, `02-containers.md`, `03-key-flows.md` |
| Decisions | 19 ADRs, **all `proposed`**, several "owner sign-off requested" | `rg '^\*\*Status' docs/architecture/decisions` |
| Open questions | 17, **all unanswered** | `docs/OPEN-QUESTIONS.md:3-8`; `docs/FEEDBACK.md:8-14` |
| Owner feedback | **Empty scaffold** | `docs/FEEDBACK.json` is `{"answers": {}, "annotations": [], "general_notes": ""}` |
| Ops runbooks | 3 written (calendar, disk failure, print checklist); **2 missing** (`MIGRATION.md`, `DRILL-LOG.md`) | `README.md:162-165`; `docs/ROADMAP.md:43-45` |
| Review tooling | Working local stdlib site (`site/server.py`) with vendored marked/mermaid | `site/server.py`; `STATUS.md:77-87` |
| Repository | 4 commits, no remote, worktree branch `t3/d92fbf32` | `git log --oneline`; `git remote -v` (empty) |
| Tests / CI / releases | None | as above |

Two hygiene facts worth recording: `site/__pycache__/server.cpython-312.pyc` is **tracked**
(a compiled artifact in git), and the docs say the default branch is `master` while this
worktree is on `t3/d92fbf32` (`STATUS.md:32`; `docs/ENGINEERING.md:19-21`).

**Maturity label (M):** "architecture complete, decision-empty". Calling this "kickoff" is
accurate for the documents and misleading for the project: four independent review passes have
already happened, and the remaining work is mostly *sign-off plus transcription*, not design.

---

## 2. The owner-decision finding (the single most important state fact)

The exploration brief assumed `docs/FEEDBACK.md` contains the owner's answers to the open
questions. **It does not.**

- `docs/FEEDBACK.json` is the untouched scaffold: `answers` is `{}`, `annotations` is `[]`,
  `general_notes` is `""`.
- `docs/FEEDBACK.md` renders that emptiness as `_None yet._` under both "Answers" and
  "Annotations" (`docs/FEEDBACK.md:8-14`).
- `site/server.py` *generates* `FEEDBACK.md` from the JSON, so this is not a stale copy — it
  is the current, authoritative state.

Consequences that must not be glossed over:

1. **There are zero owner decisions.** Every "decided", "settled", and "chosen" in the
   architecture is an **architect recommendation**, even where the prose is assertive. The
   status lines are honest about this (`proposed`); the prose sometimes is not (C4).
2. **`STATUS.md:85-87` instructs the next session to "read `docs/FEEDBACK.md` first — it
   contains the owner's answers … Treat it as the owner's decisions; update ADR statuses
   accordingly."** A session that follows that instruction literally finds nothing and may
   either stall or, worse, mistake the architect's recommendations for sign-off. This is the
   most likely way the project silently proceeds on unratified decisions (C6).
3. **The 17 questions are not evenly blocking.** Four gate the first commit, one gates the
   first printed label, and one gates the honesty of the 20-year claim (§6). Treating them as
   one monolithic "answer all 17" gate is why nothing has moved.

### What "decided" can honestly mean today (O)

The only owner-authored statements in the repository are in `docs/BRIEF.md`. They are scope,
not design:

- personal/family project, one admin, small viewer circle (`BRIEF.md:14-20`);
- video **and audio** are first-class; other phone-capturable media is in scope
  (`BRIEF.md:5-12`);
- a QR code per memory **or per group/batch** (`BRIEF.md:10-12`);
- Android only, no iOS (`BRIEF.md:24`);
- self-hosted, easy hardware migration, tested restore, 3-2-1 backups (`BRIEF.md:36-42`);
- link longevity outranks features (`BRIEF.md:41-42`);
- simplicity and durability over feature count (`BRIEF.md:16-20`).

Everything else — domain, hosting, language, filesystem, link states, QR scope, label design —
is **recommended, not decided**.

---

## 3. What is actually settled *as proposed* (D)

This is the architecture's real content, grouped by layer. It is coherent; the citations are
here so the owner can ratify or reject each block rather than re-litigating the whole document.

### 3.1 The URL contract
- Printed payload is `HTTPS://<domain>/M/<SLUG>`, fully uppercased; `/G/<SLUG>` for groups;
  path shape frozen forever (`docs/architecture/decisions/0002-own-the-printed-url-scheme.md:27-28,45-48`).
- Slug: 128 random bits, RFC 4648 base32 unpadded uppercase (26 chars) + 1 checksum char =
  27; EC-Q; 4-module quiet zone; case and hyphens normalised before mux dispatch
  (`.../0003-slug-date-prefix-crockford-base32.md:16-21`).
- Every printed label also carries a human-readable fallback (hyphen-grouped code + checksum +
  bare-domain provenance line) (`0002:49-52`; `0003:20-21`).
- Domain: short, non-identifying `.com/.net/.org`, scoped DNS API token, annual top-up back to
  max term, prepaid balance, registrar lock, RDAP expiry alerts at 120/90/60/30 days, two
  off-domain renewal mailboxes, successor as registrar contact (`0002:29-44`).

### 3.2 The system of record
- `/srv/qmember` on btrfs raid1; `media/YYYY/MM/<ULID>/original.<ext>` + `memory.json`;
  `groups/<ULID>/group.json`; SQLite is a **rebuildable index only**
  (`docs/architecture/decisions/0005-filesystem-sidecars-sqlite-index.md:21-29`).
- The **slug and link state live in the sidecar**, so total DB loss cannot orphan a printed
  code or resurrect a removed memory (`0005:27-29`; `sidecar-schema.md:23,37-41`).
- Ingest durability order is a requirement: temp → fsync → rename → fsync(dir) → sidecar →
  fsync → fsync(dir); "sidecar exists ⇒ media is complete" (`0005:30-43`).
- `derived/` is backed up because for non-H.264 originals it is the only 2046-decodable copy
  (`0005:52-59`).
- Sidecar schema `qmember/memory/v1` is frozen, additive-only, readers ignore unknown fields
  (`sidecar-schema.md:19-39,107-112`).

### 3.3 Exposure and auth
- Public viewer plane: Caddy on 80/443 → `127.0.0.1:8080`, GET-only, no login form, no POST
  (`docs/architecture/decisions/0009-two-plane-exposure-socket-binding.md:28-43`;
  `01-context.md:126-132`).
- Admin plane: second listener bound **only** to the Tailscale address, TLS via
  `tailscale cert`, fail-closed bind, admin routes absent from the public mux
  (`0009:45-76`).
- Link states v1: `active` / `removed` only; the PIN gate was cut; enforcement is one
  middleware in front of **every** page *and byte* route; removed means the bytes stop
  (`docs/architecture/decisions/0007-auth-capability-urls-local-admin.md:29-46`).
- Capability scope never expands upward: a memory page shows its group title as text, never a
  link to `/g/` (`0007:50-55`).
- Leak response: print batches recorded on the link; bulk remove by group and by print batch;
  `notice_text` (`0007:56-62`).

### 3.4 Ingest, media, runtime
- tus resumable uploads; browser upload page ships **before** the Android app; SHA-256 verify;
  ffprobe type whitelist; extension never from the client filename
  (`docs/architecture/decisions/0008-tus-resumable-uploads-browser-page-first.md`;
  `03-key-flows.md:16-79`).
- `http.ServeContent` for range requests; no HLS; conditional one-time transcode to
  H.264/AAC +faststart; failure falls back to the original and alarms
  (`0006`; `02-containers.md:78`).
- One static Go binary, stdlib where it counts, vendored deps, `CGO_ENABLED=0`
  (`0004:13-29`).
- systemd only, one unit, no containers; manual forward-only migrations
  (`0010`, `0012`; `02-containers.md:130-143`).

### 3.5 Durability
- Four legs: live btrfs raid1 → rotated USB restic → Hetzner Storage Box restic with
  provider-side snapshots as the immutability layer → quarterly **plain-file** disk at a
  relative's house, rsync without `--delete`, scrubbed at every rotation
  (`docs/architecture/decisions/0011-backup-restic-snapshots-plain-leg.md:34-41,74-100`).
- The plain leg carries media + sidecars + `INDEX.csv` + `ARCHIVE-README.txt` + the binary,
  and **no DB, no TLS keys, no secrets** (`0011:85-95`).
- LUKS+TPM on the live box; restic encryption elsewhere; envelope in a third location
  (`docs/architecture/decisions/0019-confidentiality-at-rest.md:23-29`).
- Annual drill ends with a phone scanning a **physically printed QR from a real album**
  against a restored scratch box (`03-key-flows.md:208-229`).
- Monitoring is off-box and fail-safe: hosted uptime monitor + Healthchecks.io dead-man
  switches; every manual ritual is age-tracked (`0017`; `docs/ops/CALENDAR.md:22-35`).

### 3.6 Print
- One server-side encoder, SVG for print and PNG for the app; the app never generates codes
  (`docs/architecture/decisions/0014-qr-server-rendered-single-encoder.md:15-21`).
- Golden test decodes the generated symbol and asserts the decoded URL routes through the real
  mux, fixtures on `example.invalid` (`0014:26-29`).
- A device matrix runs once, on the real domain, at final size, before anything is glued
  (`docs/ops/PRINT-CHECKLIST.md:9-28`).
- Every print run records a batch ID and archives the label-sheet PDF
  (`0014:22-25`; `03-key-flows.md:93-96`).

---

## 4. Decision ledger

Columns: **item**, **status**, **who must move**, **what it unblocks**. "Recommended" means the
architecture has a clear position but the owner has not ratified it.

| # | Item | Status | Who | Unblocks |
|---|---|---|---|---|
| 1 | Scope: family archive, video+audio, QR per memory/group, Android only, longevity first | **Decided** (owner-authored brief) | — | everything |
| 2 | Domain name, registrar, term strategy | Open (OQ #1) | Owner | first real print, DNS/TLS, canary |
| 3 | CGNAT vs public IPv4 | Open (OQ #2) | Owner (one `curl`) | network design, VPS-or-not |
| 4 | Public viewer / Tailscale-only admin split | Recommended, unratified (OQ #3) | Owner | listener design, all runbooks |
| 5 | Repo visibility | Open (OQ #4) | Owner | first push, CI, release pipeline |
| 6 | Offsite target and budget | Open (OQ #5) | Owner | backup scripts, drill |
| 7 | Plain-leg host and encryption | Open (OQ #6) | Owner | rotation procedure, README |
| 8 | Second disk in the box | Open (OQ #7) | Owner | provisioning (first act on the box) |
| 9 | Retention / removal / no-PIN / noindex policy | Recommended, unratified (OQ #8) | Owner | removed-page copy, admin UI |
| 10 | ~2× storage for web copies + QuickSync hardware | Open (OQ #9) | Owner | box purchase, disk sizing |
| 11 | Browser-first, app-second, no PWA capture | Recommended, unratified (OQ #10) | Owner | v1 milestone cut |
| 12 | Android minSdk | Recommended 29 (OQ #11) | Owner | app scaffolding only |
| 13 | Second uploader | Deferred (OQ #12) | Owner (later) | nothing (field reserved) |
| 14 | Go on the server | Open (OQ #13) | Owner | **all server code** |
| 15 | Google Limited Distribution Account | Recommended (OQ #14) | Owner | 2027 app distribution |
| 16 | Volume assumption (low hundreds) | Recommended (OQ #15) | Owner | admin search scope, full-list sync |
| 17 | Drill cadence (annual) | Recommended (OQ #16) | Owner | health thresholds, runbooks |
| 18 | Second person / successor | Open (OQ #17) | Owner | honesty of the 20-year claim |
| 19 | URL scheme, slug format, sidecars, link states, exposure model, backup topology, runtime, print pipeline | Recommended, unratified (19 ADRs) | Owner | implementation |

**Read (M):** items 14, 5, 8, 2 are the four that actually stop work. The rest can be answered
in parallel or deferred without blocking the walking skeleton.

---

## 5. Contradictions, defects, and unstated consequences

Ordered by consequence, not by how easy they are to fix. Each entry says what the documents
say, why it matters, and the smallest correct fix.

### C1 — A fail-closed admin bind can kill the viewer plane (architectural)

**D:** Tailscale is classified **fail-safe**: "Playback unaffected (fail-safe)"
(`01-context.md:55`). The admin listener "binds to the explicitly configured address or the
process exits non-zero — no wildcard fallback, ever", with `After=tailscaled.service` and a
bounded retry (`0009:49-53`). But the runtime is **one systemd unit** running **one binary**
(`02-containers.md:132`).

**Why it matters:** if the tailnet address is absent for longer than the retry window — expired
node key, tailscaled crash loop, account/SSO problem, a changed tailnet IP, a restored box that
joins the tailnet after the service starts — the *process* exits, and the public viewer plane
dies with it. That converts a fail-closed admin control into a **fail-total** public outage,
precisely during the neglect window the design claims to survive. The public plane has no
dependency on Tailscale; it should have no *lifecycle* dependency either.

**Fix (M):** two supervisors, not one. Either two processes (`qmember viewer`, `qmember admin`)
or one process with independent listener lifecycles where the admin listener may fail-closed
and exit **its own** unit while the viewer listener keeps serving. The fail-closed invariant
belongs to the admin listener, not to the process. Add a CI test: "admin bind failure leaves
the viewer listener serving". This is a one-paragraph ADR 0009 edit and a unit-file split; it
is cheap now and expensive after the first outage.

### C2 — Three different thresholds for starting M1

**D:**
- `README.md:19-20`: "Nothing gets built until the open questions are answered."
- `docs/ROADMAP.md:35-37`: all 17 must have a recorded owner decision.
- `docs/ROADMAP.md:47-50`: M1 **can start in parallel** once Go and repo visibility are settled.
- `STATUS.md:39-44`: "Nothing in M1 … before at least these **three** are answered" (adds the
  second disk).

**Why it matters:** a solo owner reading three documents gets three gates, so the safest
reading ("answer everything") wins and nothing starts. The roadmap even contradicts itself
nine lines apart.

**Fix (M):** one canonical gate, stated once: **Go (OQ #13) + repo visibility (OQ #4) gate the
first commit; the second disk (OQ #7) and CGNAT check (OQ #2) gate provisioning; the domain
(OQ #1) gates printing only.** Delete the other two formulations or link them to this one.

### C3 — A printed group/page code silently widens forever

**D:** Group pages "re-evaluate each member's state independently" and omit removed members
(`0007:52-53`); membership lives in each memory's `groups` array
(`sidecar-schema.md:103-105`). The print checklist is explicit: printing a group code "shares
every **current and future** member of that group with whoever holds the page"
(`docs/ops/PRINT-CHECKLIST.md:38-39`).

**Why it matters:** the entire premise is that the printed artifact is immutable. Here the
*paper* is immutable but its *meaning* mutates: a label glued in 2026 next to four memories
will, in 2040, also open whatever was added to that group in the meantime — possibly something
private, possibly something added by a different uploader. "Future members" is not a feature
when the viewer cannot know the set changed.

**Fix (M):** freeze the manifest at print time. A label records `member_ids[]` (or a
`manifest_hash` plus the list) and the `/g/<slug>` page renders exactly that set, while still
evaluating each member's *link state* live. Adding memories later does not change an existing
label; the admin UI says "2 memories were added after this label was printed — print a new
label to include them." This keeps ADR 0007's containment rule intact (removed members are
still omitted) and makes the artifact's meaning as stable as its bytes. Cost: one extra
"reprint to include" step, which is the correct price for paper. See `UX.md` §4.

### C4 — "All ADRs are proposed" vs "the filesystem is decided"

**D:** `README.md:18-20` and `STATUS.md:27-29` say all 19 are `proposed`, none `accepted`.
`docs/architecture/decisions/0018-btrfs-raid1-decided.md:1` is titled "**decided** now";
`docs/OPEN-QUESTIONS.md:7-8` says "Everything not listed here is **settled** (as *proposed*)";
OQ #7 says "The filesystem choice is no longer open: **btrfs raid1, decided in ADR 0018**"
(`OPEN-QUESTIONS.md:145-150`).

**Why it matters:** three vocabularies ("proposed", "settled", "decided") for one status. A
reader can reasonably conclude btrfs is owner-approved and skip it in the sign-off pass. The
status line itself still says `proposed` (`0018:3`), so the document contradicts its own title.

**Fix (M):** one rule — *proposed* means architect-recommended; *accepted* means owner-ratified
with a date and a name. Retitle ADR 0018 to "btrfs raid1, recommended" and change OQ #7 to
"confirm two disks and ratify the filesystem". Add an `Accepted-by` / `Accepted-on` line to the
ADR template so ratification is mechanical.

### C5 — The QR version-3 / 29×29 claim is conditional on a hostname that does not exist yet

**D:** ADR 0003 says a "44-char uppercased URL … land[s] in QR **version 3 (29×29 modules)**"
(`0003:9-12`), and the print flow hard-codes "version 3 @ EC-Q, 29x29"
(`03-key-flows.md:99-102`). The measurement uses `HTTPS://QMB.DE/M/…` — a **6-character host**
(`docs/research/backend-stack.md:345-351`, table row `QMB.DE`).

**Why it matters:** the payload is 38 fixed characters (`HTTPS://` + `/M/` + 27-char slug)
plus the host. Version 3 at EC-Q holds **47 alphanumeric characters**; a host of 9 characters
or fewer keeps version 3, 10 or more pushes the label to version 4 (33×33 at EC-Q), which is
~30 % more modules for the same printed size. The domain is unchosen (OQ #1), and OQ #1
explicitly says "QR density still favours short" without turning it into a constraint
(`OPEN-QUESTIONS.md:19-27`). So the document states as measured fact something that is only
true if a future decision goes a particular way.

**Fix (M):** make "registrable hostname ≤ 9 characters" a **hard requirement in OQ #1**, and
restate the QR claim conditionally: "≤ 9-char host ⇒ version 3; otherwise version 4, and the
label spec must be re-measured." The lower-case fallback already anticipated a version bump
(`PRINT-CHECKLIST.md:24-26`); this just makes the trigger explicit.

### C6 — The feedback workflow assumes answers that do not exist

**D:** `STATUS.md:83-87` says owner input is persisted to `FEEDBACK.json`/`.md` and instructs
the next session to "read `docs/FEEDBACK.md` first … Treat it as the owner's decisions; update
ADR statuses accordingly." The file contains "None yet."

**Why it matters:** this is the mechanism by which recommendations become decisions without
anyone deciding. A future agent or a future-you under time pressure reads "treat it as the
owner's decisions", finds an empty file, and either stalls or imports the recommendations as
if ratified.

**Fix (M):** change the instruction to "if `FEEDBACK.json.answers` is empty, **stop** and ask
the owner; do not infer decisions from the architecture." Add a one-line guard to
`site/server.py` output: when `answers` is empty, print a banner "No owner decisions recorded."

### C7 — Broken link, stale tidy-up claim, tracked bytecode

**D:** `README.md:158` links `docs/review/durability-ops-review.md` (singular). The file is at
`docs/reviews/durability-ops-review.md`. `STATUS.md:89-90` says the singular/plural tidy-up "is
done (all three reviews now live in `docs/reviews/`)" — so the README link is broken *and* the
status note says it cannot be. Separately, `site/__pycache__/server.cpython-312.pyc` is
tracked.

**Why it matters:** small, but this is the documentation map a stranger trusts in 2046. A
broken link in the "Reviews" table is a signal that no link checker runs. The tracked `.pyc`
is the same signal in git.

**Fix (M):** fix the link; add a CI job (`lychee` or a 20-line script) that resolves every
relative Markdown link; `git rm -r --cached site/__pycache__` and add a `.gitignore`.

### C8 — Two M0 deliverables are referenced as if they exist

**D:** `03-key-flows.md:239` says "Full runbook: `docs/ops/MIGRATION.md`"; `03:227` says
"Append verdict + findings to `docs/ops/DRILL-LOG.md`"; `README.md:162-165` admits both are
missing; `ROADMAP.md:43-45` lists them as M0 acceptance criteria.

**Why it matters:** the annual drill cannot be executed as written (step 8 writes to a
nonexistent log), and migration is the flow the whole design exists to make boring. These are
transcription tasks with content already specified — the cheapest high-value work in the repo.

**Fix (M):** write both before M1. `MIGRATION.md` is `03-key-flows.md` §(e) plus the secrets
table; `DRILL-LOG.md` is a header block plus one empty row template.

### C9 — `ARCHIVE-README.txt` is the most important 2046 artifact and has no owner

**D:** `02-containers.md:87` claims its "content [is] frozen at ADR level" and lists what it
must contain (layout map, sidecar field table, how to play the files, slug lookup with and
without the binary, domain/registrar/expiry, where the plain disk and envelope live, restic repo
URL and format version). `sidecar-schema.md:5` says "a copy of its field table lives in
`ARCHIVE-README.txt`". `docs/reviews/durability-ops-review.md:387-393` explicitly asked to
"freeze `ARCHIVE-README.txt` at ADR level".

**Why it matters:** no ADR freezes it, no template exists, and CI only asserts that the file
"exists and names the current schema version" (`03-key-flows.md:294`). Every recovery story
that does not involve the running binary funnels through this one plain-text file. It is
*described* everywhere and *specified* nowhere.

**Fix (M):** a new ADR (or a section of ADR 0005) that contains the actual text skeleton:
what the reader sees first ("you do not need any software to read these files"), the lookup
procedure (Ctrl-F `INDEX.csv` by slug/title/date), how to play the files, the sidecar field
table, the domain/registrar/expiry line, the envelope location, the restic repo URL and format
version, and a "rebuild on a new domain" section. CI diffs the rendered file against the
template.

### C10 — btrfs raid1 does not auto-mount degraded, so one disk failure takes the viewer plane down

**D:** `docs/ops/DISK-FAILURE.md:15-17`: "btrfs raid1 does **not** mount automatically with a
missing device. Expect the root/data mount to fail into emergency mode." The procedure mounts
`-o degraded` **by hand** and explicitly refuses to put `degraded` in fstab because it masks the
next failure (`DISK-FAILURE.md:23-26`).

**Why it matters:** this is a defensible *safety* choice, but it is an unstated *availability*
consequence: during a neglect window, a single disk failure stops the viewer plane until
someone is physically present. The docs promise "survive two years of total neglect"
(`01-context.md:27-30`), and neglect is exactly when nobody notices the failed disk until a
relative scans a label. The archive is safe; the promise ("it plays") is not.

**Fix (M):** keep the manual mount as the default, but add a **one-shot** degraded-mount
attempt after N minutes (systemd `OnFailure=` drop-in) that (a) mounts degraded, (b) serves a
clear "running degraded — contact the family" banner on the viewer plane, and (c) alarms
loudly. Alternatively, accept the trade explicitly in writing: "a disk failure during neglect
takes playback down; the data is safe; the alarm fires within a day." Either is honest; the
current text implies neither.

### C11 — The succession envelope covers data recovery, not service recovery — and does not say which is intended

**D:** The envelope contains restic password + repo URL + restore command, registrar + account
+ payment + expiry, LUKS passphrases, Android keystore password, root console password
(`0019:29`). The successor is described as someone who "must be able to recover the archive
**without any running software** — and to keep the **domain** registered"
(`01-context.md:39`).

**Why it matters:** that is coherent for **data**. It is not sufficient to restore the
**service**: the Hetzner console account (needed for provider snapshots), the DNS provider
account, Tailscale, GitHub, Healthchecks.io, and the hosted monitor are all unlisted. Worse, a
successor *should not* inherit most of those — inheriting a GitHub account is a security
liability, and re-creating a tailnet is easier than adopting one. The documents never state the
doctrine, so a successor may waste days trying to resurrect accounts instead of standing up a
new box.

**Fix (M):** state the doctrine in `ARCHIVE-README.txt` and ADR 0019: **data recovery is the
only mandatory path; service restoration is "new domain, new host, same slugs, restore from the
plain disk."** The envelope should carry an *inventory* of accounts (what exists, what it is
for, whether it must be inherited or can be recreated) without carrying credentials for the
ones that should not be inherited.

### C12 — Stale review headers

**D:** Two reviews say they covered "all 17 ADRs"
(`docs/reviews/durability-ops-review.md:7`, `docs/reviews/security-privacy-review.md:4`); there
are 19, and the ADRs were revised after the review.

**Why it matters:** minor, but it hides the fact that ADRs 0018/0019 were written *in response*
to the review and have not themselves been reviewed under the same lens. That is exactly where
a second-order defect (C1, C11) can hide.

**Fix (M):** add a one-line "reviewed at ADR 0001–0017; 0018–0019 added after" note, and give
0018/0019 a short adversarial pass.

---

## 6. Blockers, honestly split

The word "blocker" is used loosely in the repo. Three different gates are being conflated;
separating them is most of the value of this section.

### A. Blocks the first commit (M0 "must answer")
1. **Go vs Kotlin-everywhere (OQ #13).** The first commit's decision; changes ADR 0004 and the
   deployment ADRs (`OPEN-QUESTIONS.md:232-240`).
2. **Repo visibility (OQ #4).** Decided before the first push; changes CI and the backup
   requirement for source (`OPEN-QUESTIONS.md:79-92`).
3. **Second disk (OQ #7).** The first thing done to the box; converting later means a full data
   migration (`OPEN-QUESTIONS.md:145-158`).
4. **CGNAT / public IPv4 (OQ #2).** Changes whether a VPS exists in the QR path for 20 years
   (`OPEN-QUESTIONS.md:43-60`).
5. **C1 fix.** Not an owner decision, but it must be settled before the listener code is
   written; retrofitting the split after the fact is a refactor of the process model.

### B. Blocks the first printed label
1. **Domain (OQ #1).** Also the ≤9-character hostname constraint (C5).
2. **Label specification.** No document defines the label layout, the slug's typographic
   treatment, or the errata strip. ADR 0014 specifies the *symbol*, not the *artifact*. Needs
   `docs/ops/LABEL-SPEC.md` (see `UX.md` §4).
3. **Frozen-membership decision (C3).** Printing before this is decided bakes in a widening
   artifact.
4. **Print gate decision.** Nothing currently forbids printing a memory that is not yet in an
   offsite backup (compare the deletion gate at `ROADMAP.md:157`). Cheap to add now.
5. **Device matrix + live cert** (`PRINT-CHECKLIST.md:9-28`).

### C. Blocks calling the project "done" (the 20-year claim)
1. **A named second person (OQ #17).** The architecture says the claim is "dishonest until this
   has an answer" (`OPEN-QUESTIONS.md:294-295`).
2. **One real drill performed** (`ROADMAP.md:174-217`).
3. **`ARCHIVE-README.txt` actually specified and written (C9).**
4. **Envelope doctrine completed (C11).**
5. **Degraded-boot availability decision (C10).**
6. **Source + DNS zone inside the archive** (see `PORTABILITY.md` G4/G5) — without them,
   "rebuild from source in 2040" depends on GitHub still existing.

### D. Commonly mistaken for blockers (and not)
- The Android app (`ROADMAP.md:137-146` — deliberately after M1/M2).
- Transcoding (`ROADMAP.md:78-81` — M1 may serve originals only).
- Admin search (`OPEN-QUESTIONS.md:252-258` — low hundreds of memories).
- Backup automation (a manual `restic backup` proves the data root in M1;
  `ROADMAP.md:80-81`).

---

## 7. What is genuinely good (do not over-correct)

1. **The system of record is the filesystem, not a database** — and the one genuinely
   irreversible admin action (removal) was moved into the sidecar after review
   (`0005:27-29`). This is the single best decision in the repo.
2. **The slug is stored in the sidecar.** Total DB loss cannot orphan a printed code
   (`sidecar-schema.md:23`).
3. **No third party in the QR → media path.** The build-vs-buy reasoning is structural, not
   feature-counting (`01-context.md:138-165`).
4. **The plain-file leg is specified, secret-free, and verified** — not a slogan
   (`0011:74-100`).
5. **The domain lifecycle is better than most commercial products get** — rolling top-up,
   prepaid balance, RDAP alerts, two mailboxes, successor as contact (`0002:29-44`).
6. **The drill ends with a real printed QR scanned against a restored box**
   (`03-key-flows.md:208-229`). Most projects never test the actual promise.
7. **The refusal list is recorded** (no Postgres, no HLS, no IdP, no WAF, no containers, no
   auto-update) so it cannot be quietly reintroduced (`01-context.md:178-184`).

The risk now is not under-design. It is **polishing a document set that has never been
ratified** while the album stays empty. The highest-value next action is not another review
pass; it is six answers and a first commit.

---

## 8. Next actions, ordered

| # | Action | Effort | Unblocks |
|---|---|---|---|
| 1 | Answer OQ #13, #4, #7, #2 (four decisions, one sitting) | 1–2 h | first commit, provisioning |
| 2 | Ratify or reject the 19 ADRs in one pass (accept / accept-with-edits / reject) | 2–3 h | everything; ends the "proposed" ambiguity |
| 3 | Fix C1 (split viewer/admin lifecycle) in ADR 0009 + unit layout | 1 h doc, later code | the fail-safe claim |
| 4 | Write `MIGRATION.md` and `DRILL-LOG.md` (transcription) | half day | M0 acceptance, drill |
| 5 | Write the `ARCHIVE-README.txt` spec (C9) | 2–3 h | successor recoverability |
| 6 | Decide label model: frozen manifests, label object, print gate, label spec (C3, B2–B4) | half day, uses `UX.md` | first print |
| 7 | OQ #1: register the domain, with the ≤9-character rule | 1 h + money | printing, DNS/TLS |
| 8 | OQ #17: name the second person and start the envelope | a conversation | the 20-year claim |
| 9 | Repo tidy: fix link, untrack `.pyc`, add link check, rename branch to `main` | 1 h | trust in the doc map |
| 10 | Start M1 walking skeleton (upload → store → play → share link) | 2–3 weeks | the first real memory |

**My recommendation (M):** do 1, 2, 9 this week; 3, 4, 5, 6 next; 7 and 8 in parallel because
they involve other people and money, which have longer lead times than code. Do **not** start
with the Android app, the transcode pipeline, or another architecture review.

---

## 9. One-sentence state

*A rigorously self-reviewed, correctly-shaped architecture with zero owner sign-off, zero code,
and five concrete defects standing between it and a first printed label — the most important of
which is that the admin plane's fail-closed bind can take the public viewer plane down with it.*
