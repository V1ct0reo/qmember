# ADR 0003: Slug format — readable date + 60 random bits, Crockford base32, +1 check char

**Status:** accepted (owner decision 2026-12-12, OPEN-QUESTIONS #19: the slug carries a
readable date and a generated identifier. This replaces the 2026-10-31 "opaque 128-bit" design,
which had never been printed or implemented. The reasoning for that design is kept under
"History" below.)

## Context

The slug is the permanent identity of a printed code (ADR 0020). It sits inside the QR code
(`HTTPS://<HOST>/M/<SLUG>`), is printed as human-readable text under it, and is the only
thing that keeps an unlisted memory private: whoever holds it can view (ADR 0007).

The owner wants a part of it a person can read: the date of the memory, then a generated
identifier. They accept that the date tells an observer roughly when a memory is from. The
open design questions were how long the generated part must be (enough codes, never guessed)
and whether a longer slug costs label size.

## Decision

### Shape

```
YYYYMMDD-RRRRRRRRRRRRC        e.g.  20261212-7Q2M9XHP4RT0M
└ date ┘ └ 12 random ┘└ check
```

- **Date (8 digits):** the memory's recorded date as known when the slug is minted, from the
  sidecar's `recorded_at` at its `recorded_at_precision` (sidecar-schema §1), in the
  timestamp's own local date, not UTC. Unknown parts are zeros: `"month"` precision →
  `YYYYMM00`, `"year"` and `"decade"` → `YYYY0000` (the earliest plausible year), no
  usable date at all → `00000000`. For a group (album page), the date of its earliest member
  at minting time; for an empty group, today.
- **Random (12 characters):** 60 bits from `crypto/rand`, encoded in **Crockford base32**
  (`0123456789ABCDEFGHJKMNPQRSTVWXYZ`: no `I`, `L`, `O`, `U`). It's the same alphabet as the
  ULIDs the server already uses, and its digits mean the date and the random part share one
  alphabet.
- **Check (1 character):** Luhn mod 32 over all 20 date+random symbols (below). It catches
  typing mistakes in the date too.
- **Hyphen:** printed and encoded after the date for readability. It is not part of the
  identity: resolvers strip hyphens, so `20261212-7Q2M9XHP4RT0M` and `202612127Q2M9XHP4RT0M`
  are the same slug. The canonical stored form (sidecar `slug`) includes the hyphen.
- The whole printed URL is uppercased (QR alphanumeric mode; `-` is in that set). EC level Q.
  A 4-module quiet zone is reserved as label width. The resolver normalises case and
  Crockford look-alikes (`O`→`0`, `I`/`L`→`1`) and strips hyphens and spaces **before** mux
  dispatch. Go's `ServeMux` matches path literals byte for byte, so an un-normalised `/M/…`
  would 404 on every printed code.

### When a slug becomes permanent

A slug is minted when its memory or group is created. **Until the slug first appears on a
printed label (print ledger, ADR 0014; for groups, `sealed_at`), correcting the memory's
date re-mints it** with the new date and new random characters. Nothing durable references
it yet: share links carry their own tokens (ADR 0020 §5). From the first print onward the
slug is frozen forever. A date corrected later changes the sidecar and the viewer page, never
the printed code. The date in a slug is therefore a hint, recorded as "what we believed at
print time"; the sidecar is authoritative.

Slugs are never reused and never freed. A re-minted, never-printed slug simply stops
resolving.

### How long the random part must be

Uniqueness is not the constraint. 60 bits gives about 10¹⁸ codes **per date**; even 8 random
characters would give a trillion a day. What a printed archive can hold is limited by disk
(OPEN-QUESTIONS #9 and #15: low hundreds of memories, roughly 2× their original size with
web copies), never by the code space.

**Guessing is the constraint.** The viewer plane has no login, so the random part is the
lock. The model is worst case: an attacker who knows the exact date of an event that
produced 5 memories, sustained for years against the public plane.

| Random chars | Bits | Years to first hit at 100 guesses/s | at 1000/s | Slug length (with hyphen) |
|---|---|---|---|---|
| 8 | 40 | 70 | **7** (too weak) | 18 |
| 10 | 50 | 71 000 | 7 100 | 20 |
| **12** | **60** | **73 million** | **7 million** | **22** |
| 14 | 70 | 75 billion | 7.5 billion | 24 |

12 characters is the decision. 10 would be defensible, but the label measurements below show
the extra two characters are free. The rate limit on slug misses (ADR 0007) and the
off-box alert on miss bursts (ADR 0017) push the real attack rate far below these numbers.

### Label size: shorter than the old design

Measured with `segno` 1.6.6, EC-Q, payload `HTTPS://<HOST>/M/<SLUG>`. Width includes the
4-module quiet zone at a 0.5 mm module:

| Host length | Old 27-char opaque slug | **New 22-char dated slug** |
|---|---|---|
| ≤ 9 chars (e.g. `QMB.DE`) | v3, 29×29 → 18.5 mm | **v3 → 18.5 mm** |
| 10–14 chars (e.g. `QMEMBER.DE`) | v4, 33×33 → 20.5 mm | **v3 → 18.5 mm** |
| 15–34 chars (e.g. `QMEMBER.DUCKDNS.ORG`) | v4 → 20.5 mm | v4 → 20.5 mm |

So a domain of up to 14 characters gets the smallest label class. The device matrix in
`docs/ops/PRINT-CHECKLIST.md` settles the final module size; the label layout takes the
version from this table once the domain is known (OPEN-QUESTIONS #1). Lowercase byte-mode
codes are one to two versions larger, which is why the URL stays uppercase.

### Checksum: Luhn mod 32 over the Crockford alphabet

- Code point = position in `0123456789ABCDEFGHJKMNPQRSTVWXYZ` (`0`=0 … `Z`=31), N = 32.
- **Luhn mod N**: walk the 20 data symbols (hyphen removed) from the right; double the code
  point of the rightmost and every second one after it; for each value v add
  `v / 32 + v % 32`; the check code point is `(32 − sum % 32) % 32`. Validating all 21
  symbols (doubling starts at the second from the right) gives `sum % 32 == 0`.
- Verified exhaustively: it detects **every single-symbol substitution** and **every
  adjacent transposition except `0Z` ↔ `Z0`** (code points 0 and 31, the same blind spot as
  Luhn mod 10's `09` ↔ `90`). The miss is harmless: a mistyped code practically never lands
  on another real slug; it just gets "unknown code" instead of "looks mistyped".
- **Test vectors** (frozen; CI must reproduce them):

  | 20 data symbols (shown with hyphen) | check | full slug |
  |---|---|---|
  | `20261212-000000000000` | `6` | `20261212-0000000000006` |
  | `20261212-ZZZZZZZZZZZZ` | `J` | `20261212-ZZZZZZZZZZZZJ` |
  | `20261212-7Q2M9XHP4RT0` | `M` | `20261212-7Q2M9XHP4RT0M` (the schema example) |
  | `19870600-4K8D2W5NB3XG` | `4` | `19870600-4K8D2W5NB3XG4` (month precision) |
  | `19870000-M1RZ6T0Q9HCE` | `C` | `19870000-M1RZ6T0Q9HCEC` (year precision) |
  | `20261212-0Z2M9XHP4RT0` | `B` | `20261212-0Z2M9XHP4RT0B`. The known miss: `20261212-Z02M9XHP4RT0B` also validates. CI asserts this so nobody "fixes" the algorithm silently. |

- Resolvers look a slug up by all 21 symbols. The check character is for **typed** input
  (`/c`, ADR 0020) and for recognising a scanned code as Qmember's. A scanned code with a
  bad check character is still looked up; it just gets no "looks mistyped" hint.

### Recognition pattern (frozen with the URL shape, ADR 0002/0020)

After uppercasing: `^HTTPS?://[^/]+/(M|G)/([0-9]{8})-?([0-9A-HJKMNP-TV-Z]{13})$` with a
valid check character. The host is not part of the match.

### Share-link tokens

Share links (`/S/<TOKEN>`, ADR 0020 §5) are never printed and never typed, so they carry no
date: **24 random Crockford characters (120 bits) + 1 check character**. Same alphabet and
checksum, different length, so a token can never be confused with a slug.

## Consequences

- Required tests: golden test decoding the generated QR and asserting the URL routes;
  `GET /M/<UPPERCASE-SLUG>` resolves, with and without the hyphen; the checksum vectors
  above; typed-input normalisation (`/c`, ADR 0020); date derivation for each
  `recorded_at_precision`; re-mint allowed before the first print and refused after it.
- Slugs are stored in the sidecar (ADR 0005), so QR → file survives total DB loss.
- The date leaks roughly when a memory is from wherever a URL travels (messenger, browser
  history, a photo of the label). The owner accepted this explicitly. Names, places and
  titles never enter the slug.
- Codes are not memorable, but they are readable: a person holding a label can tell which
  year it belongs to before scanning.

## History

- **2026-08-18 to 2026-10-31 (superseded):** 128 random bits, RFC 4648 base32, 26 + 1
  characters, explicitly opaque. The argument was that any meaning lowers entropy and leaks
  information, and that the 128-bit length cost no label size. The owner chose a readable
  date instead. The new design keeps 60 random bits, which the brute-force table shows is
  ample, and turns out to make labels *smaller* for 10–14-character domains.
- The `existing-solutions.md` research suggested ~8–10 random characters. The table above
  shows why the random part alone stays at 12: the date narrows the search, so it adds no
  entropy against an attacker who knows when an event happened.
