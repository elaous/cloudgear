"""Deployed function URLs, written by `cloudgear apply`."""

from __future__ import annotations

import json
import os
from dataclasses import dataclass, field
from pathlib import Path

DEFAULT_ENDPOINTS_FILE = ".cloudgear/endpoints.json"
_PROJECT_MARKERS = ("package.json", "go.mod", "pyproject.toml")


@dataclass
class Api:
    domain: str
    url: str = ""
    via: str = ""


@dataclass
class Endpoints:
    routes: dict[str, str]
    auth: str = ""
    api: Api | None = None


def load_endpoints(provider: str, file: str | None = None) -> Endpoints | None:
    """Read CLOUDGEAR_ENDPOINTS, then `file`, CLOUDGEAR_ENDPOINTS_FILE or the nearest endpoints file."""
    raw = os.environ.get("CLOUDGEAR_ENDPOINTS")
    if raw:
        routes = json.loads(raw)
        if not isinstance(routes, dict):
            raise ValueError("CLOUDGEAR_ENDPOINTS must be a JSON object of routes")
        return Endpoints({str(k): str(v) for k, v in routes.items()}) if routes else None
    resolved = file or os.environ.get("CLOUDGEAR_ENDPOINTS_FILE") or _find_up(Path.cwd(), DEFAULT_ENDPOINTS_FILE)
    if not resolved or not Path(resolved).is_file():
        return None
    parsed = json.loads(Path(resolved).read_text(encoding="utf-8"))
    if not isinstance(parsed, dict):
        raise ValueError(f"{resolved} must contain a JSON object")
    if parsed.get("provider") != provider:
        raise ValueError(f'{resolved} was deployed for provider "{parsed.get("provider")}", router uses "{provider}"')
    routes = parsed.get("routes") or {}
    if not isinstance(routes, dict):
        raise ValueError(f"{resolved}: routes must be an object")
    if not routes:
        return None
    api = parsed.get("api")
    domain = api.get("domain") if isinstance(api, dict) else None
    endpoints = Endpoints({str(k): str(v) for k, v in routes.items()}, parsed.get("auth") or "")
    if isinstance(domain, str) and domain:
        url = api.get("url")
        endpoints.api = Api(domain, url if isinstance(url, str) else "", "cloudfront" if api.get("via") == "cloudfront" else "")
    return endpoints


def _find_up(directory: Path, relative: str) -> str | None:
    """Stops at the nearest project root; parent endpoints are not used."""
    current = directory.resolve()
    while True:
        candidate = current / relative
        if candidate.exists():
            return str(candidate)
        if any((current / marker).exists() for marker in _PROJECT_MARKERS) or current.parent == current:
            return None
        current = current.parent
