# ADR 0024: Photos and documents as memories

**Status:** accepted 2026-12-21 for the direction, which is the owner's: memories may be
audio, video, photos or documents. This decides OPEN-QUESTIONS #22, against its written
recommendation (a). The whitelist and the serving rules below are *proposed*. They are
settled in `sidecar-schema.md` §1.2 and `api.md` §3.6 and §4.5–§4.7 by the branch that
builds them.

## Context

Schema v1 allowed `kind` = `video` | `audio`. OPEN-QUESTIONS #22 asked whether still images
should be accepted too, and recommended waiting: photos belong on the album page itself.

On 2026-12-21 the owner asked for audio, images, video **and other documents**. Family
testing (M1b, ADR 0023) showed why: a family archive holds more than clips. It holds a
scanned letter, a recipe card, a typed transcript of Grandpa's story, a PDF of the family
tree, and photos that aren't glued in anywhere.

Two things in the current design resist this:
- The type gate is ffprobe (ADR 0006 §3). ffprobe knows JPEG, PNG, WebP and GIF, but not
  PDFs or office files. Worse, a HEIC or AVIF photo is an ISO-BMFF file, and ffprobe 6
  reports it as `mov,mp4,…`: the gate would file a photo as an MP4 video.
- The viewer plane goes public later (M3). Nothing a browser could execute may ever be served
  inline from it: no SVG, no HTML, no "any file".

## Decision

### 1. Two new kinds

`kind` gains `image` and `document`. Both are additive v1.x values of an extensible enum
(sidecar-schema §4). Older readers already offer an unknown kind as a download only, and an
older app shows "unsupported type".

### 2. The type gate looks at the bytes first

At finalise, the server reads the start of the file **before** ffprobe runs. It never uses
the file name or a type the client declares.

| Signature | Result |
|---|---|
| `%PDF-` | `document`, `application/pdf`, `.pdf` |
| ZIP (`PK\x03\x04`) whose entries are an OpenDocument file (`mimetype` entry) or an Office Open XML file (`[Content_Types].xml` plus `word/`, `xl/` or `ppt/`) | `document`, the format's own type, `.odt` `.ods` `.odp` `.docx` `.xlsx` `.pptx` |
| Any other ZIP | rejected, `container_not_allowed` |
| ISO-BMFF `ftyp` with a HEIF brand (`heic`, `heix`, `heim`, `heis`, `mif1`, `msf1`) | `image`, `image/heic`, `.heic` |
| ISO-BMFF `ftyp` with an AVIF brand (`avif`, `avis`) | `image`, `image/avif`, `.avif` |
| JPEG, PNG, GIF, or a RIFF/WEBP file | handed to ffprobe, which must confirm it (§3) |
| At most 16 MiB of valid UTF-8 with no NUL and no control characters other than tab, line feed, carriage return and form feed | `document`, `text/plain; charset=utf-8`, `.txt` |
| Anything else | ffprobe, as before (audio and video) |

### 3. ffprobe confirms still images

ffprobe must report `jpeg_pipe`/`image2` with codec `mjpeg`, `png_pipe` with `png`,
`webp_pipe` with `webp`, or `gif` with `gif`. The result is `image` with `image/jpeg`,
`image/png`, `image/webp` or `image/gif`. Any other image format that ffprobe recognises
(BMP, TIFF, SVG, …) is rejected as `container_not_allowed`. Images and documents have no
`duration_seconds`, not even an animated GIF. `probed_container` is
`<format>/<codec or none>/none`, e.g. `jpeg/mjpeg/none` or `pdf/none/none`.

### 4. What is shown inline, and what is only a download

| Type | `/m/{slug}/media` | The memory page |
|---|---|---|
| `image/jpeg`, `image/png`, `image/webp`, `image/gif`, `image/avif` | inline | `<img>` |
| `image/heic` | 404, like any type that isn't playable | a note that many browsers can't show this format, and the download |
| `application/pdf` | inline | a link that opens the document in the browser's own viewer, and the download |
| `text/plain; charset=utf-8` | inline | the same link, and the download |
| OpenDocument and Office Open XML | 404 | the format's name and the download |

Downloads (`/original`) work as before: `Content-Disposition: attachment`, and
`application/octet-stream` for every type that isn't inline. The CSP stays as it is. It
already has `img-src 'self'`, and scripts are forbidden everywhere. No SVG, no HTML.

### 5. Features in `/health`

The server lists `images` and `documents` in `features` (api.md §2.5). The app offers
"Take a photo", "Choose a photo" and "Choose a document" only when they're present. An older
server would reject such files with `no_audio_or_video`.

### 6. The app

- "Take a photo" uses the phone's camera app (`ACTION_IMAGE_CAPTURE`), straight into
  `Pictures/Qmember`, like video does today.
- "Choose a photo" uses the Photo Picker with `image/*`.
- "Choose a document" uses the Storage Access Framework with PDF, text, OpenDocument and
  Office Open XML types.
- It needs no new permission and no new dependency. Photos are shown with React Native's
  `Image`. Documents open in the phone's browser from the viewer address, like a printed code
  would open them.

## Consequences

- **Location data in photos (known gap, OPEN-QUESTIONS #29).** The original is kept
  byte-exact, because the SHA-256 is its identity at finalise (ADR 0008). A photo's EXIF data
  can hold GPS coordinates, and the viewer serves the original.
  - Photos chosen through the picker should arrive without location data: Android redacts it
    for apps without `ACCESS_MEDIA_LOCATION`, which Qmember never asks for. This still has to
    be checked on a real phone.
  - Photos taken through Qmember's own "Take a photo" keep the location the camera app wrote,
    if its location setting is on.
  - This is acceptable on the LAN and NetBird. Before the viewer is public (M3), a derived
    web copy without location data must exist for images, like the web copy for video
    (ADR 0006 §4).
- HEIC photos are archived but not shown in browsers until a JPEG web copy exists (M2/M3,
  ADR 0006).
- Text, PDF and office files are archived as they are. Converting a `.docx` to PDF/A for
  longevity is the owner's choice before upload, not the server's job.
- Thumbnails stay in M1b step 4.
- `sidecar-schema.md` §1.2, `api.md` §2.5, §3.4, §3.6 and §4.5–§4.7 change. Existing sidecars
  are untouched.
