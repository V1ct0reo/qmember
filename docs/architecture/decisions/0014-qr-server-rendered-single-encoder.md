# ADR 0014: QR codes are generated server-side by exactly one encoder (conflict resolution)

**Status:** proposed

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
  links (bulk revocation unit — ADR 0007), and the generated label-sheet PDF is archived into
  the data root so a damaged label can be reprinted identically decades later.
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

- No barcode/QR library ships in the APK at all.
- A QR rendering bug is fixable in one place, covered by one test, before anything is printed.
- The app needs connectivity once per code to fetch it; cached thereafter (codes never
  change).
