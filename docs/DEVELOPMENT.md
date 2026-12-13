# Setting up a development machine

This page covers what a machine needs to work on Qmember, and how to move the work from one
machine to another. It does not repeat how each part is built and run:
- [`server/README.md`](../server/README.md) covers the server;
- [`app/README.md`](../app/README.md) covers the app and its test APK;
- [`ENGINEERING.md`](ENGINEERING.md) covers CI and the test policy.

For what to do next, read [`STATUS.md`](../STATUS.md) ("Next actions") and
[`ROADMAP.md`](ROADMAP.md) (M1b).

## Tools

| Tool | Version | Needed for |
|---|---|---|
| git, Docker | any recent | The pre-commit hook runs gitleaks in a container. Without Docker, no commit goes through (it fails closed). |
| Go | 1.27.5 | The server. `server/go.mod` pins `toolchain go1.27.5`, so any Go from 1.21 on downloads it when needed. |
| ffmpeg, ffprobe | distribution package | Server tests (`QMEMBER_REQUIRE_FFMPEG=1` makes their absence a failure) and the contract test |
| Node.js, npm | Node 24 | The app |
| JDK | 17 (Temurin) | Gradle, for Android builds |
| Android SDK | command-line tools, `platform-tools` (adb), `platforms;android-36`, `build-tools;36.0.0` | Local APK builds and installing on a phone. Set `ANDROID_HOME`; accept the licences with `sdkmanager --licenses`. Gradle fetches anything else the generated project asks for. |
| Android emulator (optional) | `emulator` and a system image | When no phone is at hand. A phone with wireless debugging works as well. |

None of this needs root. Go, the JDK and the Android SDK can live in the home directory.

## Steps on a new machine

1. **Clone** the repository: `git clone git@github.com:V1ct0reo/qmember.git`.
2. **Set the commit identity** of this clone to your GitHub noreply address (ENGINEERING §4),
   with `git config user.email` and `git config user.name`. The repository is public: a
   personal address must never get into a commit.
3. **Install the hooks:** `scripts/install-hooks.sh`. Check that it works: a commit with a
   staged `*.jks` file must be refused.
4. **Check the toolchains:**
   - `cd server && QMEMBER_REQUIRE_FFMPEG=1 go test ./...`
   - `cd app && npm run check:dependencies && npm ci && npm test`, in that order: the allowlist
     check comes before any install script can run.
   - From the root, `scripts/contract-test.sh`: the app's API client against a real server.
5. **The dev signing key.** This is needed only for local APK builds that should install over
   the APKs from CI.
   - Copy the keystore from the old machine over an encrypted channel (SSH or `scp` over
     NetBird), to `~/.config/qmember/signing/qmember-dev.keystore`.
   - Keep it at mode 600, in a directory at mode 700.
   - Never put it in the repository, an issue or a chat. The pre-commit hook refuses keystores.
   - It uses the generated project's debug-keystore credentials, so a local build uses it by
     copying it to `app/android/app/debug.keystore`. CI has its own copy: the
     `QMEMBER_DEV_KEYSTORE_B64` secret.
6. **A phone for testing.**
   - Enable *Developer options → Wireless debugging* on it. The phone and the machine must be
     on the same Wi-Fi.
   - Pair once: `adb pair <ip>:<pairing port>`, with the code the phone shows.
   - Then `adb connect <ip>:<port>`, and install a local build with
     `adb install -r app/android/app/build/outputs/apk/release/app-release.apk`.
   - `adb logcat` shows the app's log.
7. **A server the phone can reach.** Run the server from `server/` on an address the phone
   can reach: the machine's NetBird or LAN address (`server/README.md`, "Run it in development").
   The usual command is:
   ```sh
   go run ./cmd/qmember serve --plane=all --data ../dev-data \
       --viewer-listen 127.0.0.1:8780,<address>:8780 --admin-listen <address>:8781
   ```
   Set an admin password with `qmember admin set-password`, then pair from the admin page.

## How to test (owner direction, 2026-12-13)

- **Functionality is tested against the API, not through the phone.** Server tests, the
  app's Jest suite, the upload module's JVM tests and `scripts/contract-test.sh` carry the
  behaviour. Planned next: a small API test client (a CLI that pairs, uploads with tus,
  finalises, and calls the member and album routes exactly as the app does), so a scenario
  like "the owner shares an album, a member sees it, a third member doesn't" runs as a script
  against a dev server.
- **The emulator or a phone is for layout and screenshots.** Use it to check that a screen
  renders and to capture it, not to walk through every flow. A dedicated UI pass comes later.
- **On Windows** the server runs as a Linux build in WSL (it fsyncs directories), and the app
  builds from a short path (`app/README.md`, "Building on Windows"). The emulator reaches the
  host as `10.0.2.2`; for invite links, set `admin_base_url = "http://10.0.2.2:8781"` in the
  dev data root's `config/config.toml`.

## Moving the work between machines

- **Git carries everything.** Push branches by name (`git push -u origin <branch>`), never
  `--all` or `--mirror`. Open a pull request; `main` accepts nothing else. Its required checks
  are `secret-scan`, `server`, `app` and `contract`.
- **Not in git:** the dev keystore (step 5) and the development data root
  (`dev-data/`, ignored by git). Both stay on the machine they were made on unless you copy
  them. Development data is disposable: start a new data root, or copy the old one whole. It
  is portable (ADR 0022).
- **Paths and addresses are private.** Never commit a home-directory path, a real host name
  or a real address. The repository is public (ENGINEERING §4).
