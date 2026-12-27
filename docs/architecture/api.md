# Qmember — HTTP API v1: the contract between server and app

**Status:** draft for M1, with the M1b additions for members, invite links, albums and the
visibility rule (2026-12-13). This is the one contract between the Go server and the
Android app ([ADR 0004](decisions/0004-go-single-static-binary.md), "Independence from the
app"). Neither side imports the other's code, so the app may rely on what is written here and
on nothing else. It becomes an OpenAPI file once the endpoints exist; until then this text is
authoritative and the server's tests check it. The files behind it are frozen in
[`sidecar-schema.md`](sidecar-schema.md) (v1).

MUST, SHOULD and MAY are used as in RFC 2119. Examples use `dev.example.invalid` for the
development box, `example.invalid` for a future public domain, and slugs from the ADR 0003
test vectors.

Scope: ROADMAP M1 ("Dev skeleton") and M1b steps 2–3 ("Family testing": members, invite links,
albums and the visibility rule, ADR 0023). Paths that later milestones need are reserved in
§6, not specified.

---

## 1. Planes, and how the app reaches them

### 1.1 Two planes, two listeners (ADR 0009)

| Plane | Serves | Auth | Development (M1) | Production (M3, informative) |
|---|---|---|---|---|
| **viewer** | `/`, `/c`, `/m/{slug}` + `/media`, `/original`, `/poster.jpg`, `/thumb.jpg`, `/g/{slug}`, `/static/…`, `/robots.txt` (§4). Reserved: `/s/…` (§6). | None. Capability URLs, GET and HEAD only. | Port **8780** on the dev box's LAN and NetBird addresses (ADR 0022 §3, §5). Plain HTTP. | `https://example.invalid`, Caddy → `127.0.0.1`. |
| **admin** | `/api/v1/…` (this document, §3). Also `/invite/{token}` (the invite landing page, §3.11), `/admin/…` (HTML admin UI, session cookie) and `/healthz` (ops, ADR 0017); the last two are not part of this contract. | Device bearer token (§2.4); a few endpoints need none. | Port **8781** on the explicitly configured private address(es) only, fail-closed, never a wildcard (ADR 0009, ADR 0022 §4). Plain HTTP over the overlay. | `https://admin.example.invalid`, resolving to the overlay address (ADR 0021, ADR 0022 §4). |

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
  host** (ADR 0021, ADR 0022 §4). From M1b the host must also be a private one (ADR 0023 §7;
  OPEN-QUESTIONS #28, decided (b)):
  - `localhost`, or an IP literal in `127.0.0.0/8`, `::1`, `10.0.0.0/8`, `172.16.0.0/12`,
    `192.168.0.0/16`, `fc00::/7` or `100.64.0.0/10` (the range NetBird and other overlay
    networks use);
  - or a host name that ends in one of the private suffixes `.local`, `.lan`, `.home.arpa`,
    `.internal` or `.netbird.cloud` (NetBird's default DNS domain).

  Any other name, and any public IP address, needs HTTPS. The app enforces the rule for the
  address the user types, for the server address in an invite link (§3.11) and for
  `viewer_base_url`. The server only avoids minting invite links that the app would refuse
  (§3.11).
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
- JSON request bodies are limited to 64 KiB (413 `too_large`); 1 MiB on `/me/sheet`,
  `/labels/render`, `/prints/render` and `/prints`, whose 200 labels with their words don't
  fit into less.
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
| 401 | `invite_invalid` | Pairing with an invite (§3.2): the invite is wrong, malformed, expired, used or revoked, or its member was revoked. | Tell the user the invite no longer works, and to ask the owner for a new one. |
| 403 | `forbidden` | The caller can see the album or memory but may not make this change (§3.10). | Permanent for this request. Don't retry it unchanged. |
| 404 | `not_found` | Unknown route or resource, or one the caller may not see (§3.9). The two answers are identical. | Permanent. |
| 404 | `upload_not_found` | Finalise, or tus `HEAD`/`PATCH`/`DELETE`: the upload is unknown, expired, cancelled, already finalised or belongs to another device. | Create a new upload from scratch. |
| 405 | `method_not_allowed` | Wrong method for the path. | Permanent (a bug). |
| 409 | `upload_incomplete` | Finalise before all bytes arrived. `details.offset`, `details.length`. | `HEAD`, resume `PATCH`, finalise again. |
| 409 | `not_backed_up` | Printing while the print gate is on (§3.16). `details.ids`. | Permanent until the next backup. Say so. |
| 409 | `conflict` | Recording a print whose slugs have changed since it was rendered (§3.16). `details.ids`. | Render again and print that. |
| 409 | `task_off` | Search by meaning, faces or drafting is switched off (§3.17). | Say so; the owner can switch it on. |
| 409 | `no_picture` | A title was asked for a memory without a still picture (§3.17). | Permanent for this memory. |
| 413 | `too_large` | `Upload-Length` above `max_upload_bytes` (`details.max_upload_bytes`), or a JSON body above its limit (§2.1). | Permanent for this file. Tell the user. |
| 422 | `hash_mismatch` | Finalise: the bytes the server received don't hash to the declared SHA-256. `details.declared`, `details.received`. **The server has deleted the upload.** | Upload once more from scratch. If it fails again, mark the item failed and keep the local copy. |
| 422 | `unsupported_media` | Finalise: the ffprobe type gate rejected the file. `details.reason` (§3.4). **The server has deleted the upload.** | Permanent. Tell the user this file type isn't accepted. |
| 422 | `unsafe_label` | Printing a label with a `problem` (§3.14, §3.16). `details.index`, `details.problem`. | Permanent for this look. Let the user change it. |
| 429 | `rate_limited` | Too many requests. `Retry-After` gives seconds. | Wait, then retry. |
| 500 | `internal` | Server fault. | Retry with backoff. Every endpoint is safe to retry, except that a retried `POST /api/v1/groups` may create a second album (§3.10). |
| 503 | `unavailable` | The server is starting or rebuilding its index. `Retry-After` gives seconds. | Retry later. |
| 503 | `processing_unavailable` | The processing service doesn't answer (§3.17). It may be off at any time. | Say so. Everything else works. |
| 503 | `processing_failed` | The service answered with an error (§3.17). `message` says what. | Show it; try later. |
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
- **Scope:** a device can upload, finalise, list, and organise albums within the rules of
  §3.10. It cannot delete a memory or change a link state (ADR 0007); no endpoint for either
  exists in the device API.
- **Members (M1b, ADR 0023 §3).** Every device belongs to exactly one member, a person
  (§3.8). The member is fixed when the device pairs: by the invite (§3.11), or by the owner's
  choice when they create a typed code. What a request may see and do is decided per member
  (§3.9, §3.10), not per device. Revoking a member revokes all of their devices: the next
  request of each gets 401 `unauthenticated`.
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
  earlier development build reports fewer (the first slice reports `[]`). An M1b server adds
  `"invites"` (pairing with an invite, §3.2, §3.11), `"members"` (`/me` and `/members`, §3.8)
  and `"albums"` (the album endpoints and the visibility rule, §3.9, §3.10). A server that
  accepts photos lists `"images"`, and one that accepts documents lists `"documents"`
  (ADR 0024; the whitelist is sidecar-schema §1.2). Names reserved
  for later milestones: `groups`, `qr`, `shares`, `app_updates`, `apk_updates`.
  ADR 0025 adds `"memory_edit"` (§3.12), `"posters"` (§3.13), `"shelves"` (`shelf` albums and
  finalise's `groups`, §3.10, §3.4) and `"labels"` (§3.14–§3.16).
  ADR 0026 adds `"album_ids"` (an album's `id` from the app, §3.10).
  ADR 0027 adds `"ai"` (§3.17): the server has a processing service configured. The service may
  still be off at any moment, which §3.17 says how to see.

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
`error.code`, `details.reason` of `unsupported_media`, and a member's `role`.

### 2.7 Rate limits and logging

- `POST /api/v1/devices/pair` is rate-limited per client address (ADR 0015), with one limit
  for codes and invites together. So is the invite landing page `GET /invite/{token}`
  (§3.11). The viewer plane rate-limits slug misses (§4.1). Other endpoints have no rate
  limit. Exceeding a limit gives 429 with `Retry-After`.
- **Logging (ADR 0007, ADR 0021):** the server never logs device tokens, invite tokens, pairing codes,
  `Upload-Metadata` values, or full slugs. Viewer access-log paths are redacted after path
  cleaning: every segment after an `m`, `g` or `s` segment is elided except `media`,
  `original`, `poster.jpg` and `thumb.jpg`, and any segment that normalises to a slug or holds a code-like
  run (12 or more letters and digits including a digit) is masked wherever it appears. Query
  strings (`/c?code=`) are never logged. On the admin plane, the path of an invite landing page is
  logged as `/invite/…`, and any path segment that holds a `qmi_` or `qmd_` token is masked.
  The app logs no slug, token or hostname.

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
| `PATCH` | `/api/v1/memories/{id}` | bearer | Write on the back: title, note, date, people, tags (§3.12) |
| `POST` | `/api/v1/labels/render` | bearer | Draw labels (§3.14) |
| `GET`, `PUT` | `/api/v1/me/sheet` | bearer | The caller's sheet in progress (§3.15) |
| `POST` | `/api/v1/prints/render` | bearer | The page to hand to the printer (§3.16) |
| `GET`, `POST` | `/api/v1/prints` | bearer | Earlier prints; record one (§3.16) |
| `PATCH` | `/api/v1/prints/{id}` | bearer | Change a print's note (§3.16) |
| `GET` | `/api/v1/prints/{id}/html` | bearer | The same page again (§3.16) |
| `GET` | `/api/v1/ai` | bearer | What is processed, by which models, how far it is (§3.17) |
| `PUT` | `/api/v1/ai/settings` | bearer, owner | Switches and models (§3.17) |
| `PUT` | `/api/v1/ai/me` | bearer | The caller's own switch for faces (§3.17) |
| `GET` | `/api/v1/ai/search` | bearer | Search by meaning (§3.17) |
| `GET`, `POST` | `/api/v1/ai/people` | bearer | Faces in groups; say who somebody is (§3.17) |
| `DELETE` | `/api/v1/ai/people/{id}` | bearer | Take a name back (§3.17) |
| `GET`, `POST` | `/api/v1/memories/{id}/drafts` | bearer | Drafted titles; ask for some (§3.17) |
| `PUT` | `/api/v1/memories/{id}/drafts/{draft_id}/verdict` | bearer | Accept or dismiss one (§3.17) |
| `GET` | `/api/v1/me` | bearer | The caller's member and device (§3.8) |
| `GET` | `/api/v1/members` | bearer | The active members, for sharing (§3.8) |
| `GET` | `/api/v1/groups` | bearer | The albums the caller can see (§3.10) |
| `POST` | `/api/v1/groups` | bearer | Create an album (§3.10) |
| `GET` | `/api/v1/groups/{id}` | bearer | One album (§3.10) |
| `PATCH` | `/api/v1/groups/{id}` | bearer | Rename, describe, share (§3.10) |
| `PUT` | `/api/v1/groups/{id}/memories/{memory_id}` | bearer | Put a memory into an album (§3.10) |
| `DELETE` | `/api/v1/groups/{id}/memories/{memory_id}` | bearer | Take a memory out of an album (§3.10) |

All of them are on the admin plane. So is the invite landing page `GET /invite/{token}`
(§3.11), which is an HTML page for a person, not an API endpoint. Any other path under `/api/v1/` answers 404 `not_found`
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
| `printing` | With the feature `labels`: `{"gate": "backup"\|"off", "permanent": false}`. `gate` is the config's `print_gate` (ADR 0025). `permanent` is true only when `viewer_base_url` is configured with `https://`; otherwise the app says that printed codes are for trying out. |
| `uploads.accepting` | `available_bytes > 0`. When `false`, the app shows "server is out of space" as a queued state. |

The app warns **before** uploading when a file is larger than `max_upload_bytes`, or than
`available_bytes` (ADR 0008: warn before a 97%-failed upload).

This is not `/healthz`. That is the detailed operations document (ADR 0017), also on the
admin plane, and the app never calls it.

### 3.2 `POST /api/v1/devices/pair`

**Admin side (not part of this contract):** on request, the admin page shows a pairing code:
8 Crockford base32 characters (40 bits from `crypto/rand`), displayed as `XXXX-XXXX`, valid
for 10 minutes, single-use, invalidated after 5 failed attempts. Only one code is active at a
time; creating a new one invalidates the old (ADR 0015). From M1b the owner picks the member
the code is for (default: the owner); the device that redeems it belongs to that member.

No auth; rate-limited.

**Request**

```json
{ "code": "ABCD-EFGH", "device_name": "Pixel 8" }
```

or, with an invite (§3.11; feature `invites`):

```json
{ "invite": "qmi_<43 base64url characters>", "device_name": "Pixel 8" }
```

| Field | Req | Meaning |
|---|---|---|
| `invite` | ✔ unless `code` | The invite token from the invite link (§3.11), as received. Exactly one of `code` and `invite` is sent: both, or neither, is 400 `invalid_request` (`details.field` is `"invite"` for both, `"code"` for neither). A string that is not a working invite, for whatever reason, is 401 `invite_invalid`. An invite is used up by the first pairing that redeems it, also when two requests race for it. |
| `code` | ✔ unless `invite` | As typed. The server normalises it like a slug: uppercase, remove hyphens and spaces, map `O`→`0` and `I`/`L`→`1`. If the result isn't exactly 8 Crockford symbols, the answer is 400 `invalid_request`, and the attempt doesn't count. |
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
  "viewer_base_url": "http://dev.example.invalid:8780",
  "member": { "handle": "anna", "display_name": "Anna", "role": "member" }
}
```

`member` (M1b) is the member the new device belongs to (§3.8): the invite's member, or for a
typed code the member the owner chose, by default the owner.

The app stores the token (§2.4) and the device ID. It then calls health for the versions and
features.

**Errors:** 400 `invalid_request`; 401 `pairing_code_invalid` (one answer for wrong, expired,
used and exhausted codes and for "no active code", so the endpoint reveals nothing); 401 `invite_invalid` (one answer for a wrong, malformed, expired, used or revoked invite, and for
an invite whose member was revoked); 429 `rate_limited`. Every well-formed wrong attempt
counts against the active code's 5 attempts; an invite attempt never touches the code.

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

| `groups` | – | Feature `shelves`. Album IDs, at most 20: the memory is put into each, by the rules of §3.10, also when the answer is 200. IDs that name no album the caller can see are ignored, so an album that went away never blocks an upload. |

The date comes from the upload's `recorded_at` and `recorded_at_precision` (§3.3), not from
this body.

**What the server does, in this order** (the order is part of the contract):

1. Validate the body. Fails with 400 `invalid_request`.
2. **Idempotency:** if a memory with this `sha256` already exists, answer **200** with that
   memory, unchanged, with one exception (M1b, ADR 0023 §6): when the caller's member is
   neither its `uploaded_by` nor in its `also_uploaded_by`, the member is added to
   `also_uploaded_by` first, sidecar first and index second like every sidecar write. That
   makes the memory visible to them (§3.9), with its title and note. The index is asked first; when it has no row for the hash, the sidecars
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
6. Type gate: the signature check, then ffprobe (ADR 0006 §3, ADR 0024; the whitelist is
   sidecar-schema §1.2): 422 `unsupported_media`. The upload is deleted. `details.reason` is
   `unrecognised` (nothing can identify the file), `container_not_allowed` (a format that
   isn't on the whitelist, such as a BMP, an SVG or a ZIP archive), or `no_audio_or_video`
   (a media file with no audio stream and no video stream other than cover art).
7. Ingest with the fsync ordering of ADR 0005, mint the slug from `recorded_at` at its
   precision (ADR 0003; sidecar-schema §1.1), write the sidecar last, update the index and
   `INDEX.csv`. Ingest finishes even when the client has gone away meanwhile. The new
   memory's `uploaded_by` is the handle of the caller's member.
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

The memory object is specified in §3.6; its `groups` lists only the albums the caller can see
(§3.9). **201 and 200 both mean "the archive has these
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

- **Every memory the caller can see (§3.9), removed ones included.** For the owner that is
  every memory in the archive. No pagination, no filters, no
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
| `kind` | string | always | `video`, `audio`, `image` or `document` (the last two from ADR 0024, with the features `images` and `documents`). Extensible: an unknown kind is shown as "unsupported type" and not played. |
| `content_type` | string | always | MIME type of the original, from the probe. |
| `title` | string | always | May be `""`. |
| `title_origin` | object | optional | `{"model", "at", "changed"?}`: the title began as a draft of this model (§3.17). Gone once somebody writes the title by hand. |
| `note` | string | optional | |
| `recorded_at` | string or null | always | `null` exactly when the precision is `unknown`. |
| `recorded_at_precision` | string | always | Show the date at this precision. Extensible: show an unknown value at year precision. |
| `date_label`, `people`, `tags`, `note_by`, `place`, `source`, `owner_note` | | optional | As in the sidecar. The first four are set by §3.12. |
| `poster` | object or null | with `posters` | `{"width": 4032, "height": 3024}`, the original's size as shown; `null` when there is no still picture (§3.13). |
| `duration_seconds` | number | optional | From ffprobe. |
| `size_bytes` | integer | always | |
| `sha256` | string | always | Lowercase hex. |
| `original_filename` | string | optional | Owner-only in the sidecar, so the owner's app may show it. |
| `ingested_at` | string | always | |
| `uploaded_by` | string | always | The handle of the member who uploaded it (§3.8). `"owner"` for the owner's uploads, for `qmember import` and for every memory from before M1b. |
| `also_uploaded_by` | array of string | optional | Handles of other members who finalised the same bytes later (§3.4 step 2). Omitted when empty. |
| `groups` | array of string | always | IDs of the albums (§3.10) that hold the memory **and that the caller can see** (§3.9). `[]` when none. |
| `link_state` | object | always | `{state, changed_at, notice_text?}`, as in the sidecar. Extensible: **an unknown `state` is treated like `removed`**, i.e. not playable. |
| `backed_up_at` | string or null | always | When the memory was first in a successful offsite backup. **Always `null` until backups exist (M3).** The app offers deleting its local copy only when this is set, and only on explicit user action (ADR 0013, ADR 0021). |
| `paths` | object | always | Viewer paths, relative to `viewer_base_url`: `page`, `media`, `original` (§3.7), and `poster` and `thumb` when `poster` isn't null. |

Not exposed: `schema`, `original_file`, `probed_container`, `derivative` and `print_batches`
(server internals or later features).

### 3.7 Playing a memory

- **URL:** `viewer_base_url` + `paths.media`, e.g.
  `http://dev.example.invalid:8780/m/20261212-7Q2M9XHP4RT0M/media`. Use `expo-video` for
  `kind: video` and `expo-audio` for `kind: audio`. Show an inline `kind: image` with
  React Native's `Image`. Open an inline `kind: document` (PDF, plain text) in the phone's
  browser. A type that isn't inline (HEIC, office files) has only `paths.original`, the
  download (§4.5).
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

### 3.8 Members: `GET /api/v1/me` and `GET /api/v1/members`

Feature `members`. A member is a person (ADR 0023 §3), and every device belongs to exactly
one member (§2.4). The owner is the first member.

**The member object**

```json
{ "handle": "anna", "display_name": "Anna", "role": "member" }
```

| Field | Type | Meaning |
|---|---|---|
| `handle` | string | `[a-z][a-z0-9-]{0,31}`. Unique, immutable and never reused, not even after the member is revoked. The archive's own files name members by handle only (`uploaded_by`, `also_uploaded_by`, an album's `owner` and `shared_with`). The archive's owner is always `owner`. |
| `display_name` | string | Plain text, 1 to 64 characters. The owner can change it. Show it rather than the handle where there is room. |
| `role` | string | `owner` for exactly one member, the handle `owner`; `member` for everyone else. Extensible: treat an unknown role like `member`. |

#### `GET /api/v1/me`

Bearer auth. **200**

```json
{
  "member": { "handle": "anna", "display_name": "Anna", "role": "member" },
  "device": {
    "id": "01M9NAMB64H3M6P0R2S8T4V5W7",
    "name": "Pixel 8",
    "paired_at": "2026-12-12T15:31:07+01:00"
  }
}
```

`device` is the calling device, with the fields of the pairing response (§3.2). **Errors:**
401 `unauthenticated`.

#### `GET /api/v1/members`

Bearer auth. **200**

```json
{
  "members": [
    { "handle": "owner", "display_name": "Owner", "role": "owner" },
    { "handle": "anna", "display_name": "Anna", "role": "member" }
  ]
}
```

- The **active** members: a revoked member is omitted. In the order they were created, so
  the owner comes first.
- The app offers them when the user shares an album (§3.10). Every member may call it: the
  family's names are not secret within the family.
- **Errors:** 401 `unauthenticated`.

Members are created, renamed and revoked on the admin page (`/admin/`, the owner only), or
created with `qmember admin invite`. The device API has no endpoint for that.

### 3.9 Visibility: what a member sees (ADR 0023 §4)

A memory is **visible** to the caller when the caller's member

- has the role `owner`: the owner sees every memory; or
- is its `uploaded_by`, or is in its `also_uploaded_by`; or
- can see an album that holds it.

An album (§3.10) is visible to the caller when the caller's member has the role `owner`, is
the album's `owner`, or is in its `shared_with`.

The rule applies to every `/api/v1` route that names or lists memories or albums:

- `GET /api/v1/memories` lists the visible memories only (§3.5).
- Finalise answers with the memory it made or found (§3.4). A member who finalises bytes that
  are already in the archive becomes one of its uploaders, so the answer is always visible.
- A memory object's `groups` lists the visible albums only (§3.6).
- The album endpoints (§3.10) answer **404 `not_found`** for an album or a memory the caller
  can't see, exactly as for one that doesn't exist. **403 `forbidden`** means the caller can
  see it but may not make that change.

The viewer plane does not change (ADR 0023 §4): a slug link plays for whoever holds it.
Visibility decides which links a member's app learns, not what a link opens.

A server without the `albums` feature has no visibility rule: every paired device acts as the
owner (ADR 0023 §9).

### 3.10 Albums: `/api/v1/groups` (ADR 0023 §5)

Feature `albums`. An album is a group of sidecar-schema §2 (`groups/<ULID>/group.json`) with
two v1.x fields, `owner` and `shared_with`. Which memories are in it is recorded in each
memory's `groups` array, not in the album. The slug is
minted at creation and does not change later; its page is §4.10, printing it §3.16.

**The album object**

```json
{
  "id": "01M9QBZ3K4D7N8P2R5S6T9V0WX",
  "slug": "20261213-2VB5DNH6AWH0D",
  "title": "Christmas 2026",
  "description": "The whole family at Grandma's.",
  "owner": "anna",
  "shared_with": ["ben"],
  "created_at": "2026-12-13T18:02:41+01:00",
  "memory_ids": ["01M9NB4PXRV8N2QK4R7T1W9XAB"],
  "link_state": { "state": "active", "changed_at": "2026-12-13T18:02:41+01:00" }
}
```

| Field | Type | Present | Meaning |
|---|---|---|---|
| `id` | string | always | ULID. Stable forever, the app's key. |
| `slug` | string | always | The album's own canonical slug (sidecar-schema §2), minted at creation with the creation date. The M1b app doesn't show it. |
| `title` | string | always | Plain text, 1 to 200 characters. |
| `description` | string | optional | Plain text, at most 4000 characters. |
| `shelf` | boolean | optional | `true` for an album that stands for a real one on the shelf (ADR 0025). |
| `source_id` | string | optional | The shared album a shelf album was made from. |
| `owner` | string | always | The handle of the member who created it. |
| `shared_with` | array of string | always | Handles of the members it is shared with, sorted, without duplicates and without the album's `owner`. `[]` when it isn't shared. |
| `created_at` | string | always | |
| `memory_ids` | array of string | always | The IDs of the memories in it, in display order (sidecar-schema §2): the group's `order` first, then the others by `recorded_at` (unknown dates last), then by `id`. Whoever can see the album can see each of them (§3.9). |
| `link_state` | object | always | `{state, changed_at, notice_text?}`, as for memories (§3.6). Always `active` in M1b. |

**Who may do what**

| Action | Allowed for |
|---|---|
| See it (`GET`, and in the list) | The archive's owner, the album's owner, and the members in `shared_with`. |
| Create one (`POST`) | Every member. The creator becomes the album's `owner`. |
| Rename, describe, share and unshare (`PATCH`) | The album's owner and the archive's owner. |
| Put a memory in (`PUT`) | Whoever can see the album, for a memory they uploaded (`uploaded_by` or `also_uploaded_by`). The archive's owner, for any memory. |
| Take a memory out (`DELETE`) | The album's owner and the archive's owner. |

So nobody can pass on a memory that was only shared with them. Deleting an album is not part
of M1b.

Every album route checks in this order: an album the caller can't see, 404; a memory the
caller can't see, 404; a change the caller may not make, 403 `forbidden`; then the body,
400 `invalid_request`. An `{id}` or `{memory_id}` that isn't a ULID is 404.

The server writes a membership change to the memory's sidecar (`groups`) and an album change
to `group.json`, each time sidecar first and index second (ADR 0005). After a membership
change the memory's `groups` (§3.6) changes too; the app reads the list (§3.5) again, or
updates its mirror from the answer.

#### `GET /api/v1/groups`

Bearer auth. **200**

```json
{ "count": 1, "groups": [ { "id": "01M9QBZ3K4D7N8P2R5S6T9V0WX", "…": "…" } ] }
```

The albums the caller can see, as album objects, ordered by `id` (creation order). `count`
equals the array's length. Full list, no pagination, like §3.5. **Errors:** 401.

#### `POST /api/v1/groups`

Bearer auth. **Request**

```json
{ "title": "Christmas 2026", "description": "The whole family at Grandma's." }
```

| Field | Req | Meaning |
|---|---|---|
| `title` | ✔ | Plain text, 1 to 200 characters after surrounding white space is removed. |
| `description` | – | Plain text, at most 4000 characters. |
| `shelf` | – | `true` makes a shelf album. Fixed from then on. |
| `source_id` | – | With `shelf`: an album the caller can see, else 400 `invalid_request` (`source_id`). |
| `id` | – | Feature `album_ids`. A ULID the app made for the new album (ADR 0026 §7). It makes the call repeatable: if the caller already owns an album with this ID, the answer is **200** with that album, unchanged. An ID that is somebody else's album, or no ULID, is 400 `invalid_request` (`id`). |

**201** `{"group": <album>}`, with `owner` the caller's member, `shared_with` `[]` and
`memory_ids` `[]`. Without `id`, every call creates a new album: the app sends it once per tap
of the user. With `id`, the upload module sends it before finalise, as often as it takes, so
files can be shared into a new album while the server is out of reach. A server without
`album_ids` ignores the field and would make a new album each time, so the app only sends it
when the feature is there.
**Errors:** 400 `invalid_request` (`details.field`); 401.

#### `GET /api/v1/groups/{id}`

Bearer auth. **200** `{"group": <album>}`. **Errors:** 401; 404.

#### `PATCH /api/v1/groups/{id}`

Bearer auth. **Request:** any of these fields; absent or `null` ones stay as they are.

```json
{ "title": "Christmas 2026 at Grandma's", "shared_with": ["ben", "carla"] }
```

| Field | Meaning |
|---|---|
| `title` | As for creation; it can't be emptied. |
| `description` | As for creation. `""` removes the description. |
| `shared_with` | Replaces the whole list. The server drops duplicates and the album owner's own handle, and sorts it. Every handle must name a member who exists (a revoked member's handle is accepted; that member has no working device). Anything else is 400 `invalid_request` with `details.field` `"shared_with"`. |

**200** `{"group": <album>}`. **Errors:** 400; 401; 403 `forbidden` (not the album's owner
or the archive's owner); 404.

#### `PUT /api/v1/groups/{id}/memories/{memory_id}`

Bearer auth, no body. Puts the memory into the album. Idempotent: if it is already in, nothing
changes and the answer is the same. **200** `{"group": <album>}`. **Errors:** 401; 403
`forbidden` (a member's memory that the caller didn't upload); 404.

#### `DELETE /api/v1/groups/{id}/memories/{memory_id}`

Bearer auth. Takes the memory out of the album; the memory itself stays in the archive.
Idempotent: a memory that isn't in the album gives the same answer. **200**
`{"group": <album>}`. **Errors:** 401; 403 `forbidden` (not the album's owner or the
archive's owner); 404.

### 3.11 Invite links (ADR 0023 §2)

Feature `invites`. The owner invites a person from the admin page, or with `qmember admin
invite <handle>` on the server. An invite is for one member and works once.

- **The token:** `qmi_` followed by 43 base64url characters (32 bytes from `crypto/rand`). The
  server stores only its SHA-256 and shows the token once, at creation, as a link and as a QR
  code. It is valid for 7 days by default, at most 30. The owner can revoke an open invite;
  revoking the member ends their open invites too.
- **The link:** `<admin base>/invite/<token>`, for example
  `http://dev.example.invalid:8781/invite/qmi_<43 characters>`. The admin base is the config's
  `admin_base_url`, or else the admin plane's first listen address (`admin_listen` or
  `--admin-listen`, with the port it bound), never a request's `Host` header. The server
  refuses to mint an invite, and the admin page and the CLI say why, when that base's host is:
  - a loopback address, `localhost` or a wildcard address: the invitee's phone would try to
    reach itself;
  - over plain `http://`, a host the app refuses (§1.2): a public IP address, or a name without
    one of the private suffixes.

#### `GET /invite/{token}`: the landing page

On the admin plane, because the invitee's phone has to reach that plane for the API anyway.
HTML for a person; the app never calls it. `GET` and `HEAD`; other methods get 405.

- **An open invite: 200**, a page that names the invitee (their display name) and who invited
  them, with:
  - an **Open in Qmember** link to
    `<scheme>://join?server=<admin base, percent-encoded>&invite=<token>`. The scheme is the
    config's `invite_app_scheme`: `qmember-dev` by default during M1b, which the dev build
    registers; `qmember` for production builds;
  - a fallback: how to get the app, then open the link again on the phone; and the server
    address to type, with a pairing code from the owner.
- **Anything else: 404**, one friendly "this invite no longer works" page, the same for an
  unknown, malformed, expired, used or revoked invite and for a revoked member.
- Opening the page does not use the invite up; pairing does (§3.2).
- Like every admin page: no script (`Content-Security-Policy`), `Cache-Control: no-store`,
  `X-Content-Type-Options: nosniff`, `X-Robots-Tag: noindex`. Unlike them,
  `Referrer-Policy: no-referrer`: the token is in the URL and the page posts no form. The
  other admin pages send `same-origin`, because under `no-referrer` a browser sends
  `Origin: null` with their form POSTs, and over plain HTTP to a LAN or overlay address no
  `Sec-Fetch-Site` either, so the cross-origin check would refuse every login.
  Rate-limited per client address: over the limit, 429 with `Retry-After` and a short page.
  The token never reaches the access log (§2.7).

**The app's part:** it receives `server` and `invite` from the deep link, applies the
plain-HTTP rule of §1.2 to `server`, calls health (§3.1), and pairs with
`{"invite": "<token>", "device_name": "…"}` (§3.2).

### 3.12 `PATCH /api/v1/memories/{id}`: writing on the back (ADR 0025)

Feature `memory_edit`. Bearer auth. **Whoever can see the memory (§3.9) may change it.** Any of
these fields; absent or `null` ones stay as they are.

```json
{ "title": "Low tide", "note": "Four jumpers, in July.",
  "recorded_at": "1987-06-01T00:00:00+02:00", "recorded_at_precision": "month",
  "date_label": "Summer 1987", "people": ["Elsa", "Karl"], "tags": ["lake"] }
```

| Field | Meaning |
|---|---|
| `title` | At most 200 characters. `""` makes it untitled. |
| `note` | At most 4000 characters. `""` removes it. When it changes, the server sets `note_by` to the caller's handle (and removes it with the note). |
| `recorded_at`, `recorded_at_precision`, `date_label` | The date, always as a whole: sending `recorded_at_precision` replaces all three. `recorded_at` as in §3.3 (absent exactly with `unknown`), `date_label` at most 100 characters, absent or `""` for none. `recorded_at` or `date_label` without the precision is 400 `invalid_request` (`recorded_at_precision`). |
| `people` | Replaces the list: at most 50 names of 1 to 100 characters, duplicates dropped, order kept. |
| `tags` | Replaces the list: at most 50 of 1 to 60 characters, lower-cased, duplicates dropped. |

**200** `{"memory": <memory>}`. If the slug's date part changes and the memory was never printed,
the server mints a new slug (ADR 0003): `slug` and `paths` in the answer are new and the old
address answers 404. A printed memory keeps its slug. Nothing is written when nothing changes.
**Errors:** 400; 401; 404.

### 3.13 Posters

Feature `posters`. For photos and videos the server makes two JPEGs without metadata, shortly after
finalise: `paths.poster` (longest side at most 1600 px) and `paths.thumb` (at most 640 px),
served by the viewer plane (§4.9). Until they exist, and for everything without a picture,
`poster` is `null`: the app shows the kind instead and never loads originals into a list.

### 3.14 `POST /api/v1/labels/render`: drawing labels

Feature `labels` (ADR 0014, ADR 0025). Bearer auth. The server draws every label; the app shows
the SVG and never makes a code itself.

```json
{ "labels": [ { "target": { "scope": "memory", "id": "01M9…" }, "title": "The bicycle", "line": "He was twelve.",
                "format": "pocket", "look": { "…": "…" } } ] }
```

1 to 48 labels. `target.scope` is `memory` or `group`; a target the caller can't see is 404.
`title` absent means the target's own title, `""` none; at most 200 characters. `line` at most 200.

| Format | Millimetres | |
|---|---|---|
| `pocket`, `mini`, `square`, `roll` | 50 × 76, 46 × 62, 62 × 62, 50 × 30 | one label on photo or label paper |
| `a4-24`, `a4-12`, `a4-8` | 47.5 × 46, 63.3 × 69, 95 × 69 | an A4 page of 4 × 6, 3 × 4 or 2 × 4 |

**The look.** Every field optional; the default in bold.

| Field | Values |
|---|---|
| `template` | A name the app gives it, at most 40 characters; not interpreted. |
| `dots` | **`square`**, `soft`, `round` |
| `eyes` | **`square`**, `round`, `circle` |
| `icon` | **`""`**, `heart`, `flower`, `note`, `play`, `star` |
| `ink`, `paper` | `#rrggbb`, or `decade`: the deep and the wash colour of the target's decade. **`#2b1f26`**, **`#ffffff`** |
| `frame` | **`none`**, `line`, `stitch`, `soft`, `band` |
| `font` | **`sans`**, `serif` |
| `layout` | **`auto`**, `side`, `stack`, `only` (the code without words) |
| `size` | 0 to 1, from 17 mm to what the format allows. **0.75** |
| `radius` | 0 to 5 mm. **2** |
| `show_date`, `show_code` | **`true`** each: the date line; the address and the slug to type |

**200**

```json
{ "labels": [ { "svg": "<svg …>", "width_mm": 50, "height_mm": 76, "code_mm": 32, "module_mm": 0.78, "problem": null } ] }
```

- In the order asked. `svg` is self-contained: a `viewBox` in millimetres, text as outlines, only
  `path`, `rect`, `g`, `circle` and presentation attributes; no script, no reference, no font.
- `problem`: `null`, `"contrast"` (under 4.5:1, or the ink lighter than the paper) or
  `"too_small"` (a module under 0.4 mm). Such a label is drawn but can't be printed.
- When words don't fit, the code shrinks to 20 mm, then the lettering, then the code to 17 mm, then
  the words end in "…". The code never shrinks for words so far that a module falls under 0.4 mm.
- 400 `invalid_request` (`viewer_base_url`) when the viewer's address can't be put into a code: an
  IPv6 literal, or a base with a path, which upper-casing would break. The same on `/prints`.
- **Errors:** 400 `invalid_request` (`details.field`, e.g. `labels[0].look.ink`); 401; 404.

### 3.15 `/api/v1/me/sheet`: the sheet in progress

Feature `labels`. One per member, the same on all of their phones. `GET` and `PUT` both answer **200**:

```json
{ "items": [ { "target": { "scope": "memory", "id": "01M9…" }, "title": "…", "line": "…", "shelf_id": "01M9…" } ],
  "format": "a4-12", "look": { "…": "…" }, "paper": "pocket", "last_look": { "…": "…" } }
```

`title`, `line` and `shelf_id` are optional, with the meanings of §3.14 and §3.16. `look` is the
sheet's one look and `null` while it is empty; `last_look` is the look this person used last, `null`
at first; `paper` is the format they last printed one label on. `PUT` replaces the whole; at most 200 items, a target only once. A
new member gets an empty sheet with `a4-12` and `pocket`. Items the caller can no longer see
are left out. The sheet is kept in SQLite only: losing it loses a list, never a memory.

### 3.16 Prints (the ledger, ADR 0014 and 0025)

Feature `labels`. Three steps: get the page, let Android print it, record it when the person says it came out.

**`POST /api/v1/prints/render`** `{"items": […], "format": "a4-12", "look": {…}}`, items as in §3.15,
1 to 200. **200** `{"html": "<!doctype html>…", "slugs": ["…"], "pages": 1}`: one self-contained page with
`@page` sizes in millimetres. `slugs` are the codes in it, in the items' order. **Errors:** 400; 404 for a target;
409 `not_backed_up` with `details.ids` when the gate is on (ADR 0014: nothing is printed before it
is in the offsite backup); 422 `unsafe_label` with `details.index` and `details.problem`.

**`POST /api/v1/prints`**: the same body plus `slugs` as received, optional `note` (at most 500
characters) and `shelf_id`. The same checks, then the server freezes the slugs (`print_batches`), writes
the labels and the page, and puts memories into the shelf album named by the item's `shelf_id`,
or else the print's, where §3.10 allows it (others are skipped). **201** `{"print": <print>}`.
409 `conflict` when a slug has changed since: render again. Repeating the request records a second print.

**The print object** `{"id", "printed_at", "printed_by", "note"?, "format", "look", "items": [{"target": {"scope","id","slug"}, "title"?, "line"?, "shelf_id"?}]}`.

**`GET /api/v1/prints`** `{"count", "prints"}`, newest first: the prints that hold something the caller
can see, with only those items. A memory "has a code" when it is in one of them.
**`PATCH /api/v1/prints/{id}`** `{"note"?, "shelf_id"?}`: whoever printed it, or the archive's owner; others 403.
`""` removes either. `shelf_id` is the print's: items that name one themselves keep it. A new one puts
the memories into that album as above. In every answer an item's `shelf_id` is its own or else the
print's, and is left out when the caller can't see that album.
**`GET /api/v1/prints/{id}/html`** `{"html"}`: the stored page, to print it again; records nothing.
404 unless the caller can see every item.

### 3.17 Processing: search by meaning, faces, drafted titles (ADR 0026 §5, ADR 0027)

Feature `ai`: the server's config names a processing service (`ai_url`). Without one these
routes don't exist. Three tasks, `embed`, `faces` and `describe`, each with a switch, a model in
use and models that are compared with it. **Everything is off until the archive's owner switches it
on**, and faces also need the member whose upload it is. Every answer obeys §3.9; removed
memories are in none.

#### `GET /api/v1/ai`

```json
{
  "reachable": true,
  "gpu": {"name": "NVIDIA GeForce RTX 3060 Laptop GPU", "total_mb": 6144, "used_mb": 910},
  "measured_on": "…",
  "settings": {
    "embed":    {"on": true,  "model": "siglip2-base", "compare": ["siglip2-so400m"]},
    "faces":    {"on": false, "model": "yunet-sface", "compare": []},
    "describe": {"on": true,  "model": "qwen3.5-4b", "compare": []},
    "language": "en"
  },
  "may_change": true, "my_faces": false,
  "pictures": 38, "face_pictures": 0, "waiting_drafts": 0,
  "models": [{
    "id": "siglip2-base", "task": "embed", "name": "SigLIP 2 base", "licence": "Apache-2.0",
    "needs_gb": 2, "note": "…", "version": "dedd1e35", "installed": true,
    "measured": {"…": "…"},
    "done": 38, "failed": 0, "median_ms": 9, "drafts": 0, "picked": 0
  }]
}
```

`reachable: false` comes with `gpu: null` and no models. `pictures` is how many memories there are
to look at, `face_pictures` how many of them for faces: `done` of a model runs towards it.
`median_ms` is the model's own time per picture here. `drafts` and `picked` count the titles a
model drafted and those somebody took. `measured` is the benchmark that came with the service, on the
machine `measured_on`; its content may change, and the app shows what it knows of it.

#### `PUT /api/v1/ai/settings`: the owner only, others 403

The body is `settings` as above, as a whole; the answer is that of `GET /api/v1/ai`. `compare` holds
at most 6 models. Models in use or compared look at every picture, in the background; what they
found stays when another one is chosen. `language` is `en` or `de`, for drafted titles.

#### `PUT /api/v1/ai/me` `{"faces": true}`

Whether faces may be found in what the caller uploaded. `false`, also at first. If several members
uploaded the same bytes, all of them must agree. Switching it off **deletes** the faces found in the
caller's uploads. Names already written on the back of a memory stay. The answer is that of `GET /api/v1/ai`.

#### `GET /api/v1/ai/search?q=…&model=…&limit=…`

What fits the words best comes first, in any language the model knows. `like=<memory id>` instead
of `q` finds what looks similar to a memory. `model` must be in use or compared; `limit` is 1 to 200,
default 60.

**200** `{"model", "searched": 38, "mean": 0.01, "encode_ms": 41, "search_ms": 0.2, "results": [{"memory_id", "score"}]}`.
A search always finds something: the least bad comes last. `mean` is the mean score of all pictures compared,
about that of one that has nothing to do with the words; the app stops where results come closer to it
than to the best. `score` is comparable within one answer
only, never between models. The words are not logged.
**Errors:** 400; 404 (`like`); 409 `task_off`; 503.

#### `GET /api/v1/ai/people?model=…&max_distance=…&min_faces=…`

The faces in the memories the caller can see, in groups that look like one person, the largest first.
`max_distance` (0.1 to 1, default: the model's own) is how different two faces of one person may look,
`min_faces` (1 to 20, default 3) how many it takes for a group.

**200** `{"model", "max_distance", "min_faces", "faces": 120, "pictures": 71, "unsure": 14, "conflicts": 2,
"groups": [{"person": {"id", "name"} or null, "faces": [{"id", "memory_id", "box": [x, y, w, h], "score"}]}]}`.
`box` is in parts (0 to 1) of the still picture. The first face is the most typical one. `unsure` faces
are in no group. `conflicts` counts faces that share a group with another face of the same picture:
always a mistake, so it compares models without anybody checking. A face's `id` lasts until its memory
is looked at again.

#### `POST /api/v1/ai/people` `{"name": "Elsa", "faces": ["<face id>", …]}`

Says who these faces are. A name that exists (in any case) is that person, so naming two groups the
same merges them; a face that belonged to somebody else moves. The name is also added to `people` on the back of
each memory. **200** `{"person", "memories": [<memory>]}`. **`DELETE /api/v1/ai/people/{id}`** takes
the name back from the faces and the `people` of the memories the caller can see: 204. Elsewhere it stays.

#### `POST /api/v1/memories/{id}/drafts`

```json
{"models": ["qwen3.5-4b", "qwen3.5-9b"], "language": "de", "longest": 1024, "temperature": 0.3,
 "facts": true, "device": "cuda"}
```

Asks for one title per model, at most 6. Every field is optional; without `models` the one in use
writes it. `longest` is the picture's longer side as the model sees it (256 to 1600). `facts` (default
true) tells the model the date, people, place and albums the caller can see. `device: "cpu"` is for
comparing with a machine without a graphics card.

**202** with the list of `GET`, at once: a large model takes a minute. The app asks again until no draft is
`waiting` or `running`. What was waiting when the server stopped is gone.
**Errors:** 400; 404; 409 `task_off`, `no_picture`; 429 (more than 50 waiting); 503.

#### `GET /api/v1/memories/{id}/drafts`

`{"drafts": [{"id", "memory_id", "model", "state", "language", "longest", "facts_used", "asked_at",
"title", "description", "tags", "version", "device", "ms", "load_ms", "memory_mb", "on_gpu",
"prompt_version", "error"?, "decided_by"?}]}`, the newest first. `state`: `waiting`, `running`,
`open`, `accepted`, `changed`, `dismissed` or `failed` (with `error`); extensible. The words and
numbers are there from `open` on. `on_gpu` is the part of the model that fitted on the card, 0 to 1.

#### `PUT /api/v1/memories/{id}/drafts/{draft_id}/verdict` `{"state": "accepted", "title"?}`

`accepted` writes the title, or the `title` sent when somebody changed it (the draft's state is then
`changed`), with `title_origin`. `dismissed` only notes it. Nothing a model drafted is saved to a
memory in any other way. **200** `{"memory"}`.

---

## 4. Viewer routes (HTML and bytes)

The viewer plane is what printed codes and browsers reach. It is not called by API clients,
except for playback (§3.7). Every route the viewer serves is GET and HEAD; any other method
on a served route gets 405 with `Allow: GET, HEAD`. A path the viewer does not serve gets 404
for every method (§4.8).

### 4.1 Normalisation before routing (ADR 0003; tested in CI)

Go's `ServeMux` matches path literals byte for byte, so the server normalises **before** mux
dispatch. For a path whose first segment is `m` or `g` in any case (`g` since ADR 0025,
§4.10; `/s/` share tokens are 25 characters and get their own rule in M2, ADR 0020 §5):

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
5. Lowercase the sub-route segment: `media`, `original`, `poster.jpg` or `thumb.jpg` under
   `/m/`, none under `/g/`. One trailing `/` is ignored. Any other sub-route is a plain 404.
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
  - an album: 303 to `/g/<canonical slug>` (§4.10).
- `/c` resolves memory and group slugs only, never share tokens (ADR 0020 §4).
- Misses count against the miss rate limit. The `code` value is never logged.

### 4.5 `GET /m/{slug}`: the memory page

The link state is read from the sidecar on **every** request and never cached (ADR 0009).

| Situation | Status | Body |
|---|---|---|
| `active` | 200 | HTML: title (the date if the title is empty), date at its precision or `date_label`, `note`, `people`, `place`, duration; `<video controls preload="metadata">` or `<audio controls preload="metadata">` with `src="/m/<slug>/media"`, an `<img src="/m/<slug>/media">` for an inline image, or a link to `/m/<slug>/media` for an inline document; a download link to `/m/<slug>/original`. Fields are shown per the visibility rule (sidecar-schema §1.3). |
| `removed`, or an unknown state | 410 | The dignified notice page with `notice_text` (or a default text). No player and no link to bytes. |
| Unknown slug | 404 | Friendly "unknown code" page. Counts as a miss. |
| Bad check character and unknown | 404 | Friendly "looks mistyped" page. Counts as a miss. |

A memory is **inline** only if its `kind` and `content_type` are a row of the sidecar-schema
§1.2 whitelist marked inline: every video and audio type; JPEG, PNG, WebP, GIF and AVIF
images; PDF and plain-text documents (ADR 0024). Otherwise the page shows no player, says
what kind of file it is where it knows, `/m/{slug}/media` answers a plain 404 that does not
count as a miss, and only `/original` is offered, as `application/octet-stream` (ADR 0006:
nothing outside the probed whitelist is ever served inline). HEIC photos and office files
are on the whitelist but not inline.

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

### 4.9 `GET /m/{slug}/poster.jpg` and `/thumb.jpg`

The still pictures of §3.13, `image/jpeg`, with the rules of `/media` (§4.6): link state read per
request, 410 when removed, `Cache-Control: private, no-cache`, a strong `ETag`. 404 without
counting a miss when the memory has none.

### 4.10 `GET /g/{slug}`: the album page (ADR 0025)

What an album's code opens. 200, HTML, no script: title, description, the span of dates, and
every **active** memory in it in display order, each as its thumbnail (or its kind and title)
linking to its own `/m/` page. It is evaluated on every request, so memories added later
appear and removed ones disappear without a trace. The album's own `link_state` guards it like a
memory's (410, 404, miss limits). `/c` answers 303 to it. No sub-routes.

### 4.8 Everything else on the viewer plane

- `GET /static/<file>`: the stylesheet, the icons and other static assets, `Cache-Control: public,
  max-age=86400`.
- `GET /robots.txt`: `User-agent: *` and `Disallow: /`.
- Any other path, including `/api/…`, `/admin/…` and `/healthz`, is a **genuine 404** with a
  plain body, for every HTTP method. The friendly pages exist only under `/m/`, `/c` and `/g/` (and `/s/` from M2), so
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
| `GET /s/{token}` and `/s/{token}/media`, `/original`, `/poster.jpg` | viewer | M2 | Share links (ADR 0020 §5) |
| Deleting a group, sealing and printing it, its link-state changes | admin | M2 | Groups (03-key-flows §(b)). The album endpoints themselves are §3.10 (M1b). |
| `GET /api/v1/memories/{id}` | admin | M2 | Single memory, if needed |
| `GET /api/v1/links/{slug}/qr.svg`, `/qr.png` | admin | M2 | The one QR encoder (ADR 0014). The `qr_url` that 03-key-flows §(a) lists in the finalise response is added to the memory object then. |
| `/api/v1/shares…` | admin | M2 | Create, list and revoke share links (ADR 0020 §5) |
| `GET /api/v1/app/apk` | admin | M2 | In-app APK updater: version, SHA-256, size (ADR 0021) |
| `/api/v1/app/updates/…` | admin | M2 | Signed OTA manifests and assets (Expo Updates protocol, ADR 0021). The exact paths are fixed with the OTA work; this namespace is reserved for them. |
| `/api/v1/auth…`, session cookies on `/api/v1` | admin | M2 | Browser upload page `/admin/upload` (ADR 0007, ADR 0008) |

Editing, posters, the album page and labels are specified since ADR 0025 (§3.12–§3.16, §4.9,
§4.10). Invite links,
members, albums and the visibility rule (M1b steps 2 and 3) are specified in §3.8–§3.11.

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
13. `title` is optional at finalise and defaults to `""`. `uploaded_by` is the uploader's
    member handle (`"owner"` for every M1 upload). `backed_up_at` is in the API now and always
    `null` until M3.
14. **Members (M1b):** each device keeps its own bearer token and belongs to one member. A
    member's handle is immutable and never reused. Revoking a member revokes their devices
    on the next request. `GET /api/v1/me` and `GET /api/v1/members` (active members) exist
    for the app; managing members is admin-page work.
15. **Invites:** `qmi_` tokens, stored hashed, single use also under concurrency, 7 days by
    default and at most 30, revocable. They are redeemed on the pairing endpoint, with the
    pairing rate limit and one 401 `invite_invalid` for every failure. The landing page is
    on the admin plane. The link's address comes from `admin_base_url` or the admin listen
    address, never from `Host`; loopback, wildcard and hosts the app would refuse over plain
    HTTP are refused when the invite is made. The deep-link scheme is `invite_app_scheme`.
16. **Visibility:** what a member can't see answers exactly like what doesn't exist (404).
    `403 forbidden` is only for a visible album or memory that the caller may not change.
17. **Albums are groups** with `owner` and `shared_with` (v1.x fields), the slug minted at
    creation with that day's date. `PATCH` replaces `shared_with` as a whole; `PUT` and
    `DELETE` of a membership are idempotent and answer with the album.
18. **The same bytes from a second member:** 200 with the existing memory, and the member is
    added to `also_uploaded_by` (ADR 0023 §6).
19. **Plain HTTP to host names** (OPEN-QUESTIONS #28 (b)): only with a private suffix,
    `.local`, `.lan`, `.home.arpa`, `.internal` or `.netbird.cloud`. The app enforces it; the
    server refuses to mint invite links that break it.
20. **Writing on the back** is open to everyone who can see a memory (ADR 0025). `note_by` is set by
    the server, never by the client. The date is replaced as a whole.
21. **Labels** are drawn by the server only, as one SVG for preview and print alike. A print is
    recorded after the person confirms it, with the slugs it carried; it freezes them.
22. **Processing** is optional and off at first (ADR 0027). What a model found is never shown as a fact
    somebody wrote, and is saved to a memory only when somebody accepts it. Faces need the consent of
    the member who uploaded the picture.
