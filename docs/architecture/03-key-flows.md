# Qmember — 03: Key Flows

**Status:** proposed (kickoff architecture 2026-08-18, revised same date after the review
pass)

> **2026-12-13: for M1, [`api.md`](api.md) is authoritative where this file differs.** That
> covers the free-space threshold (`min_free_gb`, ADR 0022 §5, not `max(20 GB, 10%)`), the
> finalise step order (idempotency first) and response shape, `recorded_at` in the tus
> metadata, 404/410 status codes behind the friendly pages, and `/c` redirecting to
> `/m/<canonical slug>`. The app-side steps describe the superseded Kotlin design (ADR 0013);
> ADR 0021 applies.

Sequence-level walkthroughs of the six flows the system lives or dies by. Steps marked
**[test]** are the ones CI or the release checklist must cover.

---

## (a) Capture & upload a memory

Actors: owner's phone (Android app or browser upload page) → admin listener (HTTPS,
tailnet-only).

```
Phone (app)                          qmember (admin listener, tailnet-only, TLS)
  |                                     |
  | 1. record video (CameraX, AVC/AAC requested, max resolution;
  |    HEVC accepted if 4K is HEVC-only) or audio (MediaRecorder→AAC/.m4a
  |    inside a microphone foreground service)
  | 2. compute SHA-256 while writing; persist item in Room queue
  |                                     |
  | 3. POST /api/v1/uploads  (tus creation; device token;
  |    metadata: sha256, size, filename, recorded_at w/ UTC offset) |
  |<-- 201 + Location (upload URL) + free-space info ---------------|
  |    (server REFUSES creation below max(20 GB, 10%) free — a full
  |     disk must fail uploads loudly, never SQLite/btrfs quietly)
  | 4. PATCH chunks at offset (WorkManager worker; foreground for
  |    the just-recorded item, plain work for backlog)              |
  |    ... network dies ...            |
  | 5. HEAD upload URL -> server-reported offset; resume PATCH [test: mid-PATCH
  |    disconnect resumes at correct offset with matching hash]     |
  | 6. POST /api/v1/memories {upload_id, sha256, title, groups}     |
  |                                     | 7. verify SHA-256 over assembled file;
  |                                     |    reject on mismatch (original still
  |                                     |    exists in two places)
  |                                     | 8. ffprobe TYPE GATE: whitelist container
  |                                     |    (mp4/m4a/webm/mp3/wav/flac/ogg);
  |                                     |    extension + Content-Type derive from
  |                                     |    the probe, never the client filename;
  |                                     |    unidentifiable -> REJECT [test]
  |                                     | 9. hash = idempotency key: existing
  |                                     |    memory -> 200; new -> 201  [test]
  |                                     | 10. INGEST (durability order is a
  |                                     |    REQUIREMENT — ADR 0005):
  |                                     |    a. fsync(temp in var/incoming/)
  |                                     |    b. rename(2) -> media/YYYY/MM/<ULID>/
  |                                     |       original.<ext>; fsync(dir)
  |                                     |    c. mint slug (YYYYMMDD- + 60 random
  |                                     |       bits Crockford base32 + check char)
  |                                     |    d. write memory.json sidecar LAST;
  |                                     |       fsync(sidecar); fsync(dir)
  |                                     |       (sidecar exists => file durable)
  |                                     |       [test: crash between b and d never
  |                                     |        yields sidecar-without-valid-media]
  |                                     |    e. insert SQLite index row; update
  |                                     |       INDEX.csv/INDEX.html
  |                                     |    f. push to in-memory transcode channel
  |                                     |       (NO persisted job table — a startup
  |                                     |        + periodic sweep finds missing
  |                                     |        derivatives from the tree walk)
  |<-- {id, slug, url, qr_url} ---------|
  | 11. mark uploaded; KEEP local copy. | 12. async, bounded (1-2 nice'd workers,
  |     Delete affordance appears ONLY  |     sandboxed unit: media/ RO, no network
  |     when the server reports         |     — ADR 0006 §9): ffprobe; app videos
  |     backed_up_at (in the last       |     never +faststart -> lossless remux;
  |     successful offsite snapshot),   |     HEVC/odd codecs -> derived/<id>/web.mp4
  |     and only on explicit user       |     (H.264/AAC +faststart, QSV/VAAPI);
  |     action. "On the server only"    |     AAC .m4a audio -> no derivative;
  |     is shown until then. [test]     |     poster @10%, waveform for audio.
  |                                     |     FAILURE PATH: N retries w/ backoff ->
  |                                     |     sidecar derivative.status=failed ->
  |                                     |     playback serves original; healthz
  |                                     |     transcode_failures alerts. [test]
```

Unreachable server (tunnel down) is **queued, never an error**; Settings shows a reachability
row. The browser upload page follows steps 3–10 identically — same tus endpoint, same ingest.

## (b) Group memories + generate & print QR

```
Owner (laptop, tailnet)              qmember admin plane
  | POST /api/v1/groups {title} ------->| create group: ULID + own dated slug
  |                                     | write groups/<ULID>/group.json (slug inside)
  | PATCH memories: assign group ------>| update sidecars + index
  | GET /admin/print?ids=... ---------->| render label sheet (HTML + @page CSS):
  |                                     |   WARN if a group code is included:
  |                                     |   "printing this code shares all N
  |                                     |    memories in this group" (scope is
  |                                     |    irreversible once on paper)
  |                                     |   record PRINT BATCH id on every link
  |                                     |   (the bulk-revocation unit, ADR 0007)
  |                                     |   on "printed" confirmation: write the
  |                                     |   PRINT LEDGER labels/<id>/label.json +
  |                                     |   batches/<b>/sheet.html + SVGs (exact
  |                                     |   encoded URL, host, manifest; identical
  |                                     |   reprints in the 2040s — ADR 0014 rev.)
  |                                     |   per label:
  |                                     |   - QR SVG from the ONE vendored encoder:
  |                                     |     HTTPS://<DOMAIN>/M/<SLUG> fully
  |                                     |     UPPERCASED -> alphanumeric mode,
  |                                     |     version 3 @ EC-Q for hosts <=14 chars,
  |                                     |     v4 for <=34 (ADR 0003 table) + 4-module
  |                                     |     quiet zone [test: decode SVG, assert
  |                                     |     decoded URL ROUTES via the real mux;
  |                                     |     CI fixtures use example.invalid]
  |                                     |   - human-readable fallback: hyphen-grouped
  |                                     |     code + checksum + "<domain>/c" typed-
  |                                     |     code address + caption (title/date)
  |                                     |   print gate: originals offsite-backed-up
  | print at 100% scale, size per ADR 0003 table; PIGMENT/LASER, never dye inkjet
  | FIRST PRODUCTION RUN ONLY: execute docs/ops/PRINT-CHECKLIST.md device matrix
  |   (iOS Camera, 2 Android OEM cameras, 1 third-party scanner, 1 old/cheap phone,
  |    real domain, final size; fallback if linkification fails anywhere:
  |    lowercase URL, one QR version larger) BEFORE gluing anything
  | EVERY RUN: scan the printed page with a second phone before gluing
```

The Android app fetches `GET /api/v1/links/{slug}/qr.png` (same encoder server-side) and
caches it; it never generates QR codes on-device — a second generator could silently diverge
on case or EC level, outside the golden test's protection. (Since 2026-10-31 the app does
*decode* QR codes — "Scan a printed code" resolves any printed slug against its configured
server regardless of the printed host; ADR 0020 §6.) After gluing, the owner marks each label
glued with album + page (`label.json` placement, ADR 0014).

## (c) Viewer scans QR → playback / download

```
Viewer phone                Caddy                    qmember public listener
  | camera decodes HTTPS://<DOMAIN>/M/20261212-...    |
  | GET /M/2026... --------->| TLS (cert via lego     |
  |                          | DNS-01), HSTS,         |
  |                          | no-referrer, noindex,  |
  |                          | CSP; proxy ----------->| normalise case + strip hyphens
  |                          |                        | BEFORE mux [test: /M/UPPER routes]
  |                          |                        | validate checksum char
  |                          |                        | LINK-STATE MIDDLEWARE — one
  |                          |                        | resolver in front of EVERY /m/,
  |                          |                        | /g/, /s/ route, page AND bytes:
  |                          |                        |   active  -> serve
  |                          |                        |   removed -> "this memory was
  |                          |                        |     removed" page; /media,
  |                          |                        |     /original, /poster STOP TOO
  |                          |                        |     [test: state x route matrix]
  |                          |                        |   unknown -> friendly page +
  |                          |                        |     miss rate limit (under /m/
  |                          |                        |     and /g/ ONLY; other paths
  |                          |                        |     are genuine 404s — the
  |                          |                        |     negative monitor needs that)
  |<-- server-rendered HTML: title, date, context, native <video>/<audio>,
  |    poster/waveform, download link. External stylesheet (CSP has no
  |    unsafe-inline). NO OpenGraph/Twitter tags, no poster in metadata —
  |    a messenger unfurl must yield a blank card, not family video.
  |    Group title shown as TEXT, never a link to /g/ (scope never widens).
  |    One line of copy: "this link is the key — share the album, not the link".
  | <video> seeks: GET /m/{slug}/media with Range ---->| http.ServeContent: 206,
  |                          | (unbuffered,           |  ETag, serves web.mp4 if it
  |                          |  flush_interval -1)    |  exists, else original
  |                          |                        |  (Content-Type from probe,
  |                          |                        |   never client-supplied)
  | download: GET /m/{slug}/original ----------------->| Content-Disposition:
  |                                                    |  attachment (archival master)
  | group QR: GET /G/{slug} -> group page re-evaluates EACH member's state,
  |   omits removed members (never lists them as "removed")
  | (2026-10-31) share link: GET /S/{token} -> same middleware: token valid +
  |   not expired/revoked AND target link_state active, evaluated per request
  | (2026-10-31) typed code: GET /c?code=20261212-... -> normalise, checksum ->
  |   303 /M/{slug} (or "looks mistyped" page) — same miss rate limit
```

The public listener is the **viewer unit** (ADR 0009 process split); it reads `link_state`
from the sidecar on every request, so a removal made on the admin plane stops bytes
immediately even though the two run as separate processes.

Ops keeps this true: hosted monitor fetches the (synthetic) canary page + media and watches
TLS expiry; a **coarse total-egress / requests-per-hour alarm** on the public listener is the
leak-noticing mechanism (per-link byte metering was reviewed and rejected — ADR 0007). The
leak **response ladder** (inspect → remove → bulk-remove by print batch → reprint decision)
is written in ADR 0007.

## (d) Backup + verified restore

**Nightly backup (systemd timer, wrapped in Healthchecks.io start/success/fail pings):**

```
1. sqlite3 db/qmember.db "VACUUM INTO var/snapshots/latest.db"  # FIXED name, overwritten;
                                                                # dated copies exist only as
                                                                # pre-upgrade snapshots (keep 3)
2. btrfs subvolume snapshot -r /srv/qmember /srv/.snap/current  # STABLE path (restic parent
                                                                # matching); data root IS a
                                                                # btrfs subvolume (ADR 0018)
3. restic backup /srv/.snap/current --exclude-file=config/host/restic-excludes.txt
     # committed list: var/incoming/, var/snapshots/ (latest.db re-included), var/log/
     # KEPT deliberately: db/, config/ (secret-free), var/caddy/, var/releases/, derived/
     -> Hetzner Storage Box   (credential CAN delete; PROVIDER SNAPSHOTS daily-7 + monthly
                               are the immutability layer — ADR 0011)
     -> local USB disk if plugged (detected by UUID; if absent, usb_backup_age_days keeps
        climbing toward its alarm — a stopped rotation alerts, it is NEVER a silent no-op)
4. restic forget --keep-daily 14 --keep-weekly 8 --keep-monthly 24 --keep-yearly 20
     # NO --prune; prune is annual, from a second machine
5. stamp backed_up_at markers for the app's delete gating (ADR 0013)
6. delete snapshot; ping dead-man switch
```

**Monthly session (~1 h, one dead-man check):** restic check + --read-data-subset=n/12;
qmember verify (hash scrub; "sidecar present but media zero/mismatched" is a loud, separate
category); btrfs scrub both mirror legs; review /healthz; update session per ADR 0012.

**Quarterly plain leg (manual ritual — `qmember ritual done plain-leg` + verify stamp):**

```
rsync -aHAX --exclude var/incoming/ --exclude var/snapshots/ --exclude var/caddy/ \
      --exclude var/log/  /srv/.snap/current/  /mnt/plain/qmember/     # NO --delete, ever
# ships: media+sidecars, derived/, INDEX.csv, ARCHIVE-README.txt, var/releases/ (binary)
# does NOT ship: TLS keys, DB (auth hashes), secrets — sidecars are the system of record
btrfs scrub start -B /mnt/plain    # integrity verify AT EVERY ROTATION; log to DRILL-LOG.md
# disk case contains: printed README, static restic (amd64+arm64), repo format version,
# LUKS passphrase on paper if OPEN-QUESTIONS #6(c) chosen
# annually: one full non-incremental rewrite; replace disk hardware ~5-yearly
```

**Verified restore (the ANNUAL drill — the promise is "a scanned QR plays", so that is what
is tested; frequency: OPEN-QUESTIONS #16):**

```
1. Scratch box (spare mini-PC/VM). Run config/host/bootstrap.sh   # provisioning IS drilled:
   packages, uid 2000, btrfs, units, timers — measured, not guessed
2. restic restore latest --target /srv       # from BACKUP, not live box
   (secrets from password manager/envelope: /etc/qmember/secrets.env is NOT in backups)
3. Caddy with restored cert from var/caddy (lego stays off — else it races production)
4. qmember verify      -> every file re-hashed vs sidecar; 0 mismatches, 0 dangling rows;
                         REMOVED MEMORIES STILL REMOVED (link state came from sidecars) [test]
   qmember regenerate  -> gap-fill only (derived/ was IN the backup); ALSO time a full
                         --force regenerate once a year and publish it as the honest
                         worst-case RTO in DRILL-LOG.md
5. Phone on the tailnet, split-DNS override of the real domain -> scratch box:
   SCAN A PHYSICALLY PRINTED QR FROM A REAL ALBUM. It must play and seek.
6. Once a year: PULL ONE MIRROR DISK on the scratch restore and boot degraded
   (docs/ops/DISK-FAILURE.md); test the LUKS recovery passphrase from the envelope
7. Panic-restore one single memory from the OFFSITE repo; record wall-clock
8. Append verdict + findings to docs/ops/DRILL-LOG.md; qmember ritual done drill
   /healthz exposes last_verified_restore_age_days; alert > 400
```

Plus nightly: metadata-only restore (latest.db + sidecars) from the **offsite** repo to a
scratch directory on the home box — proves credentials, password and repo readability, the
three most common ways a backup is secretly worthless.

## (e) Hardware migration

The flow the whole design exists to make boring. Target: <10 minutes of downtime, zero
printed-code impact — **a number the drill measures** (bootstrap + restore is rehearsed
annually), not a guess. Full runbook: `docs/ops/MIGRATION.md` (copied into
`ARCHIVE-README.txt`).

```
T-24h  1. Lower DNS TTL to 60s; wait out old TTL
       2. New box: OS, LUKS+TPM enroll, btrfs raid1, tailscale join (key expiry OFF),
          then config/host/bootstrap.sh (qmember user uid 2000, subvolume, units, timers)
          — every host-side file the box needs is in config/host/ or installed by it
       3. Recreate /etc/qmember/secrets.env from the password manager (it never travels
          in the data root)
       4. Pre-seed while old box serves:  rsync -aHAX /srv/qmember/ newbox:/srv/qmember/
          (media is write-once -> converges fast; repeat freely)
T-0    5. old: stop service; VACUUM INTO var/snapshots/latest.db
       6. final rsync -aHAX --delete-after   (delete only on this final pass, live->new
          box only — NEVER toward a backup leg)
       7. new: start via systemd (binary already in var/releases/)
       8. qmember verify && qmember regenerate (gap-fill)
       9. router: forward 80/443 to new box; DNS A record -> current WAN IP; DDNS
          updater travelled in config/, its token recreated in step 3. lego DNS-01
          renewal is router-independent by design (ADR 0009)
      10. VERIFY FROM OUTSIDE THE LAN (phone on mobile data):
          scan a printed QR -> plays; range seek works;
          /admin and /healthz NOT reachable publicly (the hosted negative monitor
          re-verifies this continuously); /admin reachable via tailnet
      11. repoint hosted monitor + Healthchecks sources; run one full backup cycle
      12. raise TTL
T+30d 13. old box stays powered off but intact 30 days (free extra copy during the
          exact window mistakes surface), then: wipe = cryptsetup luksErase (disks
          were LUKS — ADR 0019; same procedure for any RMA'd/failed mirror disk)
```

Secrets that do **not** travel in the data dir (Tailscale node key, restic credentials,
registrar/DDNS token, `/etc/qmember/secrets.env` as a whole) are named in the runbook with
their source (password manager / sealed envelope) — "restored but nothing can authenticate"
is the classic half-migration.

Printed QR codes notice nothing: the domain and slugs are unchanged, and the slug→file mapping
is in the sidecars, on the disk that just moved.

## (f) Software update / release

**Release (GitHub Actions, on tag):**

```
1. CI: unit + integration tests, incl. non-negotiables:
   - golden QR test: generate SVG/PNG -> decode -> assert URL routes through real mux
     (fixtures on example.invalid; the real domain is runtime config, no compiled default)
   - GET /M/<UPPERCASE-SLUG> resolves
   - link-state x route matrix: {active,removed} x {page,media,original,poster} +
     group page + member listing (revocation stops BYTES, not just HTML)
   - qmember reindex rebuilds the DB from sidecars alone, PRESERVING link state
   - ingest crash-ordering test (no sidecar-without-durable-media)
   - ffprobe type-whitelist rejection test
   - migrate every released schema-fixture DB to head, incl. the oldest->head chain
   - transcode tests against the CI-pinned ffmpeg (software x264 = canonical path)
   - ARCHIVE-README.txt exists and names the current layout + sidecar schema version
   - APK dependency allowlist (no telemetry/crash SDKs — ADR 0013)
2. govulncheck + gitleaks (secret scanning + push protection are required checks)
3. Artifacts: raw linux/amd64+arm64 binaries + SHA256SUMS + APK + mapping.txt
   (no container images — ADR 0010)
4. Release ritual on the server: copy binaries + APK -> /srv/qmember/var/releases/
   (restore needs zero internet; keep last two)
```

**Update (manual, deliberate, ~monthly; never automatic — an unattended schema migration on
an irreplaceable archive is indefensible):**

```
update.sh:
  1. ping HC /start
  2. pre-flight: VACUUM INTO var/snapshots/pre-<ver>.db (retain 3, delete older);
     btrfs snapshot; restic backup --tag pre-upgrade
  3. apply: install new binary from var/releases/, restart
     -> embedded migrations run at startup: PRAGMA user_version, one transaction
        each, forward-only, expand/contract across two releases; refuse to serve
        if any migration fails
  4. verify, not "it started":
     /healthz .schema_ok and .db_ok (admin listener); canary slug 200 via the
     public URL; range request works
  5. ping HC success  (rollback = old binary + pre-<ver>.db; the exact command is
     written into the release notes of every migration-bearing release)
Android: Obtainium notices the GitHub Release; server /api/v1/health publishes API
version; app displays both versions for future debugging.
Host OS: unattended-upgrades security-pocket only + reboot window (safe: in-tree
btrfs, no DKMS — ADR 0018); distro LTS dist-upgrade every ~2 years, drilled on the
scratch box first; os_support_ends_days alerts <180 (ADR 0017); Go toolchain bump +
rebuild annually.
```
