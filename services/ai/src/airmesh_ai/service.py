"""Wires the broker client to the engine: reports and readings in, alerts out."""

from __future__ import annotations

import asyncio
import contextlib
import json
import logging
from dataclasses import replace
from datetime import UTC, datetime, timedelta

from . import amp
from .classify import classify_text
from .engine import Engine, Report, parse_reading, parse_report
from .llm import LocalModel
from .metrics import Metrics, label

log = logging.getLogger("airmesh.ai")

TOPIC_REPORTS = "reports"
TOPIC_READINGS = "readings"
TOPIC_ALERTS = "alerts"


def new_metrics() -> Metrics:
    m = Metrics()
    m.counter("ai_events_total", "Valid messages processed, by topic.")
    m.counter("ai_events_invalid_total", "Messages rejected by validation, by topic.")
    m.counter("ai_alerts_published_total", "Alerts published to the broker.")
    m.counter("ai_publish_errors_total", "Alert publishes that failed.")
    m.counter("ai_classify_requests_total", "Requests to the HTTP classify endpoint.")
    m.counter("ai_llm_requests_total", "Reports sent to the local model, by outcome.")
    return m


class Service:
    """Feeds broker messages to the engine and publishes changed incidents.

    Reports are read from the start of the log on every start, without a
    durable cursor, so in-memory incidents are rebuilt after a restart; old
    incidents expire as newer reports arrive. Readings are read live only.
    Changed incidents are published at most once per ``flush_every`` seconds.
    """

    def __init__(
        self,
        client: amp.Client | None,
        engine: Engine | None = None,
        metrics: Metrics | None = None,
        flush_every: float = 2.0,
        clock=lambda: datetime.now(UTC),
        model: LocalModel | None = None,
        model_below: float = 0.6,
        model_max_age: timedelta = timedelta(minutes=10),
    ) -> None:
        self.client = client
        self.engine = engine or Engine()
        self.metrics = metrics or new_metrics()
        self.flush_every = flush_every
        self._clock = clock
        self._dirty: set[str] = set()
        self.model = model
        self.model_below = model_below
        self.model_max_age = model_max_age
        m = self.metrics
        m.gauge("ai_incidents", "Incidents held in memory.", lambda: len(self.engine.incidents))
        m.gauge("ai_sensors", "Sensors with state in memory.", lambda: len(self.engine.sensors))
        m.gauge(
            "ai_broker_connected",
            "1 while connected to the broker.",
            lambda: float(bool(self.client and self.client.connected.is_set())),
        )
        m.gauge(
            "ai_broker_reconnects",
            "Reconnects since start.",
            lambda: float(self.client.reconnects if self.client else 0),
        )
        if client is not None:
            client.subscribe(TOPIC_REPORTS, "", True, self.on_report)
            client.subscribe(TOPIC_READINGS, "", False, self.on_reading)

    async def on_report(self, msg: amp.Message) -> None:
        try:
            r = parse_report(msg.payload)
        except (ValueError, TypeError, json.JSONDecodeError):
            self.metrics.inc("ai_events_invalid_total", label("topic", TOPIC_REPORTS))
            return
        self.metrics.inc("ai_events_total", label("topic", TOPIC_REPORTS))
        inc = self.engine.add_report(r, await self._second_opinion(r))
        if inc is not None:
            self._dirty.add(inc.id)

    async def _second_opinion(self, r: Report):
        """Ask the local model about a fresh report the offline classifier is
        unsure of. Returns None to keep the offline result."""
        if self.model is None or self.engine.seen_report(r.id):
            return None
        if self._clock() - r.ts > self.model_max_age:
            return None  # replayed history: not worth a model call
        offline = classify_text(r.text)
        if offline.category != "other" and offline.confidence >= self.model_below:
            return None
        got = await self.model.label(r.text)
        self.metrics.inc("ai_llm_requests_total", label("outcome", "used" if got else "fallback"))
        if got is None:
            return None
        return replace(offline, category=got.category, severity=got.severity)

    async def on_reading(self, msg: amp.Message) -> None:
        try:
            d = parse_reading(msg.payload)
        except (ValueError, TypeError, json.JSONDecodeError):
            self.metrics.inc("ai_events_invalid_total", label("topic", TOPIC_READINGS))
            return
        self.metrics.inc("ai_events_total", label("topic", TOPIC_READINGS))
        if d["kind"] == "model":
            # Model estimates cover kilometres and change hourly. They are
            # shown on the map but never raise or back an alert.
            return
        inc = self.engine.add_reading(d)
        if inc is not None:
            self._dirty.add(inc.id)

    def _need_client(self) -> amp.Client:
        if self.client is None:
            raise RuntimeError("service has no broker client")
        return self.client

    def take_alerts(self) -> list[dict]:
        """Alerts for incidents changed since the last call that are still current.

        Incidents last updated longer ago than the expiry time (replayed history)
        are not published again.
        """
        now = self._clock()
        for inc in self.engine.sweep(now):
            self._dirty.add(inc.id)
        out = []
        for iid in sorted(self._dirty):
            inc = self.engine.incidents.get(iid)
            if inc is not None and now - inc.updated <= self.engine.t.expire:
                out.append(inc.to_alert())
        self._dirty.clear()
        return out

    async def flush(self) -> int:
        """Publish changed incidents concurrently; returns how many were acknowledged."""
        self._need_client()
        alerts = self.take_alerts()
        results = await asyncio.gather(*(self._publish(a) for a in alerts), return_exceptions=True)
        sent = 0
        for alert, res in zip(alerts, results, strict=True):
            if isinstance(res, TimeoutError):
                # Still pending in the client and resent after a reconnect.
                self.metrics.inc("ai_publish_errors_total")
            elif isinstance(res, BaseException):
                self.metrics.inc("ai_publish_errors_total")
                log.warning("alert publish failed: %s", res)
                self._dirty.add(alert["id"])  # try again on the next flush
            else:
                self.metrics.inc("ai_alerts_published_total")
                sent += 1
        return sent

    async def _publish(self, alert: dict) -> int:
        client = self._need_client()
        payload = json.dumps(alert, ensure_ascii=False, separators=(",", ":")).encode()
        return await client.publish(TOPIC_ALERTS, payload)

    async def run(self, stop: asyncio.Event) -> None:
        client = self._need_client()
        task = asyncio.create_task(client.run(stop))
        try:
            while not stop.is_set():
                with contextlib.suppress(TimeoutError):
                    await asyncio.wait_for(stop.wait(), self.flush_every)
                if client.connected.is_set():
                    await self.flush()
        finally:
            await task
