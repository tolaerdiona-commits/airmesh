import json
from datetime import timedelta

from conftest import T0, check_alert

from airmesh_ai.amp import Message
from airmesh_ai.service import Service


def msg(topic, d, offset=1):
    return Message(topic, offset, json.dumps(d).encode(), False)


def report(i, minutes=0, text="Smoke from a fire by the market"):
    ts = (T0 + timedelta(minutes=minutes)).isoformat().replace("+00:00", "Z")
    return {"id": f"r-{i}", "ts": ts, "lat": 0.05, "lon": 0.07, "text": text}


async def test_reports_become_one_alert():
    svc = Service(None, clock=lambda: T0 + timedelta(minutes=10))
    await svc.on_report(msg("reports", report(1)))
    await svc.on_report(msg("reports", report(2, 3, "More smoke near the market")))
    alerts = svc.take_alerts()
    assert len(alerts) == 1 and alerts[0]["reports"] == 2
    check_alert(alerts[0])
    assert svc.take_alerts() == []  # nothing changed since
    assert svc.metrics.get("ai_events_total", '{topic="reports"}') == 2


async def test_invalid_messages_are_counted_and_dropped():
    svc = Service(None)
    await svc.on_report(Message("reports", 1, b"not json", False))
    await svc.on_report(msg("reports", {"id": "r-1"}))
    await svc.on_reading(msg("readings", {"sensor": "s-1", "pm25": "x"}))
    assert svc.metrics.get("ai_events_invalid_total", '{topic="reports"}') == 2
    assert svc.metrics.get("ai_events_invalid_total", '{topic="readings"}') == 1
    assert svc.engine.incidents == {}


async def test_replayed_history_is_not_republished():
    svc = Service(None, clock=lambda: T0 + timedelta(hours=5))
    await svc.on_report(msg("reports", report(1)))
    assert len(svc.engine.incidents) == 1
    assert svc.take_alerts() == []


def test_metrics_render():
    svc = Service(None)
    text = svc.metrics.render()
    assert "# TYPE ai_events_total counter" in text
    assert "ai_incidents 0" in text and "ai_broker_connected 0" in text
