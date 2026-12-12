# Qmember — 01: System Context

**Status:** proposed (kickoff architecture 2026-08-18, revised same date after the
durability/security/simplicity review pass)
**Inputs:** `docs/BRIEF.md`, `docs/research/{existing-solutions,backend-stack,android-app,selfhost-ops}.md`
— research documents are inputs; where they conflict with this architecture, the
architecture (and its ADRs) supersedes them.

---

## 1. What the system promises

One sentence, and every architectural decision is tested against it:

> **A QR code printed on paper in 2026 and glued into a photo album must, when scanned by a
> relative's phone in 2046, play the memory it points to.**

This reframes the project. It is not a media-gallery problem (that market is full); it is a
**naming and durability problem** with a small media player attached. The printed URL is an
unfixable artifact — the paper cannot be reprinted at scale — so the URL scheme, the domain
behind it, and the mapping from URL to bytes on disk are the load-bearing components.
Everything else (server code, database, Android app, host hardware, even the maintainer) must
be replaceable without invalidating a single printed code.

The revision pass added a second sentence of equal rank, because most findings reduced to it:

> **The design must survive two years of total neglect.** Every mechanism that assumes a
> maintainer remembers something now has an off-box alarm on its age (ADR 0017), and every
> credential-shaped dependency (domain, cert, Tailscale key, alert channels) is arranged to
> fail loudly years before it fails silently.

## 2. Actors

| Actor | Who | Interacts via | Trust level |
|---|---|---|---|
| **Owner / uploader** | One person (the maintainer), possibly later a spouse as second uploader | Android app, browser upload page, both over Tailscale (TLS on the admin plane, ADR 0009) | Fully trusted; holds all credentials |
| **Admin** | Same person as the owner, wearing a different hat | Web admin plane (`/admin`) over Tailscale; SSH over Tailscale (LAN break-glass path documented) | Fully trusted; only actor who can remove memories or change link state |
| **Album viewer** | Family members scanning printed QR codes — today and decades from now; no accounts, no app, no VPN, possibly no technical skill | Public HTTPS: phone camera → browser → `/m/<SLUG>` | Untrusted holder of a capability URL; read-only |
| **Successor / second person** | A trusted relative or executor who inherits the archive if the maintainer is unavailable | Sealed envelope (passwords, registrar access, restore commands — ADR 0019), plain-file offsite disk + `INDEX.csv`, `ARCHIVE-README.txt` | Trusted offline; must be able to recover the archive **without any running software** — and to keep the **domain** registered, which the envelope now covers |

The viewer is the actor the whole system exists for, and the successor is the actor most
architectures forget. Both are served by the same property: the archive must be intelligible
to a human with a file manager, not only to the application.

## 3. External systems and dependencies

Every external dependency is classified by the one test that matters: **if it disappears
tomorrow, do the printed QR codes still resolve?**

| External system | Role | If it vanishes… | Class |
|---|---|---|---|
| **Domain registrar + authoritative DNS** (API-capable, scoped tokens) | Hosts the one string printed on paper | **Every QR code dies — and worse, a lapsed domain is re-registered, so every album then points at a squatter.** The single non-replaceable dependency. Mitigations (ADR 0002): rolling annual top-up to max term (runway never <~9 years), prepaid balance + auto-renew, registrar lock, RDAP expiry monitoring with 120/90/60/30-day alerts, renewal notices to two off-domain mailboxes, successor as account contact, registrar+expiry in the sealed envelope | **Load-bearing** |
| **Let's Encrypt / ACME** | TLS for the public plane (DNS-01 via lego + stock Caddy — ADR 0009) and the admin plane (`tailscale cert`) | Swap ACME CA in config; certificates are commodity | Replaceable |
| **ISP / home connection** | Serves the viewer plane from the owner's hardware | Outage until fixed or migrated; DNS TTL 60 s limits damage. DNS-01 renewal keeps certs valid even while inbound is broken | Replaceable |
| **Tailscale** | Admin/upload plane reachability; SSH | Playback unaffected (fail-safe — made true by construction 2026-10-31: viewer and admin are separate units, so an admin bind failure cannot stop the viewer, ADR 0009). Key expiry disabled on the server node; LAN sshd + console password are the break-glass; a plain-WireGuard fallback config is stored and documented (ADR 0009) | Fail-safe |
| **GitHub (repo, Actions, Releases)** | Source of truth for code, CI, binary + APK distribution | Playback unaffected. Release artifacts (binaries, SHA256SUMS, APKs + mapping.txt) are kept **inside the backup set**, so restore needs zero internet | Fail-safe |
| **Hetzner Storage Box (or Backblaze B2)** | Offsite restic target; **provider-side snapshots are the immutability layer** (ADR 0011) | Other backup legs remain (USB disk, relative's plain-file disk) | Fail-safe |
| **Hosted uptime monitor + Healthchecks.io** | External canary/TLS/negative-exposure checks; dead-man switches for every job **and every manual ritual** | Silent-failure detection lost until replaced (an afternoon); playback unaffected. The alert path itself is exercised monthly (ADR 0017) | Fail-safe |
| **Small VPS** | **Only exists under CGNAT** (OPEN-QUESTIONS #2): WireGuard TCP relay. Then it is in the printed-QR path and is treated as load-bearing: unattended-upgrades, rebuild runbook, DNS points at it (60 s-TTL replacement) | Under CGNAT: playback down until the 30-minute relay rebuild | **Load-bearing under CGNAT; absent otherwise** |
| **Relative's house** | Quarterly-rotated plain-file disk (the no-software-needed copy, verified at each rotation) | The archive's survival no longer exceeds the maintainer's | Fail-safe |
| **Third location (not the box, not the plain-disk household)** | Sealed succession envelope: restic password, registrar access, LUKS passphrases, console password (ADR 0019) | Successor recovery becomes much harder; annually verified | Fail-safe |
| **Backup target(s), local** | Rotated USB disk, restic (offline when unplugged); rotation age is alarmed | Other legs remain | Fail-safe |

Rule adopted from the ops research: an external dependency is acceptable **only if it is
fail-safe** — its disappearance must never break playback of a printed code. The domain is
the sole permanent exception (strictest handling in the project, ADR 0002); the VPS is a
conditional exception that exists only if CGNAT forces it, with its costs stated (ADR 0009).

## 4. Trust boundaries

```
                        ┌─────────────────────────────────────────────────┐
                        │  UNTRUSTED INTERNET                             │
                        │   viewer's phone (camera → browser)             │
                        └───────────────┬─────────────────────────────────┘
                                        │ HTTPS 443 — GET only, capability URLs
   ═══════ Boundary 1: public surface ══╪═══════════════════════════════════════
                                        ▼
                        ┌─────────────────────────────────────────────────┐
                        │  HOME SERVER (owner's hardware, LUKS+TPM)       │
                        │   Caddy → qmember public listener (127.0.0.1)   │
                        │   /m/<slug>, /g/<slug>, media bytes             │
                        │                                                 │
   ═══ Boundary 2: ═════│═════════════════════════════════════════════════
   plane separation     │   qmember admin listener (tailnet address only, │
   by SOCKET BINDING,   │   TLS via tailscale cert, FAIL-CLOSED bind)     │
   fail-closed          │   /admin, /api/v1 (uploads, pairing, links),    │
                        │   /healthz (detailed)                           │
                        │   SSH (tailnet + LAN break-glass, key-only)     │
                        └───────▲─────────────────────────▲───────────────┘
                                │ Tailscale (WireGuard,    │ Tailscale
                                │ ACL: owner devices only) │
                        ┌───────┴────────┐        ┌────────┴─────────┐
                        │ Owner's phone  │        │ Owner's laptop   │
                        │ (Android app)  │        │ (admin, browser  │
                        │                │        │  upload page)    │
                        └────────────────┘        └──────────────────┘

   ═══════ Boundary 3: compromise containment ══════════════════════════════════
   Root on the home server must not be able to SILENTLY destroy the archive.
   Stated honestly (the earlier "delete-less offsite credential" does not exist
   on the chosen provider — ADR 0011):
     - the offsite restic credential CAN delete; what it cannot touch are the
       PROVIDER-SIDE SNAPSHOTS (daily keep-7 + monthly), managed only from the
       Hetzner console (password manager + 2FA, never on the box)
     - one backup leg is an unplugged (air-gapped) USB disk — rotation age alarmed
     - one backup leg is plain files at a relative's house — rotation + verify alarmed
     - no leg is confidentiality-safe against a compromised host except the two
       offline ones (the host holds read credentials to the rest)

   ═══════ Boundary 4: the software itself ═════════════════════════════════════
   The archive must outlive the application:
     - /srv/qmember is readable with a file manager (media + JSON sidecars + INDEX.csv)
     - SQLite is a rebuildable index, never the system of record — INCLUDING link
       state and removals, which live in the sidecars (ADR 0005)
     - the printed slug is stored IN the sidecar, so QR → file survives
       total database loss
```

Boundary 2 is enforced by **socket binding, not path routing**: the admin plane listens only
on the Tailscale interface address, so no reverse-proxy misconfiguration can expose it. The
binding is **fail-closed** (no wildcard fallback if the tailnet address is absent at boot),
and its non-exposure is **continuously verified** by an external negative check asserting
`/admin` and `/healthz` return 404 from the internet (ADR 0009, ADR 0017).

The public attack surface is therefore exactly: *a Go binary behind Caddy answering GET
requests for unguessable URLs (60 random bits after a readable date, ADR 0003).* No login form, no registration, no upload endpoint,
no admin path — and, since the revision pass cut the PIN gate (ADR 0007), **no POST endpoint
of any kind**, so this sentence is now true without exceptions. This is what makes the ops
research's rejection of fail2ban/CrowdSec/WAFs sound rather than negligent. The largest
remaining attack surface is ffmpeg parsing uploaded files on the *admin* plane, and it is
sandboxed accordingly (ADR 0006 §9: media read-only, no network, syscall-filtered).

**Confidentiality at rest** is decided per location in ADR 0019 (live box: LUKS with
TPM-sealed key, so unattended reboots keep working while a stolen or RMA'd disk is
ciphertext; per-leg decisions and disk-disposal procedure there).

## 5. Build / buy / extend — the verdict

**Verdict: BUILD a thin custom layer over deliberately boring, reusable parts. Do not adopt
or extend an existing system. Do not buy.** (Full reasoning: `decisions/0001`.)

All four research tracks converge on this, and the reasoning is structural, not
feature-counting:

1. **Audio is a first-class asset here and a non-asset everywhere else.** Immich explicitly
   scopes audio-only assets out (issue #374 + three 2026 discussions); PhotoPrism and Ente
   share the photo/video-only data model; Nextcloud+Memories has documented `.m4a`
   MIME/preview friction and a share page that is a file list, not a memory. The core content
   type of this project is unsupported by the entire category. That alone ends ADOPT.

2. **A printed QR code is a promise about a URL, and no existing system lets us own it.**
   Adopting Immich's `/share/<key>` or Nextcloud's `/s/<token>` welds paper to a third party's
   routing table and survival — Immich shipped a breaking v3.0.0 with a mandatory vector-store
   migration in July 2026; Nextcloud demands 3 sequential major upgrades per year. The brief's
   migration requirement makes this a contradiction, not a cost.

3. **BUY is empty.** SaaS QR-memory vendors (QRvid, GuestCam, Kululu) have expected lifetimes
   far shorter than a paper album's. Pre-signed object-storage URLs cap at 7 days. A rented
   URL is a dead QR code on a delay timer.

4. **The custom part is genuinely small.** Slug resolver + JSON sidecar reader + a
   server-rendered player page with native `<video>`/`<audio>` + range-request file serving +
   QR generation + a minimal upload API. A weekend-sized core in the low thousands of lines —
   versus the *permanent* upgrade treadmill any adopted platform imposes.

5. **Simplicity is the longevity strategy.** This is the only design surveyed where recovery
   in 2046 is "copy the folder, run the binary" — and where, if the binary is gone, a human
   with a file browser still has everything: folders of `.mp4` files with `memory.json`
   sidecars next to them, each containing the printed slug, plus a human-readable
   `INDEX.csv`.

**What we reuse (boring, replaceable, standard):** the filesystem (btrfs raid1 — decided,
ADR 0018), SQLite as a rebuildable index, Caddy for TLS termination + reverse proxy (certs
obtained by lego over DNS-01), ffmpeg for one-time ingest normalisation, tus for resumable
upload, restic + rsync for backup, Tailscale for the private plane, systemd for supervision.

**What we refuse (recorded so it stays refused):** any third-party application in the
QR → media path; any URL scheme we don't own (shorteners, "dynamic QR" services, `*.ts.net`
hostnames); pre-signed URLs as printed links; link expiry as a default; on-the-fly
transcoding; HLS; Postgres; MinIO (repo archived 2026-04-25); an external IdP; Kubernetes;
an observability stack; **a second pet server** (the standing VPS was cut in the revision
pass — ADR 0017); **copyparty** (the earlier "emergency file browser" allowance is withdrawn
— ADR 0001; SSH/SFTP over a human-readable tree is the emergency browser).

## 6. Non-functional priorities, ranked

When decisions conflict, they resolve in this order:

1. **Printed-link stability** — the URL contract outranks everything, including features.
2. **Durability of originals** — 3-2-1-exceeding backups, verified restores, bit-rot scrub.
3. **One-person maintainability** — the honest budget is **~1–1.5 h/month plus one drill
   day/year** (`docs/ops/CALENDAR.md`; the kickoff draft's "~30 min/month" undercounted by
   ~2× and is retracted — an understated budget is how rituals get silently dropped, and the
   dropped rituals are exactly the ones the durability claims rest on). Anything that grows
   the budget must pay for itself; the calendar carries a ranked survival list ("if you only
   ever do three things: keep the domain registered; confirm offsite backups succeed; one
   restore drill a year").
4. **Successor recoverability** — the archive must be recoverable by a stranger with the
   README and no running software.
5. **Viewer experience** — instant playback on any phone browser, including bad ones.
6. **Uploader convenience** — important (a failed capture is a lost memory) but it may cost
   the owner friction (Tailscale on the phone), never cost the viewer or the archive.
