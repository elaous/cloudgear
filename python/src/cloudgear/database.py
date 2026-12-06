from __future__ import annotations

import re

from ._js import number
from .network import Network

DATABASE_PROVIDERS = ("neon", "aws")
DATABASE_SIZES = ("micro", "small", "medium")
POSTGRES_VERSIONS = (14, 15, 16, 17)

_RDS_NAME = re.compile(r"[a-z][a-z0-9]*(-[a-z0-9]+)*", re.ASCII)
_PROJECT_NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9 ._-]{0,62}[A-Za-z0-9]|[A-Za-z0-9]", re.ASCII)
_REGION_ID = re.compile(r"(aws|azure)-[a-z0-9]+(-[a-z0-9]+)+", re.ASCII)


def assert_database_name(name: str) -> None:
    if not _PROJECT_NAME.fullmatch(name):
        raise ValueError(f'Invalid database name "{name}"; use 1-64 letters, digits, spaces, ".", "_" or "-"')


def assert_region_id(region: str) -> None:
    if not _REGION_ID.fullmatch(region):
        raise ValueError(f'Invalid Neon region "{region}"; expected an id such as "aws-us-east-1"')


class Database:
    """A PostgreSQL database that `cloudgear apply` creates or adopts. Constructing does nothing."""

    def __init__(
        self,
        provider: str,
        name: str,
        *,
        region: str | None = None,
        postgres: int | None = None,
        size: str | None = None,
        network: Network | None = None,
        allow_destroy: bool | None = None,
    ) -> None:
        if provider not in DATABASE_PROVIDERS:
            raise ValueError(f'Database provider "{provider}" is not supported yet (supported: {", ".join(DATABASE_PROVIDERS)})')
        if provider == "aws":
            if not 1 <= len(name) <= 40 or not _RDS_NAME.fullmatch(name):
                raise ValueError(f'Invalid database name "{name}"; start with a lower case letter and use up to 40 lower case letters, digits or single "-"')
            if region is not None:
                raise ValueError("The region option is for neon databases; an aws database uses the router's region")
        else:
            assert_database_name(name)
            if size is not None or network is not None:
                raise ValueError(f'The size and network options are for aws databases, not "{provider}"')
        if region is not None:
            assert_region_id(region)
        if size is not None and size not in DATABASE_SIZES:
            raise ValueError(f'Unsupported database size "{size}" (supported: {", ".join(DATABASE_SIZES)})')
        if postgres is not None and (isinstance(postgres, bool) or postgres not in POSTGRES_VERSIONS):
            versions = ", ".join(map(str, POSTGRES_VERSIONS))
            raise ValueError(f"Unsupported Postgres version {number(postgres)} (supported: {versions})")
        self.provider = provider
        self.name = name
        self.region = region
        self.postgres = postgres
        self.size = size
        self.network = network
        self.allow_destroy = allow_destroy
