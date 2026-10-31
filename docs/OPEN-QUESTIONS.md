# Qmember — Open Questions for the Owner

**Status:** awaiting owner decisions, 2026-08-18 (revised the same date after the
durability/security/simplicity review pass — several questions narrowed or answered by ADRs
0018/0019 and the revised ADRs; numbering kept stable because ADRs reference it).
**Revised 2026-10-31** after the three-way review round (`explorations/`) and the owner's
direction on link identity (ADR 0020): #1, #6 and #8 updated; **#18–#22 added**. Numbers
#1–#17 are unchanged.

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

**Question.** Will anyone besides you upload?

**Recommendation.** The sidecar schema now **reserves `uploaded_by`** (see
`sidecar-schema.md` — the schema the kickoff draft said to freeze now exists as a document).
If a second uploader is plausible within a few years, nothing else is needed today; defer the
identity model until it is real.

**Blocks.** Nothing any more (the field is in schema v1); pairing UX copy only.

## 13. Accept Go on the server (Kotlin stays on Android)?

**Question.** Two languages in the repo, or Kotlin everywhere?

**Recommendation.** **Accept Go** (ADR 0004). The one-language argument buys ~10 duplicated
DTOs; it costs a JVM to patch on the box for 20 years. If rejected: Ktor + SQLite, and the
deployment ADRs get reworked.

**Blocks.** All server code; this is the first commit's decision.

## 14. Register the free Limited Distribution Account when it opens globally?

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

**Question.** Schema v1 allows `kind` = `video` | `audio`. Should v1 also accept still
images (scanned letters, recipe cards, a narrated photo's picture)?

**Options.** (a) **v1 stays video + audio**; images are an additive v1.x field later (e.g. a
cover image on an audio memory) or a new `kind`; (b) add `image` now (needs an image probe,
EXIF stripping, a size rule); (c) never.

**Recommendation.** **(a).** Photos belong on the album page itself — that is the premise of
the project. The schema's additive rule keeps the door open cheaply: an optional cover image
for audio ("narrated photo") is the most likely first extension.

**Blocks.** Nothing in M1–M2; the ffprobe whitelist stays as is.
