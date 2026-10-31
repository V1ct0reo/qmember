# ADR 0011: Backups — restic from btrfs snapshots, provider-side snapshot immutability, plus one verified plain-file leg

**Status:** proposed (revised 2026-08-18: immutability claim corrected to what Hetzner
actually sells; plain leg fully specified and verified; explicit include/exclude lists;
prune demoted; VPS metadata leg removed with the VPS — ADR 0017; revised 2026-10-31: plain-leg
rsync now actually excludes `db/` (the "no DB on this leg" claim was false as written);
source archive added to every release in `var/releases/`; the print ledger `labels/` joins
the scope; plain-leg readability without Linux raised as OPEN-QUESTIONS #6(d))

## Context

Copying a live WAL-mode SQLite DB yields plausible-looking corruption; restic walks the tree
over minutes, so DB/media/sidecars can be captured at different instants. A restic repo is
unreadable without restic — unacceptable for the *last* copy of a family archive. Litestream
v0.5.6/0.5.7 shipped a silent replication failure. Borg 2 has been beta for years.

The original version of this ADR claimed a "write/read-only, delete-less credential" on
Hetzner Storage Box. **Verified against the product: that capability does not exist.**
Sub-accounts are read-only or read-write, and read-write includes delete; there is no
append-only bit, and a Storage Box cannot run `rest-server --append-only`. The original
plain-file leg was also underspecified in ways that defeated its purpose: it omitted
`ARCHIVE-README.txt` and the binary, carried the TLS private key and auth hashes offsite in
plaintext, and was the only leg with zero integrity verification.

## Decision

### Consistency

Every backup runs against a **read-only btrfs snapshot** of the whole data root at a stable
snapshot path (`/srv/.snap/current` — restic parent matching), preceded by
`sqlite3 … "VACUUM INTO var/snapshots/latest.db"` for a WAL-free DB copy. `latest.db` is a
**fixed filename, overwritten nightly** — dated DB copies exist only as `pre-<ver>.db` before
upgrades, retention 3, pruned by `update.sh` (the original nightly-dated scheme would have
accumulated ~730 poorly-deduping DB copies per neglected year). Ingest's fsync + rename +
sidecar-last ordering (ADR 0005) guarantees no torn files.

### Legs (exceeds 3-2-1)

| Leg | Where | Tool | Property |
|---|---|---|---|
| 0 | live btrfs raid1 mirror | — | heals bit rot; degradation alarmed via `/healthz` (ADR 0018) |
| 1 | USB disk at home, rotated | restic | offline/air-gapped when unplugged; **`usb_backup_age_days` ritual-tracked** — a stopped rotation is an alert, not a silent no-op |
| 2 | Hetzner Storage Box | restic | offsite. **Immutability = provider-side snapshots**, below |
| 3 | disk at relative's house | plain files, quarterly | the no-software-needed copy — spec below |

### Offsite immutability — what is actually true

The restic credential on the host **can delete** (that is what read-write means on a Storage
Box). Compromise containment (01-context Boundary 3) is delivered by:

- **Storage Box server-side snapshots** — daily keep-7 plus monthly, scheduled in the Hetzner
  console. Sub-account credentials cannot see, alter, or delete them; only the console
  account (password manager + 2FA, never on the box) can. A host that erases the repo tonight
  is undone from yesterday's provider snapshot.
- The **unplugged USB disk** and the **plain-file disk** — the two legs no online compromise
  reaches. Because they are now load-bearing for containment, their ages are monitored
  (`usb_backup_age_days`, `plain_leg_age_days` — ADR 0017).

Stated plainly so nobody re-derives the old fiction: **no leg is confidentiality-safe against
a compromised host except the two offline ones** (the host holds read credentials to
everything else). One-line alternatives, evaluated and not chosen: Backblaze B2 key without
`deleteFiles` (+ Object Lock) works but restic cannot clean its own locks (`--no-lock`
ceremony); `rest-server --append-only` needs a machine, which the default architecture no
longer has (reappears only under CGNAT, where the relay VPS may host it for a metadata-only
repo).

### Scope — one committed list, not prose

Restic legs back up the snapshot root with an **exclude list committed to the repo** and
recorded here: exclude `var/incoming/`, `var/snapshots/` (except `latest.db`, included
explicitly), `var/log/`. **Kept deliberately:** `db/`, `config/` (secrets live OUTSIDE the
data root — `/etc/qmember/secrets.env`, 02 §2.2), `var/caddy/` (the drill's restored-cert
trick needs it), `var/releases/` (excluding it would break the zero-internet restore
property; write-once, costs its size once), and **`derived/`** (ADR 0005 reversal — it is the
decodability hedge).

### The plain-file leg — specified, secret-free, verified

Quarterly, from the read-only snapshot, **without `--delete`** (media is write-once, so
`--delete` reclaims nothing while turning an empty mount or partial source into propagated
destruction of the last-resort copy):

```
rsync -aHAX --exclude db/ --exclude var/incoming/ --exclude var/snapshots/ \
      --exclude var/caddy/ --exclude var/log/ /srv/.snap/current/ /mnt/plain/qmember/
```

(Fixed 2026-10-31: the earlier command omitted `--exclude db/` and so copied the admin and
device-token hashes onto the relative's disk, contradicting the bullet below. A CI test runs
the committed rsync filter against a fixture tree and asserts no `db/` and no `var/caddy/`
path survives.)

- **`var/caddy/` is excluded as a decision**: the domain's live TLS private key does not
  belong on a disk in someone else's house. Recorded here and in OPEN-QUESTIONS #6.
- **No SQLite DB ships on this leg.** Sidecars are the system of record (including link
  state, ADR 0005); the DB adds only auth material (admin hash, device-token hashes) — the
  one thing this disk must not carry. Human findability comes from `INDEX.csv`/`INDEX.html`
  at the data root (written on every ingest and nightly), so the 2046 lookup is Ctrl-F, not
  hand-grepping sidecars.
- The copy **includes by construction**: `ARCHIVE-README.txt`, `INDEX.csv`, all media +
  sidecars, `groups/`, the print ledger `labels/` (ADR 0014 — which URLs exist on paper),
  `derived/`, `var/releases/` (the qmember binary **and its source**, below). Physically with the disk:
  a static restic binary (amd64+arm64), the restic repo format version, and a one-page
  printed README.
- **Integrity:** the disk is btrfs single-device `-m dup` (ADR 0018); each rotation runs a
  `btrfs scrub` (fallback for an ext4 disk: ship `SHA256SUMS`, run `sha256sum -c`), result
  logged in `DRILL-LOG.md` and time-stamped as `plain_leg_verified_age_days`. One full
  non-incremental rewrite per year; replace the disk hardware every ~5 years.
- Encryption choice for this leg: OPEN-QUESTIONS #6 / ADR 0019.
- **Readability caveat (2026-10-31):** btrfs (and LUKS) are not readable on a stock Windows or
  macOS machine, so "readable with no software" holds only for someone with a Linux live
  USB. The alternative is exFAT + `SHA256SUMS` (+ optional `par2` recovery data): readable
  everywhere, no self-healing, integrity via `sha256sum -c` at rotation. Which property wins
  for *this* leg is the owner's call, OPEN-QUESTIONS #6(d); the procedure supports both.

### Source travels with the data (added 2026-10-31)

Every release writes `var/releases/<version>/qmember-src.tar.gz` next to the binaries:
`git archive` of the tagged commit **with `vendor/`** included, plus `BUILD.txt` (Go version,
`go build -mod=vendor -trimpath ./cmd/qmember`, expected `SHA256SUMS`). CI proves the tarball
builds **offline** (no module proxy, no network) on every release. Consequence: a 2040
rebuild needs a Go toolchain and the backup disk — not GitHub, not the original
maintainer's accounts, not repo visibility (OPEN-QUESTIONS #4 stops being load-bearing for
resurrection).

### Retention & prune

Nightly job runs `restic forget --keep-daily 14 --keep-weekly 8 --keep-monthly 24
--keep-yearly 20` **without `--prune`** (forget works under the provider-snapshot model; it
would be blocked by a genuine append-only server). Prune is **annual, not quarterly** — for
write-once media it reclaims almost nothing, and a quarterly privileged-credential ritual
that buys near-zero space is pure risk. The Storage Box is sized at **≥3× the current
archive** (snapshot retention *and* unpruned growth count against the same quota), and
`offsite_repo_usage_pct` (box usage, not repo size) is on `/healthz` with an alert at 70% —
quota exhaustion becomes a boring email months early instead of a silently firing dead-man
switch nobody reads.

### Verification (scheduled, not aspirational)

Monthly session: `restic check` + `--read-data-subset=n/12` (the separate weekly check is
folded in — it bought little and cost a ritual), `qmember verify` hash scrub, btrfs scrub.
Nightly: metadata-only restore (db snapshot + sidecars) to a scratch directory on the home
box from the **offsite** repo — proves credentials, password and repo readability, the three
most common ways a backup is secretly worthless. **Annual full restore drill** ending with a
phone scanning a physically printed QR against the restored box (frequency: OPEN-QUESTIONS
#16), plus whole-archive `regenerate` wall-clock measurement. Every scheduled job wears a
Healthchecks.io dead-man switch; every **manual** ritual is tracked by `qmember ritual done
<name>` and alarmed by age (ADR 0017) — the USB leg's old "no-op + no ping when unplugged"
behaviour is gone.

The restic password lives in the password manager **and** printed in the sealed succession
envelope — held in a **third location**, never the same household as the plain-file disk
(ADR 0019); tested annually.

## Consequences

- The repo grows until the annual prune — accepted for write-once media; growth is watched
  via `offsite_repo_usage_pct` instead of hoped about.
- ~€4–8/month (Storage Box sized 3×) + two USB disks + one plain disk replaced ~5-yearly;
  restore drills are free-egress by design (flat-price target).
- Boundary 3 is now claimed only as strongly as it is implemented: provider snapshots +
  offline legs, not a credential mode Hetzner does not sell.
