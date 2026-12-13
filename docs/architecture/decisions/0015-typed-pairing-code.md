# ADR 0015: Device pairing uses an 8-character typed code, not a QR scan (conflict resolution)

**Status:** proposed (amended 2026-10-31: the app now carries a decode-only QR scanner for
"Scan a printed code" — ADR 0020 §6; pairing itself stays a typed code)

> **Amended 2026-12-13 by ADR 0023 (invite links).** The typed code stays, for the owner's
> phones and as a fallback, and is now issued for a chosen member. Invited members pair with a
> long, single-use invite token instead. It reaches them as a link, or as a QR code the server
> renders, which they scan with the phone's camera app; the APK still gets no QR encoder.

## Context

`backend-stack.md` §6 floated QR-based device pairing as "pleasingly on-theme".
`android-app.md` §9.9 pushed back: *scanning* requires a barcode reader dependency in the app
(ML Kit / Play Services scanner / ZXing) — substantial, permanent, and added for an operation
performed roughly once per phone. ADR 0014 already keeps all QR libraries out of the APK.

## Decision

Pairing flow: the admin plane displays a short-lived 8-character code; the owner types it
into the app; the server issues the opaque device token (ADR 0007). No scanner dependency,
ten seconds of typing, once per device.

**The code is specified, not vibes** (revision pass — "8 characters" of digits would be
26 bits on an endpoint every tailnet node can reach): 8 characters from the **Crockford
base32 alphabet** (no `I/L/O/U`) = **40 bits** from `crypto/rand`; **TTL ≤ 10 minutes**;
**single-use**; **≤ 5 attempts** then the code is invalidated; the endpoint is rate-limited.
Tailscale ACLs additionally restrict the admin listener to tagged owner devices (ADR 0009),
so "on the tailnet" alone does not reach the pairing endpoint.

## Consequences

- ~~The APK stays free of any barcode dependency (generation and scanning).~~ Superseded
  2026-10-31 for scanning only: ADR 0020 adds a decode-only scanner (ZXing core, pure Java,
  no ML Kit / Play Services) because resolving printed codes by slug when the printed host is
  gone is worth a permanent dependency in a way that once-per-phone pairing was not.
  Generation stays server-only (ADR 0014). Pairing remains typed — the reasons above
  (short-lived, single-use, rate-limited) are unchanged.
- Pairing codes are short-lived and single-use; they never appear in commits, issues, or test
  fixtures (enforced by the secret-scanning CI check, 02 §2.10).
