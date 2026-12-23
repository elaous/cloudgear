from __future__ import annotations

import json
import os
import re
import threading
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass, field
from typing import Any, Callable, Protocol

PROVIDERS = ("aws", "gandi", "vercel")
DEFAULT_TTL = 300
_GANDI_API = "https://api.gandi.net/v5/livedns"
_GANDI_MIN_TTL = 300
_GANDI_MAX_TTL = 2_592_000
_VERCEL_API = "https://api.vercel.com"
_VERCEL_MIN_TTL = 60
_VERCEL_MAX_TTL = 2_147_483_647
_VERCEL_PAGE_SIZE = 100
_VERCEL_MAX_PAGES = 100
_VERCEL_MAX_BODY = 4 << 20
_SECOND_LEVEL = {"co", "com", "org", "net", "gov", "edu", "ac", "ne", "or", "go"}
_JS_SPACE = "\t\n\v\f\r                  　﻿"
_HOSTNAME = re.compile(r"(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]")
_RECORD_NAME = re.compile(r"(?:[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]")


@dataclass
class Record:
    name: str
    type: str
    values: list[str] = field(default_factory=list)
    ttl: int | None = None


class DnsDriver(Protocol):
    def upsert(self, record: Record) -> None: ...

    def remove(self, name: str, type: str) -> None:
        """Removing a missing record is not an error."""
        ...

    def get(self, name: str, type: str) -> Record | None: ...


def _clean(name: str) -> str:
    text = name.strip(_JS_SPACE).lower()
    return text[:-1] if text.endswith(".") else text


def normalize_hostname(name: str) -> str:
    text = _clean(name)
    if not _HOSTNAME.fullmatch(text) or len(text) > 253:
        raise ValueError(f'Invalid domain name "{name}"')
    return text


def normalize_cert_domain(name: str) -> str:
    trimmed = name.strip(_JS_SPACE)
    if not trimmed.startswith("*."):
        return normalize_hostname(trimmed)
    return "*." + normalize_hostname(trimmed[2:])


def is_wildcard_domain(domain: str) -> bool:
    return domain.startswith("*.")


def wildcard_covers(pattern: str, host: str) -> bool:
    if not is_wildcard_domain(pattern):
        return pattern == host
    base = pattern[2:]
    return host.endswith("." + base) and "." not in host[: -(len(base) + 1)] and len(host) > len(base) + 1


def normalize_record_name(name: str) -> str:
    text = _clean(name)
    if not _RECORD_NAME.fullmatch(text) or len(text) > 253:
        raise ValueError(f'Invalid record name "{name}"')
    return text


def is_within_zone(name: str, zone: str) -> bool:
    return name == zone or name.endswith("." + zone)


def relative_name(name: str, zone: str) -> str:
    if name == zone:
        return "@"
    if not is_within_zone(name, zone):
        raise ValueError(f'"{name}" is not inside zone "{zone}"')
    return name[: -(len(zone) + 1)]


def with_trailing_dot(value: str) -> str:
    return value if value.endswith(".") else value + "."


def quote_txt(value: str) -> str:
    if len(value) >= 2 and value.startswith('"') and value.endswith('"'):
        return value
    return '"' + value.replace('"', '\\"') + '"'


def _default_zone(domain: str) -> str:
    labels = domain.split(".")
    three = len(labels) >= 3 and len(labels[-1]) == 2 and labels[-2] in _SECOND_LEVEL
    return ".".join(labels[-3 if three else -2 :])


_memory: dict[str, dict[str, Record]] = {}
_memory_lock = threading.Lock()


class MemoryDnsDriver:
    def __init__(self, records: dict[str, Record] | None = None) -> None:
        self._records = {} if records is None else records
        self._lock = _memory_lock

    def upsert(self, record: Record) -> None:
        with self._lock:
            self._records[f"{record.type} {record.name}"] = Record(record.name, record.type, list(record.values), record.ttl)

    def remove(self, name: str, type: str) -> None:
        with self._lock:
            self._records.pop(f"{type} {name}", None)

    def get(self, name: str, type: str) -> Record | None:
        with self._lock:
            found = self._records.get(f"{type} {name}")
            return Record(found.name, found.type, list(found.values), found.ttl) if found else None


def create_memory_driver(zone: str) -> DnsDriver:
    with _memory_lock:
        return MemoryDnsDriver(_memory.setdefault(zone, {}))


def reset_memory() -> None:
    with _memory_lock:
        _memory.clear()


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args: Any, **kwargs: Any) -> None:
        return None


_opener = urllib.request.build_opener(_NoRedirect)


class GandiDnsDriver:
    def __init__(self, zone: str, token: str | None = None, api_key: str | None = None, opener: Any = None, timeout: float = 30) -> None:
        self._zone = zone
        self._token = token
        self._api_key = api_key
        self._open = opener or _opener.open
        self._timeout = timeout

    def upsert(self, record: Record) -> None:
        ttl = DEFAULT_TTL if record.ttl is None else record.ttl
        body = {
            "rrset_values": [_gandi_format(record.type, v) for v in record.values],
            "rrset_ttl": min(_GANDI_MAX_TTL, max(_GANDI_MIN_TTL, ttl)),
        }
        self._call("PUT", record.name, record.type, body)

    def remove(self, name: str, type: str) -> None:
        self._call("DELETE", name, type, None, (404,))

    def get(self, name: str, type: str) -> Record | None:
        status, data = self._call("GET", name, type, None, (404,))
        if status == 404:
            return None
        body = json.loads(data or b"{}")
        return Record(name, type, list(body.get("rrset_values") or []), body.get("rrset_ttl"))

    def _call(self, method: str, name: str, type: str, body: Any, tolerate: tuple[int, ...] = ()) -> tuple[int, bytes]:
        path = f"/domains/{self._zone}/records/{relative_name(name, self._zone)}/{type}"
        headers = {**self._auth(), "content-type": "application/json", "accept": "application/json"}
        data = None if body is None else json.dumps(body, separators=(",", ":")).encode()
        request = urllib.request.Request(_GANDI_API + path, data=data, headers=headers, method=method)
        try:
            with self._open(request, timeout=self._timeout) as response:
                status, payload = response.status, response.read()
        except urllib.error.HTTPError as error:
            status, payload = error.code, error.read()
            error.close()
        if status >= 300 and status not in tolerate:
            raise RuntimeError(f"Gandi {method} {path} failed: {status} {payload.decode('utf-8', 'replace')[:300]}")
        return status, payload

    def _auth(self) -> dict[str, str]:
        token = self._token if self._token is not None else os.environ.get("GANDI_TOKEN")
        if token:
            return {"authorization": f"Bearer {token}"}
        key = self._api_key if self._api_key is not None else os.environ.get("GANDI_API_KEY")
        if key:
            return {"authorization": f"Apikey {key}"}
        raise RuntimeError("Gandi credentials missing: set GANDI_TOKEN (personal access token) or GANDI_API_KEY")


def _gandi_format(type: str, value: str) -> str:
    if type == "CNAME":
        return with_trailing_dot(value)
    if type == "TXT":
        return quote_txt(value)
    return value


class VercelDnsDriver:
    """One record per value; reconcile by id."""

    def __init__(self, zone: str, token: str | None = None, team_id: str | None = None, team_slug: str | None = None, opener: Any = None, timeout: float = 30) -> None:
        self._zone = zone
        self._token = token
        self._team_id = team_id
        self._team_slug = team_slug
        self._open = opener or _opener.open
        self._timeout = timeout

    def upsert(self, record: Record) -> None:
        wanted = _vercel_distinct(record.type, record.values)
        if not wanted:
            raise ValueError(f"Vercel needs at least one value for {record.type} {record.name}")
        ttl = min(_VERCEL_MAX_TTL, max(_VERCEL_MIN_TTL, DEFAULT_TTL if record.ttl is None else record.ttl))
        name = _vercel_record_name(record.name, self._zone)
        spare = self._matching(name, record.type)
        unmatched: list[str] = []
        for value in wanted:
            at = next((i for i, r in enumerate(spare) if _vercel_key(record.type, r["value"]) == _vercel_key(record.type, value)), -1)
            if at < 0:
                unmatched.append(value)
                continue
            found = spare.pop(at)
            if found["ttl"] is not None and found["ttl"] != ttl:
                self._call("PATCH", f"/v1/domains/records/{_quote(found['id'])}", {"value": found["value"], "ttl": ttl})
        for value in unmatched:
            if spare:
                reused = spare.pop(0)
                self._call("PATCH", f"/v1/domains/records/{_quote(reused['id'])}", {"value": value, "ttl": ttl})
            else:
                self._call("POST", f"/v2/domains/{_quote(self._zone)}/records", {"type": record.type, "name": name, "value": value, "ttl": ttl})
        for extra in spare:
            self._delete(extra["id"])

    def remove(self, name: str, type: str) -> None:
        for found in self._matching(_vercel_record_name(name, self._zone), type):
            self._delete(found["id"])

    def get(self, name: str, type: str) -> Record | None:
        found = self._matching(_vercel_record_name(name, self._zone), type)
        if not found:
            return None
        return Record(name, type, [r["value"] for r in found], found[0]["ttl"])

    def _delete(self, record_id: str) -> None:
        self._call("DELETE", f"/v2/domains/{_quote(self._zone)}/records/{_quote(record_id)}", None, (404,))

    def _matching(self, name: str, type: str) -> list[dict[str, Any]]:
        return [r for r in self._list() if r["type"] == type and r["name"] == name]

    def _list(self) -> list[dict[str, Any]]:
        path = f"/v5/domains/{_quote(self._zone)}/records"
        records: list[dict[str, Any]] = []
        until: int | None = None
        for _ in range(_VERCEL_MAX_PAGES):
            query = {"limit": str(_VERCEL_PAGE_SIZE), **({} if until is None else {"until": str(until)})}
            _, data = self._call("GET", path, None, (), query)
            try:
                body = json.loads(data)
            except ValueError:
                body = None
            if not isinstance(body, dict) or not isinstance(body.get("records"), list):
                raise RuntimeError(f"Vercel GET {path} failed: unexpected response")
            for raw in body["records"]:
                name = raw.get("name") or ""
                records.append({"id": raw["id"], "name": "" if name == "@" else name.lower(), "type": raw["type"], "value": raw["value"], "ttl": raw.get("ttl")})
            nxt = (body.get("pagination") or {}).get("next")
            if not isinstance(nxt, (int, float)) or isinstance(nxt, bool):
                return records
            nxt = int(nxt)
            if nxt == until:
                raise RuntimeError(f"Vercel GET {path} failed: pagination did not advance")
            until = nxt
        raise RuntimeError(f"Vercel GET {path} failed: more than {_VERCEL_MAX_PAGES} pages of records")

    def _call(self, method: str, path: str, body: Any, tolerate: tuple[int, ...] = (), query: dict[str, str] | None = None) -> tuple[int, bytes]:
        params = dict(query or {})
        team_id = self._team_id if self._team_id is not None else os.environ.get("VERCEL_TEAM_ID")
        team_slug = self._team_slug if self._team_slug is not None else os.environ.get("VERCEL_TEAM_SLUG")
        if team_id:
            params["teamId"] = team_id
        elif team_slug:
            params["slug"] = team_slug
        url = _VERCEL_API + path + ("?" + urllib.parse.urlencode(params) if params else "")
        headers = {**self._auth(), "content-type": "application/json", "accept": "application/json"}
        data = None if body is None else json.dumps(body, separators=(",", ":")).encode()
        request = urllib.request.Request(url, data=data, headers=headers, method=method)
        try:
            with self._open(request, timeout=self._timeout) as response:
                status, payload = response.status, response.read(_VERCEL_MAX_BODY + 1)
        except urllib.error.HTTPError as error:
            status, payload = error.code, error.read(_VERCEL_MAX_BODY + 1)
            error.close()
        if status >= 300 and status not in tolerate:
            raise RuntimeError(f"Vercel {method} {path} failed: {status} {payload.decode('utf-8', 'replace')[:300]}")
        if len(payload) > _VERCEL_MAX_BODY:
            raise RuntimeError("Vercel response is too large")
        return status, payload

    def _auth(self) -> dict[str, str]:
        token = self._token if self._token is not None else os.environ.get("VERCEL_TOKEN")
        if token:
            return {"authorization": f"Bearer {token}"}
        raise RuntimeError("Vercel credentials missing: set VERCEL_TOKEN (access token)")


def _quote(segment: str) -> str:
    return urllib.parse.quote(segment, safe="")


def _vercel_record_name(name: str, zone: str) -> str:
    relative = relative_name(name, zone)
    return "" if relative == "@" else relative


def _vercel_distinct(type: str, values: list[str]) -> list[str]:
    seen: set[str] = set()
    out: list[str] = []
    for value in (_vercel_format(type, v) for v in values):
        key = _vercel_key(type, value)
        if key not in seen:
            seen.add(key)
            out.append(value)
    return out


def _vercel_format(type: str, value: str) -> str:
    if type == "CNAME":
        return with_trailing_dot(value)
    if type == "TXT":
        _refuse_segments(value)
        return _unquote_txt(value)
    return value


def _refuse_segments(value: str) -> None:
    if len(value) >= 2 and value.startswith('"') and value.endswith('"'):
        inner = value[1:-1]
        i = 0
        while i < len(inner):
            if inner[i] == "\\":
                i += 1
            elif inner[i] == '"':
                raise ValueError("Vercel cannot store a TXT value of several quoted segments; give one string")
            i += 1


def _vercel_key(type: str, value: str) -> str:
    if type == "TXT":
        return _unquote_txt(value)
    text = value.strip(_JS_SPACE).lower()
    return text[:-1] if text.endswith(".") else text


def _unquote_txt(value: str) -> str:
    if len(value) >= 2 and value.startswith('"') and value.endswith('"'):
        return value[1:-1].replace('\\"', '"')
    return value


class Route53DnsDriver:
    def __init__(self, zone: str, client: Any = None) -> None:
        self._zone = zone
        self._client = client
        self._zone_id: str | None = None
        self._lock = threading.Lock()

    def _api(self) -> Any:
        if self._client is None:
            try:
                import boto3
            except ImportError:
                raise ImportError("The aws DNS provider needs boto3: pip install cloudgear[aws]") from None

            self._client = boto3.client("route53", **({} if os.environ.get("AWS_REGION") or os.environ.get("AWS_DEFAULT_REGION") else {"region_name": "us-east-1"}))
        return self._client

    def upsert(self, record: Record) -> None:
        self._change("UPSERT", {
            "Name": with_trailing_dot(record.name),
            "Type": record.type,
            "TTL": DEFAULT_TTL if record.ttl is None else record.ttl,
            "ResourceRecords": [{"Value": quote_txt(v) if record.type == "TXT" else v} for v in record.values],
        })

    def remove(self, name: str, type: str) -> None:
        existing = self._find(name, type)
        if existing:
            self._change("DELETE", existing)

    def get(self, name: str, type: str) -> Record | None:
        existing = self._find(name, type)
        if not existing:
            return None
        return Record(name, type, [r["Value"] for r in existing.get("ResourceRecords", [])], existing.get("TTL"))

    def _find(self, name: str, type: str) -> dict[str, Any] | None:
        start = with_trailing_dot(name).lower().replace("*", "\\052")
        zone = self._hosted_zone_id()
        params: dict[str, Any] = {"HostedZoneId": zone, "StartRecordName": start, "StartRecordType": type}
        while True:
            result = self._api().list_resource_record_sets(**params)
            for record_set in result.get("ResourceRecordSets", []):
                if record_set["Name"].lower() != start:
                    return None
                if record_set["Type"] == type:
                    return record_set
            if not result.get("IsTruncated") or not result.get("NextRecordName"):
                return None
            params["StartRecordName"] = result["NextRecordName"]
            params["StartRecordType"] = result["NextRecordType"]
            if result.get("NextRecordIdentifier"):
                params["StartRecordIdentifier"] = result["NextRecordIdentifier"]
            else:
                params.pop("StartRecordIdentifier", None)

    def _change(self, action: str, record_set: dict[str, Any]) -> None:
        self._api().change_resource_record_sets(
            HostedZoneId=self._hosted_zone_id(), ChangeBatch={"Changes": [{"Action": action, "ResourceRecordSet": record_set}]}
        )

    def _hosted_zone_id(self) -> str:
        with self._lock:
            if self._zone_id is None:
                result = self._api().list_hosted_zones_by_name(DNSName=self._zone, MaxItems="5")
                found = next(
                    (z for z in result.get("HostedZones", [])
                     if z["Name"] == with_trailing_dot(self._zone) and not z.get("Config", {}).get("PrivateZone")),
                    None,
                )
                if found is None:
                    raise RuntimeError(f'No public Route 53 hosted zone named "{self._zone}"')
                self._zone_id = str(found["Id"]).replace("/hostedzone/", "")
            return self._zone_id


DriverFactory = Callable[[str, "str | None"], DnsDriver]
_factories: dict[str, DriverFactory] = {
    "aws": lambda zone, token: Route53DnsDriver(zone),
    "gandi": lambda zone, token: GandiDnsDriver(zone, token),
    "vercel": lambda zone, token: VercelDnsDriver(zone, token),
}


def register_dns_driver(provider: str, factory: DriverFactory) -> None:
    _factories[provider] = factory


def create_dns_driver(provider: str, zone: str, token: str | None = None) -> DnsDriver:
    if os.environ.get("CLOUDGEAR_DNS_DRIVER") == "memory":
        return create_memory_driver(zone)
    factory = _factories.get(provider)
    if factory is None:
        raise ValueError(f'No DNS driver for provider "{provider}"; register one with register_dns_driver()')
    return factory(zone, token)


class DNS:
    """Constructing does nothing; `cloudgear apply` creates the records."""

    def __init__(self, provider: str, domain: str, *, zone: str | None = None, token: Any = None,
                 manage_zone: bool = False, driver: DnsDriver | None = None) -> None:
        self.provider = provider
        self.domain = normalize_cert_domain(domain)
        base = self.domain[2:] if is_wildcard_domain(self.domain) else self.domain
        self.zone = normalize_hostname(_default_zone(base) if zone is None else zone)
        if not is_within_zone(base, self.zone):
            raise ValueError(f'Domain "{self.domain}" is not inside zone "{self.zone}"')
        self.manage_zone = manage_zone
        if manage_zone and provider != "aws":
            raise ValueError(f'manageZone is only supported for the aws DNS provider, not "{provider}"')
        self._token = token
        self._driver = driver
        self._lock = threading.Lock()

    def upsert(self, record: Record) -> None:
        checked = Record(self._checked_name(record.name), record.type, list(record.values), record.ttl)
        self._open().upsert(checked)

    def remove(self, name: str, type: str) -> None:
        self._open().remove(self._checked_name(name), type)

    def get(self, name: str, type: str) -> Record | None:
        return self._open().get(self._checked_name(name), type)

    def _checked_name(self, name: str) -> str:
        normalized = normalize_record_name(name)
        if not is_within_zone(normalized, self.zone):
            raise ValueError(f'"{normalized}" is not inside zone "{self.zone}"')
        return normalized

    def _open(self) -> DnsDriver:
        with self._lock:
            if self._driver is None:
                token = self._token
                if token is not None and not isinstance(token, str):
                    token = token.get() if hasattr(token, "get") else token()
                self._driver = create_dns_driver(self.provider, self.zone, token)
            return self._driver
