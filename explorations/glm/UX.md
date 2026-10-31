# Qmember — Research exploration: the user-facing client, on mobile

**Scope:** design the owner/uploader client (mobile-first) and the viewer page a QR scan
opens; define entry types, attached metadata, the link/QR model and its lifecycle, and the
organization model. Where I diverge from the existing docs I say so explicitly, with reasons.

Grounding convention: **(docs)** = the current plan, cited; **(owner)** = decided in feedback
(unavailable — `docs/FEEDBACK.json:1-3` is empty); **(proposal)** = my design, including a
clickable prototype at `explorations/out/ui/index.html`.

---

## 1. What the docs already fix about UX (docs)

The plan constrains UX less than it constrains ops, but several load-bearing constraints exist:

- **Build order: browser upload page first, native app second** — both buildable forever;
  the app is an ergonomic upgrade, not a dependency (`docs/architecture/decisions/0008-…`,
  `docs/ROADMAP.md:139-146`).
- **Admin from laptop, capture from phone.** The key flows literally stage the
  group/QA/print flow on an owner laptop (`docs/architecture/03-key-flows.md §(b)`) and the
  phone only as an app or Tailscale-tunnelled browser (`docs/architecture/01-context.md §2`).
- **Viewer page is server-rendered, native `<video>`/`<audio>`, no JS framework, no
  OpenGraph/preview metadata** (an unfurl must yield a blank card), group shown as *text only,
  never a link to `/g/…`*, and the one line of copy "this link is the key — share the album,
  not the link" (`docs/architecture/03-key-flows.md:144-153`).
- **Capability scope never escalates upward** — one leaked memory link must not lead to the
  group; group pages omit removed members (`docs/architecture/decisions/0007-…`
  containment rule).
- **App holds no unique state;** full-list-replace sync (no tombstones); "safe to delete"
  gated on server-reported `backed_up_at`, never auto-delete
  (`docs/architecture/decisions/0003…0005`, `0007`, `0013`).
- **QR is generated server-side by one encoder;** the app fetches, caches, never generates
  (`docs/architecture/decisions/0014-…`); share URLs as text, never QR images
  (`docs/architecture/decisions/0013-…`).
- **Scale assumption:** low hundreds of memories; no search in v1
  (`docs/OPEN-QUESTIONS.md:252-258`).
- **Sidecar metadata today (`qmember/memory/v1`):** `title` (required), `note` (optional),
  `recorded_at` (required, with UTC offset), `uploaded_by`, `groups[]`, `link_state`,
  `derivative`, `print_batches[]`, plus technical fields (sha256, probed container, size,
  duration) — `docs/architecture/sidecar-schema.md:19-40`.

## 2. My UX stance (proposal, one paragraph)

Qmember's owner UX is **the moment of capture**, and the viewer's UX is **the moment of
delight**; everything between (organization, metadata governance, print logistics) is
infrastructure and should be disposable in the UI. Concretely: the phone is the real owner
device *too* — not just playback for viewers — and the docs quietly assume otherwise. The
admin plane should be mobile-first (responsive web, thumb-reachable controls) because the
browser upload page is v1's only ingest path and "the garden interview" (the design's own
motivating scenario, `docs/research/android-app.md §4.4`) happens away from a laptop. My
grain: one screen per verb, plain concrete nouns over jargon, and a
deliberately boring visual language (high contrast, large tap targets, text-first) so the UI
is legible on a 2018 phone and by a tired relative eager to see the memory.

## 3. Entry types (proposal; v1 two, extension path stated)

| Type | v1? | Why | Format path |
|---|---|---|---|
| **Video memory** | ✅ | Brief's core: clips that don't fit on a page (`docs/BRIEF.md:4-7`) | ffprobe whitelist mp4/webm, per `docs/architecture/decisions/0006-…` |
| **Audio memory** | ✅ | "Audio is a first-class asset" — the whole reason for a build |
| **Photo / scanned document** | ❌ v1, ❌ re-scope later only if demand appears | The album *already holds* photos; Qmember exists for what *doesn't fit*. Adding images also re-opens the viewer-page/poster design. Keep boundary crisp. |
| **Text/note memory** (letter, recipe, memory card) | ❈ optional, additive | Cheap: a sidecar-only entry with no media is representable in the schema (original_file would need a variant) — but not worth polluting v1's ffprobe type whitelist. Show as "future" in the prototype? No — prototype hides it; state it here as a *noted extension*, not a screen |

My recommendation: **stop at two entry types in v1**, exactly as the sidecar `kind` field
already does (`docs/architecture/sidecar-schema.md:27-28`: `"video" | "audio"`). The type
picker in the prototype reflects that: Record video / Record audio / Upload existing.

## 4. Metadata attached to an entry (proposal)

Grouped by purpose; every field seeded from what a family member will actually feel the *lack* of
in 2046.

**Factual / archival (from docs):**
- `title` (required, plain text) — `sidecar-schema.md:31`
- `note` (free text; rendered on viewer page) — `:32`
- `recorded_at` with UTC offset (required) — `:33`
- `uploaded_by` (required, default `owner`) — `:35`
- technical: `sha256`, `probed_container`, `size_bytes`, `duration_seconds`, `derivative` — `:24-30,38`

**Structural (from docs):**
- `groups[]` (ALBUM SCOPES) — `:36`
- `link_state` (active/removed) — `:37`
- `print_batches[]` — `:39`

**My additions (all additive, safe under the schema's own v1.x rule — readers ignore unknown
fields, `docs/architecture/sidecar-schema.md:109`):**

Requested by the question's own hint list ("metadata, people, dates, places, notes, album/page
references"): currently **the reverse pointer is missing entirely** — the docs record which
print batch a QR was printed in (print batches), but **no field records *which physical album
and page* a memory is glued into**. That matters editorially ("was that Grandma's interview
on page 12?") and operationally ("which page carries the label a reprint needs?").

1. `album_ref: {"title": string, "page": number|null}` — where the QR is glued. One per
   memory, matched against the group (e.g. group = album chapter). Additive; no migration.
2. `people: string[]` — who appears in the memory (or is telling the story). Plain strings,
   like `uploaded_by`; no identity model (the volume of family-scale archives doesn't justify
   one; `docs/OPEN-QUESTIONS.md` #12 defers identity for uploaders, and viewers don't need accounts).
3. `place: string` — free text ("Oma's garden, Karlsruhe"). No geocoding; no map dependency
   to rot. (Divergence from "fancy": the family doesn't need a map, it needs a word.)
4. `date_display_precision: exact | month | year | period` + optional `display_note` —
   **fuzzy dates are the normal case when digitizing old tape or remembering.** `recorded_at`
   demands an ISO-8601 with offset (`docs/architecture/sidecar-schema.md:33`) — keep that as
   canonical, let the UI record "December 1987, roughly" as a *presentation* concern, not by faking
   midnight-UTC timestamps.
5. (small) `viewer_note` — a sentence shown *separately on the viewer page* — is deliberately
   **not** added; `note` already serves this (single field, one meaning, less UI).

## 5. The link / QR model and its lifecycle (docs + proposal)

(docs) already answers most of "per memory, per group, both?": **both** — `/m/<slug>` per memory
and `/g/<slug>` per group, each with its own 128-bit slug stored in its own sidecar
(`docs/architecture/sidecar-schema.md §1, §2`; `docs/architecture/03-key-flows.md §(b)`).
Printing a group code is an irreversible scope widening and carries an explicit
"shares all N memories" warning at print time (`docs/architecture/03-key-flows.md:90-95`,
`docs/architecture/decisions/0007-…` group consequence).

**Proposal — the funnel I'd implement, one printed code per physical artifact:**
Per-memory QR is the *default output*; a group QR is only minted when you consciously
want "one page of the album = N stories" (e.g., a chapter overview page). Print-batch
recording on every printed link (`print_batches[]`) is the docs' idea and a good one; my
adjustment is to surface it in the owner UI as a first-class **"printed" flag + batch chip**
per memory, so "what did I glue into albums?" is one filter away — that's the
**lifecycle**:

```
draft (uploading / queued; tailnet-only, no slug yet)
  → active, unprinted (owner-only reachable, slug minted)
  → active, printed (batch # recorded; scope frozen)
  → active, reprinted (later batch recorded incrementally; still resolvable)
  → removed (sidecar-first, "dignified notice" page; QR still resolves, bytes stop)
```

Unprinted → printed is the irreversible step the UI must treat with respect (per-run second
phone check before gluing, `docs/ops/PRINT-CHECKLIST.md:30-34`). Note: `removed` keeps
resolving to a notice page forever, by design (`docs/architecture/decisions/0007-…`).

## 6. Organization model (proposal)

Keep it **two-layer, no tags, no folders, no search** (docs already justify skipping search at
the "low hundreds" scale — `docs/OPEN-QUESTIONS.md #15`):

1. **Groups = album chapters (physical world mirrors digital world).** A group is named
   "Oma's autobiography — Kapitel 4" and *that's* the reason for its existence; a memory may
   belong to at most ~2-3 groups (the sidecar already allows many, `:36`, but the UI should
   push toward 1). This is the one organizing act the owner actually does with intent, and it
   directly corresponds to pages glued.
2. **The physical album is the primary index, the app is the finding aid.** In the UI this
   means: the Group detail shows a `page`-numbered list (my `album_ref.page`) so the digital
   drawer mirrors the album itself. Scrolling beats searching at this scale.

Everything else (year filters, kind filter, printed/unprinted filter, backup state) is
*filtering on the library list*, not structure — cheap chips, no taxonomy. I explicitly
**reject** tags, ratings, pinned/starred, and "smart collections": each one is a small tax
for a family of 3 admins, paid over 20 years.

## 7. Screens and flows (proposal; implemented in `ui/index.html`)

Design tokens: 390px-first, thumb-reach, large tap targets, high-contrast text, no tiny
labels-of-labels. Mock data embedded; everything navigable.

### Owner's device

1. **Library** (home) — sticky segmented filter chips (All / Video / Audio / Unprinted /
   In albums), grouped list by year, per-card: format icon, title, date, group, and the
   3-state status chip that matters to the *owner*: **Queued / On server / In 2 backups**
   (mirrors ADR 0013's `backed_up_at` gating — this wording is what the docs ask the app to
   show, `docs/architecture/decisions/0013-…`), plus a tiny progress bar for anything mid-upload.
2. **Entry detail** — the memory's facts stack: player preview (kind-appropriate frame),
   title, date display, place, people chips, note, album ref ("Album: Sommer 2026, page 14"),
   group; **the QR in place** with the copy-able URL (uppercased, hyphen-grouped per ADR 0002/0003)
   and split buttons **Copy link / Share** and **Open as visitor**; **Link state** —
   `removed` toggle with confirmation, `removed` shows the dignified notice live; **Print
   label** button + the scope warning if this is a group code. Also show
   *derivative status* quietly (per `docs/architecture/decisions/0006-…` failure path: a
   failed web copy surfaces "plays original" but never an error wall).
3. **Add entry** — segmented chooser: 🎥 Record video / 🎙 Record audio / 📷 Upload existing
   (mirrors ADR 0008/0013's capture paths; PWA capture is deliberately NOT in my design —
   it was rejected in `docs/architecture/decisions/…` rejection list, correctly). Below the
   chooser: the *recording controls*.
4. **Record** (inline continuation of Add) — big one-tap REC (kind-appropriate), storage
   note: "uploading starts when Wi‑Fi is back / tunnel is up — queued, never failed"
   (`docs/architecture/decisions/0016-…` unmetered default with per-item mobile override —
   the override is a footnote here).
5. **Metadata form (after capture)** — Title (required), Date picker (+"I don't remember
   exactly" → precision selector Year / Month / Period), Place, People (chips), Note,
   Album ref (title + page), Group picker (create inline). Field count is 6 because that's
   what will ever be re-read; **nothing else** (proposal, YAGNI).
6. **Groups** — group cards with member count, printed count (batch), and the QR.
   Group detail: member list (page-ordered), the **group QR** with the docs-mandated
   warning banner in the print flow — "printing this code shares all N memories" (`03 §(b)`);
   plus **Print batch** sheet preview + "scan before gluing" checklist step
   (`docs/ops/PRINT-CHECKLIST.md`).

### Viewer (what years from now, a relative's finger opens)

7. **Viewer page** — deliberately plain. Top: the memory's title, then the media
   front-and-center (native video/audio style placeholder), a *kind* indicator, the date,
   place and note. Below:
   **Download original** (archival copy, per docs' `/m/{slug}/original` route) and the
   group as **text, not a link** (scope must not widen upward), and the footer line the
   docs prescribe: *"this link is the key — share the album, not the link"*
   (`docs/architecture/03-key-flows.md:149-150`). No login, no accounts, no cookie banner —
   the real page needs no JS at all (the docs mandate server-rendered HTML + native
   elements); the prototype renders the same shape statically. The removed state is in the
   mock too: selecting memory "Pool jump, take 3" and opening it as visitor shows the
   notice page the docs' `removed` state prescribes.

The prototype navigation graph: Library ⇄ Detail ⇄ Group; Library → Add → Record → Form →
Detail; Detail → Preview-viewer; Groups → Group detail (QR + print warning). Bottom tab bar
holds Library / Groups / ➕ so the "+ add" verb is always one tap from a captured frame
(three taps to a save: capture → one title field → save).

## 8. Explicit divergences from the existing plan (proposal, with reasons)

| # | Divergence | Why |
|---|---|---|
| D1 | **Mobile-first admin web plane.** Docs stage group=&gt;QR=&gt;print flows on an owner *laptop* (`03 §(b)`) and the phone only as an app-or-Tailscale-browser | The garden scenario (the design's own motivating clip) happens on the phone; v1's only ingest path is the browser page; so the admin web plane must look right at 390px or the app becomes mandatory-by-accident, contradicting the browser-first hedge |
| D2 | **`album_ref`, `people`, `place`, fuzzy-date precision** as additive sidecar v1.x fields | The current sidecar records where a QR was printed (batch) but not **where it was glued** (album+page); people/place are the metadata a family will voluntarily type, and fuzzy dates are how memory actually works. All additive (schema's own rule lets v1.x fields through, `sidecar-schema.md §3`) |
| D3 | **Owner-facing "printed / unprinted" as a primary filter and status chip** | `print_batches[]` exists but is described as a leak-response unit (`docs/architecture/decisions/0007-…`); in practice its most useful knowledge is the owner's daily question "did I glue that yet?" — one flag makes the print economy legible |
| D4 | **Reject adding an entry-delete affordance from the app.** Docs say the app "can edit metadata/groups but cannot delete memories or change link state" (`docs/architecture/decisions/0007-…`) — I'd also keep the *link-state toggle* admin-plane-only, not in-app | Removal is the one irreversible-in-practice action; it should live where a big screen, a keyboard, and deliberate intent live. Keeping it out of the app shrinks the app's blast radius to zero |
| D5 | **Viewer page shows no "related from this album" strip.** Not in docs, and I explicitly reject it — *group navigation for viewers would escalate scope*, violating the containment rule `docs/architecture/decisions/0007-…` (capability must not widen upward). Listing it explicitly because it's a tempting design default | The group page gives relatives sharing when the owner chooses it; the memory page must stay a dead-end by design |
| D6 | **Text/note and photo entries stay out of v1** | Keeps the ffprobe type whitelist and viewer-page design honest; additive fields already leave the door open cheaply |

## 9. Prototype notes

- File: `explorations/out/ui/index.html`; one self-contained HTML, zero external requests,
  mock data embedded, works from `file://` or an `<iframe srcdoc>`.
- Phone width ~390px; bottom tab bar; hash-free navigation (pure JS screen stack).
- Fake QR codes are inline SVG patterns rendered from the slug string (deterministic
  pseudo-QR; the real one is server-generated per ADR 0014).
- The three status chips ("queued / on server / in 2 backups") and `removed` toggle exist
  because they are the exact copy the docs' delete-gate depends on
  (`docs/architecture/decisions/0013-…`).
