from __future__ import annotations

import os
import re
import threading
from dataclasses import dataclass
from typing import Callable, Protocol

PROVIDERS = ("aws",)
SERVICES = ("ssm", "secretsmanager")
DEFAULT_SERVICE = "ssm"
_MAX_DEPTH = 15

_SEGMENT = re.compile(r"[A-Za-z0-9_.-]+")
_DOTS = re.compile(r"\.+")
_ENV_NAME = re.compile(r"[A-Za-z_][A-Za-z0-9_]*")


class SecretDriver(Protocol):
    def get(self, name: str) -> str | None:
        """A missing secret is None, never an error."""
        ...

    def get_many(self, names: list[str]) -> dict[str, str]: ...

    def list(self, prefix: str) -> dict[str, str]:
        """The secrets directly under prefix."""
        ...

    def names(self, prefix: str) -> list[str]: ...

    def put(self, name: str, value: str) -> None: ...


SecretDriverFactory = Callable[[str, "str | None", "str | None"], SecretDriver]

_factories: dict[tuple[str, str], SecretDriverFactory] = {}


def register_secret_driver(provider: str, service: str, factory: SecretDriverFactory) -> None:
    """factory(service, region, kms_key) makes the driver of a provider's service."""
    _factories[(provider, service)] = factory


def _valid_segment(value: str) -> bool:
    return bool(_SEGMENT.fullmatch(value)) and not _DOTS.fullmatch(value)


def parse_secret_path(path: str) -> tuple[str, bool]:
    """Splits "/app/prod" or "/app/prod/*" into its prefix and whether it ends in the wildcard."""
    all_ = path.endswith("/*")
    prefix = (path[:-2] if all_ else path).rstrip("/")
    segments = prefix.split("/")[1:]
    if not prefix.startswith("/") or not segments or len(segments) > _MAX_DEPTH - 1 or not all(_valid_segment(s) for s in segments):
        raise ValueError(f'Invalid secret path "{path}": expected "/segment/segment" using letters, digits, "_", "." and "-"')
    return prefix, all_


def check_secret_name(name: str) -> str:
    if not _valid_segment(name):
        raise ValueError(f'Invalid secret name "{name}": use letters, digits, "_", "." and "-"')
    return name


def check_env_name(name: str) -> str:
    if not _ENV_NAME.fullmatch(name):
        raise ValueError(f'Invalid environment variable name "{name}"')
    return name


@dataclass
class SecretBinding:
    provider: str
    service: str
    region: str | None
    path: str
    name: str
    env: str
    all: bool = False


_hydrated: dict[str, str] = {}


class SecretStore:
    """A secret store: SSM Parameter Store (default) or Secrets Manager on aws."""

    def __init__(
        self,
        provider: str,
        *,
        service: str | None = None,
        region: str | None = None,
        kms_key: str | None = None,
        driver: SecretDriver | None = None,
    ) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Secret provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        service = service or DEFAULT_SERVICE
        if service not in SERVICES:
            raise ValueError(f'No secret driver for "{provider}/{service}"; use one of {", ".join(SERVICES)}')
        self.provider = provider
        self.service = service
        self.region = region
        self.kms_key = kms_key
        self._driver = driver
        self._lock = threading.Lock()

    def path(self, path: str) -> SecretPath:
        prefix, all_ = parse_secret_path(path)
        return SecretPath(self, prefix, all_)

    def driver(self) -> SecretDriver:
        with self._lock:
            if self._driver is None:
                if os.environ.get("CLOUDGEAR_SECRETS_DRIVER") == "memory":
                    from .drivers.memory_secrets import MemorySecretDriver

                    self._driver = MemorySecretDriver()
                elif (self.provider, self.service) in _factories:
                    self._driver = _factories[(self.provider, self.service)](self.service, self.region, self.kms_key)
                elif self.service == "ssm":
                    from .drivers.ssm import SsmSecretDriver

                    self._driver = SsmSecretDriver(self.region, self.kms_key)
                else:
                    from .drivers.secretsmanager import SecretsManagerDriver

                    self._driver = SecretsManagerDriver(self.region, self.kms_key)
            return self._driver


class SecretPath:
    def __init__(self, store: SecretStore, prefix: str, all_: bool) -> None:
        self.store = store
        self.prefix = prefix
        self.all = all_

    def full_name(self, name: str) -> str:
        return f"{self.prefix}/{name}"

    def env(self, names: "list[str] | dict[str, str]") -> list[SecretBinding]:
        """Names the environment variables this path fills: variable name to secret name."""
        pairs = [(n, n) for n in names] if isinstance(names, (list, tuple)) else list(names.items())
        for env, name in pairs:
            check_env_name(env)
            check_secret_name(name)
        return [
            SecretBinding(self.store.provider, self.store.service, self.store.region, self.prefix, name,
                          env, self.all)
            for env, name in pairs
        ]

    def get(self, name: str) -> str:
        """An environment variable of that name first, then the store."""
        check_secret_name(name)
        local = os.environ.get(name)
        if local is not None and _hydrated.get(name, self.full_name(name)) == self.full_name(name):
            return local
        value = self.store.driver().get(self.full_name(name))
        if value is None:
            raise LookupError(f"Secret {self.full_name(name)} was not found; set it with `cloudgear secrets set`")
        return value


def _create_driver(provider: str, service: str, region: str | None) -> SecretDriver:
    return SecretStore(provider, service=service, region=region).driver()


def secrets_loader(bindings: list[SecretBinding], factories: "dict[str, Callable[[str, str | None], SecretDriver]] | None" = None) -> Callable[[], None]:
    """Fills os.environ from the bindings without overwriting; runs once, and a failure is retried."""
    lock = threading.Lock()
    done = False

    def load() -> None:
        nonlocal done
        with lock:
            if not done:
                _hydrate(bindings, factories or {})
                done = True

    return load


def _hydrate(bindings: list[SecretBinding], factories: "dict[str, Callable[[str, str | None], SecretDriver]]") -> None:
    groups: dict[tuple[str, str, str], list[SecretBinding]] = {}
    for binding in bindings:
        groups.setdefault((binding.provider, binding.service, binding.region or ""), []).append(binding)
    missing: list[str] = []
    for group in groups.values():
        first = group[0]
        factory = factories.get(first.service)
        driver = factory(first.service, first.region) if factory else _create_driver(first.provider, first.service, first.region)
        wanted = [b for b in group if not b.all and b.env not in os.environ]
        found = driver.get_many(list(dict.fromkeys(f"{b.path}/{b.name}" for b in wanted))) if wanted else {}
        for binding in wanted:
            full = f"{binding.path}/{binding.name}"
            if full not in found:
                missing.append(full)
            else:
                _hydrated[binding.env] = full
                os.environ[binding.env] = found[full]
        for path in dict.fromkeys(b.path for b in group if b.all):
            for name, value in driver.list(path).items():
                env = name[len(path) + 1 :]
                if _ENV_NAME.fullmatch(env) and env not in os.environ:
                    _hydrated[env] = name
                    os.environ[env] = value
    if missing:
        raise LookupError(f"Secrets not found: {', '.join(missing)}; set them with `cloudgear secrets set`")
