# Qmember — Open Questions for the Owner

**Status:** awaiting owner decisions, 2026-08-18 (revised the same date after the
durability/security/simplicity review pass — several questions narrowed or answered by ADRs
0018/0019 and the revised ADRs; numbering kept stable because ADRs reference it).
**Revised 2026-10-31** after the three-way review round (`explorations/`) and the owner's
direction on link identity (ADR 0020): #1, #6 and #8 updated; **#18–#22 added**. Numbers
#1–#17 are unchanged.
**Revised 2026-12-12** with the owner's first answers (`docs/FEEDBACK.md`): **#4, #13, #18 and
#19 are decided**; #10 is superseded by the owner's "server from source + app first" direction;
#7 and #9 now describe the eventual NAS, not the dev box (ADR 0022); **#23–#25 added**.
**Revised 2026-12-13:** **#25 decided** (ADR 0021 accepted); **#26 added and decided** (permanent names kept).
**#27 added** (2026-12-13, M1 slice 2): one Go module outside ADR 0004's dependency list.
**#12 decided** (2026-12-13): yes, invited family members (ADR 0023).
**#28 added** (2026-12-13): plain HTTP to host names during family testing (ADR 0023 §7).
**#27 and #28 decided** (2026-12-13, owner): #27 (a), `x/exp` accepted; #28 (b), private name suffixes.
**#22 decided** (2026-12-21, owner): photos and documents too (ADR 0024). **#29 added**: location data in photos.
**#21 decided** (2026-12-24, owner): printed album codes stay open (ADR 0025).

**Answered so far:** #4 public · #13 Go server, independent app stack · #18 Apache-2.0 ·
#19 date + random slug · #25 app stack (ADR 0021) · #26 names kept · #12 family members (ADR 0023) ·
#27 `x/exp` accepted · #28 private name suffixes over plain HTTP · #22 photos and documents (ADR 0024). **Needed before M1 code:** no open question;
the remaining M0 items are documents (ROADMAP M0).
Everything else gates later milestones; see each entry's "Blocks".

Each entry: the question, the options, the architect's recommendation, and what is blocked
until it is answered. Everything not listed here is settled (as *proposed*) in
`docs/architecture/decisions/`.

---

## 1. Domain: which name, which registrar, for how long?

**Question.** Which domain will the printed URLs live on — and are you committed to keeping
it registered for decades? Which registrar, and which **independent** email addresses (two,
neither on this domain nor on this server) receive renewal notices? Who is the second contact
who knows the domain matters?

**Criteria (revised — these are now requirements, not niceties):**
- Registrar with a DNS API that supports **scoped API tokens** (one zone; the token does
  DDNS + DNS-01 and must not be able to transfer or delete the domain — it lives on the box
  in `/etc/qmember/secrets.env`).
- **Non-identifying name**: CT logs publish the domain permanently and searchably at first
  TLS issuance, so the name itself is a privacy decision — no surname, no "memories-of-…".
  QR density favours short, but **as a label-size cost, not a limit** (revised 2026-10-31,
  measured table in ADR 0003): a host of ≤ 9 characters fits QR version 3 (≈ 18.5 mm label
  at 0.5 mm modules); 10–29 characters fit version 4 (≈ 20.5 mm). E.g. `qmb.de` → v3,
  `qmember.de` → v4. Choose the name you will keep for 20 years; length only buys sticker size.
- Registrar must support: registrar lock, prepaid account balance, multiple account
  contacts (the successor becomes one — ADR 0002).

**Options.** (a) A short dedicated 2nd-level `.com`/`.net`/`.org` bought for this purpose;
(b) a subdomain of a domain you already own (e.g. `m.<your-company>.de` — note this example
shape is identifying and is a ccTLD, so it fails two of the criteria above); (c) a
novelty/ccTLD short domain.

**Recommendation.** **(a).** Independence from anything else you run is worth real money.
Avoid ccTLDs (geopolitical risk) and small-registry gTLDs. Then run the ADR 0002 lifecycle:
max-term now, **annual top-up back to max** (runway never <~9 years), auto-renew against a
prepaid balance, RDAP expiry monitoring. (b) is acceptable only if the parent domain is
itself treated as a decades commitment — it couples the family archive to a business domain's
fate. Never (c).

**Blocks.** Printing the first real QR label; Caddy/DNS/lego setup; the canary monitor.
Development does not block (slug format is domain-independent; CI uses `example.invalid`).
Since ADR 0020 the slug, not the domain, is the identity of a printed code — but the domain
is still what makes a printed code open in *anyone's* browser, so it still gates printing.
Printing before the domain exists is #20.

## 2. Is the connection behind CGNAT — and can a public/static IPv4 be bought?

**Question.** Compare the router's WAN IP with `curl -4 ifconfig.co`. If they differ or the
WAN IP is in `100.64.0.0/10`, it's CGNAT. If so, will the ISP sell a public IPv4?

**Options.** (a) Real public IPv4 (possibly for a few €/month) + direct port-forward;
(b) CGNAT → VPS + WireGuard TCP-passthrough relay (ADR 0009).

**Recommendation.** **(a), and the price ceiling should be generous** — repriced by the
review pass: under (b) a rented third-party box sits **in the printed-QR path for 20 years**,
with its own OS to patch, its own provider risk, and the DNS record pointing at it. Buying a
static IPv4 deletes a permanent load-bearing dependency and is likely the cheapest durability
purchase available in the whole project. If (b) is truly unavoidable, ADR 0009 now specifies
the full treatment (VPS unattended-upgrades, 30-minute rebuild runbook, relay-vs-home
dead-man separation, config in the backed-up data root).

**Blocks.** The entire network exposure setup and whether a VPS exists at all (in the default
architecture it does not — ADR 0017).

## 3. Confirm the exposure split: public viewer plane, Tailscale-only admin/upload plane

> **Note 2026-12-12:** the split stands, but the private network is no longer assumed to be
> Tailscale. This homelab runs NetBird. See #24.

**Question.** Do you accept (i) public HTTPS exposure of the read-only, unguessable-link
viewer surface, and (ii) that uploading from your phone requires the Tailscale app (exempted
from battery optimisation), with uploads pausing when the tunnel is down?

**Options.** (a) As recommended (ADR 0009); (b) admin plane also public behind login+2FA;
(c) everything VPN-only.

**Recommendation.** **(a), unambiguously.** (c) fails the brief — relatives scanning paper
will not install a VPN. (b) creates a public login form and drags fail2ban-class machinery
and a redesigned threat model in with it; the entire hardening posture is priced on the
public plane being **GET-only** (now literally true — the PIN POST was cut, ADR 0007).

**Blocks.** Listener design, Android reachability UX, the security section of every runbook.
If you choose (b), ADR 0009 and the hardening plan must be rewritten before any code.

## 4. GitHub repository visibility (server and app)

> **Decided 2026-12-12 (owner): (a) public**, on the condition that secret protection is
> *actually in place* before the first push. Done on the planning branch: gitleaks config,
> fail-closed pre-commit hook, CI secret scan pinned by digest, clean full-history scan. The
> remaining steps are the publishing checklist in `ENGINEERING.md` §4.

**Question.** Public or private repos?

**Options.** (a) Public; (b) private with releases public; (c) fully private.

**Recommendation.** **(a) public** — it is the better 20-year story (someone can rebuild the
server from source in 2040). The discipline it demands is now **mechanical, not willpower**
(02 §2.10): gitleaks + push protection as required CI checks, test fixtures on
`example.invalid`, the real domain only in runtime config, the Android keystore provably
absent from CI. If that still feels risky, (b) is a fine compromise; avoid (c) — a private
repo makes the offline release copies in the backup set mandatory rather than belt-and-braces.

**Blocks.** CI/release pipeline configuration; decide before the first push.

## 5. Offsite backup target and standing budget

**Question.** Which offsite target, sized how, at what standing cost? A lapsed payment card
is a realistic archive-loss scenario — prepay where possible.

**Revised framing (review pass).** The offsite question is now also the **immutability**
question: Hetzner Storage Box has no delete-less credential, so containment comes from
**provider-side snapshots** (sub-accounts cannot touch them; console-only, 2FA — ADR 0011).
Snapshots and unpruned restic growth share the box quota, so **size at ≥3× the current
archive** and alert at 70% usage. The VPS metadata leg from the kickoff draft is gone (no
VPS — ADR 0017); the plain-file leg and the sidecar-carrying offsite repo cover metadata
redundancy.

**Options.** (a) Hetzner Storage Box (sized 3×, snapshot schedule daily-7 + monthly);
(b) Backblaze B2 with an application key lacking deleteFiles + Object Lock (real append-only,
but restic lock-file ceremony and per-GB pricing/egress); (c) both; (d) only disks at
relatives' houses, no cloud.

**Recommendation.** **(a)** — flat price, unlimited traffic means restore drills never
generate a bill or a hesitation, and provider snapshots deliver the containment property we
can actually have. **(c)** if ~2× the cost is fine; it deletes "my provider disappeared" from
the risk list. Not (d) alone: the cloud leg is the one that survives a house fire the same
week the rotated disk is home. Budget honestly: domain ~€1/mo equivalent + Storage Box
(3×-sized) — and no VPS in the default architecture.

**Blocks.** Completing ADR 0011's configuration (box size, snapshot schedule), the backup
scripts, the drill runbook.

## 6. The plain-file leg: which relative's house, and encrypted how?

**Question.** Is there a trusted relative's house for the quarterly-rotated plain-file disk —
and what protects it at rest?

**Settled by the review pass (ADR 0011/0019), independent of your answer:** the disk carries
**no TLS keys, no DB, no secrets** (media + sidecars + INDEX.csv + README + binary + static
restic); it is verified (scrubbed) at every rotation; the succession envelope lives in a
**third location**, never the same household as this disk.

**Options.** (a) Unencrypted plain files — readable in 2046 by anyone with the disk and the
printed README; (b) LUKS with the passphrase only in the remote sealed envelope;
**(c) LUKS with the passphrase printed on paper inside the disk's own case** (plus in
`ARCHIVE-README.txt` and the envelope).

**Recommendation.** **(c)** — recoverability costs one documented `cryptsetup open` by a
person already holding the passphrase, while casual loss, resale, and "it became a household
spare" are all defeated. (a) remains defensible if you trust the household and want
absolutely zero ceremony for the 2046 reader; (b) is the worst of both (couples this leg's
survival to the envelope's).

**(d) Added 2026-10-31 — which filesystem for this disk?** ADR 0011 specifies btrfs
`-m dup` (self-healing metadata, scrub at rotation). But btrfs and LUKS are unreadable on a
stock Windows/macOS machine, so "readable with no software" really means "with a Linux live
USB". Options: (d1) btrfs, and the printed README explains booting a live USB; (d2) **exFAT +
`SHA256SUMS`** (+ optional `par2`): readable on any computer, integrity checked by
`sha256sum -c` at rotation, no self-healing. Encryption interacts: (c) above needs LUKS
(Linux) or VeraCrypt (cross-platform) on top of either.
**Recommendation (d2) with (a) or VeraCrypt:** this leg exists for the person *without*
Qmember skills; other legs already provide self-healing.

**Blocks.** The quarterly rotation procedure and `ARCHIVE-README.txt` content.

## 7. Two disks in the box — confirm (filesystem itself is decided)

> **Re-scoped 2026-12-12 (ADR 0022):** this now describes the eventual **NAS** (#23), not
> the dev box, which has one disk and says so in `/healthz`. It gates the production
> milestone (M3), not M1.

**Question.** The filesystem choice is no longer open: **btrfs raid1, decided in ADR 0018**
(in-tree, survives unattended kernel updates; ZFS's DKMS failure mode is disqualifying for a
neglect-tolerant box; degradation is now monitored and the disk-failure procedure drilled).
What remains: will the box get **two disks**?

**Recommendation.** **Yes — buy the second disk.** Mirror + subvolume is simultaneously the
biggest durability win (bit-rot self-healing over 20 years) and the backup-consistency
mechanism (snapshot backups, ADR 0011). Single-disk btrfs is the documented degraded
fallback, flagged in `/healthz`. Converting later means a full data migration. Also note the
CPU requirement that now rides along: QuickSync-class hardware (see #9).

**Blocks.** Server provisioning — this is the first thing done to the box.

## 8. Retention, expiry, revocation, and deletion policy

**Question.** Four related policy calls: (i) Do printed links ever expire? (ii) Is "delete a
memory" a real requirement, and what does the person holding the paper see afterwards?
(iii) PIN gating? (iv) Should search engines be actively blocked?

**Options / Recommendation.**
- (i) **Never expire printed links.** Expiry on an unreprintable artifact is self-inflicted
  damage; opt-in expiry can exist for unprintable ad-hoc shares only. *(Revised 2026-10-31:
  those shares now exist as a designed feature — separate `/S/<token>` links, revocable,
  optional expiry, on any configured share host, not durable — following the owner's
  direction. ADR 0020 §5.)*
- (ii) Support **soft removal only**: the slug forever resolves to a dignified "this memory
  was removed" page (ADR 0007) — enforced on the **byte routes too**, and preserved across
  reindex/restore because link state lives in the sidecar (ADR 0005). True erasure, if ever
  demanded, is a separate destructive, logged admin flow.
- (iii) **Revised: do not ship the PIN gate.** The kickoff draft said "ship it, default off";
  the review showed it is a public login form that falsifies the GET-only security posture,
  an OOM lever (memory-hard KDF on the public plane), and useless against the primary threat
  (both factors are on the same piece of paper). v1 states: active/removed. A gated state is
  addable later without changing slugs (ADR 0007).
- (iv) **Yes** — robots.txt + `X-Robots-Tag: noindex` + no-referrer + **no OpenGraph/preview
  metadata** (messenger unfurlers ignore robots — ADR 0007).

**Blocks.** The removed-page copy; the admin UI's remove/bulk-remove affordances.

## 9. Storage budget (~2× for web copies) AND the CPU requirement

> **Re-scoped 2026-12-12 (ADR 0022):** (iii) is now a requirement on the NAS (#23). The dev
> box's i5-6300U has Skylake Quick Sync (H.264 encode, 8-bit HEVC decode), which is enough to
> exercise the pipeline. Transcoding defaults to off in development.

**Question.** (i) Is up to ~2× storage for H.264/AAC web copies of non-universal originals
acceptable — noting these copies are now **backed up** (they are the 2046 decodability hedge,
ADR 0005)? (ii) Should the app ever cap capture below device maximum? (iii) **New: is
QuickSync-class hardware (Intel N100/N305 or newer) acceptable as a box requirement?**

**Options / Recommendation.** (i) **Yes** — the alternative is occasional silent playback
failure, which violates the core promise; disk is the cheapest component. (ii) **No cap** —
resolution is unrecoverable, transcode cost is recoverable. (iii) **Yes** — software x264 on
a fanless box turns a 7 GB 4K HEVC clip into a many-hour thermally-throttled job and makes
restore-regeneration take days; QSV/VAAPI encodes the derived copy ~20× faster at
slightly-worse-encoder quality, which is the right trade for a *derived* copy (ADR 0006).

**Blocks.** Box purchase, disk sizing for box and backup targets, the app's capture defaults.

## 10. Confirm build order and the app strategy: browser upload page first, native app second, no PWA capture

> **Superseded 2026-12-12 (owner direction):** the first milestone is a development state
> where the server runs from source **and an Android app connects to it** (ROADMAP M1). The
> browser upload page still ships (M2) and stays the permanent app-free hedge; it is no
> longer the first ingest path. PWA capture stays rejected (ADR 0021 explains why a WebView
> app is not a PWA).

**Question.** Accept that v1 ingest is the tailnet-only browser upload page, with the Android
app following as an ergonomic upgrade — and that a capture PWA is rejected?

**Options.** (a) As recommended (ADR 0008/0013); (b) app-first; (c) PWA instead of native.

**Recommendation.** **(a).** The archive starts filling this month, the backlog import avoids
Android's 6 h foreground-service cap, and the page is the permanent hedge against APK rot.
(c) is a worse recorder today and a fragile uploader forever.

**Blocks.** The v1 milestone cut; nothing architectural.

## 11. Oldest Android device that will ever upload (sets minSdk)

**Question.** What is the oldest phone that will ever run the uploader app? Viewers never
install anything, so market share is irrelevant.

**Recommendation.** minSdk **29** unless a specific older device must work.

**Blocks.** App scaffolding (day one of app work, not before).

## 12. Is there a second uploader (e.g. spouse)?

> **Decided 2026-12-13 (owner): yes, invited family members** (ADR 0023). Each member has a
> handle, which goes into `uploaded_by`. A member sees their own uploads plus the albums
> shared with them, and joins with an invite link. The owner manages members on the admin
> page.

**Question.** Will anyone besides you upload?

**Recommendation.** The sidecar schema now **reserves `uploaded_by`** (see
`sidecar-schema.md` — the schema the kickoff draft said to freeze now exists as a document).
If a second uploader is plausible within a few years, nothing else is needed today; defer the
identity model until it is real.

**Blocks.** Nothing any more (the field is in schema v1); pairing UX copy only.

## 13. Accept Go on the server (Kotlin stays on Android)?

> **Decided 2026-12-12 (owner):** the server and the app are **independent** in stack and
> language, each chosen on its own merits. **Go for the server** (ADR 0004, accepted). The app
> must be **updatable without reinstalling** (over-the-air), securely, because it holds
> camera, microphone and file access. The architect's choice is ADR 0021; confirming it is #25.

**Question.** Two languages in the repo, or Kotlin everywhere?

**Recommendation.** **Accept Go** (ADR 0004). The one-language argument buys ~10 duplicated
DTOs; it costs a JVM to patch on the box for 20 years. If rejected: Ktor + SQLite, and the
deployment ADRs get reworked.

**Blocks.** All server code; this is the first commit's decision.

## 14. Register the free Limited Distribution Account when it opens globally?

> **Update 2026-12-12 (research for ADR 0021):** verification has been enforced since
> 2026-09-30 in four countries, with the global rollout in 2027. The free limited distribution
> account needs no ID and covers **up to 50 devices** (each authorised by QR code or link). It
> matters for every APK install, including the in-app updater; OTA JS updates are unaffected.
> Recommendation unchanged: register before the 2027 rollout reaches Germany.

**Question.** Google's developer verification hits non-Play distribution globally in 2027.
Register proactively, or rely on the per-device advanced flow?

**Recommendation.** **Register** once it opens globally (rollout started Aug 2026) — before
enforcement makes it urgent.

**Blocks.** Nothing today; app distribution in 2027. Calendar entry, not architecture.

## 15. Realistic volume over 10 years?

**Question.** Dozens or thousands of memories?

**Recommendation.** Assume low hundreds; ship the admin UI without search, add it when
scrolling annoys you. (This assumption is now also load-bearing for the **full-list sync**
decision, ADR 0013 — revisit both together only if the answer becomes "many thousands".)

**Blocks.** Admin UI scope only.

## 16. Restore drill cadence — answer honestly

**Question.** The kickoff draft asked for two half-day drills per year. The review pass
re-costed the total ops calendar honestly (~1–1.5 h/month — `docs/ops/CALENDAR.md`) and found
that overstated ritual schedules are how rituals get silently dropped.

**Options.** (a) Biannual drills, calendared; (b) **one thorough drill per year** (bootstrap
+ restore + printed-QR scan + disk-pull + envelope passphrase test + regenerate timing) plus
the automated nightly restore-to-scratch.

**Recommendation.** **(b), chosen honestly, unless you have actually completed two drills in
a single year before.** The alert thresholds are set for (b): `last_verified_restore_age_days
> 400`. An unperformed biannual drill creates false confidence, which is worse than a real
annual one — and every ritual now has an age alarm (ADR 0017), so "silently skipped" is no
longer a failure mode, only "explicitly nagged".

**Blocks.** The verification schedule in the ops runbooks and the `/healthz` alert threshold.

## 17. Who is the second person?

**Question.** Who holds (or can find) the domain/registrar access, the restic password
envelope, the LUKS passphrases, the server access, and the knowledge that the plain-file disk
exists? A one-maintainer family archive has a single point of failure no technical decision
can fix.

**Recommendation.** Name one trusted, minimally-technical person; give them the sealed
envelope (contents now specified in ADR 0019 — restic password + repo URL + restore command,
**registrar account + payment + expiry date**, LUKS passphrases, console password) stored in
a **third location** (not this house, not the plain-disk household), make them a **registrar
account contact** (ADR 0002), and put the envelope's existence in a document an executor
would find. Verify annually (`envelope_verified_age_days` alarms at >400).

**Blocks.** Nothing technical — but the architecture's 20-year claim is dishonest until this
has an answer, so it blocks calling the project "done".

---

## 18. License (added 2026-10-31)

> **Decided 2026-12-12 (owner): (a) Apache-2.0.** It must stay open source. `LICENSE` added.

**Question.** Under which license is the source published? `ROADMAP.md` M0 requires
"visibility and license decided" and the README said the license was tracked under #4, but
#4 only asked about visibility.

**Options.** (a) MIT or Apache-2.0 (permissive; Apache adds a patent grant); (b) AGPL-3.0
(anyone running a modified public instance must publish changes); (c) no license (all rights
reserved, which in practice makes a public repo legally unusable for a future rebuilder).

**Recommendation.** **(a) Apache-2.0** if the repo is public — the 20-year rebuild story
(#4, ADR 0011 "Source travels with the data") wants a successor or a hired developer to be
free to use the code without asking anyone. Licensing the *code* says nothing about the
*memories*, which are never in the repo.

**Blocks.** The first push of a public repository (with #4).

## 19. What is a slug — opaque or meaningful? (added 2026-10-31)

> **Decided 2026-12-12 (owner): a readable date + a generated identifier.** Designed in
> ADR 0003 (accepted): `YYYYMMDD-` + 12 random Crockford base32 characters (60 bits) + 1
> check character, e.g. `20261212-7Q2M9XHP4RT0M`. The date is the memory's recorded date (zeros
> for unknown month/day) and can be corrected until the first print. Labels get *smaller*
> than with the old opaque slug for 10–14-character domains. The options below are kept
> for the record.

**Question.** Should the identifier inside a printed code be random characters nobody can
interpret, or should it carry meaning (a date, an album number, a name)?

**Options.** (a) **Opaque** — 128 random bits + check character, as ADR 0003 specifies;
meaning is printed as text next to the code and stored in the sidecar. (b) Semantic prefix +
random suffix, e.g. `1987-ALB3-<random>`. (c) Fully semantic / sequential, e.g. `ALBUM3-P14`.

**Recommendation.** **(a).** The slug is the capability: any meaningful part lowers entropy,
makes codes guessable (a year prefix narrows the space for anyone who knows roughly when
something happened), leaks information wherever a URL travels, and freezes mistakes onto
paper that can never be corrected. (b) also costs QR modules. (c) is unacceptable: anyone
could enumerate the archive. Meaning belongs on the label caption (free) and in the sidecar
(editable). The internal ULID directory name is already time-sortable for the owner's tools.

**Blocks.** Slug minting code (M1). The format is fixed once the first label is printed.

## 20. Printing before the permanent domain exists (added 2026-10-31)

**Question.** May real album labels be printed on an interim host (a home-server DDNS name,
a free subdomain, a temporary cloud host) before the long-term domain (#1) exists, relying on
the slug being the identity (ADR 0020)?

**What changes if you do.** The owner's app would still resolve those codes via the slug, and
anyone could type the code at the current address. But the **browser path** — the "send it to
anyone, they just open it" property — dies with the interim host. And an interim hostname
that lapses gets **re-registered by someone else**: every label then sends relatives to a
stranger's server, which also logs valid slugs.

**Options.** (a) **No — album labels only on the permanent domain**; interim hosts for share
links and test prints; (b) yes, but each interim host is added to `printed_hosts` and must
then be kept registered forever (it becomes a second permanent domain); (c) yes, and accept
that those labels are app/typed-code-only once the interim host goes.

**Recommendation.** **(a).** Buying the permanent domain costs ~€15 and an afternoon; every
interim-host label is a permanent liability. If printing cannot wait, (b) with a host you
genuinely control (your own domain's subdomain), never (c) on a free DDNS name.

**Blocks.** The first real print run (M2).

## 21. Default printed unit, and what happens when a printed page changes (added 2026-10-31)

**Decided 2026-12-24 by the owner (ADR 0025).** (i) Both, chosen each time in the app; one per
memory is the first choice. (ii) Neither sealed nor frozen: a printed album code shows the album
as it is today, later additions included.

**Question.** (i) Is the default printed code **one per album page** (a group code playing
all of that page's memories) or **one per memory**? (ii) After a group code is printed, may
its membership still change?

**Options.** (i-a) page code by default, per-memory codes for single long clips; (i-b)
per-memory by default, group codes only deliberately. (ii-a) **sealed** — changes allowed
with a confirmation naming where the code is glued (ADR 0014 default); (ii-b) **frozen** —
the printed page shows exactly what was printed, later additions need a new label.

**Recommendation.** **(i-a)** — fewer stickers, and a page tells one story (two of three
review explorations converged on this; the brief allows both). **(ii-a) sealed** — lets you
add the clip you forgot without reprinting, while the label manifest still records what was
on paper. Choose (ii-b) if you prefer "paper never changes meaning" over convenience.

**Blocks.** Print-flow UX in M2; nothing in M1.

## 22. Entry types beyond video and audio (added 2026-10-31)

**Decided 2026-12-21 by the owner: (b), widened.** Memories may be audio, video, photos or
documents (PDF, plain text, OpenDocument, Office Open XML). ADR 0024 has the whitelist and
the serving rules. Location data in photos is #29.

**Question.** Schema v1 allows `kind` = `video` | `audio`. Should v1 also accept still
images (scanned letters, recipe cards, a narrated photo's picture)?

**Options.** (a) **v1 stays video + audio**; images are an additive v1.x field later (e.g. a
cover image on an audio memory) or a new `kind`; (b) add `image` now (needs an image probe,
EXIF stripping, a size rule); (c) never.

**Recommendation.** **(a).** Photos belong on the album page itself — that is the premise of
the project. The schema's additive rule keeps the door open cheaply: an optional cover image
for audio ("narrated photo") is the most likely first extension.

**Blocks.** Nothing in M1–M2; the ffprobe whitelist stays as is.

---

## 23. The NAS: which one, and when? (added 2026-12-12)

**Question.** The archive starts on the Ubuntu dev box (ADR 0022) and moves with the homelab
to a NAS. Which NAS, running which OS, and roughly when?

**What Qmember needs from it.** A Linux-based OS that runs containers (Docker/Compose); redundant
storage the NAS manages itself (two-disk mirror minimum, #7); an x86 CPU with Intel Quick Sync
(N100 class or newer, #9) and `/dev/dri` passthrough to containers; a stable LAN address and
the private overlay (#24). Snapshots are welcome but not required.

**Options.** (a) Synology (DSM, Container Manager, btrfs/SHR). Easy, but recent models
restrict third-party disks and some lack Quick Sync. (b) **TrueNAS Community (SCALE)** on an
N100/N305-class box: ZFS mirror, Docker apps, no vendor lock. (c) Unraid. (d) A plain Debian
mini-PC with two disks: exactly ADR 0018's recipe and systemd units.

**Recommendation.** **(b) or (d)**, whichever suits the rest of the homelab. Both are open and
have no vendor disk lock, and both handle hardware transcoding. Qmember works on any of the
four because of ADR 0022. This question is about the homelab, not about Qmember.

**Blocks.** The production milestone (M3): container vs systemd wrapper, storage adapter, and
disk sizing (#9). Nothing in M1–M2.

## 24. Private network for the admin plane: NetBird, Tailscale or plain WireGuard? (added 2026-12-12)

**Question.** ADR 0009 was written for Tailscale. This homelab already runs **NetBird**.
Which overlay carries the admin plane and the app's uploads long-term?

**Options.** (a) **NetBird** (already installed; WireGuard-based; self-hostable management).
(b) Tailscale (ADR 0009 as written, including `tailscale cert`). (c) Plain WireGuard (one
static peer per device; zero third-party services, more manual).

**Recommendation.** **(a) NetBird** for now: one overlay in the homelab, not two. Apply ADR
0009's neglect-proofing in NetBird terms: no login expiry for the server peer, access
policies limiting the admin port to the owner's devices, and the plain-WireGuard break-glass
config. Admin TLS then comes from a DNS-01 certificate for an admin hostname (ADR 0022 §4).
If the NetBird management server is self-hosted on the same box, note it: losing that box
also loses overlay management. The break-glass path covers this.

**Blocks.** Production admin TLS and the app's release-build network policy (M3). Development
uses NetBird as-is.

## 25. Confirm the app stack: React Native + Expo with signed, self-hosted OTA updates (added 2026-12-12)

> **Decided 2026-12-13 (owner): (a) as ADR 0021** ("probably good enough"). ADR 0021 is
> accepted. App scaffolding can start in M1.

**Question.** Following #13, the architect chose the Android stack in **ADR 0021**: React Native
+ Expo (TypeScript), with over-the-air updates of the app's JavaScript served by **your own
server**, signed with a key that never lives on that server. A small native Kotlin module
handles the multi-gigabyte background uploads. Native-layer changes (new permissions, new
native modules) still need a new APK, which an in-app updater installs from your server.
Accept?

**Options.** (a) As ADR 0021; (b) Capacitor (a web app in a WebView) with self-hosted live
updates; (c) native Kotlin/Compose (ADR 0013) with only the in-app APK updater, no OTA.

**Recommendation.** **(a)**. In short: it's the only option that updates logic *and* UI over the air
while keeping first-class camera, audio and upload modules. Updates are signed on your machine,
so even a compromised server can't push code. The permission list is fixed in the APK and checked
in CI, so an update can't widen it. Fallback, if maintenance churn ever outweighs OTA: (c). Details
and sources: ADR 0021, `docs/research/android-ota-updates.md`.

**Blocks.** App scaffolding, the first app commit in M1.


## 26. Permanent names: GitHub repository, Go module path, Android application ID (added 2026-12-13)

> **Decided 2026-12-13 (owner): (a) keep the defaults** ("the names are fine"). Repository
> `V1ct0reo/qmember`, module `github.com/V1ct0reo/qmember/server`, application ID
> `io.github.v1ct0reo.qmember`. The CI-built dev APK uses `io.github.v1ct0reo.qmember.dev`
> (ADR 0021 build types).

**Question.** The first M1 slice needed names and used these defaults:

- GitHub repository `qmember` under the owner's account.
- Go module path `github.com/V1ct0reo/qmember/server`.
- Android application ID `io.github.v1ct0reo.qmember` (the Kotlin module uses
  `io.github.v1ct0reo.qmember.upload`).

Keep them?

**Why it matters.** The module path is cheap to change (one find-and-replace). The
application ID is not. Android treats a different ID as a different app, so after the first
install on a phone that keeps its data, and after the limited-distribution registration (OQ
#14), changing it means uninstalling and re-pairing. Both names contain the owner's GitHub
handle, which is public anyway once the repository is (git author and repository URL).

**Options.** (a) Keep the defaults; (b) a project-neutral reverse domain you control, e.g.
based on the eventual domain (OQ #1); (c) something else.

**Recommendation.** **(a)** unless you plan to own a domain long-term and want the app tied to
it. `io.github.<handle>` is the usual convention for open-source apps without a domain, and
it can never be taken over by a lapsed domain registration.

**Blocks.** The first install on a phone you intend to keep using (M1 "the real thing"), and the
limited-distribution registration (OQ #14). Not code.


## 27. `golang.org/x/exp` as a direct Go dependency (added 2026-12-13)

**Decided 2026-12-13 by the owner: (a).** `x/exp` stays a direct dependency and is on ADR
0004's list as "what tusd needs".

**Question.** ADR 0004 (accepted) lists the server's allowed Go dependencies: tusd v2,
`x/crypto`, `x/time` and the QR encoder, plus SQLite. The upload slice (M1, branch `m1/api`)
added one module that is not on the list, `golang.org/x/exp`. Accept it?

**Why it is there.** tusd v2.10.4 logs through `golang.org/x/exp/slog`, and its
`Config.Logger` field has that package's type. The server passes tusd a logger that forwards
tusd's errors into the server's own log and drops everything else
(`server/internal/admin/uploads.go`). That needs the type, so `go.mod` lists the module as a
direct requirement.

**What it changes.** Nothing in the binary: tusd, which ADR 0004 allows, compiles `x/exp` in
anyway. The import only moves the module from "indirect" to "direct" in `go.mod`. It is a
bookkeeping question, not a new trust decision.

**Options.** (a) Accept it, and add it to ADR 0004's list as "what tusd needs"; (b) drop the
custom logger and let tusd log to the default logger, which puts tusd's request lines,
including upload IDs, into the server's log unfiltered.

**Recommendation.** **(a)**.

**Blocks.** Nothing. Merging `m1/api` does not wait for it.


## 28. Plain HTTP to host names during family testing? (added 2026-12-13)

**Decided 2026-12-13 by the owner: (b).** Plain HTTP to a host name only with one of the
private suffixes `.local`, `.lan`, `.home.arpa`, `.internal` or the NetBird DNS domain
(`.netbird.cloud`). The app enforces it (ADR 0023 §7, api.md §1.2); the server refuses to mint
invite links that break it (api.md §3.11). A self-hosted NetBird with its own DNS domain is
not on the list yet: adding one means changing the app's list and the server's together.

**Question.** During M1b, the test app accepts `http://` to `localhost` and to private or
overlay IP addresses: the LAN ranges, and NetBird's `100.64.0.0/10` (ADR 0023 §7). Should
it also accept a **host name** over plain HTTP? Examples are a NetBird DNS name such as
`<peer>.netbird.cloud`, a router's `.lan` name, or an mDNS `.local` name.

**Why it matters.** Names are easier to type and survive address changes, and an invite
link could carry one. But the app can't see which address a name resolves to before it
connects. A name over plain HTTP could therefore point a phone at a server on the internet
with nothing encrypted. That is the case the IP rule exists to stop.

**Options.**
- (a) IP addresses only: names need HTTPS.
- (b) Names with a private suffix as well, from a fixed list: `.local`, `.lan`, `.home.arpa`,
  `.internal`, and the NetBird DNS domain (`netbird.cloud` by default, or the one a
  self-hosted NetBird uses).
- (c) Any name, as M1 allows today.

**Recommendation.** **(b)**: NetBird names work, and a link to an arbitrary internet host
does not.

**Blocks.** M1b step 2 (invites carry the server address). Not M1b step 1.

## 29. Location data in photos before the viewer is public (added 2026-12-21)

**Question.** Photos can carry GPS coordinates in their EXIF data. The server keeps the
original byte-exact (its SHA-256 is its identity), and the viewer serves it (ADR 0024).
Photos chosen through Android's picker arrive without location data. Photos taken with
Qmember's "Take a photo" keep it when the camera app records location. What should a
public viewer serve?

**Options.**
- (a) A derived web copy without EXIF location for every image, made at ingest, like the
  video web copy (ADR 0006 §4). The original stays as it is and is offered only to members.
- (b) Strip location from the original before upload, in the app. The hash is then the
  hash of the stripped file.
- (c) Nothing; the family accepts it.

**Recommendation.** **(a)**. It keeps the archive honest and the public page safe. It needs
no decision during family testing on the LAN and NetBird.

**Blocks.** M3 (public viewer). Nothing before it.
