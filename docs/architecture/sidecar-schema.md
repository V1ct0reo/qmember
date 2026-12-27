# Qmember — Sidecar JSON schema v1 (`qmember/memory/v1`, `qmember/group/v1`, `qmember/label/v1`) and the data-root layout

**Status:** **frozen v1 (2026-12-13).** From here on, changes follow the versioning rule in
§4: additive changes are v1.x, anything else is a new major. Earlier history: proposed in
the revision pass (2026-08-18). Revised 2026-10-31 after the review round: approximate dates,
people and place, owner-only fields with an explicit visibility rule, group
order/description/sealing, the `qmember/label/v1` print-ledger record, a valid example slug
with a specified checksum. Revised again for the freeze, 2026-12-13, before the first ingest
code:
- the ADR 0003 slug format, with ADR 0003's own vector as the worked example;
- every path relative to the data root (ADR 0022 §1);
- `content_type` and the probe whitelist table (§1.2);
- the `unknown` date precision, for ADR 0003's `00000000` date;
- the meaning of `media/YYYY/MM/`, the data-root layout (§6) and `INDEX.csv` (§7).

None of these is a migration, because nothing was written before them.

This file **is** the freeze that OPEN-QUESTIONS #12 asked for. It must exist and be complete
**before the first line of ingest code**. A copy of its field tables lives in
`ARCHIVE-README.txt`.

The sidecar is one of exactly two contracts a stranger could rewrite the server against (the
other is the URL scheme, ADRs 0002/0003). It is the one format that must be readable in 2046
with no running software, so it is UTF-8 JSON, uncompressed, and needs no comments to be
understood. Its keys are self-describing and its timestamps are ISO-8601 with offsets.
Writers emit it pretty-printed (2-space indent, LF line endings, no BOM), so a person can
read it in any text editor.

**Paths.** Every path in this document, and every path stored in any file it specifies, is
**relative to the data root**. Paths use `/`, never start with `/`, and contain no `.` or `..`
segments. Nothing inside the data root stores an absolute host path (ADR 0022 §1; the
transient exceptions are listed in §6).

---

## 1. `memory.json` — one per memory, next to the original

Lives at `media/<YYYY>/<MM>/<ULID>/memory.json`. `<YYYY>/<MM>` is the UTC year and month of
the ULID's timestamp, i.e. the month the memory was **ingested**, never `recorded_at` (§6).
The sidecar is written **after** the media file is durable (ADR 0005 fsync ordering), so if
the sidecar exists, the media file is complete.

| Field | Type | Req | Meaning |
|---|---|---|---|
| `schema` | string | ✔ | Exactly `"qmember/memory/v1"`. Readers reject unknown majors; unknown *extra fields* are always ignored (that is how v1.x additions stay compatible, §4). |
| `id` | string | ✔ | ULID (26 uppercase Crockford base32 characters); equals the directory name. Never changes. |
| `slug` | string | ✔ | The printed capability slug in canonical form: `YYYYMMDD-` + 12 random Crockford base32 characters + 1 Luhn-mod-32 check character, e.g. `20261212-7Q2M9XHP4RT0M` (ADR 0003). The date part comes from `recorded_at` (§1.1). Unique across all memories and groups, never reused. Re-minted when the date is corrected, until the memory is first printed (`print_batches` non-empty); frozen from then on. **The identity of every printed code for this memory, whatever host the QR names (ADR 0020). This field is why total DB loss cannot orphan a printed QR.** |
| `sha256` | string | ✔ | SHA-256 of the original, 64 lowercase hex characters. The client declares it at upload, the server verifies it at finalise (ADR 0008). |
| `original_file` | string | ✔ | Path of the master, relative to the data root, e.g. `"media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB/original.mp4"`. Always in this sidecar's own directory and always named `original.<ext>`. The extension is **server-derived from ffprobe** (§1.2), never from the client filename (content-type hardening, ADR 0006). |
| `original_filename` | string | – | The client's filename, kept as metadata only. Never used to derive extension or Content-Type. |
| `kind` | string | ✔ | `"video"`, `"audio"`, `"image"` or `"document"`, probed and whitelisted (§1.2). `image` and `document` are v1.x additions (ADR 0024). |
| `content_type` | string | ✔ | The MIME type the original is served with, from the probe (§1.2), e.g. `"video/mp4"`. Never from the client. |
| `probed_container` | string | ✔ | `<container>/<video codec>/<audio codec>`; for images and documents `<format>/<codec or none>/none`, e.g. `"jpeg/mjpeg/none"`, `"pdf/none/none"` (§1.2). The container is its whitelist name (§1.2); the codecs are ffprobe's `codec_name` of the first video stream (cover art excluded) and the first audio stream; `none` stands for an absent stream. Examples: `"mp4/hevc/aac"`, `"mp4/none/aac"`. For humans, and as input to the transcode decision (ADR 0006). |
| `size_bytes` | integer | ✔ | Size of the original in bytes. |
| `duration_seconds` | number | – | From ffprobe (`format.duration`). Never set for images and documents. |
| `title` | string | ✔ | Human title. Plain text; HTML is never interpreted. May be `""` (untitled); pages then show the date instead. |
| `title_origin` | object | – | *v1.x, ADR 0027.* The title began as a model's draft that somebody accepted: `{"model": "qwen3.5:4b-q4_K_M", "at": "…", "changed": true}`. `changed`: not word for word. Absent for a title somebody wrote. |
| `note` | string | – | Free-text context for the viewer page. Plain text. |
| `note_by` | string | – | *v1.x, ADR 0025.* Handle of the member who last wrote `note`. Absent: the uploader. |
| `recorded_at` | string or null | ✔ | When the memory happened: ISO-8601 **with the UTC offset the client supplied**, written as `YYYY-MM-DDTHH:MM:SS±HH:MM`. For approximate dates, the earliest plausible instant (e.g. `1987-12-01T00:00:00+01:00` for "Christmas 1987"). `null` exactly when `recorded_at_precision` is `"unknown"`. |
| `recorded_at_precision` | string | ✔ | `"exact"` \| `"day"` \| `"month"` \| `"year"` \| `"decade"` \| `"unknown"` (§1.1). Digitised tapes and remembered events rarely have exact timestamps; this keeps the archive from fabricating history. Viewer pages render the date at this precision. Writers always write it; readers treat an absent value as `"exact"` (the field was optional before the freeze). |
| `date_label` | string | – | Human wording shown instead of a computed date, e.g. `"Christmas 1987"`, `"summer at the lake, early 90s"`. Plain text. |
| `people` | array of string | – | Free-text names of who appears in or tells the memory. No identity model, no linking — just names a 2046 reader recognises. |
| `tags` | array of string | – | *v1.x, ADR 0025.* Free words, lower case, e.g. `["lake", "boat"]`. |
| `place` | string | – | Free-text place, e.g. `"Grandma's garden"`. Never GPS; no geocoding dependency. |
| `source` | string | – | **Owner-only.** Provenance, e.g. `"VHS tape 'Christmas 87', digitised 2026"`. |
| `owner_note` | string | – | **Owner-only.** Private context never shown to viewers. |
| `ingested_at` | string | ✔ | ISO-8601 with offset, server clock: when the sidecar was first written. |
| `uploaded_by` | string | ✔ | Uploader identity: the **handle** of the member who uploaded it (ADR 0023 §3; OPEN-QUESTIONS #12, decided). `"owner"` for the archive owner's uploads, for `qmember import` and the admin page, and for every memory written before M1b. Never a device ID, because device records live in SQLite and are re-created on re-pairing. |
| `also_uploaded_by` | array of string | – | *v1.x, added for M1b (ADR 0023 §6).* Handles of other members who later uploaded the same bytes (the same SHA-256): one memory per file, but each of them counts as an uploader. Absent when empty. |
| `groups` | array of string | ✔ | Group ULIDs; `[]` when the memory is in no group. Groups exist from M1b, as albums (ADR 0023 §5). **Scope note:** membership is rendered on the memory page as the group *title in text only*, never a link to `/g/…` — capability scope must not escalate upward (ADR 0007). |
| `link_state` | object | ✔ | **The system of record for revocation**, §1.4. The DB row is a cache. |
| `derivative` | object | – | State of the web copy (ADR 0006): `{"status": "none"\|"done"\|"failed", "file": "<path>", "ffmpeg_version": "…", "attempts": n}`. **Absent** means no decision has been made yet; with `transcode = "off"` (the development default, ADR 0022 §5) it stays absent, and the sweep treats absent as "check". `"none"`: the probe says the original is already web-ready, so no copy is needed. `"done"`: `file` exists; it is `derived/<ULID>/web.mp4` or `derived/<ULID>/web.m4a`. `"failed"`, after N retries, is a served-from-original state, alerted via `/healthz`, never a silent queue entry. `ffmpeg_version` records what produced the copy (ADR 0010 drift tracking). |
| `poster` | object | – | *v1.x, ADR 0025.* The still pictures made from the original: `{"status": "done"\|"none"\|"failed", "width": 4032, "height": 3024, "ffmpeg_version": "…", "attempts": n}`. `done`: `derived/<ULID>/poster.jpg` and `thumb.jpg` exist; `width` and `height` are the original's, after its rotation is applied. `none`: this kind has no picture. Absent: not decided yet. |
| `print_batches` | array of string | – | IDs of label-sheet print runs this memory's QR appeared in — recorded at print time so "gate everything on that stolen sheet" is a selectable set forever (ADR 0007). Cheap now, impossible to retrofit onto paper. Non-empty means the slug is frozen (ADR 0003). The full record of each physical label (exact URL, host, placement) lives in the print ledger, §3. |

### 1.1 Dates, precision and the slug's date (ADR 0003)

| `recorded_at_precision` | What is known | `recorded_at` holds (by convention) | Slug date |
|---|---|---|---|
| `exact` | Date and time | The instant | `YYYYMMDD` |
| `day` | The date, not the time | That day, `00:00:00` | `YYYYMMDD` |
| `month` | Year and month | The 1st of the month, `00:00:00` | `YYYYMM00` |
| `year` | The year | 1 January, `00:00:00` | `YYYY0000` |
| `decade` | Roughly when | 1 January of the earliest plausible year | `YYYY0000` |
| `unknown` | No usable date | `null` | `00000000` |

Seasons and "around" are wording on top of these (ADR 0025): "Summer 1987" is `month` with
`1987-06-01` and `date_label` `"Summer 1987"` (spring 1 March, summer 1 June, autumn
1 September, winter 1 December of the year named); "Around 1975" is `year` with `1975-01-01`
and `date_label` `"Around 1975"`.

`YYYY`, `MM` and `DD` are the calendar date **in `recorded_at`'s own offset**, not in UTC
(ADR 0003). The server derives the slug date when it mints the slug. A later correction of
`recorded_at` re-mints the slug only until the first print; after that the slug keeps its
date, and the sidecar is authoritative.

### 1.2 Probe-derived fields: the type whitelist (ADR 0006 §3)

At finalise, the server first reads the start of the assembled upload (the signature
table below), then runs ffprobe, and decides everything type-related from the bytes. The
client's filename and any type the client declares are ignored.

- **`kind`:** `video` if the file has at least one video stream that is not cover art
  (`disposition.attached_pic` is 0); otherwise `audio` if it has at least one audio stream;
  otherwise the upload is rejected (`no_audio_or_video`).
- **Container, extension and `content_type`:**

| Container | Accepted when ffprobe's `format_name` is … | `kind: video` | `kind: audio` |
|---|---|---|---|
| `mp4` | `mov,mp4,m4a,3gp,3g2,mj2` (the ISO-BMFF family, including QuickTime and 3GP files) | `original.mp4`, `video/mp4` | `original.m4a`, `audio/mp4` |
| `webm` | `matroska,webm`, and every stream's codec is VP8, VP9, AV1, Vorbis or Opus | `original.webm`, `video/webm` | `original.webm`, `audio/webm` |
| `mp3` | `mp3` | — | `original.mp3`, `audio/mpeg` |
| `wav` | `wav` | — | `original.wav`, `audio/wav` |
| `flac` | `flac` | — | `original.flac`, `audio/flac` |
| `ogg` | `ogg` | `original.ogg`, `video/ogg` | `original.ogg`, `audio/ogg` |

Anything else is rejected at finalise (`container_not_allowed`), Matroska with other codecs
included. A file ffprobe can't identify at all is rejected as `unrecognised`. The "—" cells
cannot occur, because cover art doesn't count as video. A whitelisted container whose codecs
a browser can't play (HEVC, AMR, …) is still accepted: making it playable is the web copy's
job (ADR 0006 §4).

**Photos and documents** (v1.x, ADR 0024). The signature check runs **before** ffprobe,
because ffprobe reports a HEIC or AVIF photo as `mov,mp4,…` and can't read PDFs at all.

| Detected by | Condition | `kind` | File, `content_type` | `probed_container` | Inline (§4.5 of api.md) |
|---|---|---|---|---|---|
| Signature | starts with `%PDF-` | `document` | `original.pdf`, `application/pdf` | `pdf/none/none` | yes |
| Signature | a ZIP whose `mimetype` entry names an OpenDocument text, spreadsheet or presentation | `document` | `original.odt` / `.ods` / `.odp`, `application/vnd.oasis.opendocument.text` / `.spreadsheet` / `.presentation` | `odt/none/none` etc. | no |
| Signature | a ZIP with `[Content_Types].xml` and `word/document.xml`, `xl/workbook.xml` or `ppt/presentation.xml` | `document` | `original.docx` / `.xlsx` / `.pptx`, the Office Open XML type | `docx/none/none` etc. | no |
| Signature | any other ZIP | rejected, `container_not_allowed` | | | |
| Signature | ISO-BMFF `ftyp` with major or compatible brand `heic`, `heix`, `heim`, `heis`, `mif1` or `msf1` (and no AVIF brand) | `image` | `original.heic`, `image/heic` | `heif/none/none` | no |
| Signature | ISO-BMFF `ftyp` with brand `avif` or `avis` | `image` | `original.avif`, `image/avif` | `avif/none/none` | yes |
| Signature | at most 16 MiB, valid UTF-8, no NUL and no control character but tab, LF, CR and FF | `document` | `original.txt`, `text/plain; charset=utf-8` | `txt/none/none` | yes |
| ffprobe | `format_name` `jpeg_pipe` or `image2` with codec `mjpeg` | `image` | `original.jpg`, `image/jpeg` | `jpeg/mjpeg/none` | yes |
| ffprobe | `png_pipe` with `png` | `image` | `original.png`, `image/png` | `png/png/none` | yes |
| ffprobe | `webp_pipe` with `webp` | `image` | `original.webp`, `image/webp` | `webp/webp/none` | yes |
| ffprobe | `gif` with `gif` | `image` | `original.gif`, `image/gif` | `gif/gif/none` | yes |

Any other image format ffprobe recognises (BMP, TIFF, SVG, …) is rejected with
`container_not_allowed`. An image or document memory has no `duration_seconds`.

### 1.3 Visibility rule

Every field has a fixed visibility — decided here, before the viewer page exists, so nobody
decides it per template later:

- **Shown on the public viewer page:** `title`, `note`, `recorded_at` (at
  `recorded_at_precision`) or `date_label`, `people`, `place`, `duration_seconds`, group
  titles (text only, ADR 0007).
- **Owner-only** (admin UI and app, never rendered on `/m/`, `/g/`, `/s/`): `source`,
  `owner_note`, `original_filename`, `uploaded_by`, `also_uploaded_by`, `note_by`, `tags`, `poster`, `print_batches`, technical fields.
- New fields default to **owner-only** unless this table says otherwise.

### 1.4 `link_state` object

```json
{ "state": "active", "changed_at": "2026-12-12T15:40:03+01:00" }
```

or

```json
{ "state": "removed", "changed_at": "2031-02-01T10:00:00+01:00",
  "notice_text": "This memory was removed by the family." }
```

- `state` ∈ `active` | `removed` (v1 has exactly these two — ADR 0007; a gated state is
  addable later as v1.x without changing slugs or pages). **A reader that finds a `state` it
  doesn't know treats it as `removed`**: fail closed, no bytes (§4).
- At ingest the state is `active` and `changed_at` equals `ingested_at`.
- **Every admin state change writes the sidecar first, then the DB row.** After `qmember
  reindex` or a restore from the plain-file leg, removed memories stay removed. This field
  exists because the earlier design kept link state only in the "rebuildable" DB, so the one
  admin action the privacy story depends on did not survive the recovery path the
  architecture bragged about.

### 1.5 Worked examples

A memory later in its life: a web copy was made (the original is HEVC), it is in a group, and
it was printed.

```json
{
  "schema": "qmember/memory/v1",
  "id": "01M9NB4PXRV8N2QK4R7T1W9XAB",
  "slug": "20261212-7Q2M9XHP4RT0M",
  "sha256": "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07",
  "original_file": "media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB/original.mp4",
  "original_filename": "VID_20261212_150412.mp4",
  "kind": "video",
  "content_type": "video/mp4",
  "probed_container": "mp4/hevc/aac",
  "size_bytes": 6913442816,
  "duration_seconds": 1187.4,
  "title": "Grandpa tells the 1963 winter story",
  "note": "Recorded in the garden after Sunday lunch.",
  "recorded_at": "2026-12-12T15:04:12+01:00",
  "recorded_at_precision": "exact",
  "people": ["Grandpa", "Grandma"],
  "place": "Grandma's garden",
  "owner_note": "Ask about the second half of the story.",
  "ingested_at": "2026-12-12T15:40:03+01:00",
  "uploaded_by": "owner",
  "groups": ["01M9NPQTFTC9D1E5F7G3H8J2K4"],
  "link_state": { "state": "active", "changed_at": "2026-12-12T15:40:03+01:00" },
  "derivative": { "status": "done",
                  "file": "derived/01M9NB4PXRV8N2QK4R7T1W9XAB/web.mp4",
                  "ffmpeg_version": "6.1.1", "attempts": 1 },
  "print_batches": ["2027-01-batch-01"]
}
```

The slug is ADR 0003's test vector. Its date `20261212` is `recorded_at`'s calendar date in
its own offset (+01:00), and its check character `M` is the Luhn-mod-32 value of the 20
date+random symbols. The directory `media/2026/12/` is the ULID's month (14:40:03 UTC on
2026-12-12, i.e. `ingested_at`). Here it happens to equal the recording month; the next
example shows it doesn't have to. ULIDs use the same Crockford base32 alphabet (no `I`, `L`,
`O`, `U`).

What the M1 ingest writes (no transcoding, no groups, never printed), for a digitised
cassette whose month is known:

```json
{
  "schema": "qmember/memory/v1",
  "id": "01M9QATDR5B4C6D8E2F1G3H5J7",
  "slug": "19870600-4K8D2W5NB3XG4",
  "sha256": "a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f",
  "original_file": "media/2026/12/01M9QATDR5B4C6D8E2F1G3H5J7/original.m4a",
  "original_filename": "Kassette 1987 Seite A.m4a",
  "kind": "audio",
  "content_type": "audio/mp4",
  "probed_container": "mp4/none/aac",
  "size_bytes": 28710512,
  "duration_seconds": 1794.2,
  "title": "Cassette 1987, side A",
  "recorded_at": "1987-06-01T00:00:00+02:00",
  "recorded_at_precision": "month",
  "ingested_at": "2026-12-13T10:12:55+01:00",
  "uploaded_by": "owner",
  "groups": [],
  "link_state": { "state": "active", "changed_at": "2026-12-13T10:12:55+01:00" }
}
```

`month` precision gives the slug date `19870600` (ADR 0003 vector, check character `4`). The
memory lives under `media/2026/12/`, where it was ingested, not under 1987.

## 2. `group.json` — `qmember/group/v1`

At `groups/<ULID>/group.json`. The format was frozen with the rest. Groups arrive in M1b as
albums (ADR 0023 §5), with the two v1.x fields at the end of the table; group pages and
printing stay in M2.

| Field | Type | Req | Meaning |
|---|---|---|---|
| `schema` | string | ✔ | `"qmember/group/v1"` |
| `id` | string | ✔ | ULID; equals the directory name. |
| `slug` | string | ✔ | The group's own printed slug: same format, uniqueness and minting rules as a memory's. Its date is that of the earliest member at minting time, or today for an empty group (ADR 0003). Frozen once `sealed_at` is set. |
| `title` | string | ✔ | Plain text |
| `created_at` | string | ✔ | ISO-8601 with offset |
| `link_state` | object | ✔ | Same object and same sidecar-first rule as memories (§1.4) |
| `description` | string | – | Public text shown on the group page, e.g. what the album page is about. |
| `order` | array of string | – | Memory ULIDs in display order — a printed page tells a story in sequence. **A display hint only:** membership truth stays in each memory's `groups` array; members missing from `order` are appended by `recorded_at` (memories with `null` last); ULIDs in `order` that are not members are ignored. |
| `shelf` | boolean | – | *v1.x, ADR 0025.* `true`: the group stands for a real album on somebody's shelf. Absent means `false`. |
| `source_id` | string | – | *v1.x, ADR 0025.* ULID of the shared album a shelf album was made from. |
| `sealed_at` | string | – | **Not used** (ADR 0025: a printed album stays open). Was: set when the group's code is first printed (ADR 0014). From then on, membership changes require a confirmation naming where the code is glued (OPEN-QUESTIONS #21). |
| `print_batches` | array of string | – | As for memories |
| `owner` | string | – | *v1.x, added for M1b (ADR 0023 §5).* Handle of the member who created the group (an album) and may rename, share and edit it. Absent means the archive's owner, `"owner"`. |
| `shared_with` | array of string | – | *v1.x, added for M1b.* Handles of the members the group is shared with, sorted. Absent means `[]`. Who sees what is an app concern (api.md §3.9); the viewer page `/g/<slug>` stays a capability URL like every slug link. |

Membership lives in each memory's `groups` array (one direction, no duplication). The group
page re-evaluates each member's own `link_state` at render time and **omits** removed members
rather than listing them (ADR 0007 containment rule).

## 3. `label.json` — `qmember/label/v1` (the print ledger)

At `labels/<ULID>/label.json`, one per **physical label** (ADR 0014). Written when the owner
confirms a sheet was printed; updated when the label is glued, damaged or voided. This is the
durable answer to "which URLs exist on paper, and where?" — `qmember check-printed` walks
these files. Each print run's sheet is kept, exactly as printed, in
`labels/batches/<batch>/sheet.html` with its SVGs. Labels arrive in M2.

| Field | Type | Req | Meaning |
|---|---|---|---|
| `schema` | string | ✔ | `"qmember/label/v1"` |
| `id` | string | ✔ | ULID; equals the directory name. |
| `encoded` | string | ✔ | The **exact** string in the QR code, byte for byte, e.g. `"HTTPS://EXAMPLE.INVALID/M/20261212-7Q2M9XHP4RT0M"`. |
| `host` | string | ✔ | The host part of `encoded`, e.g. `"EXAMPLE.INVALID"` — every host ever printed must stay resolvable (ADR 0020 §2). |
| `target` | object | ✔ | `{"scope": "memory"\|"group", "slug": "…", "id": "<ULID>"}` |
| `manifest` | array of string | – | For group labels: member slugs at print time. Lets the admin UI show "added since this was printed". |
| `print_batch` | string | ✔ | The print run. |
| `printed_at` | string | ✔ | ISO-8601 with offset |
| `qr` | object | ✔ | `{"version": 4, "ec": "Q", "module_mm": 0.5}` — enough to reprint identically from `labels/batches/<batch>/sheet.html`. (A 15-character host such as `EXAMPLE.INVALID` needs version 4 with the 22-character slug, ADR 0003.) |
| `status` | string | ✔ | `"printed"` \| `"glued"` \| `"damaged"` \| `"void"`. |
| `placement` | object | – | `{"album": "Family album 2026", "page": "14", "glued_at": "…"}` — owner-only. Enables "remove everything in a lost album" and the album back-page index. |
| `caption` | string | – | The human text printed next to the code. |
| `shelf_id` | string | – | *v1.x, ADR 0025.* ULID of the shelf album this label is meant for. |

### 3.1 `print.json` — `qmember/print/v1` (ADR 0025)

At `labels/batches/<batch>/print.json`, one per print run; `<batch>` is a ULID. Next to it
`sheet.html`, exactly what was sent to the printer. Written after its labels.

| Field | Type | Req | Meaning |
|---|---|---|---|
| `schema` | string | ✔ | `"qmember/print/v1"` |
| `id` | string | ✔ | ULID; equals the directory name. |
| `printed_at` | string | ✔ | ISO-8601 with offset |
| `printed_by` | string | ✔ | The member's handle. |
| `note` | string | – | What the labels are for, in the person's words. |
| `shelf_id` | string | – | ULID of the shelf album for the items that name none themselves. |
| `format` | string | ✔ | A format of api.md §3.14. |
| `look` | object | ✔ | The look of api.md §3.14, as used. |
| `base` | string | ✔ | The viewer address in the codes. |
| `items` | array | ✔ | `[{"label_id", "target": {"scope", "id", "slug"}, "title", "line", "shelf_id"}]`; the last three are optional. |

### 3.2 `person.json` — `qmember/person/v1` (ADR 0027)

At `people/<ULID>/person.json`, one per person whose face somebody has named. It holds what a
person decided, never what a model computed, so it outlives every model.

| Field | Type | Req | Meaning |
|---|---|---|---|
| `schema` | string | ✔ | `"qmember/person/v1"` |
| `id` | string | ✔ | ULID; equals the directory name. |
| `name` | string | ✔ | As written; also in `people` of the memories concerned. |
| `created_at` | string | ✔ | ISO-8601 with offset |
| `faces` | array | ✔ | `[{"memory_id", "box": [x, y, width, height], "by", "at"}]`: where in which picture, in parts (0 to 1) of the picture as shown; which member said so, and when. |

Share links (`/S/`, ADR 0020) are **not** in the ledger and not in any sidecar: they are
disposable by design and live in SQLite only.

## 4. Versioning rule

- The schema strings stay `qmember/memory/v1`, `qmember/group/v1` and `qmember/label/v1` for
  every additive change (v1.x). v1 readers ignore unknown fields, so additive changes need no
  migration.
- **Additive** means a new optional field, a new column appended to `INDEX.csv` (§7), or a
  new value of an enum. Readers handle enum values they don't know safely: an unknown
  `link_state.state` counts as `removed` (fail closed); an unknown `recorded_at_precision` is
  rendered at year precision; an unknown `kind` is offered as a download only. (Reader
  rule, clarified 2026-12-13 without changing the format: a sidecar whose `kind` is `video`
  or `audio` but whose `content_type` is not on the §1.2 whitelist for that kind is treated
  as unreadable, so its link resolves as broken, never as playable. The same holds for
  `image` and `document` from v1.x on: their `content_type` must be on §1.2's table.)
- Anything else is breaking: removing or renaming a field, or changing a field's type,
  meaning or path base. A breaking change mints `qmember/memory/v2`. Servers that write v2
  must keep **reading** v1 forever, and `qmember reindex` must accept a tree containing both.
  There is no in-place sidecar rewrite ritual — coexistence is the design.
- **v1.x additions so far** (2026-12-13, M1b, ADR 0023): `also_uploaded_by` in
  `memory.json`; `owner` and `shared_with` in `group.json`. `uploaded_by` names a member's
  handle, the meaning it was reserved for. (2026-12-21, ADR 0024): the `kind` values `image`
  and `document`, with their rows in §1.2. (2026-12-24, ADR 0025): `note_by`, `tags` and
  `poster` in `memory.json`; `shelf` and `source_id` in `group.json`; `shelf_id` in
  `label.json`; the new file `print.json`. (2026-12-26, ADR 0027): `title_origin` in
  `memory.json`; the new file `person.json`.

## 5. What is deliberately NOT in the sidecar

- Auth material (device tokens, pairing codes, session state, password hashes), job/queue
  state, access counters, share links (ADR 0020 §5). Those live in SQLite and are classified
  in ADR 0005 as re-creatable-by-human or discardable — never system-of-record, never on the
  plain-file leg.
- **Backup stamps** (`backed_up_at`, ADR 0013): they change on every nightly run, and keeping
  them in sidecars would rewrite every sidecar every night. They live in SQLite. Losing them
  only hides the app's local-delete affordance until the next successful backup re-stamps
  them, which is the safe direction.

## 6. The data-root layout

The data root is the unit of portability (ADR 0022 §1): copy it, and the archive moves. Its
location is given by the `--data` argument (`./dev-data` in development, `/srv/qmember` on a
Linux host, a bind mount on a NAS). Nothing inside it knows where it is.

```
<data root>/
├── ARCHIVE-README.txt          human guide: layout, field tables, how to play files,
│                               slug lookup, recovery (02-containers §2.2)              by M3
├── INDEX.csv                   one row per memory (§7)                                  M1
├── INDEX.html                  the same rows as one static page                         M2
├── config/
│   ├── config.toml             server config; no paths, no secrets                      M1
│   └── host/ …                 production host files (02-containers §2.2)               M3
├── media/<YYYY>/<MM>/<ULID>/
│   ├── original.<ext>          the master, byte for byte, write-once (ADR 0005/0006)    M1
│   └── memory.json             the sidecar, written last (§1)                           M1
├── derived/<ULID>/             web.mp4 or web.m4a, poster.jpg, thumb.jpg; regenerable but
│                               backed up (ADR 0005, 0006)                               M2
├── groups/<ULID>/group.json    group sidecars (§2), as albums                           M1b
├── people/<ULID>/person.json   named faces (§3.2, ADR 0027)                             M2
├── labels/<ULID>/label.json    print ledger, one per physical label (§3)                M2
├── labels/batches/<batch>/     sheet.html + the SVGs exactly as printed (ADR 0014)      M2
├── app-updates/<runtimeVersion>/<updateId>/
│                               signed OTA bundles (ADR 0021)                            M2
├── db/qmember.db               SQLite index (+ -wal, -shm), rebuildable from the files
│                               above by `qmember reindex` (ADR 0005)                    M1
└── var/
    ├── incoming/               tus uploads in progress (ADR 0008)                       M1
    ├── snapshots/              latest.db, pre-<version>.db (ADR 0011, 0012)             M3
    ├── releases/               binaries, APK, qmember-src.tar.gz (ADR 0011)             M3
    ├── caddy/                  TLS certificate material (ADR 0009)                      M3
    ├── rituals/                timestamps of manual rituals (ADR 0017)                  M3
    └── log/                    logs, if written to files                                later
```

The right-hand column says from which milestone the entry exists; the formats of all of them
are fixed by this document or the ADR named.

**Rules**

1. **Relative paths only.** Every path stored in the data root (sidecars, label ledger,
   `INDEX.csv`, the SQLite index, config) is relative to it, as defined at the top of this
   document. The only places that may hold a host path are `var/incoming/` (tusd's file store
   writes its own storage path into its `<id>.info` files) and `var/log/`. Both are
   transient: excluded from backups and `export`, and from the CI check for absolute paths
   (ADR 0022 §1).
2. **One filesystem.** Finalise moves the upload from `var/incoming/` into `media/` with
   `rename(2)`, which is atomic only within one filesystem (ADR 0005, ADR 0022 §2). The whole
   data root is therefore one filesystem; `var/incoming/` is never a separate mount.
3. **No secrets.** Secrets live outside the data root: `/etc/qmember/secrets.env` on Linux, a
   container secret on a NAS, `./dev-secrets.env` in development (02-containers §2.2,
   ADR 0022 §3). `config/config.toml` contains no secret and no path. In particular it has no
   `data_dir` key, because the data root is the `--data` argument.
4. **Directories are keyed by ULID, never by slug.** A memory's directory is
   `media/<YYYY>/<MM>/<ULID>/`, where `<YYYY>/<MM>` is the UTC year and month of the ULID's
   timestamp (its ingest month). It never depends on `recorded_at`, so correcting a date or
   re-minting a slug never moves a file, and an unknown date needs no special directory.
   ULIDs are written in uppercase.
5. **Atomic rewrites.** Every JSON or CSV file the server rewrites is written as `<name>.tmp`
   in the same directory, fsync'd, renamed over `<name>`, and the directory is fsync'd.
   Readers, `reindex` and `verify` ignore `*.tmp` files.
6. **A memory directory without `memory.json` is an interrupted ingest**, not a memory. It is
   never served, and `verify` reports it.
7. **Unknown files are ignored** by readers (forward compatibility); `verify` lists them.
   Only `original.<ext>` and `memory.json` (and `memory.json.tmp` during a rewrite) belong in
   a memory directory. Derivatives go to `derived/`.

## 7. `INDEX.csv`

The human-readable lookup at the data root, on every backup leg: a person holding a printed
code finds the file with a spreadsheet or Ctrl-F, without any Qmember software (ADR 0020 §3,
`docs/ops/RESURRECTION.md`).

- RFC 4180 CSV: comma-separated, fields quoted with `"` when they contain a comma, a quote or
  a line break, CRLF line endings, UTF-8 without BOM, one header row.
- One row per memory, **removed memories included**, sorted by `slug` (so by date).
- Columns, in this order: `slug`, `recorded_at`, `recorded_at_precision`, `title`, `kind`,
  `link_state`, `original_file`, `sha256`, `id`. The values are the sidecar's. `link_state`
  is the state string; `recorded_at` is empty when it is `null`.
- New columns are only ever appended at the end (e.g. `groups` in M2); existing columns never
  move.
- `INDEX.csv` is derived from the sidecars and never read back as truth. It is rewritten
  atomically (§6 rule 5) after every ingest, after every link-state change, and at server
  start.

```
slug,recorded_at,recorded_at_precision,title,kind,link_state,original_file,sha256,id
19870600-4K8D2W5NB3XG4,1987-06-01T00:00:00+02:00,month,"Cassette 1987, side A",audio,active,media/2026/12/01M9QATDR5B4C6D8E2F1G3H5J7/original.m4a,a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f,01M9QATDR5B4C6D8E2F1G3H5J7
20261212-7Q2M9XHP4RT0M,2026-12-12T15:04:12+01:00,exact,Grandpa tells the 1963 winter story,video,active,media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB/original.mp4,26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07,01M9NB4PXRV8N2QK4R7T1W9XAB
```
