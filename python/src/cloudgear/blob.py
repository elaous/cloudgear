from __future__ import annotations

import json
import os
import re
import threading
from typing import Any, Callable, Protocol, Union

from . import _blob_checks

PROVIDERS = ("aws", "gcp", "azure")
URI_SCHEMES = {"aws": "s3", "gcp": "gs", "azure": "az"}

BlobData = Union[str, bytes, bytearray, memoryview, dict, list, int, float, bool, None]


_factories: "dict[str, Callable[[str, str | None], BlobDriver]]" = {}


def register_blob_driver(provider: str, factory: "Callable[[str, str | None], BlobDriver]") -> None:
    """factory(location, region) makes the driver of a provider."""
    _factories[provider] = factory


class BlobDriver(Protocol):
    def get(self, key: str) -> bytes | None: ...

    def put(self, key: str, data: bytes, content_type: str | None) -> None: ...

    def delete(self, key: str) -> None: ...

    def list(self, prefix: str) -> list[str]: ...

    def exists(self, key: str) -> bool: ...


def check_s3_bucket_name(name: str) -> None:
    _blob_checks.s3_bucket_name(name)


def parse_blob_uri(provider: str, uri: str) -> str:
    return _blob_checks.parse_blob_uri(provider, uri)


def normalize_blob_path(path: str) -> str:
    """Gives a path a trailing slash; the bucket root is an empty string."""
    return _blob_checks.normalize_blob_path(path)


def _encode_component(value: str) -> str:
    out = []
    for byte in value.encode("utf-8", "replace"):
        char = chr(byte)
        out.append(char if (char.isascii() and char.isalnum()) or char in "-_.!~*'()" else f"%{byte:02X}")
    return "".join(out)


class BlobStore:
    """A bucket, or a path in one; cloudgear creates the bucket, this reads and writes it."""

    def __init__(self, provider: str, uri: str, *, path: str = "", region: str | None = None, driver: BlobDriver | None = None) -> None:
        self.provider = provider
        self.name = parse_blob_uri(provider, uri)
        self.path = normalize_blob_path(path)
        self.region = region
        self._driver = driver
        self._lock = threading.Lock()

    @staticmethod
    def env_var_for(name: str) -> str:
        return "CLOUDGEAR_BLOB_" + re.sub(r"[^A-Z0-9]", "_", name.upper())

    @property
    def location(self) -> str:
        return os.environ.get(BlobStore.env_var_for(self.name)) or self.name

    def url(self, key: str = "") -> str:
        return f"https://{self.location}/{self.path}" + "/".join(_encode_component(part) for part in key.split("/"))

    def get(self, key: str) -> bytes | None:
        return self._driver_().get(self.path + key)

    def get_text(self, key: str) -> str | None:
        data = self.get(key)
        return None if data is None else data.decode("utf-8-sig", "replace")

    def get_json(self, key: str) -> Any:
        text = self.get_text(key)
        return None if text is None else json.loads(text)

    def exists(self, key: str) -> bool:
        return self._driver_().exists(self.path + key)

    def put(self, key: str, data: BlobData, *, content_type: str | None = None) -> None:
        driver = self._driver_()
        if isinstance(data, str):
            driver.put(self.path + key, data.encode("utf-8"), content_type or "text/plain")
        elif isinstance(data, (bytes, bytearray, memoryview)):
            driver.put(self.path + key, bytes(data), content_type)
        else:
            text = json.dumps(data, separators=(",", ":"), ensure_ascii=False, allow_nan=False)
            driver.put(self.path + key, text.encode("utf-8"), content_type or "application/json")

    def delete(self, key: str) -> None:
        self._driver_().delete(self.path + key)

    def list(self, prefix: str = "") -> list[str]:
        return [key[len(self.path) :] for key in self._driver_().list(self.path + prefix)]

    def client(self) -> Any:
        """The provider's own client, such as a boto3 S3 client. Calls through it are not analyzed."""
        client = getattr(self._driver_(), "client", None)
        if client is None:
            raise RuntimeError(f"The {self.provider} blob driver in use has no client (the in-memory driver, used when CLOUDGEAR_BLOB_DRIVER=memory, never has one)")
        return client

    def _driver_(self) -> BlobDriver:
        with self._lock:
            if self._driver is None:
                if os.environ.get("CLOUDGEAR_BLOB_DRIVER") == "memory":
                    from .drivers.memory_blob import MemoryBlobDriver

                    self._driver = MemoryBlobDriver(self.location)
                elif self.provider in _factories:
                    self._driver = _factories[self.provider](self.location, self.region)
                elif self.provider == "aws":
                    from .drivers.s3 import S3BlobDriver

                    self._driver = S3BlobDriver(self.location, self.region)
                elif self.provider == "gcp":
                    from .drivers.gcs import GcsBlobDriver

                    self._driver = GcsBlobDriver(self.location)
                else:
                    raise ValueError(f'No blob driver for provider "{self.provider}"; register one with register_blob_driver()')
            return self._driver
