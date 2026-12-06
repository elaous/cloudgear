from __future__ import annotations

import re

from ._js import is_whole, number
from .network import Network

PROVIDERS = ("aws",)
INSTANCE_SIZES = ("micro", "small", "medium")
MAX_USER_DATA_BYTES = 16384

_NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9 ._-]{0,127}", re.ASCII)
_AMI = re.compile(r"ami-[0-9a-f]{8,17}", re.ASCII)
_KEY_NAME = re.compile(r"[\x20-\x7E]{1,255}", re.ASCII)
_PROFILE = re.compile(r"[\w+=,.@-]{1,128}", re.ASCII)


class Instance:
    """A virtual machine that `cloudgear apply` creates or adopts. Constructing does nothing."""

    def __init__(
        self,
        provider: str,
        name: str,
        *,
        size: str | None = None,
        image: str | None = None,
        disk_gb: int | None = None,
        key_name: str | None = None,
        profile: str | None = None,
        user_data: str | None = None,
        network: Network | None = None,
        allow_destroy: bool | None = None,
    ) -> None:
        if provider not in PROVIDERS:
            raise ValueError(f'Instance provider "{provider}" is not supported yet (supported: {", ".join(PROVIDERS)})')
        if not _NAME.fullmatch(name):
            raise ValueError(f'Invalid instance name "{name}"; use 1-128 letters, digits, spaces, ".", "_" or "-"')
        if size is not None and size not in INSTANCE_SIZES:
            raise ValueError(f'Unsupported instance size "{size}" (supported: {", ".join(INSTANCE_SIZES)})')
        if image is not None and not _AMI.fullmatch(image):
            raise ValueError(f'Invalid image "{image}"; expected an AMI id such as "ami-0123456789abcdef0"')
        if disk_gb is not None and (not is_whole(disk_gb) or disk_gb < 1 or disk_gb > 16384):
            raise ValueError(f"diskGb must be a whole number from 1 to 16384; got {number(disk_gb)}")
        if key_name is not None and not _KEY_NAME.fullmatch(key_name):
            raise ValueError(f'Invalid keyName "{key_name}"')
        if profile is not None and not _PROFILE.fullmatch(profile):
            raise ValueError(f'Invalid profile "{profile}"')
        if user_data is not None and len(user_data.encode("utf-8", "surrogatepass")) > MAX_USER_DATA_BYTES:
            raise ValueError(f"userData is over {MAX_USER_DATA_BYTES} bytes")
        self.provider = provider
        self.name = name
        self.size = size
        self.image = image
        self.disk_gb = disk_gb
        self.key_name = key_name
        self.profile = profile
        self.user_data = user_data
        self.network = network
        self.allow_destroy = allow_destroy
