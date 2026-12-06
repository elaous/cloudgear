from __future__ import annotations

from typing import Any


def _code(error: Exception) -> str | None:
    return getattr(error, "response", {}).get("Error", {}).get("Code")


def _with_access_hint(error: Exception) -> Exception:
    if _code(error) != "AccessDenied":
        return error
    hint = RuntimeError(f"{error} (AccessDenied; S3 also returns this for a missing key when the caller cannot list the whole bucket, as with a prefix-scoped store)")
    hint.__cause__ = error
    return hint


class S3BlobDriver:
    def __init__(self, bucket: str, region: str | None = None, client: Any = None) -> None:
        if client is None:
            import boto3

            client = boto3.client("s3", **({"region_name": region} if region else {}))
        self.client = client
        self._bucket = bucket

    def get(self, key: str) -> bytes | None:
        try:
            return self.client.get_object(Bucket=self._bucket, Key=key)["Body"].read()
        except Exception as error:
            if _code(error) in ("NoSuchKey", "NotFound"):
                return None
            raise _with_access_hint(error) from error

    def put(self, key: str, data: bytes, content_type: str | None) -> None:
        args: dict[str, Any] = {"Bucket": self._bucket, "Key": key, "Body": data}
        if content_type:
            args["ContentType"] = content_type
        self.client.put_object(**args)

    def delete(self, key: str) -> None:
        self.client.delete_object(Bucket=self._bucket, Key=key)

    def list(self, prefix: str) -> list[str]:
        keys: list[str] = []
        token: str | None = None
        while True:
            args: dict[str, Any] = {"Bucket": self._bucket, "Prefix": prefix}
            if token:
                args["ContinuationToken"] = token
            out = self.client.list_objects_v2(**args)
            keys.extend(o["Key"] for o in out.get("Contents", []) if o.get("Key"))
            token = out.get("NextContinuationToken")
            if not token:
                return keys

    def exists(self, key: str) -> bool:
        try:
            self.client.head_object(Bucket=self._bucket, Key=key)
            return True
        except Exception as error:
            if _code(error) in ("404", "NoSuchKey", "NotFound"):
                return False
            raise _with_access_hint(error) from error
