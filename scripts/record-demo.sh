#!/bin/sh
# Records a narrated walkthrough of the dashboard as a video, a short phone
# tour, and seven screenshots into ./demo-out (not committed). Starts the stack if needed,
# posts a few synthetic resident reports and waits for sensor spikes.
#
# By default it records the simulated sensors over Tirana, which spike on a
# timer, on top of the real OpenStreetMap tiles. DEMO_DATA=live records the
# real Sensor.Community and CAMS data instead; real air rarely spikes on cue,
# so the sensor-spike part may show no alert.
# Takes about four minutes. Needs dashboard/node_modules (npm ci) and Docker;
# ffmpeg, if installed, also makes an MP4 and a GIF from the video.
# Pass --no-build to use images that are already built.
set -eu
cd "$(dirname "$0")/.."

image=mcr.microsoft.com/playwright:v1.63.0-noble@sha256:eff16c30e6f3f4af0a03fa4b706120d5e9b0891c344a27d64559aff5900a4a27
out="$PWD/demo-out"

if [ ! -d dashboard/node_modules/@playwright/test ]; then
  echo "dashboard/node_modules is missing; run: (cd dashboard && npm ci)" >&2
  exit 1
fi

build=--build
if [ "${1:-}" = "--no-build" ]; then build=--no-build; fi
[ -e .env ] || ./scripts/gen-env.sh
if [ "${DEMO_DATA:-simulated}" = live ]; then
  export COMPOSE_PROFILES=live
else
  export COMPOSE_PROFILES=simulated
fi
# Spikes every 20 seconds, and recovered alerts clear after 30 seconds
# instead of two minutes, so the walkthrough does not wait long.
AIRMESH_SPIKE_EVERY=20s AIRMESH_CLEAR_AFTER=30 docker compose up -d $build --wait --wait-timeout 300

rm -rf "$out" && mkdir -p "$out"
docker run --rm --network host --ipc host \
  --user "$(id -u):$(id -g)" -e HOME=/tmp -e AIRMESH_DEMO_OUT=/out \
  -v "$PWD/dashboard:/work:ro" -v "$out:/out" -w /work \
  "$image" npx --no-install playwright test -c demo/playwright.config.ts

video=$(find "$out" -path '*walkthrough*' -name '*.webm' | head -n 1)
mv "$video" "$out/airmesh-demo.webm"
phone=$(find "$out" -path '*phone*' -name '*.webm' | head -n 1)
if [ -n "$phone" ]; then mv "$phone" "$out/airmesh-demo-phone.webm"; fi
if command -v ffmpeg >/dev/null 2>&1; then
  if [ -e "$out/airmesh-demo-phone.webm" ]; then
    ffmpeg -loglevel error -y -i "$out/airmesh-demo-phone.webm" \
      -c:v libx264 -pix_fmt yuv420p -vf "scale=trunc(iw/2)*2:trunc(ih/2)*2" -movflags +faststart "$out/airmesh-demo-phone.mp4"
  fi
  ffmpeg -loglevel error -y -i "$out/airmesh-demo.webm" \
    -c:v libx264 -pix_fmt yuv420p -movflags +faststart "$out/airmesh-demo.mp4"
  ffmpeg -loglevel error -y -i "$out/airmesh-demo.webm" \
    -vf "fps=5,scale=800:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=64:stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle" \
    "$out/airmesh-demo.gif"
fi
echo "Demo written to $out. Stop the stack with: docker compose down"
