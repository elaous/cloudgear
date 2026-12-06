from __future__ import annotations

import threading

_values: dict[str, str] = {}
_lock = threading.Lock()


def reset_memory_secrets() -> None:
    with _lock:
        _values.clear()


def _direct_child(name: str, prefix: str) -> bool:
    return name.startswith(prefix + "/") and "/" not in name[len(prefix) + 1 :]


class MemorySecretDriver:
    def get(self, name: str) -> str | None:
        with _lock:
            return _values.get(name)

    def get_many(self, names: list[str]) -> dict[str, str]:
        with _lock:
            return {n: _values[n] for n in names if n in _values}

    def list(self, prefix: str) -> dict[str, str]:
        with _lock:
            return {n: v for n, v in _values.items() if _direct_child(n, prefix)}

    def names(self, prefix: str) -> list[str]:
        with _lock:
            return sorted(n for n in _values if _direct_child(n, prefix))

    def put(self, name: str, value: str) -> None:
        with _lock:
            _values[name] = value
