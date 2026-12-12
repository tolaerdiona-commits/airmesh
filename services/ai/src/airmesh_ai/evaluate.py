"""Evaluate the classifier and de-duplication on synthetic labelled reports.

    python -m airmesh_ai.evaluate --split test --seeds 1 2 3

Prints JSON. See synth.py for what these numbers can and cannot tell you.
"""

from __future__ import annotations

import argparse
import json
import platform
from collections import Counter
from itertools import combinations

from .classify import CATEGORIES, SEVERITIES, classify_text
from .engine import Engine, Report
from .synth import generate


def _macro_f1(pairs: list[tuple[str, str]], labels: tuple[str, ...]) -> float:
    f1s = []
    for lab in labels:
        tp = sum(1 for t, p in pairs if t == lab and p == lab)
        fp = sum(1 for t, p in pairs if t != lab and p == lab)
        fn = sum(1 for t, p in pairs if t == lab and p != lab)
        if tp + fp + fn == 0:
            continue
        prec = tp / (tp + fp) if tp + fp else 0.0
        rec = tp / (tp + fn) if tp + fn else 0.0
        f1s.append(2 * prec * rec / (prec + rec) if prec + rec else 0.0)
    return sum(f1s) / len(f1s) if f1s else 0.0


def evaluate(seed: int, split: str, incidents: int = 120, hours: float = 12.0) -> dict:
    data = generate(seed, split, incidents, hours=hours)
    cat_pairs = []
    sev_pairs = []
    for r in data:
        c = classify_text(r.text)
        cat_pairs.append((r.category, c.category))
        sev_pairs.append((r.severity, c.severity))

    eng = Engine(id_salt=str(seed))
    assigned: dict[str, str] = {}
    for r in data:
        inc = eng.add_report(Report(r.id, r.ts, r.lat, r.lon, r.text))
        if inc is None:
            raise RuntimeError(f"report {r.id} was treated as a duplicate")
        assigned[r.id] = inc.id
    tp = fp = fn = 0
    for a, b in combinations(data, 2):
        same_true = a.cluster == b.cluster
        same_pred = assigned[a.id] == assigned[b.id]
        tp += same_true and same_pred
        fp += (not same_true) and same_pred
        fn += same_true and not same_pred
    prec = tp / (tp + fp) if tp + fp else 1.0
    rec = tp / (tp + fn) if tp + fn else 1.0
    return {
        "seed": seed,
        "split": split,
        "hours": hours,
        "reports": len(data),
        "true_incidents": len({r.cluster for r in data}),
        "predicted_incidents": len(set(assigned.values())),
        "category_accuracy": round(sum(t == p for t, p in cat_pairs) / len(data), 3),
        "category_macro_f1": round(_macro_f1(cat_pairs, CATEGORIES), 3),
        "severity_accuracy": round(sum(t == p for t, p in sev_pairs) / len(data), 3),
        "severity_macro_f1": round(_macro_f1(sev_pairs, SEVERITIES), 3),
        "dedup_pair_precision": round(prec, 3),
        "dedup_pair_recall": round(rec, 3),
        "dedup_pair_f1": round(2 * prec * rec / (prec + rec), 3) if prec + rec else 0.0,
        "category_confusions": dict(
            Counter(f"{t}->{p}" for t, p in cat_pairs if t != p).most_common(5)
        ),
    }


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--split", choices=["dev", "test"], default="test")
    ap.add_argument("--seeds", type=int, nargs="+", default=[1, 2, 3])
    ap.add_argument("--incidents", type=int, default=120)
    ap.add_argument("--hours", type=float, default=12.0, help="time span of the incidents")
    args = ap.parse_args()
    runs = [evaluate(s, args.split, args.incidents, args.hours) for s in args.seeds]
    keys = [k for k, v in runs[0].items() if isinstance(v, float)]
    mean = {k: round(sum(r[k] for r in runs) / len(runs), 3) for k in keys}
    print(
        json.dumps(
            {"python": platform.python_version(), "runs": runs, "mean": mean},
            indent=2,
            ensure_ascii=False,
        )
    )


if __name__ == "__main__":
    main()
