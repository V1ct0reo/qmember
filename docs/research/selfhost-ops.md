# Research: Self-Hosting Operations

**Track:** self-hosting operations (deployment, migration, backup, network exposure, hardening, monitoring)
**Date:** 2026-08-18
**Status:** research input for ADRs. Opinionated by design.

Companion documents: `existing-solutions.md` (build-vs-buy), `backend-stack.md` (server stack).
This document does not relitigate those. It assumes the stack they settled on: a single static
Go binary, SQLite as a *rebuildable index*, media as plain files with JSON sidecars under one
root, Caddy in front, unauthenticated capability URLs for viewers.

Where this document disagrees with `backend-stack.md`, it says so explicitly (§2.1). Where it
extends it, it does not repeat it.

---

## 0. Thesis: the unit of portability is the data directory, not the container

Every decision below follows from one sentence: **the system is `/srv/qmember/` plus a domain
name.** Everything else — systemd unit, Compose file, container image, Caddy config, backup
cron — is a swappable 10–30 line wrapper that a competent stranger could rewrite from scratch
in an afternoon.

That is the property worth defending. It is what turns "move to a new box" into a 30-minute
chore instead of a project, and it is why the Docker-or-not question, which dominates most
self-hosting writeups, is deliberately *not* load-bearing here.

Four operating rules, used to justify everything that follows:

1. **An untested fallback is a rumour.** Applies to restores, to migrations, and to "we could
   also run it without Docker".
2. **Silence is the enemy.** Backups, TLS renewal, DNS drift and bit rot all fail quietly.
   Every mechanism needs a positive heartbeat, and the heartbeat must not live on the machine
   being monitored.
3. **Minimise things that must be kept alive.** Each daemon in the path is a 20-year
   maintenance obligation. This rule kills most "hardening" shopping lists.
4. **Assume the host is compromised once.** Design the offsite copy so that root on the home
   server cannot destroy the archive.

---

## 1. Decision summary

| # | Question | Recommendation | Primary reason |
|---|---|---|---|
| 1 | Runtime wrapper | **systemd + static binary primary; Compose CI-built and drill-tested as an equal alternative** | The primary path must be the exercised path; Compose earns its place by pinning ffmpeg |
| 2 | Image publishing | **GitHub Actions → GHCR**, multi-arch amd64+arm64, **digest-pinned** in Compose | Free, no extra registry to keep alive, reproducible pulls |
| 3 | Registry dependency | **`docker save` the released image into the backup set** | Restore must work with zero internet and zero registry |
| 4 | Update strategy | **Manual, deliberate `update.sh`. Diun for notification only. No auto-pull.** | Watchtower archived 2025-12-17; unattended schema migration on an irreplaceable archive is indefensible |
| 5 | Schema upgrades | **Forward-only, additive, one transaction, `PRAGMA user_version`; automatic pre-migration `VACUUM INTO` snapshot; expand/contract across two releases** | One-command rollback; SQLite's weak `ALTER` makes destructive migrations expensive |
| 6 | Backup tool | **restic** for the working backups | Single static binary, native object-storage backends, `check --read-data` actually verifies |
| 7 | Backup format hedge | **Plus one dumb `rsync`/`rclone` plain-file mirror on rotated external disk** | A 2046 restorer must not need restic (or any software) to read the archive |
| 8 | Consistency | **Back up from a read-only ZFS/btrfs snapshot** of the whole root | Gives DB + media + sidecars at one instant; the only correct answer |
| 9 | Offsite target | **Hetzner Storage Box** (flat price, unlimited traffic) with a **restricted, delete-less credential** | Restore drills are egress-heavy; compromise resistance matters more than price |
| 10 | Verification | **`restic check` weekly · `--read-data-subset=n/12` monthly · full restore drill 2×/year · `qmember verify` hash scrub monthly** | Full `--read-data` on a media-dominated repo is a bill, not a habit |
| 11 | Public exposure | **Own a short `.com`/`.net`/`.org`. Direct port-forward 80/443 to Caddy at home.** | The domain is the only 20-year invariant; the QR codes encode it |
| 12 | Admin/upload plane | **Tailscale-only, on a separate listener bound to the tailnet interface** | Removes the entire authenticated attack surface for the price of one app on the phone |
| 13 | Viewer plane | **Must be public HTTPS. Not VPN.** | A relative scanning paper in 2046 will not install a VPN. This is the brief |
| 14 | CGNAT fallback | **Small VPS + WireGuard + TCP passthrough with `proxy_protocol`** | Cloudflare Tunnel's terms explicitly disclaim this workload; Tailscale Funnel throttles and can't carry your domain |
| 15 | DNS | **Registrar with an API, 60 s TTL, DDNS updater, off-box "DNS matches reality" monitor** | A residential IP change must not mean a day of dead QR codes |
| 16 | Reverse proxy | **Caddy** | Automatic ACME with renewal removes the single most common self-hosted outage category |
| 17 | Hardening | **Tiny surface, Caddy body limits, in-app rate limit on slug misses, unattended-upgrades, `govulncheck`/Trivy in CI.** No fail2ban, no CrowdSec. | With no public login form there is nothing to brute-force; both tools violate rule 3 |
| 18 | Monitoring | **Uptime Kuma 2.5.x on the off-box VPS + hosted Healthchecks.io dead-man switches on every scheduled job** | A monitor on the monitored host reports nothing when the host dies |
| 19 | Observability stack | **None.** journald + a machine-readable `/healthz`. | Prometheus/Grafana/Loki for one binary on one host is a liability, not insight |
| 20 | Total recurring cost | **≈ €10/month** (VPS ~€4 + Storage Box ~€3.2 + domain ~€1) | Cheap enough that the answer to most trade-offs is "buy the reliability" |

---

## 2. Deployment

### 2.1 Two wrappers, one system — and the disagreement with `backend-stack.md` §9

`backend-stack.md` §9 puts **systemd + static binary** first and treats a container image as "a
documented option, not the only path". I agree with that ordering, and the reason is rule 1
rather than any dislike of containers: **if Compose is the daily path, the bare-metal path is
never exercised, and an unexercised path is a rumour.** That is the same argument the sibling
document uses against untested restores; it applies here unchanged.

But the pro-Compose argument is stronger than §9 credits, and it is not about convenience:

- **ffmpeg version pinning is a correctness property, not a packaging preference.** Transcode
  behaviour, default encoder flags and container muxing details do change between ffmpeg
  releases. A distro upgrade that swaps ffmpeg 7 for ffmpeg 9 underneath the service can
  silently change what the web copies look like. In a container, ffmpeg's version is part of an
  immutable, digest-addressed artifact that CI has actually run the transcode tests against.
- **One declarative unit.** App + Caddy + backup runner + their restart policies and mounts in
  a single reviewable file that lives in git next to the code, versus six imperative install
  steps in a README.
- **One dependency instead of several.** `apt install docker` + `docker compose up -d` replaces
  "install ffmpeg, create a user, install the binary, install the unit, install Caddy, write a
  Caddyfile".

One §9 claim should be corrected: containers do **not** interfere with HTTP range requests.
Byte-range handling is decided by the application and the reverse proxy's buffering settings,
not by the container runtime. That sentence should not carry weight in the ADR.

**Recommendation — ship both, with a hard constraint that keeps them equivalent:**

> The container image must be a *thin* wrapper: the same static binary, the same config file
> path, the same data root, no entrypoint shell logic, no env-only configuration, no
> functionality that exists only inside the image.

If that constraint holds, the two wrappers stay interchangeable forever and the choice never
becomes a trap. Concretely:

| | systemd + binary | Docker Compose |
|---|---|---|
| Dependencies to keep patched | Go binary, ffmpeg (distro), Caddy | Docker engine, image (app+ffmpeg), Caddy image |
| ffmpeg version | drifts with the distro | pinned by digest, CI-tested |
| Migration to new box | copy dir, install 3 packages, start | copy dir + compose file, `up -d` |
| Restore with no internet | works (binary is in the backup) | works **only if** the image tarball is in the backup |
| Failure mode in 2034 | binary may not run on a much newer kernel/libc (mitigated: static) | image format/runtime may have moved on; Compose schema churn |
| Logs | `journalctl -u qmember` | `docker compose logs` (→ journald driver) |

Both paths must appear in the migration drill (§4.2) at least once each. Send the *ordering*
to an ADR; the parent architecture track owns that call.

### 2.2 Data layout is the contract

Whichever wrapper is used, the same rule applies: **bind-mount one host directory; never use a
Docker named volume for the archive.**

Named volumes live in `/var/lib/docker/volumes/...`, are invisible to a file manager, and turn
"copy the data" into "figure out Docker's storage layout". That directly attacks the thesis in
§0. Bind-mount `/srv/qmember` and the container becomes irrelevant to the durability story.

```yaml
# compose.yaml — illustrative, not final
services:
  app:
    image: ghcr.io/<owner>/qmember@sha256:<digest>   # digest-pinned, not :latest
    user: "2000:2000"                                # matches owner of /srv/qmember
    read_only: true                                  # app writes only under the bind mount
    tmpfs: [/tmp]
    volumes:
      - /srv/qmember:/srv/qmember
    environment:
      QMEMBER_CONFIG: /srv/qmember/config/config.toml  # config in a file, not 12 env vars
    restart: unless-stopped
    healthcheck:
      test: ["CMD", "/usr/local/bin/qmember", "healthcheck"]
      interval: 60s
  caddy:
    image: caddy@sha256:<digest>
    ports: ["80:80", "443:443"]                      # public plane only
    volumes:
      - /srv/qmember/config/Caddyfile:/etc/caddy/Caddyfile:ro
      - /srv/qmember/var/caddy:/data                 # ACME certs land inside the backed-up root
    restart: unless-stopped
```

Three details that matter more than they look:

- **Digest pinning, not `:latest`.** With `:latest`, "restart the container" and "upgrade the
  application" become the same action, and an unplanned host reboot can silently apply a schema
  migration. Pin the digest; upgrading is then an explicit edit to a file in git.
- **Fixed UID.** Bind mounts carry host ownership. Pick a UID once (e.g. 2000), record it in
  the runbook, and the same `/srv/qmember` tree works on the new box without a recursive
  `chown` over a hundred thousand files.
- **Caddy's `/data` inside the backed-up root.** ACME account keys and certificates are cheap
  to re-issue, but keeping them in the archive removes one moving part from a migration and
  avoids bumping into Let's Encrypt duplicate-certificate limits during repeated drills.

### 2.3 Image build and publishing (GitHub Actions → GHCR)

- **Multi-stage build.** Stage 1 `golang:1.26` → `CGO_ENABLED=0 go build`. Stage 2 the runtime.
  Because ffmpeg is required, `scratch`/`distroless` is not available in practice: use
  `alpine:3.x` + `ffmpeg` (~100–150 MB) or a Debian slim base. Do not build ffmpeg from source;
  that is a maintenance obligation with no payoff at this scale.
- **Platforms `linux/amd64,linux/arm64`.** Cheap to add now (`docker/setup-qemu-action` +
  `setup-buildx-action` + `build-push-action` with `platforms:`), and it is what lets the
  "modest hardware" later become an ARM SBC without a project. Cross-compile the Go binary per
  platform rather than emulating the compiler under QEMU — QEMU-emulated `go build` is
  extremely slow.
- **Provenance + SBOM attestations.** `provenance: mode=max` and `sbom: true` on
  `build-push-action`, or GitHub's `actions/attest-build-provenance`. Cost is one line; the
  benefit is that in five years you can prove which commit produced the running image. Known
  cosmetic wart: GHCR's package UI shows extra `unknown/unknown` entries when attestations are
  attached — harmless, and not a reason to disable them.
- **Tag strategy:** `vX.Y.Z` plus the immutable digest. Also publish `latest` for humans, but
  never reference it from the Compose file.
- **Make the GHCR package public** even if the source repo stays private. A restore should not
  require finding a PAT. If the repo is private and the package must be too, then §2.4's
  offline image tarball stops being belt-and-braces and becomes mandatory.
- **The release job should attach the raw static binaries** (`linux/amd64`, `linux/arm64`) and a
  `SHA256SUMS` file to the GitHub Release, not just push images. That is what keeps the
  systemd path real (rule 1) and what the offline restore uses.

### 2.4 The registry is not a durability boundary

GHCR is free, convenient and outside your control. Ratelimits change, accounts get suspended,
organisations get renamed, and in 2046 it may not exist. Two mitigations, both cheap:

```bash
# part of the release ritual, output goes into the backup set
docker save ghcr.io/<owner>/qmember@sha256:<digest> | zstd -19 \
  > /srv/qmember/var/releases/qmember-v1.4.2-image.tar.zst
cp ./qmember-linux-amd64 ./qmember-linux-arm64 /srv/qmember/var/releases/
```

Keep the last two releases' artifacts under the backed-up root. Restore then needs *nothing*
from the internet: `docker load` the tarball, or run the binary directly. This is the single
most-skipped step in GHCR-based self-hosting setups and it costs ~150 MB.

### 2.5 What not to deploy

Explicitly out, by rule 3 — each of these is a 20-year obligation bought for a benefit this
project does not have:

- **Postgres / MariaDB / Redis** — SQLite is the design (see sibling doc); adding a DB daemon
  re-introduces `pg_upgrade` events and the "database wouldn't start after the update" class of
  outage.
- **MinIO or any object store on the host** — community edition archived April 2026; and the
  filesystem *is* the interface here.
- **Portainer / Dockge / any container UI** — a privileged web app with a login form, exposed
  or not, protecting nothing. `docker compose` from an SSH session is the interface.
- **k3s / Kubernetes / Nomad** — one host, one service.
- **Authelia / authentik / Keycloak** — the sibling doc already settled auth; an IdP in front of
  a two-plane app is a component that must outlive the archive to keep it readable.
- **Prometheus + Grafana + Loki** — see §8.

---

## 3. Updates for a single instance

### 3.1 Auto-update is the wrong default here, and the tool is dead anyway

**Watchtower was archived on 2025-12-17** and its README now states the project is no longer
maintained. That settles the practical question, but the principled answer would be the same
with a healthy Watchtower:

An update to this application can run a **database schema migration**. Auto-pull means a
migration executes unattended, at an arbitrary hour, with no operator watching, possibly while
an upload is in flight, on the machine that holds irreplaceable media. The upside is "I don't
have to type `docker compose pull` once a month". That trade is indefensible for an archive.

**Recommendation: notification, not automation.**

- **Diun** (Docker Image Update Notifier) is the actively maintained successor in spirit: it
  watches image tags and *notifies* (Telegram, email, ntfy, ~20 channels) without pulling.
  Podman's `auto-update` + systemd timers is the equivalent if the host uses Podman Quadlet.
- Simpler and even less to keep alive: **GitHub Release notifications** (watch your own repo →
  releases only). You are the author of the only image that matters; you already know when a
  release exists. Diun's real value is catching *base image* and Caddy updates.
- Cadence: one deliberate update session per month, plus out-of-band for anything with a
  security advisory. Bump the Go toolchain and rebuild at least annually (sibling doc §2).

### 3.2 The update ritual

Ship this as `update.sh` in the repo *and* as a documented sequence, because a script that
isn't in the backup can't help you:

```bash
set -euo pipefail
curl -fsS "$HC_URL/update/start"                       # dead-man switch: started

# 1. pre-flight: a restorable point, independent of the update mechanism
sqlite3 /srv/qmember/db/qmember.db "VACUUM INTO '/srv/qmember/var/snapshots/pre-$VER.db'"
btrfs subvolume snapshot -r /srv/qmember /srv/.snap/current      # stable path; see §5.3
restic backup --tag pre-upgrade --exclude derived/ /srv/.snap/current

# 2. apply
sed -i "s|qmember@sha256:.*|qmember@sha256:$NEW_DIGEST|" /srv/qmember/compose.yaml
docker compose up -d                                   # migrations run at startup, in a txn

# 3. verify — not "it started", but "it works"
sleep 5
curl -fsS http://127.0.0.1:8080/healthz | jq -e '.schema_ok and .db_ok'   # direct, no TLS/SNI
curl -fsSI "https://$DOMAIN/m/$CANARY_SLUG" | grep -q '200 OK'
curl -fsS --range 0-1023 "https://$DOMAIN/media/$CANARY" -o /dev/null   # ranges still work

curl -fsS "$HC_URL/update"                             # dead-man switch: succeeded
```

Rollback is then: put the old digest back, `docker compose up -d`, and if the migration was
destructive, restore `pre-$VER.db`. **Write the rollback command into the release notes of
every release that contains a migration.** You will need it at a bad moment.

### 3.3 Migration-safe schema upgrades

Rules for the backend track to implement:

1. **`PRAGMA user_version` as the schema counter.** No migration table, no external tool. One
   integer, embedded migrations, applied in order at startup.
2. **One transaction per migration**, and refuse to serve traffic if any migration fails.
   SQLite gives you transactional DDL — use it. A half-applied schema is the worst outcome.
3. **Forward-only. No down-migrations.** Down-migrations are code that is written once, tested
   never, and run in an emergency. The pre-migration snapshot is the rollback.
4. **Expand/contract over two releases.** Release *N* adds the new column/table and writes
   both; release *N+1* (after the owner has run *N* successfully for a while) drops the old
   one. This means a rollback from *N* is always safe without data loss — which matters
   disproportionately when there is exactly one instance and one operator.
5. **CI must migrate real fixtures.** Keep a small DB fixture per released schema version in
   the repo, and have CI restore each one and migrate it to head. This is the test that catches
   "worked on an empty database". Also test the *long* chain (oldest fixture → head): a
   single-instance system that skipped four releases is a normal case here, not an edge case.
6. **Never assume the DB is authoritative.** The design already says SQLite is a rebuildable
   index over sidecars. That makes `qmember reindex` the ultimate escape hatch from any schema
   disaster, and it is a safety net almost no self-hosted app has. It must therefore be
   *tested in CI on every commit*, not just documented.
7. **Migrations must not touch media files.** If a release changes the on-disk layout, that is a
   separate, resumable, idempotent `qmember migrate-layout` subcommand the operator runs
   explicitly — never something that starts automatically and gets interrupted by a restart.

### 3.4 Host OS updates

- `unattended-upgrades` restricted to the security pocket, plus a scheduled reboot window
  (kernel and libc updates are the reason). Unattended *security* patching is exactly the
  opposite trade-off from unattended *application* updates: the payload is narrow, the vendor
  tested it, and the failure mode of skipping it is worse.
- Pin the distro to an LTS release and plan one deliberate dist-upgrade every ~2 years, in a
  drill-then-do order (§4.2). The static binary makes this nearly free; ffmpeg is the only real
  dependency, which is the pro-container argument in §2.1 again.

---

## 4. Hardware migration runbook

### 4.1 The runbook

This is the procedure the entire architecture exists to enable. It should live in
`docs/ops/MIGRATION.md`, be copied into `ARCHIVE-README.txt` inside the data root, and be
runnable by someone who has never seen the codebase.

**T-24h — preparation (do not skip; this is the difference between 5 minutes and 24 hours of
dead QR codes):**

```
1. Lower DNS TTL on the A/AAAA record to 60s. Wait for the old TTL to expire.
2. New box: install OS, docker (or ffmpeg+caddy), tailscale; join the tailnet.
3. New box: create the qmember user with the SAME UID as the old box (e.g. 2000).
4. New box: create the filesystem (ZFS/btrfs mirror if possible) and mount at /srv.
5. Pre-seed the bulk data while the old box is still live and serving:
     rsync -aHAX --info=progress2 /srv/qmember/ newbox:/srv/qmember/
   (Repeat as often as you like. Media files are write-once, so this converges fast.)
```

**T-0 — cutover (target: under 10 minutes of downtime):**

```
 6. Old box: docker compose down     (or: systemctl stop qmember)
 7. Old box: sqlite3 db/qmember.db "VACUUM INTO 'var/snapshots/final.db'"
 8. Final delta sync (now nothing is writing):
      rsync -aHAX --delete-after /srv/qmember/ newbox:/srv/qmember/
 9. New box: docker compose up -d    (or: install binary + unit + Caddyfile, start)
10. New box: qmember verify           # re-hash every file against its sidecar
11. New box: qmember regenerate       # rebuild derived/ if it was excluded
12. Router: forward 80/443 to the new box's LAN IP. Reserve its DHCP lease / set static.
13. DNS: point the A record at the current WAN IP; reconfigure the DDNS updater on the new box.
14. Verify from OUTSIDE the LAN (phone on mobile data, not wifi):
      - scan a printed QR from the album -> memory plays
      - a range request seeks correctly mid-clip
      - /admin is NOT reachable from the internet
      - /admin IS reachable over Tailscale
15. Repoint monitoring: Uptime Kuma target, Healthchecks.io ping sources.
16. Backups: run one full backup cycle on the new box and confirm restic sees the same
    repo (copy ~/.cache/restic or accept one slow first run). Confirm the dead-man switch fires.
17. Raise DNS TTL back to 300-3600s.
```

**T+30 days — decommission:**

```
18. Keep the old box powered off but INTACT for 30 days. Do not wipe, do not reuse the disks.
    It is a free extra copy during the exact window when a mistake would surface.
19. After 30 days and one successful restore drill on the new box: wipe.
```

Two things that are easy to forget and expensive to forget:

- **`rsync -aHAX`, and `--delete-after` only on the final pass.** Hard links and xattrs matter
  if the layout ever uses them; `--delete` on an interrupted intermediate pass is a foot-gun.
- **The Tailscale node key and the restic credentials are not in the data directory.** They are
  in config files with 0600 permissions and in a password manager. The runbook must name where
  each secret comes from, because "the tarball restored but nothing can authenticate" is the
  classic half-migration.

### 4.2 Testing the runbook — the drill that validates the actual promise

The brief's promise is not "the bytes are somewhere". It is "**a relative scans a printed QR
code and the memory plays**". So the drill must test that sentence, not a checksum.

**Drill procedure, twice a year (calendar entry + a Healthchecks.io check with a 6-month
period, so forgetting it pages you):**

1. **Restore from the backup, not from the live box.** Provision a scratch target — a spare
   mini-PC, an old laptop, or a VM on the desktop. `restic restore latest --target /srv`. This
   deliberately tests the backup and the migration runbook in one pass; rsyncing from the live
   box would test only half.
2. **Bring the service up** with the *other* wrapper from the one in production (Compose if you
   run systemd, systemd if you run Compose). Alternating drills is what keeps the fallback real.
3. **`qmember verify`** — every file re-hashed against its sidecar. Zero mismatches, zero
   dangling DB rows, and the file count matches the count recorded in the last backup log.
4. **Point a phone at the restored instance and scan a physically printed QR code from a real
   album.** Not `curl`. The camera path exercises the printed contrast/size, the encoded string,
   the redirect, TLS, the player and range seeking — the whole promise. Practical way to do it
   without touching production DNS: put the scratch box on the tailnet and use a Tailscale
   split-DNS override so the phone resolves the real domain to the restored instance. Fall back
   to a hosts-file override on a laptop only if that fails; a laptop-only test is a weaker
   drill because it skips the camera.

   **Critical detail: start Caddy on the scratch box with ACME disabled** (`auto_https off`
   plus an explicit `tls <cert> <key>` pointing at the restored `var/caddy` material). Otherwise
   Caddy tries to issue a fresh certificate for the real domain, HTTP-01 validation is routed to
   *production*, issuance fails, and the phone shows a certificate error — a drill "failure"
   that tells you nothing about the restore and wastes the afternoon. This is exactly why §2.2
   keeps Caddy's `/data` inside the backed-up root: the restore already contains a valid
   certificate, so it just has to be served rather than re-earned.
5. **Restore a single file "in a panic"**: pick one memory, restore only it, from the *offsite*
   repo, and time it. Record the wall-clock number — that number is your real RTO and it is the
   one you will want at 23:00 on a bad day.
6. **Pass/fail is written down.** A drill without a recorded verdict is a rumour. Append to
   `docs/ops/DRILL-LOG.md`:

   ```
   2026-08-18  full-restore drill  target=spare NUC  wrapper=systemd
     restic restore: 214 GB in 1h48m from Hetzner Storage Box
     qmember verify: 3412/3412 OK, 0 mismatches, 0 dangling rows
     printed QR scan (Pixel 8, mobile data): PASS, seek at 00:45 PASS
     single-file panic restore: 38s
     FAIL: DDNS updater config was not in the backup (fixed: moved to /srv/qmember/config)
     VERDICT: PASS with 1 finding
   ```

   The "FAIL" line is the point of the whole exercise. Every drill should find something; if
   three consecutive drills find nothing, the drill has become theatre and needs a harder
   scenario (e.g. "the DB file is corrupt, rebuild the index from sidecars only").

7. Have the app expose `last_verified_restore_age` on `/healthz` (sibling doc §8) and alert when
   it exceeds 8 months. Automate the *nagging*, since the drill itself cannot be automated.

**Cheap continuous version, in addition:** a nightly CI-style job that restores only
`db/` + `sidecars/` from the offsite repo into a scratch dir and runs `qmember verify --metadata-only`.
It cannot prove the media restores, but it proves the repo is readable, the password works, and
the credentials haven't silently expired — which are the three most common ways a backup turns
out to be worthless.

---

## 5. Backups

`backend-stack.md` §8 already settled restic, `VACUUM INTO`, excluding `derived/`, SHA-256 at
ingest and the ZFS/btrfs recommendation. This section adds the parts that document doesn't
cover: consistency across DB and media, compromise resistance, concrete retention and
verification numbers, a format hedge, and cost.

### 5.1 Tool choice: restic, plus a format hedge

**restic** is the right primary. Current state as of mid-2026: **restic 0.19.1 (July 2026)** —
single static Go binary, zstd compression by default, native backends for SFTP, S3, B2, Azure,
GCS and anything rclone reaches. **borg's stable line is 1.4.5 (July 2026); borg 2.0 has been in
beta for years (2.0.0b21, March 2026) with no RC** and the project itself says it is beta
quality, not for production repositories. For a 20-year archive maintained by one person, a
tool whose next major version has been beta for years and whose remote model requires the same
software installed on the far end is the weaker bet. Borg would be defensible if the offsite
leg were "a Linux box at a relative's house" and nothing else; it isn't.

Kopia is the third contender and is fine, but it brings a larger surface (UI, policies) for no
benefit at this scale.

**The hedge that matters more than the tool choice:** a restic repository is *only* readable by
restic. That is an acceptable dependency for the working backups, and an unacceptable one for
the last copy of the family archive. So:

> **Keep exactly one backup leg as plain files.** `rsync -aHAX` (or `rclone sync`) of
> `media/` + `sidecars/` + the DB snapshot to an external disk formatted with a boring
> filesystem. No encryption, no container format, no software required. Store it at a
> relative's house.

That disk is what makes the archive survive *the failure of the maintainer*, not just the
failure of a disk. Someone technical-ish in 2046 can plug it in and see folders full of `.mp4`
and `.json`. The sibling doc's insistence that the archive be self-describing is only fully
realised if at least one copy is stored in a self-describing way. Put a printed copy of
`ARCHIVE-README.txt` in the disk's case.

The trade-off is honest: that copy is unencrypted and physically offsite. Mitigation is
physical (a relative you trust, not a storage locker) plus optional LUKS with the passphrase in
the sealed envelope of §5.6. If the owner judges the media sensitive enough that an unencrypted
disk at a relative's house is unacceptable, use LUKS and accept that the "no software needed"
property degrades to "one standard, documented, widely-supported command needed".

### 5.2 3-2-1, instantiated

| Copy | Where | Tool | Media | Offsite | Offline | Purpose |
|---|---|---|---|---|---|---|
| 0 (live) | `/srv/qmember` on ZFS/btrfs **mirror** | — | 2 disks | no | no | serves traffic; heals bit rot |
| 1 | external USB disk at home, **rotated** | restic | disk | no | **yes** | fast restore; immune to a host compromise while unplugged |
| 2 | Hetzner Storage Box (or B2) | restic + restricted key | cloud | **yes** | no | fire/theft/flood |
| 3 | external USB disk at a relative's | **plain rsync** | disk | **yes** | **yes** | survives losing restic, the password, or the maintainer |

That is 4 copies, 3 media classes, 2 offsite, 2 offline. It exceeds 3-2-1 and costs roughly
€3–7/month plus two disks, because media is write-once and therefore cheap to keep.

Cadence: copy 1 nightly (whenever the disk is plugged in — script it to detect the disk by UUID
and no-op otherwise, pinging its dead-man switch only when it runs), copy 2 nightly
automatically, copy 3 quarterly by hand with a physical swap.

### 5.3 Consistency between the database and the media files

This is the requirement most self-hosted setups get wrong, and it has a clean answer.

**The problem.** restic's atomicity is per-file at best: it walks the tree over minutes or
hours, reading each file at a different instant. If an upload completes mid-walk you can get a
DB that references a file the walk already passed, or a file whose sidecar wasn't written yet.
And a file still being written can be captured **torn**. SQLite is worse: copying a live DB
plus its WAL at two different instants produces a plausible-looking corrupt database — the
canonical way to lose a database while believing you have a backup.

**The correct answer: back up from a read-only filesystem snapshot.**

```bash
# btrfs — note the STABLE snapshot path, deleted and recreated each run
btrfs subvolume delete /srv/.snap/current 2>/dev/null || true
btrfs subvolume snapshot -r /srv/qmember /srv/.snap/current
restic backup --exclude derived/ --exclude var/incoming/ /srv/.snap/current
btrfs subvolume delete /srv/.snap/current
# zfs equivalent: zfs snapshot tank/qmember@current ; back up /srv/qmember/.zfs/snapshot/current
```

> **Setup-time precondition, in the same class as choosing the filesystem: `/srv/qmember` must be
> created as a btrfs *subvolume* (or its own ZFS *dataset*), not as a plain directory on a
> btrfs/ZFS filesystem.** `btrfs subvolume snapshot` refuses to snapshot an ordinary directory,
> and `zfs snapshot` operates on datasets. Getting this wrong is only discovered when the first
> backup runs, and fixing it afterwards means moving hundreds of GB. Decide and create it
> before any data lands.

**Use a stable snapshot path, not a timestamped one.** restic chooses its parent snapshot by
matching the backup *paths*; a path like `/srv/.snap/backup-2026-08-18T...` differs every night,
so restic sees no parent, rescans and re-reads the entire tree, and the nightly job turns into
an hours-long full backup. Either mount/create the snapshot at a fixed path as above, or pass
`--parent` explicitly. "The nightly backup takes eight hours" is the most common reason nightly
backups get switched off.

A snapshot is a single point in time for the *entire* tree: DB, WAL, sidecars and media are
mutually consistent by construction, and nothing can change under the backup while it runs.
SQLite recovers cleanly from a snapshotted DB+WAL pair exactly as it would from a power cut —
which is a case it is explicitly engineered for. This upgrades the sibling doc's ZFS/btrfs
recommendation from "detects bit rot" to "**is also the only correct backup consistency
mechanism**", which is a stronger argument for making that filesystem decision before any data
lands.

Belt and braces: still run `VACUUM INTO` before snapshotting, so the archive also contains a
plain, unambiguously clean `.db` file that needs no WAL recovery. It costs seconds and it means
a restorer never has to reason about SQLite recovery semantics.

**If the box cannot do snapshots** (ext4 without LVM), then order matters:

1. `VACUUM INTO var/snapshots/qmember-$(date -I).db` first.
2. Back up `media/` and `sidecars/` next.
3. Back up `db/` and the snapshot **last**.

Rationale: with the DB captured last, a file that arrives mid-run yields a DB row whose file is
absent from the backup. That is **loud** — `qmember verify` reports it by name, hash and
timestamp, so you know precisely what one clip is missing and can re-fetch it from the phone or
the next backup. The reverse ordering yields a media file with no DB row, which is *silent*.
Neither loses data permanently, because the sidecar makes any orphan file re-indexable, but
loud beats silent every time. (The next night's backup fixes either case; the point is knowing.)

**Two constraints this puts on the application** — hand these to the backend track:

- **Ingest must be write-to-temp-then-`rename(2)`** within the same filesystem. POSIX `rename`
  is atomic, so a backup either sees the complete file or no file — never a torn one. Uploads
  in progress must live in a `var/incoming/` directory that is *excluded* from backup.
- **Write the sidecar *after* the media file is renamed into place.** Then "sidecar exists"
  implies "media file is complete", and the sidecar becomes a reliable manifest for
  verification and reindex.

### 5.4 Compromise resistance: root on the home box must not be able to erase the archive

This is the biggest gap in the sibling document's backup section. If the host is compromised —
or if you fat-finger a script — the credentials sitting on that host can reach the offsite
repository, and `restic forget --prune` or a bucket delete removes the offsite copy in minutes.
Encrypted-and-offsite is not the same as safe.

**Recommendation: two credentials, two roles.**

1. **On the host:** an application key / SFTP account that can *write and read but not delete*.
   On B2: `b2 key create --bucket <bucket> qmember-host listBuckets,listFiles,readFiles,writeFiles`
   (note the absence of `deleteFiles`). On a restic `rest-server` target: `--append-only`.
   Hetzner Storage Boxes support sub-accounts with restricted permissions; use one.
2. **Off the host:** a privileged credential kept in the password manager only, used manually
   from a *different* machine during quarterly maintenance to run `restic forget --prune`.

The consequence is deliberate and must be written into the runbook: **the nightly job cannot
prune.** The repository grows until a human prunes it. For write-once media at this scale that
is a non-issue (a few GB/year of churn), and it converts "an attacker or a bug can destroy the
offsite copy" into "an attacker can make the offsite copy bigger".

**On object lock / immutability:** B2 and S3 Object Lock look like the ideal answer, but as of
restic 0.18/0.19 restic is not lock-free — it creates and deletes lock objects in the
repository — so naive bucket-wide immutability breaks normal operation. Treat object lock as
"revisit when restic ships the lock-free rework (targeted around 0.20)", not as today's
mechanism. **Today's cheapest immutability is the unplugged USB disk in §5.2**, and that is not
a consolation prize: an air-gapped copy defeats every remote attacker unconditionally.

### 5.5 Retention and verification, with numbers

Retention (media is write-once, so long retention is nearly free, and its real purpose is
outliving *slow* corruption discovered late):

```
# QUARTERLY, run from a DIFFERENT machine with the privileged credential (see §5.4).
# This must NOT be in the nightly job: the host's delete-less credential cannot prune,
# and wiring it into cron produces a job that fails every night.
restic forget --keep-daily 14 --keep-weekly 8 --keep-monthly 24 --keep-yearly 10 --prune
```

Verification schedule:

| What | Cadence | Command | Cost |
|---|---|---|---|
| Repo structure + metadata | weekly | `restic check` | seconds–minutes, no data download |
| Actual data, 1/12th of the repo | monthly, rotating | `restic check --read-data-subset=$((month))/12` | full coverage over a year, 1/12th of the egress |
| Media hashes on the live tree | monthly | `qmember verify` (re-hash vs sidecar) | catches bit rot before backups age out the good copy |
| ZFS/btrfs scrub | monthly | `zpool scrub` / `btrfs scrub start` | detects *and heals* on a mirror |
| Full restore drill | 2×/year | §4.2 | half a day, twice a year |
| Metadata-only restore drill | nightly | restore `db/`+`sidecars/` to scratch | minutes; proves credentials + password still work |

`--read-data-subset=n/12` is the key practical trick: a full `--read-data` on a 200 GB+
media-dominated repo means downloading the whole repo every time, which people do once and then
never again. One twelfth a month is a habit that survives, and it covers everything annually.

### 5.6 The password is the single point of total failure

restic encrypts client-side. Lose the password and every restic copy is landfill. This risk is
larger than any hardware risk in the project and it is not a technical problem:

- Password manager entry (with the repo URL and the credential names).
- **Printed on paper, in a sealed envelope, in a physically different building** — with the
  repository URL and the exact restore command, not just the secret.
- Known to one other trusted person, or in a document their executor would find.
- The plain-file disk of §5.2 exists precisely so this failure mode is not fatal.

Add a line to the annual calendar: *"confirm the envelope still exists and the password in it
still works."* An untested password is a rumour too.

### 5.7 Cost, concretely

Assume 200 GB of originals growing ~30 GB/year; `derived/` excluded from backup.

- **Hetzner Storage Box BX11**: 1 TB, **€3.20/month + VAT, unlimited traffic**, speaks SFTP,
  rsync, restic and borg. Flat price and unlimited traffic mean restore drills never generate a
  bill or a decision — which is the whole point, because a backup you hesitate to test is not
  tested. **This is the recommendation.**
- **Backblaze B2**: ~$6/TB/month with free egress up to 3× monthly storage (≈$1.20/month at
  200 GB). Cheaper at this size and a genuine S3 API. The 3× egress allowance comfortably
  covers two full-restore drills a year, so this is a fine choice too — pick it if you'd rather
  have S3 semantics and Object Lock available for later.
- **Both** is also reasonable at these prices and is the cheapest way to remove "my provider
  disappeared" from the risk list. If budget allows, do it: two restic repos, same command
  twice.

Avoid consumer sync services (Dropbox/Drive/OneDrive) as a restic target: rclone can reach
them, but their consistency and rate-limit behaviour makes verification unreliable, and
"unreliable verification" defeats the purpose.

---

## 6. Network exposure & routing

### 6.1 The domain is the anchor; everything else is replaceable

The printed QR code encodes a URL. That string is immutable and unreprintable, so the domain
is the highest-risk 20-year dependency in the project — higher than any disk, host or code
choice. Recommendations:

- **A short `.com`, `.net` or `.org`.** Verisign (.com/.net) and PIR (.org) operate under
  long-term registry contracts with ICANN. Avoid: ccTLDs tied to a country's continued
  existence or residency rules (`.io` has already had a scare about the Chagos handover), and
  novelty gTLDs whose registries are small businesses. This is an unglamorous but genuinely
  load-bearing choice.
- **Register for the maximum term (10 years) and enable auto-renew.** Renewal notices to an
  email address that is *not* hosted on this domain and not on the home server. Plus a calendar
  reminder, plus a second contact person. Domain loss is the only failure mode in this project
  that no backup can fix.
- **Registrar with a DNS API** (Cloudflare DNS, deSEC, Hetzner DNS, Porkbun, Gandi) — needed
  for the DDNS updater in §6.5 and for ACME DNS-01 if the admin plane ever needs a certificate.
  Using Cloudflare purely as a *DNS registrar/authoritative DNS* is fine and free; that is
  distinct from proxying traffic through them (§6.4).
- **Keep the URL path shape stable, not just the host.** `/m/<SLUG>` must resolve forever, so
  the router must treat old shapes as permanent redirects, never 404s. A `redirects.json` in the
  data root (self-describing, editable without code) is a good place to record any historical
  shape.

### 6.2 Hybrid exposure is the right answer, and it should be enforced by binding, not routing

The brief's two planes have opposite requirements:

- **Viewer plane** (`/m/<slug>`, media bytes, static assets): must be reachable by a relative
  in 2046 with a phone camera and nothing else. **Public HTTPS is mandatory.** Any
  VPN-for-viewers design fails the brief's core use case — say this plainly and move on.
- **Admin + upload plane** (`/admin`, device pairing, upload API, metrics): used by exactly one
  person with one phone and one laptop. There is no reason for it to be reachable from the
  internet.

**Recommendation: the application listens on two sockets.**

```toml
public_addr = "127.0.0.1:8080"        # Caddy proxies this; GET-only viewer plane
admin_addr  = "100.x.y.z:8081"        # bound to the Tailscale interface address only
```

Enforcing plane separation by **socket binding** rather than by path matching in the proxy is
the important detail. Path-based protection is one typo in a Caddyfile away from exposing the
admin UI; a listener bound to a tailnet address cannot be reached from the internet even if
every line of proxy config is wrong. Belt and braces: also keep the admin routes off the public
mux entirely, so the public listener has no code path to them.

Practical consequence: **uploading from the phone requires the Tailscale app.** That is one
app, one login, and it also gives the owner remote admin from anywhere for free. It is the best
security-per-inconvenience trade in the whole project. (Sibling doc §10 lists this as an owner
decision; from the ops side the recommendation is unambiguous.)

### 6.3 Reverse proxy: Caddy

- **vs nginx:** nginx means certbot, a renewal cron, and a reload hook. Expired-certificate
  outages are the single most common self-hosted failure, and they'd break every QR code at
  once. Caddy makes that category disappear. That's the entire argument and it's sufficient.
- **vs Traefik:** Traefik's model is dynamic service discovery via container labels — excellent
  for a fleet of churning services, actively unhelpful for one long-lived service, especially
  in the systemd variant where there are no labels. It also has a history of breaking config
  changes across major versions, which is exactly the churn rule 3 forbids. Traefik is only
  the better pick if the host is destined to run a dozen containerised apps; if that happens,
  revisit.
- **vs a Caddy-based turnkey stack (Pangolin, Nginx Proxy Manager, etc.):** adds a database and
  a web UI with a login form to the public path. No.

Caddy configuration notes specific to this workload:

```caddyfile
# illustrative, not final — validate with `caddy validate --config Caddyfile`
memories.example.com {
    encode gzip zstd { match { header Content-Type text/* application/json } }  # never re-compress media
    handle /media/* {                  # `handle`, NOT `handle_path`: the app needs the prefix
        reverse_proxy 127.0.0.1:8080 {
            flush_interval -1          # stream; do not buffer media responses
            header_up X-Forwarded-For {remote_host}
        }
    }
    reverse_proxy 127.0.0.1:8080
    request_body { max_size 8GB }      # only if uploads ever traverse Caddy; ideally they don't
    header {
        Strict-Transport-Security "max-age=31536000"
        X-Content-Type-Options "nosniff"
        Referrer-Policy "no-referrer"          # keeps the capability URL out of Referer headers
        Content-Security-Policy "default-src 'self'; media-src 'self'; object-src 'none'"
        -Server
    }
    log { output file /srv/qmember/var/log/access.log { roll_size 10MB } }
}
```

`Referrer-Policy: no-referrer` is not boilerplate here: with capability URLs, a leaking
`Referer` header is a credential leak. Also send `Cache-Control` deliberately on media so
family members' phones don't re-download a 200 MB clip on every scan.

### 6.4 CGNAT and the tunnel options — check first, then decide

**Step zero:** find out whether the connection is actually behind CGNAT. Compare the router's
WAN address with `curl -4 ifconfig.co`. If the WAN address is in `100.64.0.0/10` (or they
differ), it's CGNAT and port forwarding cannot work. This single check decides the whole
section, so do it before anything else.

**Preferred, in order:**

1. **Get a real public IPv4.** Ask the ISP; many offer a public/static IP for a few euros a
   month or on request. This is the cheapest reliability purchase available and it removes an
   entire component from the architecture. Do this if it is possible at all.
2. **Direct port-forward 80/443 to Caddy** with DDNS (§6.5). Simplest, fastest, no third party
   in the media path, and TLS terminates on your own hardware.
3. **VPS + WireGuard relay** if CGNAT is unavoidable (§6.6).

**Rejected as the primary route, with reasons:**

- **Cloudflare Tunnel.** Convenient, free, solves CGNAT elegantly — and the terms explicitly
  do not want this workload. Cloudflare removed the old blanket "Section 2.8" HTML restriction
  and moved a CDN-specific restriction into the Service-Specific Terms, which reserve the right
  to *"disable or limit your access to or use of the CDN, or to limit your End Users' access to
  certain of your resources through the CDN, if you use or are suspected of using the CDN
  without such Paid Services to serve video or a disproportionate percentage of pictures, audio
  files, or other large files"*, with only *"reasonable efforts"* to notify. Tunnel traffic
  traverses that CDN. "A disproportionate percentage of ... audio files, or other large files"
  is a literal description of Qmember. Serving media from Cloudflare-hosted services (R2 /
  Stream / Images) is the compliant route, but that means the media leaves your hardware and
  contradicts the self-hosting requirement. **Verdict: acceptable as a temporary bridge while
  something better is arranged; unacceptable as the permanent path that every printed QR code
  depends on.** Do not build the archive's only route on a discretionary enforcement decision.
- **Tailscale Funnel.** Traffic is subject to non-configurable bandwidth limits that Tailscale
  itself flags as unsuitable for high-bandwidth use, it relays through their infrastructure,
  and — decisively — it serves on a `*.ts.net` hostname. A hostname you don't own cannot be the
  20-year anchor for printed URLs. Funnel is out for the viewer plane. Tailscale itself is
  strongly in for the admin plane (§6.2); these are separate products and separate verdicts.
- **ngrok / localtunnel / free relay services.** Ephemeral hostnames, no.

### 6.5 DNS and dynamic IP: making the anchor hold

- **Apex `A` record** at the registrar's authoritative DNS, **TTL 60 s**. A residential IP can
  change on any reconnect; with a 3600 s TTL that is up to an hour of dead QR codes, and with
  60 s it is a blip. The DNS query volume for a family archive is negligible, so a low TTL
  costs nothing.
- **DDNS updater** using the registrar's API: `inadyn`, `ddclient`, or — preferably — a
  15-line script in a systemd timer that compares `curl -4 ifconfig.co` with the current record
  and only calls the API on change. Fewer moving parts, and one less daemon (rule 3).
  **Put that script and its credentials inside `/srv/qmember/config/`** so they travel with the
  data directory and appear in the backup. (This is exactly the kind of thing the drill in §4.2
  catches when it's missing.)
- **Monitor DNS from off-box:** a check on the VPS that resolves the domain and compares it to
  the home box's actual current WAN IP, alerting on mismatch. The DDNS updater failing silently
  is a realistic outage that nothing else detects — the site is up, the certificate is valid,
  and the world can't reach it.
- **IPv6:** publish an `AAAA` record too if the ISP provides stable prefixes, but keep IPv4
  working. A v4-only visitor in 2030 must still be able to scan the album. Dual-stack, never
  v6-only.
- **Do not put a URL shortener or a redirector service in the QR code.** It is the most
  tempting shortcut here (shorter URL, smaller QR) and it hands the archive's addressability to
  a third party with a worse survival probability than your own domain. The sibling doc's short
  slug design already solves QR density without borrowing anyone's hostname.

### 6.6 If CGNAT wins: the VPS relay, and its three-for-one payoff

Design:

```
viewer -> VPS:443 --[WireGuard tunnel, TCP passthrough + PROXY protocol]--> home Caddy:443
```

- WireGuard initiated **from home** (outbound only, so CGNAT is irrelevant),
  `PersistentKeepalive = 25`, conservative `MTU = 1280` to avoid fragmentation.
- On the VPS, **do not terminate TLS.** Forward TCP 443 to the home Caddy and prepend the PROXY
  protocol header (HAProxy, or Caddy's `layer4` app) so the home box sees real client IPs. The
  VPS then never holds the private key and never sees plaintext media — it is a dumb pipe, which
  keeps the trust boundary at home where the brief wants it. This is the main reason to prefer
  passthrough over terminating at the VPS.
- Watch the VPS **traffic quota**, which is the real constraint: a Hetzner CX-class box includes
  ~20 TB/month, which is enormous for family video, but a leaked link plus a crawler could
  still surprise you — see the bandwidth cap in §7.
- Cost: ~€4/month.

**The payoff worth designing for:** that same tiny VPS should do three jobs.

1. The relay (only if CGNAT requires it).
2. **The off-box uptime monitor** (§8) — solving the "who watches the watcher" problem for free.
3. **An offsite restic target for `db/` + `sidecars/` only** — a few hundred MB, held on
   infrastructure that has different credentials from the media offsite. Metadata is what makes
   the media *meaningful*; having it in a third place is disproportionately valuable per byte.

One €4/month dependency doing three jobs is the right shape for a solo maintainer. And even
without CGNAT, jobs 2 and 3 alone justify the box.

---

## 7. Security hardening for the public surface

### 7.1 Enumerate the actual surface first

With the design above, the internet can reach exactly one thing: **a Go binary behind Caddy
that answers `GET` requests for unguessable 128-bit URLs.** No login form, no registration, no
password reset, no comment field, no admin path, no database port. That is a remarkably small
surface, and it makes most of the standard hardening catalogue irrelevant.

The real risks, ranked:

| Risk | Realistic? | Control |
|---|---|---|
| A capability URL leaks (forwarded email, shared screenshot, family WhatsApp) | **Most likely incident by far** | per-link bandwidth cap + hot-link alert (§7.2); optional per-link PIN; revocation with a printed-code fallback (sibling doc §6) |
| Bandwidth abuse / a clip going viral | plausible | per-link and global daily byte cap, `429` after that; alert |
| Vulnerability in Caddy or Go's TLS/HTTP stack | low but non-zero | patch cadence (§7.3) — this is the actual ongoing chore |
| Host compromise via SSH | low if SSH is tailnet-only | keys only, no password auth, SSH bound to the tailnet |
| Supply-chain compromise of a dependency | low, and the dependency count is tiny by design | `govulncheck` + Trivy in CI, digest-pinned images, dependabot on a private repo |
| Stored XSS via uploaded content | low (single trusted uploader) | `nosniff`, CSP, force `Content-Disposition: attachment` for anything not an audited media type; serve media from a separate hostname if the player ever renders untrusted HTML |
| Slug brute force | **negligible** — 128 bits | in-app rate limit on *misses*, mostly to keep logs and bandwidth clean |

### 7.2 Controls that earn their keep

- **Caddy body limits** on any path that accepts uploads; zero elsewhere.
- **In-app rate limit on failed slug lookups** (e.g. 10 misses/minute/IP → `429`). Note the
  honest reasoning: a 128-bit slug is not brute-forceable, so this is not really a security
  control — it's log hygiene and bandwidth protection. Implement it **in the Go app** with
  `golang.org/x/time/rate`, roughly 20 lines. Do **not** reach for Caddy's `rate_limit`: it is
  a non-standard third-party module requiring an `xcaddy` custom build, which means you now
  maintain your own Caddy binary and lose the distro/official image update path. That is a
  textbook rule-3 violation for a control you can write in an afternoon.
- **Per-link daily byte budget + "hot link" alert.** The most likely real incident is a link
  leaking, and the only useful response is *noticing*. A counter per slug plus a notification
  when one exceeds, say, 5 GB/day is worth more than every WAF rule combined.
- **`Referrer-Policy: no-referrer`** (§6.3) — a leaked `Referer` is a leaked credential.
- **Keep capability URLs out of logs**, or hash them there. Otherwise `access.log` becomes a
  file full of live credentials that ends up in backups and pastes into issue reports.
- **SSH:** key-only, `PasswordAuthentication no`, and listening on the tailnet interface only.
  Once SSH isn't public, the busiest line in every self-hosted log file disappears.
- **`unattended-upgrades`** for security updates (§3.4).
- **systemd sandboxing** for the binary path (sibling doc §9 already specifies
  `ProtectSystem=strict` + a single `ReadWritePaths`); the Compose equivalent is
  `read_only: true`, `user:`, `cap_drop: [ALL]`, `no-new-privileges`.
- **CI scanning, not runtime daemons:** `govulncheck` on every build, Trivy on the published
  image, and fail the release on a fixable high. Zero runtime cost, zero maintenance.

### 7.3 Why not fail2ban or CrowdSec

Both are competent tools solving a problem this deployment does not have. fail2ban exists to
slow credential stuffing against login endpoints and SSH; there is no public login endpoint and
SSH isn't public. CrowdSec goes further — an agent, a remediation component, a hub of
collections to keep current, and a cloud API relationship — i.e. two new daemons in the path,
with their own CVEs and their own upgrade chores, defending a surface consisting of `GET`
requests for random strings. Under rule 3 that is a net negative, and the fact that it *feels*
like hardening is exactly why it should be named and rejected in writing.

Two honest concessions:

- If the owner overrides §6.2 and exposes `/admin` publicly, then fail2ban (or an equivalent
  jail on the app's failed-login events) becomes the **minimum** bar, CrowdSec becomes
  arguable, and the whole risk table above changes shape. That is the real cost of that
  decision.
- Log-noise reduction has genuine value for a solo maintainer trying to read `access.log`. A
  short static drop-list of the worst scanner networks, or Caddy simply returning `404` fast,
  achieves that without a daemon.

---

## 8. Monitoring & alerting for one host

### 8.1 The one rule: the watcher must not live on the watched machine

An Uptime Kuma instance on the home box will happily report 100% uptime right up until the box
dies, at which point it reports nothing — and "nothing" looks exactly like "fine". Every check
that matters must originate elsewhere.

**Recommendation:**

- **Uptime Kuma 2.5.x on the VPS** (§6.6). Current stable as of August 2026 is 2.5.0 (released
  2026-08-01); v2 runs its official image rootless by default, supports SQLite or MariaDB, and
  ships ~91 notification channels. It is a single container with a UI, which is the right
  weight class here. If there is no VPS, use a free external uptime service instead — but not
  the home box.
- **Hosted Healthchecks.io for dead-man switches.** Free tier: 20 checks with 3 months of
  history, which is several times what this project needs. Do **not** self-host it: that means
  Postgres + Django + an SMTP path, i.e. making the thing that must be *more* reliable than
  Qmember into something *less* reliable. If the free tier ever disappears, the fallback is a
  20-line "have I been pinged since yesterday?" cron on the VPS.

Both are third-party dependencies, and both are **fail-safe**: if Healthchecks.io or Tailscale
vanish tomorrow, the QR codes still resolve and the media still plays. That is the test for
whether an external dependency is acceptable in this project.

### 8.2 What to monitor (from the VPS)

| Check | Type | Why |
|---|---|---|
| `GET https://<domain>/m/<canary-slug>` + keyword match | HTTP, 60 s | end-to-end: DNS, port forward, TLS, app, DB. Use a real, permanent "canary" memory created for this purpose |
| Range request on the canary's media file | HTTP with `Range`, 15 min | seeking is the thing that quietly breaks after a proxy config change |
| TLS certificate expiry | built-in, daily | Caddy makes this unlikely, not impossible |
| DNS `A` record == home WAN IP | script, 5 min | catches a silently dead DDNS updater (§6.5) |
| `GET /healthz` keyword/JSON assertions | HTTP, 5 min | the single integration point for everything internal |
| Domain expiry | annual calendar + registrar auto-renew | unfixable failure; belt and braces |

### 8.3 `/healthz` is the integration point

Rather than installing exporters, have the app publish one machine-readable document that the
off-box monitor asserts against. This is the highest-leverage 50 lines of ops code in the
project:

```json
{
  "schema_ok": true, "db_ok": true, "version": "1.4.2",
  "last_backup_age_hours": 9,
  "last_restic_check_age_days": 4,
  "last_read_data_subset_age_days": 19,
  "last_hash_scrub_age_days": 12,
  "last_verified_restore_age_days": 71,
  "hash_mismatches": 0,
  "dangling_db_rows": 0,
  "orphan_media_files": 0,
  "disk_free_pct": 41,
  "media_count": 3412, "media_bytes": 214000000000
}
```

Uptime Kuma asserts on these with a keyword/JSON-path monitor; the admin UI shows the same
numbers prominently. `last_verified_restore_age_days > 240` should alert — automating the
*nagging* about the manual drill is the best available substitute for automating the drill.

### 8.4 Dead-man switches on every scheduled job

Every cron/timer gets a Healthchecks.io check, pinged **on success only**, with a period and a
grace window. Silence then becomes an alert instead of an absence.

| Job | Period | Grace |
|---|---|---|
| nightly restic backup → offsite | 1 day | 6 h |
| nightly local-disk backup (skip-if-unplugged) | 1 day | 3 days |
| nightly metadata-only restore verification | 1 day | 12 h |
| weekly `restic check` | 7 days | 2 days |
| monthly `restic check --read-data-subset=n/12` | 30 days | 5 days |
| monthly `qmember verify` hash scrub | 30 days | 5 days |
| monthly ZFS/btrfs scrub | 30 days | 5 days |
| quarterly manual prune (privileged key, off-host) | 90 days | 14 days |
| **biannual restore drill (pinged by hand)** | 180 days | 30 days |

The last row is the trick worth stealing: a check you ping manually after finishing the drill
turns "I should test my backups sometime" into an alert that arrives whether you feel like it or
not.

**Wrap the whole job, not just the happy path** — otherwise a job that fails fast never pings
and you learn about it a day later, which is usually fine, but a job that fails *silently
halfway* is the real risk:

```bash
curl -fsS -m 10 "$HC_URL/start"
if backup_all; then curl -fsS -m 10 "$HC_URL"; else curl -fsS -m 10 "$HC_URL/fail"; fi
```

### 8.5 Alert routing, and what not to build

- Route to **two channels, one of which pings a phone** (email + ntfy or Telegram). Email alone
  gets filtered and ignored.
- **Keep the check count small and every alert actionable.** A dozen checks that always mean
  something beats a dashboard nobody opens. Alert fatigue on a one-person system means the
  monitoring is decorative.
- **No Prometheus, no Grafana, no Loki.** One binary on one host generating a few hundred
  requests a day does not have a metrics problem; it has a "did the backup run" problem, and
  §8.4 solves that with HTTP GETs. An observability stack here would be three more daemons to
  patch for a graph nobody looks at — rule 3, plainly.
- **Logs:** journald with a size cap (`SystemMaxUse=1G`), or Docker's journald log driver.
  `journalctl -u qmember --since yesterday` is the whole log strategy, plus Caddy's access log
  rotated in the data dir for the rare traffic question.

---

## 9. Operating calendar

The complete ongoing obligation, in one table. If this list is longer than the owner will
actually do, cut items rather than pretending.

| Cadence | Task | Automated? |
|---|---|---|
| Nightly | restic → offsite; restic → local disk if plugged; metadata-only restore verify | yes, all with dead-man switches |
| Weekly | `restic check`; glance at the Kuma dashboard | check automated; glance manual (2 min) |
| Monthly | `read-data-subset`; `qmember verify`; filesystem scrub; **update session** (pull, review release notes, `update.sh`) | scans automated; update deliberate and manual (~20 min) |
| Quarterly | `restic forget --prune` with the privileged key from a different machine; rotate the offsite plain-file disk at the relative's house | manual (~30 min + a visit) |
| Biannually | **full restore drill** (§4.2), alternating wrapper; append to `DRILL-LOG.md` | manual (~half a day) |
| Annually | Go toolchain bump + rebuild; confirm domain renewal and that renewal notices arrive; confirm the sealed-envelope password still works; review who has access; refresh `ARCHIVE-README.txt`; re-read this document | manual (~2 h) |
| Every ~2 years | Distro dist-upgrade (drill on the scratch box first); consider disk replacement by age | manual |

Roughly **30 minutes a month plus two half-days a year.** That is the honest price of the
brief's durability requirement, and it is worth stating up front so it can be accepted
deliberately rather than discovered.

---

## 10. Open questions for the owner

1. **Compose or systemd as the primary path?** §2.1 recommends systemd primary with a
   CI-built, drill-tested Compose alternative. The strongest counter-argument is real (ffmpeg
   version pinning is a correctness property). Needs an ADR; either way both wrappers get
   built and tested.
2. **Is the connection behind CGNAT, and can a public/static IPv4 be bought from the ISP?**
   This one fact decides §6 entirely. Run the `100.64.0.0/10` check before any further routing
   work. Buying a static IP, if offered, is the cheapest reliability in the project.
3. **Confirm: admin and upload are Tailscale-only.** §6.2 recommends it unambiguously. The cost
   is needing the Tailscale app on the phone to upload. If this is rejected, §7 must be redone
   with fail2ban and a public login form in scope.
4. **Offsite target: Hetzner Storage Box, Backblaze B2, or both?** Recommendation: Storage Box
   for flat pricing and unlimited restore traffic; both if ~€7/month total is acceptable.
5. **Is there a relative's house available for the quarterly plain-file disk (§5.1/§5.2), and is
   an unencrypted (or LUKS-encrypted) disk there acceptable?** This is the leg that survives
   losing restic, the password, or the maintainer.
6. **Domain, TLD, registrar and registration term** — plus which independent email address gets
   renewal notices. Highest-risk 20-year dependency; owner-only decision. (Also in sibling doc;
   repeated because ops cannot proceed without it.)
7. **Budget confirmation: ~€10/month** (VPS ~€4 + offsite ~€3.20 + domain ~€1 + optional second
   offsite ~€1.20), plus two external disks. Cheap, but it must be a standing commitment for
   20 years — a lapsed card is a realistic archive-loss scenario. Prepay where possible.
8. **Who is the second person?** Someone must hold the domain credentials, the restic password
   and the server access. A family archive with one able maintainer has a single point of
   failure that no technical decision can fix.
9. **Can the box run ZFS or btrfs (ideally mirrored), and will `/srv/qmember` be created as a
   subvolume/dataset?** §5.3 raises this from "nice for bit rot" to "required for consistent
   backups", and the data root must be a subvolume (btrfs) or its own dataset (ZFS) — a plain
   directory cannot be snapshotted. Decide before data lands; converting later means a full
   migration.
10. **Will the biannual restore drill actually happen?** If not, say so now and compensate:
    move to one drill a year plus a fully automated nightly restore-to-scratch of a random 1 GB
    subset. A drill nobody performs is worse than an automated weaker test, because it creates
    false confidence.
11. **Acceptable third-party ops dependencies?** Tailscale (admin access), Healthchecks.io
    (alerting), GHCR (image hosting), a VPS provider. All chosen to be fail-safe — none of them
    breaks playback if it disappears — but they are choices, not neutral facts.

---

## Sources

- [Watchtower repository (archived 2025-12-17)](https://github.com/containrrr/watchtower) ·
  [Watchtower discontinued — alternatives](https://linuxhandbook.com/blog/watchtower-like-docker-tools/) ·
  [Diun as the notify-instead-of-auto-pull successor](https://yurtbay.dev/blog/container-updates-diun-nach-watchtower-ende/en/) ·
  [Podman auto-update as a Watchtower replacement](https://oneuptime.com/blog/post/2026-03-18-run-watchtower-alternative-podman-auto-update/view)
- [docker/build-push-action](https://github.com/docker/build-push-action) ·
  [SBOM and provenance attestations with GitHub Actions](https://docs.docker.com/build/ci/github-actions/attestations/) ·
  [GitHub artifact attestations](https://docs.github.com/actions/security-for-github-actions/using-artifact-attestations/using-artifact-attestations-to-establish-provenance-for-builds) ·
  [GHCR `unknown/unknown` architecture entries with attestations](https://github.com/orgs/community/discussions/45969)
- [Cloudflare Service-Specific Terms — CDN restrictions on video and large files](https://www.cloudflare.com/service-specific-terms-application-services/) ·
  [Cloudflare: goodbye Section 2.8](https://blog.cloudflare.com/updated-tos) ·
  [Community discussion: Tunnel and video streaming](https://community.cloudflare.com/t/question-regarding-cloudflare-tunnel-tos-and-video-streaming-traffic/929387)
- [Tailscale vs Cloudflare Tunnel for remote access (2026)](https://needtoknowit.com.au/blog/tailscale-vs-cloudflare-tunnels-for-remote-access/) ·
  [Funnel bandwidth limits and CGNAT behaviour](https://hometechops.com/guides/home-remote-access-tailscale-vs-cloudflare-tunnel)
- [Bypassing CGNAT with a WireGuard VPS relay (Hetzner tutorial)](https://community.hetzner.com/tutorials/bypass-cgnat-with-a-wireguard-vps-relay/) ·
  [CGNAT VPS gateway reference architecture with PROXY protocol](https://github.com/ondrasalek/cgnat-vps-gateway) ·
  [Relaying traffic to self-host with CGNAT](https://www.apalrd.net/posts/2024/network_relay/)
- [restic vs borg vs kopia (2026): versions and backend models](https://techfuelhq.com/homelab/restic-vs-borg-vs-kopia-2026/) ·
  [restic vs borg 2026](https://homelabcompass.com/compare/restic-vs-borg) ·
  [restic with Backblaze B2 (official docs)](https://www.backblaze.com/docs/cloud-storage-integrate-restic-with-backblaze-b2) ·
  [Ransomware-resistant restic on B2: delete-less application keys](https://medium.com/@benjamin.ritter/how-to-do-ransomware-resistant-backups-properly-with-restic-and-backblaze-b2-e649e676b7fa) ·
  [restic append-only and ransomware protection](https://helgeklein.com/blog/restic-encrypted-offsite-backup-with-ransomware-protection-for-your-homeserver/) ·
  [restic forum: Object Lock is not usable until restic is lock-free](https://forum.restic.net/t/backblaze-object-lock-ransomware-protection/6651)
- [How to corrupt an SQLite database file](https://www.sqlite.org/howtocorrupt.html) ·
  [SQLite forum: backup via filesystem backup software](https://sqlite.org/forum/info/796a192a95ac35b9) ·
  [Atomic backups with restic and btrfs snapshots](https://blog.vsq.cz/blog/atomic-backups-with-restic-and-btrfs/) ·
  [restic forum: snapshot consistency of changing files](https://forum.restic.net/t/how-does-restic-manage-changing-files-during-backups/6818)
- [Hetzner Storage Box BX11 (1 TB, unlimited traffic)](https://www.hetzner.com/storage/storage-box/bx11/) ·
  [Backblaze B2 pricing and egress allowance (official)](https://www.backblaze.com/cloud-storage/pricing)
- [Uptime Kuma 2.5.0 (2026-08-01) and the npm cooldown change](https://www.helpnetsecurity.com/2026/08/04/uptime-kuma-2-5-0-cooldown-npm-updates/) ·
  [What's new in Uptime Kuma v2](https://uptimekuma.io/uptime-kuma-v2-whats-new/) ·
  [Uptime Kuma self-hosting and operations guide](https://aicybr.com/blog/uptime-kuma-self-hosting-monitoring-operations-guide)
- [Healthchecks.io free tier and dead-man-switch model](https://drumbeats.io/blog/drumbeats-vs-healthchecks-io-pricing-features-comparison) ·
  [Cron monitoring tool comparison 2026](https://apistatuscheck.com/blog/best-cron-job-monitoring-tools-2026)
- [Caddy `http.handlers.rate_limit` is a non-standard module](https://caddyserver.com/docs/modules/http.handlers.rate_limit) ·
  [mholt/caddy-ratelimit (requires xcaddy)](https://github.com/mholt/caddy-ratelimit) ·
  [Rate limiting in Caddy with non-standard modules](https://thedevelopercafe.com/articles/rate-limiting-in-caddy-with-non-standard-modules-7cdedba46785)
