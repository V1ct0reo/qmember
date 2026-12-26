# Research: one photo app, with Immich's features

Research date: **2026-12-26**. Immich was read at `18a49e6` (2026-12-26, server and app
`4.0.0-rc.0`), cloned outside this repository. Paths in this document
are relative to that checkout unless they start with `docs/` of this repo.

---

## 1. The question

The owner runs Immich for the phone's photo library and is building Qmember for curated
memories. That is two photo systems and two apps. The question is whether Qmember could
replace Immich, with a split between:

- **the library**: everything the phone takes, backed up and searchable;
- **the memories**: a curated subset that gets permanent URLs and printed QR codes.

The owner wants Immich's features in the library: people recognition, AI categorisation,
rich search, the metadata database, and whatever else Immich has.

Short answer: the two-tier split is the right model, and Immich doesn't have it. Qmember
builds the library itself, with Immich as the reference:
[ADR 0026](../architecture/decisions/0026-photo-library-processing-sharing.md).

> **Corrected 2026-12-26.** The first version of this note recommended keeping Immich as the
> backend behind Qmember's server. It was written from a checkout 24 commits behind `main`, so
> it missed that photos, documents, albums, thumbnails and editing already exist (ADR 0024,
> 0025). It also judged the effort by the size of Immich's code base. Sections 2 to 4 describe
> Immich and still hold; section 5 is rewritten.

---

## 2. What Immich actually has

| Area | What it does | Where |
|---|---|---|
| People | Face detection and embedding (InsightFace `buffalo_l`), incremental DBSCAN-style clustering (3 faces minimum, cosine distance 0.5), naming, merging, hiding, birthdays, people shared between users | `server/src/services/person.service.ts:462-728`, `docs/docs/features/facial-recognition.md` |
| Semantic search | CLIP/SigLIP embeddings per asset (default `ViT-B-16-SigLIP2__webli`, 768-dim), text query in many languages, "find similar to this photo" | `server/src/services/smart-info.service.ts`, `server/src/repositories/search.repository.ts:599-620` |
| Text in photos | OCR (PaddleOCR `PP-OCRv5_mobile`), searchable with a trigram index | `server/src/services/ocr.service.ts` |
| Metadata search | About 30 filter fields with operators and `or` groups: camera, lens, city, country, rating, description, file name, dates, people, tags, albums, file size, OCR text | `server/src/dtos/search.dto.ts:209-240` |
| Metadata extraction | exiftool with timezone inference from GPS, XMP sidecar reading, live photos (iPhone) and motion photos (Samsung/Google) linked or extracted | `server/src/services/metadata.service.ts` |
| Places | Offline reverse geocoding from GeoNames `cities500` and Natural Earth; map tiles come from `tiles.immich.cloud` | `server/src/repositories/map.repository.ts:154-190` |
| Auto "memories" | "On this day" and birthday collections, generated nightly | `server/src/services/memory.service.ts` |
| Duplicates | Near-identical photos found by CLIP distance (0.01) | `server/src/services/duplicate.service.ts` |
| Organising | Albums (shared, with roles), tags (hierarchical), stacks, favourites, archive, trash, a PIN-locked folder, partner sharing of a whole library | `server/src/schema/tables/` |
| Editing | Non-destructive crop, rotate, mirror | `server/src/dtos/editing.dto.ts` |
| Sharing | Links with a 50-byte random key, optional slug, password, expiry | `server/src/services/shared-link.service.ts` |
| Video | H.264 720p transcode, optional live HLS at 480/720/1080 | `server/src/services/hls.service.ts` |
| Automation | New in 4.0: WASM plugins (Extism) and workflows such as "on upload, if file name contains screenshot, archive it and add to album". Server only, no UI extension point in the app | `server/src/repositories/plugin.repository.ts`, `packages/plugin-core/manifest.json` |
| Housekeeping | External (read-only) libraries, storage template, nightly integrity check, nightly `pg_dump` (14 kept) | `server/src/services/library.service.ts`, `database-backup.service.ts` |

**There is no AI categorisation.** Immich doesn't tag photos with "beach", "dog" or "birthday".
The ML service knows three tasks: CLIP, faces and OCR (`machine-learning/immich_ml/schemas.py:23-26`).
What feels like categorisation is CLIP search: you type "dog on the beach" and it ranks every
photo by distance to that text. Explore shows cities and recent uploads, not categories. If
the owner wants actual categories, that is something Immich doesn't do either. It could be
built on top of CLIP (score each photo against a fixed list of category texts), but that is
new work in any option.

**Audio is still not an asset.** `AssetType.Audio` exists in the enum, but upload accepts
only image and video extensions (`server/src/utils/mime-types.ts:103-176`,
`server/src/services/asset-media.service.ts:72-76`). Nothing changed since the August research
(`docs/research/existing-solutions.md` §4.1).

---

## 3. How Immich is built, and what that means here

**The ML service is a separate, stateless program.** Python, FastAPI, ONNX Runtime, port
3003. One endpoint, `POST /predict`, takes a multipart form with the image bytes (or a text)
and a JSON list of models to run, and returns embeddings, face boxes and OCR boxes as JSON
(`machine-learning/immich_ml/main.py:155-182`). It has no authentication and keeps no data
(`docs/docs/guides/remote-machine-learning.md:5`). Any server can call it. Models come from
Hugging Face on first use. Backends cover CPU, CUDA, ROCm, OpenVINO, ARM NN and RKNN.

**The database is the system of record for curation.** People names, which face belongs to
whom, albums, stacks, favourites, archive and trash state, edits, shared links: all of it
lives only in Postgres. Immich writes five fields back to XMP sidecars (description, date with
timezone, GPS, rating, tags; `metadata.service.ts:490-541`). Lose the database and the
photos survive, but every person you named is gone. For a bulk library that is a fair
trade. For printed QR codes it is the opposite of ADR 0005.

**The mobile app is a large, mature codebase.** Flutter, about 69,500 lines of Dart in 622
files, 8,600 lines of Kotlin and Swift, a 6,200-line Rust core for image decoding. It keeps
device assets (from MediaStore) and server assets in separate SQLite tables and merges them
into one timeline with a single SQL query that matches them by SHA-1
(`mobile/lib/data/db/main/query/merged_asset.drift`). Each thumbnail shows a cloud badge:
on the phone only, on the server only, or both. Android backup runs from WorkManager, which
starts a headless Flutter engine. Uploads are not resumable; a failed upload starts over.
The rewrite to the new architecture is finished.

**It changes fast.** v3.0.0 shipped on 1 July 2026 with breaking API changes. At this HEAD
the repo is already at 4.0.0-rc.0. Two major versions in six months.

**It needs a real machine.** 6 GB RAM minimum, 8 GB recommended, 2 to 4 cores, an x86-64-v2
CPU for the ML container, Postgres with VectorChord on local SSD
(`docs/docs/install/requirements.md:20-40`). The default SigLIP2 model alone takes about
3 GB of RAM while loaded (`docs/docs/features/searching.md`).

**The licence is AGPL-3.0.** Qmember is Apache-2.0. Calling Immich over HTTP is fine, they
stay separate programs. Copying Immich code into Qmember is not, unless Qmember becomes AGPL.
Ideas, algorithms and thresholds are free to reuse.

---

## 4. The two tiers are a good idea

Immich has no curated layer. Its nearest things are albums, auto-generated "memories" and
shared links, and none of them is a permanent identity. The owner's split fits Qmember's
architecture well, because the two tiers have different durability needs:

| | Library | Memories |
|---|---|---|
| Content | Everything from the phone | A chosen subset, plus recordings that only exist here (audio) |
| Size | Tens of thousands of items | Hundreds |
| Loss if the index dies | Annoying: re-run ML, re-name people | Not allowed: sidecars are the truth (ADR 0005) |
| Lifetime promise | Best effort, can be rebuilt or replaced | 20 years, printed |
| Who maintains the engine | Can be someone else's project | Qmember, small and owned |

Curating means copying the original out of the library into Qmember's archive, with a
sidecar and a slug. After that the memory doesn't depend on the library at all. A printed
code never touches Immich. This keeps ADR 0001's rule: no third-party application between
a printed QR code and a media file.

One naming clash: Immich calls its "on this day" collections "memories". In Qmember a
memory is curated and permanent. The app should keep the Qmember meaning and call the other
thing something else ("On this day").

---

## 5. Options

| | What it means | Verdict |
|---|---|---|
| A. Build the library in Qmember | One archive, one set of accounts, one backup. Qmember maintains a gallery and a backup engine. | **Chosen**, ADR 0026 |
| B. Immich behind Qmember's server | Less to build. Two user managements, two stores, two backups, an adapter to repair after Immich's breaking releases. | Rejected by the owner: too many moving parts |
| C. Immich's app as the one app | Cheapest. Audio, labels and the family features still need Qmember's app. | Doesn't meet the goal |

Ideas worth taking from Immich, not its code (AGPL-3.0, Qmember is Apache-2.0):

- matching phone and server photos by the hash of the original (Immich uses SHA-1; Qmember
  already has SHA-256);
- MediaStore generation numbers, to find what changed without a full scan;
- choosing folders in three states: selected, not selected, excluded;
- face grouping step by step: at least 3 faces, cosine distance at most 0.5, unclear ones
  deferred;
- near-duplicates by embedding distance (0.01);
- a change cursor per row and a list of deletions for sync;
- the date and timezone rules in `metadata.service.ts`.

What not to take: Postgres with a vector extension. ADR 0026 has the measurement.
