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
