#!/bin/sh
# Builds and starts the whole stack, runs scripts/e2e.py against it, and
# tears it down again (volumes included). Set KEEP=1 to leave it running.
# Pass --no-build to use images that are already built. The browser tests
# need dashboard/node_modules; set SKIP_BROWSER=1 to leave them out.
set -eu
cd "$(dirname "$0")/.."

# Simulated sensors and no outside services, so the test is the same
# every time and needs no internet.
export COMPOSE_PROFILES=simulated,metrics
export AIRMESH_GEOCODER_URL= AIRMESH_TILE_URL=
# Faster spikes so the test does not wait long for a sensor alert.
export AIRMESH_SPIKE_EVERY="${AIRMESH_SPIKE_EVERY:-10s}"

created_env=0
if [ ! -e .env ]; then
  ./scripts/gen-env.sh
  created_env=1
fi

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    docker compose ps -a || true
    docker compose logs --tail=60 || true
  fi
  if [ "${KEEP:-0}" != "1" ]; then
    docker compose down -v --remove-orphans || true
    if [ "$created_env" = 1 ]; then rm -f .env; fi
  fi
  exit "$status"
}
trap cleanup EXIT INT TERM

build=--build
if [ "${1:-}" = "--no-build" ]; then build=--no-build; fi
docker compose up -d $build --wait --wait-timeout 180
python3 -I scripts/e2e.py
if [ "${SKIP_BROWSER:-0}" != "1" ]; then
  ./scripts/browser-test.sh
fi
