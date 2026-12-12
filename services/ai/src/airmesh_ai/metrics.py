"""A small Prometheus text-format registry, so the service needs no client library."""

from __future__ import annotations

import threading
from collections.abc import Callable


class Metrics:
    def __init__(self) -> None:
        self._lock = threading.Lock()
        self._counters: dict[str, tuple[str, dict[str, float]]] = {}
        self._gauges: dict[str, tuple[str, Callable[[], float]]] = {}

    def counter(self, name: str, help_text: str) -> None:
        self._counters[name] = (help_text, {})

    def inc(self, name: str, label: str = "", by: float = 1.0) -> None:
        with self._lock:
            values = self._counters[name][1]
            values[label] = values.get(label, 0.0) + by

    def get(self, name: str, label: str = "") -> float:
        with self._lock:
            return self._counters[name][1].get(label, 0.0)

    def gauge(self, name: str, help_text: str, fn: Callable[[], float]) -> None:
        self._gauges[name] = (help_text, fn)

    def render(self) -> str:
        lines: list[str] = []
        with self._lock:
            for name, (help_text, values) in sorted(self._counters.items()):
                lines += [f"# HELP {name} {help_text}", f"# TYPE {name} counter"]
                for label, v in sorted(values.items()) or [("", 0.0)]:
                    lines.append(f"{name}{label} {v:g}")
        for name, (help_text, fn) in sorted(self._gauges.items()):
            lines += [f"# HELP {name} {help_text}", f"# TYPE {name} gauge", f"{name} {fn():g}"]
        return "\n".join(lines) + "\n"


def label(key: str, value: str) -> str:
    """A one-label suffix. Values are fixed strings from this code, never input."""
    return '{%s="%s"}' % (key, value)  # noqa: UP031
