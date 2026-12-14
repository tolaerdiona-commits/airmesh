"""Settings read by the entry point."""

import pytest


def test_clear_after_setting(monkeypatch: pytest.MonkeyPatch) -> None:
    from airmesh_ai.__main__ import parse_args

    monkeypatch.delenv("AIRMESH_CLEAR_AFTER", raising=False)
    assert parse_args([]).clear_after == 120
    monkeypatch.setenv("AIRMESH_CLEAR_AFTER", "30")
    assert parse_args([]).clear_after == 30
