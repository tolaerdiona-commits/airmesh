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
