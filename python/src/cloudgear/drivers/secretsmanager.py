from __future__ import annotations

from typing import Any


def _code(error: Exception) -> str | None:
    return getattr(error, "response", {}).get("Error", {}).get("Code")


class SecretsManagerDriver:
    def __init__(self, region: str | None = None, kms_key: str | None = None, client: Any = None) -> None:
        if client is None:
            import boto3

            client = boto3.client("secretsmanager", **({"region_name": region} if region else {}))
        self._client = client
        self._kms_key = kms_key

    def get(self, name: str) -> str | None:
        try:
            return self._client.get_secret_value(SecretId=name).get("SecretString")
        except Exception as error:
            if _code(error) == "ResourceNotFoundException":
                return None
            raise

    def get_many(self, names: list[str]) -> dict[str, str]:
        found: dict[str, str] = {}
        for name in names:
            value = self.get(name)
            if value is not None:
                found[name] = value
        return found

    def names(self, prefix: str) -> list[str]:
        found: list[str] = []
        token: str | None = None
        while True:
            args: dict[str, Any] = {"Filters": [{"Key": "name", "Values": [prefix + "/"]}]}
            if token:
                args["NextToken"] = token
            out = self._client.list_secrets(**args)
            for secret in out.get("SecretList", []):
                name = secret["Name"]
                if name.startswith(prefix + "/") and "/" not in name[len(prefix) + 1 :]:
                    found.append(name)
            token = out.get("NextToken")
            if not token:
                return sorted(found)

    def list(self, prefix: str) -> dict[str, str]:
        return self.get_many(self.names(prefix))

    def put(self, name: str, value: str) -> None:
        try:
            self._client.put_secret_value(SecretId=name, SecretString=value)
        except Exception as error:
            if _code(error) != "ResourceNotFoundException":
                raise
            args: dict[str, Any] = {"Name": name, "SecretString": value}
            if self._kms_key:
                args["KmsKeyId"] = self._kms_key
            self._client.create_secret(**args)
