from __future__ import annotations

import threading

_stores: dict[str, dict[str, bytes]] = {}
_lock = threading.Lock()


def reset_memory_blobs() -> None:
    with _lock:
        for objects in _stores.values():
            objects.clear()


class MemoryBlobDriver:
    """Drivers of the same location share their objects."""

    def __init__(self, location: str) -> None:
        with _lock:
            self._objects = _stores.setdefault(location, {})

    def get(self, key: str) -> bytes | None:
        with _lock:
            return self._objects.get(key)

    def put(self, key: str, data: bytes, content_type: str | None) -> None:
        with _lock:
            self._objects[key] = bytes(data)

    def delete(self, key: str) -> None:
        with _lock:
            self._objects.pop(key, None)

    def list(self, prefix: str) -> list[str]:
        with _lock:
            return sorted(k for k in self._objects if k.startswith(prefix))

    def exists(self, key: str) -> bool:
        with _lock:
            return key in self._objects
