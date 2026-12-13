# Qmember — 02: Containers & Components

**Status:** proposed (kickoff architecture 2026-08-18, revised same date after the review
pass)

"Container" here means *deployable/replaceable unit*, not necessarily a Docker container.
The unit of portability is deliberately **the data directory plus the domain name**; every
runtime component is a thin wrapper a competent stranger could rewrite in an afternoon.

---

## 1. Component diagram

```mermaid
graph TB
    subgraph internet [Untrusted internet]
        VIEWER[Viewer phone<br/>camera + browser]
        MON[Hosted uptime monitor<br/>canary page + TLS expiry +<br/>negative /admin 404 check]
        HC[Healthchecks.io<br/>dead-man switches:<br/>jobs AND manual rituals]
        DNS[Registrar + DNS<br/>THE 20-year dependency<br/>RDAP expiry watched]
        GH[GitHub<br/>repo + Actions + Releases/APK]
    end

    subgraph tailnet [Tailscale tailnet - ACL: owner devices only]
        PHONE[Android app<br/>Expo / React Native]
        LAPTOP[Owner laptop<br/>admin UI + browser upload page]
    end

    subgraph home [Home server - btrfs raid1, LUKS+TPM]
        CADDY[Caddy<br/>TLS + reverse proxy :443<br/>certs from lego DNS-01]
        subgraph qmember [qmember - one static Go binary, two systemd units]
            PUB[qmember-viewer unit<br/>127.0.0.1:8080, GET-only<br/>/m /g /s /c - no Tailscale dependency]
            ADM[qmember-admin unit<br/>tailnet-IP:8081, TLS<br/>fail-closed bind<br/>admin + upload + API + /healthz]
            ING[Ingest pipeline<br/>tus assembly, ffprobe whitelist,<br/>in-memory transcode channel]
        end
        FFMPEG[ffmpeg / ffprobe<br/>sandboxed transient unit:<br/>media RO, no network]
        DATA[(/srv/qmember<br/>media + sidecars + INDEX.csv = truth<br/>SQLite = rebuildable index)]
        HCHK[on-box healthcheck timer<br/>evaluates /healthz assertions,<br/>RDAP, DNS-vs-WAN -> pings HC]
    end

    subgraph backup [Backup targets]
        USB[(Local USB disk<br/>restic, rotated, offline<br/>age alarmed)]
        HETZ[(Hetzner Storage Box<br/>restic + PROVIDER SNAPSHOTS<br/>usage % alarmed)]
        REL[(Relative's disk<br/>plain files, quarterly,<br/>scrubbed at rotation)]
    end

    VIEWER -- "scan QR: HTTPS GET /m/SLUG" --> CADDY
    CADDY --> PUB
    PHONE -- "tus upload, device token, HTTPS" --> ADM
    LAPTOP -- "session cookie, HTTPS" --> ADM
    ADM --> ING
    ING --> FFMPEG
    qmember --- DATA
    MON -- "GET canary page/media, TLS expiry,<br/>assert /admin+/healthz are 404" --> CADDY
    HCHK -- "success/fail pings" --> HC
    home -- "nightly restic" --> HETZ
    home -- "nightly restic (if plugged)" --> USB
    home -- "quarterly rsync (no --delete)" --> REL
    GH -- "release: binaries + SHA256SUMS + APK<br/>copied INTO backup set" --> home
    VIEWER -. "DNS lookup" .-> DNS
```

**CGNAT contingency only** (OPEN-QUESTIONS #2): a small VPS appears as a WireGuard TCP
relay (`VIEWER → VPS:443 → home Caddy`, PROXY protocol, TLS still terminated at home). It is
then load-bearing and gets the durability treatment specified in ADR 0009. In the default
architecture there is **no VPS at all** (ADR 0017 — the kickoff draft's Kuma-on-a-VPS was a
second pet server and is cut).

---

## 2. The components

### 2.1 `qmember` server — one static Go binary

| | |
|---|---|
| **Technology** | Go (current stable, ~1.26), stdlib `net/http` mux + `html/template`, `modernc.org/sqlite` (pure Go, `CGO_ENABLED=0`), embedded `tus/tusd` v2 library, vendored `piglig/go-qr`. No web framework, no JS framework. |
| **Responsibilities** | Slug resolution (case-insensitive; printed QRs are uppercased); **link-state middleware in front of every `/m/`, `/g/` and `/s/` route** (link state read from the sidecar per request — ADR 0009 process split) — page AND byte routes, typed decision, handlers cannot bypass it (ADR 0007); server-rendered viewer pages with native `<video>`/`<audio>` (external stylesheet — no inline style, the CSP forbids it); media serving via `http.ServeContent` (range requests, no HLS); resumable tus uploads; ingest (fsync-ordered write→rename→sidecar per ADR 0005, SHA-256 verify, **ffprobe type whitelist** per ADR 0006); transcode via in-memory channel + startup/periodic missing-derivatives sweep (no persisted queue), workers `nice`d and sandboxed; **`INDEX.csv` + `INDEX.html` writer** (on ingest and nightly — the human-readable lookup that lands on every backup leg); QR SVG/PNG from **one** encoder; admin UI incl. printable label sheets (print-batch recording, bulk remove-by-batch/group), browser upload page; link states active/removed (never 404 **under `/m/`, `/g/`, `/s/` and `/c` only** — unknown top-level paths are true 404s); typed-code route `/c` and a defined `/` page; revocable, optionally expiring share links `/s/` (ADR 0020); printed-URL ledger (`labels/`, ADR 0014); local session auth (Argon2id) + hashed device tokens; `/healthz` (admin listener only); CLI subcommands `verify`, `reindex`, `regenerate`, `healthcheck`, `ritual`, `check-printed`, `admin reset-password`, and `serve --plane=viewer|admin` / `serve --viewer-only` (ADR 0009). |
| **Interfaces** | **Public listener** (viewer unit) `127.0.0.1:8080` (behind Caddy, answering on every host in `printed_hosts` plus configured share hosts), **GET-only**: `/`, `/c`, `/m/{slug}`, `/m/{slug}/media`, `/m/{slug}/original`, `/m/{slug}/poster.jpg`, `/g/{slug}`, `/s/{token}` (+ the same sub-routes). **Admin listener** tailnet-IP`:8081`, TLS (`tailscale cert`), fail-closed bind: `/admin/*`, `/api/v1/*` (auth, devices/pair, uploads [tus], memories [full-list sync], groups, links + `qr.svg`/`qr.png`, shares, labels, health incl. `backed_up_at`), `/healthz`. REST + JSON, curl-debuggable. |
| **Replaceability** | Rewritable against two stable contracts: **`sidecar-schema.md`** and the URL scheme (ADRs 0002/0003). The binary itself sits in the backup set. |

### 2.2 Data root `/srv/qmember` — the actual system

> **2026-12-12 (ADR 0022):** the data root's path is configuration (`./dev-data` in development,
> `/srv/qmember` on a Linux host, a bind mount on a NAS), and nothing inside it stores an absolute
> path. btrfs raid1 below is the recipe for a self-built Linux host; on a NAS the NAS provides
> redundancy. The development box has one disk and says so in `/healthz`.

| | |
|---|---|
| **Technology** | Plain filesystem on a **btrfs raid1 subvolume** (ADR 0018). JSON sidecar per memory (schema `qmember/memory/v1` — `sidecar-schema.md`, includes the **slug**, SHA-256, and **link state**); `group.json` sidecars; SQLite (WAL, `synchronous=FULL`, single writer) as a rebuildable index. |
| **Layout** | `ARCHIVE-README.txt` (content frozen at ADR level: layout map, sidecar field table, how to play the files, slug lookup with and without the binary, domain/registrar/expiry, where plain disk + envelope live, restic repo URL + format version; **since 2026-10-31 also:** the list of every printed host, the printed-code recognition rule and the resurrection procedure from `docs/ops/RESURRECTION.md` §2 (ADR 0020); CI asserts it exists and names the current schema version), `INDEX.csv` + `INDEX.html`, `media/YYYY/MM/<ULID>/original.<ext>+memory.json`, `groups/`, `labels/` (the print ledger — one `label.json` per physical label + per-batch `sheet.html`/SVGs, ADR 0014), `derived/` (regenerable but **backed up** — ADR 0005), `db/`, `config/` (config.toml, Caddyfile, DDNS script, **`host/`**: systemd units + timers, backup + update scripts, `bootstrap.sh`, WireGuard fallback config, fstab notes), `var/` (incoming uploads [excluded], `snapshots/latest.db`, releases **incl. `qmember-src.tar.gz` with `vendor/`** (ADR 0011), caddy cert material, rituals/, logs [excluded]). |
| **Secrets live OUTSIDE the data root:** root-owned 0600 `/etc/qmember/secrets.env` (registrar/DDNS token, restic passwords, HC ping URLs), injected via systemd `EnvironmentFile=`. They are named in the migration runbook with their source (password manager / envelope) — the data root and every backup leg stay secret-free. |
| **Responsibilities** | Being the system of record — including revocation (sidecar `link_state`). Originals are immutable, write-once. DB loss = `qmember reindex`, not a disaster. |
| **Interfaces** | POSIX. Readable by a human with a file manager in 2046. **The migration unit is this directory + `bootstrap.sh`:** an idempotent ~60-line script (packages, uid-2000 user, btrfs mount options, install units from `config/host/`, enable timers) — "the backup scripts were not in the backup" is the oldest failure in this genre, so every host-side file the box needs is either in `config/host/` or installed by it. The restore drill runs `bootstrap.sh` on the scratch box, so provisioning + restore is a *measured* number, not a guess. |

### 2.3 Caddy — reverse proxy for the public plane only

| | |
|---|---|
| **Technology** | Stock Caddy (distro package). No xcaddy custom builds. |
| **Responsibilities** | TLS termination with **certs obtained by `lego` over DNS-01** (systemd timer, dead-man-switched; renewal is independent of port 80, the router forward, and the A record — ADR 0009), loaded via explicit `tls <cert> <key>`; HTTP/2; security headers: `Referrer-Policy: no-referrer`, HSTS, nosniff, `X-Robots-Tag: noindex`, and the **specified CSP** — `default-src 'none'; img-src 'self'; media-src 'self'; style-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'` (external stylesheet committed to now, because inline `<style>` would force `'unsafe-inline'` and gut the policy); streaming media unbuffered (`flush_interval -1`), never compressing media; access logs with the **URI field hashed/elided** (no full slugs — ADR 0007), rotated in the data root with explicit `roll_size`/`roll_keep`. |
| **Interfaces** | :80/:443 public → `127.0.0.1:8080`. Cert material under `/srv/qmember/var/caddy` so restores carry a valid certificate. Rate limiting on slug misses is in-app; the public plane's coarse egress/request alarm feeds `/healthz`. `/admin` is never proxied here — written prohibition (ADR 0007). |

### 2.4 Android app — capture & upload client

> **2026-12-12: superseded by [ADR 0021](decisions/0021-android-app-expo-signed-ota.md).** The app is
> React Native + Expo (TypeScript) with **offline-signed OTA updates served by the Qmember admin
> plane**, a local Kotlin module for picking and resumable uploads (user-initiated data transfer
> jobs on Android 14+), and an in-app APK updater. Debug builds may use cleartext to the dev host;
> release builds can't. The table below is the superseded Kotlin/Compose design. Its
> responsibilities, the no-telemetry invariant and the distribution row still apply.

| | |
|---|---|
| **Technology** | Kotlin + Jetpack Compose (BOM 2026.08), single module, no Hilt, no nav library; minSdk 29, targetSdk 36, compileSdk 37; CameraX 1.6 video (AVC/AAC requested, full resolution preferred over codec); MediaRecorder → AAC/.m4a in a microphone FGS for audio; zero-permission Photo Picker; Room (upload queue + library mirror); WorkManager 2.11 + pinned tus-java-client 0.5.1; Media3 playback; R8 `minifyEnabled` + `-dontobfuscate`. |
| **Responsibilities** | Record video/audio; queue uploads durably; default unmetered with per-item mobile override (ADR 0016); **offer local-copy deletion only for memories the server reports as backed up (`backed_up_at`), never on mere ingest, never automatic** (ADR 0013); library/QR browsing offline via a **full-list-replace** mirror (no tombstones, no `?since=` protocol); share URLs as text. It holds **no unique state** — total app loss loses nothing. |
| **Security invariants** | `cleartextTrafficPermitted=false` (admin plane is HTTPS via `tailscale cert`); **no analytics/crash-reporting/telemetry SDK, ever** — enforced by a CI dependency-allowlist check, because this regresses via transitive dependency; no slug/token/hostname in any log it writes. |
| **Interfaces** | `/api/v1` over the tailnet at `https://<node>.<tailnet>.ts.net:8081`, opaque device token (Android Keystore); pairing via typed code (spec in ADR 0015: 40 bits, 10-min TTL, single-use, 5 attempts). Cannot delete memories or change link state. |
| **Distribution** | GitHub Releases + Obtainium; free Limited Distribution Account before 2027 enforcement; locally-held signing key (password manager + succession envelope, provably absent from CI); every released APK + mapping.txt kept in the backup set. |

### 2.5 Browser upload page — the app's permanent hedge

Part of the qmember admin plane, **built before the Android app**. Plain HTML + minimal JS tus
client on `/admin/upload`, tailnet-only, HTTPS. It fills the archive from day one, is the
right tool for the 40-clip backlog import (no FGS caps), works from any device, and keeps the
native app genuinely replaceable forever. (Its tus calls to `/api/v1/uploads` are
authenticated by the session cookie, which is listener-scoped `Path=/` — the kickoff draft's
`Path=/admin` would have shipped v1's only ingest path unauthenticated; ADR 0007.)

### 2.6 Admin plane

> **2026-12-12 (ADR 0022 §4, OPEN-QUESTIONS #24):** "tailnet" below means whichever private
> overlay the host runs. This homelab runs NetBird. Admin TLS comes from `tailscale cert` only if
> Tailscale is chosen; otherwise from a DNS-01 certificate. Development uses plain HTTP over the overlay.

The web admin UI inside qmember (server-rendered, session cookie, optional TOTP): create/edit
memories and groups; manage link state (activate / mark removed — sidecar-first, ADR 0005),
including **bulk actions by group and by print batch** (the leak-response unit); pair and
revoke devices; print label sheets (`/admin/print`, browser `@page` CSS) with the
group-scope warning ("printing this code shares all N memories") and print-batch recording;
view `/healthz`; trigger `verify`/`regenerate`. Reached only via Tailscale over TLS. SSH
(key-only, tailnet + LAN break-glass) + `journalctl` is the second half of the admin plane.
(copyparty is gone — revision pass, ADR 0001; `sshfs` is the emergency file browser.)

### 2.7 Runtime wrapper — systemd, and nothing else

> **2026-12-12 (ADR 0022 §3):** development runs from source (`go run … --plane=all`), with no
> wrapper. On a NAS, a thin container image (two services, same binary, same config, bind-mounted
> data root) is the maintained production wrapper. The systemd units below remain the path for a
> plain Linux host.

Two systemd units of the one binary (revised 2026-10-31, ADR 0009 "Process split"):
`qmember-viewer` (`ReadOnlyPaths=/srv/qmember` + `db/` writable only for SQLite's WAL shared-memory files, no Tailscale ordering, no secrets) and
`qmember-admin` (`ProtectSystem=strict`, single `ReadWritePaths=/srv/qmember`,
`After=tailscaled.service`); distro ffmpeg, stock Caddy. The transcode child runs in a
further-hardened transient unit: **`media/` read-only**, `IPAddressDeny=any`,
`NoNewPrivileges`, `PrivateTmp`, `PrivateDevices` (+ render node for VAAPI),
`SystemCallFilter=@system-service`, `MemoryMax=`, `CPUQuota=`, wall-clock timeout —
"originals are sacred" is OS-enforced, not a code convention (ADR 0006 §9).

The dual-wrapper Compose pipeline from the kickoff draft (GHCR images, digests, Trivy/SBOM/
provenance, alternating drills) is **cut** (ADR 0010): the benefit was never realized on the
primary path and the cost was permanent. Because the binary is static with one config path
and one data root, a Dockerfile remains an afternoon's work *if ever needed* — a documented
option, not a maintained artifact.

### 2.8 Backup & verification plane

| Copy | Where | Tool | Property |
|---|---|---|---|
| 0 | live, **btrfs raid1** | — | heals bit rot; snapshots give consistent backups; **degradation alarmed** (`fs_degraded`, dev stats, scrub age — ADR 0018) |
| 1 | USB disk at home, rotated | restic | offline/air-gapped when unplugged; `usb_backup_age_days` alarmed |
| 2 | Hetzner Storage Box | restic | offsite; **immutability = provider-side snapshots** (credential *can* delete — stated honestly, ADR 0011); box usage % alarmed at 70% |
| 3 | disk at relative's house | **plain rsync, no `--delete`, committed exclude file** | readable in 2046 with no software; **verified at every rotation** (btrfs scrub / SHA256SUMS); carries README, INDEX.csv, binary, static restic — and **no DB, no TLS keys, no secrets** |

All restic jobs run from a read-only btrfs snapshot at a stable path, after
`VACUUM INTO var/snapshots/latest.db` (fixed name — dated copies only pre-upgrade, retain 3).
Exclusions (committed list, ADR 0011): `var/incoming/`, `var/snapshots/` (except
`latest.db`), `var/log/`. **Kept:** `db/`, `config/` (secret-free), `var/caddy/`,
`var/releases/`, `derived/`. Retention: nightly `restic forget --keep-daily 14
--keep-weekly 8 --keep-monthly 24 --keep-yearly 20` (no `--prune`); prune is annual.
Verification: monthly session — `restic check` + `--read-data-subset=n/12` + `qmember verify`
+ btrfs scrub; nightly metadata-only restore-to-scratch on the home box from the offsite
repo; **annual full restore drill** ending with a phone scanning a real printed QR against
the restored box (incl. `bootstrap.sh` provisioning, disk-pull, and whole-archive
`regenerate` timing).

### 2.9 Monitoring plane

**No monitoring server is operated.** Two hosted, fail-safe services (ADR 0017):

- A **hosted uptime monitor**: canary page (synthetic memory) returns 200 + expected content,
  its small media asset fetches, TLS expiry alert, and the **negative check** — `/admin` and
  `/healthz` must be 404 from the internet.
- **Healthchecks.io** dead-man switches on every scheduled job **and, via `qmember ritual
  done <name>` age assertions, every manual ritual** (USB rotation, plain-leg rotation +
  verify, envelope check, domain confirmation, drill). The **on-box healthcheck timer**
  evaluates all `/healthz` assertions (backup/scrub ages, `fs_degraded`,
  `domain_expires_days` via RDAP, `offsite_repo_usage_pct`, disk ≥ max(20 GB, 10%) free —
  below which **tus creations are refused server-side**, `os_support_ends_days`,
  `transcode_backlog`/`failures`, DNS-vs-WAN match, ritual ages) and pings success/fail;
  silence alerts.
- **The alert path is itself tested monthly** (one deliberately failing check traverses both
  channels; acknowledging it is a ritual). Neither channel may depend on the archive domain,
  the home box, or anything self-hosted.

Alerts to two channels, one pinging the phone. **No Prometheus/Grafana/Loki**;
`journalctl -u qmember` (capped `SystemMaxUse=`) is the log strategy.

### 2.10 CI / release plane (GitHub)

Actions: build + test, non-negotiables including: golden QR test (decode generated QR →
assert the URL routes, fixtures on `example.invalid` — never the real domain);
uppercase-path test; `reindex`-from-sidecars test on every commit **including link-state
preservation** (a removed memory stays removed after reindex); the **link-state × route
matrix** (each state × page/media/original/poster × group page + member listing); fsync/
crash-ordering test; type-whitelist rejection test; migration tests against fixture DBs of
every released schema version; transcode tests against CI-pinned ffmpeg (software x264 = the
canonical verified path; QSV verified manually per ffmpeg major); `ARCHIVE-README.txt`
exists and names the current schema version; APK dependency-allowlist check (no telemetry
SDKs). `govulncheck` + **secret scanning (gitleaks + push protection)** as required checks —
public-repo discipline is mechanical, not willpower; no real domain, real overlay address,
real slug or real token can land in history (gitleaks has a rule per token prefix; generic
RFC example addresses and the ADR 0003 test vectors are fine). Release = raw linux/amd64+arm64 binaries +
`SHA256SUMS` + APK + mapping.txt (no container images — ADR 0010). The release ritual copies
artifacts into `var/releases/`. Updates are **manual and deliberate** (`update.sh`,
ADR 0012). The Android signing key is provably absent from CI.

---

## 3. What is deliberately absent

Postgres/MariaDB/Redis · MinIO or any object store · HLS or any JS video player · an IdP
(Authelia/Keycloak) · Kubernetes/Nomad · Portainer · fail2ban/CrowdSec (**no public login or
POST endpoint exists** — ADR 0007) · Prometheus stack · URL shorteners or third-party
share-link schemes · auto-updaters · cloud transcoding · **a standing VPS / self-hosted
Uptime Kuma** (ADR 0017; returns only under CGNAT as a relay, ADR 0009) · **copyparty**
(ADR 0001) · **a maintained container pipeline** (ADR 0010) · **a persisted transcode job
table** (ADR 0006) · **tombstoned incremental sync** (ADR 0013) · **the PIN-gated link
state** (ADR 0007) · **per-link byte metering** (coarse egress alarm instead, ADR 0007) ·
**`migrate-layout` and `redirects.json`** (speculative machinery for changes the ADRs freeze
— ADR 0002/0012). Each absence is a 20-year maintenance obligation not taken on; all are
recorded in ADRs so they stay absent.
