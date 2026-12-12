"""Offline text vectors for duplicate detection.

These are hashed character n-gram vectors (n = 3 to 5), L2-normalised. They are
not a learned embedding: they capture shared wording and spelling, which is
what duplicate reports of the same smell or smoke mostly have in common, and
they need no model download, no GPU and no network.
"""

from __future__ import annotations

import math
import re
import unicodedata
import zlib

DIMS = 1 << 15
_SPACE = re.compile(r"\s+")
_KEEP = re.compile(r"[^\w\s]", re.UNICODE)

Vector = dict[int, float]


def normalise(text: str) -> str:
    """Lowercase, strip accents and punctuation, collapse spaces."""
    text = unicodedata.normalize("NFKD", text.lower())
    text = "".join(c for c in text if not unicodedata.combining(c))
    text = _KEEP.sub(" ", text)
    return _SPACE.sub(" ", text).strip()


def vectorise(text: str) -> Vector:
    t = f" {normalise(text)} "
    counts: dict[int, float] = {}
    for n in (3, 4, 5):
        for i in range(len(t) - n + 1):
            gram = t[i : i + n]
            if gram.strip() == "":
                continue
            h = zlib.crc32(gram.encode()) % DIMS
            counts[h] = counts.get(h, 0.0) + 1.0
    norm = math.sqrt(sum(v * v for v in counts.values()))
    if norm == 0:
        return {}
    return {k: v / norm for k, v in counts.items()}


def cosine(a: Vector, b: Vector) -> float:
    if len(a) > len(b):
        a, b = b, a
    return sum(v * b.get(k, 0.0) for k, v in a.items())


def add_into(acc: Vector, v: Vector) -> Vector:
    """Return the normalised sum of acc and v (a running centroid)."""
    out = dict(acc)
    for k, x in v.items():
        out[k] = out.get(k, 0.0) + x
    norm = math.sqrt(sum(x * x for x in out.values()))
    return {k: x / norm for k, x in out.items()} if norm else {}
