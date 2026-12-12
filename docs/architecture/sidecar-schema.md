# Qmember — Sidecar JSON schema `qmember/memory/v1` and `qmember/group/v1`

**Status:** proposed (revision pass 2026-08-18; revised 2026-10-31 after the review round:
approximate dates, people/place, owner-only fields with an explicit visibility rule, group
order/description/sealing, the `qmember/label/v1` print-ledger record, a valid example slug
with a specified checksum — all *before* the freeze, so none of it is a migration). This file **is** the freeze that
OPEN-QUESTIONS #12 asked for. It must exist and be complete **before the first line of
ingest code**; a copy of its field table lives in `ARCHIVE-README.txt`.

The sidecar is one of exactly two contracts a stranger could rewrite the server against (the
other is the URL scheme, ADRs 0002/0003). It is the one format that must be readable in 2046
with no running software, so: UTF-8 JSON, no compression, no comments needed to understand
it, self-describing keys, ISO-8601 timestamps with offsets.

---

## 1. `memory.json` — one per memory, next to the original

Lives at `media/YYYY/MM/<ULID>/memory.json`, written **after** the media file is durable
(ADR 0005 fsync ordering). Sidecar exists ⇒ media file is complete.

| Field | Type | Req | Meaning |
|---|---|---|---|
| `schema` | string | ✔ | Exactly `"qmember/memory/v1"`. Readers reject unknown majors; unknown *extra fields* are always ignored (that is how v1.x additions stay compatible). |
| `id` | string | ✔ | ULID; equals the directory name. |
| `slug` | string | ✔ | The printed capability slug, `YYYYMMDD-` + 12 random Crockford base32 characters + Luhn-mod-32 check char, e.g. `20261212-7Q2M9XHP4RT0M` (ADR 0003). Re-minted when the date is corrected, until first printed; frozen from then on. **The identity of every printed code for this memory, whatever host the QR names (ADR 0020). This field is why total DB loss cannot orphan a printed QR.** |
| `sha256` | string | ✔ | Hex SHA-256 of `original.<ext>`, computed client-side, verified at finalise. |
| `original_file` | string | ✔ | Relative filename of the master, e.g. `"original.mp4"`. Extension is **server-derived from ffprobe**, never from the client filename (content-type hardening, ADR 0006). |
| `original_filename` | string | – | The client's filename, kept as metadata only. Never used to derive extension or Content-Type. |
| `kind` | string | ✔ | `"video"` or `"audio"` (probed, whitelisted). |
| `probed_container` | string | ✔ | ffprobe container/codec summary, e.g. `"mp4/hevc/aac"`. Serving Content-Type derives from this. |
| `size_bytes` | number | ✔ | Size of the original. |
| `duration_seconds` | number | – | From ffprobe. |
| `title` | string | ✔ | Human title. Plain text; HTML is never interpreted. |
| `note` | string | – | Free-text context for the viewer page. Plain text. |
| `recorded_at` | string | ✔ | ISO-8601 **with UTC offset**, client-supplied. For approximate dates, the earliest plausible instant (e.g. `1987-12-01T00:00:00+01:00` for "Christmas 1987"). |
| `recorded_at_precision` | string | – | `"exact"` (default) \| `"day"` \| `"month"` \| `"year"` \| `"decade"`. Digitised tapes and remembered events rarely have exact timestamps; this keeps the archive from fabricating history. Viewer pages render the date at this precision. |
| `date_label` | string | – | Human wording shown instead of a computed date, e.g. `"Christmas 1987"`, `"summer at the lake, early 90s"`. Plain text. |
| `people` | array of string | – | Free-text names of who appears in or tells the memory. No identity model, no linking — just names a 2046 reader recognises. |
| `place` | string | – | Free-text place, e.g. `"Oma's garden, Karlsruhe"`. Never GPS; no geocoding dependency. |
| `source` | string | – | **Owner-only.** Provenance, e.g. `"VHS tape 'Weihnachten 87', digitised 2026 by …"`. |
| `owner_note` | string | – | **Owner-only.** Private context never shown to viewers. |
| `ingested_at` | string | ✔ | ISO-8601, server clock. |
| `uploaded_by` | string | ✔ | Uploader identity, e.g. `"owner"`; reserved now because a second uploader is plausible (OPEN-QUESTIONS #12) and fields are cheap now, migrations later. |
| `groups` | array of string | ✔ | Group ULIDs (may be empty). **Scope note:** membership is rendered on the memory page as the group *title in text only*, never a link to `/g/…` — capability scope must not escalate upward (ADR 0007). |
| `link_state` | object | ✔ | **The system of record for revocation** — see below. The DB row is a cache. |
| `derivative` | object | – | State of the web copy: `{"status": "none"\|"done"\|"failed", "file": "derived path", "ffmpeg_version": "…", "attempts": n}`. `ffmpeg_version` records what produced it (ADR 0010 drift tracking). `"failed"` after N retries is a served-from-original state, alerted via `/healthz`, never a silent queue entry. |
| `print_batches` | array of string | – | IDs of label-sheet print runs this memory's QR appeared in — recorded at print time so "gate everything on that stolen sheet" is a selectable set forever (ADR 0007). Cheap now, impossible to retrofit onto paper. The full record of each physical label (exact URL, host, placement) lives in the print ledger, §3. |

### Visibility rule

Every field has a fixed visibility — decided here, before the viewer page exists, so nobody
decides it per template later:

- **Shown on the public viewer page:** `title`, `note`, `recorded_at` (at
  `recorded_at_precision`) or `date_label`, `people`, `place`, `duration_seconds`, group
  titles (text only, ADR 0007).
- **Owner-only** (admin UI and app, never rendered on `/m/`, `/g/`, `/s/`): `source`,
  `owner_note`, `original_filename`, `uploaded_by`, `print_batches`, technical fields.
- New fields default to **owner-only** unless this table says otherwise.

### `link_state` object

```json
{ "state": "active", "changed_at": "2026-08-18T21:04:00+02:00" }
```

or

```json
{ "state": "removed", "changed_at": "2031-02-01T10:00:00+01:00",
  "notice_text": "This memory was removed by the family." }
```

- `state` ∈ `active` | `removed` (v1 has exactly these two — ADR 0007; a gated state is
  addable later as v1.x without changing slugs or pages).
- **Every admin state change writes the sidecar first, then the DB row.** After `qmember
  reindex` or a restore from the plain-file leg, removed memories stay removed. This field
  exists because the earlier design kept link state only in the "rebuildable" DB, so the one
  admin action the privacy story depends on did not survive the recovery path the
  architecture bragged about.

### Worked example

```json
{
  "schema": "qmember/memory/v1",
  "id": "01J5AXQ8ZCHDHYX5NRE9A4DJY8",
  "slug": "20260817-7Q2M9XHP4RT0Z",
  "sha256": "9f2c1a…64 hex chars…b7e0",
  "original_file": "original.mp4",
  "original_filename": "PXL_20260817_190412.mp4",
  "kind": "video",
  "probed_container": "mp4/hevc/aac",
  "size_bytes": 6913442816,
  "duration_seconds": 1187.4,
  "title": "Grandpa tells the 1963 winter story",
  "note": "Recorded in the garden after Sunday lunch.",
  "recorded_at": "2026-08-17T21:04:12+02:00",
  "recorded_at_precision": "exact",
  "people": ["Grandpa Heinz", "Lena"],
  "place": "Garden, Kassel",
  "owner_note": "Ask Lena for the second half of the story.",
  "ingested_at": "2026-08-17T21:40:03+02:00",
  "uploaded_by": "owner",
  "groups": ["01J5AXR2TJKPVA2E99H70ZAPGX"],
  "link_state": { "state": "active", "changed_at": "2026-08-17T21:40:03+02:00" },
  "derivative": { "status": "done", "file": "derived/01J5AXQ8ZC…/web.mp4",
                   "ffmpeg_version": "6.1.1", "attempts": 1 },
  "print_batches": ["2026-09-batch-01"]
}
```

The slug is valid: its date matches `recorded_at`, and its check character `Z` is the
Luhn-mod-32 value of the 20 date+random symbols (ADR 0003). ULIDs use the same Crockford
base32 alphabet (no `I`, `L`, `O`, `U`).

## 2. `group.json` — `qmember/group/v1`

At `groups/<ULID>/group.json`.

| Field | Type | Req | Meaning |
|---|---|---|---|
| `schema` | string | ✔ | `"qmember/group/v1"` |
| `id` | string | ✔ | ULID |
| `slug` | string | ✔ | The group's own printed slug |
| `title` | string | ✔ | Plain text |
| `created_at` | string | ✔ | ISO-8601 |
| `link_state` | object | ✔ | Same object and same sidecar-first rule as memories |
| `description` | string | – | Public text shown on the group page, e.g. what the album page is about. |
| `order` | array of string | – | Memory ULIDs in display order — a printed page tells a story in sequence. **A display hint only:** membership truth stays in each memory's `groups` array; members missing from `order` are appended by `recorded_at`; ULIDs in `order` that are not members are ignored. |
| `sealed_at` | string | – | Set when the group's code is first printed (ADR 0014). From then on, membership changes require a confirmation naming where the code is glued (OPEN-QUESTIONS #21). |
| `print_batches` | array | – | As above |

Membership lives in each memory's `groups` array (one direction, no duplication). The group
page re-evaluates each member's own `link_state` at render time and **omits** removed members
rather than listing them (ADR 0007 containment rule).

## 3. `label.json` — `qmember/label/v1` (the print ledger)

At `labels/<ULID>/label.json`, one per **physical label** (ADR 0014). Written when the owner
confirms a sheet was printed; updated when the label is glued, damaged or voided. This is the
durable answer to "which URLs exist on paper, and where?" — `qmember check-printed` walks
these files.

| Field | Type | Req | Meaning |
|---|---|---|---|
| `schema` | string | ✔ | `"qmember/label/v1"` |
| `id` | string | ✔ | ULID; equals the directory name. |
| `encoded` | string | ✔ | The **exact** string in the QR code, byte for byte, e.g. `"HTTPS://QMB.DE/M/20260817-7Q2M9XHP4RT0Z"`. |
| `host` | string | ✔ | The host part of `encoded` — every host ever printed must stay resolvable (ADR 0020 §2). |
| `target` | object | ✔ | `{"scope": "memory"\|"group", "slug": "…", "id": "<ULID>"}` |
| `manifest` | array of string | – | For group labels: member slugs at print time. Lets the admin UI show "added since this was printed". |
| `print_batch` | string | ✔ | The print run. |
| `printed_at` | string | ✔ | ISO-8601. |
| `qr` | object | ✔ | `{"version": 4, "ec": "Q", "module_mm": 0.5}` — enough to reprint identically from `labels/batches/<batch>/sheet.html`. |
| `status` | string | ✔ | `"printed"` \| `"glued"` \| `"damaged"` \| `"void"`. |
| `placement` | object | – | `{"album": "Family album 2026", "page": "14", "glued_at": "…"}` — owner-only. Enables "remove everything in a lost album" and the album back-page index. |
| `caption` | string | – | The human text printed next to the code. |

Share links (`/S/`, ADR 0020) are **not** in the ledger and not in any sidecar: they are
disposable by design and live in SQLite only.

## 4. Versioning rule

- `v1` readers ignore unknown fields (additive changes are v1.x and need no migration).
- A breaking change mints `qmember/memory/v2`; v2-writing servers must keep **reading** v1
  forever, and `qmember reindex` must accept a tree containing both. There is no in-place
  sidecar rewrite ritual — coexistence is the design.

## 5. What is deliberately NOT in the sidecar

Auth material (device tokens, session state, password hashes), job/queue state, access
counters, share links (ADR 0020 §5). Those live in SQLite and are classified in ADR 0005 as re-creatable-by-human or
discardable — never system-of-record, never on the plain-file leg.
