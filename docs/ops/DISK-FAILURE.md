# Qmember — Mirror Disk Failure Runbook (btrfs raid1)

**Status:** proposed (revision pass 2026-08-18; drilled once a year by physically pulling a
disk on the scratch restore — ADR 0018). Written down because a degraded-boot procedure
improvised at 23:00 is how mirrors become single disks forever.

## How you find out

Not by looking: `/healthz` asserts `fs_degraded`, `btrfs device stats` error counters,
`last_scrub_age_days` and `scrub_errors`; the on-box healthcheck alarms off-box within a day
(ADR 0017). A silently degraded mirror is a monitoring bug — treat it as one.

## What boot looks like with one disk dead

btrfs raid1 does **not** mount automatically with a missing device. Expect the root/data
mount to fail into emergency mode (or the mount unit to time out). This is fail-safe, not a
second failure — the data is fine on the surviving disk.

## Procedure

1. Confirm which device is gone: `btrfs filesystem show /srv/qmember`,
   `btrfs device stats /srv/qmember`, `journalctl -k | grep -i btrfs`.
2. Mount degraded to restore service while the replacement ships:
   `mount -o degraded /dev/<survivor> /srv/qmember`
   (fstab note in `config/host/`: do NOT put `degraded` permanently in fstab — it masks the
   next failure; mount by hand, consciously.)
3. Replace: install new disk (LUKS-format it first, enroll TPM — ADR 0019), then
   `btrfs replace start <missing-devid> /dev/mapper/<new> /srv/qmember` and watch
   `btrfs replace status`. Prefer `replace` over `device add` + `device remove` (faster,
   one step, keeps raid1 profile).
4. `btrfs balance start -dconvert=raid1,soft -mconvert=raid1,soft /srv/qmember` only if
   anything was written while single (check `btrfs filesystem df` for `single` chunks).
5. Scrub: `btrfs scrub start -B /srv/qmember`; confirm 0 errors; confirm `/healthz` clears
   `fs_degraded`.
6. The failed disk leaves the house destroyed or `cryptsetup luksErase`'d (ADR 0019 — with
   LUKS in place, an unwipeable dead disk is safe anyway).
7. Log the event and the replacement disk's model/date in `DRILL-LOG.md`.

## Annual drill assertion

Pull one disk of the scratch-restore mirror, boot, mount degraded, `btrfs replace` back,
scrub clean — the whole ladder, hands on keys, timed. If any step surprised you, update this
file in the same commit as the drill log entry.
