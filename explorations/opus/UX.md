# Qmember: mobile UI and user interaction

Labels:

- **[DOC]**: what the repo says
- **[ME]**: my design proposal

Divergences from the existing plan are marked **⟂ DIVERGENCE** and collected in §9. The
clickable prototype is `explorations/out/ui/index.html`, a single file that opens in any
browser. Screen names below match the prototype exactly.

---

## 1. Who is interacting, and where

The architecture fixes three surfaces, and the UX must respect where each one runs:

| Surface | Who | Where it runs | What it can do |
|---|---|---|---|
| **Owner app** (Android) | Owner, maybe a second uploader later (OQ #12) | Tailnet only; device token (`ADR 0007:76-79`, `ADR 0009`) | Capture, upload, edit metadata/collections, view QR, share link. **Can't remove memories or change link state** (`ADR 0007:77-78`) |
| **Admin web** (`/admin`) | Owner on a laptop or phone browser | Tailnet only; session cookie | Everything the app does, plus **print label sheets**, **remove/restore**, **bulk actions by collection or print batch** (`02-containers.md` §2.6, `ADR 0014:22`) |
| **Viewer pages** (`/m/`, `/g/`) | Anyone holding the paper, for decades | Public, GET-only, no JS required, no account (`ADR 0007`, `03-key-flows.md §(c)`) | Watch or listen, read context, download the original |

The viewer is "the actor the whole system exists for" (`01-context.md:41`), yet the documents
spend the least design effort on that actor. Their priorities are ranked as "instant playback
on any phone browser, including bad ones" (`01-context.md:201`). I add: **readable by an
80-year-old and by a 10-year-old, in the family's language.**

---

## 2. Entry types

**[DOC]** v1 accepts exactly one media file per memory, `kind ∈ {video, audio}`, from an
ffprobe whitelist (`sidecar-schema.md:27`, `ADR 0006 §3`). The brief says "and potentially
other media" (`BRIEF.md:6`).

**[ME]** The *kind* of media is the wrong axis for the owner. What matters is **how the memory
came to exist**, because that changes which questions the add flow asks. My proposed types:

| Entry type | Stored as | Why it's distinct in the UI | In v1? |
|---|---|---|---|
| **Video clip**: recorded now in the app, or picked from the phone | `kind: video` | Exact timestamp known; poster frame | Yes [DOC] |
| **Voice recording**: interview, story, song, a child's first words | `kind: audio` | The audio-first use case that justifies the whole build (`ADR 0001`). Offers **interview prompts** while recording (my addition, client-only) | Yes [DOC] |
| **Digitised tape or film**: VHS, cassette, Super-8 or MiniDV transfer | `kind: video` or `audio`, plus `source`, plus an **approximate date** | Probably *the* largest backlog for an album project (memories older than smartphones), and these have no exact date | **Yes, but it needs the approximate-date field** ⟂ |
| **Narrated photo**: one still image plus a voice narration ("Grandpa explains this picture") | `kind: audio` plus an optional **cover image** attachment | Gives an audio memory a face on the viewer page. Fits v1.x as an *additive* field, so no `v2` is needed | v1.x ⟂ |
| *Deliberately not an entry type:* photo galleries, text-only notes, PDFs | — | The album *is* the photo gallery. A text-only memory has no `sha256`/`original_file`, which the schema requires. Documents widen the type whitelist, which is attack surface (`ADR 0006 §3`). Text belongs in the `note` of a recorded memory | No |

Why narrated photo fits without a new `kind`:

- A new `kind` *value* may not be covered by the "ignore unknown fields" rule
  (`sidecar-schema.md:21`), so old readers could reject it.
- A `cover` attachment *field* is covered, so old readers ignore it.
- Its ingest needs a separate, narrow image gate. Accept JPEG/PNG only, re-encode server-side
  and strip EXIF (GPS!). The ffprobe AV whitelist stays untouched.

---

## 3. What is attached to an entry (metadata)

**[DOC]** The v1 sidecar holds:

- `title`, `note`, `recorded_at` (exact, required)
- `uploaded_by`, `groups`, `link_state`, `derivative`, `print_batches`
- technical fields (`sha256`, probe info and so on)

All of it is in `sidecar-schema.md §1`.

**[ME]** Below, existing fields are marked "[DOC]". All other fields are **additive v1.x**: v1
readers ignore them. Each field has a **visibility** decision, because whatever the viewer
page shows reaches every holder of the link, and `INDEX.csv` lands on the relative's disk
(`ADR 0011`).

| Field | Example | Visibility | Notes |
|---|---|---|---|
| `title` [DOC] | "Opa erzählt vom Winter 1963" | Public | Required. The app pre-fills "Voice recording · 17 Aug" so capture never blocks on typing |
| `note` [DOC] | "Recorded in the garden after Sunday lunch." | Public | The story. Plain text |
| `recorded_at` [DOC] | `2026-08-17T21:04:12+02:00` | Public (as text) | **Keep it required, but…** |
| `recorded_at_precision` ⟂ | `exact` · `day` · `month` · `year` · `decade` | — | …this tells readers how much of `recorded_at` to believe. "Christmas 1987" is stored as `1987-12-24T12:00+01:00` / `day`, and "early 80s" as `1982-07-01…` / `decade`. The viewer shows "Christmas 1987" or "around 1980–1985" using the optional `date_label` |
| `date_label` | "Christmas 1987" | Public | Optional human wording |
| `people` | `["Opa Heinz", "Lena (6)"]` | Public | Free-text strings, autocompleted from earlier entries. **No face recognition and no contacts integration**: names are family-chosen labels, not identities |
| `place` | "Garden, Kassel" | Public | Free text. **No GPS stored.** Client metadata is stripped, and coordinates of the grandparents' house don't belong on a public page |
| `source` | "Digitised from VHS 'Weihnachten 87' (2026, Mediamarkt service)" | Owner-only | Provenance. Important for digitised media |
| `owner_note` | "Ask Mama who is in the background" | Owner-only | Private working note. Never rendered publicly |
| `cover` | `{file: "cover.jpg"}` | Public | Narrated photo / audio poster (§2) |
| `transcript` | text | Public, optional | Later. It's the ultimate format-rot hedge (words outlive codecs) and makes the content accessible to people who can't hear the audio |
| `placements` ⟂ | `[{album:"Familienalbum 2026", page:"14", batch:"2026-11-b1", placed_at:"…"}]` | Owner-only | **Where the printed code physically is.** See §4 |
| `groups` [DOC] | ULIDs | (title shown as text) | Called **collections** in the UI |
| `link_state` [DOC] | active / removed + notice | — | Unchanged |
| `print_batches` [DOC] | IDs | Owner-only | Unchanged |
| `uploaded_by` [DOC] | "owner" | Owner-only | Unchanged |

`group.json` gains `description` (public), `order: [memory ULIDs]` and `sealed` (§4). Order
matters on a printed page, where the clips tell a story in sequence, and the schema has no
order field (STATE §2.7).

---

## 4. Links, QR codes, and the lifecycle of a printed code

### 4.1 Scope: per memory, per collection, or both?

**Both** [DOC: `BRIEF.md` "per memory (or per group/batch)", `ADR 0002:27-28`]. With a
**default**: **a code usually belongs to an album page, so the default printed thing is a
collection** (`android-app.md` §5.1: "one code per album page beats one per clip").

- **Per-memory code.** Use it for one clip next to one photo. It's the smallest scope. If it
  leaks, one memory leaks.
- **Collection code ("page code").** Use it for 2–8 clips that belong to one spread. One label
  instead of eight saves album space and reduces visual clutter. **Scope rule [DOC]:** the
  collection page lists its members, but a member page never links back up to the collection
  (`ADR 0007:50-55`).
  - **[ME]** To respect that rule *and* keep the experience good, the collection viewer page
    plays every member **inline**, so a viewer never needs to navigate "back".

Every memory and every collection gets its slug at creation (`03-key-flows.md:50-51`). The
slug is free and invisible until it's printed. The UI shows the QR and link everywhere so the
owner can preview and share before printing.

### 4.2 The lifecycle of a code (owner-facing states)

```
  Draft ──add to print sheet──▶ On print sheet ──print run──▶ Printed ──mark as glued──▶ Placed
    │                                                             │                        │
    └─────────── "Never print" (private) ◀───┐                    └───── removed (admin) ──┘
                                             any state ──▶ Removed (admin web only; slug never freed)
```

- **Draft.** Exists, works, can be shared as text. Nothing on paper yet. All editing is free.
- **On print sheet.** Queued for the next label sheet, which is printed from the admin web
  (`/admin/print`, `ADR 0014:22`).
- **Printed.** A print batch is recorded (`sidecar-schema.md:39`). The **pre-glue scan check**
  from `PRINT-CHECKLIST.md` (every run, step 3) appears as a step in the UI.
- **Placed** ⟂ **(new).** The owner records which album and which page. This is the most
  useful piece of metadata for the next 20 years:
  - *"Album 3 was lost in the move"* becomes **remove everything placed in Album 3**, which is
    a more natural leak-response unit than "print batch" (`ADR 0007:56-60`).
  - The **album back-page card** (PORTABILITY M9) is generated from it.
  - A successor can go from paper to data and from data to paper.
- **Removed.** Admin web only [DOC]. The viewer sees the dignified notice (`ADR 0007:39`).
  The app shows it read-only with "Restore from admin page".
- **Never print** [DOC: "never print this one; keep it tailnet-only", `ADR 0007:61-62`]. A
  flag that hides the item from the print sheet and warns before sharing.

### 4.3 Printed collections: seal, don't freeze ⟂

**[DOC]** A printed group code shares "every current and future member of that group"
(`PRINT-CHECKLIST.md:38-39`), and the only guard is a warning at print time.

**[ME]** That warning comes at the wrong moment. The dangerous action is *adding a memory
later*, months after printing. Freezing membership is too rigid: "we forgot the second clip"
is a legitimate edit, and the page is the right place for it. Instead:

- Once a collection's code is **Printed or Placed**, it's shown as **sealed** 🔒.
- Adding or removing members of a sealed collection requires a confirmation that names the
  physical location: *"This code is glued in Familienalbum 2026, page 14. Anyone holding that
  page will also see 'Lena's piano recital'. Add anyway?"*
- Each such change is appended to the collection's history (in the sidecar).

This is a UX guard, not a data-model freeze.

### 4.4 What is printed on a label

[DOC] QR (EC-Q, uppercase, ≥20 mm including the quiet zone), plus the hyphen-grouped fallback
code with checksum, plus a provenance line (`03-key-flows.md:97-107`).

**[ME]** Make the fallback a **full typeable URL**, `qmb.test/m/7K3Q-M2XW-…` (placeholder domain under the reserved `.test` TLD), and add the
title in small type ("Opa · Winter 1963"). Someone with a damaged code then knows what they're
missing and how to get it. Also see PORTABILITY M5 for the `/` page.

---

## 5. Organisation model

**[ME]** There are three independent axes. None of them is a folder hierarchy:

1. **Time** (recorded date, approximate allowed). The default library order is newest first,
   with month or year headers. This is what a human expects, and it matches the
   `media/YYYY/MM/` tree on disk (`backend-stack.md` §3).
2. **Collections** (the docs' *groups*). Small, ordered, often one per album page or event.
   A memory can be in several. **No nesting.** Nested collections would make capability scope
   ambiguous: does a parent code share its children?
3. **Physical placement** (album → page). It's recorded when a code is glued, and it drives
   the **Albums** screen: each album shows pages with the codes glued on them, and
   "unplaced" codes.

**People** and **place** are *filters*, not hierarchies. There are **no tags** (they would
overlap with people and collections) and no smart albums. At the volume assumed in OQ #15
("low hundreds"), the library is one scrollable list plus a text filter. The full-list sync
(ADR 0013) means filtering is local and instant. The admin web needs no server-side search
[DOC, OQ #15].

---

## 6. Owner flows (app)

Screens in **bold** are prototype screen names.

**F1: Record now (the 30-second path).**

1. **Library**, then the ＋ button, then **Add memory**, then *Record voice* or *Record video*.
2. **Record**: big timer, live level meter, pause. For voice there are optional "interview
   prompts" ("What was your first job?").
3. Stop, then **Details**. Every field is optional except a pre-filled title. You can save
   immediately and add details later.
4. The item appears in the library as **Queued**. The **Upload queue** shows:
   - "Waiting for Wi-Fi · 412 MB", with an *Upload now over mobile* button showing the size
     (`ADR 0016`)
   - "Waiting for home server (tunnel down)" as a calm grey state, **never** a red error
     (`android-app.md` §4.7)
5. After upload: *On server only — keep the phone copy*. After the next nightly backup:
   *Safe to delete from phone — in 2 backups* (`ADR 0013:38-43`). The delete button only
   appears in that second state.

**F2: Import existing files.** In **Add memory**, choose *From phone* (Photo Picker,
multi-select). That opens a batch **Details** sheet: shared date/people/collection plus
per-item titles. The browser upload page (`/admin/upload`) is the same flow for large
backlogs [DOC, `ADR 0008`].

**F3: Digitised tape.** In **Add memory**, choose *Digitised tape/film*. **Details** opens
with the **approximate date** control (Exact · Day · Month · Year · Decade) and a *Source*
field.

**F4: Make a page code.**

1. **Collections**, then *New collection* ("Familienalbum 2026 · S. 14").
2. Pick memories and drag to order.
3. **Collection** shows the code, then *Add to print sheet*.

Alternatively, multi-select in **Library** and choose *Make page code*.

**F5: Print and glue.**

1. **Print sheet** lists queued labels with a live label preview.
2. *Print from laptop* opens `/admin/print` on the admin web (printing stays in the browser,
   `ADR 0014:22`).
3. After printing, the checklist: *scanned with a second phone?* (`PRINT-CHECKLIST.md`
   every-run step 3).
4. **Mark as glued**: pick the album (autocomplete) and the page. The code is now **Placed**.

**F6: Something leaked / album lost.** This happens on the admin web only. **Admin: remove
link** has a reason/notice text field and bulk scopes: this memory, collection, print batch,
or **album** ⟂. The app shows the state but can't change it [DOC].

**F7: Share without paper.** *Share link* sends `text/plain`: title plus URL
(`android-app.md` §5.4). If the memory isn't printed yet, the app warns that the link is the
key.

**Settings.** Server reachability with "last contact 4 h ago" and a VPN hint
(`android-app.md` §4.7), last backup age, upload network default, app and server versions
(`ENGINEERING.md` §4), pairing.

---

## 7. Viewer flows (public pages, the 2046 relative)

Design rules on top of the security rules in `03-key-flows.md §(c)` and `ADR 0007`:

- **No JavaScript needed.** Native `<video>`/`<audio>`, server-rendered, external stylesheet
  only (CSP) [DOC]. The prototype uses JS only to fake navigation.
- **Large type** (≥18 px body), high contrast, one column, and the play button is the largest
  element. An 80-year-old with reading glasses should succeed on the first try.
- **One language, chosen by the owner** (the family's language; the research examples are
  German), not browser-negotiated, because the copy is part of the memory.
- **No branding, no app prompts, no cookies, no tracking, no OpenGraph tags** [DOC].

Pages:

- **Viewer: memory.** Title, date label, people and place line, the player (poster for video;
  cover or waveform for audio), the note, and *Download original (1.2 GB)*. A collection
  title appears as text only, never as a link [DOC]. Footer: *"This link is the key — share
  the album, not the link."* (`03-key-flows.md:149`).
- **Viewer: page code.** Collection title and description, then the members **in order**, each
  with an inline player and download link. Removed members are omitted [DOC].
- **Viewer: removed.** "This memory was removed by the family" plus the owner's `notice_text`.
  Calm, with no error styling [DOC, OQ #8].
- **Viewer: mistyped code.** The checksum failed or the slug is unknown: "This code looks
  mistyped. Compare it with the letters printed under the QR code", showing the code split
  into groups for comparison [DOC: friendly unknown page under `/m/` only, `ADR 0007:47-49`].
- **Viewer: home** (`/`) ⟂. What this is, and how to type a code from a label (PORTABILITY M5).
  No form.

---

## 8. Prototype

`ui/index.html` is one self-contained file: no network, inline CSS and JS, mock data, and it
targets a 390 px viewport. A **Screens** button (top right) jumps to any screen. Two modes:

- **Owner app (tailnet).** Library · Add memory · Record · Details · Upload queue · Memory ·
  Collections · Collection · Print sheet · Mark as glued · Albums · Settings ·
  Admin: remove link (styled as the admin *web* page, to make the plane boundary visible).
- **Viewer (public).** Viewer: memory · Viewer: page code · Viewer: removed ·
  Viewer: mistyped code · Viewer: home.

The QR codes are decorative, deterministic patterns. They are not scannable, which is
intentional for a prototype.

---

## 9. Divergences from the existing docs (and why)

| # | Divergence | Docs say | Why I differ |
|---|---|---|---|
| D1 | **Approximate dates** (`recorded_at_precision`, `date_label`) | `recorded_at` exact ISO, required (`sidecar-schema.md:33`) | Digitised and old media have no exact date. Forcing one fabricates history in the system of record |
| D2 | **`people`, `place`, `source`, `owner_note` fields**, with explicit public/owner-only visibility | Only `title` and `note` (`sidecar-schema.md §1`) | These are how families actually find and explain memories. Visibility must be decided before the viewer page exists |
| D3 | **`placements` (album/page) and album-level bulk removal** | Print batch is the only physical link (`ADR 0007:56-60`) | Families lose *albums*, not print batches. Placement also generates the back-page index card and helps successors |
| D4 | **Sealed collections** (confirm before changing members of a printed collection) | Warning at print time only (`PRINT-CHECKLIST.md:38-39`) | The risky moment is the later edit, not the print |
| D5 | **Group `order` and `description`** | `group.json` has neither (`sidecar-schema.md §2`) | A printed page tells a story in sequence |
| D6 | **Narrated photo via an additive `cover` image** (narrow JPEG/PNG gate, EXIF stripped) | Video/audio only (`ADR 0006 §3`) | Gives audio memories a face. Fits v1.x without `v2` |
| D7 | **Collection pages play members inline** | Members are listed (`03-key-flows.md:157-158`) | Keeps the no-upward-link rule without stranding the viewer on a member page |
| D8 | **Full typeable fallback URL and a `/` help page** | Code plus bare-domain provenance line; `/` undefined (`ADR 0002:49-51`) | A bare domain leads to an undefined page |
| D9 | **A client-side text filter in the app library** | "Ship the admin UI without search" (OQ #15) | Free given full-list sync. The server stays search-free |
| D10 | **Interview prompts while recording** | — | Client-only, no server or schema cost. Prompts help the person being recorded tell a story |

Everything else follows the docs as written: capability links, no viewer accounts, the app
can't remove, server-side QR only, the browser upload page first, backup-gated phone deletion,
and no OpenGraph tags.
