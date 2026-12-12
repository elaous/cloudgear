from __future__ import annotations

import os
import re

PROVIDERS = ("aws",)
ENGINES = ("valkey", "redis", "memcached")
SIZES = ("micro", "small", "medium")
DEFAULT_ENGINE = "valkey"
DEFAULT_SIZE = "micro"

_NAME = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,38}")


class Cache:
    """Locates a cache that cloudgear created; connect with the client of your choice."""

    def __init__(self, provider: str, name: str, *, engine: str | None = None, size: str | None = None) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Cache provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        if not _NAME.fullmatch(name):
            raise ValueError(f'Invalid cache name "{name}"; start with a letter and use up to 39 letters, digits, "_" or "-"')
        if engine is not None and engine not in ENGINES:
            raise ValueError(f'Unsupported cache engine "{engine}" (supported: {", ".join(ENGINES)})')
        if size is not None and size not in SIZES:
            raise ValueError(f'Unsupported cache size "{size}" (supported: {", ".join(SIZES)})')
        self.provider = provider
        self.name = name
        self.engine = engine or DEFAULT_ENGINE
        self.size = size or DEFAULT_SIZE

    @staticmethod
    def env_var_for(name: str) -> str:
        return "CLOUDGEAR_CACHE_" + re.sub(r"[^A-Z0-9]", "_", name.upper())

    @property
    def location(self) -> str:
        """host:port; cloudgear sets it in functions that use the cache."""
        value = os.environ.get(Cache.env_var_for(self.name))
        if not value:
            raise RuntimeError(f'{Cache.env_var_for(self.name)} is not set; cloudgear sets it in deployed functions that use cache "{self.name}"')
        return value

    def _split(self) -> tuple[str, int]:
        host, sep, port = self.location.rpartition(":")
        if not sep or not (port.isascii() and port.isdigit()) or len(port) > 5 or int(port) > 65535:
            raise ValueError(f'{Cache.env_var_for(self.name)} is "{self.location}"; expected host:port')
        return host, int(port)

    @property
    def host(self) -> str:
        return self._split()[0]

    @property
    def port(self) -> int:
        return self._split()[1]
