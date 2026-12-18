"""End to end through the real Go broker and gateway, all on 127.0.0.1.

A resident report goes in through the gateway's REST API, the AI service
turns it into an alert, and the alert comes back out of the gateway. This
also checks that the gateway accepts the alerts the Python engine builds.

Needs the Go toolchain. Without it the test is skipped, unless
AIRMESH_REQUIRE_INTEGRATION=1 is set (as in CI), where it fails instead.
"""

from __future__ import annotations

import asyncio
import base64
import json
import os
import secrets
import shutil
import socket
import subprocess
import time
import urllib.error
import urllib.request
from pathlib import Path

import pytest

from airmesh_ai import amp
from airmesh_ai.service import Service

REPO = Path(__file__).resolve().parents[3]
REQUIRED = os.environ.get("AIRMESH_REQUIRE_INTEGRATION") == "1"


def _free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def _wait_port(port: int, proc: subprocess.Popen, timeout: float = 15.0) -> None:
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if proc.poll() is not None:
            raise RuntimeError(f"process exited with {proc.returncode}")
        with socket.socket() as s:
            if s.connect_ex(("127.0.0.1", port)) == 0:
                return
        time.sleep(0.05)
    raise TimeoutError(f"port {port} did not open")


def _http(method: str, url: str, body: dict | None = None, token: str = "") -> tuple[int, dict]:
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method)  # noqa: S310 - local test URL
    if data is not None:
        req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", f"Bearer {token}")
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:  # noqa: S310
            return resp.status, json.loads(resp.read() or b"{}")
    except urllib.error.HTTPError as e:
        return e.code, json.loads(e.read() or b"{}")


@pytest.fixture(scope="module")
def stack(tmp_path_factory):
    go = shutil.which("go")
    if go is None:
        if REQUIRED:
            pytest.fail("Go toolchain not found and AIRMESH_REQUIRE_INTEGRATION=1")
        pytest.skip("Go toolchain not found")
    tmp = tmp_path_factory.mktemp("stack")
    bins = tmp / "bin"
    subprocess.run(  # noqa: S603 - fixed arguments
        [go, "build", "-o", str(bins) + "/", "./cmd/broker", "./cmd/gateway", "./cmd/certgen",
         "./cmd/tokengen"],
        cwd=REPO, check=True,
    )  # fmt: skip
    env = {
        **os.environ,
        "AIRMESH_TOKEN_KEY": base64.b64encode(secrets.token_bytes(32)).decode(),
        "AIRMESH_SESSION_KEY": base64.b64encode(secrets.token_bytes(32)).decode(),
        "AIRMESH_ALLOWED_ORIGINS": "http://localhost:5173",
    }
    run = {"env": env, "check": True, "capture_output": True}
    subprocess.run([bins / "certgen", "-out", tmp / "certs"], **run)  # noqa: S603
    subprocess.run([bins / "tokengen", "-out", tmp / "tokens", "-ttl", "1h"], **run)  # noqa: S603

    broker_port, gw_port = _free_port(), _free_port()
    log = (tmp / "stack.log").open("wb")
    procs = [
        subprocess.Popen(  # noqa: S603
            [
                bins / "broker",
                "-addr",
                f"127.0.0.1:{broker_port}",
                "-metrics-addr",
                "",
                "-data",
                tmp / "data",
                "-tls-cert",
                tmp / "certs/server.crt",
                "-tls-key",
                tmp / "certs/server.key",
            ],
            env=env,
            stdout=log,
            stderr=log,
        ),
    ]
    try:
        _wait_port(broker_port, procs[0])
        procs.append(
            subprocess.Popen(  # noqa: S603
                [
                    bins / "gateway",
                    "-addr",
                    f"127.0.0.1:{gw_port}",
                    "-metrics-addr",
                    "",
                    "-broker",
                    f"127.0.0.1:{broker_port}",
                    "-ca",
                    tmp / "certs/ca.crt",
                    "-token-file",
                    tmp / "tokens/gateway.token",
                ],
                env=env,
                stdout=log,
                stderr=log,
            )
        )
        _wait_port(gw_port, procs[1])
        yield {"tmp": tmp, "broker_port": broker_port, "gw": f"http://127.0.0.1:{gw_port}"}
    finally:
        for p in procs:
            p.terminate()
        for p in procs:
            p.wait(timeout=10)
        log.close()


async def test_report_becomes_alert_through_real_stack(stack):
    tmp = stack["tmp"]
    token_file = tmp / "tokens/ai.token"
    client = amp.Client(
        "127.0.0.1",
        stack["broker_port"],
        amp.client_tls(str(tmp / "certs/ca.crt")),
        "localhost",
        lambda: token_file.read_text().strip(),
        name="ai-test",
    )
    svc = Service(client, flush_every=0.2)
    stop = asyncio.Event()
    task = asyncio.create_task(svc.run(stop))
    try:
        await asyncio.wait_for(client.connected.wait(), 10)
        gw = stack["gw"]
        status, sess = await asyncio.to_thread(_http, "POST", f"{gw}/api/v1/session", {})
        assert status == 201, sess
        texts = ["Thick smoke from a fire behind the market", "Smoke over the market, coughing"]
        for i, text in enumerate(texts):
            status, body = await asyncio.to_thread(
                _http,
                "POST",
                f"{gw}/api/v1/reports",
                {"text": text, "lat": 41.33 + i * 0.0003, "lon": 19.82},
                sess["token"],
            )
            assert status == 202, body

        deadline = time.monotonic() + 15
        alerts: list = []
        while time.monotonic() < deadline:
            status, alerts_body = await asyncio.to_thread(_http, "GET", f"{gw}/api/v1/alerts")
            assert status == 200
            alerts = alerts_body["alerts"]
            if alerts and alerts[0]["reports"] == 2:
                break
            await asyncio.sleep(0.2)
        assert alerts, "no alert reached the gateway"
        a = alerts[0]
        assert a["reports"] == 2 and a["category"] == "smoke" and a["severity"] == "high"
        assert a["source"] == "report"
        assert svc.metrics.get("ai_alerts_published_total") >= 1
    finally:
        stop.set()
        await asyncio.wait_for(task, 10)
