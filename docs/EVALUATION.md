# AI service evaluation

These numbers come from real runs of `python -m airmesh_ai.evaluate` on
synthetic data. Read the limits before relying on them.

## What was measured

- **Category:** accuracy and macro F1 of `classify_text` against the label of
  each synthetic report.
- **Severity:** accuracy of the text-only severity (sensor readings are not
  part of this test).
- **De-duplication:** every pair of reports is checked. A pair counts as a true
  positive when both reports belong to the same synthetic incident and the
  engine put them in the same incident. Precision, recall and F1 are over
  pairs.

## Data

- `airmesh_ai.synth` builds 120 incidents per seed, each with 1 to 6 reports
  placed within about 150 m and 20 minutes of the incident, inside the service area (made up until D21, Tirana since; the box is the same size, so the scores did not change).
  About 15% of reports have one letter dropped.
- Two template sets. **dev** was used while choosing keywords and thresholds.
  **test** has different wording, including some Albanian, and was used only
  for the numbers below.
- Both sets were written by the same author as the keyword rules. These
  numbers show the rules work as designed on plausible text. They say nothing
  about real residents' reports, which will be messier.

## Results on the test templates

Command (repeated with `--hours 1`):

```
cd services/ai
uv run python -m airmesh_ai.evaluate --split test --seeds 1 2 3 --hours 12
```

Mean of seeds 1, 2 and 3:

| Incidents spread over | Category accuracy | Category macro F1 | Severity accuracy | Dedup precision | Dedup recall | Dedup F1 |
|---|---|---|---|---|---|---|
| 12 hours | 0.996 | 0.856 | 0.966 | 0.971 | 0.894 | 0.931 |
| 1 hour (crowded) | 0.996 | 0.856 | 0.966 | 0.844 | 0.893 | 0.868 |

Per run:

| Seed | Spread | Reports | True incidents | Predicted incidents |
|---|---|---|---|---|
| 1 | 12 h | 381 | 120 | 131 |
| 2 | 12 h | 380 | 120 | 132 |
| 3 | 12 h | 393 | 120 | 136 |
| 1 | 1 h | 381 | 120 | 121 |
| 2 | 1 h | 380 | 120 | 124 |
| 3 | 1 h | 393 | 120 | 126 |

Notes:

- Category macro F1 is lower than accuracy because a few reports were
  classified as "other", a label no synthetic report has, so "other" scores
  an F1 of 0 and pulls the average of seven labels down.
- The four category errors are all reports where the dropped letter hit the
  only keyword: "dusy" and "dsty" (short stems get no typo tolerance) and
  "thecement" (a dropped space).
- In the crowded case more incidents of the same category happen within
  500 m and 30 minutes of each other, and the engine merges some of them.
  That is where precision drops.
- On this data, place, time and category do most of the de-duplication work.
  The text-similarity check matters only when categories differ.

## Machine

Same machine as `BENCHMARKS.md`: 4 vCPU Intel Xeon at 2.30 GHz, 15 GB RAM,
Linux 6.18. Python 3.13.18, run on 2026-12-12. The evaluation is
deterministic for a given seed.
