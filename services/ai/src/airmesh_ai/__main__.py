"""Run the AI service: broker client plus HTTP server in one event loop.

Settings come from flags or environment variables (flags win):

    AIRMESH_BROKER        broker address, default 127.0.0.1:7443
    AIRMESH_CA            CA certificate for the broker, default ./certs/ca.crt
    AIRMESH_SERVER_NAME   broker certificate name, default localhost
    AIRMESH_TOKEN_FILE    broker token for this service, default ./tokens/ai.token
    AIRMESH_AI_ADDR       HTTP listen address, default 127.0.0.1:8090
    AIRMESH_CLEAR_AFTER   seconds without a spike before a recovered sensor
                          alert is cleared, default 120

Optional local language model, off unless AIRMESH_LLM_URL is set:

    AIRMESH_LLM_URL       OpenAI-compatible base URL ending in /v1 on a loopback
                          or private address, e.g. http://ollama:11434/v1
    AIRMESH_LLM_MODEL     model name, e.g. llama3.2:3b
    AIRMESH_LLM_TIMEOUT   seconds per call, default 5
    AIRMESH_LLM_BELOW     ask the model only when the offline confidence is
                          below this (or the category is other), default 0.6
"""

from __future__ import annotations

import argparse
import asyncio
import logging
import os
import signal
import sys
from datetime import timedelta
from pathlib import Path

import uvicorn

from . import amp
from .api import create_app
from .engine import Engine, Tuning
from .llm import EndpointError, LocalModel
from .service import Service


def _split(addr: str) -> tuple[str, int]:
    host, sep, port = addr.rpartition(":")
    if not sep or not port.isdigit() or not 0 < int(port) < 65536:
        raise SystemExit(f"bad address {addr!r}, want host:port")
    return host.strip("[]") or "127.0.0.1", int(port)


def _token_reader(path: Path):
    def read() -> str:
        tok = path.read_text(encoding="ascii").strip()
        if not tok or len(tok) > 4096:
            raise ValueError("token file is empty or too large")
        return tok

    return read


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    env = os.environ.get
    ap = argparse.ArgumentParser(prog="airmesh-ai", description="AirMesh AI service")
    ap.add_argument("--broker", default=env("AIRMESH_BROKER", "127.0.0.1:7443"))
    ap.add_argument("--ca", default=env("AIRMESH_CA", "./certs/ca.crt"))
    ap.add_argument("--server-name", default=env("AIRMESH_SERVER_NAME", "localhost"))
    ap.add_argument("--token-file", default=env("AIRMESH_TOKEN_FILE", "./tokens/ai.token"))
    ap.add_argument("--addr", default=env("AIRMESH_AI_ADDR", "127.0.0.1:8090"))
    ap.add_argument("--log-level", default=env("AIRMESH_LOG_LEVEL", "info"))
    ap.add_argument("--clear-after", type=float, default=float(env("AIRMESH_CLEAR_AFTER", "120")))
    ap.add_argument("--llm-url", default=env("AIRMESH_LLM_URL", ""))
    ap.add_argument("--llm-model", default=env("AIRMESH_LLM_MODEL", ""))
    ap.add_argument("--llm-timeout", type=float, default=float(env("AIRMESH_LLM_TIMEOUT", "5")))
    ap.add_argument("--llm-below", type=float, default=float(env("AIRMESH_LLM_BELOW", "0.6")))
    return ap.parse_args(argv)


def local_model(args: argparse.Namespace) -> LocalModel | None:
    """The optional local model, or None when it is not configured."""
    if not args.llm_url:
        return None
    if not 0 <= args.llm_below <= 1:
        raise SystemExit("--llm-below must be between 0 and 1")
    try:
        model = LocalModel(args.llm_url, args.llm_model, timeout=args.llm_timeout)
    except EndpointError as e:
        raise SystemExit(f"local model: {e}") from e
    logging.getLogger("airmesh.ai").info("local model on: %s at %s", model.model, model.host)
    return model


async def amain(args: argparse.Namespace) -> None:
    host, port = _split(args.broker)
    http_host, http_port = _split(args.addr)
    token = _token_reader(Path(args.token_file))
    token()  # fail fast on a missing token
    client = amp.Client(host, port, amp.client_tls(args.ca), args.server_name, token, name="ai")
    if not 10 <= args.clear_after <= 86400:
        raise SystemExit("--clear-after must be between 10 and 86400 seconds")
    engine = Engine(Tuning(clear_after=timedelta(seconds=args.clear_after)))
    svc = Service(client, engine, model=local_model(args), model_below=args.llm_below)
    app = create_app(svc.metrics, ready=client.connected.is_set)
    server = uvicorn.Server(
        uvicorn.Config(
            app,
            host=http_host,
            port=http_port,
            log_level=args.log_level,
            access_log=False,
            server_header=False,
            timeout_keep_alive=5,
            limit_concurrency=200,
        )
    )
    server.install_signal_handlers = lambda: None  # signals are handled below

    stop = asyncio.Event()
    loop = asyncio.get_running_loop()
    for sig in (signal.SIGINT, signal.SIGTERM):
        loop.add_signal_handler(sig, stop.set)

    async def http() -> None:
        try:
            await server.serve()
        finally:
            stop.set()  # also stops the broker client if the server fails to start
        if not server.started:
            raise SystemExit("HTTP server failed to start")

    async def stop_http() -> None:
        await stop.wait()
        server.should_exit = True

    await asyncio.gather(svc.run(stop), http(), stop_http())


def main(argv: list[str] | None = None) -> None:
    args = parse_args(argv)
    logging.basicConfig(
        level=args.log_level.upper(),
        stream=sys.stderr,
        format="%(asctime)s %(levelname)s %(name)s %(message)s",
    )
    asyncio.run(amain(args))


if __name__ == "__main__":
    main()
