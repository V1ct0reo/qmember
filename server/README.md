# qmember server

The Go server of Qmember: one static binary (ADR 0004) that serves the viewer plane
(printed codes, browsers, playback) and the admin plane (`/api/v1`, the app's API), plus
its ops subcommands. The contracts it implements are
[`docs/architecture/api.md`](../docs/architecture/api.md) and the frozen
[`docs/architecture/sidecar-schema.md`](../docs/architecture/sidecar-schema.md) (v1).

This is the first M1 slice ([ROADMAP](../docs/ROADMAP.md) "M1 — Dev skeleton"): slugs, the
data root, sidecars, ingest with the ffprobe type gate, the SQLite index, the viewer pages
and media routes, and `GET /api/v1/health`. Pairing, tus uploads, finalise and the memory
list are not here yet, so health reports an empty `features` list.

## Requirements

- Go 1.27 (the version in `go.mod`). No C toolchain: the build uses `CGO_ENABLED=0`
  (SQLite is `modernc.org/sqlite`, pure Go).
- `ffprobe` and `ffmpeg` on `PATH` (Ubuntu: `apt install ffmpeg`). `ffprobe` is the type
  gate of every ingest; `ffmpeg` only generates test clips.

## Run it in development

From this directory (`server/`). The data root `../dev-data` is git-ignored (ADR 0022 §3,
§5: development data is disposable).

```sh
go run ./cmd/qmember serve --plane=all --data ../dev-data --admin-listen 127.0.0.1:8781
```

- The viewer plane listens on `viewer_listen` (default `127.0.0.1:8780`), the admin plane on
  `admin_listen`. Both come from `../dev-data/config/config.toml`, which the first start
  creates with defaults; `--viewer-listen` and `--admin-listen` override them.
- **The admin plane refuses to start without an explicit address** (fail-closed,
  ADR 0009). The default config names none. Give it an IP literal that is loopback, a LAN
  address or an overlay (NetBird) address, never `0.0.0.0`, `::` or a host name.
- To reach the dev box from a phone, list its LAN and/or overlay address in the config,
  for example `viewer_listen = ["127.0.0.1:8780", "<overlay IP>:8780"]` and
  `admin_listen = ["<overlay IP>:8781"]`. Prefer the overlay: plain HTTP is acceptable
  only there and for disposable data (api.md §1.2). Ports 8080–8082 and 8888 are taken on
  the dev box; 8780/8781 are Qmember's.
- `--plane=all` is for development only and says so in the log. Production runs
  `--plane=viewer` and `--plane=admin` as two processes (ADR 0009).
- `serve --viewer-only --data <dir>` is the resurrection mode: the viewer plane from the
  sidecars alone, with no database and no config needed. It never writes to the data root,
  so it also runs on a read-only copy.

Stop the server with Ctrl-C.

## Import a test clip

Until uploads exist, `qmember import` is the way into the archive. It copies the file into
`var/incoming/`, hashes it, runs the ffprobe type gate, mints the slug and writes the
original and its sidecar in the fsync order of ADR 0005, exactly as finalise will.

```sh
# a 5-second test clip
ffmpeg -f lavfi -i testsrc=size=320x240:rate=25:duration=5 \
       -f lavfi -i sine=frequency=440:duration=5 -c:v mpeg4 -c:a aac -shortest /tmp/clip.mp4

go run ./cmd/qmember import /tmp/clip.mp4 --data ../dev-data \
    --recorded-at 2026-12-12T15:04:12+01:00 --title "Test clip"
```

It prints the slug and the viewer paths. Open `http://127.0.0.1:8780/m/<slug>` in a
browser (upper case, lower case and a missing hyphen all work). Other options:

- `--recorded-at 2026-12-12` (a date: precision `day`), or an RFC 3339 time with offset.
  Without it, the file's modification time is used.
- `--precision exact|day|month|year|decade|unknown`. For `month` and coarser, give the
  earliest plausible instant (`--recorded-at 1987-06-01T00:00:00+02:00 --precision month`
  gives a slug starting `19870600-`). `unknown` takes no date (`00000000-`).
- `--note`, `--ffprobe <path>`.

Importing the same bytes again returns the existing memory (SHA-256 idempotency). A file
ffprobe can't identify, or a container outside the whitelist, is refused.

## Other subcommands

```sh
go run ./cmd/qmember reindex --data ../dev-data   # rebuild db/ and INDEX.csv from the sidecars
go run ./cmd/qmember version
```

The admin plane also rebuilds a missing database from the sidecars when it starts.

## Tests

```sh
go vet ./...
go test ./...
CGO_ENABLED=0 go build -trimpath -o bin/qmember ./cmd/qmember
```

Tests that need media generate tiny clips with ffmpeg and skip with a message when it is
missing; CI sets `QMEMBER_REQUIRE_FFMPEG=1`, which turns that skip into a failure. The
process tests in `cmd/qmember` re-run the test binary as `qmember` (separate processes,
random ports on `127.0.0.1`) for the split-plane, cold-start, fail-closed and
no-absolute-paths checks. On a busy machine, `go test -p 2 ./...` limits parallel builds.

## Layout

| Path | What |
|---|---|
| `cmd/qmember/` | `serve`, `import`, `reindex`, `version` |
| `internal/slug/` | Slug mint, check character, normalisation (ADR 0003) |
| `internal/ulid/` | ULIDs for memory directories |
| `internal/dataroot/` | Data-root layout, `config/config.toml`, atomic writes, free-space guard |
| `internal/sidecar/` | `memory.json` v1, tree scan |
| `internal/ingest/` | Hash, ffprobe type gate, fsync-ordered ingest, `import` |
| `internal/index/` | SQLite index (`PRAGMA user_version` migrations), reindex, `INDEX.csv` |
| `internal/linkstate/` | The resolver in front of every `/m/` route (ADR 0007) |
| `internal/viewer/` | Viewer plane: pages, media, `/c`, headers, miss rate limit |
| `internal/admin/` | Admin plane: `/api/v1/health`, fail-closed listen check |
| `internal/testmedia/` | ffmpeg-generated test clips |
| `migrations/` | Sequential SQL, embedded (ADR 0012) |
| `web/` | Page templates and the one stylesheet (no inline script or style) |

Dependencies: `modernc.org/sqlite`, `github.com/BurntSushi/toml` (config) and
`golang.org/x/time` (rate limit). `vendor/` is not committed yet.
