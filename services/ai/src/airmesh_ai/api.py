"""HTTP side of the AI service: health, metrics and a classify endpoint for testing."""

from __future__ import annotations

import json

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse, PlainTextResponse, Response

from .classify import classify_text
from .metrics import Metrics

MAX_BODY = 4096
MAX_TEXT = 500

_SECURITY_HEADERS = {
    "Content-Security-Policy": "default-src 'none'",
    "X-Content-Type-Options": "nosniff",
    "X-Frame-Options": "DENY",
    "Referrer-Policy": "no-referrer",
    "Cache-Control": "no-store",
}


def _error(status: int, message: str) -> JSONResponse:
    return JSONResponse({"error": message}, status_code=status)


async def _read_limited(request: Request, limit: int) -> bytes | None:
    """The request body, or None if it is larger than ``limit`` bytes."""
    declared = request.headers.get("content-length")
    if declared is not None and (not declared.isdigit() or int(declared) > limit):
        return None
    body = bytearray()
    async for chunk in request.stream():
        body += chunk
        if len(body) > limit:
            return None
    return bytes(body)


def create_app(metrics: Metrics, ready=lambda: True) -> FastAPI:
    """``ready`` reports whether the broker connection is up, for /healthz."""
    app = FastAPI(title="airmesh-ai", docs_url=None, redoc_url=None, openapi_url=None)

    @app.middleware("http")
    async def security_headers(request: Request, call_next):
        response: Response = await call_next(request)
        for k, v in _SECURITY_HEADERS.items():
            response.headers.setdefault(k, v)
        return response

    @app.get("/healthz")
    async def healthz() -> JSONResponse:
        ok = bool(ready())
        return JSONResponse({"broker": "up" if ok else "down"}, status_code=200 if ok else 503)

    @app.get("/metrics")
    async def prom() -> PlainTextResponse:
        return PlainTextResponse(metrics.render(), media_type="text/plain; version=0.0.4")

    @app.post("/v1/classify")
    async def classify(request: Request) -> JSONResponse:
        """Classify one text. The text is only matched against keyword lists;
        it never changes how the service behaves."""
        metrics.inc("ai_classify_requests_total")
        ctype = request.headers.get("content-type", "").split(";")[0].strip().lower()
        if ctype != "application/json":
            return _error(415, "content type must be application/json")
        body = await _read_limited(request, MAX_BODY)
        if body is None:
            return _error(413, "body too large")
        try:
            data = json.loads(body)
        except (json.JSONDecodeError, UnicodeDecodeError):
            return _error(400, "body is not valid JSON")
        if not isinstance(data, dict) or set(data) != {"text"}:
            return _error(422, 'body must be {"text": "..."}')
        text = data["text"]
        if not isinstance(text, str) or not text.strip() or len(text) > MAX_TEXT:
            return _error(422, f"text must be 1 to {MAX_TEXT} characters")
        c = classify_text(text)
        return JSONResponse(
            {"category": c.category, "severity": c.severity, "confidence": c.confidence}
        )

    return app
