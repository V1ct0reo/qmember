# ADR 0004: Server in Go — one static binary, stdlib only, no frameworks

**Status:** accepted (owner decision 2026-12-12, OPEN-QUESTIONS #13: the server and the
Android app are **independent** in stack and language, each chosen on its own merits. The
server is Go; the app is chosen separately in ADR 0021.)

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
  20-year print infrastructure), `x/crypto` (Argon2id), `x/time/rate`, and `x/exp`, which is
  what tusd needs: tusd's logger type is `x/exp/slog` (owner decision 2026-12-13,
  OPEN-QUESTIONS #27). Versions are pinned in `go.mod` and checked by `go.sum`.
  `piglig/go-qr` arrived with the invite QR codes (ADR 0023 §2, M1b).
- Ops subcommands live in the same binary: `verify`, `reindex`, `regenerate`, `healthcheck`,
  `ritual` (timestamps manual rituals for `/healthz` age tracking — ADR 0017) — so the
  migration runbook never depends on scripts that didn't get copied. (`migrate-layout` was
  dropped in the revision pass as speculative machinery for a layout ADR 0005 freezes; if the
  layout ever must change, write the resumable subcommand then.)

### Independence from the app (added 2026-12-12)

- The only contract between server and app is the versioned HTTP API (`/api/v1`, JSON) plus
  the update-bundle endpoint (ADR 0021). It is written down as `docs/architecture/api.md`
  (an OpenAPI file once the endpoints exist) and tested from the server side. Neither side
  imports the other's code or build tooling, so either can be rewritten alone.
- Development runs straight from source: `go run ./cmd/qmember serve --plane=all
  --data <dir>` (ADR 0022). Production builds the same code into the static binary.

## Consequences

- Two languages in the repo (Go server, TypeScript app per ADR 0021). Accepted: the API
  surface is ~15 endpoints, and a runtime-free server matters more than one language.
- A static binary with one config path and one data root is also what keeps the server
  portable between this dev box, a future NAS and a resurrection machine (ADR 0022).
- Framework-less HTTP means we own routing edge cases; the case-normalising middleware and
  its tests (ADR 0003) are the known sharp edge, handled explicitly.
