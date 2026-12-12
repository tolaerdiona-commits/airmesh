"""Geography helpers for the synthetic city."""

from __future__ import annotations

import math

# The synthetic city: open sea near 0°N 0°E, matching internal/sim in Go.
MIN_LAT, MAX_LAT = 0.010, 0.090
MIN_LON, MAX_LON = 0.010, 0.130

EARTH_RADIUS_M = 6_371_000.0

_DISTRICTS = [
    ["West Docks", "Harbour Gate", "East Quay"],
    ["Mill Quarter", "Old Town", "Market Hill"],
    ["Northfield", "University", "Ridge Park"],
]


def inside(lat: float, lon: float) -> bool:
    return (
        math.isfinite(lat)
        and math.isfinite(lon)
        and MIN_LAT <= lat <= MAX_LAT
        and MIN_LON <= lon <= MAX_LON
    )


def haversine_m(lat1: float, lon1: float, lat2: float, lon2: float) -> float:
    p1, p2 = math.radians(lat1), math.radians(lat2)
    dp, dl = p2 - p1, math.radians(lon2 - lon1)
    a = math.sin(dp / 2) ** 2 + math.cos(p1) * math.cos(p2) * math.sin(dl / 2) ** 2
    return 2 * EARTH_RADIUS_M * math.asin(math.sqrt(min(1.0, a)))


def district(lat: float, lon: float) -> str:
    """A made-up district name for a point, from a 3 by 3 grid."""
    row = min(2, max(0, int((lat - MIN_LAT) / (MAX_LAT - MIN_LAT) * 3)))
    col = min(2, max(0, int((lon - MIN_LON) / (MAX_LON - MIN_LON) * 3)))
    return _DISTRICTS[row][col]
