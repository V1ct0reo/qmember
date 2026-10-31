# Qmember: portability and link longevity

Labels:

- **[DOC]**: what the repo says
- **[OWNER]**: owner decision (there are none yet; see STATE.md §1a)
- **[ME]**: my assessment or proposal

Citations are `path:line` or `path §section`.

The promise being tested: *"A QR code printed on paper in 2026 and glued into a photo album
must, when scanned by a relative's phone in 2046, play the memory it points to."*
(`01-context.md:15-16`).

---

## 1. What a printed code actually depends on

A scan in 2046 succeeds only if **all six** of these hold at that moment:

| # | Link in the chain | Who controls it | Can it be rebuilt later? |
|---|---|---|---|
| 1 | The paper/ink stays readable (pigment, EC-Q, quiet zone) | Owner, at print time | **No.** Fixed at print (`PRINT-CHECKLIST.md`) |
| 2 | The encoded **string**: `HTTPS://<DOMAIN>/M/<SLUG>` | Fixed at print | **No** |
| 3 | **The domain** resolves to something the family controls | Registrar plus whoever holds the account | Only while it is still registered to the family. A lapse means a squatter (`01-context.md:52`) |
| 4 | A **valid TLS certificate** for that domain at that IP | Anyone with DNS control | Yes, in minutes (ACME) |
| 5 | Something answers `/M/<SLUG>` (case-insensitive, hyphen-tolerant) | Any server that can read the archive | Yes, if the code or the spec survives |
| 6 | The **bytes**, plus a slug→file mapping, in a format a 2046 browser plays | The archive copies | Yes, if any copy survives and the format is still decodable |

The design's central thesis is correct: rows 4–6 must be replaceable and only rows 1–3 are
fixed (`01-context.md:18-23`, `selfhost-ops.md` §0, `existing-solutions.md` §5). In practice
row 3 means **registrar-account control**, not just "the domain is registered". A registered
domain whose DNS nobody can change is as dead as a lapsed one.

---

## 2. What the current plan already gets right [DOC]

I rate this well above typical self-hosted projects.

- **The slug lives in the sidecar.** Losing the DB can't orphan a code (`sidecar-schema.md:23`,
  `ADR 0005`). This is the most important single decision in the project.
- **Link state lives in the sidecar.** Removal survives reindex and restore (`ADR 0005:27-29`).
- **The URL scheme is owned.** No shortener and no third-party routes (`ADR 0002`,
  `01-context.md:178-184`). The `/m/<slug>` shape is frozen, and `v1.0.0` is tagged at the first
  real print to make the contract explicit (`ENGINEERING.md` §4).
- **A human-readable archive.** Plain files, JSON, `INDEX.csv`/`INDEX.html` and
  `ARCHIVE-README.txt` (`02-containers.md:87`).
- **The H.264/AAC web copy is backed up** as a hedge against codec rot (`ADR 0005:52-59`,
  `ADR 0006 §5`).
- **The binary and APK sit in the backup set** (`var/releases/`), so a restore needs no
  internet (`01-context.md:56`).
- **Domain lifecycle.** Rolling top-up to the maximum term, prepaid balance, RDAP expiry
  alerts, registrar lock, two off-domain mailboxes, and the successor as an account contact
  (`ADR 0002:33-44`).
- **Four backup legs.** One of them is plain files at a relative's house (`ADR 0011`). There is
  also a sealed succession envelope in a third location (`ADR 0019`).
- **An annual drill that ends with a phone scanning real paper** against a restored box
  (`03-key-flows.md §(d)` step 5).
- **A human fallback code printed under every QR** (`ADR 0002:49-52`).

All of this keeps working **while someone competent is still maintaining it**. The gaps are
mostly in what happens when the system has been off for years and the next person wasn't
part of it.

---

## 3. Failure modes: honest evaluation

Severity reflects impact on printed codes × likelihood over 20 years, under the current plan.

| ID | Failure mode | Current coverage | Gap | Severity |
|---|---|---|---|---|
| R1 | **Domain lapses and is re-registered by a squatter** | Strong prevention (ADR 0002, ADR 0017 RDAP) | Once lost, it's unrecoverable: every album then points at a stranger. Prevention depends on someone paying, and nothing funds the domain after the maintainer is gone. | **critical** |
| R2 | **Registrar account inaccessible** (2FA phone lost, maintainer died, registrar acquired) while the domain is still registered | Successor as account contact; envelope holds the registrar account (`ADR 0002:41-43`, `ADR 0019:29`) | No drill tests that the successor can actually log in and change an A record. The envelope check asks "contents current?" (`CALENDAR.md:32`), not "can they log in?" | high |
| R3 | **Maintainer loss** (death, illness, disinterest) | Envelope, successor, plain leg, ARCHIVE-README (`ADR 0019`, OQ #17) | OQ #17 is unanswered. ARCHIVE-README isn't written. The successor is "minimally technical" (`OPEN-QUESTIONS.md:287`), yet the restore path (`03-key-flows.md §(d)`) assumes bootstrap.sh, btrfs, LUKS+TPM, Caddy, lego and Tailscale. | **critical** |
| R4 | **Long downtime** (years with the box off, nobody paying) | Domain runway ≥9 years (`ADR 0002:33-36`) | Side effects nobody has listed. (a) The Hetzner Storage Box is cancelled for non-payment, so the offsite leg disappears silently. (b) Healthchecks/uptime accounts lapse, so no alerts. (c) The Tailscale account or SSO lapses, so no admin. (d) GitHub may still have the repo, or it may not (if private, OQ #4). Only the USB leg and the plain leg survive non-payment. | high |
| R5 | **Source code lost** (private repo deleted, GitHub gone, account lapsed) | Binaries in `var/releases/` (`01-context.md:56`) | **No source code in any backup leg.** If the 2026 binary won't run in 2046 (e.g. on a non-x86/ARM platform or an incompatible kernel), there is nothing to rebuild from. Vendoring (`README.md:113`) helps only if someone has the repo. | high |
| R6 | **Heavy resurrection path** | Bootstrap + restore drilled yearly (`ROADMAP.md` M4) | The documented path is the *migration* path for a maintainer: Debian-style host, `bootstrap.sh`, uid 2000, btrfs raid1, LUKS+TPM, Caddy plus lego DNS-01, Tailscale, `secrets.env`. There is no minimal path ("binary + folder + TLS"). ADR 0009:49-53 makes the admin bind address mandatory and has no wildcard fallback, which is correct. But a resurrector without Tailscale must know to configure a loopback admin address. That isn't documented. | high |
| R7 | **Plain-leg filesystem can't be read in 2046 without Linux** | The plain leg is "readable in 2046 with no software" (`02-containers.md:152`) | The disk is **btrfs** (`ADR 0018:53-55`, `ADR 0011:96`), probably inside **LUKS** (OQ #6 recommends option (c)). Windows and macOS read neither, so "no software needed" is false for most relatives. | high |
| R8 | **Total DB loss** | `qmember reindex` from sidecars, tested on every commit (`ENGINEERING.md` §6) | There is no command to recreate the admin credential (STATE §3). The plain leg ships no DB *by intent*, but ships it by accident because the rsync is missing `--exclude db/` (STATE §2.1). | medium |
| R9 | **Format rot** (HEVC, JSON, mp4) | H.264/AAC web copy backed up; JSON/UTF-8 (`ADR 0006 §5`) | Fine for AV. Not covered: the *viewer page* itself (server-rendered HTML with native `<video>`) has to be re-hosted, and nothing records the exact HTML/CSS contract. Minor. | low |
| R10 | **Host/ISP loss** (CGNAT, IP change, router reset) | DDNS with 60 s TTL, DNS-01 renewal, CGNAT relay plan (`ADR 0009`) | Well covered. | low |
| R11 | **Data loss** (disk, fire, ransomware) | Raid1, 3 off-box legs, provider snapshots, drills (`ADR 0011/0018`) | Well covered, conditional on OQ #5/#6/#7 being answered and the rituals actually being done. | medium |
| R12 | **The printed string itself** (uppercase linkification, domain length) | Device matrix before the first print (`PRINT-CHECKLIST.md`) | The domain length limit is never stated: ≤9 characters to stay at version 3-Q, ≤8 for the documented lowercase fallback (STATE §2.5). Nothing records the *exact* encoded string per label, so a resurrector can't enumerate the URLs that must keep working. | medium |
| R13 | **Group code silently widens** | Warning at print time (`PRINT-CHECKLIST.md:38-39`) | It's a permanence issue, not a portability one. See UX.md §4. | medium |
| R14 | **Slug/checksum spec is ambiguous** | ADR 0003 | The example slug is invalid and the checksum algorithm is unspecified (STATE §2.2). A reimplementer could reject valid printed codes by validating the checksum wrongly. | medium |

**The honest summary.** As designed, a printed code survives anything except:

- domain or registrar loss
- the knowledgeable maintainer disappearing
- a long unpaid outage

That is because resurrection assumes 2026-era operational knowledge. Domain loss can only be
prevented. The other two can be fixed cheaply with the mechanisms below.

---

## 4. Proposed mechanisms [ME]

Ordered by value per effort. Each one says what changes and where.

### M1. Put the source code in the archive

- Every release copies `qmember-src-<ver>.tar.gz` (the full repo at that tag, **including
  `vendor/`**) into `var/releases/<ver>/`, next to the binaries and `SHA256SUMS`.
- Also archive a pinned Go toolchain tarball for linux/amd64 (~70 MB, once per toolchain bump).
- These ride every backup leg, including the plain leg.
- CI asserts that the release contains the source tarball and that
  `go build -mod=vendor ./...` succeeds from the tarball **with network disabled**.

This closes R5 and keeps OQ #4 low-stakes: the 20-year story no longer depends on the repo
being public (`OPEN-QUESTIONS.md:85-90`).

### M2. Viewer-only mode: one command, no dependencies

`qmember serve --viewer-only --data /path/to/qmember --listen 127.0.0.1:8080`

- **Starts no admin listener at all.** This doesn't conflict with ADR 0009's fail-closed rule.
  A missing admin address still refuses to start unless `--viewer-only` is passed explicitly,
  and in viewer-only mode the admin routes aren't compiled into the mux.
- **Needs no DB.** It builds an in-memory index from a sidecar walk at startup (at a few
  hundred memories that takes well under a second, OQ #15). It ignores `db/` entirely, so it
  can't fail on a schema mismatch.
- **Needs no ffmpeg, Tailscale, secrets or systemd.**
- Serves exactly the public routes (`02-containers.md:79`) with the link-state middleware.
- Optional: `--tls-domain DOMAIN --acme-email …` using Go's `autocert` (HTTP-01/TLS-ALPN). A
  resurrector then needs no Caddy and no DNS API. Accepted trade: the DNS-01 argument in
  ADR 0009 is about *neglect*, and resurrection is an *attended* moment.

This closes R6 and part of R8. It is also the simplest local development loop, so it pays
for itself during M1.

### M3. Static export: the zero-code resurrection

`qmember export-static --out /mnt/export` writes a tree that any static web server can serve
(Caddy `file_server`, nginx, `python3 -m http.server` behind a TLS proxy, or an object-store
website):

```
export/
  index.html                         # "Type the code printed under the QR" + how-to
  M/<SLUG>/index.html                # the viewer page, same copy as the live server
  M/<SLUG>/media.mp4                 # hardlink/copy of web.mp4 or original
  M/<SLUG>/original.<ext>
  m/<slug-lowercase>/ → ../M/<SLUG>/ # alias (symlink) for typed lowercase URLs
  G/<SLUG>/index.html                # group page: members in group order, removed omitted
  REMOVED/…                          # removed slugs get only an index.html notice
  ROUTES.txt                         # every printed URL → file it maps to
```

- **A removed slug keeps its printed path.** `M/<SLUG>/index.html` holds the removed notice, and no media files are exported for it. The `REMOVED/` listing above is only an index; the printed path itself must never 404.
- **Uppercase paths are primary**, because the QR encodes `/M/<SLUG>` and static servers are
  case-sensitive (`backend-stack.md` §5 "routing trap").
- Hyphenated, typed codes won't match statically. That is accepted: the scanned QR is the
  primary path, and `index.html` explains how to find a code in `INDEX.html`.
- Run it on demand and at every annual drill, not nightly (it duplicates media unless
  hard-linked).
- The **drill asserts the export works**: serve it, then scan a real printed QR against it.

Why this matters: it reduces "old codes work again" to "put a folder on any web host with a
cert". It doesn't depend on Go, on Linux or on the qmember binary still running in 2046. It's
the strongest answer to "someone stumbles on the source after a long outage".

### M4. Make the domain survive the maintainer (R1/R2)

Keep everything in ADR 0002 and add:

- **Fund it.** A registrar prepaid balance sized for **≥10 years of renewals**, plus a line in
  the envelope: "the domain must be renewed *even if the archive is retired*. If you shut
  Qmember down, keep the domain and point it at a static 'this archive has closed; contact X'
  page." A retired archive whose domain lapses becomes a malware vector in every album
  (`ADR 0002:19-21`).
- **Drill the successor's access, not just the envelope's contents.** Once a year the second
  person logs into the registrar and *changes a TXT record* (e.g.
  `_qmember-check.<domain> TXT "2027-03"`). The on-box healthcheck verifies the TXT value and
  feeds a new `successor_dns_verified_age_days` (>400). This turns "the successor can act"
  from an assumption into an alarmed fact.
- **Keep the DNS zone in the repo** (`deploy/dns/zone.txt`), as `backend-stack.md` §5 already
  suggested and the architecture dropped. Moving registrars then means re-entering the records
  from a known file.
- **Domain constraint for OQ #1:** ≤9 characters including the TLD (STATE §2.5).

### M5. A viewer-side "page code" root page

- `/` returns a static page: what this is, "type the code printed under the QR", and an
  example URL. No form, so the CSP's `form-action 'none'` stays.
- Print the fallback on the label as a **full URL**, `domain/m/7K3Q-M2XW-…`, not
  code-plus-bare-domain.
- Accept `/<SLUG>` (no `/m/`) as a redirect to `/m/<SLUG>`, for people who type only the
  domain and the code.

This closes the gap where the label's provenance line points at an undefined `/`
(STATE §2.16).

### M6. Record exactly what was printed: the printed-URL ledger

On every print run, write `prints/<batch-id>/`:

- `labels.json`: for each label, `{slug, kind: memory|group, encoded_string, qr_version, ec,
  domain, printed_at}`
- `sheet.html` plus one `qr-<slug>.svg` per label (the exact artifact; replaces the
  "label-sheet PDF" that has no mechanism, STATE §2.3)

Add `qmember check-printed --base https://host`. It fetches every `encoded_string` from the
ledger against a running server and expects 200 (active) or the removed page. It **never
accepts a 404**.

This is the resurrector's automated "do the old codes work?" test, and it doesn't need the
physical albums. It closes the R12 enumeration gap.

### M7. Make the plain leg actually readable without software (R7)

- **Recommend: exFAT plus `SHA256SUMS`, unencrypted, at a trusted household.** That is
  OQ #6(a), and ADR 0011:97 already allows the SHA256SUMS fallback. Windows, macOS and Linux
  read it natively. Verify with `sha256sum -c` at each rotation. If you want a second
  integrity layer, also ship `par2` recovery files.
- If confidentiality must win (OQ #6(c)), stop calling this leg "no software needed". Write
  "needs a Linux live USB stick; here is how" into the printed README in the disk's case.
- Either way, fix the rsync to `--exclude db/` and assert the manifest in CI (STATE §2.1).

### M8. An admin escape hatch for post-restore states (R8)

- `qmember admin reset-password` (local CLI, root only) recreates the admin credential.
- `qmember admin bind --loopback` documents the "no Tailscale" admin path through an SSH
  tunnel.

ADR 0005:48 calls the admin credential re-creatable "by a human". This makes that true.

### M9. Paper-side redundancy

These cost nothing and survive every digital failure.

- **The album back-page card (restoring `backend-stack.md` §5's dropped suggestion).** One
  sheet glued inside the back cover of every album:
  - "These QR codes open family recordings at DOMAIN."
  - A table of each code → title → page.
  - "If they stop working: the recordings are also on the archive disk at <household>. Each
    code below is listed in INDEX.html there."
  - The successor's name.

  Generate it from `placements` (UX.md §3).
- **The human fallback code under each QR** (already in ADR 0002).

### M10. Fix the slug specification (R14)

- State the alphabet precisely (RFC 4648 `A–Z2–7`).
- Specify the checksum, e.g. "base32 character of (CRC-8 or sum of the 5-bit values) mod 32
  over the 26 data characters", with a test vector.
- Replace the invalid example.
- Rule: **resolvers look up by the 26 data characters first and treat the checksum as advice**
  (a bad checksum gives the "looks mistyped" page only if the lookup also fails). A
  reimplementation with a buggy checksum then can't break valid codes.

### M11. Long-downtime hygiene (R4)

- In ARCHIVE-README and the envelope, list **which legs die on non-payment** (Storage Box),
  **which accounts die on inactivity** (monitors, Tailscale) and **which never do** (USB, plain
  leg, envelope).
- Prepay the Storage Box yearly if Hetzner allows it. Otherwise accept the loss and rely on
  the offline legs.
- A resurrector should **not** assume the offsite repo exists.

---

## 5. Resurrection procedure

**Scenario:** the service has been down for a long time (years). Someone, perhaps not the
original maintainer, has the **source code** and possibly a **backup disk** or the old box's
disks. Goal: old printed QR codes play again.

### 5.0 Preconditions that must be true **today** for this to work

Without these, no procedure helps.

| # | Must already be true | Status today | Mechanism |
|---|---|---|---|
| P1 | The domain is still registered to the family (or recoverable from the registrar's redemption period) | No domain yet | ADR 0002 plus M4 funding |
| P2 | Someone has registrar-account access | No successor named (OQ #17) | ADR 0019 envelope plus M4 TXT drill |
| P3 | At least one data copy exists *outside* the box, readable without the box's TPM: plain leg, USB plus restic password, or the Storage Box (if still paid) | Not set up | ADR 0011, M7 |
| P4 | The copy contains **sidecars with slugs**, media, `ARCHIVE-README.txt`, `INDEX.html` | Designed | ADR 0005, `02-containers.md:87` |
| P5 | The copy contains **binaries and source** (`var/releases/<ver>/`) | Binaries designed. **Source isn't** | M1 |
| P6 | `ARCHIVE-README.txt` contains this procedure | File doesn't exist yet | Write it now |
| P7 | The slug spec (alphabet, case-insensitivity, hyphen-stripping, checksum) is written in ARCHIVE-README | Spec is ambiguous | M10 |
| P8 | The printed-URL ledger exists (`prints/*/labels.json`) | Not designed | M6 |
| P9 | Passphrases (restic, LUKS) are in the envelope and/or the disk case | Designed | ADR 0019, OQ #6 |

### 5.1 The procedure

Steps marked ⚑ are where most resurrections would fail without the mechanisms above.

**Phase A: secure the name (do this first, before touching any data)**

1. **Check the domain** with any WHOIS/RDAP lookup
   (`rdap.verisign.com/com/v1/domain/<domain>` for .com).
   - Registered to the family: go to step 2.
   - In grace or redemption period: **renew it today** through the registrar. The family's
     account is needed (envelope). Redemption costs more but works.
   - Taken by someone else: printed codes can't be saved by any technical means. Continue
     anyway to recover the archive for the family. The human fallback codes plus `INDEX.html`
     still map each album code to its file.
2. ⚑ **Log into the registrar** using the envelope (ADR 0019). Confirm you can edit DNS. Turn
   off any stale DDNS/API token. Leave registrar lock **on**.

**Phase B: find and verify the data**

3. **Find a data copy**, in this order of preference:
   - (a) the old box's disks (btrfs raid1, LUKS, recovery passphrase in the envelope)
   - (b) the plain-leg disk at the relative's house
   - (c) the USB restic disk plus the restic password
   - (d) the Storage Box, if the account still exists
4. **Read `ARCHIVE-README.txt`** at the root of the copy. It contains this procedure, the
   layout, the slug rules and the registrar name.
5. **Mount or restore onto any Linux machine** (amd64 or arm64; a laptop is enough for a
   family-scale archive):
   - Plain leg (exFAT per M7): plug it in.
   - LUKS: `cryptsetup open /dev/sdX qm` with the passphrase from the case or the envelope,
     then `mount /dev/mapper/qm /mnt/qm`.
   - Restic: use the static restic from the disk case, then
     `restic -r <repo> restore latest --target /srv`.
6. **Verify integrity before serving anything.**
   - Plain leg: `cd /mnt/qm/qmember && sha256sum -c SHA256SUMS`.
   - With the binary: `qmember verify --data …`. **Removed memories must still be removed**,
     because link state comes from the sidecars.

**Phase C: get a server running locally**

7. ⚑ **Get a runnable server**, in this order of preference:
   - (a) `var/releases/<latest>/qmember-linux-<arch>` (check `SHA256SUMS`). Try it:
     `./qmember version`.
   - (b) Build from the archived source (M1):
     `tar xzf qmember-src-<ver>.tar.gz && cd qmember/server &&
     GOFLAGS=-mod=vendor CGO_ENABLED=0 go build ./cmd/qmember`. Use the archived Go toolchain
     if no current one works, or any later Go thanks to the Go 1 compatibility promise.
   - (c) No working binary and no buildable source: use the **static export**, or recreate it
     by hand. `INDEX.csv` lists slug → relative path, and a 30-line script can write
     `M/<SLUG>/index.html` with a `<video src="media.mp4">` (M3). Go to step 10 with a static
     file server.
8. ⚑ **Start in viewer-only mode** (M2), with no DB, Tailscale, ffmpeg or secrets:
   `./qmember serve --viewer-only --data /mnt/qm/qmember --listen 127.0.0.1:8080`
9. **Test locally against the printed contract:**
   - `curl -sI http://127.0.0.1:8080/M/<SLUG-from-INDEX.csv>` should return 200.
   - `…/M/<SLUG>/media` with `Range: bytes=0-1` should return 206.
   - A removed slug should return the removed page, and its `/media` should return no bytes.
   - ⚑ `./qmember check-printed --base http://127.0.0.1:8080` should report zero 404s across
     every URL ever printed (M6 ledger).

**Phase D: put it back on the public internet**

10. **Expose it.** Any machine with a public IPv4 works: a home connection with port-forward
    of 80/443, or a small VPS (copy the data there or relay to it).
    - **HTTPS is mandatory.** The QR says `HTTPS://`, and HSTS was sent for years, so browsers
      refuse plain HTTP for this domain.
    - Simplest: `qmember serve --viewer-only --tls-domain <domain>` (M2 autocert).
    - Or Caddy with a two-line Caddyfile: `<domain> { reverse_proxy 127.0.0.1:8080 }`. For the
      static export use `<domain> { root * /mnt/export; file_server }`.
11. **Point DNS.** At the registrar, set the apex `A` (and `AAAA` if stable) to the new IP with
    TTL 60. Wait for propagation.
12. **Verify from outside.** On a phone using mobile data (not home Wi-Fi), **scan a real
    printed QR from an album**. It must play and seek. Repeat with one group code and, if
    possible, an iPhone. Run `check-printed --base https://<domain>`.

**Phase E: make it durable again**

13. **Restore backups before adding anything new.** Make one fresh copy of the data to a
    second disk *immediately*. Set up the offsite leg again (new restic repo, new password,
    into a new envelope).
14. **Only then** restore the admin plane: Tailscale or a loopback admin over SSH (M8),
    `qmember admin reset-password`, then `bootstrap.sh` if you want the full 2026 operational
    setup back (`03-key-flows.md §(e)`).
15. **Write it down.** Add a line to `DRILL-LOG.md` / ARCHIVE-README: date, who, what worked.
    Update the envelope.

### 5.2 What the procedure deliberately does **not** need

GitHub, Tailscale, the old SQLite DB, the Android app, ffmpeg, Healthchecks, the old box's
TPM, `secrets.env`, the original maintainer, or any knowledge of 2026-era ops. Each of those
is a dependency the current documented restore path has (`03-key-flows.md §(d)` steps 1–3)
and a resurrector may not.

---

## 6. Score

**6 / 10 for the current plan, as a design.** Today's *reality* is 0, because nothing has
been built or registered (STATE §0).

**Why not lower:**

- The data layer is close to ideal for portability: slugs and link state in human-readable
  sidecars, a rebuildable index, an owned URL scheme, a backed-up H.264 hedge, binaries in the
  backup.
- The ops plan is thorough and adversarially reviewed.

**Why not higher:**

- The source code isn't archived.
- There is no minimal or viewer-only resurrection path. The documented restore assumes the
  full 2026 ops stack and its operator.
- The "no software needed" plain leg is btrfs (+LUKS), which most people can't read.
- Successor control of the registrar is assumed, not drilled.
- There is no ledger of what was printed.
- Domain funding beyond the maintainer's life isn't addressed.

**With M1–M7 in place I'd score it 9.** The remaining point is the domain, which no design can
make immune.
