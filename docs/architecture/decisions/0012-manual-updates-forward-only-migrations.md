# ADR 0012: Updates are manual and deliberate; schema migrations are forward-only, snapshot-guarded, expand/contract

**Status:** proposed

## Context

An auto-pulled update can run a schema migration unattended, at an arbitrary hour, on the
machine holding irreplaceable media. Watchtower was archived 2025-12-17. SQLite's weak
`ALTER` makes destructive migrations expensive; down-migrations are written once, tested
never, run in an emergency.

## Decision

- **No auto-update.** GitHub release notifications only; one deliberate update session per
  month plus out-of-band security advisories. `update.sh` (in the repo *and* in
  `config/host/`): dead-man ping → `VACUUM INTO var/snapshots/pre-<ver>.db` (dated
  pre-upgrade copies are the **only** dated DB snapshots; retention 3, older ones deleted by
  this script — ADR 0011) + snapshot + `restic backup --tag pre-upgrade` → install new binary
  → restart → verify `/healthz` assertions, canary slug 200, range request works → ping
  success. Rollback (old binary + pre-snapshot DB) is written into the release notes of every
  migration-bearing release.
- **Migrations:** `PRAGMA user_version` counter; plain sequential SQL embedded via
  `embed.FS`; one transaction each; refuse to serve on failure; **forward-only**;
  **expand/contract across two releases** so rollback from release N never loses data.
  Automatic pre-migration `VACUUM INTO` snapshot. Migrations never touch media files — the
  on-disk layout is frozen (ADR 0005); the previously planned `migrate-layout` subcommand is
  dropped as speculative (write it then, if "never" ever fails).
- **CI migrates real fixtures:** a small DB fixture per released schema version, each
  migrated to head, including the oldest→head chain (skipping four releases is normal for a
  single instance, not an edge case). `qmember reindex` tested on every commit as the ultimate
  escape hatch.
- **Host OS:** `unattended-upgrades` for the security pocket only (the opposite trade-off is
  correct there) + scheduled reboot window — safe by construction because the storage stack
  is in-tree btrfs, no DKMS module can fail the boot (ADR 0018). LTS distro, dist-upgrade
  every ~2 years drilled on the scratch box first; Go toolchain bump + rebuild annually.
  A distro past EOL keeps "succeeding" at updates while receiving nothing — therefore
  `os_support_ends_days` is on `/healthz`, alerting <180 days (ADR 0017).

## Consequences

- ~20 minutes of deliberate human time per month; the archive never migrates itself.
- Skipped releases are safe by construction and tested.
- A half-applied schema is impossible (transactional DDL + refuse-to-serve).
