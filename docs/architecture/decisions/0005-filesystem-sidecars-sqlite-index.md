# ADR 0005: Filesystem + JSON sidecars are the system of record; SQLite is a rebuildable index

**Status:** proposed (revised 2026-08-18: durable-write ordering made explicit; link state
moved into sidecars; DB tables classified; `derived/` backup exclusion reversed)

## Context

A DB-only token store is exactly the fragility that orphans every printed QR after one bad
restore. Postgres adds a daemon and `pg_upgrade` events (the step that breaks during hardware
migrations). MinIO's open-source repo was archived 2026-04-25. Object storage makes the
archive *less* readable by a human. The successor actor (01-context §2) must be able to
recover the archive with a file manager.

The revision pass found two holes in the original version: link state (removed/notice) lived
only in the "rebuildable" DB — so a reindex or plain-leg restore silently resurrected every
removed memory — and the "sidecar exists ⇒ file complete" invariant was stated without the
fsync ordering that actually makes it true across a power cut.

## Decision

- All state under one root, `/srv/qmember/`, on a **btrfs raid1 subvolume** (ADR 0018).
- Every memory: `media/YYYY/MM/<ULID>/original.<ext>` + `memory.json` sidecar. The sidecar
  schema is frozen in **`docs/architecture/sidecar-schema.md`** (slug, SHA-256, title, dates,
  probed codec info, `uploaded_by`, group refs, **`link_state`**, derivative status, print
  batches). Groups get `group.json` sidecars. `ARCHIVE-README.txt` at the root explains the
  layout to a human in 2046.
- **Link state is system-of-record in the sidecar.** Every admin state change (active ⇄
  removed, notice text) writes the sidecar first, DB second. Reindex and every restore path
  preserve revocation. The DB's copy is a cache.
- Originals are immutable, write-once. **Ingest durability ordering is a requirement, not a
  convention:**

  ```
  write temp (var/incoming/) → fsync(temp) → rename(2) into media/…
  → fsync(parent dir) → write sidecar → fsync(sidecar) → fsync(dir)
  ```

  Only after the final fsync is "sidecar exists ⇒ file complete" true across a power cut;
  without it, a valid sidecar next to a truncated original would be snapshotted and
  replicated into every backup leg. Covered by a test (or at minimum a documented manual
  crash-check), and `qmember verify` reports "sidecar present, media zero-length or hash
  mismatch" as its own **loud** category — it is the signature of both this bug and of dying
  hardware.
- **SQLite** (`WAL`, `synchronous=FULL`, one writer) holds the index. Its tables are
  classified so a restore knows what it lost:
  - *Rebuilt from sidecars by `qmember reindex`* (tested in CI on every commit): memories,
    groups, slugs, link-state cache, derivative status.
  - *Re-creatable by a human*: admin credential, device tokens (re-pair), sessions.
  - *Discardable*: rate-limit state, access counters.
  There is no persisted job queue — missing derivatives are recomputed from a tree walk
  (ADR 0006).
- **`derived/` is backed up in the restic legs.** Reversal of the original decision: for a
  non-H.264 original (HEVC, AMR, Opus, FLAC), `derived/<id>/web.mp4` is the **only copy in
  the 2046-decodability hedge format** (ADR 0006 §4) — calling it "regenerable" while also
  calling it the archival format hedge cannot both hold. It is write-once, dedupes well, and
  OPEN-QUESTIONS #9 already bought the ~2× storage. It may be excluded from the plain-file
  leg only if space forces it. Restores therefore do **not** gate playback on a mass
  re-transcode; `qmember regenerate` remains the tool for gaps, and the drill measures its
  whole-archive wall-clock as the honest worst-case RTO.

## Consequences

- DB corruption is an inconvenience (re-index), not a disaster; total DB loss cannot orphan a
  printed code **or resurrect a removed one** — both facts live in the sidecar.
- Two copies of link metadata (sidecar + DB) must be kept coherent; the monthly `qmember
  verify` scrub cross-checks hashes, link states and dangling rows / orphan files by name.
- Backups grow by the derived tree (bounded by the ~2× budget) in exchange for restores that
  play correctly immediately — the trade the whole project exists to make.
