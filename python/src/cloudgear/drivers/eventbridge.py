from __future__ import annotations

from typing import Any

from ..events import Event


class EventBridgeDriver:
    def __init__(self, region: str | None = None, client: Any = None) -> None:
        if client is None:
            import boto3

            client = boto3.client("events", **({"region_name": region} if region else {}))
        self._client = client

    def publish(self, event: Event) -> str:
        out = self._client.put_events(Entries=[{"EventBusName": event.bus, "Source": event.source, "DetailType": event.type, "Detail": event.detail}])
        entry = (out.get("Entries") or [{}])[0]
        if out.get("FailedEntryCount") or not entry.get("EventId"):
            raise RuntimeError(f"EventBridge rejected the event {event.type}: {entry.get('ErrorMessage') or 'no event id returned'}")
        return entry["EventId"]
