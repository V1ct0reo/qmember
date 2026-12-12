# ADR 0009: Two-plane network exposure — public viewer plane, Tailscale-only admin plane; fail-closed binding, admin TLS, DNS-01 renewal

**Status:** proposed (revised 2026-08-18: admin plane gets TLS via `tailscale cert`;
binding is fail-closed and continuously verified; Tailscale neglect modes addressed;
public-cert renewal decoupled from the home network's inbound path; CGNAT branch made a
first-class durability case; revised 2026-10-31: viewer and admin planes run as **two
processes / two systemd units** of the same binary, so an admin bind failure can never take the
public viewer down — the viewer unit doubles as the `--viewer-only` resurrection mode,
ADR 0020)

> **Amended 2026-12-12 by [ADR 0022](0022-portable-host-dev-first.md) §4:** the private network is not
> assumed to be Tailscale (this homelab runs NetBird; OPEN-QUESTIONS #24). The fail-closed bind rule is
> unchanged. `tailscale cert`, MagicDNS and key-expiry steps below apply only if Tailscale is chosen;
> otherwise admin TLS comes from a DNS-01 certificate. In development (ADR 0022 §3) both planes run in one
> process and the admin plane speaks plain HTTP over the overlay.

## Context

The two planes have opposite requirements: a relative scanning paper in 2046 will not install
a VPN (public HTTPS is mandatory for viewers — this *is* the brief), while the admin/upload
plane is used by exactly one person and has no reason to face the internet. Path-based
protection in a proxy is one Caddyfile typo away from exposure. Cloudflare Tunnel's service
terms disclaim serving large media; Tailscale Funnel throttles and serves `*.ts.net`
hostnames.

The revision pass added four failure modes the original ignored: a plain-HTTP admin listener
makes the specified `Secure` cookie impossible and forces cleartext permission into the APK;
a bind to a tailnet IP that is not yet (or no longer) assigned can fail — and a convenience
fallback to `0.0.0.0` fails **open**; Tailscale node keys expire after ~180 days, so two
years of neglect leaves a box that serves viewers but cannot be administered; and HTTP-01
certificate renewal is a 90-day fuse wired through the router port-forward and the DDNS
script — under neglect, one router factory-reset gives every printed QR a TLS interstitial
that a relative cannot distinguish from malware.

## Decision

### Viewer plane

- Public HTTPS. Caddy on 80/443 → `127.0.0.1:8080`. Direct port-forward from the router.
  Apex A/AAAA, TTL 60 s, DDNS updater script in `/srv/qmember/config/` with its credential in
  `/etc/qmember/secrets.env` (secrets never live in the data root — 02 §2.2), on-box
  DNS-matches-WAN-IP check with a dead-man ping (ADR 0017).
- **Certificate renewal uses DNS-01, not HTTP-01.** Renewal must not depend on inbound
  port 80, the router forward, or a correct A record — the exact things that rot under
  neglect — and it keeps working under CGNAT. Honest cost: Caddy needs a provider module for
  DNS-01, which collides with the "no xcaddy custom builds" rule (02 §2.3). Resolution that
  preserves the rule: **`lego` in a systemd timer** performs DNS-01 against the registrar's
  API (scoped token, one zone — OPEN-QUESTIONS #1) and writes cert+key into
  `/srv/qmember/var/caddy/`; stock Caddy loads them via an explicit `tls <cert> <key>`
  directive. Trade accepted: TLS stops being invisible (one more timer, dead-man-switched)
  in exchange for renewal that survives a broken inbound path. The hosted monitor watches
  expiry either way (ADR 0017).

### Admin/upload plane

- Second listener bound **only** to the Tailscale address, `:8081`. Admin routes are absent
  from the public mux entirely. SSH key-only, tailnet-bound.
- **Fail-closed binding is an invariant:** the listener binds to the explicitly configured
  address or the process exits non-zero — **no wildcard fallback, ever**. Unit:
  `After=tailscaled.service` plus a bounded bind-retry loop; a config without an explicit
  admin bind address refuses to start (unit-tested). A cold boot before tailscaled assigns
  the address must produce a loud failure, not a LAN/internet-exposed login form.
- **Continuously verified, not once at migration:** the hosted monitor's negative check
  asserts `/admin` and `/healthz` return 404 from the internet, permanently (ADR 0017).
- **Admin TLS via `tailscale cert`:** Let's Encrypt certificate for the node's MagicDNS name,
  renewed by a systemd timer (dead-man-switched). Consequences that make everything else
  honest: the `Secure` session cookie works as specified (ADR 0007); the APK keeps
  `cleartextTrafficPermitted=false` (with a runtime-configured server URL, a per-domain
  cleartext exception is impossible, so plain HTTP would have weakened the whole app's
  network policy); the app gets a stable `https://<node>.<tailnet>.ts.net` base URL instead
  of a raw 100.x address. The MagicDNS machine name is published to CT logs at issuance —
  it must be **non-identifying** (no family name), same rule as the domain
  (OPEN-QUESTIONS #1).
- **Tailscale neglect-proofing:** key expiry **disabled** for the server node in the console
  (a provisioning step and an annual drill check — a silent key expiry otherwise drops the
  box off the tailnet with re-auth requiring console access that is now unreachable);
  Tailscale account 2FA; **ACLs restrict :8081 and SSH to tagged owner devices** — the
  tailnet is not uniformly trusted (a future TV or a compromised family laptop is on it).
- **Break-glass path exists and is written down:** sshd also listens on the LAN interface at
  a fixed address (key-only), and the physical-console root password is in the succession
  envelope (ADR 0019) — losing the tailnet, or the SSO account it hangs off, must never
  strand administration entirely. Plain-WireGuard fallback: one static peer config
  (server key + owner laptop) stored in `/srv/qmember/config/host/` and the password manager;
  installing it is `wg-quick up` — "Tailscale is replaceable" is thereby a runbook, not an
  assertion.

### Process split — the viewer never shares a fate with the admin plane (added 2026-10-31)

The review round found that the fail-closed bind above, in one process that also served the
public listener, meant a missing tailnet address *exited the whole process* and took every
printed QR down with it — contradicting 01-context's "Tailscale fail-safe, playback
unaffected". Fixed by construction:

- **`qmember-viewer.service`** runs `qmember serve --plane=viewer`: binds `127.0.0.1:8080`
  only, has **no** `After=tailscaled.service`, holds no secrets, does not run ingest or
  ffmpeg, and opens SQLite **read-only**. It serves `/m/`, `/g/`, `/s/`, `/c` and `/`.
- **`qmember-admin.service`** runs `qmember serve --plane=admin`: the fail-closed tailnet bind,
  ingest, transcode, QR rendering, admin UI, API, `/healthz`. A bind failure exits *this*
  unit non-zero; systemd restarts it with backoff and the on-box healthcheck alarms
  (`admin_plane_up`) — the viewer keeps serving throughout.
- **Revocation stays correct across the split:** the viewer resolves slug → directory through
  the read-only index, but reads the **`link_state` decision from the sidecar on every
  request** (a tiny, page-cache-hot file; the sidecar is the system of record, ADR 0005).
  No link state is cached in the viewer process, so "removed in the admin UI, still served
  by the viewer" cannot happen. Shares (`/S/`) are read from SQLite read-only per request.
  CI runs the ADR 0007 link-state matrix against the split deployment.
- **Read-only SQLite needs care:** a WAL-mode database can be opened read-only only if its
  `-wal`/`-shm` files exist or can be created (SQLite's documented read-only WAL rule), and
  a cleanly stopped admin unit deletes them — exactly the situation the split is for. So the
  viewer opens `file:…?mode=ro` with `ReadWritePaths=/srv/qmember/db` (only so SQLite can
  create the shared-memory files; the database itself is never written by the viewer), the
  admin unit sets persistent WAL, and **if the index cannot be opened for any reason the
  viewer falls back to the sidecar-built slug map** described next (shares are then
  unavailable, printed codes are not). Verify the exact behaviour against the SQLite version
  vendored at implementation time; the fallback makes it non-critical either way.
- **`qmember serve --viewer-only --data <dir>`** is the same viewer plane with no DB present:
  it builds the slug map from sidecars at startup and needs no secrets, no Tailscale, no
  ffmpeg and no config beyond the data path and a listen address. It is the resurrection
  path in `docs/ops/RESURRECTION.md` and is exercised by a CI cold-start test (sidecars only,
  fresh everything else → a printed slug serves with the right bytes and link state).

### CGNAT contingency — first-class, not a parenthesis

First check WAN IP vs `curl -4 ifconfig.co` (`100.64.0.0/10` ⇒ CGNAT); then **prefer buying
a public IPv4** — it deletes a permanent 20-year third-party dependency and is likely the
cheapest durability purchase available (OPEN-QUESTIONS #2). Only if unavoidable: a small VPS
with WireGuard initiated from home, **TCP passthrough + PROXY protocol** — the VPS never
terminates TLS and never sees plaintext media. If this branch is taken, the VPS is in the
printed-QR path for decades and is treated accordingly: unattended-upgrades + reboot window
on the VPS; WireGuard configs in `/srv/qmember/config/host/` so the relay is rebuildable; a
written "VPS died — rebuild the relay in 30 minutes" runbook; DNS then points at the VPS, so
replacement is a 60 s-TTL DNS event; a dead-man ping from the home box **through the relay**
distinguishes relay death from home-box death; the VPS joins the tailnet and may host the
hosted-monitor-class checks and an optional `rest-server --append-only` metadata repo.
Cloudflare Tunnel acceptable only as a temporary bridge, never the permanent path printed
paper depends on.

## Consequences

- Uploading from the phone requires the Tailscale app (battery-optimisation-exempt); the app
  treats unreachability as "queued", never as failure. Best security-per-inconvenience trade
  in the project.
- The public attack surface is GET requests for unguessable URLs — and with the PIN endpoint
  cut (ADR 0007), that sentence is now true without asterisks; the fail2ban/CrowdSec/WAF
  category stays correctly out of scope.
- Two extra timers (lego renewal, tailscale cert renewal), both dead-man-switched — the price
  of removing the router and the DDNS script from the certificate path.
- No standing VPS in the default architecture (ADR 0017); it exists only when CGNAT forces
  it, with its costs stated instead of hidden.
