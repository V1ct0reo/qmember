# ADR 0014: QR codes are generated server-side by exactly one encoder (conflict resolution)

**Status:** proposed (revised 2026-10-31: the unimplementable "archive the label-sheet PDF"
replaced by a **print ledger** — one `label.json` per physical label; printing gated on a
verified offsite backup; printed groups become sealed; label text carries meaning and a
typeable fallback; the APK gains a decode-only scanner — ADR 0020)

> **Amended 2026-12-24 by ADR 0025:** printed groups are not sealed; codes may be styled within
> fixed limits; the server draws whole labels as SVG; the app may hand them to Android's print
> dialog; the backup gate can be switched off on a test server.

## Context

`backend-stack.md` specified print-ready SVG from a vendored `piglig/go-qr` plus a golden
test (decode the generated code, assert the URL routes). `android-app.md` found the app also
needs QR bitmaps for library/share views and warned that an on-device generator (ZXing) would
be a *second* rendering path that could silently diverge on case, EC level, or quiet zone —
outside the golden test protecting the unfixable printed artifact.

## Decision

- One vendored encoder, in the server, generates **every QR code that ever exists**:
  `GET /api/v1/links/{slug}/qr.svg?ec=Q&size=` for print, and
  `GET /api/v1/links/{slug}/qr.png?px=&ec=` for the app/sharesheet — both from the same
  encoder call. The app caches bitmaps and never generates codes.
- Encoding contract (from ADR 0003): full URL uppercased, alphanumeric mode verified (not
  assumed — not all encoders auto-select it), EC-Q, 4-module quiet zone included in the
  rendered asset.
- Printing stays in the browser (`/admin/print`, `@page` CSS label sheets); the app shares
  URLs as text, never QR images. Every print run records a **print-batch ID** on the printed
  links (bulk revocation unit — ADR 0007).
- **Print ledger instead of a PDF** (revised 2026-10-31 — printing happens in the browser, so
  the server never had a PDF to archive, and a server-side PDF library was rejected in
  `backend-stack.md` §5). When the owner confirms a sheet was printed, the server writes:
  - one **`labels/<label-ULID>/label.json`** per physical label (`qmember/label/v1`,
    `sidecar-schema.md` §3): the **exact encoded string**, the host it carries, the target slug,
    scope (memory | group), the member slugs at print time (manifest), print batch, and later
    its placement (album, page) and status (printed → glued → void/damaged);
  - **`labels/batches/<batch>/sheet.html` + the SVGs** exactly as printed, so a damaged label
    can be reprinted identically decades later.
  The ledger is a sidecar-class file tree: written fsync-ordered, on every backup leg
  including the plain one, rebuilt into SQLite by `reindex`. **`qmember check-printed`**
  resolves every ledgered URL against a given base and must report zero failures after any
  migration, restore or resurrection. This is the answer to "which URLs exist on paper?".
- **Print gate:** a memory or group can be put on a print sheet only after its originals are
  confirmed in the **offsite** backup (`backed_up_at`, the same fact that gates local delete
  in ADR 0013). Printing is the irreversible step; it never happens before the bytes exist
  in two places.
- **Printed groups are sealed:** once a group code has been printed, changing its membership
  requires a confirmation that names where the code is glued ("this code is on page 14 of
  *Family album 2026*; anyone holding that page will now see 4 memories"). The label's
  manifest records what was on paper at print time. Whether printed group membership should
  instead be **frozen** (a later addition needs a new label) is OPEN-QUESTIONS #21.
- **Label layout:** QR code, the hyphen-grouped slug with check character, the typeable
  address `<domain>/c`, and **human text** (title or page caption, date label) — meaning
  lives on the label, not in the slug (ADR 0003). Size from the ADR 0003 density table.
- The golden test decodes generated SVG **and** PNG and asserts the decoded string routes
  through the real mux — the single test most directly protecting printed paper. CI fixtures
  encode a **reserved example domain** (`example.invalid`), never the real one — the real
  domain is runtime config with no compiled-in default (02 §2.10).
- **Pre-print validation is a device matrix, not one scan** (`docs/ops/PRINT-CHECKLIST.md`),
  executed once on the real domain at final print size before the first production run:
  iOS Camera, two Android OEM cameras (Samsung + one other), one third-party scanner app, one
  cheap/old phone. The uppercased-scheme URL (`HTTPS://…`) is RFC-legal but linkification
  quality varies by camera app, and the artifact cannot be reprinted once glued — the
  fallback (lowercase URL at QR version 4, ~33×33, slightly larger label) is decided **before**
  printing, not after. Labels are printed pigment/laser, never dye inkjet (glue + 20 years of
  light).

## Consequences

- No QR **generation** library ships in the APK. Revised 2026-10-31: the APK carries a
  **decode-only** scanner (ZXing core, no Play Services) for "Scan a printed code"
  (ADR 0020 §6); a scanner cannot create a divergent printed artifact, which was this ADR's
  concern.
- A QR rendering bug is fixable in one place, covered by one test, before anything is printed.
- The app needs connectivity once per code to fetch it; cached thereafter (codes never
  change).
