# ADR 0002: Own the printed URL scheme — dedicated domain, `/m/<SLUG>`, no third-party naming

**Status:** proposed (domain purchase itself is an owner decision — see OPEN-QUESTIONS #1;
revised 2026-08-18: domain lifecycle upgraded from one-time registration to a monitored,
succession-covered process; revised 2026-10-31: the slug, not the domain, is the identity
of a printed code — the domain is its best-known address, every printed host is a permanent
commitment, and the label fallback is a typeable URL plus `/c` — ADR 0020)

## Context

Printed QR codes cannot be reprinted. The URL they encode is the only immutable artifact in
the system, so whoever controls its hostname controls the archive's addressability for
decades. Third-party options all fail: URL shorteners and "dynamic QR" services have worse
survival odds than our own domain; Tailscale Funnel serves on `*.ts.net`; pre-signed object
URLs cap at 7 days; adopted apps' link schemes die with the app (ADR 0001). ccTLDs carry
geopolitical risk; novelty gTLD registries are small businesses.

The revision pass fixed a decay the original missed: "max-term registration plus auto-renew"
is a one-time act — a 10-year .com bought in 2026 is a 1-year .com in 2035, so the runway
shrinks monotonically toward exactly the decade where neglect is most likely; auto-renew is
one expired card away from silence; and a **lapsed domain gets re-registered**, so every
printed QR in every album then points at a squatter or malware — strictly worse than a dead
link. Registration expiry was also the one failure the monitoring ADR did not watch, and the
succession envelope carried the restic password but no registrar access — a successor could
restore the archive and still lose everything the paper can reach.

## Decision

- QR codes encode `HTTPS://<own-short-domain>/M/<SLUG>` (fully uppercased — ADR 0003),
  resolved only by our own code. `/g/<SLUG>` for groups.
- Short `.com`/`.net`/`.org`, **non-identifying name** (no surname, no "memories-of-…" — CT
  logs publish it forever; OPEN-QUESTIONS #1), registrar with a DNS API supporting **scoped
  API tokens** (one zone — the token does DDNS and DNS-01 and must not be able to transfer
  the domain).
- **Registration runway is maintained, not set once:** an annual **top-up back to the
  registrar maximum** (~€10–15/yr) so the runway never drops below ~9 years — a decade of
  total neglect becomes survivable. Auto-renew stays on as backstop, backed by a **prepaid
  registrar balance**, not only a stored card.
- **Expiry is monitored:** the on-box healthcheck queries RDAP for the expiration event and
  feeds `domain_expires_days` into `/healthz`, alerting at 120/90/60/30 days (ADR 0017).
  The annual "domain confirmed" ritual is age-tracked (`domain_confirmed_age_days`).
- **Registrar lock enabled.** Renewal notices go to **two mailboxes**, neither on this domain
  nor on this box. The **second person is a registrar account contact**, and the succession
  envelope (ADR 0019) contains registrar name, account, payment method, and the current
  expiry date — the domain is recoverable by the successor, not only by the maintainer.
  `ARCHIVE-README.txt` states the registrar and expiry date too.
- URL path shape is frozen: `/m/<slug>` resolves forever. If the shape ever must change
  (it should not), permanent redirects are added **then** — the previously reserved
  `redirects.json` file and pre-built redirect machinery are dropped as speculative
  (revision pass; same for `migrate-layout`, ADR 0012).
- Every printed label also carries a **human-readable fallback**: the hyphen-grouped slug
  with its checksum character, and the typeable address `<domain>/c` (revised 2026-10-31: the
  earlier "bare domain" provenance line led to an undefined `/` page). `/` and `/c` now
  exist: a typed-code form that resolves to the memory (ADR 0020 §4). If the domain ever
  dies, the family types the same code at the new address, the owner's app resolves the
  scanned slug against its configured server, and a person holding the album and a backup
  drive can still locate the file via the sidecars and `INDEX.csv`.
- **The domain is the address, the slug is the identity** (ADR 0020): any Qmember server
  holding the data resolves any printed slug, whatever host the QR code names. The server
  answers on every host ever printed (`printed_hosts`), and the print ledger records which
  host each label carries. Consequently **any host that is ever printed is owned forever**
  under this lifecycle; temporary hosts are for share links only (ADR 0020 §2,
  OPEN-QUESTIONS #20).
- Domain length is a label-size choice, not a constraint: ≤ 9 characters fits QR version 3,
  ≤ 29 fits version 4, about 2 mm wider (measured table in ADR 0003).

## Consequences

- Storage, database, player, host, and hardware behind the URL stay freely replaceable.
- Domain loss remains the single failure no backup can make *browser-transparent* again
  (owner-app and typed-code resolution still work — ADR 0020) — but it now requires the
  simultaneous failure of: rolling top-up, prepaid balance + auto-renew, RDAP alerts at four
  thresholds, two off-domain mailboxes, and a successor with account access. That is the
  strictest handling in the project, as it should be.
- Nothing can be printed until the owner buys the domain: blocks first label printing, not
  development (slug format is domain-independent).
