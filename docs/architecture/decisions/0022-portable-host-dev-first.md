# ADR 0022: Portable by construction — run from source on the dev box first, move to a NAS later

**Status:** proposed (owner direction 2026-12-12; the NAS choice is OPEN-QUESTIONS #23, the
private-network choice #24). Amended 2026-12-13 by the first M1 slice: the data root's
location is `--data` only, and the dev command names the admin bind address (§1, §3, §5).

## Context

The architecture so far assumed one dedicated, purpose-bought Linux box with two disks in
btrfs raid1 (ADR 0018), systemd units (ADR 0010), Tailscale for the admin plane (ADR 0009)
and Caddy in front. The owner's actual path is different:

1. **First, a development state on the existing Ubuntu machine.** The server runs straight
   from source, an Android app connects to it, and the design gets refined from there.
   That machine is modest and shared with other homelab services: Intel i5-6300U (4
   threads, Skylake Quick Sync), 7.7 GB RAM, one NVMe disk with ~64 GB free, Wi-Fi only.
   Ports 8080–8082 and 8888 are already in use. It runs **NetBird** as its private network,
   not Tailscale.
2. **Later, the whole homelab moves to a proper NAS** (model and OS undecided). Qmember
   moves with it, and possibly again in ten years.
3. **Only after that: CI/CD, a clean install and update path, production exposure** (domain,
   TLS, public viewer plane, backups on schedule).

So portability of the system *and its data* is a first-order requirement, not a migration
runbook written at the end. Most of the existing design already points this way (the data
root is the migration unit, 02-containers §2.2; the static binary, ADR 0004). This ADR
makes the remaining host assumptions explicit and removes the ones that would tie Qmember
to a specific box.

## Decision

### 1. The data root is the unit of portability

- The data root's location is configuration (`--data <dir>`), never a compiled-in path.
  It is not a key in `config/config.toml`: that file lives inside the data root, and a
  `data_dir` key there would be an absolute path inside it (sidecar-schema.md §6). `/srv/qmember` remains the production default on a Linux host.
- **Nothing inside the data root stores an absolute host path.** Sidecars, the label ledger,
  `INDEX.csv` and the SQLite index all use paths relative to the data root. CI asserts this
  on a generated archive, by grepping for the build machine's temp directory.
- Moving Qmember to another machine = stop it, copy the data root, put the secrets file in
  place, start it, run `qmember verify` and `qmember check-printed`. The database is
  rebuilt with `qmember reindex` if it is missing or from a different version.
- **Export/import** (lands with the production milestone): `qmember export --to <dir>` writes
  a consistent copy (originals, sidecars, groups, labels, config; `derived/` optional,
  `db/` and `var/incoming/` never) plus a `MANIFEST.sha256`. `qmember import --from <dir>`
  verifies the manifest, merges memories by ULID and slug (refusing conflicts) and reindexes.
  This is how the dev box's real memories move to the NAS without dragging test junk along:
  export filters by group or by an `--only-kept` flag.

### 2. The server makes no assumptions about the filesystem

- What the server needs from storage: POSIX files, `fsync`, and atomic `rename` within the
  data root. Nothing else. Hard links, reflinks, xattrs and snapshots are not required.
- **Redundancy, snapshots and scrubbing belong to the host.** ADR 0018 (btrfs raid1) stays the
  recipe *for a self-built Linux box*. On a NAS, the NAS's own redundancy is used: btrfs/SHR
  on Synology, ZFS on TrueNAS, and so on. ADR 0018's argument against ZFS was about
  out-of-tree DKMS modules on an unattended Debian box; it does not apply to an appliance OS
  that ships and tests its own ZFS. On the dev box: a single disk, no redundancy, stated
  honestly (§5).
- **Storage health in `/healthz` becomes a host adapter:** `storage_check = "btrfs" | "zfs" |
  "none"`. `btrfs` keeps ADR 0018's four signals; `zfs` reads `zpool status`; `none` reports
  `storage_redundancy: false` permanently, so the dev state can never pass for production.
- **Backups do not depend on snapshots.** Originals are write-once and the sidecar is
  written last (ADR 0005), so a restic run over the live tree sees every memory either
  complete or not at all. A sidecar edit is an atomic rename, so it sees the old or the new
  file. The SQLite index is excluded and rebuilt, and `var/snapshots/latest.db` gives a
  consistent copy for convenience. Where the host offers read-only snapshots, ADR 0011
  backs up from the snapshot as before. That is an improvement, not a requirement.

### 3. One binary, three ways to run it

| Stage | How it runs | Planes |
|---|---|---|
| **Development (now, this Ubuntu box)** | From `server/`: `go run ./cmd/qmember serve --plane=all --data ../dev-data --admin-listen <private address>:8781`. The admin plane fails closed without an explicit private address (ADR 0009). See `server/README.md`. No systemd, no Caddy, no domain, no TLS. | Both planes in one process on two ports: viewer **:8780**, admin **:8781** (8080–8082 and 8888 are taken here). |
| **Linux host (systemd)** | Static binary + the two units of ADR 0009/0010. | Split into two processes, as specified. |
| **NAS (container)** | A thin OCI image: the same static binary plus a pinned ffmpeg, two services in one Compose file, one bind-mounted data root, `/dev/dri` passed through for Quick Sync. | Split into two containers, same as the two units. |

- ADR 0010 said "Compose is a documented afternoon, not a maintained artifact". That
  holds until the NAS milestone. **Once the archive lives on a NAS, the container *is* the
  production wrapper** and gets maintained; systemd stays documented for plain Linux hosts.
  Most NAS operating systems run user services as containers, so there is no third path.
- `--plane=all` exists for development only. It logs a warning at startup, and the
  production wrappers never use it. CI runs the split-plane tests (ADR 0009) on every commit,
  so the development shortcut can't hide a split bug.
- The config file has the same format and lives in the data root (`config/config.toml`) in
  every mode. Secrets stay outside it (`/etc/qmember/secrets.env` on Linux, a container
  secret or env file on a NAS, `./dev-secrets.env` (git-ignored) in development).

### 4. The admin plane binds to whatever private network the host has

- ADR 0009's rule stays: the admin listener binds to one explicitly configured private
  address, fail-closed, never a wildcard. What changes is that **the private network is not
  assumed to be Tailscale**. This homelab already runs NetBird (WireGuard-based, same
  model); any overlay that gives the box a stable private address works. Which one becomes
  permanent is OPEN-QUESTIONS #24.
- **TLS on the admin plane** depends on the overlay. `tailscale cert` was a Tailscale
  feature. Without it, production uses a DNS-01 certificate for an admin hostname under the
  project domain (the same `lego` timer as the public certificate, ADR 0009) that resolves
  to the overlay address. In development the admin plane speaks plain HTTP over the
  overlay, which WireGuard already encrypts. Only **debug builds** of the app may talk
  cleartext, to that one configured host (ADR 0021). Release builds refuse it.

### 5. The dev box is not the archive

- Development data is disposable by default: `dev-data/` at the repository root
  (git-ignored), or a path you choose. Expo's Metro bundler defaults to port 8081, which is
  taken on this box; start it on another port (`app/README.md`). Real family memories may be uploaded to try things, but
  the dev box has **one disk, no redundancy and no offsite copy** until the backup milestone.
  `/healthz` says so (`storage_redundancy: false`, `last_offsite_backup: never`), and so does
  the admin UI banner.
- **A free-space guard protects the shared machine:** the admin plane refuses new uploads
  when free space on the data root's filesystem drops below `min_free_gb` (default 15 GB on
  this box). Uploads in progress are allowed to finish. The app shows "server is out of
  space" as a queued state, not an error.
- **Transcoding is optional in development** (`transcode = "off" | "qsv" | "software"`). The
  i5-6300U's Quick Sync can encode H.264 and decode 8-bit HEVC, which is enough to exercise
  the pipeline. 10-bit HEVC from current phones falls back to software and is slow. So the
  dev default is `"off"`, and playback uses the original.
- The viewer plane in development listens on the LAN and NetBird addresses only. It is
  **not** port-forwarded or exposed publicly until the domain, Caddy and the public-exposure
  checks of ADR 0009 exist.

## Consequences

- ADR 0018 is narrowed from "the filesystem" to "the filesystem recipe for a self-built Linux
  host". ADR 0010's Compose stance is reversed at the NAS milestone. ADR 0009's Tailscale
  specifics become one overlay option among others. Each of those ADRs carries an amendment
  note pointing here.
- Two cheap requirements become CI tests from the first server commit: no absolute paths in
  the data root, and a cold start from a copied data root on a different path.
- Server code ships its first features before any production plumbing exists. That is the
  point: the M1 skeleton runs on this box in an afternoon, and everything production-shaped
  (Caddy, domain, systemd or container, backups) arrives when the archive gets a permanent
  home.
- OPEN-QUESTIONS #7 (second disk) and #9 (box and CPU) now describe the eventual NAS, not
  this box. They gate the production milestone, not M1.
