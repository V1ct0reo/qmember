# ADR 0004: Server in Go — one static binary, stdlib only, no frameworks

**Status:** proposed (owner sign-off requested: Go on server vs Kotlin everywhere — OPEN-QUESTIONS #13)

## Context

The server must be trivially runnable in 2046 by whoever holds the backup. Candidates:
Kotlin/JVM (one language with the Android app), Node/Python (ecosystem lockfile rot),
Go (static binary, Go 1 compatibility promise). The API surface is ~15 endpoints and ~10
DTOs, so cross-language duplication with the Android app is an afternoon, not a tax; a JVM on
the box is a second runtime to patch for 20 years.

## Decision

- **Go**, current stable toolchain, annual bump + rebuild.
- **stdlib only where it counts:** `net/http` mux (1.22+ method/wildcard routing),
  `html/template` server-rendered pages, `http.ServeContent` for media. No web framework, no
  SPA, no JS framework — a plain `<video>` tag renders in a 2046 browser; a 2026 bundle won't.
- SQLite via `modernc.org/sqlite` (pure Go) → `CGO_ENABLED=0`, true static cross-compilable
  binary.
- ffmpeg/ffprobe via `os/exec` against the system binary (the CLI is ffmpeg's most stable
  interface); ffmpeg optional — a missing thumbnail never blocks an ingest.
- Small vendored dependencies only: `tus/tusd` v2 (library), `piglig/go-qr` (vendored: it is
  20-year print infrastructure), `x/crypto` (Argon2id), `x/time/rate`.
- Ops subcommands live in the same binary: `verify`, `reindex`, `regenerate`, `healthcheck`,
  `ritual` (timestamps manual rituals for `/healthz` age tracking — ADR 0017) — so the
  migration runbook never depends on scripts that didn't get copied. (`migrate-layout` was
  dropped in the revision pass as speculative machinery for a layout ADR 0005 freezes; if the
  layout ever must change, write the resumable subcommand then.)

## Consequences

- Two languages in the repo (Go server, Kotlin app). Accepted trade for a runtime-free server.
- Fallback if the owner rejects Go: Ktor + SQLite; deployment conclusions (static binary,
  scratch-thin images) would need rework — hence the sign-off request.
- Framework-less HTTP means we own routing edge cases; the case-normalising middleware and
  its tests (ADR 0003) are the known sharp edge, handled explicitly.
