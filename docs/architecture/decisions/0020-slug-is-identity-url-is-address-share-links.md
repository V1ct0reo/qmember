# ADR 0020: The slug is the identity, the printed URL is its best-known address; share links are separate and disposable

**Status:** proposed (owner direction 2026-10-31, recorded in `docs/FEEDBACK.json`;
amends ADRs 0002, 0003, 0007, 0009, 0014, 0015; open sub-decisions are OPEN-QUESTIONS #19 and #20)

## Context

The kickoff design treated "the printed URL" as one indivisible thing: domain + `/M/` +
slug, with the domain as co-equal part of the artifact. The 2026-10-31 review round (three
independent explorations, `explorations/`) and the owner's direction separated three concerns
that were tangled together:

1. **Identity:** which memory or group a printed code means. That must never change.
2. **Address:** where, today, a browser can fetch it. That can change, and over 20 years
   it probably will.
3. **Sharing:** sending a memory to someone digitally ("like a Dropbox link"). That should be
   easy, revocable, and allowed to expire, which printed codes must never do (ADR 0007).

The owner rejected an app-only scheme: a printed QR code must stay a **real link any phone
camera opens in any browser**, with no app, account or login. (No exploration proposed
app-only; DeepSeek's "slug-first label" kept the full URL in the QR code too.) The owner also
wants the system to survive the case where the domain is gone but the data and the code
survive: the slug alone, recovered from the printed code, must be enough to find the memory
again.

Comparing the two bad cases: **losing the domain** breaks the browser path for every
printed code until the domain is regained. **Losing the app** is close to certain over 20
years: Android API churn, signing keys, distribution rules (OPEN-QUESTIONS #14). So the app
may add convenience but must never be load-bearing.

## Decision

### 1. Identity: the slug

- The slug (`YYYYMMDD-` + 60 random bits in Crockford base32 + 1 Luhn-mod-32 check char,
  e.g. `20261212-7Q2M9XHP4RT0M`: ADR 0003) is
  the permanent identity of a memory or group. It lives in the sidecar (ADR 0005), so it
  survives total DB loss.
- **A printed code is fully identified by its slug.** Whatever host appears in the QR code,
  any Qmember server holding the data can resolve the slug.
- A decoded QR string is recognised as a Qmember code purely by shape:
  `^HTTPS?://[^/]+/(M|G)/([0-9]{8})-?([0-9A-HJKMNP-TV-Z]{13})$` after uppercasing, **plus a
  valid check character** (ADR 0003). The host is not part of the match. That rule is frozen alongside
  the URL path shape (ADR 0002) and is written into `ARCHIVE-README.txt`.
- Slugs carry **a readable date and nothing else**: no name, place or title (owner decision
  2026-12-12, OPEN-QUESTIONS #19; reasoning and guessing budget in ADR 0003).

### 2. Address: the printed host is a best guess, and a permanent commitment

- QR codes keep encoding a complete URL, `HTTPS://<HOST>/M/<SLUG>` (`/G/` for groups), so
  any phone camera opens it with no app.
- The server answers `/M/` and `/G/` on **every hostname it has ever printed**. Config holds
  `printed_hosts = [...]`, and the print ledger (ADR 0014, `label.json`) records which host
  each physical label carries. `qmember check-printed` resolves every ledgered URL and must
  report zero failures after any migration, rebuild or resurrection (a removed memory
  serving its notice page counts as a pass: the code resolves as intended).
- **Every host that is ever printed becomes a 20-year commitment.** A lapsed hostname gets
  re-registered: the labels then point at a stranger, who also collects valid slugs from
  their request log. Whether album labels may nevertheless be printed on an interim host
  (home-server DDNS name, free subdomain, rented VPS name) is **open: OPEN-QUESTIONS #20**.
  *Architect's recommendation pending that answer:* print album labels only on a host the
  owner intends to keep forever (ADR 0002 lifecycle), and use temporary hosts for share
  links and test prints only. The mechanisms in this ADR work either way: `printed_hosts`
  and the ledger track whatever was printed.
- Domain length is a label-size cost, not a hard limit (ADR 0003 density table): with the
  22-character dated slug, hosts of up to 14 characters fit QR version 3, up to 34 fit
  version 4 (about 2 mm wider at the same module size).

### 3. Resolution paths for a printed code, ordered by how much still works

| What still works | How a code is resolved |
|---|---|
| Printed domain alive | Any phone camera → browser → `/M/<SLUG>`. No app. **The normal case.** |
| Domain lost, server alive at a new address | **Owner app / paired devices:** scan the code; the app extracts the slug, ignores the host and asks its configured server. **Anyone else:** open the family's current address and type the printed human-readable code at `/c` (typed-code route, below). |
| Server lost, data copy survives | `qmember serve --viewer-only --data <dir>` on any machine (ADR 0009) serves every slug from the sidecars, with no DB, secrets, Tailscale or ffmpeg. Then the two rows above apply again. |
| Nothing runs | `INDEX.csv` on every backup leg maps slug → file; a person plays the file directly. |

### 4. The typed-code route `/c` (public viewer plane)

- `GET /c` shows one input and one button. `GET /c?code=<typed>` normalises the input
  (uppercase, strip hyphens and spaces, map the Crockford look-alikes `O`→`0` and `I`/`L`→`1`),
  validates the check character, and answers `303` to `/M/<SLUG>` or `/G/<SLUG>`.
  Unknown or invalid codes get the friendly "this code looks mistyped" page. The rate limit
  on slug misses applies (ADR 0007). `/c` resolves memory and group slugs only, never share
  tokens (a share is not something a person types from paper). The query string carries a
  full slug, so the logging rule (ADR 0007) elides it.
- The public plane stays **GET-only**. The CSP keeps `form-action 'none'` everywhere except
  `/` and `/c`, which get `form-action 'self'` for this one GET form.
- `/` is defined (it was undefined): a calm page saying what this site is, with the
  typed-code form. It contains no listing, no search and no names.

### 5. Share links: separate, revocable, allowed to expire, not durable

- Created from the app or the admin UI for one memory or one group: `HTTPS://<SHARE-HOST>/S/<TOKEN>`,
  where the token is a separate random value (24 Crockford characters = 120 bits + check, no
  date: ADR 0003). **The
  printed slug is never sent as a share link**, so revoking or expiring a share never
  touches a glued label.
- **Who created it is recorded:** each share stores the creating device (or `admin`).
  Revoking a paired device revokes every share it created. This is a deliberate, stated
  widening of ADR 0007's "a lost phone cannot damage the archive": a stolen, still-paired
  phone *can* create public links (it still cannot delete memories or change link state),
  so the admin UI lists active shares by device and device revocation is the remedy.
- Options per share: expiry (none, 7 days, 30 days, 1 year), revoke at any time, optional note
  ("for Aunt Inge").
- **The same link-state middleware governs `/S/`** (ADR 0007): a removed memory stops serving
  bytes through every share link. Expired or revoked shares render a neutral "this link has
  expired" page. All leak-hygiene headers apply (no-referrer, noindex, no OpenGraph).
- **Share host is configurable and may differ from the printed host.** It can be the main
  domain, a home-server public URL, or a later cloud host. Each extra host needs its own TLS
  path: the lego DNS-01 token covers one zone (ADR 0009), so a share host in another zone
  means another scoped token, or HTTP-01 for that name only. Each extra name is listed in
  config and monitored for certificate expiry (ADR 0017).
- **Share links are explicitly not durable.** They live in SQLite only, not in sidecars, and
  do not survive a DB-less restore. That's acceptable by definition; it is written into
  `ARCHIVE-README.txt` so nobody prints one by mistake. The admin print flow refuses
  `/S/` URLs.

### 6. The app: convenience, never load-bearing

- The owner's app (and later any granted uploader's device, OPEN-QUESTIONS #12) gets
  **"Scan a printed code"**: it decodes a QR code, applies the recognition rule from §1,
  and opens the memory from its configured server, whatever host the label carries.
  The same screen accepts a typed code.
- This reverses the kickoff's "no barcode library in the APK" rule (ADRs 0014, 0015). The
  objection was a dependency on ML Kit / Google Play Services. The amendment is
  **ZXing core** (Apache-2.0, pure Java, decode-only, no Play Services) behind CameraX.
  QR **generation** stays server-only (ADR 0014); pairing stays a typed code (ADR 0015).
- Every function the app offers for viewing also exists in the browser (the viewer page
  plus `/c`), so losing the app loses no access.

## Consequences

- Domain loss turns from "every printed code is a dead end" into "printed codes need the
  app or a typed code at the new address". Still bad, and still the reason for ADR 0002's
  strict lifecycle, but no longer total.
- The QR code stays as shareable as a Dropbox link while the domain lives, which was the
  owner's requirement.
- New surface: one GET route (`/c`), one GET route family (`/S/`), one SQLite table
  (shares), one config list (`printed_hosts`), one CLI command (`check-printed`) and one
  decode dependency in the APK. Tests: the recognition rule against hosts it has never seen;
  `/S/` in the full link-state × sub-route matrix; expired and revoked shares serve no bytes;
  `/c` normalisation and checksum vectors.
- Rejected: **app-only codes** (no browser path; app rot is near-certain); **printing share
  links** (they are disposable by design); **a non-URL payload such as `QM:<slug>`** (phone
  cameras show it as text, not a link); **semantic slugs** (ADR 0003).
