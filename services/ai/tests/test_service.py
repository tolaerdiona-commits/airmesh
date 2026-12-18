import json
from datetime import timedelta

from conftest import T0, check_alert

from airmesh_ai.amp import Message
from airmesh_ai.service import Service


def msg(topic, d, offset=1):
    return Message(topic, offset, json.dumps(d).encode(), False)


def report(i, minutes=0, text="Smoke from a fire by the market"):
    ts = (T0 + timedelta(minutes=minutes)).isoformat().replace("+00:00", "Z")
    return {"id": f"r-{i}", "ts": ts, "lat": 41.33, "lon": 19.82, "text": text}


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


def reading_msg(minutes, pm25, sid="s-0001"):
    ts = (T0 + timedelta(minutes=minutes)).isoformat().replace("+00:00", "Z")
    d = {"id": f"{sid}-{minutes}", "sensor": sid, "ts": ts, "lat": 41.33, "lon": 19.82,
         "pm25": pm25, "pm10": pm25 * 1.5, "no2": 20.0, "o3": 30.0}  # fmt: skip
    return msg("readings", d)


async def test_cleared_incident_is_published_again():
    now = [T0 + timedelta(minutes=2)]
    svc = Service(None, clock=lambda: now[0])
    for minute, pm25 in ((0, 8.0), (1, 90.0), (2, 95.0)):
        await svc.on_reading(reading_msg(minute, pm25))
    first = svc.take_alerts()
    assert len(first) == 1 and first[0]["status"] == "active"
    await svc.on_reading(reading_msg(5, 9.0))
    now[0] = T0 + timedelta(minutes=5, seconds=10)
    second = svc.take_alerts()
    assert [a["id"] for a in second] == [first[0]["id"]]
    assert second[0]["status"] == "cleared"
    check_alert(second[0])


async def test_model_readings_never_raise_alerts():
    svc = Service(None, clock=lambda: T0 + timedelta(minutes=2))
    for minute, pm25 in ((0, 8.0), (1, 90.0), (2, 95.0)):
        m = reading_msg(minute, pm25, sid="om-r1c1")
        d = json.loads(m.payload) | {"source": "open-meteo", "kind": "model"}
        await svc.on_reading(msg("readings", d))
    assert svc.take_alerts() == [] and svc.engine.sensors == {}
    assert svc.metrics.get("ai_events_total", '{topic="readings"}') == 3
