# Resurrection — bringing the archive back after a long outage

**Status:** proposed (2026-10-31, merged from the three review-round explorations in
`explorations/`). The text of §2 is copied into `ARCHIVE-README.txt` at the data root, so it
travels on every backup leg; this file is its source.

**Scenario:** the service has been down for months or years. Someone (the owner, the
successor, a hired helper) has the source code or a backup disk, possibly both, and wants the
old printed QR codes to work again. They may not know Qmember at all.

This differs from `MIGRATION.md` (a planned move by a maintainer who knows the system) and
from the annual drill (a rehearsal with a working original). Here nothing can be assumed
except what is on the disk and in the succession envelope.

---

## 1. What must be true *today* for this to work

Each item is a design obligation with an owner; the drill (ROADMAP M4) checks every one.

| Precondition | Where it is guaranteed |
|---|---|
| Every backup leg carries media + sidecars + `INDEX.csv` + `ARCHIVE-README.txt` + the print ledger `labels/` | ADR 0011 scope; CI asserts `ARCHIVE-README.txt` exists |
| Every backup leg carries the binary **and its buildable source** (`var/releases/<v>/qmember-src.tar.gz`, vendored, offline-buildable) | ADR 0011 "Source travels with the data" |
| A server can run from the data alone: `qmember serve --viewer-only` needs no DB, secrets, Tailscale or ffmpeg | ADR 0009 process split; CI cold-start test |
| The slug is the identity; any host can serve any printed slug; `/c` resolves typed codes | ADR 0020 |
| Which URLs exist on paper is recorded (`labels/*.json`), and `check-printed` verifies them | ADR 0014 print ledger |
| The successor can reach the registrar and the restic password (envelope, third location) | ADRs 0002, 0019; OPEN-QUESTIONS #17 |
| The successor has **proven** registrar access within the last year (annual drill: they log in and change a TXT record; healthcheck verifies it) | ROADMAP M4; `successor_dns_verified_age_days` |
| An admin password can be reset without the old DB | `qmember admin reset-password` (CLI, local only) |

## 2. The procedure (this section goes into `ARCHIVE-README.txt`)

**Step 0 — the domain first, before anything else.** Look up the domain from the label (or
`ARCHIVE-README.txt`) with any RDAP/WHOIS service.
- Registered to the family → continue.
- Expired but in grace/redemption → renew it **now** through the registrar account in the
  envelope. This is the only step that can become impossible by waiting.
- Lost to someone else → old codes can no longer open in a browser. Continue anyway: the
  archive will be served at a new address, the owner's app resolves scanned codes by slug,
  and anyone can type the printed code at `<new-address>/c` (ADR 0020).

**Step 1 — find a data copy.** In order of preference: the old box's disks; the relative's
plain-file disk; the rotated USB restic disk; the offsite restic repository (only if it was
still paid for). Read `ARCHIVE-README.txt` at the root of whatever you found.

**Step 2 — make it readable.** Plain-file disk: mount it (filesystem and passphrase per
OPEN-QUESTIONS #6; passphrase in the disk case or envelope). Restic disk/repo: restore with
the static `restic` binary shipped on the plain disk and the password from the envelope:
`restic -r <repo> restore latest --target /srv/qmember`.

**Step 3 — verify before trusting.** `sha256sum -c SHA256SUMS` (plain leg) or
`qmember verify` (re-hashes every original against its sidecar). Expect zero mismatches.
Spot-check that a memory known to be removed is still marked `removed` in its `memory.json`.

**Step 4 — get a runnable server**, in this order:
1. the prebuilt binary in `var/releases/<latest>/` (static, Linux amd64/arm64);
2. if it no longer runs: `tar xf qmember-src.tar.gz && go build -mod=vendor ./cmd/qmember`
   (needs only a Go toolchain; see `BUILD.txt`);
3. if neither works in your decade: the two frozen contracts, `docs/architecture/sidecar-schema.md`
   and the URL scheme (`/M/<SLUG>`, `/G/<SLUG>`), are small enough to reimplement a read-only
   server in an afternoon; `INDEX.csv` alone lets a person play files by hand.

**Step 5 — serve read-only, locally.**
`qmember serve --viewer-only --data /srv/qmember --listen 127.0.0.1:8080`.
Test: `GET /M/<slug from INDEX.csv>` → 200; a `Range:` request → 206; a removed slug →
notice page, no bytes; `qmember check-printed --base http://127.0.0.1:8080` → 0 failures.

**Step 6 — expose it.** Any machine with a public IPv4 and HTTPS. Printed codes say `HTTPS`
and browsers have seen HSTS, so plain HTTP will not work. Use any reverse proxy with an
automatic certificate (a two-line Caddyfile), or `serve` behind the documented Caddy setup.

**Step 7 — point the address.** If the domain survived: set its A/AAAA record to the new
host (low TTL). Add every host in `ARCHIVE-README.txt`'s "printed hosts" list. If it did
not: publish the new address to the family (letter, family chat, the label's fallback line).

**Step 8 — prove the promise, not the process.** Scan a real printed album code with a phone
on mobile data (not home Wi-Fi), including one group code and one iPhone. Run
`qmember check-printed` against the public address.

**Step 9 — re-arm before relaxing.** Make a second copy immediately, then set up a new
offsite backup and a new envelope, and only then restore the admin plane (`qmember serve
--plane=admin`, Tailscale, `qmember admin reset-password`). Write the event into
`DRILL-LOG.md`. Without this you are one careless year from repeating the outage.

## 3. What does *not* come back, by design

- **Share links** (`/S/…`) — disposable by design, SQLite only (ADR 0020 §5).
- Paired devices and sessions — re-pair; the app holds no unique data.
- Printed codes whose host was lost to a third party — they work only through the app or
  `/c` at the new address.
