from __future__ import annotations

import re

from ._js import is_whole, number

PROVIDERS = ("aws",)
DEFAULT_KEEP_UNTAGGED_DAYS = 14

_REPOSITORY = re.compile(r"(?:[a-z0-9]+(?:[._-][a-z0-9]+)*/)*[a-z0-9]+(?:[._-][a-z0-9]+)*", re.ASCII)


def assert_repository_name(name: str) -> None:
    if len(name) < 2 or len(name) > 256 or not _REPOSITORY.fullmatch(name):
        raise ValueError(f'Invalid repository name "{name}"; use 2-256 lowercase letters, digits, ".", "_", "-" and "/" between words')


class Registry:
    """A container image repository that `cloudgear apply` creates or adopts. Constructing does nothing."""

    def __init__(
        self,
        provider: str,
        name: str,
        *,
        scan_on_push: bool | None = None,
        immutable_tags: bool | None = None,
        keep_untagged_days: int | bool | None = None,
        allow_destroy: bool | None = None,
    ) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Registry provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        assert_repository_name(name)
        days = keep_untagged_days
        if days is not None and days is not False and (not is_whole(days) or days < 1 or days > 365):
            raise ValueError(f"keepUntaggedDays must be a whole number from 1 to 365, or false; got {number(days)}")
        self.provider = provider
        self.name = name
        self.scan_on_push = scan_on_push
        self.immutable_tags = immutable_tags
        self.keep_untagged_days = keep_untagged_days
        self.allow_destroy = allow_destroy
