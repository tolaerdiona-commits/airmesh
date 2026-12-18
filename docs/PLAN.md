# AirMesh: plan

## Pitch

AirMesh is a real-time air-quality network. Simulated street sensors stream
particulate and gas readings, and residents report smoke, dust or smells. Both
travel over a custom binary protocol to a message broker written from scratch,
an AI service turns them into de-duplicated pollution alerts, and a dashboard
shows sensors and alerts live on a city map.

All data was synthetic up to milestone 11: sensor ids, readings, report
texts and coordinates were generated inside a fictional city bounding box.
Since then the service area is Tirana, with real public air quality data in
live mode and simulated sensors in simulated mode (DECISIONS.md D21 to D23).

## Architecture

```mermaid
flowchart LR
  subgraph edge[Edge]
    S[Simulated sensors<br/>loadgen]
    R[Residents<br/>browser / curl]
  end
  B[(Broker<br/>Go, TLS 1.3<br/>append-only log)]
  G[Gateway<br/>Go: REST + WebSocket]
  A[AI service<br/>Python FastAPI]
  D[Dashboard<br/>React + Vite]

  S -- "AMP frames: readings" --> B
  R -- "HTTPS POST /api/v1/reports" --> G
  G -- "AMP: reports" --> B
  B -- "AMP: readings, reports" --> A
  A -- "AMP: alerts" --> B
  B -- "AMP: alerts, readings" --> G
  G -- "WebSocket JSON" --> D
```

Topics:

| Topic      | Producer            | Consumers           | Payload                      |
|------------|---------------------|---------------------|------------------------------|
| `readings` | sensors (loadgen)   | AI service, gateway | one sensor reading (JSON)    |
| `reports`  | gateway             | AI service          | one resident report (JSON)   |
| `alerts`   | AI service          | gateway             | new or updated alert (JSON)  |

## Components

1. **Broker (`cmd/broker`, `internal/broker`, `internal/protocol`)**: TCP + TLS 1.3,
   length-prefixed frames (see `PROTOCOL.md`), signed-token auth with topic ACLs,
   pub/sub with durable named subscriptions, at-least-once delivery with acks,
   per-topic append-only log with CRC per record, replay after restart,
   bounded per-connection send queues (slow consumers are disconnected),
   heartbeats, deadlines, per-IP connection limits, per-client rate limit,
   graceful shutdown, Prometheus metrics.
2. **Client library (`pkg/client`) and load generator (`cmd/loadgen`)**:
   reconnect with exponential backoff and full jitter, publish with resend of
   unacknowledged messages after reconnect, durable subscribe with auto-ack.
   The load generator runs thousands of sensor connections and reports
   throughput and latency percentiles.
3. **Gateway (`cmd/gateway`, `internal/gateway`)**: REST API for resident
   reports and recent alerts, WebSocket stream for live updates, rate limits per
   IP and per token, CORS allowlist, WebSocket origin check, security headers.
4. **AI service (`ai/`)**: subscribes to readings and reports, computes an air
   quality index band per reading, detects spikes, classifies resident reports
   by source category and severity, and merges duplicates by text similarity
   plus distance and time window. Runs fully offline with rule-based models and
   hashed character n-gram vectors. No paid API.
5. **Dashboard (`dashboard/`)**: SVG city map with sensors coloured by band and
   alert markers, live alert feed, filters by category and severity, connection
   status indicator.
6. **Infra (`deploy/`, `.github/workflows/`)**: Docker Compose for the whole
   stack, Prometheus metrics on broker and gateway, GitHub Actions CI.

## Milestones and how each is tested

| #  | Milestone | Done when |
|----|-----------|-----------|
| 1  | Repo setup | lint + format + test runners pass on an empty tree; CI file; gitleaks pre-commit config |
| 2  | Protocol spec + codec | `PROTOCOL.md`; table-driven unit tests for encode/decode and every rejection path; Go native fuzz target with seed corpus; short fuzz run passes |
| 3  | Broker pub/sub, TLS, auth | integration tests over real sockets: publish/subscribe, TLS 1.3 only (TLS 1.2 refused), bad/expired token refused, ACL refused |
| 4  | Acks, disk log, replay, backpressure | tests that restart the broker in-process and as a subprocess killed with SIGKILL, check no acked message is lost; torn-tail recovery test; slow consumer is dropped while others keep receiving |
| 5  | Client lib + load generator | reconnect test against a broker that restarts; real throughput/latency run recorded in `docs/BENCHMARKS.md` |
| 6  | Gateway | handler tests for validation, size limits, rate limits, CORS, origin check; integration test REST -> broker -> WebSocket |
| 7  | AI service | pytest on a synthetic dataset: AQI bands, spike detection, report categories, dedup precision on known duplicates; protocol client tested against a Python codec round-trip and the Go broker in CI e2e |
| 8  | Dashboard | vitest + Testing Library for feed rendering, filters, escaping of report text, status indicator |
| 9  | Compose, metrics, e2e | `docker compose up` brings up everything; e2e script posts a report and pushes a spike, waits for both alerts on the WebSocket; runs in CI |
| 10 | Docs | README, Mermaid diagram, `docs/` write-ups, demo script |

Each milestone ends with lint and tests green, a `docs/PROGRESS.md` update and a
tag (`v0.1.0` for milestone 1, and so on).
