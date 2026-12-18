# Security design

AirMesh is a portfolio project that runs on one machine. This page says what
it defends against, how, and what it does not cover. It is not a claim that
the system is safe to run on the open internet.

## What is protected

- **The broker** from clients that send malformed, oversized or endless
  input, try to read or write topics they have no right to, or open too many
  connections.
- **The gateway** from browsers on other sites (CSRF, cross-site WebSocket
  hijacking), oversized or malformed reports, and floods of requests.
- **The AI service** from report text that tries to change what it does.
- **The dashboard** from report text that tries to run script in the page.
- **The repository** from leaked secrets.

## Transport

- Broker connections use TLS 1.3 only (`internal/tlsutil`). Clients verify
  the broker certificate against a CA file. No code, test code included,
  turns certificate verification off.
- Dev certificates are created at startup by `certgen` into a Docker volume
  and are never committed. The CA private key is thrown away after signing.
  `certgen` regenerates a certificate that expires within a week.
- The gateway serves plain HTTP on `127.0.0.1` by default. It can serve
  HTTPS (TLS 1.3) with `-tls-cert` and `-tls-key`. The compose stack uses
  plain HTTP because it only listens on loopback.

## Authentication and authorisation

- **Broker tokens:** `base64url(claims).base64url(HMAC-SHA256)` with the
  topics a client may publish to and subscribe to, and an expiry of at most
  24 hours. The MAC is compared in constant time. The key comes from
  `AIRMESH_TOKEN_KEY`. Each role (sensors, gateway, AI service) gets its own
  token with only the topics it needs. In compose, tokens last 24 hours and
  are re-minted every 12.
- **Resident sessions:** anonymous 15-minute tokens signed with a separate
  key, `AIRMESH_SESSION_KEY`. The subject is random and names no person or
  IP address.
- Keys come only from environment variables. `.env.example` holds
  placeholders; `scripts/gen-env.sh` writes random keys into `.env`, which is
  ignored by git. Compose refuses to start without them.

## Input handling

- **Protocol:** the frame length is checked against the 64 KiB limit before
  any buffer is allocated. Every header field and topic name is validated.
  Unknown frame types, versions and flags are refused. The decoder is fuzzed
  (`go test -fuzz`), with a short fuzz run in CI.
- **Sockets:** every read and write has a deadline. `CONNECT` must arrive
  within 5 seconds. Heartbeats close silent connections.
- **Limits:** connections per IP, publishes per second per connection (token
  bucket), subscriptions per connection, and 256 unacknowledged messages per
  subscription. A slow consumer is disconnected rather than buffered without
  limit.
- **Gateway:** bodies over 4 KB are refused, JSON is decoded strictly
  (unknown fields and trailing data refused), report text must be 3 to 500
  characters with no control, zero-width or bidi characters, and locations
  must be inside the Tirana service area. Sessions and reports are rate limited
  per IP and per token.
- **AI service:** its HTTP API takes only `{"text"}` up to 500 characters,
  with a 4 KB body limit enforced while reading. Messages from the broker
  are validated before use; invalid ones are counted and dropped. The
  incident and sensor tables have fixed caps.
- **Dashboard:** every message from the gateway is validated again in the
  browser. Report text is only rendered as React text; ESLint forbids
  `dangerouslySetInnerHTML`, `innerHTML` and `outerHTML`, and a test checks
  that HTML in a report stays text. Place search matches a built-in list
  while typing; only on Enter is the query (capped at 60 characters) sent
  to the gateway, which may pass it to Nominatim. Results are validated in
  the gateway and again in the browser and rendered only as text. The only
  outside host the page may load from is the map tile server, and only for
  images (`img-src`).

## Report text is untrusted

Report text is classified by an offline keyword and similarity model in the
AI service. The text is only ever data: it cannot change prompts, settings,
topics or what the service publishes, beyond being classified like any other
report. Tests include reports written as instructions.

A local language model can be turned on (`AIRMESH_LLM_URL`); it is off by
default. When on:

- The endpoint must resolve to a loopback or private address, checked at
  start and before every call; plain HTTP connects to the address that
  passed the check. URLs with credentials, a query or a fragment are refused.
  No API key is sent.
- The system prompt is fixed. The report goes in the user message as a JSON
  string, capped at 2,000 characters. No tools or functions are offered.
- The reply is read up to 64 KB and accepted only if it is a JSON object whose
  `category` and `severity` are exact members of the fixed lists. Anything
  else, an error or a timeout keeps the offline result.
- Only fresh reports the offline classifier is unsure of are sent, two calls
  at a time at most, so a flood of reports cannot queue unbounded calls.

## Browser protections

- **CORS:** an exact allowlist from `AIRMESH_ALLOWED_ORIGINS`; wildcards are
  refused at startup. Preflights from other origins get `403`.
- **WebSocket:** the upgrade is refused with `403` when the `Origin` header
  is not on the list.
- **Headers:** the gateway, the AI service and the dashboard send a
  Content Security Policy, `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: DENY` and `Referrer-Policy: no-referrer`. The gateway's
  responses are JSON, so its CSP is `default-src 'none'`. The dashboard's
  CSP allows scripts and styles only from itself and network requests only
  to the configured gateway, and it also sends a `Permissions-Policy` that
  turns off camera, microphone, location and payment.

## Containers and network

- Only the gateway (8080) and dashboard (3000) publish ports, and only on
  `127.0.0.1`. The broker, AI service and Prometheus are reachable only
  inside the Docker network. Outside Docker, every service binds `127.0.0.1`
  by default.
- Every container runs as a non-root user, with a read-only filesystem, all
  Linux capabilities dropped and `no-new-privileges`. The Go services use a
  distroless image with no shell. Base images are pinned by digest. No
  secret is built into an image.
- The load generator and the feeder refuse broker addresses outside
  loopback and private address ranges.
- Outside connections, all read-only and HTTPS only: the feeder to
  Sensor.Community and Open-Meteo, the gateway to Nominatim, the browser to
  the OpenStreetMap tile server. Their hosts come from configuration, not
  from data. Every upstream answer is size limited, parsed strictly,
  bounded to the Tirana area and validated again downstream, so a broken or
  hostile upstream can at worst show wrong numbers, never run code. In
  simulated mode with `AIRMESH_GEOCODER_URL` and `AIRMESH_TILE_URL` empty,
  nothing leaves the machine. The `probe` health check only accepts loopback addresses.

## Supply chain

- The Go code uses the standard library plus one WebSocket package. The AI
  service uses FastAPI and Uvicorn. The dashboard uses React at run time.
  Every dependency is pinned, with lockfiles committed, and recorded in
  DECISIONS.md.
- Python packages in the image are installed by hash. npm runs with
  `ignore-scripts=true`, so no package install script runs.
- CI runs `govulncheck`, `pip-audit`, `npm audit` and `gitleaks`. A
  `gitleaks` pre-commit hook is installed by `scripts/install-hooks.sh`.

## Known limits

- One broker on one machine. A topic log survives a crash of the broker
  process, but writes are fsynced every 100 ms by default, so up to 100 ms of
  acknowledged messages can be lost on power loss. `-fsync-interval=-1ns`
  fsyncs every append at a large throughput cost (see BENCHMARKS.md).
- Tokens cannot be revoked before they expire; rotating `AIRMESH_TOKEN_KEY`
  invalidates all of them.
- The broker reads its certificate at startup; a renewed certificate needs a
  broker restart.
- The compose stack serves the gateway over plain HTTP on loopback. Putting
  it on a network would need HTTPS and a real certificate.
- Rate limits are per process and per IP. Behind a proxy, every client would
  share one IP.
- `govulncheck` needs network access that this project's build environment
  did not have, so it has only run in CI.
- The dashboard is tested in Chromium and Firefox only, not in Safari.
- Live data can be wrong or missing: volunteer sensors drift and read high
  in humid air, the CAMS model is coarse, and the sources can stop
  answering. The dashboard labels where each value comes from but cannot
  check it.
- Searches sent to Nominatim reveal the search text and the gateway's IP
  address to the OpenStreetMap Foundation; tiles reveal the viewer's IP and
  the area viewed. Set the two URLs empty to avoid this.
- With an `https://` model URL the address check and the connection each
  resolve the name, so a DNS server that changes its answer in between could
  point the call elsewhere. `http://` on the compose network connects to the
  checked address.

## Reporting a problem

This is a personal project with no security contact yet. Open a private
GitHub security advisory on the repository.
