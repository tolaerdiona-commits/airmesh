"""Rule-based classification of resident reports.

Report text is untrusted input. It is only matched against fixed word lists
here; it never changes prompts, rules, tool calls or what the service does.
"""

from __future__ import annotations

import re
from dataclasses import dataclass

from .textvec import normalise

CATEGORIES = ("traffic", "industrial", "smoke", "dust", "odor", "pollen", "other")
SEVERITIES = ("low", "moderate", "high", "severe")

# Stems are matched against the start of each word, after accents are removed,
# so "smok" matches smoke, smoky, smoking. English and some Albanian.
_KEYWORDS: dict[str, dict[str, float]] = {
    "traffic": {
        "traffic": 2,
        "exhaust": 2,
        "diesel": 2,
        "car": 1,
        "cars": 1,
        "truck": 1.5,
        "lorr": 1.5,
        "bus": 1,
        "buses": 1,
        "jam": 1.5,
        "congest": 2,
        "idling": 2,
        "rush": 1,
        "fumes": 1,
        "trafik": 2,
        "makin": 1.5,
        "kamion": 1.5,
        "autobus": 1,
    },
    "industrial": {
        "factor": 2,
        "plant": 1.5,
        "chimney": 2,
        "stack": 1.5,
        "industr": 2,
        "refiner": 2,
        "incinerat": 2,
        "furnace": 2,
        "chemical": 1.5,
        "kiln": 2,
        "cement": 1.5,
        "fabrik": 2,
        "oxhak": 2,
        "uzin": 2,
    },
    "smoke": {
        "smok": 2,
        "fire": 2,
        "burn": 2,
        "flame": 2,
        "ash": 1.5,
        "soot": 1.5,
        "bonfire": 2,
        "wildfire": 2.5,
        "blaze": 2,
        "tym": 2,
        "zjarr": 2,
        "djeg": 1.5,
    },
    "dust": {
        "dust": 2.5,
        "construct": 1.5,
        "demoli": 2,
        "sand": 1.5,
        "gravel": 1.5,
        "quarr": 2,
        "excavat": 2,
        "digging": 1.5,
        "pluhur": 2.5,
        "ndertim": 1.5,
    },
    "odor": {
        "smell": 2,
        "stink": 2,
        "stench": 2,
        "odo": 2,
        "rotten": 1.5,
        "sewage": 2,
        "sulph": 1.5,
        "sulf": 1.5,
        "garbage": 1.5,
        "rubbish": 1.5,
        "waste": 1,
        "landfill": 2,
        "ere": 1.5,
        "qelb": 2,
        "plehra": 1.5,
        "mbeturin": 1.5,
    },
    "pollen": {
        "pollen": 3,
        "hay": 1.5,
        "sneez": 1.5,
        "allerg": 2,
        "blossom": 1.5,
        "grass": 1,
        "polen": 3,
        "alergji": 2,
    },
}

# Words that raise or lower severity. Only these change severity from text.
_SEVERE = {
    "hospital",
    "ambulanc",
    "fainted",
    "passed out",
    "collaps",
    "unconscious",
    "spital",
    "emergenc",
}
_HIGH = {
    "can t breathe",
    "cant breathe",
    "cannot breathe",
    "chok",
    "cough",
    "wheez",
    "asthma",
    "eyes burn",
    "burning eyes",
    "sting",
    "thick",
    "dense",
    "black",
    "heavy",
    "terrible",
    "awful",
    "unbearable",
    "frymemarrje",
    "kolle",
    "dendur",
}
# Phrases where a severity word describes something else ("heavy traffic").
_NOT_SEVERITY = re.compile(r"\b(?:heavy|thick|dense) (?:traffic|congestion)\b")
_LOW = {"slight", "faint smell", "a bit", "little", "mild", "light", "barely", "pak", "lehte"}

_WORD = re.compile(r"\w+", re.UNICODE)

# Symptoms that contain category words ("burn") but say nothing about the source.
_SYMPTOMS = re.compile(r"\b(?:eyes? (?:are |is )?burn\w*|burning eyes?|throat burn\w*)\b")


def _deletions(stem: str) -> set[str]:
    """The stem with one inner letter missing, for long stems: tolerates a
    dropped letter such as "chemial" or "polle"."""
    if len(stem) < 5:
        return set()
    return {stem[:i] + stem[i + 1 :] for i in range(1, len(stem))}


_TYPO_STEMS: dict[str, dict[str, float]] = {
    cat: {d: w for stem, w in stems.items() for d in _deletions(stem)}
    for cat, stems in _KEYWORDS.items()
}


@dataclass(frozen=True, slots=True)
class Classification:
    category: str
    severity: str
    confidence: float  # share of the keyword score won by the chosen category
    scores: dict[str, float]


def _phrase_hit(text: str, phrases: set[str]) -> bool:
    words = text.split()
    for p in phrases:
        if " " in p:
            if p in text:
                return True
        elif any(w.startswith(p) for w in words):
            return True
    return False


def classify_text(text: str) -> Classification:
    """Classify category and text-only severity of a report."""
    norm = normalise(text)
    words = _WORD.findall(_SYMPTOMS.sub(" ", norm))
    scores = dict.fromkeys(CATEGORIES, 0.0)
    for cat, stems in _KEYWORDS.items():
        for w in words:
            best = 0.0
            for stem, weight in stems.items():
                if w.startswith(stem) and (len(stem) >= 4 or w == stem or len(w) <= len(stem) + 2):
                    best = max(best, weight)
            if best == 0.0 and len(w) >= 4:
                for stem, weight in _TYPO_STEMS[cat].items():
                    if w.startswith(stem) or (w == stem[: len(w)] and len(w) >= len(stem) - 1):
                        best = max(best, weight * 0.75)
            scores[cat] += best
    total = sum(scores.values())
    if total == 0:
        category, confidence = "other", 0.0
    else:
        category = max(CATEGORIES[:-1], key=lambda c: (scores[c], -CATEGORIES.index(c)))
        confidence = scores[category] / total

    sev_text = _NOT_SEVERITY.sub(" ", norm)
    if _phrase_hit(sev_text, _SEVERE):
        severity = "severe"
    elif _phrase_hit(sev_text, _HIGH):
        severity = "high"
    elif _phrase_hit(sev_text, _LOW):
        severity = "low"
    else:
        severity = "moderate"
    return Classification(category, severity, round(confidence, 3), scores)


def severity_from_aqi(aqi: int) -> str:
    if aqi > 200:
        return "severe"
    if aqi > 150:
        return "high"
    if aqi > 100:
        return "moderate"
    return "low"


def max_severity(a: str, b: str) -> str:
    return a if SEVERITIES.index(a) >= SEVERITIES.index(b) else b
