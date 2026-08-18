# ADR 0001: Build a thin custom layer; do not adopt, extend, or buy

**Status:** proposed

## Context

The brief asks whether Immich, Nextcloud(+Memories), PhotoPrism, etc. already cover the use
case. `research/existing-solutions.md` surveyed the field. Two criteria discriminate: audio as
a first-class asset, and ownership of the share-link URL scheme. Every photo-app candidate
fails the first (Immich explicitly out-of-scope, issue #374; PhotoPrism/Ente same data model;
Nextcloud has `.m4a` friction and a file-list share page). All of them fail the second: a
printed QR is a promise about a URL, and adopting `/share/<key>` or `/s/<token>` welds paper
to a third party's routing table and release treadmill (Immich broke majors in 2026; Nextcloud
requires 3 sequential majors/year). SaaS QR-memory vendors have lifetimes shorter than an
album's. The genuinely custom part is small: resolver + sidecar reader + player page + range
serving + QR generation + minimal upload API.

## Decision

Build a thin custom layer that owns the domain, the slug namespace, the on-disk JSON
manifests, the public player page, the admin plane, and the Android uploader. Reuse boring
parts: filesystem, SQLite (index only), Caddy, ffmpeg, tus, restic/rsync, Tailscale, systemd.
Refuse any third-party application in the QR → media path.

(Revision pass 2026-08-18: the earlier allowance for copyparty as an "optional tailnet-only
emergency file browser" is withdrawn — "optional" software becomes permanently installed and
patched, it has a sharing-code CVE history, and the emergency it hedged is already covered by
SSH/SFTP over a tree deliberately designed to be human-readable. The emergency browser is
`sshfs` plus any file manager; it needs zero extra patching.)

## Consequences

- We own a small (low-thousands LOC) codebase forever — accepted; it is smaller than the
  permanent upgrade treadmill of any adopted platform.
- Recovery in 2046 is "copy the folder, run the binary", or failing that, a file manager.
- No feature windfalls (face search, ML, timelines). Out of scope by design.
- The bus factor stays with the owner either way; this minimizes what the bus factor covers.
