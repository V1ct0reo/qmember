# ADR 0003: Slug format — 128 bits, uppercase base32, +1 checksum char (conflict resolution)

**Status:** proposed (revised 2026-10-31: checksum algorithm specified with test vectors;
density re-measured and stated as a label-size trade-off rather than a domain-length limit;
"opaque, not semantic" made explicit, owner confirmation is OPEN-QUESTIONS #19; slug role
reframed as *the* identity of a printed code, ADR 0020)

## Context

Two research tracks disagreed. `existing-solutions.md` recommended ~8–10 random characters
(Crockford-style) for QR density; `backend-stack.md` measured actual QR encodings with a real
encoder and found that at EC-Q, a 44-char uppercased URL (128-bit slug + checksum) and a
34-char one (80-bit) both land in QR **version 3 (29×29 modules)** — density does not
distinguish them. Uppercasing the whole URL moves the QR into alphanumeric mode and saves one
version (29×29 vs 33×33), a measured, load-bearing gain for a 15–20 mm printed code.

The 2026-10-31 review round found three gaps: the checksum character had no specified
algorithm (a reimplementation in 2040 could reject valid printed codes); the worked example
slug in `sidecar-schema.md` used characters (`0`, `8`, `9`) that RFC 4648 base32 does not
contain; and the version-3 claim silently assumed a host of ≤ 9 characters, which no document
stated.

## Decision

Adopt the measured design: **128 bits from `crypto/rand`, RFC 4648 base32 unpadded uppercase
(26 chars) + 1 checksum character = 27 chars.** The entire printed URL is uppercased. EC level
Q. A 4-module quiet zone is reserved as label width. The resolver normalises case and strips
hyphens **before** mux dispatch (Go's `ServeMux` matches path literals byte-for-byte, so an
un-normalised `/M/…` would 404 on every printed code). The human-readable fallback prints the
slug hyphen-grouped.

### Checksum: Luhn mod 32 over the RFC 4648 alphabet

- Alphabet `ABCDEFGHIJKLMNOPQRSTUVWXYZ234567`, code point = index (A=0 … 7=31), N = 32.
- **Luhn mod N**: walk the 26 data characters from the right; double the code point of the
  rightmost and every second one after it; for each value v, add `v / 32 + v % 32`; the check
  code point is `(32 − sum % 32) % 32`. Validation of all 27 characters (with the doubling
  starting at the second-from-right) yields `sum % 32 == 0`.
- It detects **every single-character substitution** and **every adjacent transposition
  except `A7` ↔ `7A`** (code points 0 and 31 — the same blind spot as Luhn mod 10's
  `09` ↔ `90`). Verified exhaustively over all 32×32 ordered pairs at both doubling
  parities; that pair is the only miss. Linear mod-32 schemes cannot do better without extra
  symbols (Crockford's mod 37 needs 5 more), and a Damm check would need a 32×32 quasigroup
  table frozen into the spec — not worth it for a typing aid. The miss is harmless in
  practice: a mistyped code never lands on another real slug (128-bit space), it just gets
  "unknown code" instead of "looks mistyped".
- **Test vectors** (frozen; CI must reproduce them):

  | 26 data characters | check | full slug |
  |---|---|---|
  | `AAAAAAAAAAAAAAAAAAAAAAAAAA` | `A` | `AAAAAAAAAAAAAAAAAAAAAAAAAAA` |
  | `ABCDEFGHIJKLMNOPQRSTUVWXYZ` | `N` | `ABCDEFGHIJKLMNOPQRSTUVWXYZN` |
  | `77777777777777777777777777` | `2` | `777777777777777777777777772` |
  | `JYJTORGZDXOHLSYTT62HEE2R46` | `V` | `JYJTORGZDXOHLSYTT62HEE2R46V` (the schema example) |
  | `A7JTORGZDXOHLSYTT62HEE2R46` | `Q` | `A7JTORGZDXOHLSYTT62HEE2R46Q` — and the known miss: `7AJTORGZDXOHLSYTT62HEE2R46Q` also validates (CI asserts this, so nobody "fixes" the algorithm silently) |

- Resolvers look the slug up by all 27 characters. The check character is for **typed**
  input (`/c`, ADR 0020) and for recognising a scanned code as Qmember's. A scanned code
  with a bad check character is still looked up; it just gets no "looks mistyped" hint.

### Density is a label-size trade-off, not a domain-length limit

A QR code can hold thousands of characters. On a 15–25 mm label the real constraint is
module size: every extra character eventually adds a version (+4 modules per side), and at a
fixed label width that shrinks every module. Measured with `segno` (EC-Q, 27-char slug,
payload `HTTPS://<HOST>/M/<SLUG>`), printed width including the 4-module quiet zone at a
0.5 mm module:

| Host length | Uppercase (alphanumeric mode) | Lowercase fallback (byte mode) |
|---|---|---|
| 1–8 chars | v3, 29×29 → **18.5 mm** | v4, 33×33 → 20.5 mm |
| 9 chars | v3 → 18.5 mm | v5, 37×37 → 22.5 mm |
| 10–22 chars | v4 → **20.5 mm** | v5 → 22.5 mm |
| 23–29 chars | v4 → 20.5 mm | v6, 41×41 → 24.5 mm |
| 30–49 chars | v5 → 22.5 mm | v6–v8 → 24.5–28.5 mm |

So `QMB.DE` (6) fits v3, and `QMEMBER.DE` (10) or `QMEMBER.DUCKDNS.ORG` (19) fit v4, about
2 mm wider. A shorter domain buys a smaller sticker, nothing more. The device matrix in
`docs/ops/PRINT-CHECKLIST.md` settles the final module size; the label layout takes the
version from this table once the domain is known (OPEN-QUESTIONS #1).

### Opaque, not semantic

The slug carries **no meaning**: no date, no name, no album number, no sequence.

- It is the capability: whoever holds the URL can view (ADR 0007). Any meaningful part
  reduces entropy, becomes guessable or enumerable (a date prefix narrows the space for
  anyone who knows roughly when something was recorded), and leaks information wherever the
  URL travels (messengers, browser history, a photo of the label).
- Meaning rots and errs. A wrong date in a key can never be corrected on glued paper; a
  wrong date in the sidecar is a one-line edit.
- Meaning already has better homes: the sidecar (`title`, `recorded_at`, `date_label`,
  `people`), the internal ULID directory name (time-sortable, never printed), and the
  **printed label text next to the code** (title, date, album page), which is free and costs
  no QR modules.

The owner's confirmation is OPEN-QUESTIONS #19.

The `existing-solutions.md` short-code recommendation is **superseded**: it was reasoned from
QR-version tables without measuring EC-Q behaviour; the measurement shows full entropy is
free, so there is no reason to trade away brute-force immunity (128-bit makes slug guessing a
non-risk and lets the public plane skip WAF-class defenses entirely).

## Consequences

- Required tests: golden test decoding the generated QR and asserting the URL routes; a test
  that `GET /M/<UPPERCASE-SLUG>` resolves; checksum test vectors above; typed-input
  normalisation (`/c`, ADR 0020).
- Slugs are never reused, never freed, and are stored in the sidecar (ADR 0005) so
  QR → file survives total DB loss.
- The same format (27 chars, same checksum) is used for share-link tokens (`/S/`,
  ADR 0020), which are separate values from slugs.
- Codes are not human-memorable — irrelevant; they are scanned or typed once from the printed
  fallback, aided by the checksum character.
