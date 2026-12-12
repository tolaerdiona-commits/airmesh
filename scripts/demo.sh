#!/bin/sh
# A two-minute demo: starts the stack, posts a few synthetic resident reports
# and prints the alerts the AI service raises. Open http://localhost:3000 to
# watch the map while it runs. Stop with: docker compose down
# Pass --no-build to use images that are already built.
set -eu
cd "$(dirname "$0")/.."

gw=http://127.0.0.1:8080
[ -e .env ] || ./scripts/gen-env.sh

build=--build
if [ "${1:-}" = "--no-build" ]; then build=--no-build; fi
echo "Starting the stack (the first run builds the images)..."
docker compose up -d $build --wait --wait-timeout 300

echo
echo "Dashboard: http://localhost:3000"
echo

token=$(curl -fsS -X POST "$gw/api/v1/session" | python3 -I -c 'import json,sys; print(json.load(sys.stdin)["token"])')

report() {
  printf '  report: %s\n' "$1"
  body=$(python3 -I -c 'import json,sys; print(json.dumps({"text": sys.argv[1], "lat": float(sys.argv[2]), "lon": float(sys.argv[3])}))' "$1" "$2" "$3")
  curl -fsS -o /dev/null -X POST "$gw/api/v1/reports" \
    -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
    --data-binary "$body"
}

echo "Posting synthetic resident reports:"
report "Thick black smoke from a fire behind the old mill" 0.050 0.040
sleep 11
report "Smoke near the mill, smells like burning plastic" 0.051 0.041
sleep 11
report "Clouds of dust from the building site on the ridge road" 0.082 0.118
sleep 11
report "Strong chemical smell like solvent by the market" 0.050 0.110

echo
echo "Waiting for the AI service and a sensor spike..."
sleep 20

curl -fsS "$gw/api/v1/alerts" | python3 -I -c '
import json, sys
alerts = json.load(sys.stdin)["alerts"]
print(f"{len(alerts)} alert(s):")
for a in alerts[:10]:
    sev, title, src, n, aqi = a["severity"], a["title"], a["source"], a["reports"], a.get("aqi")
    extra = f", AQI {aqi}" if aqi else ""
    print(f"  [{sev:>8}] {title} ({src}, {n} report(s){extra})")
'
echo
echo "The two smoke reports near the mill should share one alert."
echo "Leave it running and watch http://localhost:3000, or stop it with: docker compose down"
