# Qmember — Mobile UX Design

**Scope.** The owner's phone (capture, organize, print) and the viewer's phone (a QR code in a
2026 album, opened in 2046). One self-contained prototype implements the design:
`explorations/out/ui/index.html` (390 px, inline CSS/JS, no external resources).

**The design premise.** Qmember has two users with almost nothing in common:

| | Owner | Viewer |
|---|---|---|
| Frequency | Monthly, in batches | Once, possibly decades later |
| Context | At a desk or on the sofa, with time | Standing in front of an album, curious, maybe anxious |
| Tolerance for UI | High — will learn it | **Zero** — no account, no app, no tutorial, no second chance |
| What success looks like | A printed sheet, correctly glued | The memory plays in under three seconds |

Almost every UX mistake in a project like this comes from optimizing for the first row. The
viewer's ten seconds are the product. The owner's screens exist to make those ten seconds
possible and to avoid irreversible mistakes on paper.

**The physical interface is the album page, not the phone.** The phone is a lens and a printing
press. Every design decision below is tested against one question: *does this make the paper
more likely to work in 2046?*

---

## 1. Principles

1. **One screen, one job.** The owner is never asked to configure something while capturing; the
   viewer is never asked to choose anything before playing.
2. **The irreversible step gets the most friction.** Printing is the only action that creates
   an uneditable artifact. It gets a preview, a scope statement, a backup check, and a
   confirmation — in that order. Everything else is one tap.
3. **The label is the product.** It is designed as a typographic object first (slug readable at
   arm's length) and a QR carrier second.
4. **No vocabulary the viewer doesn't have.** No "capability URL", "slug", "group", "manifest".
   The viewer sees a title, a date, people, a play button.
5. **Slow, old, and offline are the default assumptions.** Server-rendered viewer page, native
   media controls, no JS required, no webfonts, no layout that collapses without CSS grid.
6. **Status is never color-only.** Every badge has a word; every state has a sentence.
7. **The archive outlives the UI.** Metadata written today is read by someone who never saw this
   app. Field labels in the admin are the field names in the sidecar (translated to human
   language, not hidden behind jargon).

---

## 2. Object model

The documents have **memories** and **groups** (`sidecar-schema.md:14-105`). Groups do double
duty as "a set of memories" and "the thing a QR points at". That conflates organization with
print scope, and it is why a printed group code silently widens forever
(`PRINT-CHECKLIST.md:38-39`).

Proposed model — seven objects, three of them new:

```
Album ──1:n── Page ──n:m── Memory ──n:m── Collection
                              │
                              ├──1:n── Label ──n:1── PrintBatch
                              ├──n:m── Person
                              └──n:1── Place
```

| Object | What it is | Why it exists | Docs equivalent |
|---|---|---|---|
| **Memory** | One media file + one `memory.json`. Immutable bytes, mutable metadata. | The atomic thing. | memory (`sidecar-schema.md`) |
| **Page** | One physical album page or spread: a title, an order, a set of memories, a set of labels. | The unit the owner actually prints and glues. | *(implicit in "group")* |
| **Album** | An ordered set of pages — one physical album, or one box of loose items. | Navigation, and an optional album-level index code. | *(missing)* |
| **Collection** | A saved selection ("Christmas", "Oma Helga", "Gardasee"). Can span albums. | Reuse without duplicating placement; the only "group" the viewer ever needs. | group |
| **Label** | One printed physical object: target, payload, batch, status, position. | Paper is the irreversible artifact; a batch is too coarse to manage it. | `print_batches[]` only |
| **Person** | A named person, referenced by memories. | The facet people actually search by, and the context most likely to be lost. | *(missing)* |
| **Place** | Optional named place. | Same, for "where was this?". | *(missing)* |
| **PrintBatch** | One print run: date, sheet, label IDs, printer/stock. | Bulk revocation and reprint provenance. | `print_batches[]` |

**Mapping rule.** A memory's placement is **one Page** (where the paper is) plus **many
Collections** (what it is about). No folders, no nesting. The page is the physical truth; the
collection is a view.

**URL mapping.** `/m/<slug>` for a memory, `/g/<slug>` for anything with a manifest (page,
collection, album index). The path shape stays frozen as ADR 0002 requires
(`0002:45-48`); only the *target kind* is new.

**Why a Page and not just a group (M).** The owner prints a sheet for "page 12 of Oma's album",
not for "the set of memories tagged Christmas". A page has a physical location, a fixed
membership at print time, and a label that lives on it. Collections are for finding; pages are
for printing. Conflating them is what makes the current model widen.

---

## 3. Entry types and metadata

### 3.1 Types

| Type | Description | Status |
|---|---|---|
| **Video** | The primary case: a clip that cannot be pasted into an album. Native `<video>`, range requests, poster frame, download original. | Baseline (`BRIEF.md:5-12`) |
| **Audio** | First-class, and the reason the project exists: interviews, voices, ambient recordings. Waveform (decorative), native `<audio>`, transcript if present. | Baseline (`BRIEF.md:30-32`) |
| **Image** | A scan or photo of something that is *not* already on the page: a letter, a recipe card, a document, a second photo that could not be glued. Native `<img>`, no transcode, same sidecar. | **Extension** — cheap, high value, but it needs an image probe in the ingest gate and a decision on max dimensions |

Deliberately **not** a type: a text-only note. It would break the "sidecar exists ⇒ media is
complete" invariant (`0005:38-43`) for marginal value; a photo of the handwritten note is
better anyway. If the owner wants typed stories, add them as a `note` field on an existing
memory, not as a media-less memory.

### 3.2 Metadata

Two layers: what the owner types (minimal, because it will not get typed if it is tedious) and
what the server derives (never typed).

| Field | Req | Layer | Why it earns its place |
|---|---|---|---|
| `title` | ✔ | owner | The only handle a viewer and a successor have. |
| `recorded_at` (+ UTC offset) | ✔ | owner | Chronology is the spine of a family archive. |
| `kind` | ✔ | auto | `video` / `audio` / `image`, from the probe, never the filename. |
| `people[]` | strong | owner | The facet people search by; the context that decays fastest. One tap per person. |
| `place` | – | owner | "Where was this?" is the second question after "who?". |
| `note` | – | owner | One or two sentences. This is what makes a 2046 reader care. |
| `transcript` | – | owner/auto | For audio: accessibility, search, and a text hedge if the codec dies. Plain text only. |
| `page_id` | – | owner | Physical placement; enables "print this page". |
| `collections[]` | – | owner | Reuse across albums. |
| `sensitivity` | ✔ (default `normal`) | owner | `normal` / `private` / `tailnet-only`. `tailnet-only` can never be printed; `private` gets a warning. The docs ask for this decision but have no field (`0007:61-62`; `PRINT-CHECKLIST.md:40-41`). |
| `sha256`, `size_bytes` | ✔ | auto | Integrity, dedupe, idempotency. |
| `duration_seconds`, `probed_container` | ✔ | auto | Serving and the type gate. |
| `uploaded_by`, `ingested_at`, `original_filename` | ✔ | auto | Provenance. |
| `derivative` | – | auto | Playback hedge and failure visibility. |
| `link_state` | ✔ | auto | Revocation, in the sidecar. |
| `labels[]` | – | auto | Which physical objects point here, with the exact payload. |
| `backup {offsite_at, verified_at}` | – | auto | The print gate and the app's delete gate read the same fact. |
| `schema` | ✔ | auto | v1, additive-only. |

**Design rule (M):** the owner types at most **five** things on the add screen (title, date,
people, page, note). Everything else is derived, defaulted, or added later from the detail
screen. An archive that asks for twelve fields per memory gets three.

**The metadata that matters most is the least technical.** A 2046 reader can recover a file
without a checksum; they cannot recover "who is this?" from `original.mp4`. This is why
`people`, `place`, `note`, and `transcript` are in the required-to-encourage set, and why the
sidecar (not the DB) holds them.

---

## 4. Links, QR codes, and the label

### 4.1 Scope: what a code points at

| Scope | Payload | Recommended use |
|---|---|---|
| **Page** | `/G/<slug>` with a frozen manifest of that page's memories | **Primary.** One code per physical page/spread, next to the photos it belongs to. |
| **Memory** | `/M/<slug>` | **Secondary.** A single long clip that deserves its own label, or a loose item in a box. |
| **Collection** | `/G/<slug>` with a frozen manifest | Occasional: "all of Gardasee 2004" on a title page. |
| **Album index** | `/G/<slug>` with a frozen manifest of all pages | Optional, on the inside cover: one code that opens the whole album. Never the *only* code. |

**Why page-first (M).** A page with six memories and six QR codes is ugly, error-prone, and
forces the viewer to guess which code matches which photo. One code per page matches the
viewer's mental model ("this page") and halves the printing. A per-memory code is still
available for the cases where one clip *is* the page.

All four scopes use the same route and the same mechanism; only the manifest differs. This is a
simplification, not an expansion: `/g/` becomes "gallery of a frozen set", and the
"group widens forever" problem disappears.

### 4.2 Label anatomy

```
┌──────────────────────────────┐
│  █████████████████████████   │  QR: ≥ 28 mm incl. 4-module quiet zone
│  ██  ███  ██  ████  ██  ██   │      EC-Q, uppercase payload
│  ██  ███  ██  ████  ██  ██   │
│  █████████████████████████   │
│                              │
│  7K3Q-M2XW-9PL4-T6VB-8N0D-   │  Slug: the hero. Mono, ≥ 3.5 mm cap height,
│  ZRHJ-5F2                    │      hyphen-grouped, checksum char last
│                              │
│  qmbr.example                │  Domain: small, secondary, one line
│  ┌────────────────────────┐  │
│  │  (errata strip, 6 mm)  │  │  Blank by design: a sticker or handwriting
│  └────────────────────────┘  │  can say "now at <new-domain>" later
│  Qmember · 2026 · L-26-0142  │  Provenance + label ID, 2 mm
└──────────────────────────────┘
   ~40 × 55 mm · 6–8 per A4 sheet · pigment/laser only
```

Why each element:

- **QR ≥ 28 mm** (the checklist's floor is 20 mm incl. quiet zone,
  `PRINT-CHECKLIST.md:11`). The extra margin is cheap and directly buys scan reliability under
  album lighting.
- **Slug at reading size**, not the URL. It is the only human path if the domain dies, and it is
  what a phone support call needs ("read me the code under the square").
- **Domain small and separate.** It is an address, not an identity (see `PORTABILITY.md` §4/G2).
- **Errata strip.** Turns a dead domain into a typable address. It cannot rescue the QR; it
  rescues the human.
- **Label ID.** When one label is damaged in 2031, "L-26-0142" is how you find the right PDF in
  the archive without guessing.
- **Provenance line.** "Qmember · 2026" tells a stranger what the object is. The year is the
  print year, not the memory year.

**Print discipline** (from `PRINT-CHECKLIST.md:30-37`): 100 % scale, no "fit to page", pigment
or laser, never dye inkjet, scan the sheet with a second phone before gluing.

### 4.3 Label lifecycle

```
draft ──print──> printed ──glue──> glued
  │                 │                │
  │                 ├──damage───────> damaged ──reprint──> (new label, old kept)
  │                 └──mistake──────> void
  └──cancel─────────────────────────> void
```

| State | Meaning | Visible in admin |
|---|---|---|
| `printed` | Sheet exists; not yet glued | "Printed 14 Sep · not yet glued" |
| `glued` | Physically in the album | "Glued 14 Sep · page 2" |
| `damaged` | Torn, faded, wrong size | "Damaged — reprint from PDF" |
| `void` | Print error or superseded (e.g. frozen manifest replaced) | "Void — do not use" |

`reprint` never mutates a label; it creates a new label pointing at the **same archived PDF**
and marks the old one `damaged` or `void`. This preserves the audit trail: which physical object
is in which album.

**Why a label object (M).** The docs record a `print_batches[]` array on the link
(`sidecar-schema.md:39`; `0007:56-62`). A batch is the right unit for "a stolen sheet"; it is the
wrong unit for "this one label on page 12 is torn" or "which album did I put the 1998 code in?".
Paper is managed one object at a time.

### 4.4 Frozen membership (the most important behavioral rule)

When a label is printed, the server writes the target's `member_ids[]` (and a `manifest_hash`)
into the label and the group sidecar. The viewer page renders **exactly that set** — while still
evaluating each member's link state live, so removed memories are omitted
(`0007:52-53`).

Consequences, stated in the UI:

- Printing a page code says: **"This code will always show the 6 memories on this page today."**
- Adding a memory later shows: **"1 memory was added after this label was printed. Print a new
  label to include it."**
- A new print creates a new manifest; the old label is untouched.

**Cost:** you cannot fix a forgotten memory by editing the page; you print again. That is the
correct trade for an object that cannot be edited. The alternative — a code whose meaning grows
for 20 years — is worse in every dimension, including privacy.

### 4.5 Print gate

A label can only be printed if every memory in its manifest is **in an offsite backup**
(`backup.offsite_at` set, not merely ingested). The docs already gate local-copy deletion on
`backed_up_at` (`ROADMAP.md:157`); the same fact should gate printing, for a stronger reason:
deleting a local copy is recoverable from the server, while a printed label pointing at a
memory that only exists on one disk is a promise with no backup.

UI: the print button is disabled with a specific sentence and a link to the offending memories
("2 memories are not yet in an offsite backup — they will be printable after tonight's
backup"). Never a generic "error".

### 4.6 Typed-code entry (`/c`)

The public plane gets one more GET route:

- `GET /c` — a single input, large type, "Enter the code under the square".
- `GET /c?code=<CODE>` — auto-resolve; accepts case-insensitive, hyphens optional.

It normalises exactly like `/m/` and `/g/`, is rate-limited like a slug miss, and returns the
same friendly unknown-code page. It is linked from every viewer page footer ("Camera won't open
it? Enter the code") and printed in the album's inside-cover card.

This route is the bridge that makes the errata strip meaningful, and it is the only new public
surface in this design. It stays GET-only, so the "no POST on the public plane" invariant is
untouched (`01-context.md:126-132`).

---

## 5. Organization model

```
Albums
  └── Omas Album 1962–1998
        ├── p.1  Hochzeit, Mai 1962      [label L-26-0140 · glued]
        ├── p.2  Der Garten, 1998        [label L-26-0141 · printed]
        └── p.3  Weihnachten 1998        [no label yet · 2 memories not backed up]
  └── Gardasee 2004
        └── ...
Collections
  ├── Oma Helga (12)
  ├── Weihnachten (7)
  └── Stimmen (9, audio only)
```

- **Album → Page → Memory** is the physical hierarchy. A memory lives on at most one page.
- **Collections** are saved selections (by person, place, year, tag, or hand-picked). A memory
  can be in many.
- **People** and **Places** are facets, auto-created from the memory form, with a merge action
  ("Helga" and "Oma Helga" are the same person).
- **No folders.** One canonical placement, many views. This avoids the classic "which folder is
  it in?" problem and matches the sidecar's one-directional membership
  (`sidecar-schema.md:103-105`).
- **Search** covers title, note, transcript, person, place, and year. The docs defer search
  (`OPEN-QUESTIONS.md:252-258`); with low hundreds of memories, a client-side filter over the
  full list is enough, and the prototype demonstrates it.

---

## 6. Owner flows

### 6.1 Add a memory (target: 60 seconds)

1. **Add** tab → big choice: *Record* / *Choose file*. (Browser upload page first; the app is an
   ergonomic upgrade — `0008`, `0013`.)
2. While it uploads: title (pre-filled with date + place if known), date, people (chips with
   recent people first), page (optional, "Omas Album · p.4"), note (optional).
3. Save. The memory appears at the top of the library with a **"Waiting for backup"** badge.
4. It becomes printable after the next verified offsite backup. The badge changes to "Backed up
   12 Oct" without any action.

The screen never blocks on metadata: an untitled memory is allowed and shows as "Untitled ·
17 Aug 2026", because a lost capture is worse than an untidy library.

### 6.2 Make a page and print (target: 10 minutes for a batch)

1. **Albums** → album → **New page** (or open an existing one).
2. Add memories from the library (search / recent / "not on a page yet").
3. **Print labels for this page** → preview sheet.
4. Preview shows: the labels, the frozen manifest as a list of titles, the scope sentence
   ("this code will always show these 6 memories"), warnings (sensitivity, unbacked, already
   printed), batch ID, and the archived-PDF note.
5. **Print** → browser print dialog at 100 % → glue → **Mark as glued**.
6. The album page now shows the label chip and its status.

### 6.3 Reprint one damaged label (target: 2 minutes)

**Labels** → filter *Glued* → search by label ID or target title → **Reprint** → the archived PDF
opens with the same payload and manifest → print → mark the old one *Damaged*, the new one
*Printed*. No data changes, no new slug.

### 6.4 Revoke a lost album (target: one confirmation)

**Album** → **Revoke all labels in this album** → pick scope (labels / memories / both) → type
the album name to confirm → every affected memory's `link_state` becomes `removed` (sidecar
first, DB second — `0005:27-29`). The viewer sees the dignified notice, not a 404. The admin
keeps the labels as a record of what was in the wild.

### 6.5 Find by person

**Library** → tap a person chip → all memories with that person, across albums, newest first.
This is the flow that makes the archive feel alive rather than like a file dump, and it is the
one the current docs do not model.

---

## 7. Viewer flows

### 7.1 Scan a page code → play

1. Camera → browser → `GET /G/<slug>` → server-rendered HTML, no JS.
2. Header: page title ("Omas Album · Seite 2"), date, "4 memories · chosen 14 Sep 2026".
3. Four rows, each with a poster/waveform, title, duration, and one tap target.
4. Tap → `GET /M/<slug>` → native player, poster, title, date, people, note, download.
5. Footer: "This link is the key — share the album, not the link." + "Camera won't open it?
   Enter the code."

No autoplay with sound (browsers block it; and a family video starting unexpectedly in a quiet
room is a bad experience). A large play control on a poster frame is the correct default.

### 7.2 Scan a memory code → play

Straight to the memory page. Same layout, no list.

### 7.3 Removed

A calm page: "This memory was removed by the family." No title, no thumbnail, no explanation of
who or why (`0007:39-41`). A single link back to `qmember` home is optional and should not
imply a browseable archive.

### 7.4 Camera fails / domain changed

Viewer footer → `/c` → type the code under the square (case-insensitive, hyphens optional) →
same memory. This is the path the errata strip points at.

### 7.5 Bad network / old phone

The page is HTML + one external stylesheet + native media; no framework, no hydration. Poster
is a single image; media is a range request. If the video cannot play, the download link is
always present and always the original (`03-key-flows.md:144-156`).

---

## 8. Key screens

| # | Screen | Purpose | Primary action | Must be visible above the fold (390 px) |
|---|---|---|---|---|
| 1 | **Library** | Find a memory; see what needs attention | Open a memory | Search, filter chips, first 3 cards, backup/print badges |
| 2 | **Memory detail** | Play, edit metadata, get the link/QR | Play; Copy link | Poster/player, title, date, people, state badges |
| 3 | **QR & label panel** | Inspect the exact payload; download/print | Copy link / Download label | QR, slug, domain, "this never changes" note |
| 4 | **Add** | Capture/upload with minimal friction | Save | Type choice, title, date, people, page |
| 5 | **Albums** | Physical structure | Open an album | Album cards with page/label counts |
| 6 | **Album detail** | Pages and their print state | New page / print | Page grid with label status dots |
| 7 | **Page detail** | What is on this page; what is printed | Print labels | Memory list, label chips, "added after printing" warning |
| 8 | **Print preview** | The irreversible step, informed | Print | Label preview, frozen manifest list, gate warnings |
| 9 | **Labels registry** | Manage physical objects | Open a label | Status filter, rows with ID/target/status |
| 10 | **Label detail** | Reprint, void, mark glued, open viewer | Reprint / Mark glued | QR, ID, target, status timeline |
| 11 | **Viewer: page** | What a page QR opens | Play a memory | Title, "N memories · chosen <date>", first rows |
| 12 | **Viewer: memory** | Play/download one memory | Play | Player, title, date, download |
| 13 | **Viewer: removed** | Dignified notice | — | The notice |
| 14 | **Typed code** | Recover when the camera/domain fails | Find | One input, one button, one sentence |

Screens 1–10 are the owner's app (bottom tabs: Library, Albums, Add, Labels). Screens 11–14 are
the public viewer, with no app chrome — they are what the QR opens, not part of the admin.

---

## 9. Interaction and layout

- **Viewport:** 390 × 844 reference; content max-width 430 px; 16 px side margins; 8 pt spacing
  scale.
- **Thumb zone:** primary actions in the lower third; the tab bar is 64 px + safe-area inset;
  the print confirmation is a bottom sheet, not a top dialog.
- **Tap targets:** ≥ 44 × 44 px; rows are 64–72 px; no icon-only destructive action.
- **Typography:** serif display (system serif stack) for titles and the viewer header; system
  sans for UI; monospace for slugs and payloads. No webfonts — a 2046 browser and a 2026
  offline phone both get the same page.
- **Color:** warm paper (#F4EFE6), ink (#1C1917), deep green accent (#2E5B4E), terracotta for
  warnings (#A6512F), brass for printed/archival badges. Dark mode via
  `prefers-color-scheme`. Contrast ≥ 4.5:1 for text.
- **Motion:** 150–200 ms ease; no parallax; respects `prefers-reduced-motion`.
- **Destructive actions:** confirm by typing the album name (revoke) or a two-step sheet
  (void). Print is *not* destructive but gets the strongest preview.
- **Empty states:** every list explains what it is for and offers the one action that fills it
  ("No labels yet — print a page to create one").
- **Errors:** specific and actionable ("2 memories are not backed up yet", not "Cannot print").
- **Offline:** the owner's app is tailnet-only and may be unreachable; uploads queue, the
  library mirror is readable, and the status row says "queued, will upload when the tunnel is
  back" (`0008`; `02-containers.md:105`).

---

## 10. Accessibility and the longevity of the UI itself

- **Viewer:** landmarks, one `<h1>`, native controls, captions/transcript where available,
  `lang` attribute, no keyboard traps (there is no JS), text zoom to 200 % without horizontal
  scroll, download always available.
- **Owner:** visible focus rings, labels tied to inputs, no color-only status, errors announced
  via `aria-live`, reduced motion.
- **Print:** the label is high-contrast by design; the human code is not decorative — it is the
  fallback for blind/low-vision helpers reading it aloud.
- **Longevity:** the viewer page uses no JS and no webfonts, and the CSS is plain enough to
  render in a 2046 browser. The admin may use modest JS, but the *data* is server-rendered and
  the forms work without it where possible.

---

## 11. Divergences from the documents

Each is a deliberate change, with the reason and the cost. None is required to "fix" the
architecture; all are cheap now and awkward later.

| # | Docs say | I propose | Why | Cost |
|---|---|---|---|---|
| D1 | Print batches recorded on the link (`sidecar-schema.md:39`) | **Label as a first-class object** with lifecycle, ID, payload, PDF ref | Paper is managed one object at a time; batches are too coarse for reprint/void/placement | One sidecar array + one admin screen |
| D2 | Group pages reflect live membership; codes share "current and future" members (`PRINT-CHECKLIST.md:38-39`) | **Freeze the manifest at print**; evaluate link state live within it | The artifact's meaning must be as stable as its bytes; privacy | Reprint to include a new memory |
| D3 | Human-readable fallback is a secondary line (`0002:49-52`) | **Slug is the hero**; domain small; **errata strip**; `/c` route | Domain loss should degrade to typing, not to a dead end | Label redesign + ~40 lines |
| D4 | "Group" = set + print scope (`BRIEF.md:10-12`) | **Page** (physical print unit) + **Collection** (logical set) | The owner prints pages, not tags; prevents widening | New lightweight object |
| D5 | No album/page model (`sidecar-schema.md`) | **Album → Page** hierarchy | Matches how albums are actually made; enables page-level print and revocation | Admin screens |
| D6 | Nothing gates printing on backup (only deletion, `ROADMAP.md:157`) | **Print gate on verified offsite backup** | A label is a promise; do not promise bytes that exist once | One check + copy |
| D7 | No people/place/transcript/sensitivity fields (`sidecar-schema.md:19-39`) | Add them (optional except sensitivity) | The context decays faster than the bytes; people is the search facet | Additive v1.x fields |
| D8 | Video + audio only (`sidecar-schema.md:27`) | Optional **image** type | Letters, recipes, documents that cannot be glued | Image probe + max-size rule |
| D9 | Print warning is a count ("shares all N memories", `0007:53-55`) | Show the **list of titles** in the preview | Informed consent at the irreversible step; a count hides the one memory you forgot | Preview layout |
| D10 | Viewer page has no explicit autoplay policy | **Never autoplay with sound**; big play on a poster | Browser policy + social context (a funeral, a quiet room) | None |
| D11 | Group page shows only the group title (`0007:50-53`) | Show **"chosen on <date>"** and the frozen count | Makes the freeze legible; explains why a later memory is missing | One line |
| D12 | Admin is a web UI with `/healthz` (`02-containers.md:119-128`) | **Library is the home screen**, health is a secondary card | The owner's job is memories, not dashboards | Reordering |
| D13 | Search deferred (`OPEN-QUESTIONS.md:252-258`) | **Client-side filter** over title/people/place/year from day one | Low hundreds of items; the data is already in the sidecar | ~50 lines |
| D14 | Removed page copy needs owner sign-off (`0007:97-99`) | Keep it title-less and contact-less | Privacy: do not confirm what was there, do not invite contact | Copy decision |

The three that matter most are **D2** (freeze), **D3** (slug-first + `/c`), and **D6** (print
gate). D1/D4/D5 are the structural changes that make those three implementable without special
cases.

---

## 12. What the prototype is and is not

`explorations/out/ui/index.html` is a **single self-contained file**: inline CSS and JS,
embedded mock data, no CDN, no webfonts, no network images, no build step. It works opened
directly and inside an iframe `srcdoc` (no `localStorage`, no `history.pushState`, no `fetch`).

It demonstrates:

- the library with search and filters (video/audio/image, unbacked, unprinted);
- memory detail with player placeholder, metadata, QR/label panel, copy link, preview viewer;
- the add form (creates a memory with "waiting for backup");
- albums → pages, with print state and the "added after printing" warning;
- the print preview with the frozen manifest, the backup gate, and the label anatomy;
- the labels registry with lifecycle actions (printed → glued, void, reprint);
- the viewer page (page and memory), the removed page, and the typed-code recovery screen;
- the simulated backup transition that unlocks printing.

The QR symbols are **deterministic decorative renderings** (29×29 with real finder/timing/
alignment patterns), not scannable codes. The shipped build uses the one vendored encoder and
the golden decode-and-route test (`0014:26-29`). The prototype says so, once, on the print
screen — because pretending a fake code is scannable would be exactly the kind of dishonesty
this project is designed to avoid.

All navigation is in-memory; reloading resets the seed data. That is intentional: the prototype
is an argument about flows and layout, not a state-management demo.
