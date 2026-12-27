# qmember server

The Go server of Qmember: one static binary (ADR 0004) that serves the viewer plane
(printed codes, browsers, playback) and the admin plane (`/api/v1`, the app's API), plus
its ops subcommands. The contracts it implements are
[`docs/architecture/api.md`](../docs/architecture/api.md) and the frozen
[`docs/architecture/sidecar-schema.md`](../docs/architecture/sidecar-schema.md) (v1).

This is M1 so far ([ROADMAP](../docs/ROADMAP.md) "M1 — Dev skeleton"): slugs, the data
root, sidecars, ingest with the ffprobe type gate, the SQLite index, the viewer pages and
media routes, `GET /api/v1/health`; (second slice) the admin password, the admin page
behind a local session, the typed pairing code and `POST /api/v1/devices/pair` with device
tokens; (third slice) tus uploads, finalise, the memory list and `qmember verify`.

M1b steps 2 and 3 ([ADR 0023](../docs/architecture/decisions/0023-members-invites-shared-albums.md),
api.md §3.8–§3.11) are built too: members, invite links with a landing page and a QR code,
albums (groups) and the visibility rule. See [Members, invites and albums](#members-invites-and-albums).

The server side of [ADR 0025](../docs/architecture/decisions/0025-quilt-app-editing-labels.md)
(api.md §3.12–§3.16, §4.9, §4.10) is built: writing on the back, posters, albums on the shelf,
the album page, labels and prints. See [Editing, posters, labels and prints](#editing-posters-labels-and-prints).

Search by meaning, faces and drafted titles ([ADR 0027](../docs/architecture/decisions/0027-processing-service-and-models.md),
api.md §3.17) need the separate service in [`ai/`](../ai/README.md). See
[Processing](#processing-search-by-meaning-faces-drafted-titles).

## What is still missing

Health reports `"features": ["pairing", "uploads", "memories", "invites", "members",
"albums", "images", "documents", "memory_edit", "shelves", "posters", "labels",
"album_ids"]`, and `"ai"` when `ai_url` is set. Not built yet:

- Removing and restoring a memory on the admin page (the link-state action of ADR 0007).
- The offsite backup (M3), and with it the only way through the closed print gate.
- `qmember check-printed`, share links and printing from the admin page (M2).
- `vendor/`: dependencies come from the module proxy, checked against `go.sum`.

## Requirements

- Go 1.27 (the version in `go.mod`). No C toolchain: the build uses `CGO_ENABLED=0`
  (SQLite is `modernc.org/sqlite`, pure Go).
- `ffprobe` and `ffmpeg` on `PATH` (Ubuntu: `apt install ffmpeg`). `ffprobe` is the type
  gate of every ingest; `ffmpeg` makes the still pictures (and the test clips). Without
  `ffmpeg` the server runs, but photos and videos get no pictures until it is installed.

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

## The admin page and pairing a phone

The admin plane serves the HTML admin UI under `/admin/` (ADR 0007): log in with the admin
password, create a pairing code, revoke devices, see the memories with links to their viewer
pages. It lives on the admin plane only; the viewer answers `/admin/…` with 404.

1. **Set the admin password.** There is no default, and the admin page refuses every login
   until one is set.

   ```sh
   go run ./cmd/qmember admin set-password --data ../dev-data
   ```

   At a terminal it asks twice, without echo. From a script it reads the first line of
   standard input (`… admin set-password --data ../dev-data < password-file`); only the line
   ending is removed. At least 12 characters. It is stored as an Argon2id hash (64 MiB,
   t=3, p=2). Setting it again signs out every admin session, also on a running server.
2. **Open the admin page**: `http://127.0.0.1:8781/admin/`, or whatever address the admin
   plane listens on, and log in.
3. **Create a pairing code** with the button. The page shows it once, as `XXXX-XXXX`: valid
   for 10 minutes, for one phone; five wrong tries end it, and so does creating a new one
   (only one code is active). Without a browser, mint it from the command line; a running
   server accepts it at once:

   ```sh
   go run ./cmd/qmember admin pairing-code --data ../dev-data
   ```

   Its first line of output is exactly `pairing code: XXXX-XXXX` (scripts may parse it);
   the second says until when it is valid.

4. **Pair**: in the app, enter the admin plane's base URL as the server address and type the
   code. By hand:

   ```sh
   curl -sS -X POST -H 'Content-Type: application/json'         -d '{"code":"ABCD-EFGH","device_name":"curl"}' http://127.0.0.1:8781/api/v1/devices/pair
   ```

   The answer carries the device token (`qmd_…`) once. Treat it like a password.
5. **Revoke** a device on the admin page: its next request gets 401 and the app asks to pair
   again.

How it behaves:

- **Session:** ends 30 minutes after the last request, 12 hours after login, or with *Log
  out*. Every form carries a CSRF token; cross-origin browser POSTs are refused as well.
  Logins are rate-limited per client address (5 quick tries, then one per 12 s); so is
  pairing (10, then one per 6 s).
- **The cookie** is `HttpOnly`, `SameSite=Strict` and `Path=/`, and it is `Secure` (named
  `__Host-qmember_admin`) **exactly when the request arrived over TLS**. Development runs
  the admin plane over plain HTTP, and browsers refuse a `Secure` cookie over plain HTTP to
  anything but `localhost`, so there the cookie is not `Secure`. That is safe only because
  the admin plane binds private addresses alone (fail-closed, ADR 0009): use it on
  `127.0.0.1` or over the overlay, whose WireGuard encrypts it. On a bare LAN the password
  and the cookie travel in clear, and the page says when a connection is plain HTTP. No
  forwarding header (`X-Forwarded-Proto`) is trusted: the admin plane must never sit behind
  a proxy (ADR 0007).
- **Where it lives:** the admin password hash, sessions, the pairing code and the paired
  devices are tables in `db/qmember.db`, stored as hashes only. They are not rebuildable from
  the sidecars (ADR 0005): `qmember reindex` keeps them. It sets the database aside (and
  says so) only when it was written by a newer qmember or SQLite reports it corrupt; any
  other failure to open it stops reindex and leaves the file alone. If `db/` is lost or set
  aside, set the password again, create the members again and pair every phone again. No
  memory is affected.
- Neither the password, the pairing code nor a token is ever logged.

## Members, invites and albums

M1b (ADR 0023): the family tries the app. A **member** is a person; every phone belongs to
one. The owner is the member `owner` from the start, and every phone paired before M1b
belongs to them.

- **Members** are managed on the admin page: add one with a handle (lowercase, never changes
  and is never reused) and a display name; rename; revoke. Revoking a member revokes all of
  their phones (the next request gets 401), their open invites and their pairing code.
- **Invite someone** on the admin page: pick the member and a validity (7 days by default, at
  most 30). The page shows the link once, as text to send by messenger and as a QR code to
  scan with the phone's camera. The link works once. The landing page it opens names the
  invitee and has an **Open in Qmember** button, a `qmember-dev://join?server=…&invite=…`
  deep link. From the command line, also on a server you reach over SSH:

  ```sh
  go run ./cmd/qmember admin invite anna --display-name Anna --data ../dev-data
  go run ./cmd/qmember admin members --data ../dev-data
  ```

  `invite` creates the member when the handle is new, then prints the link and a QR code for
  the terminal (`--no-qr` to skip it; `--days N`).
- **The invite address.** A link carries the admin plane's address as the phones reach it:
  `admin_base_url` in `config/config.toml` (for example `"http://box.lan:8781"`), or else
  the first admin listen address. Never the address your browser used for `/admin/`. The
  admin page and the CLI refuse to make an invite, and say why, while that address is
  - loopback (`127.0.0.1`, `localhost`) or a wildcard: the invitee's phone would try to
    reach itself; bind the admin plane to the LAN or NetBird address, or set
    `admin_base_url`;
  - over plain `http://`, a host the app refuses (OPEN-QUESTIONS #28): a public IP address,
    or a name that doesn't end in `.local`, `.lan`, `.home.arpa`, `.internal` or
    `.netbird.cloud`.
- **The deep link's scheme** is `invite_app_scheme` (default `qmember-dev`, the dev build;
  `qmember` for production builds).
- **Typed codes** still work: the admin page (and `admin pairing-code --member <handle>`)
  asks which member the phone belongs to; the default is the owner.
- **What a member sees** (api.md §3.9): their own uploads (`uploaded_by`, or
  `also_uploaded_by` when they uploaded bytes someone else already had), and the albums they
  own or that are shared with them, with the memories in them. The owner sees everything.
  Albums are group sidecars, `groups/<ULID>/group.json`, with `owner` and `shared_with`;
  `reindex` rebuilds them. Slug links on the viewer plane are unchanged: whoever holds one
  can play it.
- Members, invites and paired phones live in `db/qmember.db` like the other auth tables;
  the archive's files name members by handle only. Losing the database loses display names
  and pairings, never who uploaded what.

## Processing: search by meaning, faces, drafted titles

Optional. Set `ai_url` in `config/config.toml` to where the service of [`ai/`](../ai/README.md) listens,
for example `"http://127.0.0.1:8795"`, and restart. Only an IP address on this machine or in a private
network is accepted: the pictures are sent there.

- **Everything is off** until the archive's owner switches it on in the app. Faces also need the member
  whose uploads they are in; when they switch it off, the faces found are deleted.
- A background goroutine sends the still pictures (never the originals), one at a time, to each model that
  is in use or compared. What has a result isn't sent again; another model, or another version of it, is
  new work. The service may be off at any time: the server tries again every minute.
- What models found is in the tables `ai_*` of `db/qmember.db`; `reindex` leaves them alone. Names of
  people are files, `people/<ULID>/person.json`. An accepted title is in the memory's sidecar, with
  `title_origin`.

## Editing, posters, labels and prints

- **Writing on the back** (`PATCH /api/v1/memories/{id}`): whoever can see a memory may change
  its title, story, date, people and tags. The server notes who wrote the story. A corrected
  date gives the memory a new slug, and its old address answers 404, until its code is printed
  for the first time; from then on the slug never changes. `INDEX.csv` follows.
- **Posters:** for every photo and video the admin plane makes `derived/<ULID>/poster.jpg` (at
  most 1600 px) and `thumb.jpg` (at most 640 px), one file at a time, after finalise, at start
  and every hour (so also for what `qmember import` added). They carry no metadata, and so no
  GPS position. A file ffmpeg can't read is tried three times. A HEIC or AVIF photo stored as
  tiles counts as unreadable, because ffmpeg would take the first tile for the photo.
- **Albums on the shelf** are groups with `"shelf": true`. **The album page** `/g/<slug>` on the
  viewer shows what is in an album now, without its removed memories.
- **Labels** (`internal/label`) are drawn by the server only, as one SVG in millimetres with
  the text as outlines. `labels/render` previews them; `prints/render` puts the same SVGs on a
  page for the printer.
- **The print gate:** `print_gate = "backup"` (the default) refuses every print until what the
  codes open is in the offsite backup, which arrives in M3. On a test server set
  `print_gate = "off"` in `config/config.toml` and restart. Codes printed there are for trying
  out, because the address in them isn't permanent. A code carries `viewer_base_url`, or else
  the address the phone used; it can't be an IPv6 literal or have a path.
- **The ledger:** `POST /api/v1/prints` freezes the slugs, then writes `labels/<ULID>/label.json`
  per label and `labels/batches/<ULID>/` with the page as printed and `print.json`. It is the
  only record of which codes exist on paper; `reindex` rebuilds the list of prints from it. The
  sheet in progress is in SQLite only.

## Upload a clip by hand

What the app does (api.md §3.3, §3.4, §5), with `curl`. `TOKEN` is the device token from
pairing, `API` the admin plane's `http://127.0.0.1:8781/api/v1`, `F` the file:

```sh
SHA=$(sha256sum "$F" | cut -d' ' -f1)
b64() { printf %s "$1" | base64 -w0; }
LOC=$(curl -sS -o /dev/null -D - -X POST "$API/uploads" \
    -H "Authorization: Bearer $TOKEN" -H 'Tus-Resumable: 1.0.0' \
    -H "Upload-Length: $(stat -c %s "$F")" \
    -H "Upload-Metadata: sha256 $(b64 "$SHA"),recorded_at $(b64 2026-12-12T15:04:12+01:00),filename $(b64 clip.mp4)" \
  | tr -d '\r' | sed -n 's/^[Ll]ocation: //p')
curl -sS -X PATCH "$LOC" -H "Authorization: Bearer $TOKEN" -H 'Tus-Resumable: 1.0.0' \
    -H 'Upload-Offset: 0' -H 'Content-Type: application/offset+octet-stream' \
    --data-binary @"$F"
curl -sS -X POST "$API/memories" -H "Authorization: Bearer $TOKEN" \
    -H 'Content-Type: application/json' \
    -d "{\"upload_id\":\"${LOC##*/}\",\"sha256\":\"$SHA\",\"title\":\"Test clip\"}"
curl -sS "$API/memories" -H "Authorization: Bearer $TOKEN"     # the full list
```

Finalise answers 201 with the memory, whose `paths` are the viewer routes.

- **tus 1.0.0**, extensions `creation` and `termination` only. Creation with a body,
  `Upload-Defer-Length` and `Upload-Concat` get 400 `invalid_request`. `Upload-Length` is
  required: 1 byte up to `max_upload_gb` (config, default 16 GiB, also sent as
  `Tus-Max-Size`); above it, 413 `too_large`.
- **`Upload-Metadata`** is checked at creation, exactly as api.md §3.3 lists it: `sha256`
  (required), `recorded_at` and `recorded_at_precision`, `filename`. A malformed header or
  value gets 400 `invalid_metadata` naming the key.
- **Free-space guard:** creation gets 507 `insufficient_storage` when the upload would not
  fit above `min_free_gb` (config, default 15 GiB).
- **Ownership:** an upload belongs to the device that created it. To any other device it is
  404 `upload_not_found`, like an unknown ID. `OPTIONS /api/v1/uploads` needs no token;
  everything else does.
- **Expiry:** partial uploads live in `var/incoming/` (tusd's file store, `<id>` and
  `<id>.info`). One expires 7 days after its last write; the admin plane deletes expired
  uploads when it starts and every hour after. `qmember import`'s temporary files there are
  left alone.
- **Finalise** runs the ingest core below (hash, ffprobe gate, slug, fsync order) and removes
  the upload. The same bytes again answer 200 with the existing memory, its link state
  untouched, even after the upload is gone; concurrent finalises of one file are serialised.
  An incomplete upload gets 409 `upload_incomplete` with the offset. A wrong hash gets 422
  `hash_mismatch`, a file ffprobe can't identify or that is off the whitelist 422
  `unsupported_media`; both 422s delete the upload, so upload it again. 507 and 500 keep the
  upload: an ingest that fails after moving the bytes into `media/` moves them back, and
  removes the memory directory, before it answers. Only if that undo fails too is the upload
  lost: the log says so, the bytes stay in `media/` without a sidecar (`verify`:
  `no_sidecar`), and the retry gets 404.
- **Retries are safe.** Once finalise has started ingesting, it finishes even if the client
  hangs up, and a retry waits for it and gets 200. The idempotency check asks the index and,
  when the index has no such memory, the sidecars, and then writes the missing row. If the
  index can't be written while finalise creates a memory, the answer is 500 instead of 201;
  the retry finds the memory, repairs its row and gets 200.
- **The list** (`GET /api/v1/memories`) holds every memory, removed ones included, in ID
  order; `backed_up_at` is null in M1.

## Import a test clip

`qmember import` puts a file into the archive without the app or a token. It copies the file
into `var/incoming/`, hashes it, runs the ffprobe type gate, mints the slug and writes the
original and its sidecar in the fsync order of ADR 0005: the same ingest core finalise runs.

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

## Verify the archive

```sh
go run ./cmd/qmember verify --data ../dev-data
```

The scrub of ADR 0005 and sidecar-schema §6. It hashes every original against its sidecar
and checks every memory directory under `media/`. Problems:

| Category | What |
|---|---|
| `hash_mismatch` | **Loud.** The original is empty, has another size or another SHA-256 than its sidecar says: a broken ingest or dying hardware. Restore it from a backup. |
| `missing_original` | A sidecar without its original. |
| `no_sidecar` | Media without `memory.json`: an interrupted ingest. |
| `unreadable_sidecar` | `memory.json` that can't be read or validated. |
| `absolute_path` | An absolute path in a sidecar, `INDEX.csv`, `config.toml` or the database (the data root holds relative paths only). |
| `duplicate_slug` | Two sidecars with one slug. |
| `duplicate_sha256` | Two sidecars with one SHA-256: the same bytes are two memories, which finalise's idempotency should have prevented (ADR 0008). |
| `unreadable_label`, `unreadable_print` | A `label.json` or `print.json` that can't be read or validated, a label that a print names and that is gone, or a print without its `sheet.html`. |

Files readers ignore (leftover `*.tmp`, stray files), missing still pictures (the server makes
them again) and interrupted prints are listed as notes, not problems. The
output lists loud problems first, then the rest, the notes and a summary line. Exit 0: no
problem; 1: problems; 2: usage, or the data root can't be read.

It only reads: no file is created or changed, and it never opens the SQLite database (even a
read-only open creates `-wal`/`-shm` files), so it also runs on a read-only copy. Next to a
running server it is safe, but an ingest in progress can show up as `no_sidecar`. It does
not compare the index with the sidecars; `reindex` rebuilds the index from them.

## Other subcommands

```sh
go run ./cmd/qmember verify --data ../dev-data    # the archive scrub above
go run ./cmd/qmember reindex --data ../dev-data   # rebuild the index (memories, groups, prints) and INDEX.csv from the files
go run ./cmd/qmember admin set-password --data ../dev-data
go run ./cmd/qmember admin pairing-code --data ../dev-data [--member <handle>]
go run ./cmd/qmember admin invite <handle> --data ../dev-data [--display-name <name>] [--days <n>]
go run ./cmd/qmember admin members --data ../dev-data
go run ./cmd/qmember version
```

The admin plane also rebuilds a missing database from the sidecars when it starts, and so
do the `admin` subcommands.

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
random ports on `127.0.0.1`) for the split-plane, cold-start, fail-closed,
no-absolute-paths and admin CLI checks (a password and pairing codes from separate CLI
processes work against a running server), and for the app's whole path: pair, a tus upload
cut in two and resumed, finalise and its retry, the list, the viewer serving the same bytes,
and `qmember verify` passing afterwards. A pseudo-terminal test checks that the password
prompt does not echo. On a busy machine, `go test -p 2 ./...` limits parallel builds.

## Layout

| Path | What |
|---|---|
| `cmd/qmember/` | `serve`, `import`, `reindex`, `verify`, `admin set-password`, `admin pairing-code`, `admin invite`, `admin members`, `version` |
| `internal/slug/` | Slug mint, check character, normalisation (ADR 0003) |
| `internal/ulid/` | ULIDs for memory directories |
| `internal/dataroot/` | Data-root layout, `config/config.toml`, atomic writes, free-space guard |
| `internal/sidecar/` | `memory.json`, `group.json`, `label.json` and `print.json` v1, tree scans |
| `internal/ingest/` | Hash, ffprobe type gate, fsync-ordered ingest, `import` |
| `internal/uploads/` | The tus upload area in `var/incoming/`: `Upload-Metadata`, ownership, expiry and sweep |
| `internal/poster/` | Still pictures with ffmpeg, stripped of metadata (ADR 0025) |
| `internal/label/` | Labels and print pages: look and formats, QR styles, text as outlines, `fonts/` (OFL); `labeltest/` reads them back in tests |
| `internal/verify/` | The read-only archive scrub behind `qmember verify` |
| `internal/index/` | SQLite index (`PRAGMA user_version` migrations), reindex, `INDEX.csv` |
| `internal/linkstate/` | The resolver in front of every `/m/` and `/g/` route (ADR 0007) |
| `internal/viewer/` | Viewer plane: pages, media, still pictures, the album page, `/c`, headers, miss rate limit |
| `internal/admin/` | Admin plane: `/api/v1/health`, `/api/v1/devices/pair`, the bearer middleware, tus `/api/v1/uploads`, `/api/v1/memories` (finalise, list, edit), the poster worker, `/api/v1/me/sheet`, labels and prints, `/api/v1/me`, `/api/v1/members`, `/api/v1/groups` (albums) and the visibility rule, `/invite/{token}`, the invite address check, QR codes, the `/admin/` UI, fail-closed listen check |
| `internal/auth/` | Admin password (Argon2id), sessions, pairing codes, members, invites, device tokens |
| `internal/testmedia/` | ffmpeg-generated test clips |
| `migrations/` | Sequential SQL, embedded (ADR 0012) |
| `web/` | Page templates and stylesheets, viewer and `admin/` (no script, no inline style) |

Dependencies: `modernc.org/sqlite`, `github.com/BurntSushi/toml` (config),
`golang.org/x/time` (rate limits), `golang.org/x/crypto` (Argon2id) and
`github.com/tus/tusd/v2` (the tus protocol, used as a library with its file store),
`github.com/piglig/go-qr` (the one QR encoder of ADR 0014, for labels and invite links),
`golang.org/x/image` (font outlines for labels), `github.com/makiuchi-d/gozxing` (tests only: a
QR decoder that shares no code with the encoder; it isn't in the binary) and
`golang.org/x/exp`, a direct requirement because tusd's `Config.Logger` has the type of its
`slog` package: the server passes tusd a logger that forwards tusd's errors into the server's
own log (`internal/admin/uploads.go`). tusd needs that module anyway, so it adds no code; the
owner accepted it as "what tusd needs" (OPEN-QUESTIONS #27, ADR 0004).
`vendor/` is not committed yet (see above).
