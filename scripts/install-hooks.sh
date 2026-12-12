#!/bin/sh
# Point git at the repo's versioned hooks (secret scan before every commit).
set -eu
cd "$(git rev-parse --show-toplevel)"
git config core.hooksPath scripts/hooks
chmod +x scripts/hooks/*
echo "Hooks installed: core.hooksPath=scripts/hooks"
