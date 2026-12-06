from __future__ import annotations

from typing import Any


class GcsBlobDriver:
    def __init__(self, bucket: str, client: Any = None) -> None:
        if client is None:
            from google.cloud import storage

            client = storage.Client()
        self.client = client
        self._bucket = client.bucket(bucket)

    def get(self, key: str) -> bytes | None:
        blob = self._bucket.blob(key)
        if not blob.exists():
            return None
        return blob.download_as_bytes()

    def put(self, key: str, data: bytes, content_type: str | None) -> None:
        self._bucket.blob(key).upload_from_string(data, content_type=content_type or "application/octet-stream")

    def delete(self, key: str) -> None:
        blob = self._bucket.blob(key)
        if blob.exists():
            blob.delete()

    def list(self, prefix: str) -> list[str]:
        return [blob.name for blob in self.client.list_blobs(self._bucket, prefix=prefix)]

    def exists(self, key: str) -> bool:
        return self._bucket.blob(key).exists()
