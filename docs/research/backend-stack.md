# Research: Server / Backend Stack

**Track:** server / backend
**Date:** 2026-08-18
**Scope assumption:** this document assumes a **custom build or thin custom layer** is chosen.
Build-vs-buy (Immich / Nextcloud / PhotoPrism) is settled in a separate track and is not
relitigated here.

---

## 0. The constraint everything hangs off

A QR code printed in 2026 and glued into a paper album must still resolve to a playable file
in 2046. **It cannot be reprinted.** That single sentence — not developer taste — decides this
stack.

Four rules derived from it, used to justify every choice below:

1. **Minimise things that must be kept alive.** Every extra daemon, IdP, package registry or
   language runtime in the path is a component that can rot over 20 years.
2. **The archive must be readable without the application.** If this software dies, the media
   files *and their meaning* must survive as plain files a human can open.
3. **Originals are sacred; everything else is regenerable.**
4. **The URL is the contract.** Code, hosts, disks and storage layout may all change
   underneath it. The URL may not.

A useful mental test for any proposal: *"if the maintainer ignores this system for three years,
does it still work, and can his family still read the files?"*

---

## 1. Decision summary

| # | Decision | Recommendation | Primary reason | Rejected |
|---|---|---|---|---|
| 1 | Language | **Go**, stdlib `net/http` + `html/template` | Single static binary, no runtime to install, Go 1 compatibility promise | Kotlin/JVM (JRE dependency), Node (dependency churn), Python (packaging rot) |
| 2 | Web framework | **stdlib `net/http.ServeMux`**; `chi` only if it hurts | Zero framework churn over a decade | gin / fiber / echo |
| 3 | SQLite driver | **`modernc.org/sqlite`** (pure Go, `CGO_ENABLED=0`) | Truly static binary, trivial cross-compile | `mattn/go-sqlite3` (cgo) |
| 4 | Blob storage | **Plain filesystem**, one directory tree | `tar`/`rsync`/`restic` work; readable in a file manager | MinIO (CE archived April 2026), any object store |
| 5 | Metadata | **SQLite as a rebuildable index**, JSON sidecars as source of truth | Survives DB loss; self-describing archive | Postgres (daemon + `pg_upgrade` events) |
| 6 | Media delivery | **HTTP range requests** via `http.ServeContent` | Free in stdlib; correct for single-viewer short clips | HLS/DASH packaging |
| 7 | Transcoding | **Conditional at ingest**: keep original always, add H.264/AAC `+faststart` web copy when source codec isn't universally playable | HEVC is common on Android and only partially supported in browsers | Always-transcode; never-transcode |
| 8 | Slug | **128-bit random, RFC 4648 base32, uppercase, +1 checksum char**, `/m/<slug>` | Unguessable *and* keeps the QR in alphanumeric mode (measured: one version smaller at EC-Q, and 128-bit costs nothing over 80-bit) | Sequential IDs, UUIDv4 with hyphens, URL shorteners |
| 9 | Admin auth | **Local session cookie**, Argon2id, optional TOTP | No external IdP to keep alive for 20 years | OIDC provider, Authelia/authentik in front |
| 10 | Viewer auth | **Unauthenticated capability URL**, optional per-link PIN | Family in 2046 will not have accounts | Accounts for viewers |
| 11 | Upload | **tus (embed `tus/tusd` v2 as a library)** | Phone uploads over mobile data fail mid-transfer | Plain multipart POST |
| 12 | Android auth | **Opaque device token** issued by a pairing flow, not cookies | Clean fit for OkHttp; revocable per device | Cookie jar, OAuth dance |
| 13 | Backup | **restic** to local + offsite; SQLite via `VACUUM INTO` first | 3-2-1, dedup, verifiable, exclude `derived/` | Copying a live SQLite file (corruption) |
| 14 | Deployment | **systemd unit + single binary**, Caddy in front for TLS | Fewest dependencies; ranges pass through cleanly | Docker Compose as the *only* path |

---

## 2. Language & framework

### Recommendation: Go

**Why Go wins on the decade horizon:**

- **Single static binary.** With `CGO_ENABLED=0` you get one file with no runtime, no
  interpreter, no `node_modules`, no virtualenv. Deployment is `scp` + `systemctl restart`.
  Hardware migration is `tar` one directory and copy one binary.
- **Go 1 compatibility promise.** Source written to the Go 1 spec is intended to compile and
  run unchanged across every Go 1.x release. Ten-year-old Go code generally still builds.
- **Cross-compilation is a first-class, dependency-free operation.** `GOOS=linux GOARCH=arm64
  go build` from any dev machine. That matters if the "modest hardware" is or becomes an
  ARM SBC.
- **Tiny resident footprint.** A service like this will idle around 20–40 MB RSS. On modest
  self-hosted hardware that leaves room for everything else.
- **The standard library covers ~90% of this project**: HTTP server, range requests, TLS,
  templating, crypto/rand, JSON, SQL interface, `os/exec`. Very little third-party surface
  to rot.

**Honest caveat on the "compiles forever" claim:** the Go team supports only the two latest
major releases (currently Go 1.26 and 1.25, latest patch 1.26.6 as of 2026-08-13). So you
*do* have an annual chore: bump the toolchain and rebuild to get security patches. That is a
predictable 15-minute job with essentially zero code changes — categorically different from
npm/pip ecosystems where a 3-year-old lockfile is a research project.

### The real counter-argument: Kotlin/JVM

The Android app is Kotlin. A Kotlin/JVM backend (Ktor or Spring Boot) would mean **one
language, one skillset, and shared DTOs** between app and server. For a solo maintainer,
"only one language to stay fluent in" is a genuine longevity argument and should not be waved
away.

**Resolution: still Go.** Reasons, in order of weight:

1. **Deployability.** Kotlin needs a JVM on the box. That's a second thing to install, patch
   and version-match for 20 years. GraalVM native-image solves it in principle but adds a
   fragile, reflection-sensitive build step — exactly the kind of complexity that dies when
   unmaintained.
2. **Footprint.** A JVM service will want several hundred MB of heap where Go wants tens.
3. **The duplication is genuinely small.** This API has maybe 8–10 DTOs. Hand-writing them
   twice is an afternoon, not a tax. If it ever grates, generate both sides from an OpenAPI
   spec — but do that only if the pain is real.
4. **Framework churn.** Spring Boot major upgrades are meaningful migrations. Go stdlib HTTP
   has been stable for a decade.

If the owner strongly prefers one language and accepts the JVM install, **Ktor + Exposed +
SQLite is a defensible second choice** — pick it consciously, not by drift.

### Rejected

- **TypeScript/Node.** Best ergonomics *today*, worst 10-year story. The failure mode is
  dependency churn: transitive deps, native modules (`sharp`, `better-sqlite3`) that break on
  Node major upgrades, and a `package.json` that no longer installs in 2032. Single-file
  bundling (Bun/`node --experimental-sea`) is improving but not yet a longevity bet.
- **Python.** Same class of problem, plus packaging: system Python upgrades, venv rot, and
  ASGI-server + reverse-proxy layering. Excellent for the *ffmpeg glue scripts* if you want
  them, poor for the long-lived daemon.

### Framework choice: none

Since Go 1.22 the stdlib `http.ServeMux` supports method and wildcard patterns
(`POST /api/v1/memories`, `GET /m/{slug}`). **Start with zero router dependency.** Add `chi`
only if middleware composition becomes annoying — it is the most conservatively maintained
option and stdlib-compatible, so adopting or dropping it later is cheap.

**Render the public viewer page as server-side `html/template` HTML with no JS framework.**
A plain `<video>` tag and ~30 lines of CSS will render in a 2046 browser. A 2026 SPA bundle
almost certainly will not. This is the single highest-leverage longevity decision in the
frontend of the backend.

**Third-party dependency budget: aim for under ten direct modules.** Suggested set:
`modernc.org/sqlite`, a QR encoder, `tus/tusd/v2`, `golang.org/x/crypto` (Argon2id), a TOTP
library. Review the list at every release; each addition is a 20-year commitment.

---

## 3. Storage layout

### Recommendation: plain filesystem for blobs + SQLite as a rebuildable index

**Reject Postgres.** It is a better database, and that is irrelevant here. What matters is
that Postgres is a separate daemon with its own user, its own config, its own backup tooling,
and — critically — **major-version upgrades requiring `pg_upgrade` or dump/restore**. A solo
maintainer touches that roughly once a year, always under time pressure, and it is precisely
the step that goes wrong during a hardware migration. At hundreds-to-low-thousands of rows,
SQLite is not a compromise; it is the correct tool.

**Reject MinIO — and note this is now a hard fact, not a preference.** MinIO put its
open-source repository into maintenance mode in December 2025 and **formally archived it on
2026-04-25**: read-only, no new releases, no reviewed patches, no official community binaries.
Administrative features had already been stripped from the Community Edition web console
during 2025. A community fork (OpenMaxIO) exists. Depending on an archived storage daemon for
irreplaceable family memories would be a serious error. S3 semantics also buy nothing here:
there is no horizontal scale requirement, and an object store makes the archive *less*
readable by a human with a file manager.

### The key idea: make the archive self-describing

Write a **JSON sidecar next to every media file**. This inverts the usual relationship:
the filesystem becomes the source of truth and SQLite becomes a *cache that can be rebuilt by
walking the tree*. Consequences:

- DB corruption is an inconvenience (re-index), not a disaster.
- Backup verification is possible by eye.
- In 2046, someone who has never heard of this software can open the folder, read
  `memory.json` in Notepad, and double-click `original.mp4`.

### Directory layout

Everything under one root, so migration is "move one directory":

```
/srv/qmember/
├── ARCHIVE-README.txt          # plain-text explanation of this layout, for a human in 2046
├── media/                      # ORIGINALS — immutable, never rewritten
│   └── 2026/08/01HZ4K…ULID/
│       ├── original.mp4        # byte-for-byte as uploaded
│       └── memory.json         # sidecar: the source of truth
├── derived/                    # REGENERABLE — safe to delete, excluded from backup
│   └── 01HZ4K…ULID/
│       ├── web.mp4             # H.264/AAC, +faststart (only if needed)
│       ├── poster.jpg
│       └── waveform.png
├── db/
│   └── qmember.db               # index, auth, link state (+ -wal, -shm)
├── config/
│   └── config.toml
└── var/
    ├── uploads/                # in-progress tus uploads
    └── snapshots/              # VACUUM INTO target for backups
```

Notes on the layout:

- **`media/` is mounted read-only conceptually and enforced by convention**: the ingest path
  writes once, then never touches the file again. Consider `chattr +i` on originals if the
  filesystem supports it.
- **Date-based sharding** (`YYYY/MM/`) keeps directory sizes sane and makes the tree
  browsable chronologically, which is what a human wants.
- **ULIDs, not UUIDs**, for internal IDs: lexicographically sortable by creation time, so
  `ls` gives chronological order. These are *internal* — they never appear in a printed URL.
- Keep the **original filename** in the sidecar, but store on disk as `original.<ext>` to
  avoid encoding, case and length hazards across filesystems.

### Sidecar schema

```json
{
  "schema": "qmember/memory/v1",
  "id": "01HZ4K9C7XQ2M8VB3N5RT6Y7ZE",
  "slug": "7K3Q9X2M4VB8NZ5R",
  "title": "Oma erzählt vom Krieg",
  "description": "Aufgenommen am Küchentisch.",
  "recorded_at": "2026-08-14T16:20:00+02:00",
  "uploaded_at": "2026-08-14T19:02:11+02:00",
  "kind": "video",
  "groups": ["01HZ3…"],
  "original": {
    "filename": "VID_20260814_162000.mp4",
    "bytes": 184203991,
    "sha256": "9f2b…",
    "container": "mov,mp4,m4a",
    "video_codec": "hevc",
    "audio_codec": "aac",
    "duration_s": 412.5
  }
}
```

**The `slug` belongs in the sidecar.** This is the load-bearing detail: it means the mapping
from *printed QR* to *file on disk* survives total loss of the database. Group definitions get
their own `group.json` sidecars under a `groups/` tree for the same reason.

### SQLite operating rules

- `PRAGMA journal_mode=WAL`, `synchronous=FULL` (this is an archive, not a benchmark),
  `foreign_keys=ON`, `busy_timeout=5000`.
- **One writer.** Serialise writes through a single connection or a mutex; use a separate
  read pool. This avoids ~all SQLite concurrency pain.
- Schema migrations: a `schema_version` integer and plain sequential `.sql` files embedded
  via `embed.FS`, applied in a transaction at startup. No migration framework.
- Store `sha256` in the DB *and* the sidecar so a scrub can cross-check both.

---

## 4. Media serving & transcoding

### Serving: HTTP range requests. No HLS.

`http.ServeContent` gives you `Accept-Ranges`, `206 Partial Content`, multipart ranges,
`ETag`/`Last-Modified` and conditional requests **for free, correctly, from the standard
library**. Point it at the file, set the right `Content-Type`, done. Browser `<video>`
elements seek by issuing range requests; this is exactly what they expect.

**HLS is the wrong tool here.** It exists to solve adaptive bitrate switching for many
concurrent viewers on variable networks, at the cost of a segmenting/packaging step, a
manifest to keep in sync, per-title ladder decisions, and (in most browsers) a JS player
library — i.e. a JS dependency in the 20-year playback path. For one relative watching one
3-minute clip, it is pure liability. **Skip it permanently, not "for v1".**

Serving checklist:

- Serve public media from a path that includes the slug, e.g. `GET /m/{slug}/media`.
- Set `Content-Disposition: attachment` only on the explicit `/download` route; inline
  everywhere else.
- Send `Referrer-Policy: no-referrer` and `X-Robots-Tag: noindex` on all capability routes
  (see §5 — capability URLs leak via `Referer` and search-engine crawls).
- Let Caddy handle TLS and HTTP/2; range requests pass through a reverse proxy untouched.
  Do **not** enable response buffering or compression on media routes.

### Transcoding: conditional, and it *is* needed

The tempting answer is "phones record MP4, browsers play MP4, do nothing." That is wrong in
2026, for a specific reason:

- **Android phones frequently record HEVC/H.265.** Samsung makes "high efficiency" HEVC the
  default on recent flagships, and many devices use HEVC automatically for 4K/HDR regardless
  of the user-facing setting.
- **Browser HEVC support is broad but explicitly partial.** caniuse reports ~92% global
  "support", but Chrome/Android is listed as *partial* across versions 107–154, and Firefox
  has it absent or disabled-by-default until recent versions. The partial designation reflects
  reliance on **platform hardware decoders** — support depends on the device, not just the
  browser version. Patent licensing is the root cause and will not resolve in our favour.

So a naively-served HEVC original will play for many viewers and silently fail (black frame,
audio only, or nothing) for others. On an irreplaceable memory being watched by an
80-year-old relative, that is unacceptable.

**The rule:**

1. **Always store the original, byte-for-byte, forever.** Never transcode in place. Never
   delete the original to save space.
2. **Probe at ingest with `ffprobe`.** If `container ∈ {mp4, mov}` and `video_codec = h264`
   and `audio_codec ∈ {aac, mp3}` → no web copy needed; just verify `faststart` and remux if
   absent (a fast, lossless container-only operation).
3. **Otherwise generate `derived/<id>/web.mp4`** as H.264 High + AAC with
   `-movflags +faststart`.
4. **Player chooses**: serve `web.mp4` when it exists, otherwise the original. Offer the
   original on the download route regardless, labelled as the archival master.

**`-movflags +faststart` is not optional.** It relocates the `moov` atom to the front of the
file. Without it, a browser must fetch the tail before it can start playing — with range
requests it usually recovers, but you get multi-second stalls and, over slow links, apparent
failure. Every generated MP4 must have it, and ingest should *check* incoming files for it.

**Why H.264/AAC and not AV1**, despite AV1 being royalty-free and better-compressing: the web
copy's job is maximum decodability, now and in 2046. H.264/AAC is the most universally
decoded pair in the history of digital video, is implemented in hardware in essentially
everything, and is far past its patent-enforcement peak. Treat the web copy as a deliberate
**format hedge for the archive**, not merely a compatibility shim.

**Audio memories** need the same treatment, with a different failure surface: phones may hand
you AMR (`.3gp`), Opus-in-Ogg, or FLAC. Normalise the web copy to **AAC in an `.m4a`
container** for the same universality reason.

### ffmpeg integration

- **Shell out to the system `ffmpeg`/`ffprobe` binary via `os/exec`. Do not use cgo bindings
  to `libav*`.** Bindings rot violently across ffmpeg major versions; the CLI interface is
  the most stable API ffmpeg has. This keeps `CGO_ENABLED=0` intact.
- Treat ffmpeg as an **optional** dependency: if it is missing, ingest must still succeed and
  store the original, marking derivatives as pending. A missing thumbnail must never block an
  upload. Record the ffmpeg version used in the sidecar for reproducibility.
- Poster frame: extract at ~10% of duration rather than at `t=0` (first frames are often
  black or a lens-cover shot):
  `ffmpeg -ss <10%> -i original.mp4 -frames:v 1 -vf scale=640:-2 poster.jpg`
- Audio: render a static waveform PNG so audio memories have a visual in the library and the
  album-adjacent page doesn't look broken.
- Run derivative generation in a **bounded worker queue (1–2 concurrent jobs)** with `nice`
  and a timeout. On modest hardware, an unbounded transcode queue will make the server
  unresponsive during a bulk import.
- **Store derivative jobs in SQLite so they survive restarts**, and expose a
  `qmember regenerate` CLI subcommand. Because derivatives are fully regenerable, they are
  excluded from backup — which means a restore must be able to rebuild them.

---

## 5. Share links & QR codes

### Slug design

- **128 bits from `crypto/rand`**, encoded as **RFC 4648 base32 without padding → 26
  characters**, plus **one checksum character** = 27. Used consistently everywhere in this
  document. (80 bits / 16 chars was considered for print density; the measurements below show
  it saves nothing at the recommended error-correction level, so take the full 128 bits.)
- **Uppercase base32, and this is a measured optimisation, not folklore.** The base32 alphabet
  (`A–Z`, `2–7`) is entirely inside the QR *alphanumeric* charset, which packs 5.5 bits per
  character versus 8 in byte mode. Since URI schemes and hostnames are case-insensitive per
  RFC 3986, the whole URL can be uppercased.

  Measured with the `segno` encoder at the **recommended configuration** (128-bit slug + 1
  checksum char, i.e. a 44-character URL), and for the 80-bit variant for comparison:

  | Encoded string | Len | EC | Mode | Version | Modules (bare) | Modules (+4 quiet zone) |
  |---|---|---|---|---|---|---|
  | `HTTPS://QMB.DE/M/7K3Q…9WQ4X` (128-bit) | 44 | **Q** | **alphanumeric** | **3** | **29×29** | **37×37** |
  | `https://qmb.de/m/7k3q…9wq4x` (128-bit) | 44 | Q | byte | 4 | 33×33 | 41×41 |
  | `HTTPS://QMB.DE/M/7K3Q…NZ5RT` (80-bit) | 34 | Q | alphanumeric | 3 | 29×29 | 37×37 |
  | `https://qmb.de/m/7k3q…nz5rt` (80-bit) | 34 | Q | byte | 4 | 33×33 | 41×41 |

  Two conclusions, both load-bearing:

  1. **Uppercasing saves exactly one QR version at EC-Q** (29 vs 33 modules per side, ~12%
     fewer) — i.e. visibly larger modules at the same printed size, which directly improves
     scan reliability from a glued-in album page under poor lighting.
  2. **128-bit costs nothing over 80-bit at EC-Q** — both land in version 3. So there is no
     density argument for weakening entropy. Take the 128 bits.

  Note the two module columns: "bare" is the symbol itself; "+4 quiet zone" is what you must
  actually reserve on the label (see the quiet-zone item below). Size label stock off the
  larger number. Verify your chosen encoder really selects alphanumeric mode — not all do it
  automatically.

- **The uppercase URL creates a routing trap — handle it explicitly.** The QR encodes the
  *entire* URL uppercased, including the path literal: `HTTPS://QMB.DE/M/7K3Q…`. Scheme and
  host are case-insensitive per RFC 3986, but **the path is not**, and Go's `http.ServeMux`
  compares path literals byte-for-byte (`path.Clean` normalises slashes and dot-segments, never
  case). A route registered as `GET /m/{slug}` will therefore **404 on `/M/…` — that is, on
  every QR you print.** Two things are required:
  - A normalising middleware that canonicalises the path prefix and the slug segment before
    mux dispatch (or simply register both `/m/` and `/M/`), and strips hyphens from the slug.
  - **A test that `GET /M/<UPPERCASE-SLUG>` resolves**, folded into the golden-file QR test
    below: decode the generated SVG *and* assert the decoded URL actually routes. This is the
    single test that most directly protects the unfixable artifact.

- **Short host, short path.** `/m/<slug>` for memories, `/g/<slug>` for groups. Every
  character is print density. A long domain is a permanent tax on every QR you print.
- **Never reuse a slug**, ever, for anything. Keep a `retired_slugs` table.

### URL stability: the domain is the invariant

The printed URL's only fixed part is `https://<host>/m/<slug>`. Therefore:

- **Register a dedicated, short domain solely for this purpose.** Don't reuse a personal or
  work domain that might be given up. Register for the maximum term, enable auto-renew, and
  **set the registrar contact address to an email on a *different* domain** — a registrar
  notice sent to `admin@qmb.de` about `qmb.de` expiring is a circular dependency that has
  killed real projects.
- Prefer a **stable, boring TLD** (`.de`, `.com`, `.net`) over novelty TLDs with unclear
  20-year registry politics or pricing.
- **Use a registrar and DNS host you can leave.** Keep the zone file in the repo; DNS
  portability is part of the migration plan.
- **Document the domain, registrar login and renewal date in the project's succession notes**
  and in `ARCHIVE-README.txt`. The most likely 20-year failure is not a disk — it is an
  unnoticed domain expiry.
- **Never use a third-party URL shortener.** bit.ly in the print path means a company you
  don't control owns the resolution of your family archive. Non-negotiable.
- Keep the resolver layer thin and decoupled: `slug → memory` lookup must not depend on
  storage paths, so files can move freely underneath.

### Print-quality output and the human fallback

- **Emit SVG**, not PNG, for anything printed — resolution-independent, crisp at any DPI.
  In Go, **`piglig/go-qr`** renders to SVG, PNG and `image.Image`, is actively maintained,
  and is substantially faster and lower-allocation than the widely-used but essentially
  frozen `skip2/go-qrcode` (last meaningful release 2020, PNG-oriented). `wamuir/svg-qr-code`
  is a smaller SVG-only alternative. Whichever you pick, **vendor it** — it is 20-year print
  infrastructure and a few hundred lines.
- **Error correction level Q (25%)**, not M. These stickers will be handled, glued, and
  possibly coffee-stained over decades. Per the table above, at the recommended 44-character
  uppercase URL, EC-Q costs *nothing* versus EC-M — both are version 3. Free redundancy on a
  physical artifact; take it. (Level H is overkill and does cost a version.)
- **Quiet zone of 4 modules minimum**, and it is *additive* to the bare symbol size — a
  version-3 code needs 29 + 8 = 37 modules of label width. Most scan failures on printed codes
  are cropped quiet zones, so do not let a tight label layout eat it.
- **Print a short human-readable fallback code under every QR.** This is the cheapest
  insurance in the whole project: if the QR is damaged, or a future phone camera can't read
  it, or the resolver moves, a human can still type `qmb.de/m/7K3Q…` into a browser. Print
  the full short URL in a legible monospace font. Consider a **grouped-and-hyphenated
  rendering** (`7K3Q-9X2M-4VB8-NZ5R`) for transcription accuracy, with the server ignoring
  hyphens on lookup.
- **Add a checksum character** (e.g. one extra base32 char over the slug) so a mistyped code
  gives "that code looks wrong" instead of a bare 404. Small effort, much better failure UX.
- Provide a **printable sheet endpoint**: server-rendered HTML with a CSS `@page` grid sized
  to a common label stock (Avery/Herma), each cell containing QR + title + date + fallback
  code. Print to PDF from the browser. This beats generating PDFs server-side (no PDF library
  to maintain) and is trivially adjustable.
- Suggest to the owner: **paste a printed index on the album's last page** mapping fallback
  codes to titles. It is the final analogue backstop and costs one sheet of paper.

---

## 6. Auth & access model

Two planes with fundamentally different threat models. Keep them separate in the code, in the
URL space, and ideally at the network layer.

### Viewer plane: unauthenticated capability URLs

**The right model, and it follows from the brief.** A relative scanning a QR from an album in
2046 will not have an account, will not remember a password, and may not have an email
address you know about. Any credential requirement makes the artifact fail. A 128-bit random
slug in the URL *is* the credential.

Consequences that must be handled explicitly, because capability URLs leak by default:

- `Referrer-Policy: no-referrer` on every capability route — otherwise the slug travels in
  the `Referer` header to any outbound link.
- `X-Robots-Tag: noindex, nofollow, noarchive` plus a `Disallow: /m/` in `robots.txt`.
  Well-behaved crawlers then stay out; the slug's entropy handles the rest.
- `Cache-Control: private` on the HTML page; media may be cached, but not by shared proxies.
- No slug in server access logs by default, or log a truncated hash instead. Log files get
  shipped to places you didn't think about.
- Generic **rate limiting per IP on `/m/` and `/g/`** — not because 128 bits is guessable,
  but to make enumeration attempts visible and cheap to absorb.
- A **per-link optional PIN** (4–6 digits, Argon2id-hashed, rate-limited, sets a short-lived
  scoped cookie) for anything genuinely sensitive. Default off: friction on a printed artifact
  is a real cost.

### The revocation tension — name it, don't paper over it

The requirements list asks for "link revocation." **A printed capability link is effectively
non-revocable.** You cannot recall an album page glued into a book at your sister's house.
This is a direct conflict between two stated requirements, and the resolution matters more
than any endpoint:

**Revocation must mean *re-point or gate the slug*, never delete-and-reissue.** A slug that
returns a bare 404 is the worst outcome — the artifact becomes an unexplained dead end with
no recovery path for the person holding it.

Model each link as a state machine, where **every state still resolves to a helpful page**:

| State | Behaviour on scan |
|---|---|
| `public` | Plays immediately (default) |
| `pin` | Asks for the printed PIN |
| `private` | "This memory now requires sign-in" + contact info |
| `moved` | Redirects to a new target (or explains where it went) |
| `retired` | Explanatory page: what it was, when, who to contact — **never a 404** |

Store `revoked_at` and a `notice_text` per link. Support a **tombstone** with a
human-readable message. And because slugs are never reused, a retired slug can safely stay
resolvable forever.

Practical corollary for the owner: **decide the sensitivity of a memory before you print its
QR**, because printing is the irreversible step. The admin UI should surface this at
QR-generation time, not at upload time.

### Admin plane: local session auth. No IdP.

**Recommendation: build it, ~200 lines.**

- Single admin account. Password hashed with **Argon2id** (`golang.org/x/crypto/argon2`),
  sensible params (e.g. 64 MB memory, t=3, p=2 — tune to the box).
- Session: 256-bit random token in a cookie with `HttpOnly`, `Secure`, `SameSite=Lax`,
  `Path=/admin`. Store the **hash** of the token server-side in SQLite with an expiry.
- Rate-limit login attempts, with progressive delay and a lockout. Log every attempt.
- **Optional TOTP** as a second factor, with printed recovery codes stored offline.
- CSRF protection on all state-changing admin routes (`SameSite=Lax` plus a synchroniser
  token — belt and braces, it's cheap).
- All admin routes under `/admin` and `/api/v1` (except public read routes), separated in the
  mux so a routing mistake can't expose them.

**Reject OIDC / Authelia / authentik / Keycloak** — on exactly the same longevity logic as
everything else. An external identity provider is another daemon, another database, another
config format, and another upgrade treadmill that must be kept alive for a decade *or uploads
stop working*. It buys SSO the owner does not need for a one-user system. If Authelia is
already running for other services and the owner is committed to it, putting it in front of
`/admin` is a reasonable *addition* — but the service must retain its own working local auth
so it is never bricked by the IdP being down or unmaintained.

**Strongly consider binding the admin plane to a private network.** Listen for `/admin` and
upload routes on a Tailscale/WireGuard interface only, while `/m/` and `/g/` are publicly
reachable. This removes the entire admin attack surface from the internet at essentially zero
cost, and the Android app can be a Tailscale node. This interacts with the network-exposure
track — flag as an open question, but it is the strongest security-per-effort move available.

### Android device auth: opaque device tokens

Cookies are awkward from OkHttp and don't express "revoke that one old phone."

- **Pairing flow:** admin logs into the web UI, generates a short-lived pairing code (or a
  QR — pleasingly on-theme), the app posts it to `POST /api/v1/devices/pair` and receives a
  long-lived opaque token plus a device record (name, created, last-seen).
- Token sent as `Authorization: Bearer <token>`; stored server-side **hashed**; store on the
  device in Android Keystore-backed `EncryptedSharedPreferences`.
- Per-device revocation in the admin UI, with visible last-seen timestamps.
- Scope device tokens to upload/library operations only — not to settings or user management.
  A stolen phone should not be able to reconfigure the server or delete the archive.

---

## 7. API shape & Android consumption

**REST + JSON. No GraphQL, no gRPC.** One client, ~15 endpoints, and `curl`-debuggability is
worth real money on a system you'll touch twice a year. Version the prefix (`/api/v1`) from
day one — it costs nothing and buys a clean break later.

### Endpoints

**Public (capability, unauthenticated):**
```
GET  /m/{slug}                 → server-rendered HTML viewer page
GET  /m/{slug}/media           → media bytes (range requests; web copy if present)
GET  /m/{slug}/original        → archival original (Content-Disposition: attachment)
GET  /m/{slug}/poster.jpg      → poster / waveform
GET  /g/{slug}                 → group page listing member memories
POST /m/{slug}/pin             → PIN gate, if enabled
```

**All `/m/` and `/g/` routes must match case-insensitively on both the path literal and the
slug**, because printed QR codes encode the URL uppercased (§5). Implement as normalising
middleware ahead of the mux, not as duplicated route registrations scattered through the code.

**Admin & app (authenticated):**
```
POST   /api/v1/auth/login              → session cookie (web)
DELETE /api/v1/auth/session
POST   /api/v1/devices/pair            → device token (app)
GET    /api/v1/devices                 → list / revoke paired devices

POST   /api/v1/uploads                 → tus creation endpoint → upload URL
PATCH  /api/v1/uploads/{id}            → tus chunk append (+ HEAD for offset)

POST   /api/v1/memories                → finalise: {upload_id, title, recorded_at, group_ids,
                                          sha256} → {id, slug, url, qr_url}
GET    /api/v1/memories?group=&cursor= → paginated list
GET    /api/v1/memories/{id}
PATCH  /api/v1/memories/{id}           → title/description/date/groups
DELETE /api/v1/memories/{id}           → soft delete; slug tombstoned, never freed

POST   /api/v1/groups                  → {title} → {id, slug}
GET    /api/v1/groups
PATCH  /api/v1/groups/{id}

GET    /api/v1/links/{slug}/qr.svg?ec=Q&size=      → print-ready SVG
GET    /api/v1/links/{slug}            → link state
PATCH  /api/v1/links/{slug}            → {state, pin, notice_text}   ← revocation lives here
GET    /admin/print?ids=…              → printable label sheet (HTML/@page)

GET    /api/v1/health                  → liveness + disk free + queue depth + last backup age
```

### Resumable upload is the load-bearing requirement

A 400 MB video uploaded over mobile data from a garden will fail. A non-resumable API means
the user retries the whole thing, gets frustrated, and stops using the system — the memory is
then never captured, which is the only failure mode that truly matters.

**Recommendation: embed `tus/tusd` v2 as a Go library** (not as the standalone binary — you
want it inside your process, sharing auth and the ingest pipeline). tusd is the protocol's
reference implementation, actively maintained (last updated 2026-08-01), speaks tus 1.0, and
has a local-disk store out of the box. On the client, `tus-java-client` handles the Android
side. Hook `tusd`'s completion event into your ingest pipeline.

If even tusd feels like too much dependency, a **hand-rolled create/append/commit scheme**
(`POST` to create a session, `PATCH` chunks at byte offsets, `HEAD` to query offset, `POST`
to commit) is ~150 lines and interoperates with nothing — acceptable, but you lose a
battle-tested edge-case implementation for a single client. **Prefer tus; it's the better
trade.**

Integrity and idempotency:

- Client computes **SHA-256 while recording**, sends it at creation. Server verifies after
  assembly and rejects on mismatch. This catches truncation and corruption at the only moment
  the original still exists in two places.
- **The hash is the idempotency key.** A re-upload of an identical file returns the existing
  memory rather than creating a duplicate — this alone eliminates most of the mess a
  retry-happy mobile client generates.
- Return `Location` on creation; the client persists the upload URL so it can resume across
  process death.

### Android consumption

- **`WorkManager` with a foreground service for uploads.** Constraints: unmetered network
  (user-overridable), storage-not-low. Exponential backoff. This survives app kill, doze
  mode and reboot — the only way phone uploads actually complete.
- **Keep the local recording until the server confirms** the finalise call and the hash
  matches. Only then offer to delete. Never delete a local original on upload start.
- **Local Room mirror of the library** so the app is browsable offline and QR codes are
  viewable without connectivity. Sync via `GET /api/v1/memories?since=` cursor.
- Cache QR SVGs locally once generated — they never change.
- Retrofit + OkHttp + kotlinx.serialization is the obvious client stack; hand-write the ~10
  DTOs rather than pulling in codegen.
- Playback in-app: ExoPlayer/Media3 against `/m/{slug}/media` works directly, since range
  requests are all it needs.

---

## 8. Backup, integrity & migration

The brief makes these first-class requirements, so they belong in the stack decision rather
than a later ops document — several choices above exist *because* of this section.

### Backup: restic, 3-2-1

- **`restic`** to (a) a local external disk and (b) an offsite target (Backblaze B2, Hetzner
  Storage Box, or a friend's NAS over Tailscale). Content-addressed, deduplicated,
  encrypted, snapshot-based, and **`restic check --read-data` actually verifies the repo** —
  that last property is why it beats `rsync` here. `borg` is an equally defensible choice;
  restic's multi-backend support gives it the edge for the offsite leg.
- **Never back up a live SQLite file.** Copying `qmember.db` while the WAL is active produces
  a plausible-looking, corrupt database. The backup script must first run
  `sqlite3 db/qmember.db "VACUUM INTO 'var/snapshots/qmember-$(date -I).db'"` and back up the
  snapshot. This is the single most common self-hosted backup bug.
- **Exclude `derived/`** — it is fully regenerable and would otherwise roughly double backup
  size and time. This makes the restore procedure's "run `qmember regenerate`" step mandatory,
  so it must be in the documented runbook and in the restore test.
- **Litestream** (continuous SQLite replication to object storage) is attractive for
  point-in-time recovery — v0.5's LTX format made restores dramatically cheaper. **But treat
  it as a secondary, additive mechanism, not the primary backup**, and pin the version
  deliberately: v0.5.6 and v0.5.7 shipped a *silent* replication failure (no error output)
  when SQLite reused WAL space after checkpointing; the recommendation at the time was to
  stay on v0.5.5. A backup that fails silently is worse than no backup, and this is a live
  example of why the primary path should be dumb, verifiable snapshots. Given that the media
  files dominate the dataset and the DB is a rebuildable index, Litestream is genuinely
  optional here.
- **Automate a monthly restore test** into a scratch directory and have the health endpoint
  report `last_verified_restore_age`. An untested backup is a rumour. Surface backup age
  prominently in the admin UI — the failure mode is silence, so it must be visible.

### Integrity: bit rot is the real 20-year threat

Over two decades, silent corruption is more likely than dramatic disk death, and it is far
more dangerous because backups will faithfully replicate the corrupted bytes once the good
snapshots age out.

- **SHA-256 recorded per file** at ingest, in both the sidecar and the DB.
- **Monthly scrub job**: walk `media/`, re-hash, compare, report mismatches loudly (email or
  push). Cheap at this scale — a few thousand files.
- **Recommend a checksumming filesystem: ZFS or btrfs** with monthly scrubs and, if there are
  two disks, a mirror. This detects and *self-heals* corruption at the block layer, which
  application-level hashing can only detect. If the owner controls the box, this is the
  highest-value durability decision in the entire project — higher than any code choice here.
- Keep **generous backup retention** (e.g. monthly snapshots for years) so a corruption
  discovered late still has a clean ancestor to recover from.

### Migration to new hardware

The target procedure, which the whole design exists to enable:

```
systemctl stop qmember                        # old box
sqlite3 /srv/qmember/db/qmember.db "VACUUM INTO '/srv/qmember/var/snapshots/final.db'"
rsync -aHAX --info=progress2 /srv/qmember/ newbox:/srv/qmember/
# on new box: install binary + systemd unit + Caddyfile, point DNS, start
qmember verify        # re-hash everything against sidecars
qmember regenerate    # rebuild derived/ if it wasn't copied
```

Because there is no database daemon, no object store and no container registry in the path,
this is genuinely a copy-and-start. **Ship `qmember verify` and `qmember regenerate` as
subcommands of the same binary** — the migration runbook should not depend on scripts that
might not be copied. Test the whole procedure once before the system holds anything
irreplaceable.

---

## 9. Deployment

**Primary: systemd unit + single static binary.** Fewest dependencies, no container runtime
to keep current, `journalctl` for logs, and restart-on-failure for free. Ship the unit file in
the repo.

```ini
[Service]
ExecStart=/usr/local/bin/qmember -config /srv/qmember/config/config.toml
User=qmember
Restart=on-failure
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/srv/qmember
```

Note `ProtectSystem=strict` + a single `ReadWritePaths` entry — another payoff of keeping
everything under one root.

**Alternative: a container image**, offered for owners who prefer it. A `FROM scratch` or
`distroless` image with the static binary is a few lines, but ffmpeg must then be in the
image (so `alpine` + `ffmpeg`, ~100 MB). Keep it as a documented option, not the only path —
a Compose file that stops working in 2034 should not be able to strand the archive.

**Reverse proxy: Caddy.** Automatic Let's Encrypt certificates with renewal is the entire
argument; TLS certificate expiry is the most common self-hosted outage and Caddy removes the
category. Two config notes: disable response buffering and compression on media routes so
range requests stream cleanly, and raise the body-size limit for the upload path.

**Updates:** GitHub Actions building tagged release binaries for `linux/amd64` and
`linux/arm64`, attached to a GitHub Release, plus a `qmember` self-update or a five-line
`update.sh` that downloads, verifies a checksum, swaps the binary and restarts. Migrations
run automatically at startup inside a transaction. **Take a `VACUUM INTO` snapshot before
applying any migration** so a bad upgrade is a one-command rollback.

**Testing strategy proportional to the stakes:** heavy table-driven tests on the ingest
pipeline, hash verification, slug generation and link-state resolution; `httptest` integration
tests over a temp directory + temp SQLite for the API; a golden-file test that a generated QR
SVG **decodes back to the expected URL** (this protects the printed artifact, which is the
one thing that cannot be fixed later). Skip UI tests. Aim for high coverage on ingest/backup
and near-zero elsewhere.

---

## 10. Open questions for the owner

1. **Domain and registrar.** Which short domain, which registrar, what registration term, and
   which *independent* email address receives renewal notices? This is the highest-risk
   20-year dependency in the project and it is decided by the owner alone.
2. **Is the admin plane public or private?** Binding `/admin` and uploads to
   Tailscale/WireGuard removes almost all attack surface but means uploading requires the VPN
   on the phone. Strong recommendation for private; the cost is real and it's the owner's
   call.
3. **Is ~2× storage for H.264 web copies acceptable?** The alternative is occasional silent
   playback failure on some viewers' devices. Recommendation: yes, accept the cost — but it
   sets the disk-sizing budget.
4. **Offsite backup target and budget.** Backblaze B2 / Hetzner Storage Box / a relative's
   NAS over Tailscale. Needed to finish the 3-2-1 design.
5. **Should any link ever expire?** Recommendation: **no** — expiry on a printed, unreprintable
   artifact is a self-inflicted wound. Confirm this, since it contradicts the usual
   share-link instinct and appears as "link expiry policy" in the brief.
6. **Does the owner accept Go on the server despite Kotlin on Android?** The one-language
   argument is legitimate; if it's rejected, the fallback is Ktor + SQLite and several
   deployment conclusions above change.
7. **Filesystem control.** Can the box run ZFS or btrfs with a mirror? If yes, that is the
   single biggest durability win available and should be decided before data lands.
8. **Succession plan.** Who else gets the domain credentials, server access and the
   `ARCHIVE-README.txt`? A family archive with exactly one person able to maintain it has a
   20-year single point of failure that no technical choice can address.

---

## Sources

- [Go Release History](https://go.dev/doc/devel/release) ·
  [Go 1.26.2/1.25.9 security release](https://groups.google.com/g/golang-announce/c/0uYbvbPZRWU) ·
  [Go 1.26 support lifecycle](https://versionlog.com/golang/1.26/)
- [caniuse: HEVC/H.265 video format](https://caniuse.com/hevc) ·
  [HEVC browser support in 2026](https://vid-crush.com/blog/hevc-browser-support/) ·
  [AV1/H.265 support data from 1M+ devices](https://webcodecsfundamentals.org/datasets/codec-analysis-2026/)
- [Android 12 OEM default capture format change (HEVC)](https://www.xda-developers.com/oems-change-default-video-capture-format-android-12-hevc/) ·
  [Samsung HEVC recording mode](https://r2.community.samsung.com/t5/CamCyclopedia/New-Recording-Mode-HEVC-encoding/ba-p/13831553)
- [MinIO community edition archived — what still runs in 2026](https://stormdevelopments.ca/blog/minio-s-community-edition-is-archived-what-still-runs-in-2026/) ·
  [MinIO admin UI removed from Community Edition](https://www.blocksandfiles.com/ai-ml/2025/06/19/minio-users-complain-after-admin-ui-removed-from-community-edition/1610856) ·
  [MinIO in maintenance mode](https://bizety.com/2025/12/06/minio-in-maintenance-mode-open-source-alternatives/) ·
  [OpenMaxIO fork](https://github.com/OpenMaxIO/openmaxio-object-browser)
- [Litestream v0.5.0 release](https://fly.io/blog/litestream-v050-is-here/) ·
  [Litestream #1083: silent replication failure in v0.5.6+](https://github.com/benbjohnson/litestream/issues/1083) ·
  [Litestream: how it works](https://litestream.io/how-it-works/)
- [tusd (Go reference tus server)](https://github.com/tus/tusd) ·
  [tus resumable upload protocol 1.0](https://tus.io/protocols/resumable-upload) ·
  [tusd v2 on pkg.go.dev](https://pkg.go.dev/github.com/tus/tusd/v2)
- [piglig/go-qr](https://github.com/piglig/go-qr) ·
  [skip2/go-qrcode](https://github.com/skip2/go-qrcode) ·
  [wamuir/svg-qr-code](https://pkg.go.dev/github.com/wamuir/svg-qr-code)
- QR mode/version measurements in §5 were produced locally with the `segno` encoder
  (`error='M'`), comparing lowercase (byte mode) against uppercase (alphanumeric mode) URLs.
