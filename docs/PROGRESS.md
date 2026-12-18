# Progress

## Milestone 1: repo setup (v0.1.0)

- Done: module layout, Makefile (`lint`, `test`, `fuzz-smoke`, `vuln`,
  `secrets`), golangci-lint config, `.gitignore`, `.env.example`, gitleaks
  pre-commit hook (`scripts/install-hooks.sh`, or `.pre-commit-config.yaml`),
  CI workflow with Go and secret-scan jobs.
- Known issues: none.

## Milestone 2: protocol spec and codec (v0.2.0)

- Done: `docs/PROTOCOL.md` (frame layout, 13 frame types, flags, error codes,
  session rules, token format, worked example); `internal/protocol` codec with
  validation of every field, streaming `Reader` that checks the length prefix
  before allocating, `Writer`; table-driven tests for every rejection path;
  Go native fuzz targets `FuzzDecode` (round-trip property) and `FuzzReader`.
  Local fuzz runs: 30 s each, about 5.1 M and 4.1 M executions, no failures.
- Known issues: none.

## Milestone 3: broker pub/sub, TLS, auth (v0.3.0)

- Done: TLS 1.3-only listener, signed tokens with topic ACLs, CONNECT within
  5 s, pub/sub over the AMP codec, per-IP connection limit, per-connection
  publish rate limit, heartbeats with read/write deadlines, graceful shutdown
  with DISCONNECT, Prometheus metrics, `certgen` and `tokengen` commands.
- Tests: pub/sub, TLS 1.2 refused, untrusted CA refused, bad/expired token,
  first frame not CONNECT, CONNECT timeout, ACL, malformed frames (bad topic,
  oversize length, bad version, server-only type, ACK never delivered),
  connection limit, rate limit escalation, idle client dropped, shutdown.

## Milestone 4: acks, disk log, replay, backpressure (v0.4.0)

- Done: per-topic append-only log with CRC and torn-tail recovery, durable
  cursors, cumulative ACKs, redelivery flag, in-flight window, slow-consumer
  disconnect.
- Tests: torn/corrupt/garbage tail recovery, durable resume with redelivery,
  in-flight window, in-process restart replays log and cursor, slow consumer
  dropped while a fast one receives all 20,000 messages in order, and the real
  broker binary killed with SIGKILL mid-stream: every acknowledged message was
  present after restart (local run: 5,100 acked, 5,100 stored).
- Known issues: no log retention yet; a topic log grows until deleted.

## Milestone 5: client library and load generator (v0.5.0)

- Done: `pkg/client`, a reconnecting client with jittered backoff, automatic
  resubscribe, resend of unacknowledged publishes and ACK after the handler
  returns; `internal/sim`, synthetic sensors on a fake city grid with daily
  cycles and pollution spikes; `cmd/loadgen` with PUBACK and end-to-end latency
  percentiles; `internal/brokertest`, a test harness that runs the real broker
  behind a local proxy so tests can stop and restart it.
- Tests: client pub/sub, forbidden publish, 600 messages across two broker
  restarts with none lost, publish while disconnected then resend, backoff
  jitter, simulator determinism and bounds, ACK race regression test.
- Benchmarks: see `docs/BENCHMARKS.md` (real runs, machine and commands
  recorded).
- Found and fixed: an ACK race in the broker, surfaced by the load generator.
- Known issues: fsync-per-append mode has no group commit, so it is limited by
  disk fsync latency.

## Milestone 6: gateway (v0.6.0)

- Done: `cmd/gateway` and `internal/gateway` with anonymous session tokens,
  `POST /api/v1/reports`, `GET /api/v1/sensors`, `GET /api/v1/alerts`, the
  `/api/v1/stream` WebSocket, CORS allowlist, security headers, per-IP and
  per-token rate limits, WebSocket connection limits and slow-client drop,
  Prometheus metrics on a separate port, `internal/aqi`. API in
  `docs/API.md`.
- Tests: report auth (missing, wrong key, wrong scope, expired), 13 validation
  cases including zero-width and bidi characters and invalid UTF-8, rate limits
  (session per IP, report per IP, report per token), broker unavailable, CORS
  and preflight, cross-origin POST refused, headers on every response, alert
  and reading validation, alert ordering and capacity, stream snapshot and
  updates, stream origin check, per-IP stream limit, slow stream client
  dropped, and an integration test through a real broker in both directions.
  Fuzz targets `FuzzReportInput` and `FuzzAlert`; local 20 s runs, about
  450,000 and 340,000 executions, no failures.
- Manual check: real broker, gateway and load generator; a report posted with
  curl was accepted and 50 sensors appeared in `/api/v1/sensors`.
- Not checked locally: `govulncheck` (this machine cannot reach the
  vulnerability database). CI runs it.
- Known issues: sensor and alert state is in memory and rebuilt from the
  broker on restart (alerts from the start of the log, sensors from new
  readings).

## Milestone 7: AI service (v0.7.0)

- Done: `services/ai`, a Python 3.13 package with an asyncio AMP client
  (TLS 1.3, reconnects, resends unacknowledged publishes), keyword
  classifier, character n-gram similarity, incident engine with report
  de-duplication and sensor spike detection, alert publishing, and a FastAPI
  app for health, metrics and a classify endpoint. Runs fully offline.
- Toolchain: moved Go to 1.27.5 and golangci-lint to v2.16.0 (D12), because
  the vulnerability scanner no longer builds with Go 1.24. This fixed the
  CI failure in the `govulncheck` step.
- Tests: 95 Python tests. Codec round trip and 8 malformed-frame cases, the
  length check before reading, classifier categories and severities, AQI
  matching the Go code, merge and no-merge cases, duplicate delivery, spike
  rules and cooldown, caps and expiry, payload validation, the service's
  alert flow, API status codes and body limits, and one end-to-end test that
  starts the real broker and gateway, posts two reports through the REST API
  and reads the merged alert back from the gateway.
- Evaluation: `docs/EVALUATION.md`. On the held-out synthetic test templates,
  category accuracy 0.996, severity accuracy 0.966, de-duplication pair F1
  0.931 (0.868 when incidents are crowded into one hour). The templates were
  written by the same author as the rules.
- Checks: ruff lint and format, pip-audit on the locked requirements (no
  known vulnerabilities).
- Known issues: wording outside the keyword lists becomes "other"; no LLM
  option; incidents live in memory.

## Milestone 8: dashboard (v0.8.0)

- Done: `dashboard/`, a React and Vite app with an SVG map of sensors and
  alerts, an alert feed, filters by category and minimum severity, a
  connection status indicator, and a WebSocket client that reconnects with
  backoff. The AI service now counts a nearby sensor as backing a report only
  when its AQI is above "moderate"; otherwise the reading is shown as context.
- Tests: 44 Vitest tests. Message validation (15 bad alert cases, bad
  sensors, oversized and non-JSON messages), state updates and caps, reconnect
  timing and clean stop, the stream URL, and the UI: status, filters,
  selection, and report text that contains HTML staying text.
- Manual check: ran the broker, gateway, AI service and 60 simulated sensors
  with spikes. The AI service raised two sensor alerts and one alert from a
  posted report. The dashboard's stream client, run under Node against the
  real gateway, received the snapshot first with no invalid messages. The
  stream upgrade returned 101 for the allowed origin and 403 for another.
- Not checked: the page in a real browser. The browser available to this
  project cannot open localhost pages.
- Checks: ESLint, TypeScript, production build, `npm audit` (0 known
  vulnerabilities).

## Milestone 9: compose, metrics, end-to-end test (v0.9.0)

- Done: Dockerfiles for the Go services, the AI service and the dashboard;
  `docker-compose.yml` with certificate and token setup, broker, gateway, AI
  service, 150 simulated sensors, dashboard and an optional Prometheus;
  `scripts/gen-env.sh`; the `probe` health check; a guard in `loadgen`
  against non-local targets; `certgen` now replaces certificates that expire
  within a week.
- End-to-end test, 19 checks, all passing locally in about 30 seconds on
  prebuilt images: only gateway and dashboard published and only on
  127.0.0.1; no container runs as root; sensor readings reach the gateway; a
  report becomes an alert; a sensor spike becomes an alert; oversized reports
  and bad session tokens are refused; the stream accepts the dashboard origin
  (snapshot first) and refuses another; CORS allows only the dashboard; the
  dashboard is served with its CSP and refuses POST; after a broker restart a
  new report is accepted and becomes an alert; Prometheus scrapes the broker,
  gateway and AI service.
- Image sizes: Go services 54 MB, AI service 201 MB, dashboard 82 MB.
- Local builds in this environment needed the network proxy's certificate
  added at build time; that is done by a wrapper outside the repo, and the
  committed Dockerfiles are what CI builds.

## Milestone 10: README, docs, demo (v0.10.0)

- Done: `README.md` with the pitch, a Mermaid diagram, the protocol summary,
  how to run and test, real benchmark numbers, the security design and the
  roadmap; `docs/SECURITY.md`; `scripts/demo.sh`.
- Benchmarks re-run with the Go 1.27.5 build (docs/BENCHMARKS.md): 9,932
  msg/s at the offered load with PUBACK p99 0.52 ms, and 212,423 msg/s at
  full speed, both with 0 errors.
- Demo run: four reports produced three report alerts, with the two smoke
  reports near the mill merged into one, plus sensor alerts from a spike.
  It also showed that one spike can raise more than one sensor alert; that
  is listed on the roadmap.

## Milestone 11: browser tests, one alert per spike, optional model (v0.11.0)

- Done: Playwright tests of the dashboard in Chromium and Firefox, run in CI
  after the end-to-end check (D16); sensor alerts from one spike merged into
  one incident and recovered ones cleared (D17); the end-to-end check now
  matches the `mixed` source by its real name; an optional local language
  model for unclear reports, off by default (D18), tested against a fake
  server.
- Live run of the compose stack for about seven minutes with a spike every
  40 seconds: six sensor alerts, each covering 3 to 6 sensors, one per spike
  that crossed the threshold; the three oldest had been cleared. Before this
  change one spike raised two or three alerts.
- Offline evaluation unchanged: category accuracy 0.996, macro F1 0.856,
  severity accuracy 0.966, dedup F1 0.931.

## After milestone 11: licence and demo

- MIT licence added at the owner's request (LICENSE, README, package
  metadata).
- Demo: `scripts/record-demo.sh` records a narrated walkthrough (D19). Run
  on 2026-12-14: 80 seconds, test passed in Chromium with no console errors.
- Sensor alert summaries now say how many sensors are above unhealthy
  levels, and cleared alerts name their last unhealthy reading.
- `AIRMESH_CLEAR_AFTER` sets how long a recovered sensor alert waits before
  it is cleared (default 120 seconds).

## After milestone 11: pollution map and place search

- The dashboard is now a map of the fictional city with a pollution layer
  estimated between sensors, zoom and pan, a place search and click-anywhere
  estimates (D20).
- Tests: 69 dashboard unit tests (estimate, colours, search, sea, place card)
  and a browser test that the layer is drawn, a search shows the air at a
  place and a click on the map shows the air at that point, in Chromium and
  Firefox. Run on 2026-12-14: 19 stack checks and 12 browser tests passed.
- Demo re-recorded on 2026-12-14 with the map segment: 79 seconds, passed in
  Chromium with no console errors. Screenshots in `docs/img` replaced.

## After milestone 11: real data for Tirana

- The owner changed the project rules to allow real places in Tirana and
  read-only outside services. The service area moved from the made-up city
  to Tirana (D21).
- Live mode: `cmd/feeder` reads Sensor.Community particle sensors every 5
  minutes and the CAMS model through Open-Meteo every 30, with no account
  or key (D22). Simulated mode keeps 150 made-up sensors over Tirana and is
  what the tests use.
- The dashboard shows OpenStreetMap tiles, says whether it shows live or
  simulated data, falls back to the model where no sensor is near and says
  so, and searches OpenStreetMap through the gateway on Enter (D23).
- Tests run on 2026-12-18: Go race tests, lint and a fuzz smoke run; 131
  Python tests; 74 dashboard unit tests; 21 stack checks and 14 browser
  tests (7 in Chromium and Firefox) on the simulated stack with all outside
  services off. The feeder and the OpenStreetMap search were tested against
  recorded and fake responses only: the build machine could not reach
  Sensor.Community, Open-Meteo or OpenStreetMap, so the first live run has
  not been checked.
- Demo re-recorded on 2026-12-18 in simulated mode: 80 seconds, passed in
  Chromium with no console errors. The screenshots have no map tiles for the
  same network reason.

## Friendlier design for PC and phone (2026-12-18)

- New teal and sky colours, a header with the logo and data label, rounded
  panels, filter chips, and an "Air in Tirana now" card with the middle AQI of
  measured sensors and plain advice for that level.
- Touch: bigger controls on touch screens, pinch to zoom on the map, and a
  stacked layout under 900 px that never scrolls sideways. Dark mode follows
  the system setting.
- Demo now also records a phone tour (Pixel 7 size, touch).
- Tests: 77 dashboard unit tests; 21 stack checks and 14 browser tests pass;
  demo recorded.
