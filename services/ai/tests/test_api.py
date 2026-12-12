"""Calls the ASGI app directly, so no HTTP client library is needed."""

import json

import pytest

from airmesh_ai.api import create_app
from airmesh_ai.metrics import Metrics


async def call(app, method, path, body=b"", headers=None, chunks=None):
    hdrs = [(k.lower().encode(), v.encode()) for k, v in (headers or {}).items()]
    parts = chunks if chunks is not None else [body]
    sent = []

    async def receive():
        if parts:
            p = parts.pop(0)
            return {"type": "http.request", "body": p, "more_body": bool(parts)}
        return {"type": "http.disconnect"}

    async def send(message):
        sent.append(message)

    scope = {
        "type": "http", "asgi": {"version": "3.0"}, "http_version": "1.1", "method": method,
        "scheme": "http", "path": path, "raw_path": path.encode(), "query_string": b"",
        "headers": hdrs, "client": ("127.0.0.1", 5000), "server": ("127.0.0.1", 8090),
    }  # fmt: skip
    await app(scope, receive, send)
    start = next(m for m in sent if m["type"] == "http.response.start")
    data = b"".join(m.get("body", b"") for m in sent if m["type"] == "http.response.body")
    return start["status"], {k.decode(): v.decode() for k, v in start["headers"]}, data


@pytest.fixture
def app():
    m = Metrics()
    m.counter("ai_classify_requests_total", "x")
    return create_app(m, ready=lambda: True)


JSON = {"content-type": "application/json"}


async def test_classify(app):
    status, headers, body = await call(
        app, "POST", "/v1/classify", json.dumps({"text": "thick smoke, coughing"}).encode(), JSON
    )
    assert status == 200
    assert json.loads(body) == {"category": "smoke", "severity": "high", "confidence": 1.0}
    assert headers["x-content-type-options"] == "nosniff"
    assert headers["content-security-policy"] == "default-src 'none'"


@pytest.mark.parametrize(
    ("body", "headers", "status"),
    [
        (b'{"text":"smoke"}', {"content-type": "text/plain"}, 415),
        (b"{", JSON, 400),
        (b'{"text": 5}', JSON, 422),
        (b'{"text": "   "}', JSON, 422),
        (b'{"text": "smoke", "extra": 1}', JSON, 422),
        (json.dumps({"text": "x" * 501}).encode(), JSON, 422),
        (b"x" * 5000, JSON, 413),
    ],
)
async def test_classify_rejects(app, body, headers, status):
    assert (await call(app, "POST", "/v1/classify", body, headers))[0] == status


async def test_body_limit_without_content_length(app):
    chunks = [b"x" * 1024] * 8
    assert (await call(app, "POST", "/v1/classify", headers=JSON, chunks=chunks))[0] == 413


async def test_health_and_metrics():
    m = Metrics()
    m.counter("ai_classify_requests_total", "x")
    up = await call(create_app(m, ready=lambda: True), "GET", "/healthz")
    down = await call(create_app(m, ready=lambda: False), "GET", "/healthz")
    assert up[0] == 200 and down[0] == 503
    status, _, body = await call(create_app(m), "GET", "/metrics")
    assert status == 200 and b"ai_classify_requests_total" in body


async def test_docs_are_disabled(app):
    assert (await call(app, "GET", "/docs"))[0] == 404
    assert (await call(app, "GET", "/openapi.json"))[0] == 404
