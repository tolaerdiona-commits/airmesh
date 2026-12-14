#!/bin/sh
# Runs the dashboard's Playwright tests in real Chromium and Firefox against a
# stack that is already running (see scripts/e2e.sh). The browsers come from
# the official Playwright image, pinned by digest, which shares the host
# network so localhost:3000 and localhost:8080 reach the published ports.
# Needs dashboard/node_modules (run `npm ci` in dashboard first).
set -eu
cd "$(dirname "$0")/.."

image=mcr.microsoft.com/playwright:v1.63.0-noble@sha256:eff16c30e6f3f4af0a03fa4b706120d5e9b0891c344a27d64559aff5900a4a27

if [ ! -d dashboard/node_modules/@playwright/test ]; then
  echo "dashboard/node_modules is missing; run: (cd dashboard && npm ci)" >&2
  exit 1
fi

docker run --rm --network host --ipc host \
  --user "$(id -u):$(id -g)" -e HOME=/tmp \
  -e CI="${CI:-}" \
  -v "$PWD/dashboard:/work:ro" -w /work \
  "$image" npx --no-install playwright test "$@"
