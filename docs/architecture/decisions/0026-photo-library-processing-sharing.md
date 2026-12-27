# ADR 0026: The photo library, optional processing, and sharing in and out

**Status:** accepted 2026-12-26 for the direction and the answers in §9, which are the owner's.
§7 and §8 (sharing) are built. The details of §1–§6 are the architect's proposal; the branch
that builds each step settles them, contract first.

## Context

The owner runs Immich for the phone's photos next to Qmember for curated memories, and wants
one app. Two routes were on the table:

- **(B)** Immich stays as the storage and AI backend, and Qmember's server sits in front of it.
- **(A)** Qmember builds the features it wants itself, with Immich as the reference.

`docs/research/immich-as-photo-library.md` first recommended (B). The owner objected to (B):
two user managements, data in two backends, one more server in the middle. The owner leans
towards (A), picks the features, and lets AI do the implementation.

## Decision

**Route (A).** Qmember gets its own photo library. Reasons:

- **One place for data, accounts and backups.** Under (B) every family member needs an Immich
  account mapped to a Qmember member, and names of people exist only in Immich's Postgres.
- **Most of the base exists.** Resumable uploads that survive an app kill, members, albums,
  photos and documents as kinds, posters and thumbnails, editing, a visibility rule (ADR 0021,
  0023–0025).
- **The SQLite database Qmember has is enough; no second database server is needed.** It
  holds and indexes everything searchable (§5). The one part that might have needed Postgres
  with a vector extension is search by meaning: a model describes each photo with 768 numbers,
  and a search compares the numbers of the typed words with those of every photo. That
  comparison alone, in plain Go on one thread with the numbers in memory, took a median of
  14 ms for 50,000 photos and 29 ms for 100,000, and 153 MB and 307 MB of memory. Measured
  2026-12-26 on the owner's 16-thread desktop with random numbers, no pictures and no model: it
  says that the comparison is fast enough, nothing about how good results are or how long a
  model needs per photo. A NAS will be slower.

What (A) costs: Qmember maintains its own gallery and backup engine from now on. That is why
the library is kept apart from the memories (§1) and processing is optional (§5).

### 1. Two tiers in one archive

| | Library | Memories |
|---|---|---|
| What | Everything backed up from a member's phone | What somebody chose to keep |
| Where | `library/<handle>/YYYY/MM/<ULID>/` with `original.<ext>` and `item.json` (`qmember/item/v1`) | `media/YYYY/MM/<ULID>/` with `memory.json`, unchanged |
| Slug, public page, QR code | none | yes |
| Who sees it | only that member, not even the archive's owner (§9) | ADR 0023 §4 |
| Can be deleted by the member | yes, with a bin | as today |

- **The viewer plane never reads `library/`.** In production it doesn't even get the
  directory mounted. A mistake in the viewer can't publish somebody's camera roll.
- The memory format stays frozen. A reader from 2046 needs to know nothing about the library.
- The file is the identity in both tiers (SHA-256). Duplicates are recognised per member in
  the library, so nobody learns that somebody else already has a file.

### 2. Promoting

A library item becomes a memory in one step, without a second upload:

1. write `memory.json` with a new slug into the item's directory, fsync;
2. rename the directory from `library/…` to `media/…`, fsync both parents;
3. update the index.

The ULID stays. A crash between 1 and 2 leaves an item with a `memory.json`; the next start
finishes the move. If the archive already holds a memory with the same bytes, the caller
becomes one of its uploaders (ADR 0023 §6).

**Putting something into any Qmember album promotes it.** Albums therefore hold memories only,
and the album rules don't change. Folders of the phone (Camera, WhatsApp Images) are filters
in the library, not albums. The memory stays visible in its member's library view, marked.

Going back is possible while a memory was never printed and is in no album.

### 3. The list no longer fits in one answer

`GET /api/v1/memories` sends the full list each time. The example entry in api.md is 757 bytes,
so 50,000 photos would be about 38 MB per refresh. The library gets its own endpoint with a
change cursor: "everything since N", deletions included. The app keeps the result in SQLite on
the phone, which also gives it the offline start that STATUS lists as missing. Memories move
to the same mechanism.

### 4. The phone's photos and automatic backup

- The gallery shows the phone's own photos (MediaStore) and the server's in one timeline,
  matched by SHA-256. Each tile says whether it is backed up.
- **New permissions**, a deliberate change of ADR 0021's ceiling: `READ_MEDIA_IMAGES`,
  `READ_MEDIA_VIDEO`, `ACCESS_MEDIA_LOCATION`. Without the last one Android removes the GPS
  position from the bytes, and what we'd back up would not be the original. The app asks when
  somebody turns the library on, not before. Without it the app works as today.
- The JavaScript side gets IDs and thumbnails. Only the native module reads originals, and it
  uploads only to the paired server. This limits what a bad over-the-air update can do.
- **Automatic backup can't use today's upload job.** Android allows user-initiated transfer
  jobs only from a visible app and rules them out for automatic features. The first big backup
  runs through that job, started by a tap. New photos after that go through a job triggered by
  MediaStore changes, plus a periodic one, both under Android's quotas.
- Which folders, Wi-Fi only (ADR 0016) and only while charging are settings.
- "Free up space" comes last, and offers only files whose offsite backup is confirmed
  (`backed_up_at`, ADR 0021).

### 5. Processing: optional, in its own service

- **Metadata** (camera, date, position, place name from an offline list) is read by the server
  itself. It needs no AI and is always on.
- **AI runs in a separate, stateless service** that the server calls over HTTP. It holds no
  data and no accounts, may run on another machine with a GPU, and may be off or missing. The
  server stays one static binary (ADR 0004).
- **Tasks, not products.** The server asks for a task: `embed` (search by meaning), `faces`,
  `text` (OCR), `describe` (titles), later `enhance`. The config maps each task to a provider
  and a model: a local open model, a classical algorithm, or a cloud provider.
- **Switches at three levels:** the whole of it, each task, and each member for faces.
- **A cloud provider is opt-in per task** and runs only on something a person chose, never on
  the whole library in the background. The app says where the picture goes.
- **No persisted queue** (ADR 0005). Results are stored per item, task and model. What has no
  result for the current model is the work list. Changing a model is thereby a re-run, and the
  old results serve until it is done.

**Where the data lives**

| What | Where | If the database is lost |
|---|---|---|
| Date, place, camera, file facts | Read from the file into SQLite, indexed | read again |
| What a model found: the numbers for search by meaning, face boxes, text in pictures, drafts | SQLite, one row per item, task and model | computed again |
| What a person wrote or decided: titles, stories, names of people, merges, "that isn't her" | The sidecar, or `people/<ULID>/person.json`; SQLite holds a copy for searching | rebuilt from the files |

**Every generated value says where it comes from:** task, provider, model and its version or
file hash, the settings or prompt, the machine, when, how long it took, the model's confidence
where it gives one, the version of the item it looked at, and what became of it (open,
accepted, changed, dismissed, by whom). That makes it possible to compare models, to redo only
what an old model made, and to tell a guess from a fact.

An accepted draft becomes the person's word and goes to the sidecar, with a short note of its
origin (model and date), so a reader in 2046 can tell too. AI never overwrites a person's words.

### 6. Suggestions

Drafted titles, stacks of similar shots, collages, better versions, short videos and proposed
albums are all the same thing: a **suggestion** that somebody accepts, changes or dismisses.
There is one list for them and one rule: nothing is saved until it is accepted. An accepted
collage or edit becomes a new item with `derived_from`; the original never changes. A new
service later is a new kind of suggestion, not a new part of the app.

The AI button on a memory's back asks for one suggestion, now.

### 7. Sharing in

Qmember appears in Android's share menu for photos, videos, audio, PDF, text and office files,
one or several at once. A small sheet opens over the other app: **Memories**, the last albums,
**New album**, and **Library only** once the library exists.

- Android's permission to read a shared file usually ends with the receiving screen. If it
  can't be kept, the upload module copies the file into the app's own storage first and
  deletes the copy after finalise.
- It has to work without the server in reach. A new album is then created together with the
  first upload, so `POST /api/v1/groups` accepts an ID made by the app and becomes repeatable
  (feature `album_ids`). The app keeps the names of the albums on the phone for this.
- Shared words (a link, a note) become a text document.
- Another app can't make Qmember upload Qmember's own files: only content of other apps'
  providers is read.
- **Date and time always arrive. The position may not:** Android removes it from the phone's own
  gallery files unless the reading app has `ACCESS_MEDIA_LOCATION`. That comes with step 3.

### 8. Sharing out

"Share" hands over the original file, byte for byte, with its own name, type and embedded
date and position. For one or several items. This is a file, not a link; share links stay M2.

- **WhatsApp re-encodes a photo sent the normal way and drops its metadata.** Sent as a
  document it stays intact. So the sheet offers "Send as photo" and "Send as file (keeps date
  and place)". Whether a generic file type makes WhatsApp treat it as a document must be
  checked on a phone.
- The original comes from the server, is checked against its SHA-256, and stays in the app's
  cache for a day, because the other app reads it when it likes.
- Later: a third choice that removes the position, for people outside the family.

### 9. The owner's answers (2026-12-26), and what is open

1. **A member's library is private, from the archive's owner too.** In the app nobody else sees
   it. Whoever runs the server can still read the disk, and the app says so.
2. **The library is a tab of its own**, "Photos", not a filter in Memories. Photos that are
   already memories carry a mark.
3. **The app may ask for all photos and videos and their position** (§4), when somebody turns the
   library on.

*Settled by [ADR 0027](0027-processing-service-and-models.md) §3: freely licensed models, no InsightFace.*
Open: **face models.** Immich uses InsightFace `buffalo_l`. Its README says InsightFace permitted
   that for Immich, and that the permission doesn't extend to third parties. Qmember has to read the
   licence itself or use a freely licensed model, which may recognise less well. Needed before
   step 5.

## Order of work

Each step is usable on its own. `api.md` first, as always.

1. **Sharing in and out** (§7, §8). Built 2026-12-26, app 0.4.0.
2. **Library on the server and list by cursor** (§1–§3), with promoting.
3. **Gallery and automatic backup on the phone** (§4).
4. **Metadata, places, and import from Immich:** originals, albums, and the names of people
   as far as its API gives them.
5. **The processing service:** search by meaning, then faces, then text in pictures.
6. **Suggestions:** titles first, then stacks, then the creative ones.

**Two gates:**
- **Immich keeps running, and nothing is deleted from a phone, until M3's offsite backups
  work.** The test server has one disk and no backup (ADR 0022 §5).
- A few weeks with both in parallel, comparing counts and hashes, before Immich is turned off.

## Consequences

- ADR 0001 stands for what a printed code depends on. Its scope statement (a small system)
  does not: Qmember becomes a photo app with an archive inside.
- "Survives two years of neglect" (01-context) is promised for memories, the viewer and
  backups. The library, the phone backup and processing need upkeep, mostly because Android
  and models change.
- Storage and the offsite backup are sized by the photo library, not by the memories. This
  changes OPEN-QUESTIONS #5, #7, #9 and #23. A GPU becomes a wish, not a requirement.
- Immich is AGPL and Qmember is Apache-2.0. Ideas and thresholds may be reused, code may not.
- To change when accepted: ADR 0021 (permissions), sidecar-schema (`item`, `person`), api.md
  §3.5, ROADMAP.
