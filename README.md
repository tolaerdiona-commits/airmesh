# AirMesh

A real-time air quality network for Tirana, Albania, built from scratch.
Real air quality readings for the city and resident reports of smoke, dust
and smells travel over a custom binary protocol to a message broker written
in Go, an offline AI service turns them into de-duplicated pollution alerts,
and a React dashboard shows them live on an OpenStreetMap map of Tirana, with
a pollution layer estimated between sensors and a search that shows the air
at any place in the city.

The stack runs in one of two modes. **Live** uses real public data that needs
no account or key: volunteer particle sensors from Sensor.Community and the
CAMS air quality model through Open-Meteo. **Simulated** places 150 made-up
sensors over Tirana, for tests and demos that must not depend on the
internet. The dashboard always says which one it is showing, and every
reading carries its source. Resident reports in the demos and tests are
synthetic. No personal data is used anywhere.

![AirMesh in live mode: an OpenStreetMap map of Tirana with a real Sensor.Community sensor, the air in Tirana now, and the air at a point near Skanderbeg Square](docs/img/live-map.png)

## Screenshots

Live mode on a laptop, with real data for Tirana on an OpenStreetMap map.

| | |
|---|---|
| ![Searching for Mother Teresa Square shows the estimated air there and the nearest real sensor](docs/img/live-place-search.png) | <img src="docs/img/live-phone.png" alt="AirMesh on a phone: the map, the air in Tirana now and a searched place" width="280"> |
| Search a place to see its estimated AQI and the nearest real sensor | On a phone the panels stack and the map zooms with a pinch |

## What a smoke event would look like (made-up scenario)

**This is a made-up scenario, not real data.** Real air in Tirana rarely
does anything dramatic on cue, so this shows what AirMesh would display if
a fire broke out at the Sharrë landfill and a south-west wind carried the
smoke over the city. The smoke, the 70 sensors and the three resident
reports are all simulated (Tirana has only a few real sensors), and every
picture and the video say so on screen. The map underneath is a still
OpenStreetMap view taken from a live screenshot, so the view does not move.

[![Two-minute video of the made-up smoke scenario](docs/img/smoke/03-centre-unhealthy.png)](docs/media/smoke-scenario.mp4)

[Watch the two-minute video](docs/media/smoke-scenario.mp4) (MP4, 2.7 MB).

| | |
|---|---|
| ![Made-up scenario: a normal day with simulated sensors](docs/img/smoke/01-normal-day.png) | ![Made-up scenario: smoke from the landfill reaches the city and alerts appear](docs/img/smoke/02-smoke-reaches-the-city.png) |
| A normal day: the air is Moderate | The smoke spreads from the landfill; nearby sensors turn red and purple, AirMesh raises alerts and residents report it |
| <img src="docs/img/smoke/04-phone.png" alt="Made-up scenario on a phone" width="280"> | |
| The same scene on a phone | |

## Demo

`./scripts/record-demo.sh` starts the stack, posts a few synthetic resident
reports, waits for sensor spikes and records an 80-second narrated
walkthrough in Chromium, plus a short tour on a phone-sized touch screen. It
uses the simulated sensors by default, because real air rarely spikes on cue;
`DEMO_DATA=live` records the live data. The video (WebM, plus MP4 and GIF if
`ffmpeg` is installed) and seven screenshots go to `demo-out/`, which is not
committed.

For a quicker look without a video, `./scripts/demo.sh` posts the same kind
of reports and prints the alerts in the terminal.

## Architecture

```mermaid
flowchart LR
  subgraph edge[Edge]
    F[Live feeder<br/>Sensor.Community, Open-Meteo]
    S[Simulated sensors<br/>loadgen]
    R[Residents<br/>browser or curl]
  end
  O[(OpenStreetMap<br/>tiles, Nominatim)]
  B[(Broker<br/>Go, TLS 1.3<br/>append-only log)]
  G[Gateway<br/>Go: REST + WebSocket]
  A[AI service<br/>Python, FastAPI]
  D[Dashboard<br/>React + Vite]
  P[Prometheus<br/>optional]

  F -- "AMP: readings" --> B
  S -. "AMP: readings (simulated mode)" .-> B
  R -- "POST /api/v1/reports" --> G
  G -- "AMP: reports" --> B
  B -- "AMP: readings, reports" --> A
  A -- "AMP: alerts" --> B
  B -- "AMP: readings, alerts" --> G
  G -- "WebSocket JSON" --> D
  G -. "place search" .-> O
  D -. "map tiles" .-> O
  P -. scrapes .-> B
  P -. scrapes .-> G
  P -. scrapes .-> A
```

| Component | Language | What it does |
|---|---|---|
| `cmd/broker` | Go | Topic-based pub/sub over TLS 1.3, token auth, append-only disk log per topic, durable subscriptions with replay, acks, backpressure, rate limits, Prometheus metrics |
| `cmd/feeder` | Go | Reads real Tirana data every few minutes from Sensor.Community (sensors) and Open-Meteo (CAMS model), marks each reading with its source, publishes it once |
| `cmd/gateway` | Go | Anonymous resident sessions, report intake, sensor and alert REST endpoints, place search (built-in list plus OpenStreetMap, rate limited and cached), WebSocket live stream, CORS allowlist and origin check |
| `services/ai` | Python | Classifies report text (traffic, industrial, smoke, dust, odour, pollen, other) and severity offline, detects sensor spikes from EPA AQI, merges nearby reports and the sensors in one spike into one incident, marks sensor-only alerts cleared once readings recover, publishes alerts |
| `dashboard` | TypeScript, React | OpenStreetMap map of Tirana with zoom and pan, a pollution layer estimated from sensors (and from the model where no sensor is near), place search and click-anywhere air estimates, an "air in Tirana now" summary with plain advice, alert feed, filters (cleared alerts hidden by default), live or simulated label, connection status; works with mouse or touch, in light or dark mode |
| `pkg/client` | Go | AMP client library with reconnect, resend of unacknowledged publishes and subscription resume |
| `cmd/loadgen` | Go | Simulated sensors over Tirana (simulated mode) and load generator; reports throughput and latency |
| `cmd/certgen`, `cmd/tokengen` | Go | Dev certificates and short-lived role tokens, created at startup |

## Where the data comes from

| What | Source | Licence | Key needed |
|---|---|---|---|
| Particle sensors (PM2.5, PM10), five-minute averages | [Sensor.Community](https://sensor.community) data API, outdoor sensors inside the Tirana area | ODbL | No |
| Model estimate (PM2.5, PM10, NO2, O3), hourly | CAMS European air quality forecast (about 11 km cells) through [Open-Meteo](https://open-meteo.com/en/docs/air-quality-api), on a 3 by 4 grid over the city | CC BY 4.0 | No, for non-commercial use |
| Map tiles | [OpenStreetMap](https://www.openstreetmap.org/copyright) standard tiles | ODbL | No |
| Place search | A built-in list of 12 Tirana places (coordinates from their Wikipedia articles), plus OpenStreetMap's Nominatim when you press Enter | ODbL | No |

Honest limits of the live data:

- **Few real sensors.** Sensor.Community has only a handful of particle
  sensors in Tirana, and volunteer sensors go offline. The sensor directory
  sensoto.io lists three with particle readings; how many report at any
  moment is not known in advance.
  Low-cost sensors also read high in humid weather.
- **The model is coarse.** CAMS cells are about 11 km across, so the model
  gives Tirana only a few distinct values. The map uses it only where no
  sensor is within 1.5 km, draws it fainter, and the place card says "the
  CAMS model's estimate for the area, not a measurement". Model values never
  raise or back an alert.
- **No official stations yet.** Albania's official monitoring stations are
  reachable through aggregators such as OpenAQ, which need a free API key;
  that is not wired in.
- **Not checked from the build machine.** The feeder was tested against
  recorded API responses; the sandbox it was built in cannot reach the live
  APIs, so check the first live run's logs (`docker compose logs feeder`).

The feeder and gateway identify themselves to these services with an
`AirMesh/0.12` User-Agent, poll no faster than their usage policies allow
(Sensor.Community every 5 minutes, Open-Meteo every 30, Nominatim at most
once a second and never while typing), and cache place searches for a day.

## The AMP protocol

A small binary protocol over TLS 1.3. Full spec: [docs/PROTOCOL.md](docs/PROTOCOL.md).

```
| length u32 | version u8 | type u8 | flags u16 | id u64 | topic_len u8 | topic | payload |
```

- 13 frame types: `CONNECT`, `CONNACK`, `PUBLISH`, `PUBACK`, `SUBSCRIBE`,
  `SUBACK`, `DELIVER`, `ACK`, `UNSUBSCRIBE`, `PING`, `PONG`, `ERROR`,
  `DISCONNECT`.
- Frames are at most 64 KiB, checked from the length prefix before anything
  is allocated. Topic names are 1 to 64 characters of `[a-z0-9._-]`.
- Publishing is at least once: the broker replies `PUBACK` after the message
  is in the topic log, and a client resends anything unacknowledged after a
  reconnect. Payloads carry ids so consumers drop duplicates.
- Durable subscriptions keep a cursor in the broker and resume from it;
  `ACK` is cumulative and at most 256 messages are in flight per
  subscription.
- Tokens are HMAC-SHA256 signed claims listing the topics a client may
  publish to and subscribe to, valid for at most 24 hours.

## Run it

You need Docker with Compose v2. Live mode also needs internet access.

```sh
./scripts/gen-env.sh        # writes .env with random keys (never committed)
docker compose up -d --build --wait
```

Then open http://localhost:3000. `.env` starts in live mode
(`COMPOSE_PROFILES=live`): the first real readings arrive within a minute,
and the model values refresh every 30 minutes. For simulated sensors over
Tirana with a pollution spike every 40 seconds instead, set
`COMPOSE_PROFILES=simulated` in `.env` and run the same command. To post a
report yourself:

```sh
token=$(curl -s -X POST http://127.0.0.1:8080/api/v1/session | python3 -c 'import json,sys;print(json.load(sys.stdin)["token"])')
curl -s -X POST http://127.0.0.1:8080/api/v1/reports \
  -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
  -d '{"text":"Thick smoke from a fire near the bazaar","lat":41.3301,"lon":19.8247}'
```

Or run the scripted demo, which posts a few reports and prints the alerts:

```sh
./scripts/demo.sh
```

Prometheus is optional: `docker compose --profile metrics up -d`. It
publishes no port; query it with
`docker compose exec prometheus wget -qO- 'http://127.0.0.1:9090/api/v1/query?query=up'`.

Stop everything with `docker compose --profile metrics down` (add `-v` to
delete the broker's log and the generated certificates and tokens).

Only the gateway (8080) and the dashboard (3000) are published, and only on
`127.0.0.1`. The gateway API is described in [docs/API.md](docs/API.md).

### Optional local language model

Off by default. To get a second opinion on reports the offline classifier is
unsure about, run an OpenAI-compatible model server on your machine or the
compose network (for example Ollama) and set in `.env`:

```sh
AIRMESH_LLM_URL=http://ollama:11434/v1
AIRMESH_LLM_MODEL=llama3.2:3b
```

The URL must resolve to a loopback or private address, and no API key is
used. The model only picks a category and severity from the fixed lists; any
other reply, error or timeout keeps the offline result. It has been tested
against a fake server only, so its accuracy on real reports is not measured.

## Test it

```sh
make ci          # Go lint, race tests, fuzz smoke run, vulnerability and secret scans,
                 # Python lint, tests and audit, dashboard lint, tests and audit
make e2e         # builds the images, starts the stack, runs 21 end-to-end checks and the
                 # browser tests in Chromium and Firefox, tears it down
```

What the tests cover:

- **Go:** protocol codec with round-trip, boundary and malformed-frame tests
  and two fuzz targets; broker pub/sub, auth, topic permissions, rate limits,
  slow consumers, disk log recovery from torn writes, replay, and kill and
  restart of a real broker process; client reconnect and resend; gateway
  validation, sessions, CORS, origin check, stream and place search
  (against a fake OpenStreetMap server: bounds, caching, the one request a
  second limit); feeder parsing of recorded Sensor.Community and Open-Meteo
  responses, polling limits and publish-once; load generator target guard.
- **Python (131 tests):** AMP client against the Go broker, classifier,
  incident engine (including one alert per spike and clearing, real
  readings without NO2 and O3, model values never raising alerts), HTTP API
  limits, the optional local model against a fake server, and an
  integration test that runs the real broker and gateway.
- **Dashboard (77 unit tests, 7 browser tests in two browsers):** message
  validation, state, reconnect timing, filters, the map projection and tiles,
  the model fallback, place search (OpenStreetMap asked only on Enter) and
  the UI, including report text containing HTML staying text; in real
  Chromium and Firefox, live sensors, a posted report reaching the feed and
  map, place search and the CSP blocking other hosts.
- **End to end** (simulated mode, no outside services): ports and users of
  every container, sensors reaching the gateway marked simulated and inside
  Tirana, offline place search, a report and a sensor spike each becoming an alert, refused bad
  input, WebSocket origin check, CORS, dashboard headers, recovery after a
  broker restart, and Prometheus scraping every service.

CI runs all of this on every push.

## Benchmarks

Real runs of `cmd/loadgen` against `cmd/broker` over loopback with TLS 1.3,
on a cloud VM with 4 vCPU (Intel Xeon 2.30 GHz) and 15 GB RAM, Go 1.27.5.
Full commands and every run: [docs/BENCHMARKS.md](docs/BENCHMARKS.md).

| Scenario | Throughput | PUBACK p50 | p99 | Errors |
|---|---|---|---|---|
| 2,000 sensors, 5 readings/s each, fsync every 100 ms | 9,932 msg/s (the offered load) | 0.17 ms | 0.52 ms | 0 |
| 400 sensors on 50 connections, as fast as acks allow | 212,423 msg/s | 1.43 ms | 6.78 ms | 0 |
| Same, fsync on every append (Go 1.24.7 run) | 8,712 msg/s | 46.15 ms | 54.34 ms | 0 |

In the first scenario, publish to delivery to a subscriber took 0.22 ms at
p50 and 0.60 ms at p99. These numbers come from one machine with the load
generator on the same host; they say nothing about other hardware.

The AI service was measured on a held-out synthetic test set (3 seeds, see
[docs/EVALUATION.md](docs/EVALUATION.md)): category accuracy 0.996, severity
accuracy 0.966, and incident de-duplication F1 0.931 with reports spread over
12 hours (0.868 when they are crowded into one hour). The test set is
synthetic and was written by the same author as the classifier rules, so
these figures are optimistic.

## Security design

Summary; details in [docs/SECURITY.md](docs/SECURITY.md).

- TLS 1.3 only for broker connections; dev certificates generated at startup
  and never committed.
- HMAC tokens with per-role topic permissions and short lifetimes; keys only
  from environment variables; constant-time comparison.
- Deadlines on every socket, frame size checked before allocation, every
  field validated, fuzzed decoder, limits on connections, publish rate,
  subscriptions and in-flight messages.
- Strict JSON validation and size limits at the gateway, rate limits per IP
  and per session, exact CORS allowlist, WebSocket origin check, security
  headers and a strict CSP on the dashboard.
- Report text is treated as untrusted data. It is classified offline (and,
  only if you turn it on, by a local model that can do nothing but choose a
  label) and cannot change what the AI service does; the dashboard renders it
  only as text.
- Outside services are read-only, HTTPS only and fixed by configuration:
  the feeder talks to Sensor.Community and Open-Meteo, the gateway to
  Nominatim, the browser to the OpenStreetMap tile server (the only image
  host the CSP allows). Nothing from them is trusted: every value is
  validated and bounded to the Tirana area.
- Containers run as non-root with read-only filesystems and no Linux
  capabilities; base images pinned by digest; only two ports published, on
  loopback.
- Pinned dependencies with lockfiles; `govulncheck`, `pip-audit`, `npm audit`
  and `gitleaks` in CI.

## Roadmap

Not built yet:

- An accuracy measurement of the optional local model against the
  evaluation set, using a real model.
- A learned text model trained on a larger and more varied report set.
- Group commit in the broker, so fsync-per-append mode is not limited by one
  fsync per message.
- Broker certificate reload without a restart, and token revocation.
- HTTPS for the gateway in the compose stack.
- Official monitoring stations through OpenAQ, with a free key read from
  an environment variable.
- A humidity correction for low-cost sensor readings.
- More than one broker node.

## Project docs

- [docs/PLAN.md](docs/PLAN.md): the plan and milestones
- [docs/PROTOCOL.md](docs/PROTOCOL.md): the AMP protocol
- [docs/API.md](docs/API.md): the gateway API
- [docs/DECISIONS.md](docs/DECISIONS.md): design decisions and dependencies
- [docs/PROGRESS.md](docs/PROGRESS.md): what each milestone delivered and how it was checked
- [docs/SECURITY.md](docs/SECURITY.md): security design and known limits
- [docs/BENCHMARKS.md](docs/BENCHMARKS.md) and [docs/EVALUATION.md](docs/EVALUATION.md): measured results

## Licence

MIT. See [LICENSE](LICENSE).
