# Qmember — Print Checklist (labels are unfixable; this list is why)

**Status:** proposed (revision pass 2026-08-18; revised 2026-10-31: label size comes from
the measured density table in ADR 0003; print ledger replaces the PDF; print gate on offsite
backup; the typed-code fallback `<domain>/c` is part of the label — ADR 0020). A glued-in label is permanent across every
future viewer's phone; the kickoff draft guarded it with a single "scan with a second phone"
line — a sample size of one device family. Linkification of the deliberately uppercased URL
(`HTTPS://…`, ADR 0003 — RFC-legal, density-motivated) is implemented by camera apps of
wildly varying quality, so it is validated once, properly, before anything is glued.

## One-time, before the FIRST production run

On the **real domain**, at **final print size** (from the ADR 0003 table for the domain's
length — e.g. ≈18.5 mm for QR v3, ≈20.5 mm for v4 at 0.5 mm modules, incl. the 4-module
quiet zone), on the real label stock:

| # | Device | Scans? | Linkifies? | Opens + plays? |
|---|---|---|---|---|
| 1 | iOS Camera (current iPhone) | | | |
| 2 | Samsung camera app | | | |
| 3 | One other Android OEM camera (Pixel/Xiaomi/…) | | | |
| 4 | One third-party scanner app | | | |
| 5 | One cheap or ≥5-year-old phone | | | |

- Also test the **human-readable fallback**: photograph the label, type the code at
  `<domain>/c` on a phone, and confirm the check character catches a deliberate typo.
- Also scan with the **owner app's "Scan a printed code"** (once M3 exists), including a test
  label printed on a host that no longer resolves — it must open via the slug (ADR 0020).
- **Fallback decided BEFORE printing, not after a failure is glued in:** if any device fails
  to linkify the uppercased URL, switch to the lowercase URL (byte mode — one QR version
  larger for the same host, per the ADR 0003 table, ≈2 mm more label) and re-run this matrix.
- Record the matrix results in this file (commit it); it is the evidence behind every future
  print run.

## Every production run

1. Print at 100% scale — no "fit to page".
2. **Pigment or laser printing only, never dye inkjet** (glue + 20 years of light).
3. Scan the printed sheet with a second phone before gluing anything.
4. Confirm the print-batch ID was recorded on every printed link (bulk-revocation unit,
   ADR 0007) and the **print ledger** was written: one `labels/<id>/label.json` per label plus
   `labels/batches/<batch>/sheet.html` and SVGs (identical reprints later — ADR 0014).
4b. After gluing, mark each label **glued** with its album and page in the admin UI or app
   (`placement` in `label.json`) — this powers "remove everything in a lost album" and the
   album's back-page index.
4c. Never print a share link (`/S/…`); the print flow refuses them, and they are disposable
   by design (ADR 0020).
5. Group codes: consciously confirm the admin UI's warning — printing a group code shares
   every current and future member of that group with whoever holds the page. After the
   first print the group is **sealed**: later membership changes ask for confirmation
   naming where the code is glued (OQ #21).
5b. The print sheet only offers memories whose originals are confirmed in the **offsite**
   backup (print gate, ADR 0014). If something is missing, wait for the nightly backup.
6. Sensitivity check before gluing: anything you would not want leaving the family via a
   photographed album page should not be printed at all ("keep tailnet-only" is an option).
