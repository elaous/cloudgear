from __future__ import annotations

from typing import Any


def _is_not_found(error: Exception) -> bool:
    return getattr(error, "code", None) == 404


class GcsBlobDriver:
    def __init__(self, bucket: str, client: Any = None) -> None:
        if client is None:
            from google.cloud import storage

            client = storage.Client()
        self.client = client
        self._bucket = client.bucket(bucket)

    def get(self, key: str) -> bytes | None:
        try:
            return self._bucket.blob(key).download_as_bytes()
        except Exception as error:
            if _is_not_found(error):
                return None
            raise

    def put(self, key: str, data: bytes, content_type: str | None) -> None:
        self._bucket.blob(key).upload_from_string(data, content_type=content_type or "application/octet-stream")

    def delete(self, key: str) -> None:
        try:
            self._bucket.blob(key).delete()
        except Exception as error:
            if not _is_not_found(error):
                raise

    def list(self, prefix: str) -> list[str]:
        return [blob.name for blob in self.client.list_blobs(self._bucket, prefix=prefix)]

    def exists(self, key: str) -> bool:
        return self._bucket.blob(key).exists()
