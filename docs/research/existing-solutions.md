# Research: BUILD vs BUY vs EXTEND — self-hosted media/memory solutions (2026)

Research date: **2026-08-18**. Verified claims carry a source link; anything I could not confirm is
marked `unverified`.

---

## 1. The question

Does anything off the shelf already deliver q-memb-r's core loop?

> upload video/audio → group into collections → mint a **stable public share link** suitable for a
> **printed QR code** → link holder gets playback + download — and it still works in 2046.

Short answer: **no.** Several systems do 80% of it. All of them fail on one of the two constraints
that actually matter here, and they fail for structural reasons that a plugin cannot fix.

---

## 2. Criteria, and which ones are actually discriminating

| # | Criterion | Discriminating? |
|---|---|---|
| C1 | **Audio as a first-class asset** | **Yes.** Kills every photo-centric app. |
| C2 | **Share-link stability** across years, versions, migrations | **Yes.** Kills every app whose URL scheme you don't own. |
| C3 | Footprint on modest hardware | Somewhat — separates Immich/Nextcloud from the rest. |
| C4 | Backup / restore / hardware migration | Somewhat — separates "files are truth" from "DB is truth". |
| C5 | API quality (Android app / thin wrapper) | Not really — see §5.3, the free-Android-app argument is weaker than it looks. |
| C6 | Project health / longevity | Somewhat — and *fast-moving* is a risk here, not a virtue. |

Five candidates satisfy C3–C6 comfortably. The whole decision lives in C1 and C2.

**C1 — audio.** Photo galleries model an asset as "an image with EXIF, optionally a moving image".
A bare `.m4a` voice memo has no dimensions, no thumbnail, no capture-EXIF in the expected place.
This is not a missing feature; it is a data model.

**C2 — link permanence.** The failure modes to check per candidate are:
1. Is the token random-and-DB-resident, or derivable/owned by you?
2. Does it survive a full backup → restore cycle on new hardware?
3. Is expiry default-on, and can it be forced off forever?
4. Does it break if the file or album is moved, renamed, or re-uploaded?
5. **Is the URL *shape* owned by the vendor?** — the one everybody forgets, and the one that
   matters most. See §5.

---

## 3. Summary matrix

Legend: ✅ good · ⚠️ workable with caveats · ❌ disqualifying for this use case

| Candidate | C1 audio | C2 link stability | C3 footprint | C4 backup/migrate | C5 API + Android | C6 health | Verdict |
|---|---|---|---|---|---|---|---|
| **Immich** | ❌ explicitly out of scope | ⚠️ DB-resident 64-char key; `/s/<slug>` custom URL since 1.137.0 | ❌ 6 GB RAM min, 4 containers, Postgres+VectorChord | ⚠️ DB is load-bearing; files alone restore nothing | ✅ OpenAPI + official Android app | ✅ very active / ⚠️ **churns hard** (v3.0.0 July 2026, breaking) | **Reject as system of record** |
| **PhotoPrism** | ❌ photos + video only | ⚠️ per-album token, optional expiry | ⚠️ MariaDB + indexer + ffmpeg | ✅ files-first, YAML sidecars | ⚠️ REST undocumented/unstable; no official Android app | ⚠️ active, but Plus/Pro commercial split | **Reject as system of record** |
| **Nextcloud + Memories** | ⚠️ stores audio fine; Memories is photo/video-shaped (`unverified`); real `.m4a` MIME/preview friction in NC itself | ✅ **custom share tokens** (`unverified`, forum-sourced); token survives rename | ❌ PHP-FPM + DB + cron + Redis; heaviest option | ⚠️ documented, multi-part; **no skipping major versions** | ✅ WebDAV + OCS + official Android app | ⚠️ NC healthy but 3 releases/yr, ~12-month EOL; Memories ≈ single maintainer | **Best EXTEND base, still reject — §4.3** |
| **Jellyfin** | ✅ audio native | ❌ **no unauthenticated public share links, at all** | ⚠️ moderate (+ transcoding) | ✅ simple | ⚠️ good API, account-centric | ✅ healthy | **Reject** |
| **ownCloud classic / oCIS** | ⚠️ files only | ⚠️ ok | ❌ heavy | ⚠️ | ⚠️ | ❌ Kiteworks-owned; oCIS core team left Jan 2025 | **Reject** |
| **OpenCloud** (oCIS fork, 2025) | ⚠️ files only | ⚠️ public links good; custom tokens `unverified` | ⚠️ Go, moderate | ⚠️ young tooling | ⚠️ | ⚠️ well-staffed but <2 yrs old | **Watch, don't bet the archive** |
| **copyparty** | ✅ any file type + built-in audio/video player | ✅ **URL == filesystem path**; dirkeys derived from `--dk-salt` + path | ✅ one Python file, no deps, no DB required | ✅ it *is* a directory tree | ⚠️ HTTP PUT/POST + WebDAV; no rich API, no Android app | ⚠️ 46k stars, very active, single maintainer, has had real CVEs | **Best serving/upload substrate** |
| **Object storage + gallery frontend** | ✅ | ⚠️ stable only with public-read keys — **pre-signed URLs cap at 7 days** | ✅ | ✅ | ✅ S3 API | ✅ | **Component, not a solution** |
| **Ente (self-hosted)** | ❌ | ❌ E2EE structurally fights durable public links | ⚠️ | ⚠️ | ⚠️ | ✅ | **Reject** |
| **SaaS QR-memory products** (QRvid, GuestCam, Kululu, memorial-QR vendors) | ✅ | ❌ vendor lifetime ≪ album lifetime | ✅ | ❌ | ❌ | ❌ | **Reject — §4.9** |
| **Thin custom layer over boring parts** | ✅ | ✅ by construction | ✅ | ✅ | ✅ you define it | you are the maintainer | **RECOMMENDED — §6** |

---

## 4. Per-candidate findings

### 4.1 Immich — the obvious candidate, and a clean disqualification

Immich is the strongest self-hosted media app in 2026 and the one most people would reach for. It is
the wrong tool here, for three independent reasons.

**Audio is out of scope.** Audio-only assets are not supported and have been requested repeatedly
without landing: issue [#374](https://github.com/immich-app/immich/issues/374), discussions
[#20056](https://github.com/immich-app/immich/discussions/20056),
[#23173](https://github.com/immich-app/immich/discussions/23173) and
[#27673](https://github.com/immich-app/immich/discussions/27673) (opened April 2026, closed by a
collaborator pointing back at #374). Immich transcodes *audio streams inside video* — aac, mp3,
libopus, pcm_s16le — but a bare voice memo is not an asset.
[Supported formats](https://docs.immich.app/features/supported-formats/).
The community workaround is "wrap your `.m4a` in a video container". For a project whose entire
premise is *memories that don't fit in a photo album*, adopting a system that requires faking a
video around every voice recording is adopting the wrong model on purpose.

**The footprint is wrong by an order of magnitude.** Documented minimum as of 2026: 6 GB RAM and
2 cores, 8 GB / 4 cores recommended, across four containers including Postgres with the VectorChord
vector extension ([requirements](https://docs.immich.app/install/requirements/)). You can drop
~1–2 GB by setting `IMMICH_MACHINE_LEARNING_ENABLED=false`, at the cost of the search features that
are Immich's main reason to exist. That budget buys CLIP semantic search over 100k photos. q-memb-r
has, realistically, a few hundred assets that are already deliberately organised by the owner. You
would be paying the running cost of a search engine you don't need.

**It churns.** v2.0.0 was the "stable release" milestone
([discussion #22546](https://github.com/immich-app/immich/discussions/22546)); **v3.0.0 landed
1 July 2026** with a "hefty list of breaking changes", removed env vars, changed and deleted API
endpoints, and a migration off the deprecated `pgvecto.rs` extension onto VectorChord —
significant enough to warrant a [dedicated migration guide](https://immich.app/blog/v3-migration).
That velocity is excellent for a photo app under active development and terrible for a print-once
archive maintained by one person who checks in twice a year.

**Credit where due — the link story is better than expected.** Since v1.137.0 a shared link can
have a custom `slug` and be reached at `/s/<slug>` in addition to
`/share/<64-char-random>` ([1.137.0 notes](https://github.com/immich-app/immich/discussions/20481),
[PR #19999](https://github.com/immich-app/immich/pull/19999); mobile support added in
[v2.6.0](https://immich.app/blog/v2.6.0-release) via
[PR #26441](https://github.com/immich-app/immich/pull/26441)). Immich itself documents that the
default long key exists *because* it must be unguessable, and that slugs "don't share the same
security benefits". Links are DB rows — Postgres holds every album, share link, API key and asset
path, and restoring files without the DB shows you nothing
([backup/restore walkthrough](https://www.ssdnodes.com/learn/immich-backup-and-restore)). Also
worth noting as a canary: [#27083 "Shared link stops working after some
time"](https://github.com/immich-app/immich/issues/27083) on v2.6.1.

**Verdict:** excellent product, wrong product. Reject as the system of record. (There is a narrow
role for it — §6.4.)

### 4.2 PhotoPrism — closer on backup philosophy, same audio wall

Actively released through 2026 (July 28 2026 release added 16K thumbnails / 360° video; May 23 2026
added Vulkan hardware transcoding with FFmpeg 8 — [release
notes](https://docs.photoprism.app/release-notes/)). Album share links exist, multiple per album,
with **optional** expiry — so permanent links are configurable, not forced
([features](https://www.photoprism.app/features/)).

Its real strength for this brief is philosophical: PhotoPrism treats the originals folder as truth
and writes YAML sidecars, so the DB is closer to a rebuildable index than a system of record. That
is exactly the right instinct — and it is an instinct you can implement yourself in 200 lines.

Against it: still no audio-only assets; MariaDB + indexer footprint; the HTTP API is real but
effectively internal (no stability contract, no official Android app), so an Android companion means
reverse-engineering; and the project now has a Plus/Pro commercial tier, which historically means
feature gravity moves toward the paid edition. Reject as system of record.

### 4.3 Nextcloud + Memories — the strongest EXTEND case, and why I still say no

This is the candidate that deserves the most argument, because on paper it wins C2 and C5 outright.

**What it genuinely gives you:**
- **Custom share tokens.** Default public links are `https://cloud.example.com/s/<15-char token>`,
  and recent versions let you set the token by hand — `unverified`, sourced from a community
  thread reporting manual token entry in 32.0.6
  ([thread](https://help.nextcloud.com/t/no-error-when-duplicating-share-link-token/240291), long-
  standing feature request [#45440](https://github.com/nextcloud/server/issues/45440)); confirm
  against the admin manual for your target version before relying on it. If it holds,
  `/s/OMA-1987` is achievable. Tokens are share-row properties and survive renaming the underlying
  file. Caveat found in the same thread: **duplicate tokens are not rejected**, so uniqueness is
  your problem — and there is a May 2026 bug where changing a File Request token didn't persist to
  the DB ([#60144](https://github.com/nextcloud/server/issues/60144)).
- **A real Android app** that uploads arbitrary files, plus WebDAV and the OCS Sharing API. This is
  the single biggest free-work argument in the whole EXTEND column.
- Audio *files* store and download fine — Nextcloud is file-agnostic. Two caveats. Whether the
  Memories gallery lists or hides audio assets is **`unverified`** (its data model is photo/video-
  shaped, but I did not confirm ingest behaviour). And Nextcloud itself has documented friction with
  exactly the format an Android recorder produces: `.m4a` gets no preview, and MIME mappings for
  AAC/AIFF/AU/CAF are **not present by default**, so files can fail to be recognised as audio at all
  until you add them ([m4a playback
  thread](https://help.nextcloud.com/t/failed-to-load-m4a-audio-file-recorded-with-voice-memo-on-ios/189645),
  [preview request #6455](https://github.com/nextcloud/server/issues/6455)).

**Why it still loses:**
1. **The upgrade treadmill is a decades-horizon liability.** Nextcloud ships ~3 major versions a
   year with roughly 12-month support windows — **34 released 9 June 2026, EOL 30 June 2027**
   ([schedule](https://github.com/nextcloud/server/wiki/Maintenance-and-Release-Schedule)) — and you
   **cannot skip majors** when upgrading. That is a mandatory maintenance chore, forever, on the
   machine holding irreplaceable data, with PHP version coupling on top. Miss two years and you are
   doing a chain of upgrades to get current.
2. **App-ecosystem fragility.** Memories is substantially one person's project (pulsejet). It is
   genuinely active into 2026 (v7.8.0 ≈ 25 Jan 2026, v7.8.x after; dates `unverified`, from search
   summaries rather than the release page) — but the recurring issue class
   is *"not compatible with the new Nextcloud version yet"*:
   [#1679 (NC 34)](https://github.com/pulsejet/memories/issues/1679),
   [#1399 (NC 31)](https://github.com/pulsejet/memories/issues/1399),
   [#1444 (NC 30)](https://github.com/pulsejet/memories/issues/1444). Your gallery is gated on a
   volunteer keeping pace with a treadmill you don't control.
3. **The public link page is a file browser, not a memory.** A link holder in 2041 scanning a QR
   glued next to a 1987 photo should land on "Grandma's 80th birthday — 3 recordings", with a play
   button. Nextcloud gives them a file list with a download button. You would be building a custom
   public page anyway — at which point you are building the thing, on top of the heaviest possible
   substrate.
4. **The URL shape is Nextcloud's.** See §5. `cloud.example.com/s/<token>` welds your printed paper
   to Nextcloud's routing decisions forever.
5. Heaviest footprint of all candidates.

**Verdict:** the best available EXTEND base, and still a no. If you want the Android-app shortcut,
take it as a *transport* (WebDAV upload target) rather than as the system of record — §6.4.

### 4.4 Jellyfin — one-line disqualification

Audio is first-class, which is exactly what the photo apps lack. But Jellyfin has **no
unauthenticated public share-link feature**; anonymous/guest access is a long-standing, unimplemented
request ([features.jellyfin.org #1313](https://features.jellyfin.org/posts/1313/anonymous-guest-access),
[#2766](https://features.jellyfin.org/posts/2766/access-to-server-without-user-creation-guest-acc)).
Every "how do I share with guests" answer is *create an account* or *put it behind a reverse
proxy / Tailscale*. Accounts for people scanning paper in 2041 is a non-starter. Reject.

### 4.5 ownCloud (classic and Infinite Scale) — organisationally unsafe

Kiteworks acquired ownCloud (closed March 2025); the **core Infinite Scale engineering team left in
January 2025** to found OpenCloud. Classic ownCloud 10.x is tied to a PHP runtime lineage that is
long EOL, and the open-source commitment attached to the acquisition is described as expiring in
2028 ([migration overview](https://open-edge.io/blog/owncloud-to-opencloud-migration/),
[Wikipedia](https://en.wikipedia.org/wiki/OwnCloud)). oCIS still ships (release 14 July 2026), but
"the people who built it left and started a competitor" is disqualifying on C6 alone for a
decades-horizon archive. Reject.

### 4.6 OpenCloud — promising, too young to bet on

The oCIS fork by the departed team. Go-based, lighter than Nextcloud, and public links are
well-executed: no account needed, optional password, a clean branded download page without
signup dark patterns ([docs](https://docs.opencloud.eu/docs/user/sharing/external/)). Same
structural limits as every file-sync product though: files-and-folders semantics, no memory/
collection model, no audio player worth showing a relative, and custom/permanent token control is
`unverified`. Also: sharing-service configuration already changed shape in the 7.0 release — early-
project churn. Watch it as a possible future storage layer; do not make it the system of record in
2026.

### 4.7 copyparty — the sleeper, and the best fit for the *serving* half

A portable file server in a single Python file with no dependencies, no database requirement, and no
services: `copyparty-sfx.py` self-extracts and runs on a Pi
([repo](https://github.com/9001/copyparty), ~46k stars, very active). It serves **any** file type,
has a built-in audio player with playlist support and a video player, generates thumbnails, and
speaks HTTP, WebDAV, FTP/SFTP and TFTP. Uploads are accelerated and resumable — which matters when
an Android phone is pushing a 400 MB clip over flaky mobile data.

The property that makes it interesting for q-memb-r is **URLs are filesystem paths**, and access
tokens are *derived*, not stored:

> Dirkeys are generated based on another salt (`--dk-salt`) + filesystem-path, and the key does not
> change if the contents of the folder is modified.

That means a capability URL like `…/memories/1987-oma-80/?k=<dirkey>` is reproducible from
(salt, path) alone. Restore the directory tree and the salt on completely different hardware, in ten
years, from a tarball, and **the same URL works** — with no database to restore, no migration to
run, no schema to be compatible with. Combined with filekeys (which prevent filename brute-forcing
and are needed to hotlink files reached via a dirkey), that is the closest thing in this survey to an
archival-grade link.

Honest downsides:
- **Security posture demands care.** Real advisories in this exact feature area:
  [CVE-2025-58753](https://www.cvedetails.com/cve/CVE-2025-58753/) (High, 7.5) — a single-file share
  leaked sibling files in the same folder, fixed in 1.19.8; the FTP/SFTP variant of the same bug
  followed as [CVE-2026-32108](https://advisories.gitlab.com/pypi/copyparty/CVE-2026-32108/); plus a
  separate `SECURITY: fix dirkeys` release (v1.20.17). Sharing and access-control code has been
  where the bugs live. Anything of copyparty's that is internet-facing needs to be patched, or
  fronted so that only pre-approved paths are reachable.
- Single maintainer (though prolific and responsive).
- No structured API, no album/collection model, no metadata model, no Android app.
- The UI is a file manager. It is not what you show a relative who scanned a paper QR.
- Playlists explicitly do **not** work through filekeys/dirkeys — listeners need read access
  ([README/issue context](https://github.com/9001/copyparty/issues/290)).

**Verdict:** wrong shape for the public-facing product, excellent shape for the layer underneath
it — a private admin/upload endpoint and a fallback human-usable browser over the archive tree.

### 4.8 Object storage + gallery frontend — a component, and one specific trap

Plain S3-compatible storage (MinIO, Garage, Backblaze B2, Hetzner Object Storage) plus a static
gallery is attractive for durability and cost, and the S3 API makes an Android uploader trivial.

**The trap to name explicitly: do not build the QR link on pre-signed URLs.** SigV4 pre-signed URLs
max out at **7 days** (604800 s), and shorter still if minted with temporary role credentials
([AWS docs](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html)). A
printed QR pointing at a pre-signed URL is dead within a week. The only viable variants are
(a) stable public-read object keys, or (b) — better — keys that are private and only reachable
through your own domain and your own resolver. Which is §5.

Also: photos/video/audio all work because object storage doesn't care, but you get zero grouping,
zero playback UI, zero access control granularity. It's a durable floor, not a product.

### 4.9 SaaS "QR memory" products — the BUY column, and why it's empty

There is a whole commercial category: [QRvid](https://www.qrvid.app/) (upload a video, print a QR to
glue in a photo album — literally this brief), [GuestCam](https://guestcam.co/) (photos, videos and
voice messages in a private album behind a QR), [Kululu](https://www.kululu.com/), plus the
memorial-QR industry. Two of them describe the exact use case in their marketing copy.

Reject, and it isn't close:
- The brief says self-hosted, and these are the definition of not.
- **Vendor lifetime ≪ album lifetime.** A printed QR is a 30-year commitment. The median lifespan of
  a consumer memory-sharing startup is nowhere near that. When they fold, every glued-in code in
  every album becomes a dead link simultaneously.
- "Dynamic QR" services add a *second* single point of failure: the redirect host, owned by someone
  else, monetised by someone else, on someone else's domain.

Useful as evidence the use case is real and the UX pattern is proven. Useless as an answer.

### 4.10 Also examined, quickly

- **Ente (self-hosted).** Good project, but end-to-end encryption is structurally hostile to a
  durable unauthenticated public link — the whole point of E2EE is that the server cannot hand
  plaintext to an anonymous browser. Public sharing exists via client-side key material in the link
  fragment, which makes the link long, fragile and unrecoverable if the client-side crypto stack
  changes across a decade. Wrong tool for print-once QR codes.
- **Piwigo.** Audio only via plugins (VideoJS / Charlies Content) rather than natively
  ([docs](https://doc.piwigo.org/import-and-manage-photos/file-formats-compatible-piwigo)). Long-
  lived project, but PHP + plugin-dependent audio is exactly the fragility profile to avoid.
- **Lychee, LibrePhotos.** Photo-shaped, same C1 wall. No further investigation warranted.
- **Seafile.** Sync product; strong at what it does, no memory/collection or playback model.

---

## 5. The reframe: this is a naming problem, not a gallery-app problem

Everything above evaluates apps on features. That's the wrong frame, and it's why the survey keeps
returning "80%, but no".

**The printed QR code is not a feature of a media app. It is a promise about a URL.**

Once ink hits paper and paper is glued into an album, the URL is immutable. Everything downstream —
storage engine, database, player UI, transcoding, hardware, hosting provider — can and eventually
*will* be replaced. So the architectural question is not "which app can mint links" but:

> **What is the smallest thing that must never change?**

The answer is a two-part namespace you own outright:

```
https://<your-own-short-domain>/m/<short-code>
```

- a **domain** you control, and
- a **`code → memory` mapping** you control.

Everything else is an implementation detail behind that boundary.

Now re-read the candidates. Immich's answer is `/share/<64-char-key>` or `/s/<slug>`. Nextcloud's is
`/s/<token>`. PhotoPrism's is `/s/<token>/<album>`. **Adopting any of them welds your printed paper
to a third-party routing table** — the exact opposite of the brief's "hardware migration must be
easy" and "URLs must remain stable for many years". Migrating off Immich in 2032 would mean either
reimplementing Immich's URL scheme in whatever replaces it, or reprinting albums. One of those is
impossible.

Three concrete consequences.

### 5.1 The mapping must exist on disk, not only in a database

A DB-only token store is precisely the fragility that bricks printed QR codes: one corrupted
Postgres volume, one failed major-version migration, one restore where someone kept the media files
and assumed the database was regenerable — and every code in every album is orphaned.

So: **one directory per memory group, containing the media plus a small JSON manifest** holding the
short code, title, dates, description, ordering, and the file list. The database becomes a
*rebuildable index* — `rm` it, rescan the tree, get it back. PhotoPrism's sidecar instinct (§4.2) and
copyparty's derive-don't-store dirkeys (§4.7) are both the right idea; combining them yourself costs
very little and buys the one property nothing off the shelf provides.

Corollary: `rsync -a` of one directory tree is a complete, self-describing backup, and a plain
`ls` in 2046 tells a human what they're looking at even if every piece of software is gone. That is
what "long-term storage is the point" actually demands.

### 5.2 Short codes are better on paper — measurably

QR side length in modules is `4 × version + 17`
([reference](https://www.thonky.com/qr-code-tutorial/character-capacities)). At error-correction
level M:

- `https://mem.example.de/m/K7F2Q` — ~30 chars → version 2–3 → **25–29 modules per side**
- `https://photos.example.de/share/JUckRMxlgpo7F9BpyqGk_cZEwDzaU_U5LU5_oNZp1ETIBa9dpQ0b5ghNm_22QVJfn3k`
  (Immich's documented example shape) — ~100 chars → version 6–7 → **41–45 modules per side**

At a fixed printed size — and album QR codes are small, maybe 15–20 mm — that is roughly **1.5×
more modules per side, i.e. each module ~35% smaller**. Small modules are what fails on a
cheap inkjet, on textured paper, under a plastic album sleeve, at an angle, in a dim living room, on
a phone camera in 2041. Short codes are not cosmetic; they are a print-durability decision.

Two cheap wins available only if you own the scheme, and they must be taken together:
- **Uppercase-only URLs encode in QR alphanumeric mode instead of byte mode**, which is denser. The
  alphanumeric charset is `0-9 A-Z space $ % * + - . / :` — so `HTTPS://MEM.EXAMPLE.DE/M/K7F2Q` is
  fully encodable, while any lowercase character forces the whole segment into byte mode. Hostnames
  are case-insensitive, but scanners hand the browser the literal uppercase string, so **the
  resolver must match the path case-insensitively** — that caveat is doing real work, not decoration.
  Verify the density win with your actual encoder before committing; it's an optimisation, not a
  requirement.
- **Therefore the code alphabet is uppercase-only** — Crockford-style, dropping `I L O U` (and
  optionally `0`/`1`) so a human can retype the code if the print is scratched or the QR is
  unscannable. Note this is the reconciliation: a lowercase-inclusive "unambiguous" alphabet would
  silently forfeit the alphanumeric-mode win above. Print the code as text under the QR.

### 5.3 The "free Android app" argument is weaker than it looks

The strongest EXTEND argument is that Immich and Nextcloud ship maintained Android apps, and app
work is expensive. But look at what those apps actually do:

- **Immich's app** is a camera-roll backup client. It cannot record a voice memo, and audio isn't a
  supported asset anyway (§4.1). Zero overlap with the brief's capture flow.
- **Nextcloud's app** uploads arbitrary files into folders. Real value — but it has no concept of a
  memory group, a title, or a QR code, so the *library view with QR codes* from the brief is still
  a custom app. And you'd be shipping the user two apps.

What you actually need on Android is small: record audio/video, pick existing files, attach a title
and a group, resumable upload, show the group's QR. That is a genuinely modest app against a
purpose-built API — and much *simpler* to build against your own 6-endpoint API than against
Immich's OpenAPI surface (which had endpoints changed and deleted in v3.0.0 nine weeks ago).

The honest version of this criterion: an existing Android app saves you maybe 30% of the app work
while imposing 100% of the platform's constraints on the other three components.

---

## 6. Recommendation

### 6.1 Verdict: **thin custom layer over deliberately boring parts.** Not full-stack from scratch; not adopting an existing system.

Concretely: **build the naming layer, the manifest format, the public player page, and the Android
uploader. Reuse the filesystem, a reverse proxy, `ffmpeg`, SQLite, and standard backup tooling.
Refuse to put any third-party application on the critical path between a printed QR code and a
media file.**

The reasoning in one line each:

1. **No candidate supports audio-only assets as a first-class thing** except Jellyfin (which has no
   public links) and copyparty (which is a file manager, not a product). The core content type of
   this project is unsupported by the entire photo-app category. That alone ends the ADOPT option.
2. **Adopting any candidate's URL scheme is a permanent, unfixable commitment** to that project's
   survival and routing decisions — directly contradicting the brief's migration requirement (§5).
3. **The custom part is genuinely small.** Short-code resolver + manifest reader + `<audio>`/
   `<video>` player page + range-request file serving + QR generation. This is a weekend-sized core
   and a few hundred lines, not a platform. Compare that to the *permanent* cost of a Nextcloud
   upgrade treadmill (3 majors/year, no skipping, ~12-month EOL) or an Immich major migration every
   ~12 months.
4. **Simplicity *is* the longevity strategy.** A directory tree plus JSON manifests plus a small
   single-binary server is the only design in this survey where the recovery procedure in 2046 is
   "copy the folder, run the binary" — and where, if the binary is gone, a human with a file
   browser still has everything.
5. **You are the bus factor either way.** With Nextcloud+Memories you depend on your own maintenance
   *plus* two upstream projects' compatibility with each other. With a thin custom layer you depend
   on your own maintenance of a small, static codebase. For a solo maintainer on a decades horizon,
   fewer moving parts you don't control beats more features you didn't ask for.

### 6.2 The build boundary

**Build (own it, keep it small, expect it to outlive its dependencies):**
- Short-code namespace and the resolver (`/m/<code>`), case-insensitive, unambiguous alphabet.
- Per-group on-disk JSON manifest — the system of record.
- The public memory page: title, context text, playlist of clips, play + download, no login, no JS
  framework churn. Plain HTML + native `<audio>`/`<video>` is a 20-year bet; a SPA is not.
- QR generation (a library call) and a printable sheet layout.
- Android capture/upload app against your own minimal API.
- Admin plane: create group, upload, set code, regenerate index, print sheet.

**Reuse (boring, replaceable, standard):**
- **Filesystem** for media. No object storage until there's a reason; then rclone to B2/S3 as the
  off-site leg of 3-2-1.
- **Caddy** (or nginx) for TLS + HTTP range requests. Range support is what makes seeking work
  without you writing a byte-range server.
- **SQLite** as a rebuildable index — never as the system of record.
- **ffmpeg** for one-time normalisation at ingest (see 6.3), not on-the-fly transcoding.
- **restic/borg + rclone** for backups; documented and *rehearsed* restore.

**Refuse:**
- Any third-party app in the QR → media path.
- Pre-signed URLs as printed links (7-day cap, §4.8).
- Link expiry, on principle, for printed codes. Revocation must be possible; expiry must not be
  the default.
- Any URL scheme you don't own, including URL shorteners and "dynamic QR" services.
- On-the-fly transcoding and any ML/search subsystem. Not needed at this scale.

### 6.3 Two decisions that follow immediately

**Normalise at ingest, then never transcode again.** Store the original untouched *and* a
conservative "web-forever" derivative — H.264/AAC in MP4 for video, plain MP3 or AAC for audio.
These are the codecs a browser in 2046 will still decode; AV1/Opus is a better engineering choice
today and a worse archival bet. This trades a little disk (cheap) for eliminating a whole class of
future breakage, and removes any need for a transcoding service at request time.

**Print a human-readable fallback next to every QR.** The code in text (`OMA-80 · K7F2Q`) plus a
short line of provenance. Domains are the true long-horizon single point of failure — a lapsed
renewal, a registrar dispute, a TLD policy change. If the domain dies, a family member holding the
album and a backup drive can still find `.../memories/K7F2Q/` by hand. This costs one line of print
and rescues the entire archive from its own weakest dependency.

### 6.4 Where the rejected candidates can still earn a place

None on the critical path, but:
- **copyparty** as a private, VPN-only admin/upload endpoint and emergency file browser over the
  archive tree — zero-effort to add, zero-effort to remove, and a genuinely nice fallback if the
  custom UI ever breaks. Keep it off the public internet (§4.7 CVEs) and treat its dirkey scheme as
  a nice-to-have, not the printed URL.
- **Immich** as a *separate*, non-authoritative convenience for the owner's own photo library, if
  wanted. It must not know about q-memb-r's codes.
- **Nextcloud's Android app** as a stopgap upload transport (WebDAV into the ingest directory) if
  you want to defer the Android build and start filling the archive now. WebDAV ingest is worth
  supporting on its own merits — it means *any* WebDAV client can be the uploader, which is another
  hedge against your own app rotting.

---

## 7. Open questions for the owner

These are decisions I can't make for you; each one has a concrete dependency attached.

1. **Domain strategy — the highest-leverage decision in the project.** Which domain hosts the
   printed URLs, and are you prepared to keep it registered for decades (long registration, auto-
   renew, a second contact who knows it matters)? A short dedicated domain (e.g. `mem.<something>.de`
   or its own 2nd-level name) is worth real money here purely for QR density and independence from
   any other service you host. *Everything printed depends on this and nothing else can compensate
   for getting it wrong.*
2. **Public HTTPS vs. VPN-only.** Printed QR codes scanned by relatives on their own phones,
   possibly decades from now, effectively require public HTTPS — a VPN requirement makes the core
   loop fail for its intended audience. Is public exposure of a read-only, unguessable-link surface
   acceptable, with the admin/upload plane kept private?
3. **Secrecy model for links.** Unguessable-but-permanent capability URLs (my recommendation:
   ~8–10 random chars, no expiry, revocable), or password-protected links, or a mix per group? Note
   the direct trade-off with §5.2: shorter codes print better and are more guessable. Also: is
   search-engine indexing to be actively prevented (`robots.txt` + `X-Robots-Tag`)?
4. **Is "delete a memory" ever a requirement?** If codes must be revocable and the printed paper
   still exists, the resolver needs a defined "this memory was removed" page. If not, the design gets
   simpler.
5. **Off-site leg of 3-2-1.** Encrypted cloud bucket (Backblaze B2 / Hetzner), a rotated drive at a
   relative's house, or both? This determines whether the ingest pipeline needs a cloud sync path
   from day one.
6. **Repo visibility.** Public repo is better for longevity (someone else can rebuild the server
   from source in 2040) but requires that no secrets, domains or codes ever land in it. Private is
   safer today and worse for the 20-year story.
7. **How many memories, realistically, over the next 10 years?** Dozens vs. thousands changes
   nothing about the architecture but changes whether the admin UI needs search and bulk operations
   at all.

---

## 8. Sources

- Immich: [audio issue #374](https://github.com/immich-app/immich/issues/374) ·
  [discussion #20056](https://github.com/immich-app/immich/discussions/20056) ·
  [#23173](https://github.com/immich-app/immich/discussions/23173) ·
  [#27673](https://github.com/immich-app/immich/discussions/27673) ·
  [supported formats](https://docs.immich.app/features/supported-formats/) ·
  [requirements](https://docs.immich.app/install/requirements/) ·
  [sharing](https://docs.immich.app/features/sharing/) ·
  [v3 migration](https://immich.app/blog/v3-migration) ·
  [v3.0.0 discussion](https://github.com/immich-app/immich/discussions/29439) ·
  [v2.0.0 discussion](https://github.com/immich-app/immich/discussions/22546) ·
  [v1.137.0 (slug)](https://github.com/immich-app/immich/discussions/20481) ·
  [PR #19999](https://github.com/immich-app/immich/pull/19999) ·
  [PR #26441](https://github.com/immich-app/immich/pull/26441) ·
  [v2.6.0 release](https://immich.app/blog/v2.6.0-release) ·
  [shared link stops working #27083](https://github.com/immich-app/immich/issues/27083) ·
  [backup/restore](https://www.ssdnodes.com/learn/immich-backup-and-restore)
- PhotoPrism: [release notes](https://docs.photoprism.app/release-notes/) ·
  [features](https://www.photoprism.app/features/)
- Nextcloud: [release schedule](https://github.com/nextcloud/server/wiki/Maintenance-and-Release-Schedule) ·
  [sharing manual](https://docs.nextcloud.com/server/stable/user_manual/en/files/sharing.html) ·
  [custom token thread](https://help.nextcloud.com/t/no-error-when-duplicating-share-link-token/240291) ·
  [#45440](https://github.com/nextcloud/server/issues/45440) ·
  [#60144](https://github.com/nextcloud/server/issues/60144) ·
  [Nextcloud 34 EOL](https://endoflife.ai/nextcloud/34) ·
  [m4a playback thread](https://help.nextcloud.com/t/failed-to-load-m4a-audio-file-recorded-with-voice-memo-on-ios/189645) ·
  [m4a preview request #6455](https://github.com/nextcloud/server/issues/6455)
- Memories: [repo](https://github.com/pulsejet/memories) ·
  [CHANGELOG](https://github.com/pulsejet/memories/blob/master/CHANGELOG.md) ·
  [#1679](https://github.com/pulsejet/memories/issues/1679) ·
  [#1399](https://github.com/pulsejet/memories/issues/1399) ·
  [#1444](https://github.com/pulsejet/memories/issues/1444)
- Jellyfin: [anonymous/guest access request](https://features.jellyfin.org/posts/1313/anonymous-guest-access) ·
  [guest account request](https://features.jellyfin.org/posts/2766/access-to-server-without-user-creation-guest-acc)
- ownCloud / OpenCloud: [migration overview](https://open-edge.io/blog/owncloud-to-opencloud-migration/) ·
  [ownCloud on Wikipedia](https://en.wikipedia.org/wiki/OwnCloud) ·
  [OpenCloud external sharing](https://docs.opencloud.eu/docs/user/sharing/external/) ·
  [OpenCloud releases](https://github.com/opencloud-eu/opencloud/releases)
- copyparty: [repo](https://github.com/9001/copyparty) ·
  [README](https://github.com/9001/copyparty/blob/hovudstraum/README.md) ·
  [CVE-2025-58753](https://www.cvedetails.com/cve/CVE-2025-58753/) ·
  [CVE-2026-32108](https://advisories.gitlab.com/pypi/copyparty/CVE-2026-32108/) ·
  [dirkeys security release v1.20.17](https://github.com/9001/copyparty/releases/tag/v1.20.17) ·
  [playlist/filekey limitation](https://github.com/9001/copyparty/issues/290)
- Piwigo: [compatible formats](https://doc.piwigo.org/import-and-manage-photos/file-formats-compatible-piwigo) ·
  [audio/video forum thread](https://piwigo.org/forum/viewtopic.php?id=18599)
- Object storage: [S3 pre-signed URLs](https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html)
- QR: [capacity by version/mode/ECC](https://www.thonky.com/qr-code-tutorial/character-capacities)
- SaaS comparables: [QRvid](https://www.qrvid.app/) · [GuestCam](https://guestcam.co/) ·
  [Kululu](https://www.kululu.com/)
