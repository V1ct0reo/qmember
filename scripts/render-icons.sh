#!/usr/bin/env bash
# Renders the app icon's PNGs from the SVGs in app/assets/icon/ and copies the web pages'
# icons to the server. Run it after changing one of the SVGs, and commit the results.
#
#   CHROME=/path/to/chrome scripts/render-icons.sh
#
# Any recent Chrome or Chromium works; the PNGs are transparent where the SVG is. CHROME_FLAGS adds
# flags: on Ubuntu, a Chrome outside /opt needs --no-sandbox (it opens only this script's own page).
set -euo pipefail
cd "$(dirname "$0")/.."

chrome=${CHROME:-$(command -v google-chrome chromium chromium-browser | head -n 1 || true)}
if [ -z "$chrome" ]; then echo "No Chrome found; set CHROME to its path." >&2; exit 1; fi
src=app/assets/icon
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

render() { # svg, size in px, png
  printf '<!doctype html><style>html,body{margin:0;background:transparent}svg{display:block;width:%spx;height:%spx}</style>%s' \
    "$2" "$2" "$(cat "$1")" > "$tmp/icon.html"
  # shellcheck disable=SC2086  # CHROME_FLAGS holds several flags
  timeout 60 "$chrome" ${CHROME_FLAGS:-} --headless --disable-gpu --hide-scrollbars --force-device-scale-factor=1 \
    --default-background-color=00000000 --window-size="$2,$2" --screenshot="$PWD/$3" \
    "file://$tmp/icon.html" 2>/dev/null
  [ -s "$3" ] || { echo "$3 was not rendered" >&2; exit 1; }
  echo "$3"
}

render "$src/icon.svg" 1024 "$src/icon.png"
render "$src/foreground.svg" 1024 "$src/foreground.png"
render "$src/monochrome.svg" 1024 "$src/monochrome.png"
for web in server/web/static server/web/admin/static; do
  cp "$src/small.svg" "$web/icon.svg"
  render "$src/icon.svg" 180 "$web/touch-icon.png"
done
