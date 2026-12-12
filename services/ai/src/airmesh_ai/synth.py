"""Synthetic labelled reports for evaluating the classifier and de-duplication.

Everything here is made up: places are in a fake city at sea near 0°N 0°E and
the texts come from templates. There are two template sets. "dev" was used
while choosing keywords and thresholds; "test" was written separately with
different wording and is used only to report results. Both were written by
the same author as the rules, so results show the rules work as designed on
plausible text, not how they would do on real residents' reports.
"""

from __future__ import annotations

import random
from dataclasses import dataclass
from datetime import UTC, datetime, timedelta

from . import geo

_DEV = {
    "traffic": [
        "Heavy traffic on {street} and the exhaust fumes are {feel}",
        "Diesel smell from trucks idling at {street}, {feel}",
        "Long jam near {street}, car exhaust everywhere",
        "Buses queuing on {street} again, fumes {feel}",
    ],
    "industrial": [
        "The factory chimney by {street} is pouring out grey plumes",
        "Chemical smell coming from the plant next to {street}",
        "Black stack emissions from the industrial site near {street}",
        "Furnace at the works on {street} is venting again",
    ],
    "smoke": [
        "Smoke over {street}, looks like a fire",
        "Someone is burning rubbish near {street}, smoke {feel}",
        "Big bonfire by {street}, ash falling on cars",
        "Fire near {street}, the smoke is {feel}",
    ],
    "dust": [
        "Construction dust blowing across {street}",
        "Demolition site at {street} throwing up clouds of dust",
        "Sand and dust from the quarry trucks on {street}",
        "Excavation near {street}, dust everywhere",
    ],
    "odor": [
        "Awful smell near {street}, like sewage",
        "Rotten egg odor around {street}",
        "Stench from the garbage pile on {street}",
        "Strong bad smell drifting over {street}",
    ],
    "pollen": [
        "Pollen is everywhere around {street}, sneezing nonstop",
        "Trees on {street} are releasing so much pollen",
        "Allergy season hit hard near {street}, pollen on every car",
    ],
}

_TEST = {
    "traffic": [
        "Gridlock at {street}, the air tastes of exhaust",
        "Cars backed up along {street} for an hour, fumes {feel}",
        "Lorries revving at the {street} lights, diesel {feel}",
        "Rush hour on {street}, congestion and fumes",
        "Trafik i rende ne {street}, tym nga makinat",
    ],
    "industrial": [
        "Plumes from the cement works beside {street}",
        "The incinerator near {street} is running and it shows",
        "Thick emissions from the refinery stacks by {street}",
        "Oxhaku i fabrikes prane {street} nxjerr tym",
    ],
    "smoke": [
        "Wildfire smoke drifting into {street}",
        "Blaze in a yard near {street}, smoke rising",
        "Burning tyres somewhere close to {street}, soot in the air",
        "Zjarr afer {street}, ka shume tym",
    ],
    "dust": [
        "Gravel lorries leaving a dust trail down {street}",
        "Digging works on {street} and dust is blowing into homes",
        "Building site at {street} not damping down, dusty air",
        "Pluhur nga ndertimi ne {street}",
    ],
    "odor": [
        "Smells like rotting waste at {street}",
        "Sulphur stink all along {street}",
        "The landfill odour reached {street} again",
        "Era e plehrave ne {street} eshte e padurueshme",
    ],
    "pollen": [
        "Grass pollen so high near {street} my allergies flared",
        "Blossom pollen coating everything on {street}",
        "Polen shume ne {street}, alergji",
    ],
}

_FEEL = {
    "dev": {
        "low": ["a bit noticeable", "mild", "only slight"],
        "moderate": ["noticeable", "annoying", "unpleasant"],
        "high": ["thick and I keep coughing", "so dense my eyes burn", "heavy and awful"],
        "severe": ["bad, a neighbour went to hospital", "so bad someone collapsed"],
    },
    "test": {
        "low": ["barely there", "light", "a little"],
        "moderate": ["hard to ignore", "pretty bad", "lingering"],
        "high": ["choking, I'm wheezing", "terrible, burning eyes", "unbearable and black"],
        "severe": ["an ambulance came for a child", "people fainted, emergency services here"],
    },
}

_STREETS = [
    "Harbour Road",
    "Mill Lane",
    "Station Street",
    "Elm Avenue",
    "Quay Street",
    "the ring road",
    "Church Square",
    "Park Row",
    "Bridge Street",
    "the market",
]


@dataclass(frozen=True, slots=True)
class LabelledReport:
    id: str
    ts: datetime
    lat: float
    lon: float
    text: str
    category: str
    severity: str
    cluster: int


def _text(rng: random.Random, split: str, category: str, severity: str) -> str:
    tmpl = rng.choice((_DEV if split == "dev" else _TEST)[category])
    feel = rng.choice(_FEEL[split][severity])
    text = tmpl.format(street=rng.choice(_STREETS), feel=feel)
    if "{feel}" not in tmpl:
        text += f", {feel}"
    if rng.random() < 0.15:  # a typo: drop one character
        i = rng.randrange(1, len(text) - 1)
        text = text[:i] + text[i + 1 :]
    return text


def generate(
    seed: int,
    split: str = "test",
    incidents: int = 120,
    start: datetime | None = None,
    hours: float = 12.0,
) -> list[LabelledReport]:
    """Reports from ``incidents`` labelled clusters spread over ``hours``,
    sorted by time. A short ``hours`` packs incidents close together, which is
    the hard case for de-duplication."""
    if split not in ("dev", "test"):
        raise ValueError("split must be dev or test")
    rng = random.Random(seed)
    t0 = start or datetime(2026, 3, 1, 6, 0, tzinfo=UTC)
    cats = list(_DEV)
    sev_weights = {"low": 2, "moderate": 4, "high": 3, "severe": 1}
    out: list[LabelledReport] = []
    for k in range(incidents):
        cat = rng.choice(cats)
        sev = rng.choices(list(sev_weights), weights=list(sev_weights.values()))[0]
        lat = rng.uniform(geo.MIN_LAT + 0.005, geo.MAX_LAT - 0.005)
        lon = rng.uniform(geo.MIN_LON + 0.005, geo.MAX_LON - 0.005)
        when = t0 + timedelta(minutes=rng.uniform(0, hours * 60))
        for j in range(rng.choice([1, 1, 2, 3, 3, 4, 5, 6])):
            # Within about 150 m and 20 minutes of the incident.
            dlat, dlon = rng.gauss(0, 0.0007), rng.gauss(0, 0.0007)
            out.append(
                LabelledReport(
                    id=f"r-{seed}-{k}-{j}",
                    ts=when + timedelta(minutes=rng.uniform(0, 20)),
                    lat=min(geo.MAX_LAT, max(geo.MIN_LAT, lat + dlat)),
                    lon=min(geo.MAX_LON, max(geo.MIN_LON, lon + dlon)),
                    text=_text(rng, split, cat, sev),
                    category=cat,
                    severity=sev,
                    cluster=k,
                )
            )
    out.sort(key=lambda r: r.ts)
    return out
