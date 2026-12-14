import re
from datetime import UTC, datetime

import pytest

T0 = datetime(2026, 3, 1, 8, 0, tzinfo=UTC)

# Mirrors the gateway's alert validation (internal/gateway/events.go), so an
# alert the engine builds is one the gateway accepts.
_ID = re.compile(r"^[a-z0-9][a-z0-9-]{0,47}$")


def check_alert(a: dict) -> None:
    assert set(a) == {
        "id", "created", "updated", "lat", "lon", "category", "severity",
        "source", "status", "aqi", "title", "summary", "reports", "sensors",
    }  # fmt: skip
    assert _ID.match(a["id"])
    for k in ("created", "updated"):
        assert datetime.fromisoformat(a[k].replace("Z", "+00:00")).tzinfo is not None
    assert 0.01 <= a["lat"] <= 0.09 and 0.01 <= a["lon"] <= 0.13
    assert a["category"] in {"traffic", "industrial", "smoke", "dust", "odor", "pollen", "other"}
    assert a["severity"] in {"low", "moderate", "high", "severe"}
    assert a["source"] in {"sensor", "report", "mixed"}
    assert a["status"] in {"active", "cleared"}
    assert 0 <= a["aqi"] <= 500
    assert 1 <= len(a["title"]) <= 120 and len(a["summary"]) <= 600
    assert a["reports"] >= 0 and len(a["sensors"]) <= 20


@pytest.fixture
def t0() -> datetime:
    return T0
