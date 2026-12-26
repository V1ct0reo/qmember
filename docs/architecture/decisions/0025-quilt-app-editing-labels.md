# ADR 0025: The app's design, editing by the family, posters, shelf albums and labels

**Status:** accepted 2026-12-24. The owner chose the design after three rounds of clickable
mocks and answered the open questions the same day. The technical parts below the decisions
are the architect's.

## Context

Until now the app was a plain list with buttons (M1, M1b steps 1–3). The owner picked a design
("Quilt") and asked for all of it. Its behaviour goes beyond screens: writing on the back of a
memory, albums that stand for real ones on a shelf, a sheet of QR codes that fills up like a
shopping cart, codes for whole albums. Some of that was planned for M2, and some of it
contradicts older decisions.

## Decisions by the owner

1. **Codes are called "QR codes" in the app**, never "paper". The family's real albums are
   the ones "on the shelf".
2. **A printed album code shows the album as it is today**, pictures added later included.
   This decides OPEN-QUESTIONS #21 (ii) and replaces ADR 0014's "printed groups are sealed":
   no confirmation, no freeze. The ledger still records what was in the album when it was
   printed.
3. **Albums on the shelf are shared like shared albums:** either you share one with somebody
   or you don't.
4. **Everyone who can see a memory may write on its back:** title, story, date, people, tags.
   The story carries its writer's name. Removing a memory stays an admin-page action
   (ADR 0007).
5. **No tracking of what is glued in where.** A note, and optionally an album on the shelf,
   can be added when a sheet is printed.

## Decisions on the technical side

### Editing (api.md §3.12)

`PATCH /api/v1/memories/{id}`. A corrected date re-mints the slug until the first print
(ADR 0003). "Summer 1987" and "Around 1975" are a `date_label` on top of an existing precision
(`month` and `year`), so no new enum value reaches the slug or older readers. The sidecar gains
`note_by` and `tags`.

Search, type-ahead, similar memories and the year overview need no endpoint: the app has the
whole list (ADR 0013).

### Posters (api.md §3.13, §4.9)

The admin plane makes two JPEGs per photo and video with ffmpeg, `poster.jpg` (at most 1600 px)
and `thumb.jpg` (at most 640 px), without any metadata, so no GPS position leaves with them
(OPEN-QUESTIONS #29 stays open for the originals). It happens after finalise and in a sweep at
start, so older memories get theirs. A file ffmpeg can't read (many HEIC photos) has none, and
the app shows a plain tile.

### Albums on the shelf are groups

A group with `shelf: true` stands for a real album. Ownership, sharing, membership and the
visibility rule (ADR 0023 §4, §5) are those of every album. An older app shows it as one more
album.

### Labels: one renderer, on the server (amends ADR 0014)

- ADR 0014 stands: one encoder, on the server; the app never makes a code. **The server also
  draws the whole label** as one SVG in millimetres, its text turned into outlines. The app
  shows that SVG as the preview, and the sheet that goes to the printer contains the same one.
  Preview, print and archive can't differ, and the archived sheet needs no font in 2046.
- **Styles are allowed, limits are not negotiable:** quiet zone of 4 modules in the label's
  colour; error correction Q, or H with an icon; dots at least 0.92 of a module; the alignment
  mark is always solid; the code at least 17 mm and a module at least 0.4 mm; contrast at least
  4.5:1 with the ink darker. A label that breaks a limit is shown with the problem and can't be
  printed. The golden test decodes every combination of dots, corners and icon.
- **Printing from the phone**, through Android's print dialog, next to the admin page ADR 0014
  planned. Every member may print codes of what they can see.
- **The ledger** (`labels/`) is written when the person says that it was printed: one
  `label.json` per label, one `print.json` and the exact `sheet.html` per run.
- **The print gate** (nothing is printed before it is in the offsite backup) stays the
  default: `print_gate = "backup"`. Backups arrive in M3, so until then a test server needs
  `print_gate = "off"` in its config. The app then says that such codes are for trying out,
  because the address in them isn't permanent.
- The full slug is printed as the fallback, date included, so `/c` needs no new rule.

### The app

React Native as before (ADR 0021). New dependencies, each in the allowlist:
`react-native-svg` (icons, waveforms, showing the server's labels),
`react-native-gesture-handler` (hold and drag, pinch) and `expo-font` (three fonts, all SIL OFL
1.1). No new permission. Android's print dialog is opened by the app's own native module:
`expo-print` doesn't say when somebody closes the dialog, and only a real print may be recorded.

> **Amendment 2026-12-26 (owner's request).** The Years page zooms from decades to years, seasons
> and months. The year sheet in Memories stays at decades: it is for jumping.
> Every step has the same layout: one row for each stretch, what is inside it on the same grid of
> patches, and a thin line with the longer time in it (a year over its seasons and months, a decade
> over its years). Closer than decades each year has a colour of its own instead of its decade's, on
> this page only. The newest row comes first, here and in the year sheet, as everywhere in the app.
> No counts of memories, here and elsewhere: how high a patch is filled is hint enough. The marks
> under the patches are hints too: short years (’98), and only a few days of a month.
> Among the seasons New Year parts a winter, so that January and February lie under their own year.

Picking pictures stays with Android's Photo Picker, now for several at once. The design's own
grid of the phone's pictures would need a media permission the ceiling forbids.

## Consequences

- `/g/{slug}` is served from now on.
- `sidecar-schema.md`: v1.x additions only. Database migration 0004 (caches and the sheet).
- New Go dependency `golang.org/x/image` (font outlines), from the Go project like
  `x/crypto`. Two static font files are embedded.
- `qmember check-printed`, share links and the admin print page remain M2.
