# AirMesh

A real-time air quality network built from scratch. Simulated street sensors
stream particle readings and residents report smoke, dust and smells. Both
travel over a custom binary protocol to a message broker written in Go, an
offline AI service turns them into de-duplicated pollution alerts, and a
React dashboard shows them live on a map of the city, with a pollution layer
estimated between sensors and a search that shows the air at any place.

All data is synthetic: sensor ids, readings, report text and coordinates are
generated inside a fictional city, and the map, its streets and its places
are made up too. No personal data is used anywhere.

![The AirMesh dashboard: a map of the city shaded by estimated air quality, sensors, alerts and the alert feed](docs/img/04-sensor-spike.png)

## Demo

`./scripts/record-demo.sh` starts the stack, posts a few synthetic resident
reports, waits for real sensor spikes and records an 80-second narrated
walkthrough in Chromium. The video (WebM, plus MP4 and GIF if `ffmpeg` is
installed) and five screenshots go to `demo-out/`, which is not committed.

| | |
|---|---|
| ![Live map of 150 sensors with the pollution layer](docs/img/01-live-map.png) | ![Two smoke reports merged into one alert](docs/img/02-merged-report.png) |
| Live map of 150 simulated sensors, shaded by estimated air quality | Two smoke reports in different words merged into one alert |
| ![Searching for the Old Mill shows the air there](docs/img/03-place-search.png) | ![A spike across several sensors as one alert](docs/img/04-sensor-spike.png) |
| Search a place to see its estimated AQI, nearest sensor and nearby alerts | A spike across several sensors becomes one alert |
| ![A recovered alert marked cleared](docs/img/05-cleared.png) | |
| Recovered alerts are cleared and hidden unless asked | |

For a quicker look without a video, `./scripts/demo.sh` posts the same kind
of reports and prints the alerts in the terminal.

## Architecture

```mermaid
flowchart LR
  subgraph edge[Edge]
    S[Simulated sensors<br/>loadgen]
    R[Residents<br/>browser or curl]
  end
  B[(Broker<br/>Go, TLS 1.3<br/>append-only log)]
  G[Gateway<br/>Go: REST + WebSocket]
  A[AI service<br/>Python, FastAPI]
  D[Dashboard<br/>React + Vite]
  P[Prometheus<br/>optional]

  S -- "AMP: readings" --> B
  R -- "POST /api/v1/reports" --> G
  G -- "AMP: reports" --> B
  B -- "AMP: readings, reports" --> A
  A -- "AMP: alerts" --> B
  B -- "AMP: readings, alerts" --> G
  G -- "WebSocket JSON" --> D
  P -. scrapes .-> B
  P -. scrapes .-> G
  P -. scrapes .-> A
```

| Component | Language | What it does |
|---|---|---|
| `cmd/broker` | Go | Topic-based pub/sub over TLS 1.3, token auth, append-only disk log per topic, durable subscriptions with replay, acks, backpressure, rate limits, Prometheus metrics |
| `cmd/gateway` | Go | Anonymous resident sessions, report intake, sensor and alert REST endpoints, WebSocket live stream, CORS allowlist and origin check |
| `services/ai` | Python | Classifies report text (traffic, industrial, smoke, dust, odour, pollen, other) and severity offline, detects sensor spikes from EPA AQI, merges nearby reports and the sensors in one spike into one incident, marks sensor-only alerts cleared once readings recover, publishes alerts |
| `dashboard` | TypeScript, React | Map of the fictional city (coast, river, parks, roads, places) with zoom and pan, a pollution layer estimated between sensors, place search and click-anywhere air estimates, alert feed, filters (cleared alerts hidden by default), connection status |
| `pkg/client` | Go | AMP client library with reconnect, resend of unacknowledged publishes and subscription resume |
| `cmd/loadgen` | Go | Simulated sensors and load generator; reports throughput and latency |
| `cmd/certgen`, `cmd/tokengen` | Go | Dev certificates and short-lived role tokens, created at startup |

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

You need Docker with Compose v2.

```sh
./scripts/gen-env.sh        # writes .env with random keys (never committed)
docker compose up -d --build --wait
```

Then open http://localhost:3000. The stack starts 150 simulated sensors with
a pollution spike every 40 seconds. To post a report yourself:

```sh
token=$(curl -s -X POST http://127.0.0.1:8080/api/v1/session | python3 -c 'import json,sys;print(json.load(sys.stdin)["token"])')
curl -s -X POST http://127.0.0.1:8080/api/v1/reports \
  -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
  -d '{"text":"Thick smoke from a fire near the old mill","lat":0.05,"lon":0.04}'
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
make e2e         # builds the images, starts the stack, runs 19 end-to-end checks and the
                 # browser tests in Chromium and Firefox, tears it down
```

What the tests cover:

- **Go:** protocol codec with round-trip, boundary and malformed-frame tests
  and two fuzz targets; broker pub/sub, auth, topic permissions, rate limits,
  slow consumers, disk log recovery from torn writes, replay, and kill and
  restart of a real broker process; client reconnect and resend; gateway
  validation, sessions, CORS, origin check and stream; load generator target
  guard.
- **Python (127 tests):** AMP client against the Go broker, classifier,
  incident engine (including one alert per spike and clearing), HTTP API
  limits, the optional local model against a fake server, and an
  integration test that runs the real broker and gateway.
- **Dashboard (47 unit tests, 5 browser tests in two browsers):** message
  validation, state, reconnect timing, filters and the UI, including report
  text containing HTML staying text; in real Chromium and Firefox, live
  sensors, a posted report reaching the feed and map, and the CSP blocking
  other hosts.
- **End to end:** ports and users of every container, sensors reaching the
  gateway, a report and a sensor spike each becoming an alert, refused bad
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
- A real-world map and real air quality data. Both would need changes to
  the project rules, which allow only made-up places and no hosts outside
  localhost (see D20).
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
