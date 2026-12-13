# Qmember — HTTP API v1: the contract between server and app

**Status:** draft for M1 (2026-12-13). This is the one contract between the Go server and the
Android app ([ADR 0004](decisions/0004-go-single-static-binary.md), "Independence from the
app"). Neither side imports the other's code, so the app may rely on what is written here and
on nothing else. It becomes an OpenAPI file once the endpoints exist; until then this text is
authoritative and the server's tests check it. The files behind it are frozen in
[`sidecar-schema.md`](sidecar-schema.md) (v1).

MUST, SHOULD and MAY are used as in RFC 2119. Examples use `dev.example.invalid` for the
development box, `example.invalid` for a future public domain, and slugs from the ADR 0003
test vectors.

Scope: ROADMAP M1 ("Dev skeleton"). Paths that later milestones need are reserved in §6, not
specified.

---

## 1. Planes, and how the app reaches them

### 1.1 Two planes, two listeners (ADR 0009)

| Plane | Serves | Auth | Development (M1) | Production (M3, informative) |
|---|---|---|---|---|
| **viewer** | `/`, `/c`, `/m/{slug}` + `/media`, `/original`, `/static/…`, `/robots.txt` (§4). Reserved: `/g/…`, `/s/…`, `/m/{slug}/poster.jpg` (§6). | None. Capability URLs, GET and HEAD only. | Port **8780** on the dev box's LAN and NetBird addresses (ADR 0022 §3, §5). Plain HTTP. | `https://example.invalid`, Caddy → `127.0.0.1`. |
| **admin** | `/api/v1/…` (this document, §3). Also `/admin/…` (HTML admin UI, session cookie) and `/healthz` (ops, ADR 0017); neither is part of this contract. | Device bearer token (§2.4); a few endpoints need none. | Port **8781** on the explicitly configured private address(es) only, fail-closed, never a wildcard (ADR 0009, ADR 0022 §4). Plain HTTP over the overlay. | `https://admin.example.invalid`, resolving to the overlay address (ADR 0021, ADR 0022 §4). |

- **The planes never share a route, not even under `--plane=all`.** Development runs both
  planes in one process, but on two listeners with two separate muxes. The viewer plane
  answers `/api/…`, `/admin/…` and `/healthz` with a genuine 404, and the admin plane serves
  no `/m/` routes.
- **The app uses the admin plane for everything except playback.** Playback goes through the
  viewer plane, exactly like a browser that scanned a printed code (ADR 0021: `expo-video` /
  `expo-audio` against `/m/<slug>/media`). The app thereby exercises the path the printed
  codes depend on, and no second byte route with its own link-state rules exists.
- The device token is only ever sent to the admin plane (§2.4).

### 1.2 Development (M1)

- The server runs from source. From `server/`: `go run ./cmd/qmember serve --plane=all
  --data ../dev-data --admin-listen <private address>:8781` (ADR 0022 §3; the repository's
  `/dev-data/` is git-ignored). No TLS, no Caddy, no domain. The admin plane needs an explicit
  private bind address because it fails closed (ADR 0009): `127.0.0.1` for local-only use, the
  dev box's NetBird or LAN address so a phone can reach it. `server/README.md` has the exact
  commands.
- The user enters **one server address** in the app's Settings: the admin plane's base URL,
  for example `http://dev.example.invalid:8781` (the dev box's NetBird DNS name or address,
  or a LAN address if the admin plane is bound to one). The app talks to that host only.
- **Only debug builds and the dev profile may use plain HTTP, and only to that one configured
  host** (ADR 0021, ADR 0022 §4). From M1b, an IP address used over plain HTTP must be a
  private or overlay one, or `localhost` (ADR 0023 §7; not built yet). Whether host names,
  such as NetBird DNS names, still qualify is open (OPEN-QUESTIONS #28).
  Preview builds (M2) allow cleartext to the one dev hostname baked into the APK; production
  builds (M3) refuse cleartext entirely.
- Prefer the NetBird address. Over the overlay, WireGuard encrypts the plain HTTP. Over the
  bare LAN, the device token and the uploads travel unencrypted, which is acceptable only for
  disposable development data.
- **The app learns the viewer address from the server**: `viewer_base_url` in the health
  (§3.1) and pairing (§3.2) responses. Unless the config sets `viewer_base_url` explicitly,
  the server derives it from the request: `http://<hostname from the request's Host
  header>:<viewer port>`. In development, viewer and admin plane therefore share the host the
  app already uses, and only the port differs (8780 vs 8781), so a debug build still talks
  cleartext to exactly one host.
- An unreachable server is a **queued** state, never an error (ADR 0009, ADR 0016).

### 1.3 Later (informative)

In production (M3) the server address entered in the app is the admin URL
(`https://admin.example.invalid`), and the config sets `viewer_base_url` to the public
domain. Nothing else in this contract differs between development and production.

---

## 2. Conventions

### 2.1 Requests and responses

- **Prefix:** every endpoint in §3 lives under `/api/v1/` on the admin plane.
- **JSON:** request and response bodies are JSON in UTF-8, `Content-Type: application/json`.
  A request with a JSON body MUST send that header; otherwise the server answers 400
  `invalid_request`. The tus endpoints (§3.3) are the exception: they follow the tus
  protocol.
- **Names:** fields are `snake_case`. Wherever a field also exists in the sidecar, it has the
  same name and meaning (`sidecar-schema.md`).
- **Timestamps:** RFC 3339 with an explicit offset. The server emits
  `YYYY-MM-DDTHH:MM:SS±HH:MM` (seconds, numeric offset). It accepts `Z` and fractional
  seconds on input and drops the fractions.
- **Identifiers:** memory and device IDs are ULIDs (26 uppercase Crockford base32
  characters). Slugs are given in canonical form, `YYYYMMDD-` + 13 uppercase symbols
  (ADR 0003). Upload IDs are opaque.
- **Sizes** are integers in bytes.
- **Absent values:** an optional field without a value is omitted. Fields documented as
  nullable are always present and may be `null`.
- **Unknown request fields are ignored** by the server. That way a newer app can talk to an
  older server.
- JSON request bodies are limited to 64 KiB (413 `too_large`).
- No CORS headers are sent. The API is for the app; the browser upload page (M2) is
  same-origin.
- The app SHOULD send `User-Agent: qmember-app/<versionName> (android; api v1)`. The server
  records the last one seen per device for the admin's device list.

### 2.2 Error shape

Every error the server itself generates has this body:

```json
{
  "error": {
    "code": "hash_mismatch",
    "message": "SHA-256 of the received bytes does not match the declared value.",
    "details": {
      "declared": "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07",
      "received": "a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f"
    }
  }
}
```

- `code`: a stable `snake_case` string from §2.3. New codes may appear for new situations;
  the app falls back on the HTTP status for codes it doesn't know.
- `message`: English, for logs and debugging. The app never parses it. It never contains a
  token, a pairing code or a full slug.
- `details`: optional, an object whose content depends on the code (§2.3).
- **Exception, tus:** responses that tusd itself generates on `/api/v1/uploads` (for example
  409 offset mismatch, 404 unknown upload, 412 wrong `Tus-Resumable`) may have a
  `text/plain` body. On the tus endpoints the app acts on the status code only. Rejections
  that qmember adds in front of tusd use the JSON shape: 401; 400 `invalid_metadata`; 400
  `invalid_request` for an unsupported tus extension (a body on creation, a deferred length,
  concatenation) or a malformed `Upload-Length`, `details.field` naming the header; 404
  `upload_not_found` on `HEAD`, `PATCH` and `DELETE`; 413; 507; 429.

### 2.3 Status codes, error codes, and what the app does

| HTTP | `code` | When | App action |
|---|---|---|---|
| 400 | `invalid_request` | Malformed JSON, missing or invalid field. `details.field` names it. | Permanent for this request. Don't retry it unchanged. |
| 400 | `invalid_metadata` | tus creation: an `Upload-Metadata` value is missing or invalid. `details.key` names it. | Permanent for this upload. Fix the value, create a new upload. |
| 401 | `unauthenticated` | Missing, unknown or revoked device token. Sent with `WWW-Authenticate: Bearer`. | Pause the queue and prompt the user to re-pair (ADR 0007). Keep every local item. |
| 401 | `pairing_code_invalid` | Pairing: the code is wrong, expired, used or exhausted, or no code is active. | Let the user retype, or ask the admin for a new code. |
| 404 | `not_found` | Unknown route or resource. | Permanent. |
| 404 | `upload_not_found` | Finalise, or tus `HEAD`/`PATCH`/`DELETE`: the upload is unknown, expired, cancelled, already finalised or belongs to another device. | Create a new upload from scratch. |
| 405 | `method_not_allowed` | Wrong method for the path. | Permanent (a bug). |
| 409 | `upload_incomplete` | Finalise before all bytes arrived. `details.offset`, `details.length`. | `HEAD`, resume `PATCH`, finalise again. |
| 413 | `too_large` | `Upload-Length` above `max_upload_bytes` (`details.max_upload_bytes`), or a JSON body above 64 KiB. | Permanent for this file. Tell the user. |
| 422 | `hash_mismatch` | Finalise: the bytes the server received don't hash to the declared SHA-256. `details.declared`, `details.received`. **The server has deleted the upload.** | Upload once more from scratch. If it fails again, mark the item failed and keep the local copy. |
| 422 | `unsupported_media` | Finalise: the ffprobe type gate rejected the file. `details.reason` (§3.4). **The server has deleted the upload.** | Permanent. Tell the user this file type isn't accepted. |
| 429 | `rate_limited` | Too many requests. `Retry-After` gives seconds. | Wait, then retry. |
| 500 | `internal` | Server fault. | Retry with backoff. Every M1 endpoint is safe to retry. |
| 503 | `unavailable` | The server is starting or rebuilding its index. `Retry-After` gives seconds. | Retry later. |
| 507 | `insufficient_storage` | tus creation refused by the free-space guard, or the disk filled up during finalise. `details.available_bytes`. | Queued state "server is out of space" (ADR 0022 §5). Retry later. |

Network errors and timeouts are queued states: retry with backoff (ADR 0016).

### 2.4 Authentication: device bearer tokens (ADR 0007, ADR 0015)

- Every `/api/v1` endpoint requires `Authorization: Bearer <device token>`, except
  `GET /api/v1/health`, `POST /api/v1/devices/pair` and `OPTIONS /api/v1/uploads`.
- The token comes from pairing (§3.2). Format: `qmd_` followed by 43 base64url characters
  (32 bytes from `crypto/rand`, no padding). The prefix exists so secret scanners can
  recognise a leaked token; the app treats the token as opaque.
- The server stores only the token's SHA-256 (the token is high-entropy, so no KDF is
  needed), shows the token once in the pairing response, and never logs it.
- Tokens don't expire. The admin revokes a device in the admin UI; its next request gets 401
  `unauthenticated`. Restoring a database from before the pairing has the same effect: the
  app prompts re-pairing (ADR 0005 classes device tokens as re-creatable).
- The app keeps the token in the Android Keystore (`expo-secure-store`), never logs it, and
  sends it only to the configured admin base URL, never to the viewer plane.
- **Scope:** a device can upload, finalise and list. It cannot delete a memory or change a
  link state (ADR 0007); no endpoint for either exists in the device API.
- M1 accepts only bearer tokens on `/api/v1`. Admin-session cookies on `/api/v1` arrive with
  the browser upload page (M2, ADR 0007).

### 2.5 Versions and features

`GET /api/v1/health` (§3.1) tells the app what it is talking to:

- `api_version`: `"v1"`, the same as the path. It changes only on a breaking change (§2.6),
  which should be rare (ENGINEERING.md §4).
- `server_version`: the binary's semver, e.g. `0.1.0`. Development builds report something
  like `0.1.0-dev`. Informational: the app shows it next to its own version in Settings
  (ENGINEERING.md §4). The app MUST NOT switch behaviour on it.
- `features`: a list of capability names. The app enables UI by **feature presence**, never
  by comparing versions, and ignores names it doesn't know. **A server lists only what it
  actually serves.** A complete M1 server reports `["pairing", "uploads", "memories"]`; an
  earlier development build reports fewer (the first slice reports `[]`). Names reserved for later milestones: `groups`,
  `memory_edit`, `qr`, `shares`, `app_updates`, `apk_updates`.

### 2.6 Compatibility rule

A phone may run an app that is months old: an OTA update applies only on the next launch,
and an APK update needs a tap. So, within v1:

**The server MAY add** endpoints, optional request fields, `Upload-Metadata` keys, response
fields, `features` entries, error codes for new situations, and values of the extensible
enums listed below.

**The server MUST NOT**
- remove or rename an endpoint or a field, or change a field's type, unit or meaning;
- make an optional input required, or reject a request an earlier v1 server accepted. The
  configured limits are the exception: `max_upload_bytes`, the free-space guard and rate
  limits;
- change the status code of an existing outcome, or require auth where none was required;
- require a minimum app version. **Every older v1 app keeps working.**

A breaking change ships as `/api/v2/` **alongside** `/api/v1/`. v1 stays until every paired
device has been seen using v2; the admin device list shows each device's last `User-Agent`.

**The app MUST** ignore unknown response fields, handle unknown values of the extensible
enums as stated in §3.6, handle unknown error codes by their HTTP status (§2.3), and
feature-detect through `features`.

**Extensible enums:** `link_state.state`, `kind`, `recorded_at_precision`, `features`,
`error.code`, and `details.reason` of `unsupported_media`.

### 2.7 Rate limits and logging

- `POST /api/v1/devices/pair` is rate-limited per client address (ADR 0015). The viewer
  plane rate-limits slug misses (§4.1). Other M1 endpoints have no rate limit. Exceeding a
  limit gives 429 with `Retry-After`.
- **Logging (ADR 0007, ADR 0021):** the server never logs tokens, pairing codes,
  `Upload-Metadata` values, or full slugs. Viewer access-log paths are redacted after path
  cleaning: every segment after an `m`, `g` or `s` segment is elided except `media`,
  `original` and `poster.jpg`, and any segment that normalises to a slug or holds a code-like
  run (12 or more letters and digits including a digit) is masked wherever it appears. Query
  strings (`/c?code=`) are never logged. The app logs no slug, token or hostname.

---

## 3. Endpoints (M1)

| Method | Path | Auth | Purpose |
|---|---|---|---|
| `GET` | `/api/v1/health` | none | Versions, features, viewer address, upload limits (§3.1) |
| `POST` | `/api/v1/devices/pair` | none (pairing code) | Exchange a typed code for a device token (§3.2) |
| `OPTIONS` | `/api/v1/uploads` | none | tus discovery (§3.3) |
| `POST` | `/api/v1/uploads` | bearer | tus creation (§3.3) |
| `HEAD` | `/api/v1/uploads/{upload_id}` | bearer | tus offset (§3.3) |
| `PATCH` | `/api/v1/uploads/{upload_id}` | bearer | tus bytes (§3.3) |
| `DELETE` | `/api/v1/uploads/{upload_id}` | bearer | tus termination, i.e. cancel (§3.3) |
| `POST` | `/api/v1/memories` | bearer | Finalise an upload into a memory (§3.4) |
| `GET` | `/api/v1/memories` | bearer | Full memory list (§3.5) |

All of them are on the admin plane. Any other path under `/api/v1/` answers 404 `not_found`
until it is specified.

### 3.1 `GET /api/v1/health`

No auth. The app calls it on start, after the server address changes, and before it starts
a large upload.

**200**

```json
{
  "status": "ok",
  "api_version": "v1",
  "server_version": "0.1.0-dev",
  "features": ["pairing", "uploads", "memories"],
  "viewer_base_url": "http://dev.example.invalid:8780",
  "uploads": {
    "accepting": true,
    "max_upload_bytes": 17179869184,
    "available_bytes": 41875931136
  }
}
```

| Field | Meaning |
|---|---|
| `status` | `"ok"` whenever the server answers. Extensible; the app treats any other value like `"ok"` but may show it. |
| `api_version`, `server_version`, `features` | §2.5. |
| `viewer_base_url` | Base for the viewer paths in memory objects (§3.6, §3.7). No trailing slash. The config value if set, otherwise derived from the request's `Host` (§1.2). |
| `uploads.max_upload_bytes` | Largest `Upload-Length` accepted. Config `max_upload_gb`, default 16 GiB. Also sent as `Tus-Max-Size` (§3.3). |
| `uploads.available_bytes` | `max(0, free bytes on the data root's filesystem − min_free_gb)`. `min_free_gb` defaults to 15 on the dev box (ADR 0022 §5). A tus creation whose `Upload-Length` is above this value is refused with 507. |
| `uploads.accepting` | `available_bytes > 0`. When `false`, the app shows "server is out of space" as a queued state. |

The app warns **before** uploading when a file is larger than `max_upload_bytes`, or than
`available_bytes` (ADR 0008: warn before a 97%-failed upload).

This is not `/healthz`. That is the detailed operations document (ADR 0017), also on the
admin plane, and the app never calls it.

### 3.2 `POST /api/v1/devices/pair`

**Admin side (not part of this contract):** on request, the admin page shows a pairing code:
8 Crockford base32 characters (40 bits from `crypto/rand`), displayed as `XXXX-XXXX`, valid
for 10 minutes, single-use, invalidated after 5 failed attempts. Only one code is active at a
time; creating a new one invalidates the old (ADR 0015).

No auth; rate-limited.

**Request**

```json
{ "code": "ABCD-EFGH", "device_name": "Pixel 8" }
```

| Field | Req | Meaning |
|---|---|---|
| `code` | ✔ | As typed. The server normalises it like a slug: uppercase, remove hyphens and spaces, map `O`→`0` and `I`/`L`→`1`. If the result isn't exactly 8 Crockford symbols, the answer is 400 `invalid_request`, and the attempt doesn't count. |
| `device_name` | – | Label for the admin's device list. Plain text, at most 64 characters. Default `"Android device"`. |

**201**

```json
{
  "token": "qmd_<43 base64url characters>",
  "device": {
    "id": "01M9NAMB64H3M6P0R2S8T4V5W7",
    "name": "Pixel 8",
    "paired_at": "2026-12-12T15:31:07+01:00"
  },
  "viewer_base_url": "http://dev.example.invalid:8780"
}
```

The app stores the token (§2.4) and the device ID. It then calls health for the versions and
features.

**Errors:** 400 `invalid_request`; 401 `pairing_code_invalid` (one answer for wrong, expired,
used and exhausted codes and for "no active code", so the endpoint reveals nothing); 429
`rate_limited`. Every well-formed wrong attempt counts against the active code's 5 attempts.

Pairing the same phone again creates a new device record. The old one stays until the admin
revokes it.

### 3.3 Uploads: tus 1.0.0 on `/api/v1/uploads`

The protocol is [tus 1.0.0](https://tus.io/protocols/resumable-upload), served by tusd v2
embedded as a library (ADR 0008). The bytes land in `var/incoming/` (sidecar-schema §6)
until finalise turns them into a memory.

- **The app uses:** the core protocol (`HEAD`, `PATCH`), `creation` and `termination`.
- **Not part of the contract:** `creation-defer-length` (`Upload-Length` is required),
  `creation-with-upload`, `concatenation`, `checksum` and `GET` on an upload URL. The server
  may advertise more extensions in `Tus-Extension`; the app MUST NOT depend on them.
- Every request except `OPTIONS` carries `Tus-Resumable: 1.0.0`; any other value gets 412.

**`OPTIONS /api/v1/uploads`** (no auth): 200 or 204 with `Tus-Version: 1.0.0`, `Tus-Extension`
(includes `creation,termination`) and `Tus-Max-Size` (= `max_upload_bytes`).

#### Creation: `POST /api/v1/uploads`

| Header | Req | Value |
|---|---|---|
| `Authorization` | ✔ | `Bearer <device token>` |
| `Tus-Resumable` | ✔ | `1.0.0` |
| `Upload-Length` | ✔ | Total size in bytes, from 1 to `max_upload_bytes`. |
| `Upload-Metadata` | ✔ | tus encoding: comma-separated `key value` pairs, each value standard base64 (with padding) of its UTF-8 text. Keys below. |

The body is empty.

**`Upload-Metadata` keys.** The file's facts are declared here, at creation, and validated
before any byte is sent. Finalise (§3.4) uses them.

| Key | Req | Value |
|---|---|---|
| `sha256` | ✔ | SHA-256 of the complete file, 64 hex characters (the server lowercases them). The app computes it while recording, or for a picked file by reading the file once before it creates the upload (ADR 0008). |
| `recorded_at` | ✔ unless the precision is `unknown` | When the memory happened, RFC 3339 **with the device's local UTC offset**, e.g. `2026-12-12T15:04:12+01:00`. The slug's date is the calendar date in this offset (ADR 0003), so the offset matters. `Z` is accepted and then means the UTC date. For an approximate date, send the earliest plausible instant of the period, e.g. `1987-06-01T00:00:00+02:00` for "June 1987". |
| `recorded_at_precision` | – | `exact` (default), `day`, `month`, `year`, `decade` or `unknown` (sidecar-schema §1.1). With `unknown`, `recorded_at` MUST be absent. |
| `filename` | – | The file's name on the phone. Stored as `original_filename` (owner-only metadata). Never used for the type or the extension (ADR 0006). The server keeps the last path segment and truncates it to 255 bytes. |

Unknown keys are ignored (§2.6).

Where `recorded_at` comes from is the app's choice. For a recording, the start time. For a
picked file, its embedded creation time if it has one, otherwise its modification time. In
M1 the user can't correct the date afterwards; editing the date, which re-mints the slug, is
M2 (§6).

**Example** (the file is `VID_20261212_150412.mp4`, 6 913 442 816 bytes):

```http
POST /api/v1/uploads HTTP/1.1
Host: dev.example.invalid:8781
Authorization: Bearer qmd_<token>
Tus-Resumable: 1.0.0
Upload-Length: 6913442816
Upload-Metadata: sha256 MjZiNmRhNGFhYzU0Yzg5Y2MxNzdmN2ZhODBjMDA2YjRjYjU4NGZlZTUzOWFhMGI4MGI1ZjU3Zjc5MTZiMWMwNw==,recorded_at MjAyNi0xMi0xMlQxNTowNDoxMiswMTowMA==,recorded_at_precision ZXhhY3Q=,filename VklEXzIwMjYxMjEyXzE1MDQxMi5tcDQ=
Content-Length: 0
```

```http
HTTP/1.1 201 Created
Location: http://dev.example.invalid:8781/api/v1/uploads/5f0c2a9e8d7b4c13a6e1f40b9d2c7e85
Tus-Resumable: 1.0.0
```

- The **`upload_id`** is the last path segment of `Location`. `Location` may be absolute or
  relative; the app resolves it against the request URL. The ID is opaque, URL-safe and at
  most 64 characters.
- **Errors (JSON, §2.2):** 400 `invalid_metadata`; 401 `unauthenticated`; 413 `too_large`;
  429 `rate_limited`; 507 `insufficient_storage` when `Upload-Length` is above
  `available_bytes`.
- **The free-space guard applies at creation only, and counts the declared length.** Uploads
  that were already created may finish (ADR 0022 §5): `PATCH` is never refused by the guard.
  If the disk really is full, a `PATCH` fails with a 5xx status; retry later from `HEAD`.

#### Resume: `HEAD /api/v1/uploads/{upload_id}`

200 with `Upload-Offset` (bytes the server has), `Upload-Length` and `Cache-Control:
no-store`. A 404 or 410 means the upload is gone (expired, cancelled, already finalised, or
another device's). The app then creates a new upload; if the memory already exists, finalise
recognises it by its hash (§3.4).

#### Bytes: `PATCH /api/v1/uploads/{upload_id}`

`Content-Type: application/offset+octet-stream` and `Upload-Offset` equal to the server's
current offset. The body is the rest of the file or any chunk of it. The server keeps the
bytes it received before a connection drop, and `HEAD` reports how many. 204 with the new
`Upload-Offset`. A 409 means the offset didn't match: `HEAD`, then continue. When
`Upload-Offset` equals `Upload-Length`, the upload is complete. It isn't a memory yet: call
finalise.

#### Cancel: `DELETE /api/v1/uploads/{upload_id}`

204. Used when the user cancels a queued item; it frees the server's disk.

#### Ownership and expiry

- An upload belongs to the device that created it. Other devices get 404 for it.
- An upload that isn't finalised, complete or not, is deleted **7 days after its last
  activity**. After that, `HEAD`, `PATCH` and finalise answer 404.

### 3.4 `POST /api/v1/memories`: finalise

Turns a complete upload into a memory and returns it with its slug. Bearer auth.

**Request**

```json
{
  "upload_id": "5f0c2a9e8d7b4c13a6e1f40b9d2c7e85",
  "sha256": "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07",
  "title": "Grandpa tells the 1963 winter story",
  "note": "Recorded in the garden after Sunday lunch."
}
```

| Field | Req | Meaning |
|---|---|---|
| `upload_id` | ✔ | From creation (§3.3). |
| `sha256` | ✔ | The same value as the `sha256` in `Upload-Metadata`. It is the **idempotency key** (ADR 0008). |
| `title` | – | Plain text, at most 200 characters. Default `""` (untitled; the viewer page then shows the date). HTML is never interpreted. |
| `note` | – | Plain text, at most 4000 characters. |

The date comes from the upload's `recorded_at` and `recorded_at_precision` (§3.3), not from
this body. Group membership is M2 (§6).

**What the server does, in this order** (the order is part of the contract):

1. Validate the body. Fails with 400 `invalid_request`.
2. **Idempotency:** if a memory with this `sha256` already exists, answer **200** with that
   memory, unchanged. The index is asked first; when it has no row for the hash, the sidecars
   are (a memory whose index row was lost is still found, and its row is written again). The request's `title` and `note` are ignored, and the link state is
   untouched: a removed memory stays removed. If `upload_id` names a complete upload of this
   device with the same declared hash, the server deletes that upload.
3. Find the upload. Unknown, expired, cancelled or another device's: 404
   `upload_not_found`.
4. Incomplete upload: 409 `upload_incomplete`.
5. The body's `sha256` differs from the declared one, or the SHA-256 of the received bytes
   differs from it: 422 `hash_mismatch`. The upload is deleted. `details.received` is the
   SHA-256 of the received bytes; `details.declared` is the declaration that disagrees with
   it: the body's `sha256`, or the creation's when the body's matches the bytes.
6. ffprobe type gate (ADR 0006 §3; the whitelist is sidecar-schema §1.2): 422
   `unsupported_media`. The upload is deleted. `details.reason` is `unrecognised` (ffprobe
   can't identify the file), `container_not_allowed`, or `no_audio_or_video` (no audio
   stream and no video stream other than cover art).
7. Ingest with the fsync ordering of ADR 0005, mint the slug from `recorded_at` at its
   precision (ADR 0003; sidecar-schema §1.1), write the sidecar last, update the index and
   `INDEX.csv`. Ingest finishes even when the client has gone away meanwhile.
8. Answer **201** with the new memory. If the memory was written but its index row was not,
   answer 500 instead (§3.5 promises every memory); the retry gets 200 through step 2.

**200 / 201**

```json
{
  "memory": {
    "id": "01M9NB4PXRV8N2QK4R7T1W9XAB",
    "slug": "20261212-7Q2M9XHP4RT0M",
    "kind": "video",
    "content_type": "video/mp4",
    "title": "Grandpa tells the 1963 winter story",
    "note": "Recorded in the garden after Sunday lunch.",
    "recorded_at": "2026-12-12T15:04:12+01:00",
    "recorded_at_precision": "exact",
    "duration_seconds": 1187.4,
    "size_bytes": 6913442816,
    "sha256": "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07",
    "original_filename": "VID_20261212_150412.mp4",
    "ingested_at": "2026-12-12T15:40:03+01:00",
    "uploaded_by": "owner",
    "groups": [],
    "link_state": { "state": "active", "changed_at": "2026-12-12T15:40:03+01:00" },
    "backed_up_at": null,
    "paths": {
      "page": "/m/20261212-7Q2M9XHP4RT0M",
      "media": "/m/20261212-7Q2M9XHP4RT0M/media",
      "original": "/m/20261212-7Q2M9XHP4RT0M/original"
    }
  }
}
```

The memory object is specified in §3.6. **201 and 200 both mean "the archive has these
bytes".** The app marks the item uploaded, stores the memory, and **keeps its local copy**:
local deletion is offered only once `backed_up_at` is set (ADR 0013, ADR 0021).

**Timing and retries**

- Steps 5–7 read and fsync the whole file. On modest hardware that takes tens of seconds for
  a multi-GB file. **The app MUST use a read timeout of at least 10 minutes for this call.**
  On a timeout or a dropped connection it sends the same request again, which is safe.
- Finalise requests for the same `sha256` are serialised. A retry that arrives while the
  first request is still running waits for it, then gets 200 with the same memory.
- The admin listener's server-side write timeout must allow for this (server note).
- 507 `insufficient_storage`: the disk filled up during ingest. The free-space guard itself
  is not applied at finalise, because the bytes are already on disk and the move into
  `media/` needs no space (ADR 0022 §5). The server undoes the move, so the upload is kept;
  retry later.
- 500 `internal`: the upload is kept, unless step 5 or 6 already rejected it. Retry.
- Two rare cases where a 500 or 507 does **not** keep the upload; the app's ordinary actions
  (§5) still end well. (a) The memory was created but its index row was not written (step 8):
  the retry gets 200 with that memory. (b) A failed ingest could not be undone (a second
  fault): the server deletes what is left of the upload, the retry gets 404
  `upload_not_found`, and the app uploads the file afresh. The bytes left in `media/` without
  a sidecar show up in `qmember verify` as `no_sidecar`.

Who sends finalise is the app's design. It SHOULD be the native upload module, right after
the last `PATCH`, so that a memory is created even while the JavaScript runtime isn't running
(ADR 0021). That means the module keeps `title` and `note` in its queue with the upload.

### 3.5 `GET /api/v1/memories`: the full list

Bearer auth. **200**

```json
{
  "count": 2,
  "memories": [
    {
      "id": "01M9NB4PXRV8N2QK4R7T1W9XAB",
      "slug": "20261212-7Q2M9XHP4RT0M",
      "kind": "video",
      "content_type": "video/mp4",
      "title": "Grandpa tells the 1963 winter story",
      "note": "Recorded in the garden after Sunday lunch.",
      "recorded_at": "2026-12-12T15:04:12+01:00",
      "recorded_at_precision": "exact",
      "duration_seconds": 1187.4,
      "size_bytes": 6913442816,
      "sha256": "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07",
      "original_filename": "VID_20261212_150412.mp4",
      "ingested_at": "2026-12-12T15:40:03+01:00",
      "uploaded_by": "owner",
      "groups": [],
      "link_state": { "state": "active", "changed_at": "2026-12-12T15:40:03+01:00" },
      "backed_up_at": null,
      "paths": {
        "page": "/m/20261212-7Q2M9XHP4RT0M",
        "media": "/m/20261212-7Q2M9XHP4RT0M/media",
        "original": "/m/20261212-7Q2M9XHP4RT0M/original"
      }
    },
    {
      "id": "01M9QATDR5B4C6D8E2F1G3H5J7",
      "slug": "19870600-4K8D2W5NB3XG4",
      "kind": "audio",
      "content_type": "audio/mp4",
      "title": "Cassette 1987, side A",
      "recorded_at": "1987-06-01T00:00:00+02:00",
      "recorded_at_precision": "month",
      "duration_seconds": 1794.2,
      "size_bytes": 28710512,
      "sha256": "a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f",
      "original_filename": "Kassette 1987 Seite A.m4a",
      "ingested_at": "2026-12-13T10:12:55+01:00",
      "uploaded_by": "owner",
      "groups": [],
      "link_state": { "state": "removed", "changed_at": "2026-12-13T11:00:00+01:00",
                      "notice_text": "This memory was removed by the family." },
      "backed_up_at": null,
      "paths": {
        "page": "/m/19870600-4K8D2W5NB3XG4",
        "media": "/m/19870600-4K8D2W5NB3XG4/media",
        "original": "/m/19870600-4K8D2W5NB3XG4/original"
      }
    }
  ]
}
```

- **Every memory in the archive, removed ones included.** No pagination, no filters, no
  `since` cursor: full-list sync (ADR 0013, kept by ADR 0021). Ordered by `id` ascending,
  which is ingest order. `count` equals the array's length.
- The app **replaces its local mirror in one transaction, keyed by `id`**, never by slug: a
  slug can be re-minted until its first print (ADR 0003, M2). Memories missing from the list
  are dropped from the mirror. Queue items that aren't finalised yet are not affected.
- Expected size: about 1 KB per memory, and low hundreds of memories (OPEN-QUESTIONS #15).
  The server MAY gzip the response when the request has `Accept-Encoding: gzip`.
- The list includes `sha256`, so the app MAY skip uploading a file whose hash is already
  listed.
- **Errors:** 401 `unauthenticated`.

### 3.6 The memory object

The fields have the same names and meanings as in the sidecar (`sidecar-schema.md` §1), plus
`backed_up_at` and `paths`.

| Field | Type | Present | Meaning |
|---|---|---|---|
| `id` | string | always | ULID. Stable forever, **the app's key**. |
| `slug` | string | always | Canonical slug. May change before the first print (M2). |
| `kind` | string | always | `video` or `audio`. Extensible: an unknown kind is shown as "unsupported type" and not played. |
| `content_type` | string | always | MIME type of the original, from the probe. |
| `title` | string | always | May be `""`. |
| `note` | string | optional | |
| `recorded_at` | string or null | always | `null` exactly when the precision is `unknown`. |
| `recorded_at_precision` | string | always | Show the date at this precision. Extensible: show an unknown value at year precision. |
| `date_label`, `people`, `place`, `source`, `owner_note` | | optional | As in the sidecar. M1 has no way to set them; M2 editing does (§6). |
| `duration_seconds` | number | optional | From ffprobe. |
| `size_bytes` | integer | always | |
| `sha256` | string | always | Lowercase hex. |
| `original_filename` | string | optional | Owner-only in the sidecar, so the owner's app may show it. |
| `ingested_at` | string | always | |
| `uploaded_by` | string | always | `"owner"` for every v1 upload. |
| `groups` | array of string | always | Group ULIDs. Always `[]` in M1. |
| `link_state` | object | always | `{state, changed_at, notice_text?}`, as in the sidecar. Extensible: **an unknown `state` is treated like `removed`**, i.e. not playable. |
| `backed_up_at` | string or null | always | When the memory was first in a successful offsite backup. **Always `null` until backups exist (M3).** The app offers deleting its local copy only when this is set, and only on explicit user action (ADR 0013, ADR 0021). |
| `paths` | object | always | Viewer paths, relative to `viewer_base_url`: `page`, `media`, `original` (§3.7). |

Not exposed: `schema`, `original_file`, `probed_container`, `derivative` and `print_batches`
(server internals or later features).

### 3.7 Playing a memory

- **URL:** `viewer_base_url` + `paths.media`, e.g.
  `http://dev.example.invalid:8780/m/20261212-7Q2M9XHP4RT0M/media`. Use `expo-video` for
  `kind: video` and `expo-audio` for `kind: audio`.
- **No `Authorization` header.** The URL itself is the capability (ADR 0007), and the device
  token never goes to the viewer plane.
- **Range requests work** (§4.6): `Accept-Ranges: bytes`, 206 for a `Range` request, 416 for
  an unsatisfiable range, `If-Range` honoured, `HEAD` supported. Seeking works on the
  original even though app-recorded MP4s are not faststart: players fetch the index at the
  end with a range request.
- M1 serves the original (`transcode = "off"`, ADR 0022 §5). Once web copies exist (M2), the
  same URL serves the web copy, and the app doesn't change.
- A removed memory answers 410 and no bytes. The app should not offer playback when
  `link_state.state` isn't `active`.
- `paths.original` is the download of the archival master (`Content-Disposition:
  attachment`).
- `paths.page` is the page a printed code opens. The M1 app doesn't share links. Sharing
  arrives in M2 as separate share links, never as the page URL (ADR 0020 §5).

---

## 4. Viewer routes (HTML and bytes)

The viewer plane is what printed codes and browsers reach. It is not called by API clients,
except for playback (§3.7). Every route the viewer serves is GET and HEAD; any other method
on a served route gets 405 with `Allow: GET, HEAD`. A path the viewer does not serve gets 404
for every method (§4.8).

### 4.1 Normalisation before routing (ADR 0003; tested in CI)

Go's `ServeMux` matches path literals byte for byte, so the server normalises **before** mux
dispatch. For a path whose first segment is `m` or `g` in any case (`g` is reserved for
M2; `/s/` share tokens are 25 characters and get their own rule in M2, ADR 0020 §5):

1. Lowercase the first segment: `/M/…` becomes `/m/…`.
2. Normalise the code segment: uppercase; remove `-` and spaces (also when percent-encoded);
   map `O`→`0` and `I`, `L`→`1`.
3. A slug must then be exactly 21 symbols: 8 digits followed by 13 Crockford symbols
   (`^[0-9]{8}[0-9A-HJKMNP-TV-Z]{13}$`). Anything else, including a code segment longer than
   64 characters, gets the friendly "unknown code" page (404).
4. The canonical slug is the first 8 symbols, `-`, and the last 13. The lookup uses all 21
   symbols. **The check character is not needed for the lookup**: a scanned code with a bad
   check character is still looked up (ADR 0003). It only decides which page a miss gets,
   "looks mistyped" or "unknown code".
5. Lowercase the sub-route segment. M1 knows `media` and `original`; `poster.jpg` is
   reserved for M2. One trailing `/` is ignored. Any other sub-route is a plain 404.
6. Serve directly, without a redirect.

These requests resolve identically: `/M/20261212-7Q2M9XHP4RT0M`,
`/m/20261212-7q2m9xhp4rt0m`, `/m/202612127Q2M9XHP4RT0M`, `/M/2O26I2I2-7Q2M9XHP4RT0M/`.
URLs the server itself emits (memory `paths`, redirects, links in pages) always use
`/m/<canonical slug>`.

**Slug misses** (unknown, malformed or mistyped codes under `/m/` and `/c`) are
rate-limited per client address (ADR 0007). Over the limit: 429 with `Retry-After` and a
friendly page.

### 4.2 Headers on every viewer response

qmember sets these itself, so they hold in development and in `serve --viewer-only`, where
there is no Caddy (02-containers §2.3, ADR 0007):

- `Content-Security-Policy: default-src 'none'; img-src 'self'; media-src 'self'; style-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'`.
  On `/` and `/c`, `form-action 'self'` instead (ADR 0020 §4).
- `Referrer-Policy: no-referrer`
- `X-Robots-Tag: noindex`
- `X-Content-Type-Options: nosniff`
- HTML responses: `Cache-Control: no-store`.

HSTS is Caddy's job in production (M3), never in plain-HTTP development. Pages carry no
OpenGraph or Twitter tags and no poster in their metadata (ADR 0007). The page needs no
JavaScript, and its only stylesheet is external (`/static/…`).

### 4.3 `GET /`

200, HTML: a calm page saying what this site is, with the typed-code form
(`<form method="get" action="/c">`, one input named `code`). No listing, no search, no
names (ADR 0020 §4).

### 4.4 `GET /c` and `GET /c?code=…`

- No `code`, or an empty one: 200 with the form.
- With a `code`: normalise as in §4.1 steps 2–4, then:
  - malformed, or the check character is wrong: 404 "this code looks mistyped" page, with
    the form;
  - well-formed with a valid check character, but no such memory: 404 "unknown code" page,
    with the form;
  - a memory: **303 See Other**, `Location: /m/<canonical slug>`;
  - a group (M2): 303 to `/g/<canonical slug>`.
- `/c` resolves memory and group slugs only, never share tokens (ADR 0020 §4).
- Misses count against the miss rate limit. The `code` value is never logged.

### 4.5 `GET /m/{slug}`: the memory page

The link state is read from the sidecar on **every** request and never cached (ADR 0009).

| Situation | Status | Body |
|---|---|---|
| `active` | 200 | HTML: title (the date if the title is empty), date at its precision or `date_label`, `note`, `people`, `place`, duration; `<video controls preload="metadata">` or `<audio controls preload="metadata">` with `src="/m/<slug>/media"`; a download link to `/m/<slug>/original`. Fields are shown per the visibility rule (sidecar-schema §1.3). |
| `removed`, or an unknown state | 410 | The dignified notice page with `notice_text` (or a default text). No player and no link to bytes. |
| Unknown slug | 404 | Friendly "unknown code" page. Counts as a miss. |
| Bad check character and unknown | 404 | Friendly "looks mistyped" page. Counts as a miss. |

A memory is **inline-playable** only if its `kind` is `video` or `audio` and its
`content_type` is on the sidecar-schema §1.2 whitelist for that kind. Otherwise the page shows
no player, `/m/{slug}/media` answers a plain 404 that does not count as a miss, and only
`/original` is offered, as `application/octet-stream` (ADR 0006: nothing outside the probed
whitelist is ever served inline).

### 4.6 `GET /m/{slug}/media`

- `active`: the bytes, via `http.ServeContent`. M1 serves the original. When a web copy
  exists (M2), it serves that instead (ADR 0006).
  - `Content-Type` from the sidecar's `content_type` (never from the client's file name,
    ADR 0006).
  - `Accept-Ranges: bytes`. A `Range` request gets 206; an unsatisfiable range gets 416.
  - `ETag`: a strong validator of the file served. For the original it is the sidecar's
    `sha256` in quotes. `If-Range` and `If-None-Match` work.
  - `Cache-Control: private, no-cache`: clients revalidate on every use, so a removal stops
    bytes on the next request.
- `removed` or an unknown state: 410 with a short `text/plain` body and **no media bytes**.
- Unknown slug: 404 with a short `text/plain` body. Counts as a miss.

### 4.7 `GET /m/{slug}/original`

Like `/media`, but always the original, with `Content-Disposition: attachment;
filename="<canonical slug>.<ext>"` (e.g. `20261212-7Q2M9XHP4RT0M.mp4`). The client's
`original_filename` is owner-only and never appears here. Range requests work as in §4.6.

### 4.8 Everything else on the viewer plane

- `GET /static/<file>`: the stylesheet and other static assets, `Cache-Control: public,
  max-age=86400`.
- `GET /robots.txt`: `User-agent: *` and `Disallow: /`.
- Any other path, including `/api/…`, `/admin/…` and `/healthz`, is a **genuine 404** with a
  plain body, for every HTTP method. The friendly pages exist only under `/m/`, `/c` (and `/g/`, `/s/` from M2), so
  that the negative exposure monitor keeps working (ADR 0007, ADR 0017).

---

## 5. Upload walkthrough (the app's view)

```
App (native upload module)                          admin plane :8781
 1. GET /api/v1/health ------------------------------> 200 max_upload_bytes, available_bytes
    (too large / no space? warn now, before uploading)
 2. POST /api/v1/uploads ----------------------------> 201 Location: …/uploads/{upload_id}
    Upload-Length + Upload-Metadata (sha256, recorded_at, precision, filename)
    store upload URL, sha256, title, note in the native queue
 3. PATCH …/{upload_id} (Upload-Offset: 0) ----------> connection drops at some point
 4. HEAD …/{upload_id} ------------------------------> 200 Upload-Offset: n
    PATCH …/{upload_id} (Upload-Offset: n) ----------> 204 Upload-Offset = Upload-Length
 5. POST /api/v1/memories {upload_id, sha256, title} -> 201 {memory}   (can take minutes)
    timeout? send the same request again ------------> 200 {memory}   (the same memory)
 6. GET /api/v1/memories ----------------------------> 200 full list; replace the mirror by id
 7. play viewer_base_url + paths.media on the viewer plane :8780 (no token, Range requests)
```

| The app sees | It does |
|---|---|
| network error, timeout, 429, 5xx, 507 | Keep the item queued, retry with backoff (507: "server is out of space"). |
| 401 | Pause everything and prompt re-pairing. |
| `HEAD` 404/410, or finalise 404 `upload_not_found` | Start a new upload of the same file. If the memory exists after all, finalise returns 200. |
| finalise 409 `upload_incomplete` | `HEAD`, resume, finalise again. |
| finalise 422 `hash_mismatch` | One fresh upload. If it fails again, mark the item failed and keep the local file. |
| finalise 422 `unsupported_media`, creation 413 `too_large` | Mark the item failed with the reason. |

---

## 6. Reserved for later milestones (not specified)

These paths are named in the architecture. They are **reserved**: no M1 server serves them,
and nothing else may use them. Each is specified, as an addition to v1 (§2.6), in the
milestone that builds it.

| Path | Plane | Milestone | Source |
|---|---|---|---|
| `GET /g/{slug}` | viewer | M2 | Groups; members re-evaluated, removed ones omitted (ADR 0007, 03-key-flows §(c)) |
| `GET /m/{slug}/poster.jpg` | viewer | M2 | Derivatives (ADR 0006) |
| `GET /s/{token}` and `/s/{token}/media`, `/original`, `/poster.jpg` | viewer | M2 | Share links (ADR 0020 §5) |
| `POST /api/v1/groups`, `GET /api/v1/groups`, `/api/v1/groups/{id}` | admin | M2 | Groups (03-key-flows §(b)) |
| `PATCH /api/v1/memories/{id}` | admin | M2 | Edit title, date and precision, people, place. A date change re-mints the slug until the first print (ADR 0003). |
| `GET /api/v1/memories/{id}` | admin | M2 | Single memory, if needed |
| `GET /api/v1/links/{slug}/qr.svg`, `/qr.png` | admin | M2 | The one QR encoder (ADR 0014). The `qr_url` that 03-key-flows §(a) lists in the finalise response is added to the memory object then. |
| `/api/v1/shares…` | admin | M2 | Create, list and revoke share links (ADR 0020 §5) |
| `/api/v1/labels…` | admin | M2 | Print ledger (ADR 0014) |
| `GET /api/v1/app/apk` | admin | M2 | In-app APK updater: version, SHA-256, size (ADR 0021) |
| `/api/v1/app/updates/…` | admin | M2 | Signed OTA manifests and assets (Expo Updates protocol, ADR 0021). The exact paths are fixed with the OTA work; this namespace is reserved for them. |
| `/api/v1/auth…`, session cookies on `/api/v1` | admin | M2 | Browser upload page `/admin/upload` (ADR 0007, ADR 0008) |
| `GET /invite/{token}`; an `invite` field on `POST /api/v1/devices/pair`; `GET /api/v1/me` | admin | M1b | Invite links and members (ADR 0023 §2–§3) |
| The groups paths above, used as albums with `owner` and `shared_with`; per-member visibility on every `/api/v1` route | admin | M1b | Albums and visibility (ADR 0023 §4–§5). `/g/{slug}` and printing stay in M2. |

Editing (`PATCH /api/v1/memories/{id}`) and the groups paths move up to M1b as well (ADR 0023
§9).

**Removal is not in the device API, now or later.** Removing and restoring a memory, link
state changes, bulk removal by group or print batch, and device revocation are admin-UI
actions under `/admin/…` (ADR 0007). A paired phone can't do any of them.

---

## 7. Decisions recorded here

The documents were silent on these points, or disagreed. This draft decides them as follows,
keeping each one minimal:

1. The app plays memories through the **viewer plane** (`/m/<slug>/media`, no token). The
   server tells it where that is (`viewer_base_url`, derived from the request's `Host` in
   development), and memory objects carry viewer **paths**, not absolute URLs, so a host move
   needs no re-sync.
2. **The file's facts travel in `Upload-Metadata`** (sha256, recorded_at, precision,
   filename) and are validated at creation, as 03-key-flows §(a) has it. Finalise carries the
   idempotency hash and the descriptive fields (title, note). ADR 0008's "finalise accepts
   `recorded_at`" is met by finalise using the upload's declared value.
3. **Finalise checks idempotency first**, by `sha256`, before it needs the upload. A retry
   after the upload was consumed therefore still gets 200 with the same memory. A duplicate
   never changes the existing memory or its link state.
4. **Finalise is synchronous.** The app uses a read timeout of at least 10 minutes and
   retries freely. Concurrent finalises of one hash are serialised.
5. **Free-space guard:** `available_bytes = free − min_free_gb` (ADR 0022 §5, default 15 GB
   on the dev box), checked at tus creation against the declared `Upload-Length`, answered
   with 507. Never applied to `PATCH` or finalise.
6. **Upload limits:** `max_upload_gb`, default 16 GiB. Uploads expire 7 days after their
   last activity and belong to the device that created them.
7. **Device tokens:** `qmd_` + 43 base64url characters, stored as SHA-256, no expiry.
   Unauthenticated endpoints: health, pair, tus `OPTIONS`.
8. **Pairing:** `POST /api/v1/devices/pair` with the typed code normalised like a slug; one
   active code at a time; malformed input doesn't use up an attempt; one 401 answer for every
   kind of wrong code.
9. **Health is unauthenticated** and carries versions, `features` and upload capacity. Apps
   feature-detect; they never compare versions.
10. **Errors:** one JSON shape. tusd's own protocol errors are exempt and are handled by
    status code.
11. **Viewer status codes:** removed → 410 on page and bytes; unknown or mistyped → 404 with
    a friendly page; misses over the limit → 429. Media sends `Cache-Control: private,
    no-cache` and the sha256 as `ETag`. Normalised paths are served without a redirect, and
    emitted URLs use `/m/<canonical slug>`.
12. qmember sets the security headers itself, so they also hold without Caddy.
13. `title` is optional at finalise and defaults to `""`. `uploaded_by` is `"owner"` for
    every v1 upload. `backed_up_at` is in the API now and always `null` until M3.
