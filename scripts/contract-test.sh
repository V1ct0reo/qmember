#!/usr/bin/env bash
# Cross-stack contract test (docs/ENGINEERING.md §2): the app's API client (app/src/api)
# against a real qmember server. docs/architecture/api.md is the one contract between the two
# (ADR 0004); this checks that both sides agree on it.
#
# It builds the server, starts `qmember serve --plane=all` on a temporary data root on free
# 127.0.0.1 ports, sets an admin password and mints a pairing code with the admin CLI, makes a
# small clip with ffmpeg, and runs app/src/api/__tests__/contract.live.test.ts with
# app/jest.contract.config.js. Afterwards the server must stop cleanly and the archive the
# upload made must pass `qmember verify`. The server is always stopped and the temporary
# directory removed. Any failure exits non-zero.
#
# Needs go, node with app/node_modules installed (`npm ci` in app/), ffmpeg and ffprobe.
# Usage: scripts/contract-test.sh
set -euo pipefail

repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
export EXPO_NO_TELEMETRY=1

say() { printf 'contract-test: %s\n' "$*" >&2; }

for tool in go node ffmpeg ffprobe timeout; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    say "$tool not found on PATH"
    exit 1
  fi
done
if [ ! -x "$repo/app/node_modules/.bin/jest" ]; then
  say "app/node_modules is missing: run 'npm ci' in app/ first"
  exit 1
fi

tmp=$(mktemp -d "${TMPDIR:-/tmp}/qmember-contract.XXXXXX")
bin="$tmp/qmember"
data="$tmp/data"
server_pid=

stop_server() {
  local pid=$server_pid
  server_pid=
  [ -n "$pid" ] || return 0
  kill -TERM "$pid" 2>/dev/null || true
  for _ in $(seq 100); do
    kill -0 "$pid" 2>/dev/null || break
    sleep 0.1
  done
  kill -KILL "$pid" 2>/dev/null || true
  wait "$pid"
}

cleanup() {
  local status=$?
  trap - EXIT INT TERM
  stop_server >/dev/null 2>&1 || true
  if [ "$status" -ne 0 ]; then
    if [ -s "$tmp/server.log" ]; then
      say "the server's log:"
      cat "$tmp/server.log" >&2
    fi
    say "FAILED (exit $status)"
  fi
  rm -rf "$tmp"
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

say "building the server"
(cd "$repo/server" && CGO_ENABLED=0 go build -trimpath -o "$bin" ./cmd/qmember)

# No free-space reserve: the default 15 GiB guard would refuse uploads on a small CI disk.
# No print gate: there is no offsite backup here, so nothing could be printed (ADR 0025).
mkdir -p "$data/config"
printf 'min_free_gb = 0\nprint_gate = "off"\n' >"$data/config/config.toml"

say "setting an admin password"
head -c 24 /dev/urandom | base64 | tr -d '\n/+=' | "$bin" admin set-password --data "$data" >/dev/null

say "making a clip with ffmpeg"
ffmpeg -hide_banner -loglevel error -nostdin -y \
  -f lavfi -i testsrc=size=160x120:rate=10:duration=2 \
  -f lavfi -i sine=frequency=440:duration=2 \
  -c:v mpeg4 -c:a aac -shortest -f mp4 "$tmp/clip.mp4"
ffmpeg -hide_banner -loglevel error -nostdin -y \
  -f lavfi -i testsrc=size=160x120:rate=1 -frames:v 1 -f image2 -c:v mjpeg "$tmp/photo.jpg"

say "starting qmember serve --plane=all"
"$bin" serve --plane=all --data "$data" \
  --viewer-listen 127.0.0.1:0 --admin-listen 127.0.0.1:0 >/dev/null 2>"$tmp/server.log" &
server_pid=$!

# The ports are the kernel's choice (port 0); the server logs the addresses it bound.
listening() {
  sed -n "s/.*msg=listening plane=$1 addr=\\([^ ]*\\).*/\\1/p" "$tmp/server.log" | head -n 1
}
admin_addr=
viewer_addr=
for _ in $(seq 300); do
  admin_addr=$(listening admin)
  viewer_addr=$(listening viewer)
  [ -n "$admin_addr" ] && [ -n "$viewer_addr" ] && break
  if ! kill -0 "$server_pid" 2>/dev/null; then
    say "the server exited before it was listening"
    exit 1
  fi
  sleep 0.1
done
if [ -z "$admin_addr" ] || [ -z "$viewer_addr" ]; then
  say "the server was not listening after 30 s"
  exit 1
fi
say "admin plane on $admin_addr, viewer plane on $viewer_addr"

# Minted while the server runs, which accepts it at once. Never printed.
pairing_code=$("$bin" admin pairing-code --data "$data" | sed -n 's/^pairing code: //p')
if [ -z "$pairing_code" ]; then
  say "qmember admin pairing-code printed no code"
  exit 1
fi

say "running the contract test (app/src/api/__tests__/contract.live.test.ts)"
(
  cd "$repo/app"
  QMEMBER_CONTRACT_ADMIN_URL="http://$admin_addr" \
    QMEMBER_CONTRACT_PAIRING_CODE="$pairing_code" \
    QMEMBER_CONTRACT_CLIP="$tmp/clip.mp4" \
    QMEMBER_CONTRACT_PHOTO="$tmp/photo.jpg" \
    timeout 300 ./node_modules/.bin/jest --ci --forceExit --config jest.contract.config.js \
    --json --outputFile="$tmp/jest.json"
)

# A skipped test would pass vacuously: every test in the file must have run and passed.
node -e '
  const r = require(process.argv[1]);
  const ran = `${r.numPassedTests} passed, ${r.numFailedTests} failed, ${r.numPendingTests + r.numTodoTests} skipped`;
  if (!r.success || r.numPassedTests === 0 || r.numFailedTests + r.numPendingTests + r.numTodoTests !== 0) {
    console.error(`contract-test: ${ran}; every contract test must run and pass`);
    process.exit(1);
  }
  console.error(`contract-test: ${ran}`);
' "$tmp/jest.json"

say "stopping the server"
if ! stop_server; then
  say "the server did not exit cleanly"
  exit 1
fi

say "qmember verify on the archive the upload made"
"$bin" verify --data "$data" >"$tmp/verify.out" 2>&1 || {
  cat "$tmp/verify.out" >&2
  say "qmember verify found problems"
  exit 1
}

say "PASS"
