# Qmember — Portability & Link Longevity

**Scope.** What survives if a component disappears, how the printed link behaves over 20 years,
and the exact procedure for bringing the archive back — with and without the original domain.
Repository-only analysis; no external research. Companion documents: `STATE.md` (what exists),
`UX.md` (the label and screen design that follows from this), `ui/index.html` (prototype).

**Verdict up front.** The **data** is unusually portable (9/10). The **service** is portable
(7.5/10). The **address** — the one thing printed on paper — is the weak link (5/10), because
the design treats the domain as load-bearing and the slug as a path segment, when it should be
the other way round. **Overall: 7/10.** Fixable with design changes that cost almost nothing
today and are impossible to retrofit onto paper later.

---

## 1. What "portable" has to mean here

Four things can be lost independently. Conflating them is why most longevity discussions go in
circles.

| Tier | Question | Failure looks like |
|---|---|---|
| **1. Bytes** | Are the memories still readable? | Disk gone, corruption, format rot |
| **2. Service** | Can something serve them over HTTP? | Host dead, binary won't run, cert expired |
| **3. Address** | Does the URL on the paper resolve? | Domain lapsed, DNS gone, registrar vanished |
| **4. Legibility** | Can a human find and understand the bytes without the service? | Disk exists, nobody knows what it is |

The documents are explicit that tier 1 is the priority (`BRIEF.md:19-20`,
`01-context.md:186-191`) and that tiers 1+4 are served by the same property: "the archive must
be intelligible to a human with a file manager" (`01-context.md:41-43`).

**The crucial asymmetry (M):** tiers 1, 2, and 4 can be rebuilt at any time, by anyone, from
the bytes. Tier 3 cannot be rebuilt from the bytes, because it is **written on paper**. The
design's own priority list agrees — "printed-link stability outranks everything"
(`01-context.md:190`) — but the architecture's *mechanisms* are weighted the other way: there
are four backup legs for tier 1 and one registrar for tier 3. That is not a criticism of the
backup work; it is an observation that the irreplaceable tier has the least redundancy.

A second distinction the documents blur: **recovering the memories** and **restoring the
printed URLs** are different promises. The plain-file leg guarantees the first with no software
at all (`0011:85-95`). Nothing guarantees the second if the domain dies. `PORTABILITY.md` keeps
them separate throughout, because a successor needs to know which one they are doing.

---

## 2. Strengths worth protecting

These are genuinely better than typical self-hosted projects. None of the recommendations below
should be read as weakening them.

1. **Filesystem as system of record.** Plain media + JSON sidecars + `INDEX.csv`; SQLite is
   explicitly a rebuildable cache (`0005:21-29`, `01-context.md:111-118`).
2. **The slug lives in the sidecar.** Total DB loss cannot orphan a printed code
   (`sidecar-schema.md:23`; `0005:63-64`).
3. **Removal lives in the sidecar too**, so a restore cannot resurrect a removed memory — the
   one admin action the privacy story depends on survives the recovery path (`0005:27-29`).
4. **One static binary, vendored dependencies, `CGO_ENABLED=0`** (`0004:13-29`). No JVM, no
   container runtime, no module proxy at restore time.
5. **One data root + `bootstrap.sh`** is the migration unit; host-side files live in
   `config/host/` so "the backup scripts were not in the backup" cannot happen
   (`02-containers.md:90`; `03-key-flows.md:242-268`).
6. **Four backup legs, including one that needs no software** — the plain-file disk at a
   relative's house, rsync without `--delete`, scrubbed every rotation
   (`0011:34-41,74-100`).
7. **A domain lifecycle that is actually a lifecycle** — rolling top-up to max term, prepaid
   balance, registrar lock, RDAP alerts, two off-domain mailboxes, successor as account contact
   (`0002:29-44`). This is better than most commercial products.
8. **No third party in the QR → media path**, and the refusal is recorded so it stays refused
   (`01-context.md:178-184`).
9. **The annual drill ends with a physical printed QR scanned against a restored box**
   (`03-key-flows.md:208-229`). The promise is tested, not asserted.

---

## 3. Failure-mode table

"Still works" means *without heroic effort*, assuming the mitigations in the docs are actually
in place. Grades are mine.

| # | Failure | What stops | Still works | Current mitigation | Residual |
|---|---|---|---|---|---|
| 1 | **Domain lapses** | Every QR; worse, the name can be re-registered by a squatter (`0002:19-21`) | Data, service (unreachable), local playback | Rolling top-up to max term, prepaid balance, auto-renew, RDAP alerts at 120/90/60/30 d, two mailboxes, registrar lock, successor contact (`0002:33-44`) | **High.** One payment chain, one registrar, one annual human act |
| 2 | **Registrar fails / policy change** | Domain control, eventually resolution | ~9–10 years of runway; data | Max-term registration buys time; EPP/auth-code transfer possible | **Medium.** No second registrar is possible for the same name |
| 3 | **DNS provider / account loss** | Resolution (service reachable by name only) | Data, service by IP, local playback | Scoped API token; registrar access in envelope; zone is small and re-creatable | **Medium.** No zone snapshot is archived (G5) |
| 4 | **Host hardware death** | Service | Data (four legs), printed codes (DNS unchanged) | `bootstrap.sh`, restore drill, 60 s DNS TTL, `<10 min` downtime target (`03:235-268`) | **Low–Medium.** Needs hardware + hands |
| 5 | **Disk failure during neglect** | Viewer plane: btrfs raid1 does **not** auto-mount degraded (`DISK-FAILURE.md:15-17`) | Data on the surviving disk | Alarm within a day; manual `-o degraded` mount | **Medium–High.** Playback is down until someone is physically present (C10) |
| 6 | **Silent corruption / bit rot** | Individual files | Mirror + scrub + hash | btrfs raid1 scrub, SHA-256 in sidecar, `qmember verify` (`0018:34-40`; `0005:65-66`) | **Low.** Scrub is monthly, not continuous |
| 7 | **Offsite provider failure / lapsed payment** | One leg | USB leg, plain leg, local mirror | Four legs; `offsite_repo_usage_pct` alarm; prepay advised (`0011:104-112`) | **Low.** Plain leg RPO is up to ~90 days |
| 8 | **Ransomware / host compromise** | Live data + online repos | Offline USB (when unplugged), plain disk, provider snapshots | Provider snapshots are the immutability layer; stated honestly (`0011:43-57`) | **Medium.** The host holds read credentials to everything online |
| 9 | **TLS expiry** | Playback: browser interstitial a relative reads as malware (`0009:21-24`) | Data, service | lego DNS-01, dead-man switch, hosted TLS-expiry monitor (`0009:34-43`) | **Medium.** Explicit cert files are a start-up SPOF; no served-chain fallback (G6) |
| 10 | **CGNAT / ISP change** | Inbound path | Data; DNS-01 keeps certs valid | Public IPv4 preferred; VPS relay branch with 30-min rebuild (`0009:78-92`) | **Medium.** The VPS branch adds a 20-year third party |
| 11 | **Tailscale account / node key loss** | Admin + upload only | **Public viewer plane** — by design (`01-context.md:55`) | Key expiry disabled, LAN sshd, console password, WireGuard fallback (`0009:65-76`) | **Low** for viewers; **but see C1** (process-level coupling) |
| 12 | **Maintainer dies or is incapacitated** | Everything, if nobody knows | Data if the disk is found | Envelope in a third location, successor as registrar contact, annual verification (`0019:29`; `OPEN-QUESTIONS.md:280-295`) | **Critical.** No successor is named; the claim is "dishonest until this has an answer" |
| 13 | **Successor cannot understand the disk** | Legibility | Bytes are fine; meaning is not | `ARCHIVE-README.txt`, `INDEX.csv`, plain filenames | **High.** The README's content is described but never specified (C9) |
| 14 | **Codec / format rot** | Playback of originals | `derived/` H.264/AAC copies, kept in every restic leg (`0005:52-59`) | One-time transcode hedge; originals preserved | **Low–Medium.** Depends on a 2046 decoder for even H.264 |
| 15 | **Software rot (binary won't run)** | Service | Static binary for amd64+arm64; vendored source in the repo | Two architectures in `var/releases/` (`03:297-301`) | **Low.** Source is *not* in the backup set (G4) |
| 16 | **Browser rot** | Service UI | Server-rendered HTML, native `<video>`/`<audio>`, no JS on the viewer page (`0004:17-18`) | Deliberate | **Low.** HTML/CSS drift over 20 years is slow |
| 17 | **Label damage / fade / album loss** | One physical copy of the address | Archived label-sheet PDF; human-readable code; other copies | Pigment/laser only, ≥20 mm, PDF archive (`0014:22-25`; `PRINT-CHECKLIST.md:30-37`) | **Medium.** Paper is a single point of failure with no backup |
| 18 | **Album stolen / photographed** | Privacy, not availability | Archive | Removal, bulk by batch, notice page (`0007:56-62`) | **Medium.** Accepted residual: the label is legible by design (`0007:85-91`) |
| 19 | **Renewal mailbox lapses** | Domain notices | Alerts still fire from the box | Two off-domain mailboxes, RDAP monitoring independent of email | **Medium.** Both mailboxes can be the same provider |
| 20 | **Legal / privacy demand to erase** | One memory | Everything else | Soft removal + notice; true erasure is a separate destructive flow (`0007:97-99`) | **Low** for a family archive; **unbounded** if it ever becomes one |

**Read (M):** rows 1, 5, 12, 13 are the ones that actually break the promise. Rows 2, 3, 9, 10
are survivable with money and a week. Rows 6–8, 14–16 are already handled better than the
project's size suggests. The design spends most of its complexity on the rows that are already
safe and least on row 1, which is the only unrecoverable one — a common and understandable
inversion.

---

## 4. Gaps and concrete mechanisms

Ordered by leverage. Each is a change that is cheap now and expensive after paper exists.

### G1 — The viewer plane must not share a lifecycle with the admin plane

**Gap.** One unit, one process, fail-closed admin bind (`02-containers.md:132`; `0009:49-53`).
A missing tailnet address exits the process and takes the public plane with it. This directly
falsifies the "Tailscale is fail-safe" classification (`01-context.md:55`). (C1 in `STATE.md`.)

**Mechanism.** Two listener lifecycles. The viewer listener starts unconditionally and never
depends on Tailscale; the admin listener fails closed and, on failure, exits **its own**
supervisor unit only. Concretely:

- `qmember viewer` — public listener, no Tailscale import, no admin routes in its mux.
- `qmember admin` — tailnet bind, TOTP/session, uploads, health.
- Two units, `qmember-viewer.service` (no `After=tailscaled`) and `qmember-admin.service`
  (`After=tailscaled`, `Restart=on-failure`).
- CI test: "admin bind unavailable ⇒ `GET /m/<slug>` still returns 200 on the viewer port."

This also shrinks the blast radius of an admin-side panic or OOM to the admin plane.

### G2 — Make the slug the identity and the domain the address (the core design change)

**Gap.** The printed artifact encodes the domain as a co-equal, load-bearing component. If the
domain dies, the QR is dead and nothing on the paper helps, because the only human-readable
content is a slug plus a provenance line whose domain is also dead (`0002:49-52`;
`03-key-flows.md:105-107`).

**Mechanism — three small changes to the artifact, not to the bytes:**

1. **Slug-first typography.** The human-readable code is the hero of the label, printed at
   reading size (≥3.5 mm cap height). The domain is a small line beneath it.
2. **A reserved errata strip.** A blank band (~6 mm) on every label where a sticker or
   handwriting can later say "now at `qmbr.org`". This does **not** rescue a dead QR — nothing
   can — but it rescues the *typed* path, which is the only remaining path.
3. **A typed-code route on the public plane:** `GET /c` (form) and `GET /c?code=<CODE>`
   (auto-resolve), normalising case and hyphens exactly like `/m/` and `/g/`. GET-only, so the
   "no POST on the public plane" invariant survives (`01-context.md:126-132`). Rate-limited
   like slug misses.

Why this is the highest-leverage change: it turns domain loss from **"every memory becomes
unreachable"** into **"every QR needs a human to type 27 characters, and the family needs to
know the new address"**. That is a bad day, not a lost archive. The cost is a slightly denser
label and ~40 lines of server code.

> **Honest limit:** a sticker cannot change the bytes already printed in the QR. Anyone who
> claims otherwise is selling dynamic QR. The design goal is *degradation*, not immunity.

### G3 — An offline serve mode (`qmember serve --local`)

**Gap.** Every restore path in the docs assumes a working box: systemd, Caddy, Tailscale,
DNS, TLS, a domain (`03-key-flows.md:208-229`). The plain-file leg promises "readable with no
software" (`0011:85-95`), which is true for *reading* — but not for *serving*, and the
difference matters to a successor who wants to show the family the archive on a laptop.

**Mechanism.** A subcommand of the same binary:

```
qmember serve --local --root /mnt/plain/qmember --addr 127.0.0.1:8080
```

No config file, no DB, no admin, no uploads, no TLS, no domain. It walks `media/`, reads
sidecars, serves `/m/<slug>` and `/g/<slug>` with the same templates and `http.ServeContent`,
and renders an index page from `INDEX.csv` if the DB is absent. It must work with the **plain
leg only** (no DB, no cert, no secrets, by construction — `0011:85-95`). This is maybe 300
lines and it is the single best "is the archive real?" test a non-technical successor can run:
plug the disk into a laptop, run one command, open a browser.

It also gives the owner a zero-risk way to demo the archive without exposing anything.

### G4 — Put the source, not just the binary, in the archive

**Gap.** `var/releases/` keeps the last two binaries and the APK (`03:297-301`); the git
repository is **not** in the backup set. So "someone can rebuild the server from source in
2040" (`OPEN-QUESTIONS.md:85-86`) depends on GitHub (or a dev laptop) still existing. If the
repo is private (OQ #4 option c), it depends entirely on the owner's account.

**Mechanism.** On every release, write `var/releases/src/qmember-<version>.tar.zst` containing
the tagged tree **including `vendor/` and `go.sum`**, plus a `REBUILD.md` (Go version, build
command, `CGO_ENABLED=0`, expected `SHA256SUMS`). The tarball is small (a few MB), write-once,
and dedupes well across restic snapshots. Add it to the plain leg explicitly, and add a CI
check that the tarball builds the released binary bit-for-bit or at least passes `go test`.

This is independent of repo visibility. Even a public repo benefits: GitHub is a company, not a
preservation format.

### G5 — Archive the DNS zone and the registrar facts

**Gap.** The DNS record set is a handful of A/AAAA/CAA/MX/TXT records, re-creatable from
memory — except nobody will remember the CAA pinning, the `_acme-challenge` delegation, or the
exact TTLs under stress.

**Mechanism.** `config/dns/zone.txt` (an AXFR-style export or a provider-neutral record list)
regenerated monthly by the healthcheck, plus `config/dns/README` naming the provider, the
nameservers, the registrar, the expiry date, and the API token's scope (not the token). It is
secret-free by construction and belongs in every restic leg; it is small enough for the plain
leg too. On domain change, this file is the checklist.

### G6 — Treat the certificate as a monitored artifact, not a file that either exists or doesn't

**Gap.** lego writes cert+key into `var/caddy/`, and Caddy loads them with an explicit
`tls <cert> <key>` directive (`0009:34-43`). Two failure modes: (a) the cert expires and Caddy
serves an expired chain (interstitial), (b) the files are missing/unreadable and Caddy refuses
to start (viewer plane down). The hosted monitor watches expiry, which helps (a) but not (b).

**Mechanism.**
- Monitor the **served chain** (`openssl s_client` from off-box), not just the file's expiry.
- Keep the previous cert/key pair (`var/caddy/prev/`) so a renewal bug cannot leave no valid
  file; a 90-day overlap is free.
- Make the Caddy config fail with a **clear maintenance page** rather than a connection error
  when the upstream is down (a static `handle_errors` page that says "temporarily unavailable —
  the family has been notified", with the archive's contact line). A relative seeing a branded
  page is very different from seeing `ERR_CONNECTION_REFUSED`.
- Document the manual fallback: `caddy` can obtain a cert itself via DNS-01 with the same
  scoped token if lego is broken; keep the Caddyfile fragment in `config/caddy/fallback/`.

### G7 — Freeze group/page membership at print time

**Gap.** A group code opens "every current and future member" (`PRINT-CHECKLIST.md:38-39`), so
the artifact's meaning mutates. This is both a UX problem and a portability problem: a 2040
viewer cannot know what the label was supposed to show.

**Mechanism.** The label records `member_ids[]` (or a manifest file hashed into the label
record). `/g/<slug>` renders that set, evaluating each member's link state live (removed
members are still omitted, per `0007:52-53`). Admin shows "2 memories added after this label
was printed". A new label prints a new manifest. See `UX.md` §4 for the object model.

### G8 — Decide what a disk failure during neglect looks like

**Gap.** btrfs raid1 will not auto-mount degraded (`DISK-FAILURE.md:15-17`), so a single disk
failure stops playback until someone is physically present. The data is safe; the promise is
not. The docs never state which they prefer.

**Mechanism (choose one, write it down):**
- **Availability-biased:** a `OnFailure=` one-shot unit retries `mount -o degraded`, starts the
  service, serves a visible "degraded — mirror needs attention" banner, and alarms. The
  permanent fstab stays strict (no `degraded`), so the next boot is still loud.
- **Safety-biased:** accept the outage in writing, add the maintenance page from G6, and make
  the alarm unmistakable. This is defensible; silence is not.

### G9 — State the succession doctrine: data first, service second

**Gap.** The envelope covers data recovery and domain control, but not the accounts needed to
restore the *same service* (Hetzner console, DNS provider, Tailscale, GitHub, Healthchecks,
monitor) — and a successor probably should not inherit most of them (`0019:29`;
`01-context.md:39`).

**Mechanism.** One page in `ARCHIVE-README.txt`, in plain language:

> **You do not need to restore this server to keep the memories.** The disk contains every
> file, the index, and this README. If you want the QR codes to work again, register a short
> domain, put the disk's `media/` and `groups/` on any Linux machine, run
> `qmember serve`, and point the domain at it. The old domain may be gone; the slugs are not.

Plus an **account inventory** (not credentials) in the envelope: what each account is for,
whether it must be inherited or can be recreated, and what breaks if it is lost. This is the
difference between a successor spending an afternoon and spending a month.

### G10 — Test the paper, not just the URL

**Gap.** The hosted canary fetches a synthetic page and media (`02-containers.md:166-179`); the
annual drill scans a printed label against a **restored scratch box with a split-DNS override**
(`03-key-flows.md:222-223`). Neither tests the actual 2046 path: a stranger's phone, on a
stranger's network, with no cache, scanning a **glued** label on a real album page under real
lighting.

**Mechanism.** A quarterly five-minute ritual: take one real album, go outside, turn off Wi-Fi,
scan three random labels with a phone that has never visited the site, confirm play + seek. Log
it as `cold_scan_age_days` with the usual 140-day alarm. It costs almost nothing and it is the
only test that exercises DNS, TLS, the CDN-less path, the printed size, the glue, and the
camera app together.

### G11 — Freeze the label specification

**Gap.** ADR 0014 specifies the *symbol* (encoder, EC level, quiet zone) but not the *artifact*
(size, stock, typography, slug placement, errata strip, label ID, provenance line, adhesive,
where on the page it goes). `PRINT-CHECKLIST.md` covers process, not design. Without a frozen
spec, the second print run will not match the first, and the archived PDFs become a record of
inconsistency.

**Mechanism.** `docs/ops/LABEL-SPEC.md` with a dimensioned drawing, the label anatomy, the
print settings, and a "do not change without a new spec version" header. `UX.md` §4 proposes
the content.

---

## 5. Resurrection procedure

Written for a successor, not for the owner. Times are realistic for a technical helper; a
non-technical successor should assume 2–3×.

### 5.0 What must already be true **today** (the checklist that makes any of this possible)

- [ ] A named successor knows the archive exists, has the envelope's location, and has opened
      it once (`OPEN-QUESTIONS.md:280-295`).
- [ ] The envelope contains: restic password + repo URL + restore command, registrar + account
      + payment + expiry, LUKS passphrases, console password (`0019:29`), plus the account
      inventory (G9).
- [ ] The plain-file disk is at the relative's house, no more than ~90 days stale, scrubbed at
      the last rotation, with a printed README in the case (`0011:74-100`).
- [ ] `ARCHIVE-README.txt` is actually written from a frozen template (C9) and is on the disk.
- [ ] The label carries the slug at reading size, a domain line, and a reserved strip (G2).
- [ ] `/c` exists and is linked from every viewer page (G2).
- [ ] The domain is registered to max term with a prepaid balance and two live mailboxes
      (`0002:33-44`).
- [ ] The last drill actually happened — a backup that has never been restored is a rumour
      (`CALENDAR.md:10-20`).

If any box above is unchecked, the rest of this section is a plan for a weaker outcome, not a
failure.

---

### 5.1 Scenario A — domain intact, host lost (the common case)

**Target: playback restored in under a day; printed codes never notice.**

| When | Step | Detail |
|---|---|---|
| **T+0 (30 min)** | **Prove the bytes exist** | Take the plain disk (or the USB leg) to a laptop. If LUKS, use the passphrase printed inside the case. Mount read-only. Open `INDEX.csv`, Ctrl-F a title. Play one file with any player. *This step needs no Qmember software and no domain.* If it fails, stop: you have a backup problem, not a host problem. |
| **T+0 (30 min)** | **Prove the archive is intelligible** | Read the first page of `ARCHIVE-README.txt`. It should tell you the layout, how to read a sidecar, and where the slug is. If it does not, the README is the bug (C9). |
| **T+1h** | **Provision** | New box (or a rented one), LUKS, btrfs (single disk is acceptable temporarily — degraded is documented, `0018:52-54`), `bootstrap.sh` from `config/host/` (`02-containers.md:90`). |
| **T+2h** | **Restore** | `restic restore latest --target /srv` from the **offsite** repo (`03-key-flows.md:214-216`). Secrets do not travel: recreate `/etc/qmember/secrets.env` from the password manager/envelope (`03:270-273`). |
| **T+3h** | **Verify, do not assume** | `qmember verify` → 0 mismatches, 0 dangling rows, removed memories still removed; `qmember regenerate` gap-fills derivatives (`03:217-221`). |
| **T+3h** | **TLS** | Restore `var/caddy/` from the restic leg, or let lego re-issue via DNS-01 (the token is in the recreated secrets file). The domain still points at the old WAN IP, so nothing is reachable yet. |
| **T+4h** | **Re-point** | Router forwards 80/443 to the new box; DNS A/AAAA → current WAN IP (TTL 60 s); DDNS updater in `config/` with a recreated token (`03:256-258`). |
| **T+4h** | **Verify from outside** | Phone on cellular, not the LAN: scan a **glued** label from a real album → plays and seeks; `/admin` and `/healthz` return 404 from the internet; `/admin` reachable over the tailnet (`03:259-263`). |
| **T+1d** | **Close the loop** | Run one full backup cycle; re-point the hosted monitor and Healthchecks; log the event in `DRILL-LOG.md`; keep the old box powered off but intact for 30 days (`03:265-267`). |

**What can still go wrong:** the restic password is in the envelope but the envelope is at a
third location that takes a day to reach (acceptable); the new box has no QuickSync, so
`regenerate --force` is slow (acceptable — `derived/` was in the backup, so playback does not
wait); the domain's DNS token was scoped to one zone and expired (annoying, recoverable via the
registrar).

---

### 5.2 Scenario B — domain lost (lapsed, squatted, or registrar gone)

**Be precise about what is lost: every printed QR is dead. The archive is not.** The data tier
never depended on the domain; the slug is in every sidecar
(`sidecar-schema.md:23`).

**Step 0 — do not panic-buy.** Check the registrar's redemption/grace window first. A lapsed
`.com` usually has ~30 days of grace and ~30–75 days of redemption; recovery costs a fee but is
far cheaper than a new domain campaign. If the name has already been re-registered by a
squatter, **do not pay a ransom** — the archive does not need *that* name.

**Step 1 — accept and state it.** Write one sentence in the family email and in
`ARCHIVE-README.txt`: "The old address is gone; the memories are not. Here is the new one."
Ambiguity is what turns a recoverable event into a family argument.

**Step 2 — register a new short, non-identifying domain.** Same constraints as OQ #1
(`OPEN-QUESTIONS.md:19-27`), plus the ≤9-character rule from C5 so the QR stays version 3.

**Step 3 — stand up the service.** Exactly Scenario A. Nothing in the data changes: same
`/M/<SLUG>`, same `/G/<SLUG>`, same sidecars. The resolver is slug-based by design
(`0003:18-21`), so **every old slug works on the new domain with zero data migration**. This is
the payoff of the sidecar architecture and it should be said out loud in the runbook.

**Step 4 — the errata campaign.** Three tiers, by what is physically possible:

1. **Loose / unglued labels and future prints:** reprint from the archived label-sheet PDFs
   (`0014:22-25`) with the new domain. Because the PDF is archived, the reprint is identical
   except for the domain line. This is the cheapest tier and the reason to archive the PDFs.
2. **Glued labels:** a small printed sticker in the reserved errata strip (G2) reading
   `NOW: <new-domain>` plus the typed code, or handwriting in the strip if the owner prefers.
   The QR itself stays dead; the label now carries a working human path.
3. **Album-level:** a card in the inside cover — "This album's codes were printed in 2026. If
   the address below no longer works, type the code under any QR at `<new-domain>/c`." One card
   per album beats 40 stickers.

**Step 5 — tell the family once, concretely.** A photo of the new label next to the old one, and
the sentence "scanning still works on new prints; old labels: type the code". Do not explain DNS.

**Step 6 — record it.** New domain in `ARCHIVE-README.txt`, `config/dns/`, the envelope, and
`DRILL-LOG.md`. The sidecars are **not** rewritten: the domain is runtime config, never
compiled in and never stored per memory (`0014:28-29`).

**What this scenario proves:** the difference between *identity* (the slug, in the sidecar,
durable) and *address* (the domain, in DNS, replaceable). The architecture already stores the
identity correctly. It just does not *present* it that way on paper — which is exactly what G2
fixes.

---

### 5.3 Scenario C — maintainer gone, no successor, only the disk

This is the scenario the 20-year claim is really about, and the one no technical mechanism can
fully solve (`OPEN-QUESTIONS.md:294-295`).

1. Someone finds the disk (a relative, an executor, a house clearance). The case has a printed
   one-page README (`0011:93-95`).
2. If LUKS: the passphrase is printed inside the case, in `ARCHIVE-README.txt`, and in the
   envelope (`0019:28`).
3. Mount it. Open `INDEX.csv` in any spreadsheet or text editor. Every memory has a row with
   title, date, people, slug, and path.
4. Play the files with any video/audio player. No Qmember, no server, no domain.
5. If they want the QR codes to work again: follow the "rebuild on a new domain" page in
   `ARCHIVE-README.txt` (G9). The binary is on the disk; the source is on the disk (G4); the
   sidecars carry the slugs.

**What is irrecoverably lost in this scenario:** the domain (unless the envelope is found), and
— more painfully — the *human context that was never written down*. Which is why the sidecar's
`title`, `note`, `people`, `place`, and `transcript` fields matter more to a 2046 reader than
any checksum. A file named `original.mp4` in a folder called `01J5AX…` is not a memory until
someone wrote "Grandpa tells the 1963 winter story" next to it
(`sidecar-schema.md:64-86`). **Metadata is the cheapest longevity mechanism in the project and
the easiest to defer.** See `UX.md` §3.

---

## 6. Score

| Tier | Score | Why |
|---|---|---|
| **Data** | **9/10** | Four legs, one of them software-free and verified; plain files + sidecars + index; hash-verified restore; the only deductions are the ~90-day plain-leg RPO and the fact that the offline legs are the only confidentiality-safe ones (stated honestly). |
| **Service** | **7.5/10** | One static binary, vendored deps, `bootstrap.sh`, measured migration, two architectures. Deductions: the process-lifecycle coupling (G1), the cert SPOF (G6), no offline serve mode (G3), source not archived (G4). |
| **Address** | **5/10** | Best-in-class domain lifecycle *for a single registrar*, but one unrecoverable dependency, a printed artifact that cannot be updated, a domain-length claim that is not yet a requirement (C5), and no human path if the domain dies (G2). |
| **Legibility** | **7.5/10** | The right architecture (plain files, index, README) but the README is unspecified (C9) and the label's human code is a fallback rather than the primary identity (G2). |
| **Overall** | **7/10** | Weighted: data 35 %, service 25 %, address 30 %, legibility 10 % → 3.15 + 1.875 + 1.5 + 0.75 = **7.275**. |

Why not higher: the address tier is the only truly irreversible one and it is the weakest.
Why not lower: the data tier is strong enough that even total address loss leaves a fully
readable archive, and the domain lifecycle is better than most commercial products.

---

## 7. Specific ADR edits

Copy-paste-sized changes, in priority order.

**ADR 0002 (URL scheme)**
- Add: "The registrable hostname must be ≤ 9 characters; this keeps the uppercase payload in
  QR version 3 at EC-Q. A longer name is a version-4 label and must be re-measured."
- Add: "Every printed label carries the slug as the primary human-readable identity, the domain
  as a secondary line, and a reserved errata strip."
- Add: reference to a `DOMAIN-CHANGE.md` runbook (Scenario B).
- Add: "A domain change never rewrites sidecars; the domain is runtime config."

**ADR 0003 (slug)**
- Add: "`GET /c` accepts the same code, normalises case and hyphens identically, and is the
  supported human-entry path."
- Add: the label typography rule (slug at reading size; domain small).

**ADR 0005 + `sidecar-schema.md`**
- Add a `labels[]` array to the memory sidecar: `label_id`, `payload`, `printed_at`,
  `batch_id`, `status`. The `payload` string is what makes reprints byte-identical and domain
  changes auditable.
- Add a `manifest` to `group.json`: frozen `member_ids[]` + `frozen_at`.
- Add a `backup` block (`offsite_at`, `verified_at`) so the print gate and the app's delete
  gate read the same fact.
- Add optional `people[]`, `place`, `transcript`, `sensitivity`.

**ADR 0007 (auth/links)**
- Add `/c` to the allowlist of friendly paths (with `/m/` and `/g/`), GET-only, rate-limited;
  keep every other path a true 404 so the negative monitor stays meaningful.
- Add: "A label's manifest is immutable; link state is evaluated live within it."
- Add: label-level bulk actions (by album/page/label), alongside group and batch.

**ADR 0009 (exposure)**
- Replace "the process exits" with "the **admin listener** exits; the viewer listener is a
  separate lifecycle and must keep serving" (G1).
- Add: monitor the **served** certificate chain, keep the previous cert as overlap, and serve a
  branded maintenance page on upstream failure (G6).
- Add a CI test for "no Tailscale ⇒ viewer still 200".

**ADR 0011 (backup)**
- Add `var/releases/src/` (tagged source tarball with `vendor/` + `REBUILD.md`) to the kept
  list and to the plain leg (G4).
- Add `config/dns/zone.txt` + a registrar fact sheet to both (G5).

**ADR 0014 (QR)**
- Add the label artifact spec reference (`LABEL-SPEC.md`): dimensions, stock, typography,
  errata strip, label ID, provenance line.
- State that the archived label-sheet PDF contains the exact payload string.

**ADR 0018 (btrfs)**
- Add the degraded-boot availability decision (G8), whichever way the owner chooses.

**ADR 0019 (confidentiality/succession)**
- Add the account **inventory** and the data-first/service-second doctrine (G9).
- Add the plain-disk README as a required item, not a nicety.

**New ADR 0020 — "Identity is the slug; the domain is an address"**
- One page, governing principle: the durable identity is the 27-character code stored in the
  sidecar; the domain is a replaceable pointer; every artifact and runbook must degrade
  gracefully from "QR resolves" to "code resolves" to "file readable". This is the sentence the
  next 19 ADRs should be tested against.

---

## 8. What I would **not** do

- **A second domain "for backup".** It cannot help a QR that already encodes the first one.
  It doubles the maintenance and creates a false sense of safety.
- **IPFS / content addressing / blockchain anchoring.** The printed code still needs an HTTPS
  URL and a gateway; persistence still needs pinning; the added machinery outlives neither the
  domain nor the family. The SHA-256 in the sidecar already gives integrity.
- **Dynamic QR / shortener indirection.** It moves the single point of failure to a company
  with a shorter expected life than the album (`0002:9-14`).
- **Self-hosted authoritative DNS.** It makes the address depend on the same box as the
  service. A registrar with a scoped API token is the correct indirection.
- **Relying on the Wayback Machine.** A courtesy, not a contract, and it cannot serve video at
  scale.
- **Storing the domain in the sidecar.** It would make every backup a snapshot of a runtime
  choice and turn a DNS change into a data migration.
- **Per-link expiry, ever, for printed codes.** The documents already refuse this
  (`0007:102-104`); keep refusing.
- **Making the Android app part of the recovery path.** It holds no unique state
  (`02-containers.md:105`) and should stay that way.

---

## 9. The one-paragraph version

The bytes are safe, the service is replaceable, and the address is a single point of failure
that the design currently *amplifies* by printing the domain as a co-equal part of the
artifact. Fix the amplification — slug-first labels, a typed-code route, a reserved errata
strip, an offline serve mode, source and zone in the archive, and a viewer process that cannot
be killed by the admin plane — and domain loss degrades from "every memory becomes
unreachable" to "every memory needs a human to type 27 characters". That is the difference
between a 7/10 and a 9/10 portability story, and it costs a label redesign plus a few hundred
lines of code.
