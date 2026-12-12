# ADR 0010: Runtime wrapper — systemd + static binary, and nothing else (revised: Compose demoted from maintained equal to documented option)

**Status:** proposed (revised 2026-08-18: the dual-wrapper decision is reversed)

> **Amended 2026-12-12 by [ADR 0022](0022-portable-host-dev-first.md) §3:** development runs from source
> (`go run`, no wrapper). Once the archive moves to a NAS, a thin container image becomes the maintained
> production wrapper there; systemd stays the documented path for plain Linux hosts.

## Context

`backend-stack.md` §9 put systemd first with a container as a documented option;
`selfhost-ops.md` §2.1 strengthened the pro-Compose case (ffmpeg pinning as a correctness
property) and the original ADR resolved it as "systemd primary, Compose maintained and
drill-tested as an equal — forever".

The revision pass reversed that. The claimed benefit was never realized: the primary path
uses distro ffmpeg anyway, so image-pinned ffmpeg protected nothing in production. The price
was permanent and large for a solo maintainer: multi-arch image builds, GHCR publishing and
digest management, Trivy/SBOM/provenance ceremony, docker-save tarballs curated into backups,
a Docker engine on every scratch box, and restore drills alternating wrappers — doubling
drill variants for the scarcest resource in the project (the owner's drill days). Supply-chain
attestation for a two-user family binary is corporate ceremony. ffmpeg drift is already
covered three other ways: CI transcode tests against a pinned ffmpeg, the ffmpeg version
recorded in each sidecar, and the fact that derived output drift is never data loss
(originals are sacred; ADR 0006).

## Decision

- **One wrapper: systemd + static Go binary** — two units of the same binary since
  2026-10-31 (`qmember-viewer` and `qmember-admin`, ADR 0009 "Process split"); the viewer unit
  gets `ReadOnlyPaths=/srv/qmember` (+ `db/` writable only for SQLite's shared-memory files), the admin unit `ProtectSystem=strict` with one
  `ReadWritePaths=/srv/qmember`; the transcode child is further confined per ADR 0006 §9),
  distro ffmpeg, stock Caddy. All host-side unit/timer files live in
  `/srv/qmember/config/host/` and are installed by `bootstrap.sh` (02 §2.2) — the wrapper is
  part of the migration unit.
- **Release artifacts: raw linux/amd64+arm64 binaries + `SHA256SUMS` + the APK.** No
  container image is built, published, or backed up. GHCR, multi-arch buildx, image Trivy
  scans, SBOM and provenance drop out of CI.
- **Compose is a documented afternoon, not a maintained artifact.** Because the binary is
  static, reads one config path, and touches one data root, writing a thin Dockerfile +
  compose file later is trivial *by construction* — the equivalence constraint survives as a
  design property (no install-time magic, no wrapper-only behaviour) rather than as a second
  maintained deliverable. A short appendix in the ops docs sketches it; build it if a future
  environment demands it, don't maintain it for 20 years first.
- Restore drills exercise the one real path (plus `bootstrap.sh` provisioning), every time.
- ffmpeg-drift mitigation stays: CI transcode tests against a pinned ffmpeg; ffmpeg version
  recorded in sidecars; distro ffmpeg majors reviewed in the monthly session; QSV output
  manually verified against goldens at each major (ADR 0006 §6).

## Consequences

- CI shrinks to build + test + `govulncheck` + secret-scan (02 §2.10); the release ritual
  copies two binaries and an APK into `var/releases/`, not image tarballs.
- The Docker engine is not a dependency of anything; scratch boxes need only systemd.
- Risk accepted: if the distro's ffmpeg ever regresses a transcode in a way CI's pinned
  ffmpeg doesn't catch, the response is pinning ffmpeg by hand or building the Compose path
  *then* — a bounded afternoon, paid at most once, instead of a 20-year standing cost.
- The corrected range-request claim from ops research is preserved: containers never affected
  range requests either way.
