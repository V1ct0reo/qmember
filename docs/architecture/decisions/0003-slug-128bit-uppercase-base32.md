# ADR 0003: Slug format — 128 bits, uppercase base32, +1 checksum char (conflict resolution)

**Status:** proposed

## Context

Two research tracks disagreed. `existing-solutions.md` recommended ~8–10 random characters
(Crockford-style) for QR density; `backend-stack.md` measured actual QR encodings with a real
encoder and found that at EC-Q, a 44-char uppercased URL (128-bit slug + checksum) and a
34-char one (80-bit) both land in QR **version 3 (29×29 modules)** — density does not
distinguish them. Uppercasing the whole URL moves the QR into alphanumeric mode and saves one
version (29×29 vs 33×33), a measured, load-bearing gain for a 15–20 mm printed code.

## Decision

Adopt the measured design: **128 bits from `crypto/rand`, RFC 4648 base32 unpadded uppercase
(26 chars) + 1 checksum character = 27 chars.** The entire printed URL is uppercased. EC level
Q. A 4-module quiet zone is reserved as label width. The resolver normalises case and strips
hyphens **before** mux dispatch (Go's `ServeMux` matches path literals byte-for-byte, so an
un-normalised `/M/…` would 404 on every printed code). The human-readable fallback prints the
slug hyphen-grouped.

The `existing-solutions.md` short-code recommendation is **superseded**: it was reasoned from
QR-version tables without measuring EC-Q behaviour; the measurement shows full entropy is
free, so there is no reason to trade away brute-force immunity (128-bit makes slug guessing a
non-risk and lets the public plane skip WAF-class defenses entirely).

## Consequences

- Required tests: golden test decoding the generated QR and asserting the URL routes; a test
  that `GET /M/<UPPERCASE-SLUG>` resolves; checksum-validation test.
- Slugs are never reused, never freed, and are stored in the sidecar (ADR 0005) so
  QR → file survives total DB loss.
- Codes are not human-memorable — irrelevant; they are scanned or typed once from the printed
  fallback, aided by the checksum character.
