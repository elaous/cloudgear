from __future__ import annotations

import re

from ._js import is_whole, number

PROVIDERS = ("aws",)
MODES = ("provisioned", "on-demand")
DEFAULT_SHARDS = 1
DEFAULT_RETENTION_HOURS = 24

_STREAM_NAME = re.compile(r"[A-Za-z0-9_.-]{1,128}", re.ASCII)


def assert_stream_name(name: str) -> None:
    if not _STREAM_NAME.fullmatch(name):
        raise ValueError(f'Invalid stream name "{name}"; use 1-128 letters, digits, ".", "_" or "-"')


class Stream:
    """A data stream that `cloudgear apply` creates or adopts. Constructing does nothing."""

    def __init__(
        self,
        provider: str,
        name: str,
        *,
        mode: str | None = None,
        shards: int | None = None,
        retention_hours: int | None = None,
        allow_destroy: bool | None = None,
    ) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Stream provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        assert_stream_name(name)
        if mode is not None and mode not in MODES:
            raise ValueError(f'Unsupported stream mode "{mode}" (supported: {", ".join(MODES)})')
        if shards is not None:
            if not is_whole(shards) or shards < 1 or shards > 10000:
                raise ValueError(f"shards must be a whole number from 1 to 10000; got {number(shards)}")
            if mode == "on-demand":
                raise ValueError("shards only applies to provisioned mode")
        if retention_hours is not None and (not is_whole(retention_hours) or retention_hours < 24 or retention_hours > 8760):
            raise ValueError(f"retentionHours must be a whole number from 24 to 8760; got {number(retention_hours)}")
        self.provider = provider
        self.name = name
        self.mode = mode
        self.shards = shards
        self.retention_hours = retention_hours
        self.allow_destroy = allow_destroy
