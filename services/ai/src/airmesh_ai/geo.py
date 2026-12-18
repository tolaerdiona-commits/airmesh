"""Geography helpers for the service area, Tirana in Albania.

The bounds and the place list mirror internal/tirana in Go. Place coordinates
come from the places' Wikipedia articles (see docs/DECISIONS.md D21).
"""

from __future__ import annotations

import math

MIN_LAT, MAX_LAT = 41.290, 41.370
MIN_LON, MAX_LON = 19.740, 19.900

EARTH_RADIUS_M = 6_371_000.0

# Name an alert after the nearest of these when it is within this distance.
NEAR_M = 2500.0

PLACES: list[tuple[str, float, float]] = [
    ("Skanderbeg Square", 41.32833, 19.81833),
    ("New Bazaar (Pazari i Ri)", 41.33009, 19.82470),
    ("Fortress of Justinian", 41.32639, 19.82194),
    ("Pyramid of Tirana", 41.32306, 19.82139),
    ("Mother Teresa Square", 41.31790, 19.82130),
    ("Grand Park of Tirana", 41.31278, 19.82222),
    ("Botanical Gardens", 41.31028, 19.80611),
    ("Tirana Zoo", 41.30781, 19.80939),
    ("Farka Lake", 41.31472, 19.86056),
    ("Laprakë", 41.33944, 19.79444),
    ("Ali Demi", 41.32750, 19.82944),
    ("Allias", 41.34694, 19.83639),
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


def area_name(lat: float, lon: float) -> str:
    """The nearest well-known place within NEAR_M, otherwise "Tirana"."""
    best, name = NEAR_M, "Tirana"
    for n, plat, plon in PLACES:
        d = haversine_m(lat, lon, plat, plon)
        if d <= best:
            best, name = d, n
    return name
