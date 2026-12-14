# Gateway API

The gateway listens on `127.0.0.1:8080` by default. All responses are JSON.
Errors look like `{"error": "message"}`.

Every response carries `Content-Security-Policy: default-src 'none';
frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`,
`X-Frame-Options: DENY`, `Referrer-Policy: no-referrer` and
`Cache-Control: no-store`.

## CORS and origins

Allowed browser origins come from `AIRMESH_ALLOWED_ORIGINS` (comma-separated,
each an exact `scheme://host[:port]`; wildcards are refused at startup).

- A request from an allowed origin gets `Access-Control-Allow-Origin` with that
  exact origin.
- A preflight (`OPTIONS`) from any other origin gets `403`.
- A `POST` or WebSocket upgrade that carries an `Origin` outside the list gets
  `403` before any handler runs.
- Requests without an `Origin` header (curl, other services) are allowed; they
  are not subject to browser CSRF.

## Sessions

Residents do not have accounts. A browser asks for an anonymous session token
and sends it with each report.

`POST /api/v1/session` (no body)

```json
201 {"token": "eyJ...", "expires": "2026-03-01T12:15:00Z"}
```

- The token is signed with `AIRMESH_SESSION_KEY` (HMAC-SHA256, same format as
  broker tokens, see PROTOCOL.md) and lives 15 minutes.
- Its subject is random (`res-` and 16 hex digits). It names no person and no
  IP address.
- Rate limit: 5 at once, then one per minute, per client IP.

## Reports

`POST /api/v1/reports`

Headers: `Authorization: Bearer <session token>`, `Content-Type: application/json`.

```json
{"text": "Thick smoke from the warehouse on the north road", "lat": 0.05, "lon": 0.07}
```

| Check | Response |
|---|---|
| Body over 4 KB | 413 |
| Content-Type not JSON | 415 |
| Missing, invalid, expired or wrong-scope token | 401 |
| Not JSON, unknown field, wrong type, trailing data | 400 |
| Text not 3 to 500 characters after trimming | 422 |
| Text with control, formatting (zero-width, bidi) or invalid UTF-8 characters | 422 |
| Location outside the service area | 422 |
| Rate limit (per IP: 5 then 1 per 10 s; per token: 3 then 1 per 20 s) | 429 with `Retry-After` |
| Broker unavailable | 503 |

Success:

```json
202 {"id": "r-580a3ee608f7d0d6"}
```

Delivery is at least once. A 503 after a timeout can still be followed by the
report reaching the broker, so consumers de-duplicate by `id`.

## Sensors and alerts

`GET /api/v1/sensors` returns the latest reading of every sensor seen since the
gateway started:

```json
{"sensors": [{"sensor": "s-0000", "ts": "...", "lat": 0.018, "lon": 0.015,
  "pm25": 12.7, "pm10": 16.9, "no2": 34.5, "o3": 62.3,
  "aqi": 58, "category": "moderate"}]}
```

`aqi` and `category` come from PM2.5 with the 2024 US EPA breakpoints. The EPA
index is defined on 24-hour averages; here it is applied to the latest reading
as an indication only.

`GET /api/v1/alerts?limit=50` returns up to `limit` (1 to 200) alerts, most
recently updated first. See the alert schema below.

`GET /healthz` returns `{"status": "ok"}`.

## Live stream

`GET /api/v1/stream` upgrades to a WebSocket. The stream is one way: the
server ignores anything but control frames, and a client that sends more than
512 bytes is closed.

Messages:

```json
{"type": "snapshot", "sensors": [...], "alerts": [...]}   // first message
{"type": "sensors", "sensors": [...]}                    // changed sensors, at most once a second
{"type": "alert", "alert": {...}}                        // new or updated alert
```

Limits: 10 connections per IP and 1,000 in total (`429`). Each client has a
64-message queue; a client that falls behind is closed with status 1008
("client too slow") and can reconnect for a fresh snapshot. The server pings
every 30 s.

## Topic payloads

These are the JSON payloads on the broker topics. The gateway validates
everything it receives from the broker as strictly as what it receives from
browsers, and re-encodes it rather than passing bytes through.

`readings` (sensors publish):

```json
{"id": "s-0001-42", "sensor": "s-0001", "ts": "2026-03-01T12:00:00Z",
 "lat": 0.05, "lon": 0.05, "pm25": 12.0, "pm10": 20.0, "no2": 18.0, "o3": 40.0}
```

Concentrations in µg/m³, 0 to 10,000. Ids match `^[a-z0-9][a-z0-9-]{0,47}$`.

`reports` (gateway publishes):

```json
{"id": "r-...", "ts": "...", "lat": 0.05, "lon": 0.07, "text": "...", "reporter": "res-..."}
```

`alerts` (AI service publishes):

```json
{"id": "a-...", "created": "...", "updated": "...", "lat": 0.05, "lon": 0.05,
 "category": "smoke", "severity": "high", "source": "mixed", "status": "active", "aqi": 160,
 "title": "Smoke near the north road", "summary": "...",
 "reports": 3, "sensors": ["s-0001"]}
```

- `category`: traffic, industrial, smoke, dust, odor, pollen, other.
- `severity`: low, moderate, high, severe.
- `source`: sensor, report, mixed.
- `status`: active or cleared. Optional; a missing status means active. The AI
  service sends a cleared update for a sensor-only alert once every sensor in
  it has read below the unhealthy level for two minutes (set with
  `AIRMESH_CLEAR_AFTER`). The dashboard hides cleared alerts unless "Show
  cleared alerts" is ticked.
- `aqi` 0 to 500; `title` 1 to 120 characters; `summary` up to 600; up to 20
  sensor ids.
- An alert with an `id` the gateway already has replaces it only if `updated`
  is newer.
