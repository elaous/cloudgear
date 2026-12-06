from __future__ import annotations

from typing import Any

_BATCH = 10


class SsmSecretDriver:
    def __init__(self, region: str | None = None, kms_key: str | None = None, client: Any = None) -> None:
        if client is None:
            import boto3

            client = boto3.client("ssm", **({"region_name": region} if region else {}))
        self._client = client
        self._kms_key = kms_key

    def get(self, name: str) -> str | None:
        try:
            return self._client.get_parameter(Name=name, WithDecryption=True)["Parameter"]["Value"]
        except Exception as error:
            if getattr(error, "response", {}).get("Error", {}).get("Code") == "ParameterNotFound":
                return None
            raise

    def get_many(self, names: list[str]) -> dict[str, str]:
        found: dict[str, str] = {}
        for i in range(0, len(names), _BATCH):
            out = self._client.get_parameters(Names=names[i : i + _BATCH], WithDecryption=True)
            for parameter in out.get("Parameters", []):
                found[parameter["Name"]] = parameter["Value"]
        return found

    def _by_path(self, prefix: str, decrypt: bool) -> dict[str, str]:
        found: dict[str, str] = {}
        token: str | None = None
        while True:
            args: dict[str, Any] = {"Path": prefix, "WithDecryption": decrypt}
            if token:
                args["NextToken"] = token
            out = self._client.get_parameters_by_path(**args)
            for parameter in out.get("Parameters", []):
                found[parameter["Name"]] = parameter["Value"]
            token = out.get("NextToken")
            if not token:
                return found

    def list(self, prefix: str) -> dict[str, str]:
        return self._by_path(prefix, True)

    def names(self, prefix: str) -> list[str]:
        return sorted(self._by_path(prefix, False))

    def put(self, name: str, value: str) -> None:
        args: dict[str, Any] = {"Name": name, "Value": value, "Type": "SecureString", "Overwrite": True}
        if self._kms_key:
            args["KeyId"] = self._kms_key
        self._client.put_parameter(**args)
