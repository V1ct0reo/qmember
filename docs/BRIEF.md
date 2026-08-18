# q-memb-r — Project Brief

## Vision

A lightweight, self-hosted system for capturing and preserving **memories that don't fit
in a photo album**: video clips, audio recordings, and potentially other media.

**The core use case:** the owner creates physical photo albums. Some memories exist only
as video or audio and cannot be pasted onto a page. q-memb-r stores those media files and
generates a **QR code per memory (or per group/batch of memories)**. The QR code is printed
and glued into the album next to the related photos. Scanning it opens a shareable link
where the memory can be played back, reviewed, and downloaded.

## Scale & character

- Personal / family project. One admin (the owner), a small circle of viewers
  (family members scanning QR codes from an album — possibly decades from now).
- Lightweight over enterprise-grade. Simplicity and longevity beat feature count.
- **Long-term storage is the point.** These are irreplaceable memories. Durability,
  backup, and restore are first-class requirements, not afterthoughts.

## Required components

1. **Android app** (no iOS for now) for capturing/uploading:
   - Record video/audio in-app (camera, microphone) or upload existing files.
   - A library view to browse uploaded memories, their groups, and their QR codes.
2. **Server** (self-hosted):
   - Receives, stores, and serves media; streaming playback + download.
   - Memory grouping/batching (albums/collections).
   - Share-link + QR code generation per memory or group.
   - User and access management (owner uploads; link-holders view).
3. **Admin / configuration plane** — manage users, links, storage, settings.

## Hard requirements & constraints

- **Self-hosted** on the owner's own hardware (modest specs).
- **Hardware migration must be easy** — moving the whole system to a new box
  should be a documented, low-effort procedure.
- **Backups must be easy** — simple creation of full backup instances; a tested
  restore path. Think 3-2-1.
- **Link longevity** — printed QR codes cannot be reprinted easily; URLs they encode
  must remain stable for many years (survive migrations, domain strategy matters).
- Sensible security: transport encryption, access control on links vs. public exposure,
  protection of the admin/upload surface.

## Open topics to settle (drive the architecture work)

- Build vs. buy vs. extend: do existing self-hosted solutions (Immich, Nextcloud,
  PhotoPrism, …) already cover this, or is a thin custom layer / full custom build better?
- Technology stack for server and Android app.
- Storage layout, database choice, media transcoding (or not).
- Auth model: accounts vs. capability links (secret URL) vs. both; link expiry policy.
- Network exposure: public HTTPS vs. VPN/Tailscale vs. hybrid; routing/reverse proxy.
- Deployment & updates: GitHub repo (public or private?), CI, test coverage strategy,
  release/update process for a self-hosted single instance.

## Delivery

- Source will live in a GitHub repository (visibility undecided).
- This kickoff phase produces research, an architecture at several granularities,
  ADRs for settled decisions, and an explicit list of open questions for the owner.
