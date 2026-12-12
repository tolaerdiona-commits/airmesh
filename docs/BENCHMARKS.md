# Benchmarks

Every number here comes from a real run of `cmd/loadgen` against `cmd/broker`
on one machine over loopback. They show what this code did on this machine,
not what it will do elsewhere.

## Machine

- Cloud VM, 4 vCPU Intel Xeon @ 2.30 GHz, 15 GB RAM, Linux 6.18
- Virtual disk (`/dev/vda`) with an ext-family filesystem
- go1.24.7, binaries built with `make build`
- Broker and load generator on the same host, talking over 127.0.0.1 with TLS 1.3

## Setup

```sh
make build
bin/certgen -out certs
export AIRMESH_TOKEN_KEY=...            # 32 random bytes, base64, kept out of the repo
bin/tokengen -out tokens -ttl 2h        # role tokens
bin/tokengen -sub latency -subscribe readings -ttl 2h > tokens/latency.token
```

## Run A: 2,000 sensors at their normal rate

Broker:

```sh
bin/broker -addr 127.0.0.1:7443 -metrics-addr 127.0.0.1:9101 -data ./data \
  -max-conns-per-ip 5000
```

Load generator (2,000 sensors, one connection each, 5 readings/s each, 30 s):

```sh
bin/loadgen -sensors 2000 -rate 5 -duration 30s -ca certs/ca.crt \
  -token-file tokens/sensors.token -latency-token-file tokens/latency.token
```

| Run | Acked | Throughput | PUBACK p50 | p90 | p99 | max | Publish to delivery p50 | p99 |
|---|---|---|---|---|---|---|---|---|
| 1 | 297,943 | 9,931 msg/s | 0.18 ms | 0.34 ms | 0.56 ms | 6.26 ms | 0.23 ms | 0.64 ms |
| 2 | 297,938 | 9,931 msg/s | 0.18 ms | 0.34 ms | 0.59 ms | 26.58 ms | 0.23 ms | 0.68 ms |
| 3 | 297,950 | 9,931 msg/s | 0.18 ms | 0.35 ms | 0.58 ms | 8.59 ms | 0.24 ms | 0.66 ms |

All three runs: 0 errors, 0 reconnects, and the latency subscriber received
every acknowledged message. Throughput here is the offered load; the broker
kept up with it.

## Run B: maximum publish rate, default fsync (every 100 ms)

The per-connection rate limit is raised so it does not cap the test.

```sh
bin/broker -addr 127.0.0.1:7443 -metrics-addr 127.0.0.1:9101 -data ./data \
  -max-conns-per-ip 5000 -publish-rate 100000 -publish-burst 100000
bin/loadgen -sensors 400 -conns 50 -rate 0 -duration 20s -ca certs/ca.crt \
  -token-file tokens/sensors.token -latency-token-file tokens/latency.token
```

| Acked | Throughput | PUBACK p50 | p90 | p99 | max |
|---|---|---|---|---|---|
| 3,441,073 | 172,050 msg/s | 1.77 ms | 4.51 ms | 8.77 ms | 170.97 ms |

0 errors, 0 reconnects. The single latency subscriber could not keep up at
this rate: it had received 2,198,279 messages when the run ended, so its
delivery latency (p50 5.9 s) measures its own backlog, not the broker's
publish path.

## Run C: maximum publish rate, fsync on every append

Same as Run B with `-fsync-interval=-1ns` and no latency subscriber.

| Acked | Throughput | PUBACK p50 | p90 | p99 | max |
|---|---|---|---|---|---|
| 174,609 | 8,712 msg/s | 46.15 ms | 49.87 ms | 54.34 ms | 59.94 ms |

0 errors, 0 reconnects. Every append waits for its own fsync and appends to a
topic are serialised, so throughput is bounded by the disk's fsync latency.
Group commit would raise this; it is on the roadmap.

## What these runs found

The first version of Run A showed occasional reconnects. The broker log said
the client had acknowledged an offset that was not delivered. The cause was a
race in the broker (it recorded a delivery only after queueing it), fixed in
`fix(broker): record a delivery before queueing it`, with a regression test.
Numbers from before the fix are not reported.

## Re-run with the Go 1.27.5 toolchain (milestone 10)

The project moved from go1.24.7 to go1.27.5 after the runs above (see
DECISIONS D12). Runs A and B were repeated on the same machine with the new
build, using the same commands. Run B was run without the latency subscriber.

| Run | Acked | Throughput | PUBACK p50 | p90 | p99 | max | Publish to delivery p50 | p99 |
|---|---|---|---|---|---|---|---|---|
| A, 1 | 297,966 | 9,931 msg/s | 0.17 ms | 0.32 ms | 0.53 ms | 7.19 ms | 0.22 ms | 0.60 ms |
| A, 2 | 297,977 | 9,932 msg/s | 0.17 ms | 0.32 ms | 0.52 ms | 8.06 ms | 0.22 ms | 0.59 ms |
| B | 4,248,643 | 212,423 msg/s | 1.43 ms | 3.45 ms | 6.78 ms | 320.69 ms | n/a | n/a |

0 errors and 0 reconnects in all three. In Run A the latency subscriber
received every acknowledged message. Run B's higher figure than before is
partly because no subscriber was reading the topic this time, so treat it as
a separate measurement, not a speed-up from the new toolchain.
