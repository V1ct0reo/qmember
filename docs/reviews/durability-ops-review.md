# Adversarial review — DURABILITY & OPERATIONS

**Lens:** grizzled sysadmin. Will the printed QR still resolve in 2046? What breaks on hardware
migration? Is the backup actually restorable? What happens after two years of neglect? What is
abandonware by 2030?
**Reviewed:** `docs/BRIEF.md`, `docs/architecture/{01-context,02-containers,03-key-flows}.md`,
all 17 ADRs, `docs/OPEN-QUESTIONS.md` (state of 2026-08-18). No files edited.

**Verdict up front.** The architecture is unusually strong on the axis that matters: filesystem
as system of record, slug in the sidecar, no third party in the QR→media path, socket-binding
plane separation, snapshot-then-restic, and a drill that ends with a real printed QR being
scanned. The weaknesses are all in the **second derivative**: the design is correct while
someone is paying attention, and several load-bearing guarantees are *asserted* rather than
*mechanised*. Three are irreversible if wrong and must be settled before the first byte lands.

Ordered by severity. Each finding says what's wrong and what to change.

---

## BLOCKERS

### B1. The domain plan decays, is unmonitored, and is missing from succession

`01-context` §3 correctly names registrar/DNS as the single load-bearing dependency, and
ADR 0002 mandates "max-term registration, auto-renew, prepay". Four gaps turn that into the most
likely total-loss scenario in the project:

1. **Max term decays.** A 10-year `.com` bought in 2026 is a 1-year `.com` in 2035. The promise
   is 20+ years; the registration buffer shrinks monotonically unless something tops it up.
2. **Nothing monitors it.** ADR 0017 monitors TLS expiry, DNS-vs-WAN-IP, canary slug, `/healthz`
   — i.e. every *recoverable* failure is watched and the one *unrecoverable* failure is not.
   Renewal notices go to an email account that itself has a 20-year survival problem, and
   auto-renew is one expired payment card away from silence.
3. **Lapse is worse than death.** A lapsed domain gets re-registered. Every printed QR in every
   album then points at a squatter, an ad farm, or malware — strictly worse than a dead link.
4. **The sealed envelope omits it.** ADR 0011's envelope carries the restic password, repo URL
   and restore command. OPEN-QUESTIONS #17 mentions domain credentials in passing, but no ADR
   makes registrar access + payment method part of succession. Restoring the archive without
   keeping the name alive restores nothing the paper can reach.

**Change:**
- **Rolling top-up, not one-time max term.** Every year, extend back out to the registrar's
  maximum (~€10–15/yr). The runway then never drops below ~9 years, which makes a decade of
  total neglect survivable. Add it to the annual ritual list (and to M7's nag mechanism).
- **Add an off-box domain-expiry check.** RDAP is ~10 lines on the VPS:
  `curl -s https://rdap.verisign.com/com/v1/domain/<name> | jq -r '.events[]|select(.eventAction=="expiration")|.eventDate'`
  → days remaining → Kuma alert at 120/90/60/30 days, and `domain_expires_days` in `/healthz`.
- Enable **registrar lock**; keep a **prepaid balance**, not only a stored card; send renewal
  notices to two independent mailboxes (neither on this domain or this box); add the second
  person as an account contact.
- Put registrar name, account, payment method and expiry date in the sealed envelope and in
  `ARCHIVE-README.txt`, with the sentence *"if this domain lapses, every printed code in every
  album dies."*

### B2. "ZFS/btrfs" is treated as interchangeable; the choice is irreversible and the two fail in opposite ways under neglect

Every document says "ZFS dataset or btrfs subvolume, mirrored", and OPEN-QUESTIONS #7 defers the
pick. But the backup-consistency mechanism (ADR 0011), the snapshot path in flow (d), the
migration flow and the scrub schedule are all written against whichever is chosen — and the two
diverge precisely in the scenario this project must survive (unattended kernel updates plus an
inattentive maintainer):

- **ZFS on Linux is out-of-tree.** `unattended-upgrades` + new kernel + failed DKMS build = pool
  not imported at boot = service down and backups failing, discovered whenever someone next
  looks. This design deliberately enables unattended kernel updates (ADR 0012), so it is buying
  that risk on purpose.
- **btrfs raid1 is in-tree.** No DKMS, no kernel pinning, and the only two features used here
  (read-only snapshots; checksummed self-healing mirror + scrub) are its mature ones. Its sharp
  edge is different and manageable: a degraded raid1 needs an explicit `-o degraded` mount and
  can otherwise refuse to boot.

**Change:**
- **Decide btrfs raid1 now**, in an ADR, and delete the dual phrasing from 01/02/03/0005/0011.
  Reason: in-tree beats out-of-tree across 20 years, ~4 hardware migrations and ~10 distro
  upgrades. (If the owner insists on ZFS, the ADR must add kernel pinning, `zfs-dkms` build
  verification *before* the reboot window, a boot-time "pool imported or alert" check, and
  removal of ZFS from the unattended path.)
- **Write down and drill the disk-failure procedure**: `btrfs replace start`, degraded mount,
  fstab options, what the boot looks like with one disk pulled. Pull a disk during one drill per
  year. A mirror whose failure procedure has never been executed is not leg 0, it is a hope.
- **A silently degraded mirror is invisible today.** Add `fs_degraded`, `btrfs dev stats` error
  counters, `last_scrub_age_days` and `scrub_errors` to `/healthz`, asserted off-box.
  Self-healing nobody is told about is data loss in slow motion.

### B3. The plain-file leg — the copy the whole 2046 story rests on — is underspecified and never verified

ADR 0011 and flow (d) specify it as `rsync -aHAX media/ sidecars-tree + DB snapshot` to a disk at
a relative's house, quarterly. As written, this leg fails the exact job it exists for:

- **The instructions don't travel.** `ARCHIVE-README.txt` lives at the data root, not in
  `media/`. Neither does `redirects.json`, nor `var/releases/` (the qmember binary), nor a static
  `restic`. The "no software needed" copy ships as media + JSON with no explanation and no
  player, and the successor is told to read a README that isn't on the disk.
- **No integrity verification, ever.** The restic legs get `check --read-data-subset` monthly;
  this leg gets nothing. On plain ext4, sitting unpowered for years in another house, silent
  corruption is undetectable — so the last-resort copy is the only one with no rot detection.
- **Incremental rsync forever** means a block that rsync considers unchanged is never rewritten
  and the disk is never re-exercised end to end.

**Change:**
- Copy **the whole root** minus regenerables, **from the read-only snapshot** (same consistency
  argument as the restic legs), and **without `--delete`** — media is write-once so `--delete`
  reclaims nothing, while turning any server-side accident (empty mount, partial restore, wrong
  path) into propagated deletion of the copy that survives losing restic *and* the maintainer:
  `rsync -aHAX --exclude 'var/incoming/' --exclude 'var/snapshots/' --exclude 'var/caddy/' /srv/.snap/current/ /mnt/plain/qmember/`
  If space ever forces reclamation, do it as a reviewed dry-run diff, by hand.
- `var/caddy` is excluded deliberately: it holds the domain's **live TLS private key**, and
  OPEN-QUESTIONS #6 recommends this disk be *unencrypted*. It is fully regenerable by ACME.
  Record that exclusion in ADR 0011 and #6 so it is a decision, not a side effect.
- Format the disk **btrfs single-device with `dup` metadata** and `btrfs scrub` at every
  rotation; if that is too clever, generate `SHA256SUMS` server-side and run `sha256sum -c` on
  the disk. Either way **record the result in `DRILL-LOG.md`** — an unverified offsite disk is a
  rumour.
- Put a **static `restic` (amd64+arm64), a static `qmember`, and a one-page printed README**
  physically with the disk, plus the restic **repo format version**. Restore instructions must
  not require downloading the tool that reads the backup.
- **Replace the disks every ~5 years**; do a full rewrite (not incremental) annually. Two disks,
  alternating, as already planned. Expose `plain_leg_age_days` and
  `plain_leg_verified_age_days` (M7).

---

## MAJOR

### M1. Certificate renewal is a 90-day fuse wired to the two most fragile things in the system

Caddy's automatic HTTP-01 renewal depends on inbound port 80, an intact router forward, and a
correct A record — i.e. on the DDNS updater still working. Under the neglect scenario, a router
firmware update or factory reset that drops the forward, or a dead DDNS script plus a WAN IP
change, expires the certificate within 90 days. Every printed QR then shows a TLS interstitial,
which a non-technical relative cannot distinguish from a dead link — and unlike a 404, they will
be actively warned away. Off-box TLS-expiry monitoring alerts, but "neglect" is defined as nobody
reading alerts.

**Change:** move renewal to **DNS-01**, which removes port 80, the router forward and the current
A record from the renewal path (and keeps renewal working behind CGNAT). ADR 0002 already
requires a registrar with a DNS API, so the credential exists. State the cost honestly: DNS-01 in
Caddy needs a provider module, which collides with `02` §2.3's "no xcaddy custom builds" — the
resolution that preserves that rule is **`lego` (or certbot) in a systemd timer writing certs
into `var/caddy`, with stock Caddy loading them via an explicit `tls <cert> <key>` directive**.
That trades "TLS is fully automatic and invisible" for "TLS renewal does not depend on the home
network's inbound path". For an artifact printed on paper, take the trade — and keep the off-box
TLS-expiry monitor either way.

### M2. `derived/` is excluded from every backup, but for non-H.264 originals it *is* the decodability hedge

ADR 0006 §4 picks H.264/AAC as a deliberate **archival format hedge** — "maximum decodability in
2046". ADR 0005 then excludes `derived/` from all backups as "regenerable". Both cannot be true
for the same file:

- For an HEVC/AMR/Opus/FLAC original, `derived/<id>/web.mp4` is the **only** copy in the hedged
  format, and it exists only on the live disk — the one thing backups protect against.
- **Restore RTO is misstated.** Flow (d) step 3 runs `qmember regenerate` after restore.
  Re-transcoding a few hundred multi-GB 4K HEVC clips in software on a modest box is plausibly
  *days*, during which the restored site plays badly or not at all for exactly the viewers
  ADR 0006 exists to protect. The drill's "panic-restore one memory, record wall-clock" measures
  the wrong number.

**Change:** include `derived/` in the restic legs (write-once, dedupes well, and
OPEN-QUESTIONS #9 already bought the ~2× storage). Exclude it from the plain leg only if space
forces it. Then **measure whole-archive `regenerate` wall-clock in the next drill and publish it
as the real RTO** — if it exceeds a few hours, the exclusion is indefensible.

### M3. Disk space is unmanaged in both directions: unbounded `var/` growth and no hard reserve

Two halves of the same silent failure.

**Growth.** Flow (d) writes `var/snapshots/qmember-<date>.db` nightly; `update.sh` writes
`var/snapshots/pre-<ver>.db` monthly; nothing deletes either. The restic exclude list is only
`derived/` and `var/incoming/`, so **every dated DB snapshot is backed up forever** — and a
VACUUMed SQLite file dedupes poorly, so each night stores a mostly-new copy. Two unattended
years ≈ 730 DB copies on disk *and* in the offsite repo (which cannot prune — M5).

**Reserve.** Flow (a) only *reports* free space to the client; there is no server-side refusal
threshold. At 100% full, ingest half-writes, SQLite starts failing writes, logs stop — and btrfs
hits metadata ENOSPC and can go read-only well before "0 bytes free", potentially mid-backup.

**Change:**
- Write the nightly VACUUM to a **fixed filename** (`var/snapshots/latest.db`); keep dated copies
  only for pre-upgrade, retain 3, delete the rest in `update.sh`.
- Replace the two ad-hoc excludes with an **explicit, ADR-recorded exclude list**: exclude
  `var/incoming/`, `var/snapshots/`, `var/log/` (and `derived/` only if M2 is rejected);
  **keep** `db/`, `config/`, `var/caddy/` (the drill's cert trick needs it) and **`var/releases/`**
  — excluding releases would break ADR 0010's zero-internet restore property, and being
  write-once it costs its size exactly once across all snapshots (trim to the last release if
  size bothers you).
- Refuse tus creations below a configured reserve (default `max(20 GB, 10%)`); alert off-box at
  80% and 90%; quantify the log caps that are currently only implied (`journald SystemMaxUse=`,
  Caddy `roll_size`/`roll_keep`); add a `/healthz` assertion that data-root growth tracks media
  growth within a factor — the generic silent-filler detector.

### M4. The offsite immutability claim is not a capability the chosen provider offers

`01-context` Boundary 3 and ADR 0011 claim a "write/read-only, delete-less credential" on Hetzner
Storage Box so "host root cannot erase offsite". Verified against the product: Storage Box
sub-accounts are read-only or **writable — and writable includes delete**; there is no
append-only permission bit. restic's append-only support lives in `rest-server --append-only`
(or `rclone serve restic --append-only`), which needs a machine running a daemon — a Storage Box
is not one, and SSH command execution is not among its advertised features. Boundary 3 as written
is fiction, which is worse than not claiming it.

**Change:** the real immutability layer on Storage Box is **server-side snapshots**, which
sub-accounts cannot see or delete and which are managed only from the Hetzner console (BX11
includes 10, BX21 20, with scheduled automation). Configure a schedule (e.g. daily keep-7 +
monthly) and rewrite ADR 0011/Boundary 3 as: *the credential can delete; the provider-side
snapshot cannot be touched by it.* Note the two alternatives in one line each: a Backblaze B2
application key without `deleteFiles` (works, but restic then cannot clean its own lock files),
or `rest-server --append-only` on the VPS for the small metadata-only repo. **Snapshots consume
the box's own quota**, so read M5's sizing rule as *box* usage, not repo usage.

### M5. No-prune plus a fixed quota is a silent backup stop; the quarterly prune ritual buys almost nothing

ADR 0011 accepts "the repo grows until the quarterly manual prune". For write-once media, prune
reclaims almost nothing — it is a quarterly half-hour with a privileged credential in exchange
for near-zero space. Meanwhile the Storage Box has a **hard quota** shared with the snapshots of
M4: when it fills, backups fail, the dead-man switch fires, and under neglect nobody reads it.
Nothing in `/healthz` or Kuma watches offsite usage at all.

**Change:**
- Size the Storage Box at **≥3× the current archive, counting snapshot retention *and* unpruned
  growth together**, and add `offsite_repo_usage_pct` (box usage) to `/healthz`, alerting at 70%.
  Quota exhaustion should be a boring email months in advance, not a discovered fact.
- **Demote prune to annual (or never)** and let the nightly job run
  `restic forget --keep-daily 14 --keep-weekly 8 --keep-monthly 24 --keep-yearly 20` *without*
  `--prune`: cheap, safe, keeps the snapshot list navigable. Scope the compatibility claim
  correctly — `forget` deletes snapshot files, so it works under the M4 snapshot model but is
  blocked by genuine `rest-server --append-only`, which forbids `forget` as well as `prune`.

### M6. The `sidecar exists ⇒ media complete` invariant is not durable without explicit fsync ordering

ADR 0005 and flow (a) rest reindex and snapshot-backup soundness on "write temp → `rename(2)` →
write sidecar after". That ordering only survives a *crash* if the data is actually on the
platter: without `fsync(tempfile)` before the rename and `fsync(dir)` after, a power cut can
leave a valid sidecar beside a zero-length or truncated `original.<ext>` — and that state is then
snapshotted, backed up, and trusted by `reindex`.

**Change:** write the exact sequence into ADR 0005 as a requirement and implement it:
`write temp → fsync(temp) → rename → fsync(dir) → write sidecar → fsync(sidecar) → fsync(dir)`.
Add a test (or at minimum a documented manual check), and make `qmember verify` report
"sidecar present, size 0 or hash mismatch" as a distinct, loud category — it is the signature of
both this bug and of failing hardware.

### M7. Manual rituals have no dead-man switch — including one that silently drops an entire backup leg

ADR 0017 puts a dead-man switch on "every scheduled job", but the durability plan leans on
**manual** rituals that have none: USB disk rotation, quarterly plain-file rsync, quarterly
prune, annual envelope verification, annual domain confirmation, biennial distro upgrade. Worse,
flow (d) makes the USB leg a "no-op **+ no ping**" when the disk isn't plugged — so the moment
the maintainer stops rotating disks, the leg disappears and monitoring reports success forever.
Only the restore drill has a nag (`last_verified_restore_age_days`), which proves the pattern is
understood; it simply isn't generalised.

**Change:** add `qmember ritual done <name>`, writing timestamps into `var/rituals/<name>`, and
expose every ritual as an age in `/healthz` with one Kuma assertion each:
`usb_backup_age_days` (>45), `plain_leg_age_days` (>140), `plain_leg_verified_age_days`,
`offsite_prune_age_days`, `envelope_verified_age_days` (>400), `domain_confirmed_age_days` (>400),
`domain_expires_days` (B1), `os_support_ends_days` (<180 — a distro past EOL keeps running
`unattended-upgrades` *successfully* while receiving nothing), plus the existing
`last_verified_restore_age_days`. This is the highest-leverage change in the review: it converts
every "will the maintainer remember?" into an alert.

### M8. Nothing ever verifies that alerts still arrive

Every silent-failure defence terminates in a notification channel, and notification channels rot
silently: an expired bot token, a changed phone, an SMTP password, a discontinued free tier. The
classic outcome is discovering after eight months that the alert path broke *before* the thing it
was watching did. Additionally, if either channel is email on the archive's own domain or hosted
on this box, the alert path is circular and fails exactly when needed.

**Change:** add a **monthly canary alert** — one Healthchecks.io check deliberately never pinged
(or a Kuma monitor aimed at a URL that fails on the 1st) so a real alert traverses both channels
every month. No alert arriving = monitoring is decorative. Mandate in ADR 0017 that neither
channel depends on the archive domain, the home box, or the VPS.

### M9. Two years of neglect leaves an *unadministrable* box: Tailscale key expiry and SSO

ADR 0009 puts the whole admin/upload plane behind Tailscale, and `01-context` classes Tailscale
as fail-safe because playback is unaffected. True — but the failure is worse than "uploads pause":

- Tailscale **node keys expire (default 180 days)**. A neglected box silently drops off the
  tailnet, and re-authentication needs console access — which is now unreachable.
- The tailnet hangs off an **SSO identity** (Google/GitHub/Microsoft). Losing that account, or a
  free-tier/pricing change, removes admin access to the archive permanently.
- There is no break-glass path: SSH is "key-only, tailnet-bound", so with the tailnet gone the
  only route is physical, at whatever site the box lives.

**Change:** (a) **disable key expiry on the server node** in the Tailscale console; record it as a
provisioning step *and* a drill check. (b) Document a **break-glass local path**: sshd also
listening on the LAN interface restricted to a fixed LAN address, or a physical-console procedure
with the root password in the sealed envelope. (c) Add a Kuma check (VPS joined to the tailnet)
that the **admin listener** answers, so tailnet loss is an alert, not a discovery. (d) Write one
paragraph on the plain-WireGuard fallback, so "Tailscale is replaceable" is a plan rather than an
assertion.

### M10. If the ISP is CGNAT, the €4 VPS moves into the printed-QR path and nothing in the plan accounts for it

`01-context` §3 flags this in a parenthesis ("load-bearing only under CGNAT") and then never
revisits it; `02` §2.9 and ADR 0017 continue to treat the VPS as fail-safe monitoring. If
OPEN-QUESTIONS #2 resolves to CGNAT, a neglected third-party box running a WireGuard TCP relay is
on the critical path for every scan, for 20 years — with its own OS to patch, its own provider
risk, and its own IP that DNS points at.

**Change:** make the CGNAT branch a first-class durability case, not a contingency paragraph:
`unattended-upgrades` and a reboot window on the VPS; a **"VPS died, rebuild the relay in 30
minutes" runbook** with the WireGuard config stored in `/srv/qmember/config/host/` (so it travels
and is backed up); a Kuma check *from a third place* (or a Healthchecks dead-man pinged by the
home box through the relay) so relay death is distinguishable from home-box death; and an
explicit note that under CGNAT the DNS record points at the VPS, so VPS replacement is a DNS
event with a 60 s TTL. Also re-price the ISP question: paying for a static IPv4 removes a
permanent 20-year dependency and is almost certainly the cheapest durability purchase available.

### M11. Transcoding on "modest specs" is unbudgeted and has no failure path

The design deliberately prefers full-resolution HEVC capture (ADR 0013) and pushes the cost to
the server (ADR 0006), with "1–2 workers, `nice`, timeout" on hardware described only as
"modest". A 20-minute 4K HEVC clip (~7 GB) in software x264 on a low-TDP fanless box can take
many hours, thermally throttled; the `timeout` then kills it. What happens next is undefined: no
retry policy, no give-up state, no alert, and no statement that playback falls back to the
original.

**Change:**
- Make **QuickSync-class hardware an explicit requirement** (N100/N305 or newer) and use
  **VAAPI/QSV for the derived web copy only** — the original is untouched and sacred, so a
  hardware encoder's slightly worse quality is the right trade for a ~20× speedup.
- Resolve the collision with ADR 0010 ("CI-pinned ffmpeg is a correctness property"): CI runners
  have no QuickSync, so declare **software x264 the canonical, CI-verified path** and the
  hardware path an accelerator with a documented manual verification at each ffmpeg major.
  Otherwise the pinning argument quietly stops applying to the encoder actually in use.
- Define the failure state machine: N retries with backoff → `derivative_failed` recorded in the
  sidecar → **serve the original** (correct for most browsers) → `transcode_backlog` and
  `transcode_failures` in `/healthz` with an alert. A permanently stuck queue must not be silent.
- Say the CPU requirement out loud in OPEN-QUESTIONS #9, which currently discusses disk only.

### M12. Host-side operational artifacts are not part of the "migration unit"

`02` §2.2 says "`rsync -aHAX` of this directory *is* the hardware migration", and flow (e) step 2
compresses all host provisioning into "OS, tailscale join, qmember user with SAME UID, mirror,
subvolume". But the files that make the box *operate* are not in the data root: systemd units and
timers, the backup scripts themselves, restic environment files, `unattended-upgrades` config,
fstab mount options, sshd config, log caps, the DDNS service unit (the script is in `config/`, the
unit is not). "The backup scripts weren't in the backup" is the oldest failure in this genre.

**Change:** make `/srv/qmember/config/host/` the source of truth for every host-side file, and add
an idempotent **`bootstrap.sh`** (~60 lines: packages, uid 2000, btrfs mount, install units,
enable timers) in the repo *and* copied into the data root. Then have the restore drill run it —
the drill already builds a scratch box, so it can test **provisioning + restore** for free
instead of restore alone. That is what turns flow (e)'s "<10 minutes of downtime" into a measured
number across the ~4 migrations this archive will really see.

### M13. The app can delete the last second copy up to 24 hours before the archive has one

ADR 0013: "Local copy deleted only after confirmed hash match, only on explicit user action."
Confirmed hash match means *the server has it* — on one filesystem, not yet in any backup. A disk
or box failure that evening loses the memory outright if the user tidied their phone that
afternoon. Effective RPO for fresh media is up to 24 h, with the phone as the only mitigation —
and the UI actively invites removing it.

**Change:** gate the delete affordance on **`backed_up_at`**, not on ingest. The nightly job
already knows which snapshot succeeded; have it write a marker the server reads (or stamp rows
older than the last successful backup) and expose it in `/api/v1`. The app then shows
"safe to delete — in 2 backups" versus "on the server only". Cheap, and it is the difference
between the brief's promise and a plausible, foreseeable loss.

---

## MINOR (but each changes a document)

### m1. Pre-print validation is one checklist line guarding an unfixable artifact

The entire URL is uppercased for QR density (ADR 0003) — including scheme (`HTTPS://`) and host.
That is legal and case-insensitive per RFC, but *linkification* is implemented by camera and
scanner apps of wildly varying quality, and the artifact cannot be reprinted once glued. The
release checklist currently says only "scan the printed page with a second phone before gluing".

**Change:** write `PRINT-CHECKLIST.md` with a **device matrix** executed once, on the real domain,
at final print size, before the first production run: iOS Camera, two Android OEM cameras
(Samsung + one other), one third-party scanner, one cheap/old phone. Decide the fallback *before*
printing (lowercase URL at QR version 4, ~33×33, slightly larger label). Specify **pigment/laser
printing, not dye inkjet** (glue plus 20 years of light), and archive the generated label-sheet
PDF into the data root so a damaged label can be reprinted identically.

### m2. Add a human-readable `INDEX.csv`, and treat `ARCHIVE-README.txt` as a frozen spec

The printed human-readable fallback code (ADR 0002) is meant to let a person with the album and a
backup disk find the file if the domain dies. Today that means hand-grepping hundreds of
`memory.json` files — plausible for a developer, not for the "trusted, minimally technical"
successor of OPEN-QUESTIONS #17. And `ARCHIVE-README.txt` — arguably the most durable artifact in
the project, the thing a stranger reads in 2046 — has its content specified nowhere.

**Change:** have `qmember` write `INDEX.csv` (slug, title, recorded date, relative path, sha256,
group) plus a tiny static `INDEX.html` at the data root on every ingest and nightly; ~40 lines,
lands in every backup leg including the plain disk, and turns the fallback story from "possible"
into "Ctrl-F". Separately, freeze `ARCHIVE-README.txt` at ADR level: layout map, sidecar schema
with a worked example, "how to play these files", slug→file lookup with *and* without the binary,
domain + registrar + expiry, where the plain disk and the envelope live, restic repo URL and
format version — with a CI test that it exists and names the current layout and schema version.

### m3. The detailed `/healthz` should not be public

Kuma reaches `/healthz` from the VPS via Caddy, i.e. over the internet. ADR 0017's field list
(disk free, media counts, hash mismatches, drill ages) is a free inventory and reconnaissance
report for a system whose public surface is otherwise "unguessable GETs only".

**Change:** public `/healthz` returns 200/503 plus `schema_ok`/`db_ok` only; the full document
lives on the **admin listener**, with Kuma reaching it over the tailnet (it is your VPS, and M9
wants it on the tailnet anyway).

### m4. The stated ops budget is about half the real one — which is how rituals get dropped

Claimed: ~30 min/month + two half-days/year. Actual calendar: weekly `restic check`; monthly
read-data-subset, `verify` + scrub, and update session; quarterly prune and plain-disk rotation;
biannual drill; annual envelope test, domain confirmation, Go bump; biennial dist-upgrade; plus
Kuma/Healthchecks upkeep. Honestly costed, ~1.5–2 h/month. An understated budget doesn't reduce
work — it makes the overflow vanish silently, and the vanished rituals are exactly the ones the
durability claims rest on.

**Change:** publish `docs/ops/CALENDAR.md` with per-task time estimates and an explicit **ranked
survival list** — *"if you only ever do three things: (1) keep the domain registered, (2) confirm
the offsite backup is succeeding, (3) one restore drill per year."* Then reduce: fold the weekly
`restic check` into the monthly session (the read-data-subset covers it) and demote prune per M5.
Answer OPEN-QUESTIONS #16 with **(b) honestly** — one drill per year plus the automated nightly
subset restore — unless the owner has genuinely done two drills in a year before.

---

## What survives the attack (recorded so it doesn't get "improved" later)

- **Slug in the sidecar; filesystem as system of record; SQLite as a rebuildable index;
  `reindex` tested on every commit.** This is the correct spine and it eliminates the most common
  cause of dead printed links.
- **Socket-binding plane separation** instead of proxy path rules: unusually good, and it earns
  the no-WAF/no-fail2ban posture honestly rather than by hand-waving.
- **Snapshot-then-restic** instead of Litestream or live-DB copies, and a **drill that ends with a
  physically printed QR being scanned**. Those two are the difference between having a backup and
  having a restore.
- **Server-side single QR encoder + golden decode-and-route test**: the right test aimed at the
  one unfixable artifact.
- **No HLS, no JS player, H.264/AAC hedge, `<video>` + range requests**: this is the 2046 playback
  path and it will still work.
- **Abandonware scan is largely clean.** Go, SQLite, restic, Caddy, btrfs, ffmpeg, systemd are
  safe to 2030+. `piglig/go-qr` is small and single-maintainer but actively published (May 2026),
  vendored, and implements a frozen spec — fine. `modernc.org/sqlite` is the one "large generated
  codebase, thin maintainer bench" dependency: name `mattn/go-sqlite3` + CGO as the documented
  fallback (it costs the static-binary property, not the archive). Obtainium and
  `tus-java-client` are conveniences whose loss costs an afternoon. Uptime Kuma and
  Healthchecks.io are fail-safe by construction — and their *alerting* is covered by M8.
