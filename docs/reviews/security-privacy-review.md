# Adversarial review — SECURITY & PRIVACY

**Reviewed:** `docs/BRIEF.md`, `docs/architecture/{01-context,02-containers,03-key-flows}.md`,
all 17 ADRs, `docs/OPEN-QUESTIONS.md`, and the security-relevant sections of
`docs/research/{backend-stack,selfhost-ops}.md`.
**Date:** 2026-08-18. **Reviewer stance:** adversarial. No files under review were modified.

---

## Verdict

The exposure model is better than most self-hosted projects ever achieve: 128-bit capability
slugs (ADR 0003), an admin plane separated by **socket binding** rather than proxy routing
(ADR 0009), and a public surface with no login form. Those three choices are correct and should
survive review untouched.

The problems are of three kinds, and they are ordered that way below:

1. **Claims the documents make that the chosen components cannot deliver.** Two stated trust
   boundaries — "no public login form" and "host root cannot erase the offsite repo" — are
   contradicted by the design's own route list and by what the recommended backup target
   actually supports. These are the highest-leverage findings because the *justification* for
   omitting whole categories of defence rests on them.
2. **Confidentiality of the archive at rest.** The threat model is thorough about *destruction*
   (bit rot, ransomware, house fire) and near-silent about *disclosure*. For a corpus of family
   video, the two matter equally, and one blocker-grade gap sits here.
3. **Implementation invariants that must be written down before code**, because they are the
   specific bugs this design will produce.

Fourteen findings: 2 blockers, 9 major, 3 minor. Nitpicks omitted.

---

## BLOCKER 1 — Secrets live inside the backed-up data root, and the plain-file leg has no manifest

**Where:** `02-containers.md` §2.2 (layout) and §2.8 (backup table row 3); ADR 0011 (legs);
`03-key-flows.md` (d) line 130; `OPEN-QUESTIONS.md` #6.

The data root deliberately contains secrets:

> `config/` (config.toml, Caddyfile, **DDNS script+creds**) — `02-containers.md` §2.2

The backup exclusion list, everywhere it appears, is exactly `derived/` and `var/incoming/`.
So `config/` — which holds the **registrar DNS API credential** — is in every backup leg. That
credential can repoint the apex A record, i.e. it is the key to the one dependency the whole
architecture calls unrecoverable ("Domain loss becomes the single failure no backup can fix",
ADR 0002). It should not be treated as ordinary configuration.

Worse, the three documents disagree on what the **plain, unencrypted** quarterly disk contains:

| Source | Stated scope of the plain leg |
|---|---|
| `03-key-flows.md` line 130 | `rsync -aHAX media/ sidecars-tree + DB snapshot` |
| `selfhost-ops.md` §5.1 | `media/` + `sidecars/` + the DB snapshot |
| ADR 0011 / `02-containers.md` §2.8 | "quarterly plain `rsync -aHAX` to a disk at a relative's house" — **unscoped** |

An unscoped `rsync -aHAX` of the data root is the reading a tired maintainer will implement in
a shell script three years from now, and it puts the DNS API credential, the Caddy TLS private
key and ACME account key (`var/caddy`, not excluded) on an unencrypted disk in someone else's
house on a quarterly rotation. Even under the *narrow* reading, the **DB snapshot is in scope**,
and it carries the admin password hash, the hashed device tokens, and — per finding 2 — per-link
PIN hashes. A 4–6 digit PIN hash on an unencrypted offsite disk is offline-brute-forced in
seconds regardless of Argon2id parameters.

**Why blocker:** the storage layout is being frozen *before any data lands* (ADR 0005,
OPEN-QUESTIONS #7). Moving secrets out of the data root later means touching the migration
runbook, the backup scripts and the systemd unit simultaneously.

**Suggestion.**
1. Move every secret out of the data root: a root-owned `0600` `/etc/qmember/secrets.env`
   (`EnvironmentFile=` in the unit) for the DDNS/registrar token and any future API keys.
   Add it to the existing "secrets that do **not** travel in the data dir" list in
   `03-key-flows.md` (e), which already names the Tailscale node key and restic credentials —
   this credential belongs in that list and is currently absent from it.
2. Scope the DNS API token to a single zone (better: a single record) if the registrar supports
   it — Cloudflare and Porkbun both do. Make "registrar must support scoped API tokens" a
   selection criterion in OPEN-QUESTIONS #1, alongside "must have a DNS API".
3. Define the plain leg **positively and negatively** in ADR 0011: include-list
   (`media/`, sidecar tree, `ARCHIVE-README.txt`, the `VACUUM INTO` DB snapshot); never-list
   (`config/`, `var/caddy`, `var/incoming/`, `derived/`). Ship it as an `--files-from` /
   `--exclude-from` file committed in the repo, not as prose.
4. Consider shipping the plain leg with a **metadata-only DB** (or no DB at all — the sidecars
   are the system of record by ADR 0005, so the DB adds convenience, not recoverability) to
   keep auth material off that disk entirely.

---

## BLOCKER 2 — `POST /m/{slug}/pin` is a public login form, and four documents claim none exists

**Where:** `02-containers.md` §2.1 (public listener route list) vs. `01-context.md` §4,
`02-containers.md` §2.1 component diagram, ADR 0007 Consequences, `selfhost-ops.md` row 17.

The public listener's own route list includes `POST /m/{slug}/pin`. Every security *rationale*
in the project says it does not:

- `01-context.md` §4 diagram: "HTTPS 443 — **GET only**, capability URLs"
- `01-context.md` §4 prose: "a Go binary behind Caddy answering **GET requests**… **No login
  form**, no registration, no upload endpoint, no admin path. This is what makes the ops
  research's rejection of fail2ban/CrowdSec/WAFs sound rather than negligent."
- `02-containers.md` §2.1 diagram: `PUB[Public listener … GET-only viewer plane]`
- ADR 0007 Consequences: "**No public login form exists** → fail2ban/CrowdSec/WAF are correctly
  out of scope"
- `selfhost-ops.md` row 17: "With no public login form there is nothing to brute-force"

So the single premise used to delete an entire defence category from the project is false as
designed. That would be a documentation problem if the endpoint were cheap; it is not:

- **Unauthenticated memory-exhaustion DoS.** `backend-stack.md` §5 specifies the PIN as
  "4–6 digits, Argon2id-hashed, rate-limited" **without any parameters**; the only Argon2id
  parameter set anywhere in the project is the admin password's, in §6 ("64 MB memory, t=3,
  p=2"). That is therefore what a developer will reuse for the PIN. Argon2id is *memory-hard by
  design*, so N concurrent public POSTs allocate N × (chosen memory); on the "modest specs" box
  of the brief that OOM-kills the archive server. The problem is not the specific number — at
  *any* parameter setting this is the only public endpoint performing expensive crypto,
  reachable by anyone who knows one slug, so it needs an explicit concurrency cap and its own
  documented parameters.
- **Rate limiting is keyed on the wrong axis.** A 4–6 digit PIN is 13–20 bits. Per-IP limiting
  (the design's stated mechanism) is defeated by any attacker with an IPv6 /64 or a botnet, and
  a leaked link is exactly the scenario where an attacker has one valid slug and unlimited
  attempts against one short secret.

**Suggestion.** Pick one and make the documents consistent:

- **(a) Drop the PIN mechanism from v1.** Defensible: OPEN-QUESTIONS #8 already recommends
  shipping it "default **off**". Removing it keeps the public plane genuinely GET-only, keeps
  the fail2ban/WAF rejection honest, and removes PIN hashes from every backup leg (finding 1).
  My recommendation, given that the PIN also fails against the primary threat (finding 10).
- **(b) Keep it, and pay for it.** Then: per-**link** attempt counter with lockout and an admin
  alert (the real control; per-IP limiting is supplementary at best); a global semaphore of 1–2
  concurrent KDF operations on any public path, with a fast 429 beyond it; modest KDF parameters
  (with a lockout, memory-hardness buys little and costs availability); no title, no poster, no
  OpenGraph metadata on the gated page; and edit all five passages above to say "one public
  POST, rate-limited and locked out per link" instead of "GET only". If ADR 0009's consequence
  "the entire fail2ban/CrowdSec/WAF category is correctly out of scope" is retained, it must be
  re-justified against a form that accepts a guessable secret.

---

## MAJOR 3 — The "delete-less offsite credential" is not implementable on the recommended target

**Where:** `01-context.md` §4 Boundary 3; ADR 0011 Decision; `02-containers.md` §2.8 row 2;
`OPEN-QUESTIONS.md` #5.

Boundary 3 is stated as a hard property:

> "Root on the home server must NOT be able to destroy the archive: offsite restic credential
> on the host is WRITE/READ ONLY (no delete)" — `01-context.md` §4
>
> "Hetzner Storage Box with a **write/read-only, delete-less credential** — the privileged prune
> key lives only in the password manager" — ADR 0011
>
> "offsite; host compromise cannot erase it" — `02-containers.md` §2.8

Hetzner Storage Box sub-accounts do not offer this. The available permission model is
**read-only or read-write** (plus per-protocol reachability toggles); a directory can be marked
read-only, which blocks uploads *and* deletes together. There is no append-only or no-delete
mode over SFTP/SSH. restic must write, therefore the credential must be read-write, therefore it
can delete — and it can also *read the entire backup history*, so a compromised host exfiltrates
every past version of the archive, not just the current one.

Net effect: Boundary 3, as written, is delivered only by the unplugged USB disk and the
quarterly plain disk. That may be acceptable, but the document currently claims a control that
does not exist, which is the most dangerous kind of documentation error.

**Suggestion.** Three real options, in my order of preference:

1. **rest-server in `--append-only` mode on the VPS.** The VPS is already in the design hosting
   a restic repo (`02-containers.md` §2.8 row 3b), so this delivers a genuinely append-only leg
   with **zero new dependencies**. Its limitation is capacity — it is the metadata leg, not the
   media leg — so state plainly which leg carries the append-only property.
2. **Backblaze B2 for the media leg**, with an application key lacking `deleteFiles` (and
   `hideFiles`) plus Object Lock. restic needs only `listBuckets`/`listFiles`/`readFiles`/
   `writeFiles` for backup; the documented caveat is that restic wants to remove its own
   `locks/` entries and will complain, so pair it with `--no-lock` on the nightly job and verify
   before committing. This changes OPEN-QUESTIONS #5's recommendation from (a) Hetzner to
   (b)/(c) — currently #5 recommends Hetzner purely on flat pricing, with no mention that the
   choice determines whether Boundary 3 is real.
3. **Keep Hetzner and correct the claim.** Rewrite Boundary 3 as "the offsite cloud leg is
   delete-capable from the host; ransomware/compromise containment rests on the unplugged USB
   disk and the quarterly plain disk", and add "days since the USB disk was last plugged in" to
   `/healthz` — because under this option that disk is now load-bearing for compromise
   containment, not merely a convenience.

In all three cases, add a line to ADR 0011 acknowledging that **no leg is confidentiality-safe
against a compromised host** except the two offline ones.

---

## MAJOR 4 — `/healthz` is publicly exposed and is a reconnaissance document

**Where:** `02-containers.md` §1 diagram (`KUMA -- "GET /m/canary, range req, DNS-vs-WAN check,
/healthz" --> CADDY`) and §2.1 (`/healthz` listed on the binary, not on the admin listener);
ADR 0017; `selfhost-ops.md` line 268 (`curl -fsS http://127.0.0.1:8080/healthz` — the **public**
listener port).

The documents are also internally ambiguous about where this endpoint lives: `02-containers.md`
§2.1 lists `health` under the **admin** listener's `/api/v1/*` routes, while the same file's
diagram routes Kuma's `/healthz` check through Caddy and `selfhost-ops.md` curls it on `:8080`.
So this is not a diagram infelicity — the plane assignment is genuinely unsettled and needs a
decision, not a clarification.

ADR 0017 makes `/healthz` "the single integration point" and enumerates its contents:
`schema_ok`, `db_ok`, backup/check/scrub/drill ages, hash mismatches, dangling rows, disk free,
media counts. The monitoring arrow goes through Caddy, and the sample curl targets `:8080`, so
this document is internet-reachable.

Two problems. First, it publishes the archive's **weakest moment** to anyone who finds the
hostname (which is public — see finding 13): "backups 40 days stale, disk 97% full, 3 hash
mismatches, last verified restore 300 days ago". Second, `media_counts` is a privacy leak in its
own right: the size and growth rate of a family archive, queryable by anyone, forever.

**Suggestion.** Put the detailed document on the **admin (tailnet) listener** and make the VPS a
tailnet node — Uptime Kuma can then assert the full JSON over WireGuard, which is strictly better
monitoring anyway (it works even when Caddy or the public path is broken). Keep on the public
plane only what an outside-in check genuinely needs: the canary-slug page, a range request, and
TLS expiry. If a public liveness probe is still wanted, put it on a **different path** (`/up`,
static `200 {"ok":true}`, no fields) and keep `/healthz` itself admin-only — otherwise it
collides with the negative exposure monitor proposed in finding 6, which asserts that
`/healthz` is *not* publicly reachable. Update ADR 0017's "single integration point" wording,
resolve the §2.1-vs-diagram ambiguity above, and change the `selfhost-ops.md` curl example to
`:8081`.

---

## MAJOR 5 — The admin plane has no TLS: the `Secure` cookie is impossible and Android must permit cleartext

**Where:** ADR 0009 (`100.x.y.z:8081`), ADR 0007 (admin session cookie), `backend-stack.md` §6
("cookie with `HttpOnly`, `Secure`, `SameSite=Lax`, `Path=/admin`"), ADR 0013 / `02-containers.md`
§2.4 (app talks to `/api/v1` over the tailnet).

ADR 0009 binds a **plain HTTP** listener to the Tailscale address. A `Secure` cookie is not sent
over `http://`, so the specified session cookie cannot work as specified. The two ways a developer
resolves this at 23:00 are both bad: drop `Secure` (and then a future decision to put `/admin`
behind Caddy silently leaks the session token in cleartext), or ignore the contradiction and
debug a login that mysteriously never persists.

The Android side has a second, sharper consequence: with `targetSdk 36`, cleartext HTTP is
blocked by default. Because the server URL is runtime configuration (OPEN-QUESTIONS #4), a
per-domain `networkSecurityConfig` exception is not possible — you cannot name a host you do not
know at build time. The practical outcome is `cleartextTrafficPermitted="true"` in the base
config, i.e. the APK's entire network security policy weakened, permanently, and a bearer device
token travelling in plaintext over the local Wi-Fi segment between the app and tailscaled.

**Suggestion.** Terminate TLS on the admin listener using **`tailscale cert`** (Let's Encrypt
cert for the node's MagicDNS name, renewed by a systemd timer — one more timer, already the
project's chosen idiom). Then: `Secure` cookies are honest, HSTS applies, the Android app keeps
`cleartextTrafficPermitted=false`, and the app's base URL is a stable `https://<node>.<tailnet>.ts.net`
name rather than a `100.x` address that changes if the node is re-created. Note in ADR 0009 that
`tailscale cert` publishes that hostname to Certificate Transparency, so the machine name should
not identify the family. Add the renewal timer to the dead-man-switch list in ADR 0017 — an
expired admin cert is a silent failure that surfaces the next time you try to upload.

If TLS on the admin plane is rejected, then ADR 0007 must explicitly document the cookie as
non-`Secure`, justified by WireGuard transport, with a written prohibition on ever proxying
`/admin` through Caddy.

**Same cookie, second defect — this one breaks v1 on day one.** `backend-stack.md` §6 specifies
`Path=/admin`, but the browser upload page (which ADR 0008 ships **before** the Android app,
i.e. it is the only ingest path in v1) posts tus requests to `/api/v1/uploads`. A `Path=/admin`
cookie is **not sent** to `/api/v1/*`, so every upload request arrives unauthenticated. The fix
a developer reaches for at 23:00 is "disable the CSRF/auth check on the upload endpoint", which
is precisely the wrong repair. Decide the scoping deliberately now: either serve the upload API
under `/admin/api/v1/` (keeping the narrow cookie path), or use `Path=/` on the admin listener —
which is harmless, because that listener serves nothing else — and keep the CSRF synchroniser
token as the state-changing-request control. Record the choice in ADR 0007 next to the cookie
attributes.

---

## MAJOR 6 — Socket binding can fail *open*, and nothing continuously verifies it

**Where:** ADR 0009 ("Enforcement by socket binding, not routing: a tailnet-bound listener is
unreachable from the internet even if every proxy line is wrong"); `03-key-flows.md` (e) step 9;
ADR 0015 (pairing code).

The claim is true — *if the bind succeeds on the intended address*. The tailnet IP is assigned by
tailscaled after boot, so on a cold start (or after a Tailscale outage, key expiry, or node
re-creation) the bind to `100.x.y.z:8081` fails. The failure modes are:

- A convenience fallback to `0.0.0.0` or `""` → **the upload/admin plane, including the login
  form and the tus endpoint, is exposed to the internet** the moment the router forwards 8081,
  and — more likely — to the entire home LAN including IoT devices. Silent, permanent, invisible.
- No fallback but no retry → the service serves the public plane fine and admin never comes up;
  nobody notices until the next upload.

Exposure is verified exactly once, manually, during hardware migration ("`/admin` NOT reachable
publicly", `03-key-flows.md` (e) step 9). A one-time check of a property that can regress on any
reboot is not a control.

Second, related surface: the tailnet is treated as uniformly trusted. Every node on the tailnet
(a family laptop, a future TV, a compromised phone) can reach the admin login and the pairing
endpoint. And ADR 0015 specifies "an 8-character typed code" without an alphabet, entropy, TTL,
or attempt cap — 8 digits is 26 bits, brute-forceable from a tailnet node in minutes if the
endpoint is unmetered.

**Suggestion.**
1. **Fail closed, explicitly.** The admin listener binds to a configured address or the process
   exits non-zero. No wildcard fallback, ever — write this into ADR 0009 as a code-level
   invariant, and add a unit test that a config without an explicit admin bind address refuses
   to start. `After=tailscaled.service` plus a bounded retry loop handles the boot race;
   `Restart=on-failure` handles the rest.
2. **Make exposure a permanent negative monitor** in ADR 0017: from the VPS, assert that
   `https://<domain>/admin`, `/api/v1/health` and `/healthz` all return **404** — alert on 200,
   401 or 403. This catches the fallback bug, a Caddyfile mistake, and a router port-forward
   typo, from outside, every 60 seconds. Note the interaction with ADR 0007's "never 404" policy:
   the friendly page must be reachable **only** under `/m/` and `/g/`; a catch-all that returns
   200 for unknown top-level paths would defeat this monitor and must be prohibited.
3. **Tailscale ACLs**, tagging the server and restricting `:8081` to the owner's two devices —
   the tailnet's own authorization layer is currently unused. Plus 2FA on the Tailscale account,
   since that account is now equivalent to network-level admin access.
4. Specify the pairing code in ADR 0015: ≥40 bits from a Crockford-style alphabet, TTL ≤10 min,
   single-use, ≤5 attempts then invalidate, rate-limited endpoint.

---

## MAJOR 7 — Link state must be enforced on the byte routes, and group pages silently widen capability scope

**Where:** ADR 0007 (link states); `03-key-flows.md` (c); `02-containers.md` §2.1 (public routes
`/m/{slug}`, `/m/{slug}/media`, `/m/{slug}/original`, `/m/{slug}/poster.jpg`, `/g/{slug}`).

Two authorization gaps, both of the kind that pass every happy-path test:

**(a) Four byte-serving routes, one documented check.** `03-key-flows.md` (c) describes the
state machine (active / gated / removed) as a property of *the page*. `/m/{slug}/media`,
`/m/{slug}/original` and `/m/{slug}/poster.jpg` are separate handlers. The single most probable
security bug in this codebase is that "removed" and "gated" are enforced on the HTML page while
`http.ServeContent` keeps happily serving the bytes — i.e. revocation appears to work in the
admin UI and does nothing for anyone who saved the media URL, and a PIN gate is bypassed by
requesting `/media` directly. The poster route is the same leak in miniature: a poster frame of
a "removed" memory is still a frame of the memory.

**(b) Capability scope is transitive and undefined.** `03-key-flows.md` (c) says "group QR:
`GET /G/{slug}` → group page lists member memories". So **one leaked group QR exposes every
memory in the group** — a legitimate design (that is what a group QR is *for*) that nobody has
written down as a consequence. The unstated direction is worse: if `/m/{slug}` renders "part of
group X" with a link (the sidecar holds group refs, so it is the natural thing to build), then
**one leaked memory link escalates to the entire group**, and the album owner's mental model —
"I gave my cousin one link" — is wrong.

**Suggestion.**
1. Make link-state resolution a **single middleware** in front of every `/m/` and `/g/` route,
   returning a typed decision that handlers cannot bypass. Required CI test matrix: for each
   state × each of the four sub-routes × (group page, member listing), assert the expected
   status. Add it to the non-negotiable test list in `03-key-flows.md` (f) step 1 alongside the
   golden QR test.
2. Decide and document the containment rule. My recommendation: **capability scope never
   expands upward.** A memory page shows its group *title* as text but never links to `/g/`;
   navigating to siblings requires holding the group's own slug. Group pages must re-evaluate
   each member's state independently and omit removed/gated members rather than listing them.
3. State the group-QR consequence explicitly in ADR 0007 and surface it in the admin UI at
   QR-generation time — "printing this code shares all 14 memories in this group" — since
   printing is the irreversible step.

---

## MAJOR 8 — ffmpeg/ffprobe is the project's main RCE surface, and "originals are sacred" is a convention, not an OS invariant

**Where:** ADR 0006; `02-containers.md` §2.1 (ffmpeg "via `os/exec`") and §2.7
(`ProtectSystem=strict`, single `ReadWritePaths=/srv/qmember`).

Every uploaded file is fed to `ffprobe` and often to `ffmpeg` — the largest attack surface in the
system by orders of magnitude, and the only component parsing complex attacker-influenced binary
formats. "Attacker-influenced" is not theoretical: the browser upload page accepts arbitrary
files, a compromised paired phone can upload anything, and the realistic benign case is the owner
re-uploading a clip a relative sent over WhatsApp.

Two specific gaps beyond "ffmpeg has CVEs":

- **No protocol restriction.** ffmpeg's demuxers follow external references (HLS playlists,
  `concat`, `subfile`, `http`). A crafted container can make the transcoder read arbitrary local
  files into an output video, or make outbound network requests from inside the home network.
  `-protocol_whitelist file` and explicit `-f <demuxer>` are one-line mitigations that are
  currently unspecified.
- **The transcode child can write anywhere under `/srv/qmember`.** ADR 0006 asserts "Originals are
  sacred: stored byte-for-byte forever, never transcoded in place" — but with a single
  `ReadWritePaths=/srv/qmember`, that is enforced only by the Go code being correct. An ffmpeg
  compromise (or a bug in an output-path template) can overwrite originals, sidecars, and the DB.
  For a project whose top-ranked non-functional priority is durability of originals, the
  strongest available enforcement is free.

**Suggestion.** Split the unit's privileges instead of sharing one:
`media/` mounted **read-only** for the transcode child, `derived/` and `var/` writable;
run it as a transient scope (`systemd-run --scope -p …`) or a separate hardened unit with
`NoNewPrivileges`, `PrivateTmp`, `PrivateDevices`, `ProtectHome`, `IPAddressDeny=any`
(transcoding needs no network at all), `SystemCallFilter=@system-service`, `MemoryMax=`,
`CPUQuota=`, and a wall-clock timeout. Invoke ffmpeg with `-nostdin`, `-protocol_whitelist file`,
explicit input format, and never a shell. In the Compose alternative, mirror this with a
`read_only` container and a `media/` bind mounted `:ro`. Record it in ADR 0006 (or a new
hardening ADR) so it is not lost — and note that the Compose path must keep this equivalent,
per the "thin wrapper" constraint in `02-containers.md` §2.7.

---

## MAJOR 9 — Content-type confusion turns an upload into same-origin script on the archive domain

**Where:** ADR 0006 (serving via `http.ServeContent`); ADR 0008 (integrity = SHA-256 only);
`02-containers.md` §2.2 (`media/YYYY/MM/<ULID>/original.<ext>`) and §2.3 (Caddy sends `nosniff`,
CSP unspecified).

The stored filename is `original.<ext>` and the sidecar records the "original filename", so the
extension is client-influenced. `ffprobe` is used to decide *transcoding*, not to *validate type*,
and ADR 0006 does not say what happens when ffprobe cannot identify a file. Integrity is verified
(SHA-256) but authenticity of type is not.

Consequence: upload `x.html` or `x.svg`, get `/m/<slug>/media` serving it **inline with
`text/html` / `image/svg+xml` from the archive's own origin**. That is stored XSS on the domain
that printed paper points at — able to read any PIN cookie, rewrite any memory page a relative
is looking at, and exfiltrate slugs. `Content-Disposition: attachment` protects `/original`, but
`/m/{slug}/media` is explicitly inline and "serves web.mp4 if it exists, **else original**", so
anything without a derivative is served inline. `nosniff` does not help when the declared type is
already `text/html`.

**Suggestion.**
1. **Type is decided by the server, from ffprobe, against a whitelist** — mp4/m4a/webm/mp3/wav/
   flac/ogg and nothing else. Derive both the stored extension and the served `Content-Type` from
   the probed container; never from the client-supplied filename (keep that in the sidecar as
   metadata only). Anything ffprobe cannot identify as audio or video is **rejected at finalise**
   (the upload has not become a memory yet, so nothing is lost) or quarantined and never served
   inline. Add this to ADR 0008's finalise contract next to the hash check.
2. **Specify the CSP** in `02-containers.md` §2.3, where it is currently only named:
   `default-src 'none'; img-src 'self'; media-src 'self'; style-src 'self'; form-action 'self';
   frame-ancestors 'none'; base-uri 'none'`. Decide **now** to use an external stylesheet — a
   server-rendered page with inline `<style>` forces `'unsafe-inline'` and quietly guts the
   policy. `frame-ancestors 'none'` also stops a third party framing memory pages.
3. Forbid HTML in the admin-supplied `notice_text` and titles (`html/template` autoescapes; the
   temptation to allow markup in the "removed" notice is the thing to pre-empt in writing).
4. The viewer page should contain **no outbound links** — a page with a link plus a
   `no-referrer` regression is how a slug escapes.

---

## MAJOR 10 — The PIN gate does not address the primary leak, and there is no leak-response playbook

**Where:** ADR 0007; `backend-stack.md` §6 ("`pin` → Asks for the **printed** PIN");
`03-key-flows.md` (c); `OPEN-QUESTIONS.md` #8(iii).

The primary threat to a capability URL in a photo album is **the album**: a guest at a family
gathering photographs a page; the album is lent out, inherited, sold at an estate sale, or
discarded. Against that threat the research's own PIN model — "asks for the **printed** PIN" —
provides nothing, because both factors are on the same piece of paper. The PIN's actual value is
narrower and worth stating: it defends against the URL being *forwarded* (chat, email, a blog
post) by someone who does not also relay the PIN. OPEN-QUESTIONS #8(iii) offers the mechanism
without saying which threat it addresses, so the owner cannot make a real decision.

Second, the response to the incident the design itself calls most likely is fatalism:

> "per-link daily byte budget with a hot-link alert (a leaked link is the most likely incident,
> and *noticing* is the only useful response)" — `03-key-flows.md` (c)

Noticing is not the only response — the state machine already provides gate and remove. What is
missing is (i) the ladder, written down, (ii) **enforcement**: an alert arrives *after* a
multi-gigabyte `/original` has been pulled repeatedly, which on a residential uplink also
saturates the household's connection and takes playback down for everyone else, and (iii) a bulk
action. If a set of links leaks (a stolen laptop, a shared cloud folder of QR PDFs, a lost
album), the admin UI as described requires per-link edits.

**Suggestion.**
1. If the PIN is kept (finding 2b), define its **provenance**: one PIN per album or per group,
   never printed on the label, written on the album's inside cover or communicated verbally.
   Document explicitly which threats it does and does not address, in ADR 0007 and in
   OPEN-QUESTIONS #8(iii).
2. Make the byte budget **enforcing**, not merely alerting: past N× the media size per link per
   day, serve a friendly 429/"try again later" page rather than bytes. Cap concurrent range
   streams per link. This is ~30 lines and it protects both the archive's bandwidth and the
   household's connection.
3. Write the response ladder into ADR 0007 as a runbook: *alert → look at the access pattern →
   gate (PIN) → mark removed with a `notice_text` → decide whether to reprint*. Add a bulk
   "gate/remove all links in group / all links printed in batch N" admin action, and record the
   **print batch** on each link so "everything on that sheet" is a selectable set. That last
   detail is cheap now and impossible to retrofit onto paper later.
4. Add to ADR 0002/0014's printing checklist: *decide sensitivity before printing* (already in
   `backend-stack.md`, missing from the ADRs) — and consider that "do not print a QR for this
   one; keep it tailnet-only" is a legitimate per-memory choice the admin UI should offer.

---

## MAJOR 11 — Confidentiality at rest is undecided everywhere, and the offsite envelope sits with the offsite disk

**Where:** `01-context.md` §3 (relative's house row) and §4 (Boundary 3); ADR 0011 (envelope);
`OPEN-QUESTIONS.md` #6, #17; `selfhost-ops.md` §5.1.

The words "encrypt" and "at rest" appear nowhere in the architecture except as restic's
built-in property. Consequences:

- **The live box is plaintext.** Burglary of a home server is more probable than remote
  compromise of a GET-only Go binary, and it yields the entire archive. There is no decision
  recorded — not even "we accept this".
- **Failed-disk disposal is unaddressed.** Over 20 years, a mirror will shed several disks
  (RMA, e-waste). Each one leaves the house with family video on it. `03-key-flows.md` (e)
  step 12 covers wiping the *old box* but not individual disks.
- **OPEN-QUESTIONS #6 presents a false dichotomy.** Option (a) unencrypted / option (b) LUKS with
  the passphrase in a sealed envelope elsewhere. The third option is better than both:
  **LUKS with the passphrase printed on paper inside the disk's own case**, plus in
  `ARCHIVE-README.txt` and in the succession envelope. Recoverability is preserved almost
  exactly (whoever has the disk has the passphrase; the cost is one documented `cryptsetup open`),
  while casual burglary, resale, and the disk quietly becoming a household spare are all
  defeated. #6's framing — "every layer of protection weakens [recovery]" — is only true when the
  key is stored somewhere else.
- **An internal contradiction about the envelope.** ADR 0011 puts the sealed restic-password
  envelope "in a different building"; `01-context.md` §3 puts it *at the relative's house*, in
  the same row as the plain-file disk. Under the second reading, one household holds the plain
  copy **and** the key to the encrypted offsite repo — a single burglary, or one untrustworthy
  visitor, yields everything. That is the whole archive's confidentiality resting on one
  household, which no document acknowledges as a decision.

**Suggestion.**
1. Add a short **"Confidentiality at rest"** subsection to `01-context.md` §4 (or a new ADR
   0018) that states a decision for each location: live box, USB restic disk, cloud repo, plain
   disk, envelope. Silence here reads as oversight; an explicit "accepted, because X" reads as
   engineering.
2. Live box: my recommendation is **LUKS with a TPM-sealed key** (`systemd-cryptenroll
   --tpm2-device=auto`) — unattended reboots keep working (which matters: unattended-upgrades
   with a reboot window is in the design), while a stolen or RMA'd *disk* is worthless. Document
   the recovery key in the succession envelope, and record the failure mode honestly: TPM/board
   replacement requires the recovery key, so the drill must test unlocking from it.
   If rejected, write down "plaintext on the live box, accepted because unattended reboot beats
   theft confidentiality" — that is a defensible answer, just not an unstated one.
3. Add "`cryptsetup luksErase` or physical destruction of every disk that leaves the house" to
   the ops calendar in `selfhost-ops.md` §9 / the migration runbook.
4. Add option (c) to OPEN-QUESTIONS #6 as the recommendation, and **split the envelope from the
   disk**: restic password envelope at a third location (a second relative, a bank box, a
   notary — OPEN-QUESTIONS #17's "second person" need not be the same household as the disk).
   Fix the `01-context.md` §3 / ADR 0011 contradiction whichever way is chosen.

---

## MINOR 12 — Data-egress hygiene: the canary is a real memory, and logging/telemetry rules are unspecified

**Where:** ADR 0017 ("the canary-slug page (**a real permanent memory** created for this)");
ADR 0007 ("slugs hashed in access logs"); `02-containers.md` §2.3, §2.4.

Three places where memory data or capability URLs end up somewhere nobody chose:

- **The canary.** Its capability URL must live in Uptime Kuma's config on a €4 VPS, in that
  VPS's database and backups, in every notification message, and in two alert channels. If the
  canary is a real family memory, that memory is effectively published to a rented box and a
  notification provider. Make the canary a **synthetic, non-sensitive asset** — a test tone, a
  title card, a colour-bar clip — permanently pinned and documented as "not a memory; do not
  delete". Zero cost, and it removes a whole class of embarrassment.
- **Slug logging.** ADR 0007 says "slugs hashed in access logs" and `backend-stack.md` says "no
  slug in server access logs by default". State the requirement in one place and make it cover
  every sink, not just Caddy: **no full slug in the Caddy access log, in qmember's own logs, in
  journald, in tus upload metadata, or in error pages/tracebacks.** Caddy can hash or elide the
  URI field via log field filters — verify the exact filter syntax against current Caddy docs
  when writing the Caddyfile rather than trusting a doc. Also bound retention of the per-link
  access counters the byte budget needs: they are a log of who watched which memory when.
- **No telemetry in the APK.** `02-containers.md` §2.4 lists what the app does *not* use (Hilt,
  nav) but never states the security-relevant one. Add the invariant: **no analytics, crash
  reporting, or telemetry SDK ships in the APK** — a Crashlytics-class dependency would send
  device tokens, server hostnames and capability URLs to a third party from breadcrumbs and
  stack traces. Enforce with a dependency allowlist check in CI, since this regresses by
  transitive dependency, not by decision.

---

## MINOR 13 — The leak-vector inventory stops at `Referer`; the real paths are unfurlers, CT logs, and the label itself

**Where:** ADR 0007 ("Capability URLs leak by default (Referer headers, crawlers, logs)");
ADR 0002 (human-readable fallback + provenance line); `OPEN-QUESTIONS.md` #1.

`Referrer-Policy: no-referrer`, `noindex` and robots.txt are correct and cover the vectors the
docs name. The vectors that will actually leak these URLs are absent:

- **Messenger link previews.** The moment a relative pastes a memory link into WhatsApp,
  Telegram, Signal (link preview on), iMessage, Slack or Discord, that platform's crawler
  fetches the URL server-side. `X-Robots-Tag` and robots.txt do not stop unfurlers. The URL —
  and any preview image — is now held by a third party, and the fetch will also trip the
  hot-link byte budget as a false positive. Mitigations: ship **no OpenGraph/Twitter-card tags
  and no poster in page metadata**, so an unfurl yields a title-less, image-less card; whitelist
  the common unfurler user-agents out of the byte-budget alert to keep it credible; and put one
  sentence in the viewer page and in `ARCHIVE-README.txt`: *this link is the key — share the
  album, not the link.*
- **Certificate Transparency.** The domain is published in public CT logs the moment the first
  certificate issues, permanently and searchably. So hostname obscurity is worth exactly zero
  in the threat model (fine — the entropy is in the slug), but it makes the **domain name a
  privacy decision**: a surname- or family-identifying domain publicly associates a family with
  an archive endpoint forever. OPEN-QUESTIONS #1 evaluates candidate names only on QR density
  and independence; add "non-identifying" as a criterion, and apply the same rule to the
  Tailscale machine name if finding 5's `tailscale cert` is adopted.
- **The printed label is the weakest link and that is by design.** ADR 0002 prints a
  human-readable fallback code *and* a provenance line naming the domain, so a legible photo of
  the label yields the URL even if the QR is blurred. This is a deliberate, correct trade for
  longevity — but it should be stated in ADR 0007's threat model, because it caps what any
  server-side control can achieve. It also argues for keeping the provenance line minimal (the
  bare domain, no family name, no "Memories of …").
- Browser history/URL sync to the viewer's cloud account is unavoidable; name it as accepted so
  nobody later "fixes" it with expiring links, which ADR 0007 correctly rejects.

---

## MINOR 14 — Public-repo discipline is documented but unenforced, and one required test needs a domain

**Where:** `OPEN-QUESTIONS.md` #4 ("no secrets/domains/slugs/pairing codes ever in commits,
issues, or test fixtures"); ADR 0014 / `03-key-flows.md` (f) (golden QR test);
`02-containers.md` §2.10.

The discipline is exactly right and rests entirely on the maintainer never slipping — while the
golden QR test *needs a hostname to encode*, and the natural implementation encodes the real
one. Once it lands in public git history it is there permanently (and CT logs make the domain
public anyway, so this is about slugs, pairing codes and DDNS/registrar tokens more than the
hostname).

**Suggestion.** In `02-containers.md` §2.10, make the discipline mechanical: a secret scanner
(gitleaks or a ~10-line grep for the real domain, `100.` addresses, base32 slug patterns and
token prefixes) as a **required CI check plus a pre-commit hook**; test fixtures use a reserved
example domain (`example.com`, `example.invalid`); the real domain is runtime config with no
default compiled in. Also enable GitHub secret scanning and push protection on the repo. If the
repo goes public, the Android signing key and its password must be provably absent from CI — say
so in the ADR, not only in the open question.

---

## What I checked and found sound

Worth recording so it does not get re-litigated: 128-bit slugs make enumeration a non-issue and
correctly retire the WAF/fail2ban category (once finding 2 is resolved); slug-scoped media paths
mean there is no separate media-object namespace to enumerate; internal ULIDs never appear in a
public URL (keep it that way — a CI assertion that the public plane neither accepts nor emits an
internal identifier is a cheap way to hold the line); soft link states beat 404s and *are* real
revocation server-side (the paper stops working — what is irrevocable is the pointer, not the
capability, and ADR 0007's framing slightly undersells its own mechanism); hashed device tokens,
per-device revocation, and denying the app any delete/link-state power are all correct;
CSRF via `SameSite=Lax` plus a synchroniser token is the right belt-and-braces choice (the
cookie's `Path` scoping is *not* sound — see the second half of finding 5).

---

## Recommended reading order for fixes

1. BLOCKER 1 — before the storage layout is frozen (it gates provisioning).
2. BLOCKER 2 — decide keep-or-drop the PIN; five passages change either way.
3. MAJOR 3 — it changes OPEN-QUESTIONS #5's answer, which the owner is about to give.
4. MAJOR 5, 6 — they change ADR 0009 and the Android network config, i.e. day-one code.
5. MAJOR 7, 8, 9 — write them into ADR 0006/0007/0008 as invariants + CI tests before the
   handlers and the ingest pipeline exist.
6. MAJOR 4, 10, 11 and the minors — before the first printed label and the first backup rotation.
