# ADR 0006: Range-request serving (no HLS, ever); conditional transcode to H.264/AAC — budgeted, sandboxed, with a defined failure path

**Status:** proposed (revised 2026-08-18: hardware transcode budget made explicit; failure
state machine defined; ffmpeg treated as the attack surface it is; server-side type
whitelist added; persisted job queue deleted; derived/ backup exclusion reversed in ADR 0005)

## Context

Android phones commonly record HEVC (Samsung defaults, 4K/HDR auto-HEVC); browser HEVC
support is explicitly *partial*, so a naively served original plays for many viewers and
silently fails for others. HLS would put a packaging step and a JS player into the 20-year
playback path. App-recorded MP4s are never `+faststart` (MediaMuxer writes `moov` last).

The revision pass added what the original hand-waved: "1–2 workers, nice, timeout" on
"modest" hardware is unbudgeted — a 20-minute 4K HEVC clip (~7 GB) in software x264 on a
fanless box can take many hours and then be killed by the timeout, with no retry policy, no
give-up state, no alert, and no statement that playback falls back to the original. ffmpeg is
also the only component parsing attacker-influenced binary formats (the browser page accepts
arbitrary files; a compromised paired phone can upload anything), its demuxers follow
external references (HLS playlists, concat, http), and the client-influenced extension plus
"serve original inline if no derivative" added up to stored XSS on the archive's own origin.

## Decision

1. **Serving:** `http.ServeContent` — 206/ETag/seeking for free. Caddy streams unbuffered,
   never compresses media. **HLS is rejected permanently, not deferred.**
2. **Originals are sacred:** stored byte-for-byte forever, never transcoded in place, offered
   on `/m/{slug}/original` with `Content-Disposition: attachment`.
3. **Type is decided server-side, from ffprobe, against a whitelist** — mp4/m4a, webm, mp3,
   wav, flac, ogg, and nothing else. The stored extension and the served `Content-Type`
   derive from the **probed container**, never from the client filename (kept as sidecar
   metadata only). Anything ffprobe cannot identify as audio/video is **rejected at
   finalise** (part of ADR 0008's contract, beside the hash check — the upload is not yet a
   memory, so nothing is lost). Nothing is ever served inline with a client-chosen type: an
   uploaded `x.html`/`x.svg` must be impossible to turn into same-origin script on the domain
   printed paper points at. CSP backs this up (02 §2.3).
4. **Conditional web copy:** H.264+AAC in MP4 → lossless faststart remux only. Anything else
   (HEVC, AMR, Opus/Ogg, FLAC…) → `derived/<id>/web.mp4` (H.264/AAC `+faststart`) or `.m4a`
   AAC. App-recorded AAC `.m4a` → no derivative. Poster @10%, waveform for audio.
5. **H.264/AAC as the deliberate archival format hedge** — and therefore `derived/` is
   **backed up** (ADR 0005): for a non-H.264 original the web copy is the only copy in the
   hedged format; "regenerable" and "the 2046 decodability hedge" cannot both be true of the
   same file.
6. **Hardware budget is explicit:** the box must have QuickSync-class hardware (Intel
   N100/N305 or newer — OPEN-QUESTIONS #9 now states a CPU requirement, not just disk).
   VAAPI/QSV encodes the **derived copy only** (~20× realtime vs. throttled software x264;
   the original is untouched, so slightly worse encoder quality is the right trade).
   Collision with ADR 0010's CI-pinned-ffmpeg correctness argument, resolved: CI runners have
   no QuickSync, so **software x264 is the canonical CI-verified path**; the hardware path is
   an accelerator, manually verified against the goldens at each ffmpeg major (release
   checklist item).
7. **Failure is a state machine, not an absence:** N retries with backoff → `derivative:
   failed` recorded in the sidecar → **playback serves the original** (explicitly: a failed
   transcode degrades quality for some viewers, never availability) → `transcode_backlog` and
   `transcode_failures` in `/healthz`, alerted. A permanently backlogged queue is an alert,
   not an invisible state. Whole-archive `regenerate` wall-clock is measured at each drill —
   it is the honest restore-time bound for anything not covered by the backed-up derived
   tree.
8. **No persisted job queue.** The original SQLite job table duplicated a mechanism the
   design already requires: `qmember regenerate` must rebuild missing derivatives from a tree
   walk anyway, so "what is missing?" is answered by the filesystem. Ingest feeds an
   in-memory channel; a startup + periodic sweep runs the regenerate logic in
   missing-only mode; crash-safety is by construction (temp-file + rename for derivative
   output). Same 1–2 `nice`d workers; one table, one migration surface, and one recovery
   path removed.
9. **ffmpeg/ffprobe run sandboxed — "originals are sacred" becomes OS-enforced, not a code
   convention:** the transcode child runs in a hardened transient unit (`systemd-run`) with
   **`media/` read-only**, only `derived/` and `var/` writable, `NoNewPrivileges`,
   `PrivateTmp`, `PrivateDevices` (plus the render node for VAAPI), `ProtectHome`,
   `IPAddressDeny=any` (transcoding needs no network), `SystemCallFilter=@system-service`,
   `MemoryMax=`, `CPUQuota=`, wall-clock timeout. Invocation: `-nostdin`,
   `-protocol_whitelist file`, explicit input `-f`, never through a shell — a crafted
   container must be unable to read local files into an output or make outbound requests
   from inside the home network. An ffmpeg compromise can then corrupt a derivative
   (regenerable) but cannot touch an original, a sidecar, or the DB.

## Consequences

- Up to ~2× storage for transcoded items (OPEN-QUESTIONS #9); disk is the cheapest component.
- The 2046 playback path stays: browser + `<video>` + a plain MP4 file. No JS dependency.
- The ops correction from `selfhost-ops.md` §2.1 stands: containers do **not** affect range
  requests.
- Hardware requirement narrows the box choice (QuickSync-class); accepted — the alternative
  is days-long software transcode backlogs that also poison the restore-time story.
