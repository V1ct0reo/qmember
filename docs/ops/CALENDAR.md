# Qmember — Honest Ops Calendar

**Status:** proposed (revision pass 2026-08-18). The kickoff draft claimed "~30 min/month +
two half-days/year". Honestly costed, the real calendar is below — **~1–1.5 h/month plus one
drill day/year**. Understating the budget does not reduce the work; it makes the overflow
disappear silently, and the rituals that get dropped are precisely the ones the durability
claims rest on. Every manual item here is age-tracked via `qmember ritual done <name>` and
alarmed off-box (ADR 0017) — forgetting produces a nag, not a silent gap.

## The ranked survival list

If life happens and you only ever do three things, do these, in this order:

1. **Keep the domain registered** (top up to max term once a year; keep the prepaid balance
   funded). Everything printed on paper depends on it and no backup can fix it.
2. **Confirm the offsite backup is succeeding** (glance at Healthchecks: nightly backup
   green, box usage <70%).
3. **One restore drill per year** — an unverified backup is a rumour.

Everything else below makes the system better; these three keep it alive.

## Recurring

| Cadence | Task | Est. time | Ritual/check name |
|---|---|---|---|
| Continuous (automated) | Nightly backup + forget; nightly metadata restore-to-scratch; on-box healthcheck (RDAP domain expiry, DNS-vs-WAN, disk %, fs_degraded, ritual ages) | 0 (dead-man switched) | `backup-nightly`, `meta-restore`, `healthcheck` |
| Monthly, one sitting (~60–90 min) | `restic check` + `--read-data-subset=n/12`; `qmember verify`; btrfs scrub; review `/healthz`; deliberate update session (`update.sh`, ADR 0012); acknowledge the **monthly alert-path canary** (if it did not arrive, the alert channels are broken — fix that first) | 1–1.5 h | `monthly-session`, `alert-canary-ack` |
| ~6 weeks | Rotate/plug the USB restic disk | 10 min | `usb-rotate` (alarm >45 d) |
| Quarterly | Plain-file leg: rsync from snapshot (no `--delete`), scrub the disk, swap at the relative's | ~1 h + drive | `plain-leg` (>140 d), `plain-leg-verify` |
| Annual | **Restore drill** (bootstrap scratch box → restore → printed-QR scan → disk-pull degraded boot → LUKS envelope passphrase test → full `regenerate --force` timing → DRILL-LOG entry) | 1 day | `drill` (alarm >400 d) |
| Annual | Domain: top up to max term; confirm registrar contacts, lock, prepaid balance | 15 min | `domain-confirmed` (>400 d) |
| Annual | Envelope verification (contents current? successor still knows?) | 30 min | `envelope-verified` (>400 d) |
| Annual | restic prune (privileged key, second machine); full non-incremental plain-leg rewrite; Go toolchain bump + rebuild | 1–2 h | `prune`, `plain-leg-rewrite` |
| Biennial | Distro LTS dist-upgrade, drilled on the scratch box first | half day | (part of drill year) |
| ~5-yearly | Replace the plain-leg disk hardware; review mirror disk ages | 1 h | — |

## Dropped by the revision pass (deliberately — do not reintroduce)

- Weekly `restic check` (folded into the monthly session; the read-data subset covers it).
- Quarterly prune (near-zero space reclaimed on write-once media; now annual).
- Alternate-wrapper drills and the Compose/image pipeline (ADR 0010).
- VPS/Uptime-Kuma upkeep (no VPS in the default architecture — ADR 0017).
- Per-link byte-budget review (coarse egress alarm instead — ADR 0007).
