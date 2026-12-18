"""End-to-end test of the running compose stack. Standard library only.

Run through scripts/e2e.sh, which starts the stack first. Every request goes
to 127.0.0.1 or into the compose network through `docker compose`.
"""

from __future__ import annotations

import base64
import json
import os
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.request

GATEWAY = "http://127.0.0.1:8080"
DASHBOARD = "http://127.0.0.1:3000"
ALLOWED_ORIGIN = "http://localhost:3000"
COMPOSE = ["docker", "compose"]

failures: list[str] = []


def check(name: str, ok: bool, detail: str = "") -> None:
    print(("PASS " if ok else "FAIL ") + name + (f": {detail}" if detail else ""), flush=True)
    if not ok:
        failures.append(name)


def http(method: str, url: str, body=None, headers=None, timeout=5.0):
    """Returns (status, headers, body bytes). HTTP errors are returned, not raised."""
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers=headers or {})
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return resp.status, resp.headers, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.headers, e.read()


def get_json(url: str):
    status, _, body = http("GET", url)
    if status != 200:
        raise RuntimeError(f"GET {url}: {status}")
    return json.loads(body)


def wait_for(name: str, fn, timeout: float, every: float = 1.0):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        try:
            last = fn()
            if last:
                return last
        except (OSError, RuntimeError, ValueError) as e:
            last = e
        time.sleep(every)
    check(name, False, f"timed out after {timeout:.0f}s (last: {last!r})")
    return None


def compose(*args: str, capture: bool = True) -> str:
    out = subprocess.run(COMPOSE + list(args), check=True, capture_output=capture, text=True)
    return out.stdout if capture else ""


def new_session() -> str:
    status, _, body = http("POST", GATEWAY + "/api/v1/session")
    check("session token issued", status == 201, f"status {status}")
    return json.loads(body)["token"]


def post_report(token: str, text: str, lat: float, lon: float) -> int:
    status, _, _ = http(
        "POST",
        GATEWAY + "/api/v1/reports",
        {"text": text, "lat": lat, "lon": lon},
        {"Authorization": "Bearer " + token},
    )
    return status


def alerts() -> list[dict]:
    return get_json(GATEWAY + "/api/v1/alerts")["alerts"]


def ws_handshake(origin: str | None) -> tuple[int, dict | None]:
    """Opens the gateway stream by hand and returns (status, first message)."""
    key = base64.b64encode(os.urandom(16)).decode()
    lines = [
        "GET /api/v1/stream HTTP/1.1",
        "Host: 127.0.0.1:8080",
        "Upgrade: websocket",
        "Connection: Upgrade",
        f"Sec-WebSocket-Key: {key}",
        "Sec-WebSocket-Version: 13",
    ]
    if origin:
        lines.append(f"Origin: {origin}")
    with socket.create_connection(("127.0.0.1", 8080), timeout=5) as s:
        s.sendall(("\r\n".join(lines) + "\r\n\r\n").encode())
        buf = b""
        while b"\r\n\r\n" not in buf:
            chunk = s.recv(4096)
            if not chunk:
                break
            buf += chunk
        head, _, rest = buf.partition(b"\r\n\r\n")
        status = int(head.split(b" ", 2)[1])
        if status != 101:
            return status, None
        # One unmasked text frame from the server.
        while len(rest) < 2:
            rest += s.recv(4096)
        n = rest[1] & 0x7F
        off = 2
        if n == 126:
            while len(rest) < 4:
                rest += s.recv(4096)
            n, off = int.from_bytes(rest[2:4], "big"), 4
        elif n == 127:
            while len(rest) < 10:
                rest += s.recv(4096)
            n, off = int.from_bytes(rest[2:10], "big"), 10
        if n > 8 << 20:
            raise ValueError("first frame too large")
        while len(rest) < off + n:
            chunk = s.recv(65536)
            if not chunk:
                break
            rest += chunk
        return status, json.loads(rest[off : off + n])


def main() -> int:
    # 1. Only the gateway and dashboard are published, and only on 127.0.0.1.
    published = []
    for line in compose("ps", "--format", "json").splitlines():
        svc = json.loads(line)
        for p in svc.get("Publishers") or []:
            if p.get("PublishedPort"):
                published.append((svc["Service"], p["URL"], p["PublishedPort"]))
    check(
        "only gateway and dashboard published, on loopback",
        sorted(published) == [("dashboard", "127.0.0.1", 3000), ("gateway", "127.0.0.1", 8080)],
        repr(published),
    )

    # 2. Every container runs as a non-root user.
    ids = compose("ps", "-q").split()
    users = subprocess.run(
        ["docker", "inspect", "--format", "{{.Name}} {{.Config.User}}", *ids],
        check=True,
        capture_output=True,
        text=True,
    ).stdout.split("\n")
    root = [u for u in users if u.strip() and (len(u.split()) < 2 or u.split()[1] in ("0", "root"))]
    check("no container runs as root", not root, repr(root))

    # 3. Sensors flow through broker and gateway.
    sensors = wait_for(
        "sensor readings reach the gateway",
        lambda: get_json(GATEWAY + "/api/v1/sensors")["sensors"],
        60,
    )
    if sensors:
        check("sensor readings reach the gateway", True, f"{len(sensors)} sensors")
        check(
            "simulated readings are marked simulated, inside Tirana",
            all(
                x.get("source") == "simulated"
                and 41.29 <= x["lat"] <= 41.37
                and 19.74 <= x["lon"] <= 19.90
                for x in sensors
            ),
            repr(sensors[0]),
        )

    # 3b. Place search answers from the built-in list with no outside service.
    status, _, body = http("GET", GATEWAY + "/api/v1/places?q=skanderbeg")
    found = json.loads(body) if status == 200 else {}
    check(
        "place search finds Skanderbeg Square offline",
        status == 200
        and not found.get("online")
        and [p["name"] for p in found.get("places", [])][:1] == ["Skanderbeg Square"],
        f"status {status}, {found}",
    )

    # 4. A resident report becomes an alert through the AI service.
    token = new_session()
    status = post_report(token, "Thick smoke from a fire by the bazaar, my eyes burn", 41.33, 19.79)
    check("report accepted", status == 202, f"status {status}")
    rep = wait_for(
        "report becomes an alert",
        lambda: [a for a in alerts() if a["source"] in ("report", "mixed")],
        60,
    )
    if rep:
        check("report becomes an alert", True, f"{rep[0]['category']}/{rep[0]['severity']}")

    # 5. A sensor spike becomes an alert.
    spike = wait_for(
        "sensor spike becomes an alert",
        lambda: [a for a in alerts() if a["source"] in ("sensor", "mixed")],
        120,
    )
    if spike:
        check("sensor spike becomes an alert", True, f"AQI {spike[0].get('aqi')}")

    # 6. Bad input is refused.
    status = post_report(token, "x" * 600, 41.33, 19.79)
    check("oversized report refused", status in (400, 413, 422), f"status {status}")
    status = post_report("not-a-token", "dust", 41.33, 19.79)
    check("report without a valid session refused", status == 401, f"status {status}")

    # 7. WebSocket origin check.
    status, first = ws_handshake(ALLOWED_ORIGIN)
    check(
        "stream accepts the dashboard origin",
        status == 101 and bool(first) and first.get("type") == "snapshot",
        f"status {status}, first message {first.get('type') if first else None}",
    )
    status, _ = ws_handshake("http://evil.example")
    check("stream refuses another origin", status == 403, f"status {status}")

    # 8. CORS allowlist.
    pre = {"Access-Control-Request-Method": "POST"}
    _, h, _ = http(
        "OPTIONS", GATEWAY + "/api/v1/reports", headers={**pre, "Origin": ALLOWED_ORIGIN}
    )
    check("CORS allows the dashboard", h.get("Access-Control-Allow-Origin") == ALLOWED_ORIGIN)
    _, h, _ = http(
        "OPTIONS", GATEWAY + "/api/v1/reports", headers={**pre, "Origin": "http://evil.example"}
    )
    check("CORS refuses another origin", h.get("Access-Control-Allow-Origin") is None)

    # 9. Dashboard is served with security headers.
    status, h, body = http("GET", DASHBOARD + "/")
    csp = h.get("Content-Security-Policy") or ""
    check(
        "dashboard served with CSP",
        status == 200
        and b'id="root"' in body
        and "connect-src http://localhost:8080 ws://localhost:8080" in csp
        and "script-src 'self'" in csp,
        csp,
    )
    check("dashboard sends nosniff", h.get("X-Content-Type-Options") == "nosniff")
    status, _, _ = http("POST", DASHBOARD + "/", body={})
    check("dashboard refuses POST", status == 405, f"status {status}")

    # 10. Broker restart: durable reports survive, and the stack recovers.
    before = {a["id"] for a in alerts() if a["source"] in ("report", "mixed")}
    compose("restart", "broker")
    compose("up", "-d", "--no-build", "--wait", "broker")
    status = wait_for(
        "report accepted after broker restart",
        lambda: (
            post_report(token, "Strong chemical smell, like paint, at the market", 41.33, 19.87)
            == 202
        ),
        60,
        every=2,
    )
    if status:
        check("report accepted after broker restart", True)
    after = wait_for(
        "new alert after broker restart",
        lambda: [
            a for a in alerts() if a["source"] in ("report", "mixed") and a["id"] not in before
        ],
        60,
    )
    if after:
        check("new alert after broker restart", True, after[0]["title"])

    # 11. Prometheus scrapes all three services.
    def targets_up():
        out = compose(
            "exec",
            "-T",
            "prometheus",
            "wget",
            "-q",
            "-O",
            "-",
            "http://127.0.0.1:9090/api/v1/query?query=up",
        )
        res = json.loads(out)["data"]["result"]
        up = {r["metric"]["job"] for r in res if r["value"][1] == "1"}
        return up if up >= {"broker", "gateway", "ai"} else None

    up = wait_for("prometheus scrapes broker, gateway and ai", targets_up, 60, every=3)
    if up:
        check("prometheus scrapes broker, gateway and ai", True, ", ".join(sorted(up)))

    print(f"\n{'FAILED' if failures else 'OK'}: {len(failures)} failure(s)", flush=True)
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
