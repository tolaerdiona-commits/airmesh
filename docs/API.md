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
{"text": "Thick smoke from the warehouse near the bazaar", "lat": 41.3301, "lon": 19.8247}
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
{"sensors": [
  {"sensor": "sc-7001", "ts": "...", "lat": 41.3301, "lon": 19.8172,
   "pm25": 18.3, "pm10": 31.4, "aqi": 69, "category": "moderate",
   "source": "sensor.community", "kind": "sensor"},
  {"sensor": "om-r1c1", "ts": "...", "lat": 41.33, "lon": 19.82,
   "pm25": 21.4, "pm10": 30.2, "no2": 25.1, "o3": 31.0, "aqi": 71, "category": "moderate",
   "source": "open-meteo", "kind": "model"}]}
```

`source` is `sensor.community`, `open-meteo` or `simulated`. `kind` is
`sensor` for a measurement at a point and `model` for the CAMS model's value
for the area around a grid point (about 11 km cells). `no2` and `o3` are left
out when the source does not measure them.

`aqi` and `category` come from PM2.5 with the 2024 US EPA breakpoints. The EPA
index is defined on 24-hour averages; here it is applied to the latest reading
as an indication only.

`GET /api/v1/alerts?limit=50` returns up to `limit` (1 to 200) alerts, most
recently updated first. See the alert schema below.

## Places

`GET /api/v1/places?q=skanderbeg` searches places in Tirana. `q` is 2 to 60
characters. The answer always includes matches from the built-in list
(`source: "list"`); when the gateway has a geocoder (`AIRMESH_GEOCODER_URL`),
it adds OpenStreetMap results inside the service area
(`source: "openstreetmap"`):

```json
{"places": [{"name": "Skanderbeg Square", "kind": "square", "lat": 41.32833, "lon": 19.81833, "source": "list"}],
 "online": true}
```

`online` is false, with a `note`, when OpenStreetMap was not searched: the
geocoder is off, busy (the whole gateway sends it at most one request a
second) or did not answer. Answers are cached for a day. Limit: 5 searches,
then 1 every 2 s, per IP (`429`). The dashboard calls this only when the
user presses Enter, never while typing, as the Nominatim usage policy asks.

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

`readings` (the feeder or the simulated sensors publish):

```json
{"id": "sc-7001-1797627301", "sensor": "sc-7001", "ts": "2026-12-18T20:55:01Z",
 "lat": 41.3301, "lon": 19.8172, "pm25": 18.3, "pm10": 31.4,
 "source": "sensor.community", "kind": "sensor"}
```

Concentrations in µg/m³, 0 to 10,000; `no2` and `o3` are optional. Ids match
`^[a-z0-9][a-z0-9-]{0,47}$`. Locations must be inside the service area,
latitude 41.29 to 41.37 and longitude 19.74 to 19.90. A reading without
`source` and `kind` counts as `simulated` and `sensor`. The AI service
ignores `model` readings: they are shown on the map but never raise an
alert.

`reports` (gateway publishes):

```json
{"id": "r-...", "ts": "...", "lat": 41.33, "lon": 19.82, "text": "...", "reporter": "res-..."}
```

`alerts` (AI service publishes):

```json
{"id": "a-...", "created": "...", "updated": "...", "lat": 41.33, "lon": 19.82,
 "category": "smoke", "severity": "high", "source": "mixed", "status": "active", "aqi": 160,
 "title": "Smoke near Skanderbeg Square", "summary": "...",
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
