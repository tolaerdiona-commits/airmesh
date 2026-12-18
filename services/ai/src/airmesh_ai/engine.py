"""Incident engine: turns reports and sensor readings into de-duplicated alerts.

A report joins an existing incident when it is close in place (within
``radius_m``), in time (the incident was updated within ``window``) and in
wording (text-vector cosine at or above a threshold, lower when the category
matches). Sensor spikes join any incident close in place and time, and join
another sensor incident within ``spike_merge_m``, since one pollution plume
reaches several sensors. Otherwise a new incident starts. An incident raised by
sensors alone is cleared once all its sensors read below ``confirm_aqi`` again
for ``clear_after``. Each change to an incident yields an alert.
"""

from __future__ import annotations

import hashlib
import json
import math
from dataclasses import dataclass, field
from datetime import UTC, datetime, timedelta

from . import geo
from .classify import Classification, classify_text, max_severity, severity_from_aqi
from .textvec import Vector, add_into, cosine, vectorise


def aqi_pm25(c: float) -> int:
    """US EPA 2024 PM2.5 AQI; mirrors internal/aqi in Go (see docs/DECISIONS.md D11)."""
    bands = [
        (0.0, 9.0, 0, 50),
        (9.1, 35.4, 51, 100),
        (35.5, 55.4, 101, 150),
        (55.5, 125.4, 151, 200),
        (125.5, 225.4, 201, 300),
        (225.5, 325.4, 301, 500),
    ]
    if not math.isfinite(c) or c <= 0:
        return 500 if c == math.inf else 0
    c = math.trunc(c * 10) / 10
    for clo, chi, ilo, ihi in bands:
        if c <= chi:
            c = max(c, clo)
            return round((ihi - ilo) / (chi - clo) * (c - clo) + ilo)
    return 500


@dataclass(slots=True)
class Tuning:
    radius_m: float = 500.0
    window: timedelta = timedelta(minutes=30)
    sim_same_category: float = 0.03
    sim_any: float = 0.35
    nearby_sensor_m: float = 1000.0
    sensor_fresh: timedelta = timedelta(minutes=10)
    spike_min_pm25: float = 35.5
    spike_ratio: float = 2.0
    spike_consecutive: int = 2
    spike_cooldown: timedelta = timedelta(minutes=10)
    baseline_alpha: float = 0.05
    expire: timedelta = timedelta(hours=2)
    confirm_aqi: int = 101
    spike_merge_m: float = 2000.0
    clear_after: timedelta = timedelta(minutes=2)
    max_sensors: int = 5000
    max_incidents: int = 2000


@dataclass(slots=True)
class Incident:
    id: str
    created: datetime
    updated: datetime
    lat: float
    lon: float
    category: str
    severity: str
    vec: Vector = field(default_factory=dict)
    reports: int = 0
    sensors: list[str] = field(default_factory=list)
    report_ids: list[str] = field(default_factory=list)
    aqi: int = 0
    last_text: str = ""
    sensor_note: str = ""
    category_votes: dict[str, float] = field(default_factory=dict)
    cleared: bool = False

    @property
    def source(self) -> str:
        if self.reports and self.sensors:
            return "mixed"
        return "report" if self.reports else "sensor"

    def to_alert(self) -> dict:
        place = geo.area_name(self.lat, self.lon)
        noun = {
            "traffic": "Traffic pollution",
            "industrial": "Industrial emissions",
            "smoke": "Smoke",
            "dust": "Dust",
            "odor": "Bad smell",
            "pollen": "High pollen",
            "other": "Poor air quality",
        }[self.category]
        title = f"{noun} near {place}"
        parts = []
        if self.reports:
            parts.append(f"{self.reports} resident report{'s' if self.reports != 1 else ''}")
        if not self.reports and len(self.sensors) > 1:
            parts.append(f"{len(self.sensors)} sensors above unhealthy levels")
        if self.sensor_note:
            parts.append(self.sensor_note)
        summary = "; ".join(parts) + "."
        if self.cleared:
            last = self.sensor_note.replace(" reads ", " at ")
            summary = (
                "Cleared: readings are back below unhealthy levels. "
                f"Last unhealthy reading: {last}."
            )
        if self.last_text:
            quote = self.last_text if len(self.last_text) <= 200 else self.last_text[:197] + "..."
            summary += f' Latest report: "{quote}"'
        return {
            "id": self.id,
            "created": _iso(self.created),
            "updated": _iso(self.updated),
            "lat": round(self.lat, 5),
            "lon": round(self.lon, 5),
            "category": self.category,
            "severity": self.severity,
            "source": self.source,
            "status": "cleared" if self.cleared else "active",
            "aqi": min(500, max(0, self.aqi)),
            "title": title[:120],
            "summary": summary[:600],
            "reports": self.reports,
            "sensors": self.sensors[:20],
        }


def _iso(t: datetime) -> str:
    return t.astimezone(UTC).isoformat().replace("+00:00", "Z")


def parse_time(s: str) -> datetime:
    t = datetime.fromisoformat(s.replace("Z", "+00:00"))
    if t.tzinfo is None:
        raise ValueError("timestamp without a time zone")
    return t


@dataclass(slots=True)
class _SensorState:
    lat: float
    lon: float
    ts: datetime
    pm25: float
    pm10: float
    no2: float
    baseline: float
    high_run: int = 0
    last_spike: datetime | None = None


@dataclass(frozen=True, slots=True)
class Report:
    id: str
    ts: datetime
    lat: float
    lon: float
    text: str


_ID_CHARS = set("abcdefghijklmnopqrstuvwxyz0123456789-")


def _valid_id(s: object) -> bool:
    return isinstance(s, str) and 0 < len(s) <= 48 and set(s) <= _ID_CHARS


def parse_report(payload: bytes) -> Report:
    """Parse and validate a report from the broker. Raises ValueError."""
    if len(payload) > 8192:
        raise ValueError("report too large")
    d = json.loads(payload)
    if not isinstance(d, dict):
        raise ValueError("report is not an object")
    text, lat, lon = d.get("text"), d.get("lat"), d.get("lon")
    if not _valid_id(d.get("id")) or not isinstance(text, str) or not 1 <= len(text) <= 500:
        raise ValueError("bad id or text")
    if not isinstance(lat, int | float) or not isinstance(lon, int | float):
        raise ValueError("bad location")
    if not geo.inside(float(lat), float(lon)):
        raise ValueError("location outside the city")
    return Report(d["id"], parse_time(str(d.get("ts", ""))), float(lat), float(lon), text)


READING_SOURCES = {"simulated", "sensor.community", "open-meteo"}
READING_KINDS = {"sensor", "model"}


def parse_reading(payload: bytes) -> dict:
    """Parse and validate a reading. NO2 and O3 are optional (low-cost particle
    sensors do not measure them) and read as 0 when missing; ``source`` and
    ``kind`` default to "simulated" and "sensor". Raises ValueError."""
    if len(payload) > 4096:
        raise ValueError("reading too large")
    d = json.loads(payload)
    if not isinstance(d, dict) or not _valid_id(d.get("sensor")):
        raise ValueError("bad reading")
    for k in ("no2", "o3"):
        if d.get(k) is None:
            d[k] = 0.0
    for k in ("lat", "lon", "pm25", "pm10", "no2", "o3"):
        v = d.get(k)
        if isinstance(v, bool) or not isinstance(v, int | float) or not math.isfinite(v):
            raise ValueError(f"bad {k}")
    if not geo.inside(d["lat"], d["lon"]):
        raise ValueError("location outside the service area")
    if not all(0 <= d[k] <= 10000 for k in ("pm25", "pm10", "no2", "o3")):
        raise ValueError("concentration out of range")
    d.setdefault("source", "simulated")
    d.setdefault("kind", "sensor")
    if d["source"] not in READING_SOURCES or d["kind"] not in READING_KINDS:
        raise ValueError("bad source or kind")
    d["ts"] = parse_time(str(d.get("ts", "")))
    return d


class Engine:
    """Holds incidents and sensor state in memory. Not thread-safe; call from one task."""

    def __init__(self, tuning: Tuning | None = None, id_salt: str = "") -> None:
        self.t = tuning or Tuning()
        self.incidents: dict[str, Incident] = {}
        self.sensors: dict[str, _SensorState] = {}
        self._salt = id_salt
        self._seen_reports: dict[str, str] = {}  # report id -> incident id

    def _new_id(self, seed: str) -> str:
        return "a-" + hashlib.sha256((self._salt + seed).encode()).hexdigest()[:16]

    def _expire(self, now: datetime) -> None:
        for iid in [i.id for i in self.incidents.values() if now - i.updated > self.t.expire]:
            inc = self.incidents.pop(iid)
            for rid in inc.report_ids:
                self._seen_reports.pop(rid, None)

    def _store(self, inc: Incident) -> None:
        if len(self.incidents) >= self.t.max_incidents:
            oldest = min(self.incidents.values(), key=lambda i: i.updated)
            for rid in self.incidents.pop(oldest.id).report_ids:
                self._seen_reports.pop(rid, None)
        self.incidents[inc.id] = inc

    def _candidates(
        self, lat: float, lon: float, now: datetime, spike: bool = False
    ) -> list[tuple[float, Incident]]:
        """Open incidents near (lat, lon) and updated within the window.

        With ``spike`` set, sensor-backed incidents up to ``spike_merge_m`` away
        also count, so one plume over several sensors stays one incident.
        """
        out = []
        for inc in self.incidents.values():
            if inc.cleared:
                continue
            if now - inc.updated > self.t.window or inc.updated - now > self.t.window:
                continue
            d = geo.haversine_m(lat, lon, inc.lat, inc.lon)
            if d <= self.t.radius_m or (spike and inc.sensors and d <= self.t.spike_merge_m):
                out.append((d, inc))
        return out

    def nearby_aqi(self, lat: float, lon: float, now: datetime) -> tuple[int, str | None]:
        best, which = 0, None
        for sid, s in self.sensors.items():
            if abs(now - s.ts) > self.t.sensor_fresh:
                continue
            if geo.haversine_m(lat, lon, s.lat, s.lon) <= self.t.nearby_sensor_m:
                a = aqi_pm25(s.pm25)
                if a > best:
                    best, which = a, sid
        return best, which

    def seen_report(self, report_id: str) -> bool:
        return report_id in self._seen_reports

    def add_report(self, r: Report, cls: Classification | None = None) -> Incident | None:
        """Process a report. Returns the incident it created or changed, or
        None for a duplicate delivery of a report already counted. ``cls``
        replaces the offline classification when given."""
        if r.id in self._seen_reports:
            return None
        self._expire(r.ts)
        cls = cls or classify_text(r.text)
        vec = vectorise(r.text)
        best: Incident | None = None
        best_score = -1.0
        for _, inc in self._candidates(r.lat, r.lon, r.ts):
            if not inc.reports:  # sensor-only incident: join on place and time
                score = 1.0
            else:
                sim = cosine(vec, inc.vec)
                need = self.t.sim_same_category if inc.category == cls.category else self.t.sim_any
                if sim < need:
                    continue
                score = sim
            if score > best_score:
                best, best_score = inc, score
        aqi, sensor = self.nearby_aqi(r.lat, r.lon, r.ts)
        sev = max_severity(cls.severity, severity_from_aqi(aqi)) if aqi else cls.severity
        if best is None:
            inc = Incident(
                id=self._new_id(r.id),
                created=r.ts,
                updated=r.ts,
                lat=r.lat,
                lon=r.lon,
                category=cls.category,
                severity=sev,
            )
            self._store(inc)
        else:
            inc = best
            n = inc.reports + (1 if inc.sensors and not inc.reports else 0)
            inc.lat = (inc.lat * n + r.lat) / (n + 1) if n else r.lat
            inc.lon = (inc.lon * n + r.lon) / (n + 1) if n else r.lon
            inc.updated = max(inc.updated, r.ts)
            inc.severity = max_severity(inc.severity, sev)
        inc.reports += 1
        inc.report_ids.append(r.id)
        inc.vec = add_into(inc.vec, vec)
        inc.category_votes[cls.category] = inc.category_votes.get(cls.category, 0) + max(
            cls.confidence, 0.1
        )
        inc.category = _vote(inc.category_votes, inc.category)
        inc.last_text = r.text.strip()
        if sensor and aqi >= inc.aqi:
            inc.aqi = aqi
            # A nearby sensor only counts as backing the report (source "mixed")
            # when it reads above "moderate"; otherwise it is context.
            if aqi >= self.t.confirm_aqi and sensor not in inc.sensors:
                inc.sensors.append(sensor)
            inc.sensor_note = _sensor_note(sensor, self.sensors[sensor].pm25, aqi)
        self._seen_reports[r.id] = inc.id
        return inc

    def add_reading(self, d: dict) -> Incident | None:
        """Update sensor state; returns an incident if this reading is a spike."""
        sid, ts, pm25 = d["sensor"], d["ts"], float(d["pm25"])
        s = self.sensors.get(sid)
        if s is None:
            if len(self.sensors) >= self.t.max_sensors:
                return None
            self.sensors[sid] = _SensorState(
                d["lat"], d["lon"], ts, pm25, d["pm10"], d["no2"], baseline=pm25
            )
            return None
        if ts <= s.ts:
            return None  # duplicate or out of order
        s.lat, s.lon, s.ts, s.pm25 = d["lat"], d["lon"], ts, pm25
        s.pm10, s.no2 = d["pm10"], d["no2"]
        high = pm25 >= self.t.spike_min_pm25 and pm25 >= self.t.spike_ratio * s.baseline
        if high:
            s.high_run += 1
        else:
            s.high_run = 0
            a = self.t.baseline_alpha
            s.baseline = (1 - a) * s.baseline + a * pm25  # spikes do not raise the baseline
        if s.high_run < self.t.spike_consecutive:
            return None
        if s.last_spike and ts - s.last_spike < self.t.spike_cooldown:
            return None
        s.last_spike = ts
        self._expire(ts)
        return self._sensor_spike(sid, s)

    def _sensor_spike(self, sid: str, s: _SensorState) -> Incident:
        aqi = aqi_pm25(s.pm25)
        cands = self._candidates(s.lat, s.lon, s.ts, spike=True)
        if cands:
            inc = min(cands, key=lambda c: c[0])[1]
            inc.updated = max(inc.updated, s.ts)
        else:
            inc = Incident(
                id=self._new_id(f"{sid}@{s.ts.isoformat()}"),
                created=s.ts,
                updated=s.ts,
                lat=s.lat,
                lon=s.lon,
                category=_sensor_category(s),
                severity="low",
            )
            self._store(inc)
        if sid not in inc.sensors:
            inc.sensors.append(sid)
            if not inc.reports:
                self._recentre(inc)
        inc.aqi = max(inc.aqi, aqi)
        inc.severity = max_severity(inc.severity, severity_from_aqi(aqi))
        inc.sensor_note = _sensor_note(sid, s.pm25, aqi)
        if not inc.reports and inc.category == "other":
            inc.category = _sensor_category(s)
        return inc

    def _recentre(self, inc: Incident) -> None:
        """Place a sensor-only incident at the mean position of its sensors."""
        pts = [self.sensors[s] for s in inc.sensors if s in self.sensors]
        if pts:
            inc.lat = sum(p.lat for p in pts) / len(pts)
            inc.lon = sum(p.lon for p in pts) / len(pts)

    def sweep(self, now: datetime) -> list[Incident]:
        """Clear sensor-only incidents whose sensors have all recovered.

        An incident is cleared when it has had no new spike for ``clear_after``
        and every one of its sensors has a fresh reading below ``confirm_aqi``.
        A sensor that stopped reporting keeps its incident open until it
        expires. Incidents with resident reports are never cleared this way:
        people said something is wrong, so they stay until they expire.
        Returns the incidents that were cleared.
        """
        out = []
        for inc in self.incidents.values():
            if inc.cleared or inc.reports or not inc.sensors:
                continue
            if now - inc.updated < self.t.clear_after:
                continue
            ok = True
            for sid in inc.sensors:
                s = self.sensors.get(sid)
                if (
                    s is None
                    or now - s.ts > self.t.sensor_fresh
                    or s.ts <= inc.updated
                    or aqi_pm25(s.pm25) >= self.t.confirm_aqi
                ):
                    ok = False
                    break
            if ok:
                inc.cleared = True
                inc.updated = now
                out.append(inc)
        return out


def _vote(votes: dict[str, float], current: str) -> str:
    named = {k: v for k, v in votes.items() if k != "other"}
    if not named:
        return current
    return max(named, key=lambda k: (named[k], k == current))


def _sensor_category(s: _SensorState) -> str:
    if s.pm10 >= 2.5 * max(s.pm25, 1):
        return "dust"
    if s.no2 >= 200:
        return "traffic"
    return "other"


def _sensor_note(sid: str, pm25: float, aqi: int) -> str:
    return f"sensor {sid} reads PM2.5 {pm25:.0f} µg/m³ (AQI {aqi})"
