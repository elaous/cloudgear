from __future__ import annotations

import hashlib
import json
import os
import re
import threading
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Callable, Protocol
from urllib.parse import urlencode, quote, urlsplit

from .dns import DNS, is_wildcard_domain, normalize_hostname, wildcard_covers
from .fetch import FetchResponse, _send

SUPPORTED = ("aws", "gcp")
ACM_REGION = "us-east-1"
PRICE_CLASSES = ("PriceClass_100", "PriceClass_200", "PriceClass_All")
METHOD_ROUTINGS = ("function",)


@dataclass
class CertInfo:
    state: str
    id: str | None = None


@dataclass
class CdnInfo:
    state: str
    id: str | None = None
    url: str | None = None


class CertDriver(Protocol):
    def describe(self, domain: str) -> CertInfo: ...


class CdnDriver(Protocol):
    def describe(self, domain: str) -> CdnInfo: ...


_memory_lock = threading.Lock()
_memory_certs: dict[str, CertInfo] = {}
_memory_sites: dict[str, CdnInfo] = {}


class MemoryCertDriver:
    def describe(self, domain: str) -> CertInfo:
        with _memory_lock:
            return _memory_certs.get(domain, CertInfo("none"))

    def set(self, domain: str, info: CertInfo) -> None:
        with _memory_lock:
            _memory_certs[domain] = info


class MemoryCdnDriver:
    def describe(self, domain: str) -> CdnInfo:
        with _memory_lock:
            return _memory_sites.get(domain, CdnInfo("none"))

    def set(self, domain: str, info: CdnInfo) -> None:
        with _memory_lock:
            _memory_sites[domain] = info


def reset_memory() -> None:
    with _memory_lock:
        _memory_certs.clear()
        _memory_sites.clear()


_ACM_STATES = {
    "ISSUED": "issued",
    "PENDING_VALIDATION": "pending",
    "FAILED": "failed",
    "VALIDATION_TIMED_OUT": "failed",
    "REVOKED": "failed",
    "INACTIVE": "failed",
    "EXPIRED": "failed",
}
_ALL_STATUSES = ["PENDING_VALIDATION", "ISSUED", "INACTIVE", "EXPIRED", "VALIDATION_TIMED_OUT", "REVOKED", "FAILED"]
_RANK = {"none": 0, "failed": 1, "pending": 2, "issued": 3}


def _boto(service: str, region: str) -> Any:
    try:
        import boto3
    except ImportError:
        raise ImportError("The aws CDN provider needs boto3: pip install cloudgear[aws]") from None
    return boto3.client(service, region_name=region)


class AcmCertDriver:
    def __init__(self, region: str | None = None, client: Any = None) -> None:
        self._region = region or ACM_REGION
        self._client = client

    def describe(self, domain: str) -> CertInfo:
        client = self._client or _boto("acm", self._region)
        self._client = client
        best: tuple[str, float, str] | None = None
        token: str | None = None
        while True:
            args: dict[str, Any] = {"CertificateStatuses": _ALL_STATUSES}
            if token:
                args["NextToken"] = token
            page = client.list_certificates(**args)
            for summary in page.get("CertificateSummaryList", []):
                if summary.get("DomainName") != domain or not summary.get("CertificateArn"):
                    continue
                created = summary["CreatedAt"].timestamp() * 1000 if summary.get("CreatedAt") else 0
                candidate = (summary["CertificateArn"], created, _ACM_STATES.get(summary.get("Status", ""), "pending"))
                if best is None or _RANK[candidate[2]] > _RANK[best[2]] or (_RANK[candidate[2]] == _RANK[best[2]] and candidate[1] > best[1]):
                    best = candidate
            token = page.get("NextToken")
            if not token:
                break
        return CertInfo(best[2], best[0]) if best else CertInfo("none")


class CloudFrontCdnDriver:
    def __init__(self, client: Any = None) -> None:
        self._client = client

    def describe(self, domain: str) -> CdnInfo:
        client = self._client or _boto("cloudfront", "us-east-1")
        self._client = client
        marker: str | None = None
        while True:
            page = client.list_distributions(**({"Marker": marker} if marker else {}))
            listing = page.get("DistributionList") or {}
            for item in listing.get("Items") or []:
                if domain in (item.get("Aliases") or {}).get("Items", []):
                    state = "deployed" if item.get("Status") == "Deployed" else "deploying"
                    return CdnInfo(state, item.get("Id"), f"https://{item['DomainName']}")
            marker = listing.get("NextMarker") if listing.get("IsTruncated") else None
            if not marker:
                return CdnInfo("none")


def edge_id(domain: str, suffix: str = "", limit: int = 63) -> str:
    readable = re.sub(r"[^a-z0-9]+", "-", ("cg-" + re.sub(r"^\*\.", "wildcard-", domain)).lower()).rstrip("-")
    digest = hashlib.sha256(domain.lower().encode()).hexdigest()[:8]
    room = max(0, limit - len(suffix) - len(digest) - 1)
    return f"{readable[:room].rstrip('-')}-{digest}{suffix}"


class _GoogleRequester:
    def __init__(self) -> None:
        self._session: Any = None
        self._project: str | None = None
        self._lock = threading.Lock()

    def _open(self) -> Any:
        with self._lock:
            if self._session is None:
                try:
                    import google.auth
                    from google.auth.transport.requests import AuthorizedSession
                except ImportError:
                    raise ImportError("The gcp CDN provider needs google-auth: pip install cloudgear[gcp]") from None

                credentials, project = google.auth.default(scopes=["https://www.googleapis.com/auth/cloud-platform"])
                self._session, self._project = AuthorizedSession(credentials), project
            return self._session

    def project(self) -> str:
        found = os.environ.get("GOOGLE_CLOUD_PROJECT")
        if found:
            return found
        self._open()
        if not self._project:
            raise RuntimeError("No Google Cloud project: set GOOGLE_CLOUD_PROJECT")
        return self._project

    def get(self, url: str) -> Any | None:
        response = self._open().get(url, timeout=30)
        if response.status_code == 404:
            return None
        if response.status_code >= 400:
            raise RuntimeError(f"GET {url} failed: {response.status_code} {response.text[:300]}")
        try:
            return response.json()
        except ValueError:
            raise RuntimeError(f"GET {url} returned a body that is not JSON") from None


class GcpCdnDriver:
    def __init__(self, auth: Any = None) -> None:
        self._auth = auth or _GoogleRequester()

    def describe(self, domain: str) -> CdnInfo:
        project = self._auth.project()
        rule = self._auth.get(
            f"https://compute.googleapis.com/compute/v1/projects/{project}/global/forwardingRules/{edge_id(domain, '-https-rule')}"
        )
        return CdnInfo("deployed", rule.get("name"), f"https://{domain}") if rule is not None else CdnInfo("none")


_GCP_STATES = {"ACTIVE": "issued", "PROVISIONING": "pending", "FAILED": "failed"}


class GcpCertDriver:
    def __init__(self, auth: Any = None) -> None:
        self._auth = auth or _GoogleRequester()

    def describe(self, domain: str) -> CertInfo:
        project = self._auth.project()
        found = self._auth.get(
            f"https://certificatemanager.googleapis.com/v1/projects/{project}/locations/global/certificates/{edge_id(domain)}"
        )
        if found is None:
            return CertInfo("none")
        return CertInfo(_GCP_STATES.get((found.get("managed") or {}).get("state", ""), "pending"), found.get("name"))


_cert_factories: dict[str, Callable[[str | None], CertDriver]] = {
    "aws": lambda region: AcmCertDriver(region),
    "gcp": lambda region: GcpCertDriver(),
}
_cdn_factories: dict[str, Callable[[], CdnDriver]] = {
    "aws": lambda: CloudFrontCdnDriver(),
    "gcp": lambda: GcpCdnDriver(),
}


def register_cert_driver(provider: str, factory: Callable[[str | None], CertDriver]) -> None:
    _cert_factories[provider] = factory


def register_cdn_driver(provider: str, factory: Callable[[], CdnDriver]) -> None:
    _cdn_factories[provider] = factory


def create_cert_driver(provider: str, region: str | None = None) -> CertDriver:
    if os.environ.get("CLOUDGEAR_CERT_DRIVER") == "memory":
        return MemoryCertDriver()
    factory = _cert_factories.get(provider)
    if factory is None:
        raise ValueError(f'No certificate driver for provider "{provider}"; register one with register_cert_driver()')
    return factory(region)


def create_cdn_driver(provider: str) -> CdnDriver:
    if os.environ.get("CLOUDGEAR_CDN_DRIVER") == "memory":
        return MemoryCdnDriver()
    factory = _cdn_factories.get(provider)
    if factory is None:
        raise ValueError(f'No CDN driver for provider "{provider}"; register one with register_cdn_driver()')
    return factory()


def _assert_supported(kind: str, provider: str) -> None:
    if provider not in SUPPORTED:
        raise ValueError(f'{kind} provider "{provider}" is not supported yet (supported: {", ".join(SUPPORTED)})')


class Cert:
    """Does nothing until `status()` is called."""

    def __init__(self, provider: str, dns: DNS, *, region: str | None = None, driver: CertDriver | None = None) -> None:
        _assert_supported("Certificate", provider)
        self.provider = provider
        self.dns = dns
        self.region = region
        self._driver = driver
        self._lock = threading.Lock()

    @property
    def domain(self) -> str:
        return self.dns.domain

    def status(self) -> CertInfo:
        with self._lock:
            if self._driver is None:
                self._driver = create_cert_driver(self.provider, self.region)
            driver = self._driver
        return driver.describe(self.domain)


class Resolver:
    """Builds the path and query that `CDN.fetch` takes for a router CDN."""

    def __init__(self, name: str) -> None:
        self.name = name

    def url_for(self, path: str, query: dict[str, Any] | str | None = None) -> str:
        target = _object_path(path)
        if query is None or query == {} or query == "":
            return target
        encoded = query if isinstance(query, str) else urlencode({k: str(v) for k, v in query.items()})
        return f"{target}{'&' if '?' in target else '?'}{encoded}"


class CDN:
    """Does nothing at runtime; reports what `cloudgear apply` deployed."""

    def __init__(self, provider: str, cert: Cert, *, bucket: Any = None, router: Any = None, domain: str | None = None,
                 web_acl: Any = None, price_class: str | None = None, resolver: str | None = None,
                 driver: CdnDriver | None = None) -> None:
        _assert_supported("CDN", provider)
        if cert.provider != provider:
            raise ValueError(f'The CDN uses provider "{provider}" but its certificate uses "{cert.provider}"')
        if (bucket is None) == (router is None):
            raise ValueError("A CDN serves either a bucket or a router: give exactly one of `bucket` and `router`")
        if bucket is not None and bucket.provider != provider:
            raise ValueError(f'The CDN uses provider "{provider}" but its bucket uses "{bucket.provider}"')
        if router is not None and router.provider != provider:
            raise ValueError(f'The CDN uses provider "{provider}" but its router uses "{router.provider}"')
        if provider == "gcp":
            if router is not None:
                raise ValueError("A gcp CDN serves a bucket only: a router origin is not supported")
            only = [name for name, value in (("price_class", price_class), ("web_acl", web_acl), ("resolver", resolver)) if value is not None]
            if only:
                raise ValueError(f"{', '.join(only)} only apply to a CloudFront CDN")
        if resolver is not None and router is None:
            raise ValueError("resolver only applies to a CDN that serves a router")
        if resolver is not None and resolver not in ("path", "pnm"):
            raise ValueError(f'resolver must be "path" or "pnm", got "{resolver}"')
        if is_wildcard_domain(cert.domain):
            if not domain:
                raise ValueError(f'The Cert is for "{cert.domain}", so the CDN needs the hostname it serves: domain="files{cert.domain[1:]}"')
            host = normalize_hostname(domain)
            if not wildcard_covers(cert.domain, host):
                raise ValueError(f'"{host}" is not covered by "{cert.domain}": a wildcard covers exactly one label')
        elif domain is not None and normalize_hostname(domain) != cert.domain:
            raise ValueError(f'The CDN\'s domain "{domain}" is not the Cert\'s "{cert.domain}"; use a wildcard Cert to serve other hostnames')
        self.provider = provider
        self.cert = cert
        self.bucket = bucket
        self.router = router
        self.options_domain = domain
        self.resolver = Resolver(resolver or "pnm")
        self._driver = driver
        self._lock = threading.Lock()

    @property
    def domain(self) -> str:
        return normalize_hostname(self.options_domain) if self.options_domain else self.cert.domain

    def status(self) -> CdnInfo:
        with self._lock:
            if self._driver is None:
                self._driver = create_cdn_driver(self.provider)
            driver = self._driver
        return driver.describe(self.domain)

    def url(self) -> str:
        deployed = _read_deployed(self.domain)
        if deployed:
            return deployed
        info = self.status()
        if not info.url:
            raise ValueError(f'The CDN for "{self.domain}" is not deployed; run cloudgear apply')
        return info.url

    def fetch(self, target: str, *, method: str | None = None, headers: dict[str, str] | None = None, body: Any = None,
              timeout: float | None = None, **options: Any) -> FetchResponse:
        """A route name or path for a router; an object path for a bucket."""
        if timeout is not None and not timeout > 0:
            raise ValueError("timeout must be positive")
        if self.router is not None:
            if not callable(getattr(self.router, "fetch_via", None)):
                raise ValueError("The CDN's router has no fetch_via; pass a Router")
            return self.router.fetch_via(self.url(), target, method=method, headers=headers, body=body, timeout=timeout, **options)
        if options:
            raise ValueError(f"A CDN serving a bucket takes no {', '.join(sorted(options))}")
        verb = (method or "GET").upper()
        if verb not in ("GET", "HEAD"):
            raise ValueError(f"A CDN serving a bucket is read-only: {verb} is not allowed, use GET or HEAD")
        if body is not None:
            raise ValueError(f"A {verb} request cannot have a body")
        path = _object_path(target)
        base = self.url()
        return _send(verb, base.rstrip("/") + path, dict(headers or {}), None, 60 if timeout is None else timeout)


_ABSOLUTE = re.compile(r"^(?:[a-z][a-z\d+.-]*://|//|\\\\)", re.IGNORECASE | re.ASCII)
_PARENT = re.compile(r"^(?:\.|%2e){2}$", re.IGNORECASE)
_CURRENT = re.compile(r"^(?:\.|%2e)$", re.IGNORECASE)
_BAD_PERCENT = re.compile(r"%(?![0-9A-Fa-f]{2})")
_SAFE = "/%:@!$&'()*+,;=-._~"
_QUERY_SAFE = "/%:@!$&()*+,;=-._~?\\"


def _object_path(given: str) -> str:
    text = re.sub(r"[\t\r\n]", "", re.sub("[\ud800-\udfff]", "\ufffd", given))
    message = f'fetch takes an object path, got "{given}"; the CDN owns the host'
    if _ABSOLUTE.match(text):
        raise ValueError(message)
    rooted = text if text.startswith("/") else "/" + text
    depth = 0
    for segment in re.split(r"[/\\]", re.split(r"[?#]", rooted, maxsplit=1)[0]):
        if _PARENT.match(segment):
            depth -= 1
            if depth < 0:
                raise ValueError(f'"{given}" leaves the CDN\'s root')
        elif segment and not _CURRENT.match(segment):
            depth += 1
    path, question, query = rooted.split("#", 1)[0].partition("?")
    segments = [".." if _PARENT.match(s) else "." if _CURRENT.match(s) else s for s in path.replace("\\", "/").split("/")]
    path = quote(_BAD_PERCENT.sub("%25", "/".join(segments)), safe=_SAFE)
    query = quote(_BAD_PERCENT.sub("%25", query), safe=_QUERY_SAFE)
    resolved = urlsplit(urljoin_origin(path + question + query))
    if resolved.netloc != "cdn.invalid":
        raise ValueError(message)
    return resolved.path + (f"?{resolved.query}" if resolved.query else "")


def urljoin_origin(reference: str) -> str:
    from urllib.parse import urljoin

    return urljoin("http://cdn.invalid/", reference)


_PROJECT_MARKERS = ("package.json", "go.mod", "pyproject.toml")


def _find_up(directory: Path) -> Path | None:
    current = directory.resolve()
    while True:
        candidate = current / ".cloudgear" / "endpoints.json"
        if candidate.exists():
            return candidate
        if any((current / marker).exists() for marker in _PROJECT_MARKERS) or current.parent == current:
            return None
        current = current.parent


def _read_deployed(domain: str) -> str | None:
    env = os.environ.get("CLOUDGEAR_ENDPOINTS_FILE")
    file = Path(env) if env is not None else _find_up(Path.cwd())
    if not file or not file.exists():
        return None
    try:
        parsed = json.loads(file.read_text(encoding="utf-8"))
        cdns = parsed.get("cdns")
        own = cdns.get(domain) if isinstance(cdns, dict) else None
        if isinstance(own, dict) and own.get("url"):
            return own["url"]
        legacy = parsed.get("cdn")
        if isinstance(legacy, dict) and legacy.get("domain") == domain and legacy.get("url"):
            return legacy["url"]
        return f"https://{domain}" if _serves_router(parsed.get("api"), domain) else None
    except (OSError, ValueError, AttributeError, TypeError):
        return None


def _serves_router(api: Any, domain: str) -> bool:
    if not isinstance(api, dict) or not api.get("domain"):
        return False
    try:
        if normalize_hostname(api["domain"]) != domain:
            return False
    except ValueError:
        return False
    if api.get("via") == "cloudfront":
        return True
    url = api.get("url")
    return bool(url) and bool(re.search(r"\.cloudfront\.net$", urlsplit(url).hostname or "", re.IGNORECASE))
