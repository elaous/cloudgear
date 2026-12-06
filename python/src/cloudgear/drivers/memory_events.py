from __future__ import annotations

import threading

from ..events import Event

_published: list[tuple[str, Event]] = []
_lock = threading.Lock()


def memory_events() -> list[tuple[str, Event]]:
    return list(_published)


def reset_memory_events() -> None:
    _published.clear()


class MemoryEventDriver:
    def publish(self, event: Event) -> str:
        with _lock:
            event_id = f"memory-{len(_published) + 1}"
            _published.append((event_id, event))
            return event_id
