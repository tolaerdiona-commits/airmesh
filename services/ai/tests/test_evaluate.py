from airmesh_ai.evaluate import evaluate
from airmesh_ai.synth import generate


def test_synthetic_data_is_deterministic():
    assert generate(5, "test", 10) == generate(5, "test", 10)
    assert generate(5, "test", 10) != generate(6, "test", 10)


def test_evaluation_floor_on_dev_split():
    # A regression guard on the split used for tuning, not a quality claim.
    r = evaluate(101, "dev")
    assert r["category_accuracy"] >= 0.95
    assert r["severity_accuracy"] >= 0.9
    assert r["dedup_pair_f1"] >= 0.9
