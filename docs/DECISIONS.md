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
