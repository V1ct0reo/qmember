# ADR 0023: Members, invite links and shared albums for family testing

**Status:** accepted 2026-12-13 for the direction, which is the owner's:
- the answers in §1–§4;
- the first step of §9;
- the private and overlay IP addresses in §7.

Host names over plain HTTP (§7): decided by the owner on 2026-12-13, OPEN-QUESTIONS #28
(b), private name suffixes only. The details marked *proposed* are settled in `api.md`
§3.2 and §3.8–§3.11 by the branch that builds them (M1b steps 2–3), contract first.

## Context

The owner's direction on 2026-12-13 was to try the app with the family as early as possible:
uploading, organising, browsing and viewing, on the LAN or over NetBird, without HTTPS and
without the final domain. Permanent URLs, printing and the public viewer come later, as
planned (M2, M3). The owner was asked four questions and answered:

| Question | Answer |
|---|---|
| How does a new phone get access? | **An invite link plus a per-phone token.** Not a key pair per phone. |
| What do invited family members see? | **Their own uploads, plus the albums shared with them.** Not everything. |
| Which upload path first? | **The native background uploader** (ADR 0021), not a temporary foreground upload. |
| Wireless ADB from the dev box? | No. **Development moves to another machine** after this planning step. |

Until now M1 assumed a single owner. Every paired phone acts as the owner (ADR 0007, ADR
0015). `uploaded_by` in the sidecar is always `"owner"`; it is reserved for a second
uploader (OPEN-QUESTIONS #12), which is what members now are.

## Decision

### 1. Phones keep per-device bearer tokens; invites hand them out

A phone authenticates with its own random `qmd_` token, exactly as built in M1 (api.md §2.4).
It is stored in the Android Keystore and the owner can revoke it per phone. There is no key
pair per phone and no request signing.

- **Over NetBird**, WireGuard already encrypts the plain HTTP.
- **Over a bare LAN**, someone sniffing the Wi-Fi could read a token. They could equally read
  every video, every title and the whole list, so signing requests would protect the token
  and nothing else. The real fix is TLS (M3), and over TLS a bearer token is fine.
- Members should connect over NetBird where they can. The app's server screen already
  recommends it.

### 2. Invite links

The owner invites a person from the admin page. A *proposed* shape:

- **Creation.** The owner picks a member (an existing one, or a new name) and a validity:
  7 days by default, at most 30. The server mints an invite token: `qmi_` followed by 43
  base64url characters (256 bits from `crypto/rand`).
  - It is stored as SHA-256 only and works **once**.
  - The owner can revoke it while it is open. The admin page lists open invites by member and
    expiry, and shows the token once, at creation, never again.
  - `.gitleaks.toml` gets a `qmi_` rule like the `qmd_` one.
- **The link** is `http://<admin-plane address>/invite/<token>`. The address comes from the
  configuration or from the `--admin-listen` address, never from the request's `Host`
  header (*proposed*). An owner who opens `/admin/` via `127.0.0.1` would otherwise mint links
  that send the invitee's phone to itself. The admin page refuses to make an invite whose
  address is loopback, a wildcard, or a host the app refuses over plain HTTP (§7). As built:
  the config key `admin_base_url`, else the first admin listen address (api.md §3.11). It is a small page on the
  admin plane, because the invitee's phone has to reach that plane for the API anyway. The
  page:
  - says who is invited;
  - has an **Open in Qmember** button: a custom-scheme link `qmember-dev://join?server=<origin>&invite=<token>`
    in the dev build profile and `qmember://join?…` in production, so the matching build
    opens;
  - and has a fallback: how to install the app, and the server address to type.

  Like every admin page it has no script, is `no-store` and `no-referrer`, and is
  rate-limited. The token part of the path never reaches the access log (redacted as
  slugs are on the viewer plane).
- **Why a landing page:** messengers don't make custom-scheme links clickable. Android App Links
  would open the app directly, but they need verified HTTPS on a domain.
- **The QR code.** The admin page shows the link as text (to send by messenger) and as a QR
  code, which the invitee scans with the phone's ordinary camera. The code is generated on the
  server with the encoder ADR 0014 vendors, pulled forward from M2. Generation stays on the
  server, and the APK gets no encoder.
- **Redeeming.** The app sends the invite token and its device name to the pairing endpoint,
  in place of a typed code. The answer is the same as for a code: the device token,
  `viewer_base_url`, plus the member. Like pairing, the endpoint is rate-limited, and the 401
  is uniform for a wrong, expired, used or revoked invite. `health.features` gains
  `"invites"`, so the app can tell.
- **The typed 8-character code** (ADR 0015) stays: for the owner's own phones, and as a
  fallback. The owner picks which member a code is for; the default is the owner.
- **The risk:** whoever opens a forwarded link first gets in. Against that: the link works
  once, it expires, the landing page names the invitee, and the admin page shows every new
  phone and can revoke it.

### 3. Members are people

- A **member** is a person. The owner is the first member, with the handle `owner`.
- Each member has a **handle**: lowercase `[a-z][a-z0-9-]{0,31}`, unique, immutable and
  never reused. A member also has a **display name**, which can change.
- Each phone belongs to exactly one member. Revoking a member revokes all of their phones.
- Members live in SQLite next to the devices: auth material that `reindex` keeps (ADR 0011).
  The archive's own files refer to members by handle only. Losing the database therefore loses
  display names and pairings, but never who uploaded what.
- A memory's `uploaded_by` is the uploader's handle. Sidecar v1 reserved the field for exactly
  this, so the format does not change. `qmember import` and the admin page write `owner`.
- Only the owner uses the admin page, behind the password (ADR 0007). Members use the app.

### 4. What a member sees: their own uploads, plus shared albums

- **The rule.** Through the API, a member sees a memory when either:
  - they uploaded it (`uploaded_by`, or `also_uploaded_by` from §6); or
  - it is in an album they own, or one that is shared with them.

  The owner sees every memory.
- **Where it applies:** every `/api/v1` route that names or lists memories. That covers the
  list, finalise's answer, edits and the album endpoints. A memory the member may not see
  answers 404, exactly like one that doesn't exist.
- **The viewer plane does not change.** A slug link is a capability (ADR 0007): it plays for
  whoever holds it. Visibility decides which links a member's app learns, not what a link
  opens. A member can still pass a link on outside the family; that is what a printed code
  does too.
- **Removing a memory** (its link state) stays an owner action on the admin page during this
  phase.

### 5. Albums are groups

- An album is the group of sidecar-schema §2: `groups/<ULID>/group.json`, with its own slug.
  It is pulled forward from M2 without printing.
- It gets two additive v1.x fields (sidecar-schema §4):
  - `owner`: the creator's handle;
  - `shared_with`: a list of handles.

  Membership stays in each memory's `groups` array.
- **Who may do what** (*proposed*):
  - Any member can create an album.
  - The album's owner renames it, shares and unshares it, and takes memories out.
  - A member adds **their own uploads** to any album they can see. Only the archive's owner
    adds other people's memories, so nobody can pass on a memory that was only shared with
    them.
- A group's page `/g/<slug>` and its printing stay in M2.

### 6. The same file from two members (*proposed*)

Idempotency stays archive-wide: one memory per SHA-256 (ADR 0008).

- When member B finalises bytes that member A's memory already holds, B gets 200 with that
  memory. B is added to a new additive field, `also_uploaded_by` (a list of handles), which
  makes the memory visible to B.
- B then sees A's title and note for it. That is acceptable: B has the same recording.

### 7. Plain HTTP only to private addresses

The owner suggested a LAN or NetBird address range where the server works without HTTPS.
The dev build profile and debug builds accept `http://` only when the host is one of these:

- `localhost`;
- an IP literal in `127.0.0.0/8`, `::1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`
  or `fc00::/7`;
- an IP literal in `100.64.0.0/10`, the range NetBird and other overlay networks use.

**Host names: only with a private suffix** (owner decision 2026-12-13, OPEN-QUESTIONS #28
(b)). A host name is accepted over plain HTTP only when it ends in `.local`, `.lan`,
`.home.arpa`, `.internal` or the NetBird DNS domain `.netbird.cloud`. An app can't see which
address a name resolves to before it connects; the suffix list keeps NetBird names, router
names and mDNS names working, while a link to an arbitrary internet host needs HTTPS. Any
other name, and a public IP address, needs HTTPS.

The rule covers:

- the server address the user types;
- the server address in an invite link;
- `viewer_base_url`, which in addition must have the server's own host, as in M1.

The app enforces it: `src/api/url.ts`, and the Kotlin upload module once it exists. Android's
network security config can't express address ranges. The production profile stays
HTTPS-only (M3).

### 8. Slugs and permanent URLs: unchanged, just not shown

- Every memory still gets its slug at finalise. A slug is a date plus random characters and
  does not depend on a domain (ADR 0003).
- The app plays through `viewer_base_url` plus the memory's `paths`, which works with a LAN or
  NetBird address today.
- The app does not show slugs during this phase.
- Printing, the domain and the public viewer stay in M2 and M3.
- Correcting a memory's date re-mints its slug (api.md §6). It can come early, with editing,
  because nothing has been printed yet.

### 9. Order of work (ROADMAP M1, M1b)

1. The native background upload module, and recording (M1).
   - The module needs `WAKE_LOCK` and `RECEIVE_BOOT_COMPLETED` (ADR 0021 amendment). Its pull
     request adds them to the permission ceiling, and the owner approves them by merging it.
2. Members and invites (server and app).
3. Albums and the visibility rule.
4. Browsing polish: thumbnails, and editing title, note and date.

**Until step 3 is merged, every paired phone acts as the owner and sees everything. Don't
invite family members before then.**

## Consequences

- **ADR 0007:** the admin plane's API now serves members' phones, not just the owner's. Every
  `/api/v1` route needs authorisation per member, not just authentication. The network rules
  (ADR 0009) must let members' phones reach the admin plane's port. The `/admin/` page stays
  for the owner only.
- **ADR 0015:** invites are added; the typed code is unchanged.
- **ADR 0021:** plain HTTP narrows to private addresses (§7).
- **ADR 0014:** the QR encoder arrives earlier, on the server only.
- **The sidecar format:**
  - `uploaded_by` gets the meaning it was reserved for.
  - `also_uploaded_by` is new, and so are a group's `owner` and `shared_with`. All three are
    additive v1.x changes, needing no migration.
- **OPEN-QUESTIONS #12** is decided: yes, there are other uploaders, namely invited family
  members.
- **Left to the implementing branches (in api.md, contract first):**
  - the invite and album endpoints;
  - a `GET /api/v1/me` for the member and their albums;
  - whether members may remove their own uploads;
  - the admin page's member management.
