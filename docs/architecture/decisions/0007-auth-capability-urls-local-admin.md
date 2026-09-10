# ADR 0007: Auth — capability URLs for viewers, local session admin, device tokens; revocation enforced on every byte route

**Status:** proposed (revised 2026-08-18: PIN-gated state cut from v1; link-state
enforcement moved to middleware over ALL routes; capability-scope containment rule added;
leak-response ladder written; per-link byte metering rejected in favour of a coarse alarm;
threat-vector list corrected)

## Context

A family member in 2046 will not have an account, and an external IdP is a daemon that must
outlive the archive for uploads to keep working. A printed link is effectively non-revocable —
the paper survives any server-side action — so "revocation" must be redefined.

The revision pass corrected four things. The **PIN gate** was a public `POST` login form that
four documents claimed did not exist ("GET-only public plane" was the sentence the entire
fail2ban/WAF rejection rested on); it performed memory-hard KDF work on the public listener
(an OOM lever on a modest box); a 4–6-digit PIN (13–20 bits) fails against an IPv6-equipped
guesser; and — decisive — it does nothing against the primary leak vector, which is the album
itself (both factors are on the same paper). The **link-state machine** was described as a
property of the page while four byte routes existed — the most probable security bug in this
codebase is revocation that works in the admin UI while `http.ServeContent` keeps serving
bytes. The **leak-vector list** named Referer/crawlers/logs and missed the paths that will
actually leak: messenger unfurlers, CT logs, and a legible photo of the printed label. And
the stated response to the design's own most-likely incident was fatalism ("noticing is the
only useful response") when gate/remove already existed.

## Decision

- **Viewers:** unauthenticated capability URLs (128-bit slugs, ADR 0003). Leak hygiene:
  `Referrer-Policy: no-referrer`, `X-Robots-Tag: noindex` + robots.txt, no
  OpenGraph/Twitter-card tags and no poster in page metadata (a messenger unfurl must yield a
  title-less, image-less card — unfurlers ignore robots), in-app rate limit on slug misses
  (`x/time/rate`).
- **Link states, v1: `active` / `removed` — no PIN, no gated state.** The PIN's costs (a
  public POST endpoint, KDF on the public plane, PIN hashes in every backup leg, a third
  state, admin UI) bought a defence against link-forwarding-without-PIN-relay only; it is cut.
  A gated state is addable later without changing slugs or pages; if ever added, it must ship
  with per-LINK lockout, a KDF concurrency semaphore, and its own threat statement.
  Every slug resolves forever; `removed` renders a dignified notice page. Slugs are never
  reused. **Link state is stored in the sidecar (system of record) with the DB as cache**
  (ADR 0005) — revocation survives reindex and every restore path.
- **Enforcement is a single middleware, not per-handler diligence:** one resolver in front of
  **every** `/m/` and `/g/` route (`page`, `/media`, `/original`, `/poster.jpg`, group pages)
  returns a typed allow/deny decision handlers cannot bypass. Removed means the *bytes* stop,
  not just the HTML. CI carries the full matrix — each state × each sub-route × group page
  and member listing — in the non-negotiable test list (03 flow (f)).
- **Never-404 is scoped:** the friendly unknown-slug page exists **only under `/m/` and
  `/g/`**. Unknown top-level paths return a genuine 404 — a catch-all 200 would blind the
  negative exposure monitor (ADR 0017).
- **Capability scope never expands upward:** a memory page shows its group's title as plain
  text, never a link to `/g/…` (one leaked memory link must not escalate to the whole group).
  Group pages re-evaluate each member's state independently and **omit** removed members. The
  reverse direction — one group QR exposes all members — is legitimate and now *stated*: the
  admin UI says "printing this code shares all N memories in this group" at QR-generation
  time, because printing is the irreversible step.
- **Leak response is a ladder, not a shrug** (runbook here, drilled once): alert → inspect
  access pattern → mark removed with `notice_text` → decide on reprinting. Supporting
  mechanics, cheap now and impossible to retrofit onto paper: every printed label records its
  **print batch** on the link (sidecar field), and the admin UI has **bulk remove/restore by
  group and by print batch** — a stolen QR sheet or lost album is one action, not N edits.
  "Decide sensitivity before you print" and "never print this one; keep it tailnet-only" are
  admin-UI affordances, recorded in the print checklist (ADR 0014).
- **Noticing:** one coarse alarm — total public-listener egress and requests/hour against a
  generous baseline — plus the Caddy access log for forensics. **Rejected: the per-link daily
  byte-budget subsystem** from the earlier draft (per-slug metering, thresholds, persistence)
  — a metering subsystem for an incident the coarse alarm notices at near-zero build cost;
  revisit only after a real incident proves the coarse alarm insufficient. (Enforcement
  ambitions — per-link 429s, stream caps — go with it, for the same reason.)
- **Admin:** local single-admin session auth — Argon2id (64 MB, t=3, p=2), `HttpOnly; Secure;
  SameSite=Lax` cookie with **`Path=/`, scoped by the listener**: the cookie exists only on
  the TLS-served, tailnet-bound admin listener (ADR 0009), which serves nothing but
  admin+API, so path-scoping to `/admin` (which silently broke the browser upload page's tus
  calls to `/api/v1/uploads` — v1's only ingest path) is replaced by listener-scoping.
  CSRF synchroniser token on every state change. Optional TOTP. **No OIDC/Authelia/Keycloak.**
  `/admin` is never proxied through Caddy — written prohibition.
- **Android devices:** opaque bearer tokens from the pairing flow (ADR 0015), hashed
  server-side, Android Keystore client-side, revocable per device. The app can edit
  metadata/groups but cannot delete memories or change link state — a lost phone cannot
  damage the archive. On `401` the app prompts re-pairing instead of looking broken.
- **Logging rule, stated once, covering every sink:** no full slug in the Caddy access log
  (URI field hashed/elided — verify exact filter syntax against current Caddy docs when the
  Caddyfile is written), qmember's own logs, journald, tus metadata, or error pages. Retention
  on any per-link counters is bounded. Admin-supplied titles/notes are plain text — HTML is
  never interpreted (CSP and type hardening: ADR 0006 / 02 §2.3).
- **Accepted residual vectors, so nobody "fixes" them later with expiring links** (rejected
  here, permanently, for printed codes): a legible photograph of the printed label yields the
  URL by design (the human-readable fallback is a longevity feature and caps what server-side
  controls can achieve); browser history and URL sync on viewers' phones; CT logs publish the
  domain's existence at first issuance — hostname obscurity is worth zero, entropy lives in
  the slug, and the domain **name** is therefore a privacy decision (non-identifying —
  OPEN-QUESTIONS #1).

## Consequences

- No public login form exists — **now true without exceptions** (the PIN POST is gone), so
  the fail2ban/CrowdSec/WAF rejection stands on facts. The public plane is GET-only.
- "Delete a memory" = soft removal; the removed page copy needs owner sign-off
  (OPEN-QUESTIONS #8). True erasure, if ever demanded, is a separate destructive, logged
  admin flow.
- Second-uploader support would require an uploader-identity model that the sidecar schema
  now reserves a field for (`uploaded_by` — OPEN-QUESTIONS #12).
- Rejections recorded: PIN gate (above); per-link byte metering (above); link expiry as a
  default (unchanged from the original: expiry on an unreprintable artifact is self-inflicted
  damage).
