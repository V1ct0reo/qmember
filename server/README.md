# qmember server

The Go server of Qmember: one static binary (ADR 0004) that serves the viewer plane
(printed codes, browsers, playback) and the admin plane (`/api/v1`, the app's API), plus
its ops subcommands. The contracts it implements are
[`docs/architecture/api.md`](../docs/architecture/api.md) and the frozen
[`docs/architecture/sidecar-schema.md`](../docs/architecture/sidecar-schema.md) (v1).

This is the first M1 slice ([ROADMAP](../docs/ROADMAP.md) "M1 — Dev skeleton"): slugs, the
data root, sidecars, ingest with the ffprobe type gate, the SQLite index, the viewer pages
and media routes, and `GET /api/v1/health`.

## What M1 still lacks

Not built yet, so health reports an empty `features` list and the app can't pair or upload:

- `qmember verify`: hash every original against its sidecar, report dangling index rows.
- Pairing: `POST /api/v1/devices/pair`, the typed pairing code and device tokens
  (api.md §3.2, ADR 0015).
- tus uploads and finalise: `/api/v1/uploads` and `POST /api/v1/memories` (api.md §3.3,
  §3.4). Until then `qmember import` is the only way into the archive; it runs the same
  ingest core finalise will.
- The memory list, `GET /api/v1/memories` (api.md §3.5).
- The admin page behind a local session that shows the pairing code and the memory list
  (ROADMAP M1).
- Re-minting the slug when `recorded_at` is corrected before the first print: there is no
  way to edit a date yet. api.md puts the edit endpoint in M2 (§6), the ROADMAP lists the
  re-mint under M1.
- `vendor/`: dependencies come from the module proxy, checked against `go.sum`.

## Requirements

- Go 1.27 (the version in `go.mod`). No C toolchain: the build uses `CGO_ENABLED=0`
  (SQLite is `modernc.org/sqlite`, pure Go).
- `ffprobe` and `ffmpeg` on `PATH` (Ubuntu: `apt install ffmpeg`). `ffprobe` is the type
  gate of every ingest; `ffmpeg` only generates test clips.

## Run it in development

From this directory (`server/`). The data root is `../dev-data`, i.e. `dev-data/` at the
repository root, which is git-ignored (ADR 0022 §3, §5: development data is disposable,
but it may hold real family clips, so it must never be committed).

```sh
go run ./cmd/qmember serve --plane=all --data ../dev-data --admin-listen 127.0.0.1:8781
```

That runs both planes on this machine only: the viewer on `http://127.0.0.1:8780/`, the
admin plane (`/api/v1/health`) on `http://127.0.0.1:8781/`.

- **The admin plane refuses to start without an explicit address** (fail-closed,
  ADR 0009), and the config the first start writes names none, so the command without
  `--admin-listen` exits with "refusing to start". Give it an IP literal that is loopback,
  a LAN address or an overlay (NetBird) address, never `0.0.0.0`, `::` or a host name.
- The viewer plane listens on `viewer_listen` (default `127.0.0.1:8780`), the admin plane on
  `admin_listen`. Both come from `../dev-data/config/config.toml`, which the first start
  creates; `--viewer-listen` and `--admin-listen` override them (comma-separated for more
  than one address).
- To reach the dev box from a phone, bind both planes to its overlay (or LAN) address as
  well. The viewer too: the app learns the viewer's address from health, as the host it
  used for the admin plane plus the viewer port (api.md §1.2).

  ```sh
  go run ./cmd/qmember serve --plane=all --data ../dev-data \
      --viewer-listen 127.0.0.1:8780,<overlay-ip>:8780 --admin-listen <overlay-ip>:8781
  ```

  or put the same lists into `../dev-data/config/config.toml` (`viewer_listen`,
  `admin_listen`) and drop the flags. Prefer the overlay: plain HTTP is acceptable only
  there and for disposable data (api.md §1.2). Ports 8080–8082 and 8888 are taken on the
  dev box; 8780/8781 are Qmember's.
- `--plane=all` is for development only and says so in the log. Production runs
  `--plane=viewer` and `--plane=admin` as two processes (ADR 0009).
- `serve --viewer-only --data <dir>` is the resurrection mode: the viewer plane from the
  sidecars alone, with no database and no config needed. It never writes to the data root,
  so it also runs on a read-only copy. (`--plane=viewer` opens the index read-only; SQLite
  then keeps its `-wal`/`-shm` files under `db/`, and that is all the viewer writes.)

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
gofmt -l .
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go test ./...
go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
CGO_ENABLED=0 go build -trimpath -o bin/qmember ./cmd/qmember
```

CI (`.github/workflows/server.yml`) runs the same, with the same tool versions.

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
`golang.org/x/time` (rate limit). `vendor/` is not committed yet (see above).
