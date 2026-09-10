# ADR 0017: Monitoring — hosted external checks + dead-man switches on every job AND every ritual; no second pet server

**Status:** proposed (revised 2026-08-18: Uptime-Kuma-on-a-VPS dropped from the default
architecture; ritual tracking generalised; alert channels themselves verified; `/healthz`
moved off the public plane; domain expiry — the one unrecoverable failure — now monitored)

## Context

A monitor on the monitored host reports nothing when the host dies — and "nothing" looks
like "fine". Backups, TLS renewal, DNS drift, bit rot, mirror degradation and **domain
registration expiry** all fail silently. Prometheus/Grafana/Loki for one binary on one host
is three more daemons to patch for a graph nobody opens.

The original version had four defects the revision fixes: (1) it rejected self-hosted
observability and then self-hosted Uptime Kuma on a €4 VPS — a second Linux pet with its own
patching, auth, upgrades and backup, contradicting the project's own one-box rule (two of the
VPS's "three jobs" existed only because the VPS did); (2) it dead-manned every *scheduled*
job while the durability plan leaned on *manual* rituals with no nag at all — and made the
USB leg a silent no-op when unplugged; (3) it monitored every recoverable failure (TLS, DNS,
canary) and not the one unrecoverable one (domain expiry); (4) nothing ever verified that
alerts still arrive, and nothing forbade circular channels.

## Decision

- **No VPS in the default architecture.** External checks go to a **hosted uptime monitor**
  (same fail-safe class as Healthchecks.io): canary-slug page returns 200 with expected
  content, its small media asset fetches, TLS certificate expiry, and a **negative check**
  asserting `https://<domain>/admin` and `/healthz` return 404 publicly (alert on
  200/401/403 — exposure of the admin plane is an alert, not a discovery; see ADR 0009).
  Interaction with ADR 0007's never-404 policy: the friendly page exists **only under `/m/`
  and `/g/`**; unknown top-level paths return a genuine 404 — a catch-all 200 would blind
  this monitor and is prohibited. The VPS reappears **only** in ADR 0009's CGNAT contingency,
  where it is genuinely load-bearing and gets the full durability treatment there.
- **`/healthz` lives on the ADMIN listener only.** The detailed document (backup/scrub/drill
  ages, `fs_degraded`, hash mismatches, disk free, media counts, ritual ages,
  `domain_expires_days`, `offsite_repo_usage_pct`, `os_support_ends_days`,
  `transcode_backlog`/`transcode_failures`) is an inventory-and-reconnaissance report and a
  privacy leak (archive size and growth); it is not published to the internet. It is
  consumed by an **on-box healthcheck timer** that evaluates every assertion and pings
  Healthchecks.io success/fail — silence or failure alerts off-box, which is the dead-man
  pattern working as designed. Nothing detailed sits on the public plane.
- **Domain expiry is monitored off-box-verifiable:** the healthcheck queries RDAP
  (`rdap.verisign.com` for .com) for the registration's expiration event and feeds
  `domain_expires_days`, alerting at 120/90/60/30 days. Paired with the registrar-side
  mitigations in ADR 0002 (rolling top-up, prepaid balance, registrar lock, dual mailboxes).
- **Every manual ritual gets the drill's nag mechanism, generalised:** `qmember ritual done
  <name>` writes a timestamp under `var/rituals/`; `/healthz` exposes each as an age; the
  healthcheck asserts thresholds:
  `usb_backup_age_days` (>45) · `plain_leg_age_days` (>140) · `plain_leg_verified_age_days`
  (>400) · `envelope_verified_age_days` (>400) · `domain_confirmed_age_days` (>400) ·
  `last_verified_restore_age_days` (>400, matching the annual drill — OPEN-QUESTIONS #16) ·
  `os_support_ends_days` (<180, catches a distro past EOL happily "updating" from a dead
  pocket) · `tailscale_cert_age` (admin TLS renewal, ADR 0009). This single mechanism
  converts every "will the maintainer remember" into an alert; it is the highest-leverage
  change of the revision pass.
- **Hosted Healthchecks.io** (not self-hosted) dead-man switch on every scheduled job —
  backups, monthly check/scrub session, the on-box healthcheck itself — wrapped
  start/success/fail so half-failures surface.
- **The alert path is itself monitored:** one check is scheduled to fail deliberately each
  month (ping interval longer than its period), so a real alert traverses **both channels**
  monthly; the ritual is acknowledging it. A month without the canary alert means the
  monitoring is decorative — expired bot token, changed phone, dead free tier.
  **Channel rule:** neither alert channel may depend on the archive's domain, the home box,
  or anything self-hosted; both are third-party, one pings the phone.
- **The canary memory is synthetic** — a test tone / colour-bars clip, permanently pinned and
  documented "not a memory; do not delete". Its capability URL lives in a third-party
  monitor's config and every notification; that must never be true of a real family memory.
- **DNS-vs-WAN-IP check runs on-box** (compare authoritative A record against
  `curl -4 ifconfig.co`) and pings its own dead-man check — a dead DDNS updater alerts even
  though no second server exists. Note: since TLS renewal moved to DNS-01 (ADR 0009), a
  stale A record breaks reachability but no longer breaks certificate renewal.
- **Logs:** journald with an explicit cap (`SystemMaxUse=512M`) + Caddy access log (URIs
  hashed per ADR 0007) rotated in the data root with `roll_size`/`roll_keep` set. Log growth
  is bounded by configuration, not by hope. No Prometheus, no Grafana, no Loki.

## Consequences

- One home box, zero pet servers, and every silent-failure mode — including the maintainer
  silently stopping a ritual, and the alerts themselves rotting — becomes a notification.
- The fleet the ops budget must cover is one machine; the honest budget lives in
  `docs/ops/CALENDAR.md` (~1–1.5 h/month + one drill day/year — the old "~30 min/month"
  claim undercounted by ~2× and is retracted; overflow from an understated budget is exactly
  how rituals get silently dropped).
- Range-request behaviour is asserted continuously only in CI and at every drill, not by the
  hosted monitor (most hosted probes cannot send Range headers); accepted — the canary media
  fetch catches the serving path, and seek regressions are code regressions, caught in CI.
- If the hosted uptime monitor vanishes: playback unaffected; replace it in an afternoon —
  fail-safe class preserved.
