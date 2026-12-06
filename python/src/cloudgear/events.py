from __future__ import annotations

import json
import os
import re
import threading
from dataclasses import dataclass
from typing import Any, Callable, Protocol

PROVIDERS = ("aws",)
DEFAULT_SOURCE = "cloudgear"
_MAX_DETAIL_BYTES = 250_000

_BUS_NAME = re.compile(r"[A-Za-z0-9._-]{1,200}")
_TYPE = re.compile(r"[A-Za-z0-9._:/ -]{1,128}")


_factories: "dict[str, Callable[[str | None], EventDriver]]" = {}


def register_event_driver(provider: str, factory: "Callable[[str | None], EventDriver]") -> None:
    """factory(region) makes the driver of a provider."""
    _factories[provider] = factory


@dataclass(frozen=True)
class Event:
    bus: str
    source: str
    type: str
    detail: str  # the JSON text of the detail


class EventDriver(Protocol):
    def publish(self, event: Event) -> str:
        """Returns the provider's event id."""
        ...


def check_bus_name(name: str) -> str:
    if name == "default":
        raise ValueError('The bus name "default" is the account default bus; omit the name to use it')
    if not _BUS_NAME.fullmatch(name):
        raise ValueError(f'Invalid bus name "{name}": use letters, digits, "." "_" and "-"')
    return name


def check_event_type(value: str) -> str:
    if not _TYPE.fullmatch(value):
        raise ValueError(f'Invalid event type "{value}": use letters, digits, spaces and . _ : / -')
    return value


def check_event_source(value: str) -> str:
    if not _TYPE.fullmatch(value):
        raise ValueError(f'Invalid event source "{value}": use letters, digits, spaces and . _ : / -')
    if value.startswith("aws."):
        raise ValueError(f'Event source "{value}" is reserved: "aws." sources come from AWS services')
    return value


class EventBus:
    """An event bus; cloudgear creates it, this publishes to it."""

    def __init__(self, provider: str, *, name: str | None = None, region: str | None = None, driver: EventDriver | None = None) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Event provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        if name is not None:
            check_bus_name(name)
        self.provider = provider
        self.region = region
        self._name = name
        self._driver = driver
        self._lock = threading.Lock()

    @property
    def name(self) -> str:
        return self._name if self._name is not None else "default"

    @staticmethod
    def env_var_for(name: str) -> str:
        return "CLOUDGEAR_EVENTBUS_" + re.sub(r"[^A-Z0-9]", "_", name.upper())

    @property
    def location(self) -> str:
        return os.environ.get(EventBus.env_var_for(self.name)) or self.name

    def publish(self, type: str, detail: Any = None, *, source: str | None = None) -> str:
        """Returns the event id."""
        check_event_type(type)
        source_ = check_event_source(DEFAULT_SOURCE if source is None else source)
        try:
            text = json.dumps(detail, separators=(",", ":"), ensure_ascii=False, allow_nan=False)
        except (TypeError, ValueError) as error:
            raise ValueError(f"The detail of {type} is not JSON: {error}") from error
        try:
            size = len(text.encode("utf-8"))
        except UnicodeEncodeError as error:
            raise ValueError(f"The detail of {type} is not JSON: {error}") from error
        if size > _MAX_DETAIL_BYTES:
            raise ValueError(f"The detail of {type} is over {_MAX_DETAIL_BYTES} bytes; EventBridge accepts events up to 256 KB")
        return self._driver_().publish(Event(self.location, source_, type, text))

    def _driver_(self) -> EventDriver:
        with self._lock:
            if self._driver is None:
                if os.environ.get("CLOUDGEAR_EVENTS_DRIVER") == "memory":
                    from .drivers.memory_events import MemoryEventDriver

                    self._driver = MemoryEventDriver()
                elif self.provider in _factories:
                    self._driver = _factories[self.provider](self.region)
                else:
                    from .drivers.eventbridge import EventBridgeDriver

                    self._driver = EventBridgeDriver(self.region)
            return self._driver
