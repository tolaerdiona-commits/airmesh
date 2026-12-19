# Decisions

One entry per real choice: what, why, alternatives.

## D1. Theme: air quality

- **What:** sensors stream PM2.5, PM10, NO2 and O3 readings; residents report
  smoke, dust and smells; alerts are pollution spikes and resident incidents.
- **Why:** readings are a natural high-rate stream for the broker, and resident
  reports give the AI service real text to classify and de-duplicate.

## D2. Go module layout

- **What:** one Go module, `cmd/` for binaries, `internal/` for broker and
  gateway code, `pkg/client` for the reusable client library.
- **Why:** one `go test ./...` covers every Go path; `pkg/` signals the only
  public API. **Alternative:** a module per service, which adds release
  overhead without benefit at this size.

## D3. Tooling

- **What:** golangci-lint v2 (standard set plus gosec, errorlint, revive),
  gofmt/goimports, gitleaks v8.28.0 in a pre-commit hook and CI, govulncheck.
- **Why:** gosec covers common network and crypto mistakes; gitleaks scans
  staged changes and full history.
- **CI actions are pinned to commit SHAs**, with the tag in a comment, so a
  moved tag cannot change what runs.

## D4. Frame format

- **What:** 4-byte length prefix, then a fixed 13-byte header (version, type,
  flags, id, topic length), topic, payload. Big-endian.
- **Why:** the length prefix lets the reader reject oversize frames before
  allocating; a fixed header keeps decoding branch-free until the topic.
  **Alternatives:** varint lengths (smaller, but harder to bound and fuzz),
  JSON lines (no binary payloads, ambiguous framing), protobuf (adds a
  dependency and code generation for a header this small).
- Topic names are restricted to lowercase ASCII so they can be used as file
  names for the topic log without escaping.

## D5. Tokens: HMAC-SHA256, not a JWT library

- **What:** `base64url(JSON claims).base64url(HMAC-SHA256)` with subject, topic
  ACLs and expiry; at most 24 h lifetime; key from `AIRMESH_TOKEN_KEY`;
  `hmac.Equal` for the comparison.
- **Why:** one algorithm, no `alg` header to downgrade, about 100 lines on the
  standard library. **Alternative:** a JWT library, which brings algorithm
  negotiation we do not need.
- `tokengen -out DIR -every 30m` re-mints role tokens into files; clients read
  the file on every (re)connect, so short-lived tokens rotate without restarts.

## D6. Durability model

- **What:** one append-only file per topic, CRC32C per record, dense offsets,
  in-memory index rebuilt on start, torn tail truncated. PUBACK is sent after
  the write reaches the OS; a background fsync runs every 100 ms by default,
  or after every message with `-fsync-interval=-1`.
- **Why:** survives a killed broker process (tested with SIGKILL) at high
  throughput. A power loss can lose up to one fsync interval of acknowledged
  messages unless per-message fsync is enabled; this is documented, not hidden.
- **Alternatives:** fsync before every PUBACK by default (much lower
  throughput), segment files with retention (on the roadmap).

## D7. Delivery and backpressure

- **What:** durable named subscriptions keep a cursor (offset after the highest
  cumulative ACK), flushed atomically every second and on shutdown. Delivery
  reads from the log, so a lagging consumer costs disk reads, not memory. Each
  connection has a bounded send queue; if it stays full for `SendTimeout`
  (2 s) the connection is closed. At most 256 unacked messages per
  subscription.
- **Why:** the broker never blocks on one client, and a dropped client
  resumes from its cursor after reconnecting, so dropping is safe.
- A newer subscriber with the same durable name takes over from an older one,
  which makes reconnects after a half-open TCP connection immediate.

## D8. Metrics without a client library

- **What:** `internal/metrics` writes the Prometheus text format for counters,
  gauges and histograms.
- **Why:** the official client pulls in several modules; we need four metric
  types. **Alternative:** `prometheus/client_golang`.

## D9. Client reconnect and test harness

- The client resends unacknowledged publishes after a reconnect, so delivery is
  at least once; consumers must tolerate duplicates (readings carry an `id`).
- Backoff uses full jitter (random between 0 and the capped exponential delay)
  so many sensors do not reconnect in step after a broker restart.
- Tests run the real broker behind a small TCP proxy. Restarting the broker on
  the same port was flaky (the port is sometimes still in use), and a proxy
  keeps the address stable without sleeps or retries.
- A delivery is recorded before it is queued. If the queue then rejects it, the
  connection is closing anyway, and a durable subscriber may see that offset
  flagged as a redelivery, which the flag allows ("may have been delivered").

## D10. Gateway

- WebSocket library: `github.com/coder/websocket` v1.8.15. The standard
  library has no WebSocket server, and writing RFC 6455 framing by hand is a
  security risk for no gain. coder/websocket has no dependencies of its own,
  checks the Origin header by default, and takes contexts for timeouts.
  Pinned to v1.8.16 once the project moved to the Go 1.27 toolchain (D12).
- The origin check is done twice: the gateway's own exact-match allowlist runs
  first, then the library's host check with the same list. The library's
  "skip verification" option is never used.
- Residents get anonymous session tokens from the gateway, signed with a
  separate key (`AIRMESH_SESSION_KEY`). If it shared the broker key, a resident
  token could also log in to the broker.
- Rate limits apply per IP and per session token, as the brief asks. The IP is
  the TCP peer address; `X-Forwarded-For` is ignored because nothing in front
  of the gateway is trusted to set it.
- REST handlers set read and write deadlines per request through
  `http.ResponseController` instead of server-wide timeouts, because a
  server-wide write timeout would also cut long-lived WebSocket connections.
- Sensor updates are batched and pushed at most once a second. At 10,000
  readings a second, per-reading pushes would swamp browsers.
- Messages from the broker are validated and re-encoded before they reach a
  browser, so a compromised publisher cannot send arbitrary JSON to the
  dashboard.

## D11. AQI

- PM2.5 breakpoints are the 2024 EPA revision (40 CFR Part 58, Appendix G,
  Table 2). The regulation lists Hazardous as "225.5 and above"; the upper end
  used to scale 301 to 500 (325.4 µg/m³) follows EPA's technical assistance
  document and was not re-checked against that document in this project.
- The index is meant for 24-hour averages. AirMesh shows it on the latest
  reading and labels it as an indication.

## D12. Go toolchain

- `go.mod` sets `go 1.26` as the minimum (coder/websocket v1.8.16 needs it) and
  pins `toolchain go1.27.5`, the newest Go release on the Go module proxy when
  this was written. Go 1.24, used for milestones 1 to 6, no longer gets
  security fixes, and govulncheck v1.11.0 needs Go 1.26 or later to build.
- golangci-lint is v2.16.0 and is built from source with the pinned toolchain
  (`install-mode: goinstall` in CI), because it refuses to lint code that
  targets a newer Go than the one it was built with.
- The numbers in BENCHMARKS.md were measured with go1.24.7 and are kept as
  recorded. They have not been re-run with 1.27.5.

## D13. AI service

- **Rules, not a model.** Category comes from weighted keyword stems (English
  and some Albanian), severity from symptom words plus the nearest sensor's
  AQI. It runs offline with no downloads, is fast, and every decision can be
  explained. The cost is coverage: wording outside the lists falls to "other".
  A small local model would cover more wording but adds a large download and
  makes results harder to explain; it is on the roadmap.
- **No LLM.** The brief allows an optional, off-by-default LLM. None is
  implemented. If one is added, report text must stay data: it goes in a
  user message, never in the system prompt, and the model's output is parsed
  into the same fixed fields and validated like any other input.
- **Text similarity** is a hashed character 3 to 5-gram vector with cosine
  similarity, not a learned embedding. It handles typos and shared phrasing,
  not meaning. On the synthetic data, place, time and category do most of the
  de-duplication; text similarity decides only when categories differ.
- **Thresholds** (500 m, 30 minutes, similarity 0.03 for the same category and
  0.35 for different ones) were chosen on the dev templates only. Results on
  the separate test templates are in `EVALUATION.md`.
- **Sensor spikes** need two readings in a row at or above 35.5 µg/m³ PM2.5
  (the start of the "unhealthy for sensitive groups" band) and at least twice
  the sensor's running baseline, with a 10-minute cooldown per sensor. One
  noisy reading does not raise an alert.
- **State is in memory.** On start the service reads the whole `reports` log
  without a durable cursor, so incidents are rebuilt after a restart.
  Incidents older than two hours are not published again. Readings are read
  live only, so sensor baselines start again after a restart.
- **Limits:** 5,000 sensors and 2,000 incidents in memory (the oldest incident
  is dropped first), reports up to 8 KB, readings up to 4 KB.
- **HTTP:** FastAPI on 127.0.0.1:8090 with `/healthz`, `/metrics` and
  `POST /v1/classify` (for testing; 4 KB body limit, enforced while reading
  even without a Content-Length). The OpenAPI and docs pages are turned off.
- **Dependencies:** fastapi 0.168.0 and uvicorn 0.56.0 at run time; pytest,
  pytest-asyncio, ruff and pip-audit for development. All pinned in
  `services/ai/uv.lock`. Prometheus output is written by hand (about 40
  lines) instead of adding prometheus-client. The tests call the ASGI app
  directly instead of adding httpx.

## D14. Dashboard

- **React 19, Vite 8, TypeScript 6** as the brief asks. TypeScript is 6.0.3,
  not 7, because typescript-eslint 8.75 supports TypeScript below 6.1.
- **The map is plain SVG** of the synthetic city: districts, one dot per
  sensor colored by EPA AQI band, and a ring per alert sized by severity. No
  map tiles, fonts or scripts are loaded from anywhere else, so the page
  makes no outside requests and needs no API key.
- **Every message is validated in the browser** (`src/validate.ts`) with the
  same limits the gateway uses, even though the gateway already validated it.
  Bad entries are dropped one by one; a message over 2 MB is dropped whole.
- **Report text is only ever rendered as React text.** ESLint forbids
  `dangerouslySetInnerHTML`, `innerHTML` and `outerHTML` in the dashboard
  code, and a test renders a summary containing an `<img onerror>` tag and
  checks that no image element appears.
- **Reconnect** uses capped, jittered backoff (0.5 s doubling to 15 s). Each
  new connection starts with a full snapshot from the gateway, so the client
  keeps no replay state.
- **The gateway URL** is set at build time with `VITE_GATEWAY_URL` (default
  `http://localhost:8080`). The gateway must list the dashboard's origin in
  `AIRMESH_ALLOWED_ORIGINS`; other origins get `403` on the stream.
- **Dependencies:** react and react-dom at run time. Vite, the React plugin,
  TypeScript, ESLint with typescript-eslint and the React hooks plugin,
  Vitest, jsdom and Testing Library for development. Exact versions,
  `package-lock.json` committed, `ignore-scripts=true` so no package install
  script runs.

## D15. Containers and compose

- **One Go image** builds every command (`broker`, `gateway`, `loadgen`,
  `certgen`, `tokengen`, `probe`) and compose picks the command. The final
  stage is distroless `static-debian12:nonroot` (uid 65532): no shell, no
  package manager. Base images are pinned by digest.
- **`probe`** is a 100-line health check for the distroless images, which
  have no curl. It only accepts literal loopback addresses, so it cannot be
  pointed at another host.
- **AI image:** `python:3.13-slim`, runs as uid 65532. Runtime packages are
  installed from `services/ai/requirements.lock` with `--require-hashes
  --no-deps --only-binary=:all:`. That file is exported from `uv.lock`
  (`make py-lock`) and CI fails if the two disagree. The service runs from
  `PYTHONPATH`, so no build backend is installed in the image.
- **Dashboard image:** built with Node 22, served by
  `nginx-unprivileged` (uid 101). The CSP's `connect-src` is written at build
  time from `VITE_GATEWAY_URL`, so the page can only talk to that one gateway.
  Only GET and HEAD are served.
- **Compose:** only the gateway (8080) and dashboard (3000) are published, on
  `127.0.0.1`. Every service is read-only with all capabilities dropped and
  `no-new-privileges`. Keys come from `.env` (`scripts/gen-env.sh` writes
  random ones and refuses to overwrite); compose refuses to start without
  them. `certgen` runs on every start and regenerates the dev certificate
  when it is missing or expires within a week. `tokens-init` mints 24-hour
  role tokens and `tokens` re-mints them every 12 hours. Prometheus is behind
  the `metrics` profile and publishes no port.
- **Load generator guard:** `loadgen` resolves its target and refuses
  anything outside loopback and private ranges, so it cannot be pointed at a
  host outside the machine or the Docker network.
- **End-to-end test** (`scripts/e2e.sh`, `scripts/e2e.py`, standard library
  only) builds and starts the stack, runs the checks and removes everything,
  volumes included. CI runs it after the other jobs pass.

## D16. Browser tests

- **Playwright** (`@playwright/test` 1.63.0, dev dependency, exact pin) runs
  the dashboard in real Chromium and Firefox against the compose stack. The
  browsers come from the official image
  `mcr.microsoft.com/playwright:v1.63.0-noble`, pinned by digest, rather than
  a download at test time. The image and the npm package must have the same
  version.
- The tests check that the page connects and draws live sensors with no
  console errors, that a posted report shows up in the feed and can be
  selected on the map, that HTML in report text stays text, that the filters
  work, and that the CSP stops the page from reaching any other host.
- The tests honour the gateway's rate limits (they wait for `Retry-After`)
  rather than raising them for testing, so a full run takes about three
  minutes.

## D17. One alert per sensor spike, and cleared alerts

- A pollution spike moves over several sensors. Each sensor crossing the
  unhealthy level used to start its own incident when it was more than the
  report merge radius (500 m) from the first, so one spike raised two or
  three alerts. Sensor readings now join an open incident that already has
  sensors within 2 km, and the incident's position moves to the mean of its
  sensors.
  Reports keep the 500 m radius, so two unrelated reports a kilometre apart
  stay separate.
- A sensor-only incident is cleared once no update has arrived for two
  minutes and every sensor in it has a fresh reading below the unhealthy
  level. The AI service publishes the alert again with `status: "cleared"`.
  An incident with resident reports is never cleared automatically, because
  sensors recovering does not mean the reported problem went away. A sensor
  that has gone silent keeps the incident open.
- `status` is optional on the wire and a missing one means `active`, so
  older publishers still work. The gateway and dashboard refuse any other
  value. The dashboard hides cleared alerts unless "Show cleared alerts" is
  ticked.

## D18. Optional local language model

- Off by default. It is turned on only by `AIRMESH_LLM_URL` and
  `AIRMESH_LLM_MODEL`, and talks to any OpenAI-compatible chat endpoint
  (`/v1/chat/completions`), which Ollama, llama.cpp's server and vLLM all
  offer. No API key is used, so it never needs a paid account.
- Only the Python standard library (`http.client`) is used for the call, so
  no dependency is added.
- The model is asked only about reports the offline classifier is unsure of
  (confidence below 0.6, or category `other`) and only for reports less than
  ten minutes old, so replaying the report log after a restart does not call
  it thousands of times.
- The model can only choose a label from the fixed lists. Its reply is
  parsed strictly and anything else falls back to the offline result, so a
  report written as instructions can at worst change its own label. See
  docs/SECURITY.md.
- The endpoint must be on a loopback or private address, because the point
  is a local model and because report text should not leave the machine or
  network by accident.
- It is tested against a fake local server. Accuracy with a real model has
  not been measured, so the README makes no claim about it.

## D19. Demo recording

- `scripts/record-demo.sh` drives the dashboard with Playwright in the same
  pinned image as the browser tests and records a video. Captions are added
  to the page through the DOM, which the CSP allows, so the dashboard itself
  has no demo code.
- The recording only posts synthetic reports with made-up places and waits
  for the load generator's spikes; nothing leaves localhost.
- For the recording the stack runs with spikes every 20 seconds and
  `AIRMESH_CLEAR_AFTER=30`, so the video is about 80 seconds rather than
  four minutes. The default stays at 120 seconds.
- Videos and the recorded screenshots are not committed (large binaries).
  The README shows three screenshots of live mode, taken on a laptop with
  internet access, about 2.4 MB together in `docs/img`.
- One exception: a made-up smoke scenario (a two-minute MP4 compressed to
  2.7 MB in `docs/media`, and four screenshots in `docs/img/smoke`), kept
  because it shows what alerts look like, which live data rarely triggers.
  It was recorded with simulated sensors over a still map image, and it is
  labelled as made up on screen and in the README.

## D20. An offline map with an estimated pollution layer (replaced by D22)

- The dashboard draws the fictional city itself (coast, river, parks, roads
  and named places in `dashboard/src/city.ts`) instead of using map tiles or
  a geocoding service. The project rules allow only made-up places and no
  connections outside localhost, and the dashboard CSP allows no other
  hosts, so a tile server or a place search service would break both.
- The pollution layer is an inverse distance weighted average (power 2) of
  the sensors within 1.5 km of each point, drawn on a 96 by 64 canvas that
  the browser smooths as it stretches it over the map. Points with no
  sensor within 1.5 km are left blank and get "no estimate" rather than an
  invented value. The sea is never shaded. It is redrawn at most once a
  second as readings arrive. This is an indication between sensors, not a
  dispersion model.
- Search runs in the browser over the city's districts, landmarks and
  streets. It folds case and accents and ranks names that start with the
  query first. Clicking anywhere on the map gives the same estimate for
  that point.
- Zoom and pan use a CSS transform on the stacked layers, so labels and
  markers are scaled back down by the zoom to stay readable.
- No new dependency: plain SVG, canvas and React.

## D21. Real data for Tirana

- **What:** the service area is Tirana, Albania: latitude 41.29 to 41.37,
  longitude 19.74 to 19.90, about 13 by 9 km. It is defined once per
  language (`internal/tirana`, `services/ai/src/airmesh_ai/geo.py`,
  `dashboard/src/types.ts`). The owner changed the project rules to allow
  real places in Tirana and read-only outside services for air quality,
  map tiles and place search.
- The box has almost the same size as the old made-up city in kilometres,
  so the AI service's distances (500 m report merging, 2 km plume merging)
  and its evaluation results are unchanged.
- A short built-in list of 12 places (squares, parks, landmarks,
  neighbourhoods) gives offline search and names alerts ("Smoke near
  Skanderbeg Square"). Each coordinate comes from the place's English
  Wikipedia article, read on 2026-12-18. An alert more than 2.5 km from all
  of them is "near Tirana".
- Resident reports in tests and demos stay synthetic; their places are now
  real Tirana places.

## D22. Live sources: Sensor.Community and the CAMS model, no keys

- **What:** `cmd/feeder` polls the Sensor.Community data API
  (`/airrohr/v1/filter/area=lat,lon,km`, outdoor PM sensors inside the
  box) every 5 minutes, and Open-Meteo's air quality API (CAMS European
  model, `current=pm2_5,pm10,nitrogen_dioxide,ozone`) every 30 minutes for
  a 3 by 4 grid in one request. Each value is published once, with
  `source` and `kind` ("sensor" or "model"). Low-cost sensors do not
  measure NO2 or O3, so those fields became optional.
- **Why these:** both need no account, key or payment, and their terms allow
  this use with attribution (Sensor.Community: ODbL; Open-Meteo:
  non-commercial, CC BY 4.0, credit CAMS). **Alternatives:** OpenAQ v3 and
  the World Air Quality Index project have the official Albanian stations
  but need an API key; IQAir needs a key and limits reuse. OpenAQ is the best
  next step, with the key read from an environment variable.
- **Coverage:** Sensor.Community has only a handful of particle sensors in
  Tirana, so the model fills the gaps. The dashboard estimates from sensors
  within 1.5 km first and uses model points (within 9 km) only where no
  sensor is near, drawn fainter and labelled as a model estimate. Model
  readings are never used by the AI service, so they cannot raise or back an
  alert.
- **Simulated mode** stays: 150 made-up sensors over Tirana, every reading
  marked `simulated`. The end-to-end and browser tests use it with all
  outside services turned off, so CI does not depend on anyone's API.
  Compose picks the mode with the `live` and `simulated` profiles.
- The feeder refuses HTTP upstreams, URLs with a query, a polling interval
  faster than the sources allow, and a broker outside loopback or private
  networks. No new dependency.

## D23. OpenStreetMap tiles and search

- **Map:** the dashboard draws OpenStreetMap's standard tiles under its own
  SVG overlay and pollution canvas, in Web Mercator so the layers line up.
  It shows the whole area at zoom 13 and adds sharper tiles for only the
  visible part when zoomed in, as the tile usage policy asks. The page sends
  no referrer anywhere else; tiles send the page's origin, because the tile
  server requires a referrer. The CSP's `img-src` names exactly one tile
  host, set at image build time (`VITE_TILE_URL`, empty for no tiles).
  Attribution is always shown on the map. **Alternative:** Leaflet, which
  would add a dependency and replace the tested overlay for a feature this
  small.
- **Search:** typing shows matches from the built-in list only. Pressing
  Enter asks the gateway, which asks Nominatim with `bounded=1`, the Tirana
  viewbox and `countrycodes=al`. The gateway sends at most one request a
  second in total, caches answers for a day, identifies itself with a
  User-Agent, and rate limits searches per IP. Results outside the box are
  dropped and names are validated like report text. Nominatim's policy
  forbids search-as-you-type, so the dashboard never does it.
- The dashboard keeps talking only to the gateway (`connect-src` is
  unchanged); only the gateway and the feeder make outside requests.
