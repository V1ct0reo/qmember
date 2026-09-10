# ADR 0008: Resumable uploads via tus; SHA-256 as integrity + idempotency key; browser upload page ships first

**Status:** proposed

## Context

A multi-GB clip uploaded over mobile will fail mid-transfer; a non-resumable API means the
memory is never captured — the only failure mode that truly matters. The Android app is
simultaneously the least durable component in the project, so a no-app ingest path must exist
as a permanent hedge. tusd v2 is the actively maintained reference implementation and embeds
as a Go library; the *protocol* is the contract, so the pinned-but-dormant `tus-java-client`
on Android is replaceable in ~200 lines if it ever dies.

## Decision

- Embed **tus/tusd v2 as a library** in the qmember binary (shares auth + ingest pipeline);
  uploads land in `var/incoming/` (excluded from backup) until finalised.
- Client computes **SHA-256 while recording**; server verifies after assembly and rejects on
  mismatch — caught at the only moment the original exists in two places. The hash is the
  **idempotency key**: finalise returns `201` created / `200` existing as an explicit,
  documented contract.
- **Finalise also rejects anything ffprobe cannot identify as whitelisted audio/video**
  (ADR 0006 §3) — type authenticity beside hash integrity, at the moment nothing is lost yet.
  Stored extension and served Content-Type derive from the probe, never the client filename.
- Finalised ingest follows the fsync ordering of ADR 0005 before the sidecar is written.
- Finalise accepts client-supplied `recorded_at` with UTC offset; creation/health responses
  include free-space and max-size so the app warns before a 97%-failed upload.
- **Build order: the plain browser upload page (tailnet-only, `/admin/upload`) ships before
  the Android app.** It starts filling the archive immediately, handles the backlog import
  without Android FGS caps, and keeps the app forever replaceable.
- WebDAV ingest into a watched directory is a candidate later hedge, not v1 scope.

## Consequences

- The Android app is an ergonomic improvement on a working system, not a prerequisite.
- Required test: mid-PATCH disconnect resumes at the server-reported offset with matching
  final hash (MockWebServer on Android; httptest on the server).
- Retry-happy clients cannot create duplicate memories.
