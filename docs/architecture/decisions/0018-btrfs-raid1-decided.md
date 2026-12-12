# ADR 0018: Filesystem is btrfs raid1 — chosen now, not "ZFS or btrfs"

**Status:** proposed (revision pass 2026-08-18; resolves the deferral in OPEN-QUESTIONS #7.
Note 2026-10-31: the filename's "decided" means *the architect stopped deferring the
choice*; like every ADR it awaits owner sign-off. File name kept so existing links work.)

> **Amended 2026-12-12 by [ADR 0022](0022-portable-host-dev-first.md) §2:** this is the filesystem recipe
> for a *self-built Linux host*. The server itself assumes only POSIX files, `fsync` and atomic `rename`.
> On a NAS, the NAS's own redundancy (btrfs/SHR, ZFS) is used, and `/healthz` reads it through a storage
> adapter. The dev box has a single disk and reports `storage_redundancy: false`.

## Context

Earlier drafts of 01/02/03, ADR 0005 and ADR 0011 said "ZFS dataset or btrfs subvolume" as if
the choice were cosmetic. It is not: the backup-consistency mechanism (read-only snapshots at
a stable path), the nightly backup flow, the migration flow and the scrub schedule are all
written against whichever filesystem is chosen, and changing later means a full data
migration. The two options also fail in opposite ways under this project's worst scenario —
**years of neglect with unattended kernel updates enabled (ADR 0012)**:

- **ZFS on Linux is out-of-tree.** An unattended kernel update plus a failed DKMS build means
  the pool does not import at boot: service down, backups failing, discovered whenever someone
  next looks. Mitigating that requires kernel pinning, DKMS build verification before every
  reboot window, and boot-time import checks — machinery that exists only to make ZFS safe to
  neglect.
- **btrfs raid1 is in-tree.** No DKMS, no module to break. The only btrfs features this
  project uses — read-only snapshots, checksummed two-disk mirror, scrub — are the mature
  subset. The historically risky parts (raid5/6, qgroups) are not used.

Separately, nothing in the earlier design detected a silently degraded mirror: leg 0 could be
one-disk for years with every green light on.

## Decision

- **btrfs, two-disk raid1 (data and metadata), `/srv/qmember` as a subvolume.** Every document
  that said "ZFS/btrfs" now says btrfs; the dual phrasing is deleted.
- ZFS is rejected for this box, not deferred. If a future maintainer insists on ZFS, this ADR
  obliges them to add: kernel pinning, zfs-dkms build verification before the reboot window, a
  boot-time pool-imported check wired to the dead-man switch, and removal of the kernel from
  the unattended-upgrade path. That price is the reason for the rejection.
- **Degradation is monitored, not assumed away.** `/healthz` (admin plane) exposes:
  `fs_degraded` (missing device / raid1 running single), the `btrfs device stats` error
  counters, `last_scrub_age_days`, and `scrub_errors`. All four are asserted by the on-box
  healthcheck that feeds the dead-man switch (ADR 0017) — a degraded mirror becomes an alert
  within a day, not a discovery at the next disk failure.
- Monthly `btrfs scrub` (already in the verification schedule) is the bit-rot repair
  mechanism; raid1 gives it a good copy to heal from.
- **The disk-failure procedure is documented and drilled**: `docs/ops/DISK-FAILURE.md` covers
  `btrfs replace`, mounting `-o degraded`, the fstab implications, and what boot looks like
  with one disk pulled. One restore drill per year physically pulls a disk and follows the
  runbook — an undrilled degraded-boot procedure is a rumour.

## Consequences

- OPEN-QUESTIONS #7 collapses to a confirmation ("two disks, yes?") instead of a filesystem
  choice.
- The unattended-kernel-update path of ADR 0012 stays safe by construction: everything the
  storage layer needs ships in the mainline kernel.
- Single-disk btrfs (snapshots, no self-healing) remains the documented degraded fallback if
  the box can only hold one disk — accepted as strictly worse and flagged in `/healthz`.
- The plain-file offsite disk is also formatted btrfs (single device, `-m dup`) so each
  rotation can run a scrub as its integrity check — see ADR 0011.
