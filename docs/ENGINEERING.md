# Qmember — Engineering practices

**Status:** proposed, 2026-08-18. This document covers *how the project is built and run*:
GitHub workflow, CI, test-coverage policy, release/update process, versioning, and schema
migration policy. It does not re-specify what CI must test — that list is already frozen in
`docs/architecture/02-containers.md` §2.10 and `docs/architecture/03-key-flows.md` §(f); this
document links to it and adds what those documents don't cover (repo mechanics, coverage
philosophy, version numbering).

This is a **solo-maintainer project**. Every practice below is chosen to be sustainable by one
person indefinitely, not to look like a team process. Where a team convention (PR review,
release trains, coverage gates) doesn't earn its cost for one person, it's cut and the reason
is stated.

---

## 1. Branch strategy

**Trunk-based on `main`.** (The local `master` branch was renamed to `main` on 2026-12-12.)
Planning work lives on `plan/*` branches and reaches `main` as one pull request once its
decisions are settled. Implementation happens on separate short-lived branches cut from
`main` after that.

- No long-lived feature branches. Branches are short-lived (hours to a few days), one per
  logical change, deleted on merge.
- Even solo, **use pull requests** for anything beyond a typo fix — not for review (there's no
  reviewer), but because GitHub's required-status-checks and branch-protection machinery only
  attaches to PRs. A PR from a personal branch, merged by the same person once CI is green, is
  the mechanism that makes "CI must pass" enforceable rather than a habit.
- No merge commits noise: squash-merge PRs into `main`, one commit per logical change.
- Direct pushes to `main` are blocked by branch protection (see §6). This is not about trust —
  it's about making it structurally impossible to skip CI on the archive's own codebase, the
  same "mechanical, not willpower" argument the ADRs make about secret scanning.

## 2. CI

**Two toolchains, two jobs.** The server is Go, the app is Expo/React Native in TypeScript
with one local Kotlin module (ADR 0021); they build, test, and lint independently in separate
GitHub Actions jobs (`.github/workflows/server.yml`, `.github/workflows/app.yml`) with
separate dependency caches, triggered on every push and PR. There is no reason to couple their pipelines, and coupling them
would mean an Android toolchain bump can block a server-only release.

**One contract job joins them, and only for the contract.** Each side's tests check it against
[`api.md`](architecture/api.md) alone, so both could agree with their own reading of it and
still disagree with each other. A third workflow, `.github/workflows/contract.yml` (job
`contract`, every push and PR), runs `scripts/contract-test.sh`: it builds the server, starts
`qmember serve --plane=all` on a temporary data root on free `127.0.0.1` ports, pairs with a
code from the admin CLI, and runs `app/src/api/__tests__/contract.live.test.ts`, the app's
real, unchanged client, against it: health, pairing, a tus upload in two `PATCH`es with `HEAD`
in between, finalise and its idempotent retry, the list, playback with a `Range` request on the
viewer plane, and the §2.2 error shape. The script fails when any test is skipped, and the
archive the upload made must pass `qmember verify`. Run it locally the same way (it needs Go,
Node with `npm ci` done in `app/`, and ffmpeg). `server.yml` and `app.yml` stay independent; a
contract failure means fixing whichever side deviates from `api.md`, or `api.md` itself.

**What CI actually checks is not repeated here** — the full, binding list of non-negotiable
tests (golden QR decode-and-route, uppercase-path routing, link-state × route matrix,
ingest crash-ordering, ffprobe type-whitelist rejection, `reindex`-from-sidecars preserving
link state, migration tests against every released schema fixture, transcode tests against a
CI-pinned ffmpeg, `ARCHIVE-README.txt` existence + version check, APK dependency-allowlist,
`govulncheck`, secret scanning + push protection) lives in
[`02-containers.md` §2.10](architecture/02-containers.md) and
[`03-key-flows.md` §(f)](architecture/03-key-flows.md). Treat every item in that list as a
required status check from the day its feature lands — the roadmap (`docs/ROADMAP.md`)
sequences when each one first exists.

**Lint:** `go vet` + `staticcheck` for the server (both cheap, both catch real bugs, neither
needs configuration debates), plus `govulncheck`. For the app, `tsc --noEmit` is the lint for
now; Android Lint and `ktlint` join for the Kotlin module once CI builds an APK. The app job
also runs the permission-ceiling check and the dependency allowlist (ADR 0021). No custom linter rules
beyond what ships with these tools — inventing a house style is a maintenance cost with no
payoff for a one-person repo.

**Fixtures never touch the real domain.** Test fixtures use `example.invalid`; the real domain
is runtime config, never a compiled default, never checked into `testdata/`. This is enforced
by the golden QR test's fixture choice and by gitleaks — both already specified upstream.

## 3. Test-coverage expectations, per component

No global coverage percentage gate. A coverage number that must stay above N% invites either
padding (tests that assert nothing, written to move the number) or gaming (excluding files from
the report). Instead, coverage is **reported, not gated**, and depth is set per component by
what actually protects the archive:

| Component | Expectation | Why |
|---|---|---|
| `server/internal/ingest`, `server/internal/slug`, `server/internal/linkstate`, `server/internal/sidecar`, `server/migrations` | **High, close to exhaustive.** Every failure mode named in the ADRs (crash mid-ingest, checksum mismatch, link-state bypass, forward migration failure) needs a test that fails today if the behavior regresses. | This code decides whether a memory is durably stored and whether a revoked link actually stops serving bytes — the two failure modes that are unrecoverable or embarrassing respectively. |
| HTTP handlers (`server/internal/admin`, route wiring) | Integration tests via `httptest` against the **real mux**, not mocked routing. | The link-state × route matrix and the golden QR test both require exercising the actual routing table — a mocked handler test would pass while the real route was still wrong. |
| Admin UI templates (`server/web/`) | Smoke-render only: each template renders without panicking, given representative data. No pixel/visual testing. | The admin UI has exactly one user. Visual regressions are caught by using it, not by a snapshot suite. |
| Transcode pipeline | Tests run against the CI-pinned ffmpeg version; software x264 is the canonical verified path (QSV/VAAPI verified manually per ffmpeg major, since CI runners don't have the hardware). | Matches the architecture's own split between the automatically verifiable path and the one that needs real hardware. |
| App: API client (`app/src/api/`), permission ceiling, dependency allowlist | Jest unit tests against the contract in `api.md` (mocked `fetch`), each guard with a negative test; plus the live contract test against a real server (§2). | The client is the app's half of the one contract; the two checks are the ADR 0021 security invariants. |
| App: native upload module (Kotlin), its queue state machine, the ADR 0008 resume test | Required, specific, not a coverage percentage: MockWebServer test for mid-PATCH disconnect resuming at the correct offset with a matching hash; migration tests for its queue database. | This is the one app-side behavior the architecture calls out by name as a required test. |
| App: screens, instrumentation/UI tests | **None targeted.** | An emulator-based UI test suite is a maintenance tax without a team to keep it green; the app "holds no unique state" (ADR 0013) so a UI bug is an inconvenience, not a data-loss risk. Manual testing on a real device before each release is the check. |

If a bug ships despite this policy, the fix is: add the specific regression test that would
have caught it, not raise a global percentage target.

## 4. Release process

**Versioning — three independent numbers, because they change for different reasons and
conflating them would hide that:**

1. **Release/binary version** — a semver git tag (`vMAJOR.MINOR.PATCH`) on the `qmember`
   binary and, separately, on the Android app (`versionName`/`versionCode`). Bumped on every
   release.
2. **API version** — `v1` in the URL path (`/api/v1/...`), published by `/api/v1/health` per
   the app's own display requirement (ADR 0013: "the app displays both versions for future
   debugging"). Changes only on a breaking API contract change, which should be rare — the API
   surface is ~15 endpoints between one server and one client the maintainer controls both
   ends of.
3. **Schema version** — the `PRAGMA user_version` integer (ADR 0012). Bumped only by a
   migration-bearing release; unrelated to the release tag's number.

**The project-specific rule that ties the release tag to the printed-URL promise:** `v0.x.y`
for everything before the first real QR code is printed and glued into an album (M3 in
`docs/ROADMAP.md`). At that moment, tag `v1.0.0` — this is not a feature-completeness claim,
it's a statement that the URL contract (ADR 0002/0003) is now frozen against real, unfixable
paper, and every release from then on must honor it. Pre-1.0, the URL scheme itself is still
allowed to change if a defect is found; post-1.0, it is not — a breaking slug/route change
after `v1.0.0` would be a bug, never a planned migration.

**Release artifacts** (per `02-containers.md` §2.10, `03-key-flows.md` §(f)): raw
linux/amd64+arm64 binaries + `SHA256SUMS` + APK + `mapping.txt` + **`qmember-src.tar.gz`**
(`git archive` of the tag with `vendor/`, plus `BUILD.txt`; CI builds it offline before
publishing — ADR 0011, added 2026-10-31). No container images (ADR 0010). The release ritual
on the server copies these into `var/releases/` so a restore — or a rebuild in 2040 — never
needs internet access or GitHub; keep the last two releases there.

**Every release that bumps `PRAGMA user_version` must state the exact rollback command (old
binary + `pre-<ver>.db`) in its release notes.** This is an ADR 0012 requirement, not a
suggestion — make it a literal checklist item in the release template so it can't be forgotten
under deadline pressure (there is no deadline pressure on this project, which is exactly why a
missing rollback line would otherwise slip through unnoticed for years).

**Publishing checklist: the repo goes public (OQ #4, decided 2026-12-12) only when every
box is ticked.** This is the mechanism behind "public-repo discipline is mechanical, not
willpower" (`02-containers.md` §2.10).

*In the repository (done 2026-12-12 on `plan/review-round-1`):*

- [x] `LICENSE` (Apache-2.0, OQ #18).
- [x] `.gitleaks.toml`: default rules plus project rules (keystores, env files, OTA signing
      key files) and the `example.invalid` allowlist.
- [x] `scripts/hooks/pre-commit` scans staged changes. It fails closed: no gitleaks and no
      docker means no commit. Installed with `scripts/install-hooks.sh`
      (`core.hooksPath`). Verified: a real `git commit` with a staged `.jks` file is refused
      and HEAD doesn't move. `.env.example` templates pass (path allowlist).
- [x] `.github/workflows/secret-scan.yml` scans the full history on every push and PR. The
      gitleaks image is pinned by digest, and checkout is pinned by commit SHA.
- [x] `.gitignore` covers env files, keystores, PEM/P12 keys, dev data roots, build output.
- [x] A privacy sweep for names, home paths, LAN/overlay IPs and e-mail addresses (file
      contents and commit messages) found only local home-directory paths in two exploration
      files, now replaced with `~`.

*History rewrite (done 2026-12-13, owner-approved, before any push):*

- [x] The never-pushed history of `main` and `plan/review-round-1` was rewritten once with
      `git filter-repo`. The author and committer e-mail is now the GitHub noreply address,
      and the home-directory paths are replaced in every commit. The tip tree is unchanged.
      Commit SHAs before 2026-12-13 changed; older docs may cite the old ones.
- [x] This repository's local `user.email` is the noreply address, so new commits don't
      bring the personal address back. Never commit a `.mailmap`: it would publish the old
      address.
- [x] Full-history scan of a fresh clone with the project config (the exact CI command): **no
      leaks** (gitleaks v8.21.2). The clone's only identities are the noreply address and the
      `Co-Authored-By` trailers.
- [ ] Push named branches only (`git push origin main <branch>`), never `--all`
      or `--mirror`. T3's local checkpoint refs (`refs/t3/*`) still point at pre-rewrite
      commits.

*When creating the GitHub repository:*

- [ ] GitHub **secret scanning + push protection** enabled (free for public repos).
- [ ] GitHub account e-mail settings: **Keep my email addresses private** and **Block command
      line pushes that expose my email** on, as a second guard against the personal address.
- [ ] Branch protection on `main`: PR required, `secret-scan` required, no force-push, no
      direct pushes. More required checks (build, test, `govulncheck`) join as CI grows.
- [ ] Dependabot alerts (and security updates) on, for Go modules, npm and GitHub Actions.
- [ ] Private vulnerability reporting on.

*From the first app commit onward:*

- [ ] Android signing key, keystore password and the **OTA update signing key** (ADR 0021)
      confirmed absent from the repository and from CI. The secret scan covers the file
      types; the keys live in the password manager and the succession envelope.

## 5. Self-host update process

This is fully specified in `03-key-flows.md` §(f) and ADR 0012 — **updates are manual and
deliberate, never automatic**, roughly monthly plus out-of-band security advisories. Summary
for orientation only (the linked documents are authoritative):

1. `update.sh` pings Healthchecks.io start, takes a pre-upgrade DB snapshot + btrfs snapshot +
   tagged restic backup, installs the new binary, restarts, and verifies `/healthz` plus a
   canary slug plus a range request — not just "the process started."
2. Migrations are forward-only, one transaction each, expand/contract across two releases so
   rollback from release N never loses data (§6 below).
3. Host OS: `unattended-upgrades` for the security pocket only; LTS dist-upgrades roughly every
   two years, drilled on a scratch box first; Go toolchain bumped and the binary rebuilt
   annually.
4. Android: Obtainium notices new GitHub Releases; no auto-update push mechanism exists or is
   wanted.

## 6. Database schema migration policy

Also fully specified in ADR 0012; restated here because "migration policy" is explicitly
something this document owns:

- **Forward-only.** No down-migrations are maintained — SQLite's weak `ALTER` makes them
  expensive to write and, on a project with no team to exercise them, they'd be tested exactly
  never and run only in an emergency, which is the worst combination.
- **Expand/contract across two releases.** A schema change that would break the previous
  release's binary is split: release N adds the new shape alongside the old (expand), release
  N+1 removes the old shape (contract) — so a rollback to release N's binary after an N+1
  migration never encounters data it can't read.
- **`PRAGMA user_version`** is the migration counter; migrations are plain sequential SQL
  embedded via `embed.FS`, each in its own transaction; the server refuses to serve if any
  migration fails, rather than starting up in a partially-migrated state.
- **Automatic pre-migration snapshot** (`VACUUM INTO var/snapshots/pre-<ver>.db`, retain the
  last 3) runs before every migration attempt, unconditionally.
- **Migrations never touch media files.** The on-disk layout is frozen (ADR 0005); if the
  layout itself ever needs to change, that is a new ADR and a purpose-written, resumable
  subcommand at that time — not something schema migrations grow into by accident.
- **CI proves the whole chain, not just the latest step**: a small fixture DB per released
  schema version, each migrated to head, including the oldest-supported-version → head path in
  one run (skipping several releases between updates is the normal case for a single instance
  that gets updated monthly-ish, not an edge case to deprioritize).
- `qmember reindex` (rebuilding the SQLite index from sidecars alone, preserving link state) is
  the escape hatch if a migration or the index itself is ever irrecoverably wrong — tested on
  every commit, per §2.10.
