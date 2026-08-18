# q-memb-r — Print Checklist (labels are unfixable; this list is why)

**Status:** proposed (revision pass 2026-08-18). A glued-in label is permanent across every
future viewer's phone; the kickoff draft guarded it with a single "scan with a second phone"
line — a sample size of one device family. Linkification of the deliberately uppercased URL
(`HTTPS://…`, ADR 0003 — RFC-legal, density-motivated) is implemented by camera apps of
wildly varying quality, so it is validated once, properly, before anything is glued.

## One-time, before the FIRST production run

On the **real domain**, at **final print size** (≥20 mm incl. 4-module quiet zone), on the
real label stock:

| # | Device | Scans? | Linkifies? | Opens + plays? |
|---|---|---|---|---|
| 1 | iOS Camera (current iPhone) | | | |
| 2 | Samsung camera app | | | |
| 3 | One other Android OEM camera (Pixel/Xiaomi/…) | | | |
| 4 | One third-party scanner app | | | |
| 5 | One cheap or ≥5-year-old phone | | | |

- Also scan the **human-readable fallback**: photograph the label, confirm the code is
  legible and typeable with the checksum catching a deliberate typo.
- **Fallback decided BEFORE printing, not after a failure is glued in:** if any device fails
  to linkify the uppercased URL, switch to lowercase URL at QR version 4 (~33×33) with a
  slightly larger label — and re-run this matrix.
- Record the matrix results in this file (commit it); it is the evidence behind every future
  print run.

## Every production run

1. Print at 100% scale — no "fit to page".
2. **Pigment or laser printing only, never dye inkjet** (glue + 20 years of light).
3. Scan the printed sheet with a second phone before gluing anything.
4. Confirm the print-batch ID was recorded on every printed link (bulk-revocation unit,
   ADR 0007) and the label-sheet PDF was archived into the data root (identical reprints
   later).
5. Group codes: consciously confirm the admin UI's warning — printing a group code shares
   every current and future member of that group with whoever holds the page.
6. Sensitivity check before gluing: anything you would not want leaving the family via a
   photographed album page should not be printed at all ("keep tailnet-only" is an option).
