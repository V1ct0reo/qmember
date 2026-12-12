# Qmember — Research exploration: portability and the life of a printed link

**Scope:** how resilient the projected system (it does not exist as code yet — every judgment
below is about the *plan* unless stated otherwise) is against losing its host, its domain, its
data, its maintainer, and its formats; how a QR code/link generated once stays valid; and a
concrete **resurrection procedure** for the scenario: *years after an outage, someone holds only
the source code (and possibly a backup disk) and wants the old QR codes to work again.*

Grounding convention: **(docs)** with citations = the plan as written; **(owner)** = decided in
feedback (none exists — `docs/FEEDBACK.json:1-3`); **(proposal)** = my analysis/recommendation.

---

## 1. What the plan already gets right (docs)

The portability story is the *explicit organizing principle* of the architecture, unusually so:

- **"The unit of portability is deliberately the data directory plus the domain name"**
  (`docs/architecture/02-containers.md:6-7`); every runtime component is its thin wrapper.
- **Naming survives everything else.** The printed slug is stored *inside* the per-memory
  sidecar, so "total DB loss cannot orphan a printed QR"
  (`docs/architecture/sidecar-schema.md:23`); SQLite is classified as a rebuildable index only
  (`docs/architecture/decisions/0005-filesystem-sidecars-sqlite-index.md:19-33`), with
  `qmember reindex` from sidecars alone tested on every commit
  (`docs/architecture/02-containers.md §2.10`).
- **The archive is human-readable last-ditch:** plain `original.<ext>` + `memory.json` +
  `INDEX.csv`/`INDEX.html` + `ARCHIVE-README.txt` at the data root, designed so a person with a
  file manager recovers the archive in 2046 with no running software
  (`docs/architecture/01-context.md §2, §4 Boundary 4`; reviewed as "the correct spine" in
  `docs/reviews/durability-ops-review.md:429-441`).
- **The URL contract is frozen at `v1.0.0`** — the exact software moment paper becomes
  unfixable (`docs/ENGINEERING.md:96-102`); post-1.0 any slug/route break is "a bug, never a
  planned migration".
- **Slug design is brute-force-immune and density-measured**, uppercase alphanumeric QR mode,
  with a checksum char against typos in the human fallback
  (`docs/architecture/decisions/0003-slug-date-prefix-crockford-base32.md`).
- **Domain lifecycle:** rolling top-up to registrar max (runway never <~9 years), prepaid
  balance + auto-renew, registrar lock, RDAP expiry monitoring at 120/90/60/30 days, two
  off-domain mailboxes, second person as registrar contact, registrar+expiry in the envelope
  (`docs/architecture/decisions/0002-own-the-printed-url-scheme.md:33-47`,
  `docs/architecture/decisions/0017-offbox-monitoring-deadman-switches.md`, domain items).
- **Backups exceed 3-2-1 with one no-software leg:** btrfs raid1 (leg 0, bit-rot healing),
  USB restic (leg 1, air-gapped when unplugged), Hetzner restic (leg 2, immutability =
  provider snapshots — the delete-less-credential fiction was retracted), plain-file disk at a
  relative's (leg 3: media+sidecars+INDEX+README+binary+static restic, no secrets, scrubbed at
  every rotation) (`docs/architecture/decisions/0011-backup-restic-snapshots-plain-leg.md`;
  `docs/architecture/decisions/0019-confidentiality-at-rest.md`).
- **Alternative-playback/format hedges:** originals sacred (never transcoded in place),
  H.264/AAC web copies *backed up* as the 2046-decodability hedge, native `<video>`/`<audio>`
  on a server-rendered page, no HLS/no JS player, print-grade PDFs archived in the data root
  for identical reprints (`docs/architecture/decisions/0006-media-range-serving-conditional-transcode.md`;
  `docs/architecture/decisions/0014-qr-server-rendered-single-encoder.md`).
- **Neglect is a first-class threat:** every off-box alarm (`/healthz` ritual ages, dead-man
  switches on jobs *and manual rituals*, monthly alert-path canary), the honest ops calendar
  and ranked survival list — "keep the domain registered; confirm offsite backup; one restore
  drill a year" (`docs/architecture/decisions/0017-offbox-monitoring-deadman-switches.md`;
  `docs/ops/CALENDAR.md:12-21`).
- **Rehearsal:** an annual drill whose literal finish line is "phone scans a physically printed
  QR against a restored scratch box and it plays and seeks"
  (`docs/architecture/03-key-flows.md:209-229`), and provisioning itself is in the drill
  (`bootstrap.sh`), so "the backup scripts were not in the backup" can't happen
  (`docs/architecture/02-containers.md §2.2`).

## 2. Honest evaluation by failure mode

Format: (docs) says X; my verdict; residual gap if any. **Score: 8/10 for the plan as written**
— the spine (slug-in-sidecar, filesystem-of-record, plain-file leg, domain lifecycle, public
repo recommendation, drill) is the best geometry available; point off because (a) none of it
exists yet, (b) the worst failure mode (domain lapse) is *mitigated but not recoverable* by
design, and (c) two secret custody gaps remain until the owner acts (§3, §4).

### 2.1 Domain loss — severity: CRITICAL, and genuinely unrecoverable (proposal verdict)

(docs) treats the registrar/DNS as the "single non-replaceable dependency"
(`docs/architecture/01-context.md §3` table row 1) and prices mitigations as the "strictest
handling in the project" (`docs/architecture/decisions/0002-own-the-printed-url-scheme.md:52-54`).
The honest mechanics no doc can escape: **a lapsed domain gets re-registered by someone else,
and every printed QR then points at a squatter — strictly worse than a dead link**
(`docs/reviews/durability-ops-review.md:34-36`). No backup can re-point printed paper.

- Residual gap A: the mitigation stack is **all rituals of one person** until OQ #17 is
  answered; the envelope currently exists in prose only.
- Residual gap B: printed labels carry the *bare domain* and the hyphen-grouped code with
  checksum as the human fallback (`docs/architecture/decisions/0002-own-the-printed-url-scheme.md:49-52`)
  — good — but nothing on the label survives *restore-without-reprint* to tell a stranger how
  to restart the service if the domain is gone AND they hold a copy. See mechanism M2/M3 below.
- Residual gap C (real-world, not in docs): even a 9-year runway plus alerts can be defeated
  by the maintainer's e-mail accounts dying first (mailboxes are themselves advertised as a
  20-year problem). The two-mailbox rule helps; prepaid + RDAP + envelope are what actually
  close it.

### 2.2 Host loss / long downtime — severity: low after drill (docs) (proposal verdict: good)

(docs) makes the migration unit "this directory + `bootstrap.sh`" with target <10 min
downtime and printed QRs noticing nothing (`docs/architecture/03-key-flows.md:236-242,
276-278`). Residual: the <$0.02-per-scan quiet period — a "long downtime" loses nothing
permanently because the *data* lives on 4 legs, and resurrection is bounded by "get any box +
restic password". The whole-archive `regenerate --force` wall-clock is explicitly published as
the worst-case RTO in the annual drill (`docs/architecture/03-key-flows.md:219-221`) — this is
the right epistemics.

### 2.3 Data / index loss — severity: low (docs) (proposal verdict: very good)

(docs): sidecars = system of record, DB = rebuildable cache, link state (removal) lives in the
sidecar since the review pass (`docs/architecture/sidecar-schema.md:37-60`,
`docs/architecture/decisions/0005-filesystem-sidecars-sqlite-index.md:27-33`). Even erasure
containment is implemented (realistically): offsite restic credential CAN delete, provider
snapshots are the immutability layer, two offline legs exist — stated plainly rather than
claimed falsely (`docs/architecture/decisions/0011-backup-restic-snapshots-plain-leg.md §"what
is actually true"`). Residual: `qmember verify` treats "sidecar present, media zero/ hash
mismatch" as loud-and-separate precisely because that is the bug signature
(`docs/architecture/decisions/0005-filesystem-sidecars-sqlite-index.md:40-43`) — good, chosen
not assumed.

### 2.4 Format rot — severity: medium over 20y, well-hedged (docs) (proposal verdict: good)

(docs) plays the *most honest* format strategy available: keep originals byte-identical,
additionally store an H.264/AAC "maximum-decodability" web copy per non-native original
(derived copy is backed up — the ADR correctly notes "regenerable" and "the archivable hedge"
cannot both be true of the same file), and never depend on JS/HLS. Weak spots the docs accept
and I accept: HEVC originals' space (2×), and the risk that *plain MP4+H.264 hard/soft decoders*
thin out in 2046 (mitigation already inside: originals are also served via download).

### 2.5 Maintainer loss — severity: HIGH until OQ #17 answered (docs says so itself) (proposal verdict: worst open item)

(docs) names the successor actor and enumerates envelope contents (restic password + repo URL
+ restore command, registrar account + payment + expiry, LUKS passphrases, root console
password; third location, annual verify ritual) (`docs/OPEN-QUESTIONS.md:280-295`,
`docs/architecture/decisions/0019-confidentiality-at-rest.md` envelope row, `docs/architecture/decisions/0011-…`
password custody). **No person is named and no envelope exists.** Until then the archive has a
single point of failure no ADR can patch. Android keystore + Tailscale-SSO are the two
credential classes the envelope covers least specifically (proposal).

### 2.6 Source-code / toolchain loss — severity: low-medium (docs partly, proposal adds)

(docs): GitHub release artifacts (linux binaries+SHA256SUMS+APK) are copied into `var/releases/`
on the server and into every backup, so a restore needs zero internet
(`docs/architecture/02-containers.md §2.10`, `docs/architecture/03-key-flows.md:299-301`);
the public repo recommendation (OQ #4) is explicitly the 20-year story: "someone can rebuild
the server from source in 2040" (`docs/OPEN-QUESTIONS.md:85-91`); dependencies vendored so no
module proxy is needed (`README.md:113`). **Residual:** the *source* of the exact deployed
binary has no guaranteed offline copy in the backups: `var/releases/` holds binaries; a git
bundle of the repo tagged to the binary's build is not in the include list. Proposal M1 below
closes that in one line. Also: Go's compile-from-source assumption should be preserved in the
plain-file README ("Go ≥ 1.x, stdlib only, vendored deps, run one command") since the plain leg
ships the binary but the packaging of that claim is currently "writes it in ARCHIVE-README" —
good, but untested until a drill proves *compile from bundle* works.

### 2.7 Degraded service signals — nothing rotted invisibly (docs) (proposal verdict: strong)

Hosted monitor + dead-man switches + ritual ages turn "years of neglect" into "nags"
(`docs/architecture/decisions/0017-offbox-monitoring-deadman-switches.md`). One subtle
portability trap handled unusually well: the canary memory is synthetic and documented
"not a memory" so monitor-credential exposure never compromises a real memory
(`docs/architecture/decisions/0017-offbox-monitoring-deadman-switches.md`, canary item).

## 3. The gap register (proposal) — what could still break a printed code

| # | Gap | Mechanism to close it | Where |
|---|---|---|---|
| M1 | The exact source behind a deployed binary has no guaranteed offline copy | Add `git bundle create release-<tag>.bundle --all` + `SHA256SUMS` into `var/releases/` at each release (already copied into backups) — makes "rebuild from an offline copy" a *file on the plain disk*, not "hope GitHub is up" | my addition; fits `02 §2.10` release ritual |
| M2 | If the domain dies, the label tells a stranger only the bare domain — not that this is a rebuildable family archive | Extend the label's provenance line from "provenance (bare domain)" to **"qmember — qmember.example.invalid — see INDEX.csv on the backup"**, 3 extra words. Costs nothing; turns any right person (or better, any successor holding a phone) into one GitHub search away from a runnable rebuild once the repo is public (OQ #4 rec (a)) | edit to `docs/architecture/decisions/0002-…:49-52` |
| M3 | Resurrection from sidecars alone has no written, drilled procedure *on the disk itself* | Freeze a one-page **RESURRECTION.md** (content below, §5) as part of `ARCHIVE-README.txt` and as a printed sheet in the plain-leg disk case, next to the restic binary — currently the docs specify ARCHIVE-README's contents abstractly (`02 §2.2`) but never spell the "no restic, no envelope" path | my addition; `ADR 0011` plain-leg scope |
| M4 | Cold-start: a full sidecar tree without any config *is* the least-tested resurrection shape | Add a CI test: cold-boot from **sidecars only** into an empty DB and a fresh config (`qmember reindex && qmember serve --fresh`), then a trivial HTTP check. The docs already CI-test `reindex` from sidecars (`02 §2.10`) but always with a config present | my addition |
| M5 | Secrets (restic password, registrar) live outside the data dir *on purpose* — the correct choice, but it makes RESURRECTION conditional on knowing where the envelope is | Make it explicit in `ARCHIVE-README.txt` (it already does — `02 §2.2`) **and** in the plain-leg printed README: "this disk is fully servable; the restic repo additionally needs the password from the envelope" | already 90% in docs; tighten wording |
| M6 | If the owner's public-repo recommendation (OQ #4a) is declined, the "found the source code" scenario gets impossible for a stranger | The plain-file leg already ships the static binary + static restic — make its printed README state *"you can serve this archive without ever reading source code"* | already satisfied, needs one sentence |
| M7 | Domain-recovery micro-lever: registrar transfer locks help only if maintained. (docs has this.) | none additional needed beyond `ADR 0002`; note in `ARCHIVE-README.txt` the confirmation "if the domain is lost, printed codes are permanently dead — use the human-readable label + INDEX.csv" | tighten wording |

M1–M4 are the ones I actually recommend committing to docs/ADR; M5–M7 are wording changes.

## 4. What must already be true today for resurrection to work (proposal)

A checklist that *must hold at the moment someone someday tries to resurrect the archive*.
Sorted by what breaks first if it's missing:

1. **The printed slug ↔ file mapping lives on disk** in each `memory.json` `slug` field
   (`docs/architecture/sidecar-schema.md:23`), not only in a DB. ✅ in plan, frozen schema.
2. **At least one replica of sidecars + media exists** outside the dead host (Hetzner, USB,
   plain leg). ✅ in plan; depends on rituals being real (drill shows they are).
3. **`ARCHIVE-README.txt` and `INDEX.csv` have traveled with the data** ✅ in plan,
   on every leg including the plain disk.
4. **A runnable server or a way to rebuild one** exists: binary in `var/releases/` (in
   every backup leg ✅); *or* source tarball/git bundle (my M1); *or* public repo (OQ #4 rec
   (a)); *or* a person willing to re-implement against `sidecar-schema.md` + the URL scheme
   (`docs/architecture/02-containers.md §2.1` "rewritable against two stable contracts").
5. **The restic password** is obtainable *without the dead maintainer's brain*: envelope
   (third location, separated from the plain-disk household — `ADR 0019`) or — for the plain leg
   specifically — not required at all. ✅ in plan.
6. **The domain is alive** (or is replaced — which *permanently breaks old printed QRs*; only
   the human-readable labels survive). ⚠️ conditional on domain rituals; nothing technical can
   fully close this.
7. **A config-free path to a serving instance exists**: `qmember serve --fresh` /
   `reindex`-from-sidecars path must work with no prior state on the box. ⚠️ *planned* but no
   dedicated CI test exists today for the zero-config shape (my M4).
8. **Somebody with password/copy in hand understands the first 3 steps**: plain-disk printed
   README + RESURRECTION.md (my M3).

## 5. The resurrection procedure (proposal; step-by-step for "found the source code + a disk")

Scenario: years of outage. It is **2034**. You hold (a) the git source of `qmember` (from the
public repo, a git bundle, or the plain-leg disk), and (b) *some* backup: a restic repo, a USB
disk, or the plain-file leg at a relative's house.

> **Rule 0 the docs already state:** the printed URL must not be re-decided. Read the
> `HTTPS://…/M/<SLUG>` from any label; whatever you do, it must serve that exact path on that
> exact domain — different host code is fine, different domain kills the codes.

1. **Inventory.** Open the backup/ disk with any file manager. If you see
   `ARCHIVE-README.txt` + `INDEX.csv/INDEX.html` + `media/…/memory.json`, you hold the
   *system of record* (sidecars). Read `ARCHIVE-README.txt` — it names the layout, sidecar
   schema version, registrar/expiry, where the envelope is, and the restic repo format
   (`02 §2.2`).
2. **Domain first, before anything technical.** Look up the domain's registration
   (`whois`/RDAP — the commands are literally in `ARCHIVE-README.txt`'s per-ADR 0002 content).
   - If **still registered** but not resolving: proceed; you only need hosts and certs.
   - If **expired and unregistered**: re-register immediately through the same registrar
     (it's in the envelope/README) — every slow minute risks a squatter permanently pointing
     the printed codes elsewhere. If re-registration fails, the printed QRs are permanently
     dead; you can still serve from any new domain and let viewers use the **human-readable
     label code + `INDEX.csv`**.
3. **Get the software in one of two ways.**
   - *Path A (preferred):* run the pre-built binary from `var/releases/` on the disk/backup
     (binaries travel in every leg, `02 §2.10`). Verify `SHA256SUMS`.
   - *Path B:* rebuild: `go build ./server/cmd/qmember` (source travels, vendored deps, Go ≥
     version stated in `ARCHIVE-README.txt`; Go's 1.x compatibility promise makes a 2034
     toolchain feasible — `docs/architecture/decisions/0004-go-single-static-binary.md:9-11`).
   - *Path C (worst case but by-design feasible):* rewrite the server against the two frozen
     contracts — `docs/architecture/sidecar-schema.md` + the URL scheme ADR 0002/0003
     (`02 §2.1` says explicitly a competent stranger can do this in an afternoon).
4. **Populate `/srv/qmember/` from the best copy.**
   - Plain-file leg: `rsync -a the_disk/qmember/ /srv/qmember/` — that's all.
   - restic repo: `restic restore latest --target /srv/qmember` with the password from the
     envelope (static restic ships *with the disk* — `ADR 0011` plain-leg scope).
5. **Make the index,** missing or stale: `./qmember reindex` — rebuilds SQLite and
   `INDEX.csv/INDEX.html` **from sidecars alone, preserving link state** (removed stays
   removed) (`docs/architecture/decisions/0005-…:27-33`, `02 §2.10`).
6. **Integrity:** `./qmember verify` — every original re-hashed against its sidecar; expect
   "0 mismatches, 0 dangling rows" (`docs/architecture/03-key-flows.md:217-219`). A
   mismatch is a *loud* report — sidecar-without-valid-media is the burn-down signal.
7. **Minimal config:** write a `config.toml` naming the real domain (`SLUG` URL scheme is
   domain-independent; the domain is runtime config only, no compiled default —
   `docs/ENGINEERING.md:57-59`). Certificate: any ACME client with DNS-01 (`lego`, the same
   stock Caddy as the plan) — the plan's cert path survives a broken home network and works
   at a fresh VM/host too (`docs/architecture/decisions/0009-…` DNS-01 decision).
   `qmember serve` — you're live on `/m/<slug>` from any phone/browser.
8. **Verify the promise, not the process:** scan one physically printed label with a phone on
   LTE (outside any home network). It must play *and* seek (range requests). This is exactly
   the annual drill's step 5 (`docs/architecture/03-key-flows.md:222-224`); it is the only
   test that can't be faked.
9. **Restart the protection machinery** (otherwise you're one careless year from repeating
   the outage): re-point DNS, re-create backups (nightly restic to Hetzner/USB), re-arm
   `/healthz` + dead-man switches, re-run `qmember ritual done` stamps. Figure: nothing in
   the plan breaks if you skip this — the archive still serves — but you are back to
   single-copy risk.

**Total time, honest estimate:** hours. The plan already prices this correctly in
`docs/architecture/decisions/0011-…` verification schedule and the annual drill.

## 6. Contrasts with the plan's assumptions (docs vs my additions)

- (docs) Resurrection exists as *four different documents* (ADR 0011 plain leg, flow (d)
  restore drill, flow (e) migration, `02 §2.2` ARCHIVE-README) but no single "the maintainer
  is gone forever" page. **M3** closes that with one page.
- (docs) The group-level story is not touched by any of my additions — it is already
  scoped correctly (group QR = shared scope for that group only, `02 §2.1`).
- (proposal) My score of **8/10** vs the docs' self-assurance: the architecture is designed
  almost perfectly on paper; two things keep it from 10/10 — nothing is built yet, and the
  weakest condition (domain lapse) is *irreducible*, not mitigatable, by anything anyone can
  build in code. A well-written resurrection file (M3) is worth more than one more ADR.
