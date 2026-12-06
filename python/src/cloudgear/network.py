from __future__ import annotations

import re
from typing import Sequence

PROVIDERS = ("aws",)

# Lambda accepts up to 16 subnets and 5 security groups.
MAX_SUBNETS = 16
MAX_SECURITY_GROUPS = 5

_VPC = re.compile(r"vpc-[0-9a-f]{8,17}", re.ASCII)
_SUBNET = re.compile(r"subnet-[0-9a-f]{8,17}", re.ASCII)
_SECURITY_GROUP = re.compile(r"sg-[0-9a-f]{8,17}", re.ASCII)


def _assert_ids(label: str, singular: str, ids: Sequence[str] | None, pattern: re.Pattern[str], limit: int) -> None:
    if ids is None:
        return
    if not ids:
        raise ValueError(f"{label} must not be empty; omit it to use the default")
    if len(ids) > limit:
        raise ValueError(f"{label} accepts at most {limit} ids; got {len(ids)}")
    for id_ in ids:
        if not pattern.fullmatch(id_):
            raise ValueError(f'Invalid {singular} id "{id_}"')
    if len(set(ids)) != len(ids):
        raise ValueError(f"{label} lists an id twice")


class Network:
    """An existing network, never created or changed by cloudgear. Constructing does nothing."""

    def __init__(
        self,
        provider: str,
        *,
        vpc: str | None = None,
        subnets: Sequence[str] | None = None,
        security_groups: Sequence[str] | None = None,
    ) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Network provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        if vpc is not None and not _VPC.fullmatch(vpc):
            raise ValueError(f'Invalid VPC id "{vpc}"; expected an id such as "vpc-0123456789abcdef0"')
        if vpc is None and (subnets is not None or security_groups is not None):
            raise ValueError("subnets and securityGroups need a vpc; omit all three to use the default VPC")
        _assert_ids("subnets", "subnet", subnets, _SUBNET, MAX_SUBNETS)
        _assert_ids("securityGroups", "securityGroup", security_groups, _SECURITY_GROUP, MAX_SECURITY_GROUPS)
        self.provider = provider
        self.vpc = vpc
        self.subnets = None if subnets is None else list(subnets)
        self.security_groups = None if security_groups is None else list(security_groups)
